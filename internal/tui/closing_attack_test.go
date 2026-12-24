package tui

import (
	"context"
	"errors"
	"fmt"
	"io"
	"math/rand/v2"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/amasok/asagao/internal/app"
	"github.com/amasok/asagao/internal/asana"
	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/readmodel"
	"github.com/amasok/asagao/internal/settings"
	"github.com/amasok/asagao/internal/sync"
	"github.com/amasok/asagao/internal/testsupport/fakeasana"
)

// Attacks on ending asagao from outside (Issue #368): random keys over many screens must
// leave the count at 0 once every command was handled, and a sync must send nothing after
// the decision to end.

// pump runs the commands one by one, each to its end, and hands the results over: the
// program's loop without its concurrency.
type pump struct {
	t     *testing.T
	c     *Closing
	queue []tea.Cmd
}

// quietLeft reports whether v holds a command that was marked background but reaches the
// Model unrun (it would be lost: nothing runs it).
func quietLeft(v reflect.Value, depth int) bool {
	if depth > 4 || !v.IsValid() {
		return false
	}
	if v.Type() == reflect.TypeFor[quietMsg]() {
		return true
	}
	switch v.Kind() {
	case reflect.Interface, reflect.Pointer:
		return !v.IsNil() && quietLeft(v.Elem(), depth+1)
	case reflect.Struct:
		for i := range v.NumField() {
			if quietLeft(v.Field(i), depth+1) {
				return true
			}
		}
	}
	return false
}

func (p *pump) send(msg tea.Msg) {
	p.t.Helper()
	if quietLeft(reflect.ValueOf(&msg).Elem(), 0) {
		p.t.Fatalf("a background command reaches the Model unrun: %#v", msg)
	}
	_, cmd := p.c.Update(msg)
	if cmd != nil {
		p.queue = append(p.queue, cmd)
	}
}

func (p *pump) drain() {
	p.t.Helper()
	for steps := 0; len(p.queue) > 0; steps++ {
		if steps > 2000 {
			p.t.Fatalf("the commands never end (status %q)", p.c.m.status)
		}
		cmd := p.queue[0]
		p.queue = p.queue[1:]
		done := make(chan tea.Msg, 1)
		go func() { done <- cmd() }()
		var msg tea.Msg
		select {
		case msg = <-done:
		case <-time.After(20 * time.Second):
			p.t.Fatalf("a command hangs (status %q)", p.c.m.status)
		}
		switch msg := msg.(type) {
		case nil:
		case tea.BatchMsg:
			for _, c := range msg {
				if c != nil {
					p.queue = append(p.queue, c)
				}
			}
		default:
			p.send(msg)
		}
	}
}

func monkeyKey(r *rand.Rand) tea.Msg {
	const chars = "abcdefghijklmnoprstuvwxyzABCDEFGHIJKLMNOPRSTUVWXYZ0123456789!?;:,./<>[]{}@#^*_-+=|~`'\""
	switch r.IntN(20) {
	case 0, 1:
		return tea.KeyPressMsg{Code: tea.KeyEnter}
	case 2, 3:
		return tea.KeyPressMsg{Code: tea.KeyEscape}
	case 4:
		return tea.KeyPressMsg{Code: tea.KeyTab}
	case 5:
		return keyMsg(" ")
	case 6:
		return keyMsg("y")
	case 7:
		return tea.PasteMsg{Content: "文 x 3"}
	case 8:
		return tea.KeyPressMsg{Code: []rune{tea.KeyUp, tea.KeyDown, tea.KeyLeft, tea.KeyRight}[r.IntN(4)]}
	case 9:
		return tea.KeyPressMsg{Code: rune("sdurefnp"[r.IntN(8)]), Mod: tea.ModCtrl}
	default:
		return keyMsg(string(chars[r.IntN(len(chars))]))
	}
}

// After any keys, once every command was handled, nothing is left in the count: a TUI that
// stays busy for ever could never be ended. Nor does a command taken out of the count get
// lost on its way.
func TestAttackClosingRandomKeys(t *testing.T) {
	t.Setenv("TMPDIR", t.TempDir())
	screens := map[string]func(t *testing.T) *harness{
		"classic": func(t *testing.T) *harness {
			h, _ := arriveHarness(t, viewsStore(t))
			return h
		},
		"verbs": func(t *testing.T) *harness {
			return verbsHarness(t, i18n.Ja, settings.KeymapVerbs, 160, 40, Deps{})
		},
		"desk": func(t *testing.T) *harness {
			st := fixtureStore(t)
			deskNotes(t, st)
			return deskHarness(t, st, 160, 40)
		},
		"proposals": func(t *testing.T) *harness {
			h, _ := talkJa(t, 160, 40)
			h.openTalk()
			return h
		},
		"approvals": func(t *testing.T) *harness {
			h, _ := splitHarness(t, 140, 40)
			return h
		},
	}
	for name, open := range screens {
		for seed := range 3 {
			t.Run(fmt.Sprintf("%s/%d", name, seed), func(t *testing.T) {
				r := rand.New(rand.NewPCG(uint64(seed), 368))
				h := open(t)
				h.m.deps.OpenURL = func(string) error { return nil }
				h.m.deps.ViewImages = nil
				h.m.deps.RunEditor = func(path string, done func(error) tea.Msg) tea.Cmd {
					how := r.IntN(4)
					return func() tea.Msg {
						switch how {
						case 0:
							return done(errors.New("editor failed"))
						case 1:
							_ = os.WriteFile(path, nil, 0o600)
						case 2:
							_ = os.WriteFile(path, []byte("書いた名前\n\n書いた本文\n"), 0o600)
						}
						return done(nil)
					}
				}
				clock := &arriveClock{t: h.m.deps.Now()}
				h.m.deps.Now = clock.now
				p := &pump{t: t, c: NewClosing(h.m)}
				var keys []string
				check := func(when string) {
					t.Helper()
					if n := p.c.work.n; n != 0 {
						t.Fatalf("%s: %d still counted; keys %s", when, n, strings.Join(keys, " "))
					}
					if h.m.busyNow() {
						v := &h.m.outboxView.send
						t.Fatalf("%s: busy with nothing under way (ask %v, approving %+v, sent %v %v, fields %v %v, edit %v); keys %s",
							when, h.m.askView.phase, h.m.apv.screen, v.running, v.nextIDs, h.m.fieldSaving, h.m.fieldQueued,
							h.m.waiting.edit, strings.Join(keys, " "))
					}
				}
				for range 250 {
					msg := monkeyKey(r)
					if s, ok := msg.(fmt.Stringer); ok {
						keys = append(keys, s.String())
					}
					clock.add(time.Second)
					p.send(msg)
					if r.IntN(3) == 0 { // (else the next key comes before the results)
						p.drain()
						check("on the way")
					}
					if len(keys) > 60 {
						keys = keys[1:]
					}
				}
				p.drain()
				check("at the end")
			})
		}
	}
}

// --- a child process has the screen ---

type answered struct {
	why     chan string
	claimed atomic.Bool
}

func (a *answered) Claim() bool       { a.claimed.Store(true); a.why <- ""; return true }
func (a *answered) Answer(why string) { a.why <- why }

// Asked while an editor or the images have the screen (the real program, tea.ExecProcess),
// it never ends, whichever of the request and the child's end is handled first.
func TestAttackClosingAskedDuringExec(t *testing.T) {
	t.Parallel()
	for _, images := range []bool{false, true} {
		for i := range 8 {
			dir := t.TempDir()
			began, file := filepath.Join(dir, "began"), filepath.Join(dir, "edited.md")
			if err := os.WriteFile(file, []byte("x\n"), 0o600); err != nil {
				t.Fatal(err)
			}
			child := func() *exec.Cmd { return exec.Command("sh", "-c", `: >"$1"; sleep 0.2`, "sh", began) }
			h, _ := arriveHarness(t, viewsStore(t))
			h.m.deps.RunEditor = func(_ string, done func(error) tea.Msg) tea.Cmd { return tea.ExecProcess(child(), done) }
			h.m.deps.ViewImages = func([]string) tea.Cmd {
				return tea.ExecProcess(child(), func(error) tea.Msg { return ImagesClosed() })
			}
			c := NewClosing(h.m)
			// (no input: a child would wait for the end of a pipe's)
			p := tea.NewProgram(c, tea.WithInput(nil), tea.WithOutput(io.Discard), tea.WithoutSignalHandler(), tea.WithWindowSize(100, 30))
			done := make(chan error, 1)
			go func() { _, err := p.Run(); done <- err }()
			// (else what Init reads is still counted, and the answer is busy whatever else)
			for deadline := time.Now().Add(20 * time.Second); c.Activity() != ActivityIdle; time.Sleep(time.Millisecond) {
				if time.Now().After(deadline) {
					t.Fatalf("images %v/%d: never idle: %q", images, i, c.Activity())
				}
			}
			if images {
				p.Send(imagesReadyMsg{paths: []string{file}})
			} else {
				p.Send(editReadyMsg{gid: "t1", path: file})
			}
			for deadline := time.Now().Add(20 * time.Second); ; time.Sleep(time.Millisecond) {
				if _, err := os.Stat(began); err == nil {
					break
				} else if time.Now().After(deadline) {
					t.Fatalf("images %v/%d: the child never began (%s)", images, i, c.Activity())
				}
			}
			q := &answered{why: make(chan string, 1)}
			p.Send(QuitAsked(q))
			select {
			case why := <-q.why:
				if why == "" || q.claimed.Load() {
					t.Fatalf("images %v/%d: it ends over the child", images, i)
				}
			case <-time.After(20 * time.Second):
				t.Fatalf("images %v/%d: no answer", images, i)
			}
			p.Quit()
			select {
			case <-done:
			case <-time.After(20 * time.Second):
				t.Fatalf("images %v/%d: it does not end", images, i)
			}
		}
	}
}

// --- what only the bottom line says ---

// Each result that names a file left holds, however it is wrapped, whatever comes after,
// until a key was pressed.
func TestAttackClosingLeftByResults(t *testing.T) {
	t.Parallel()
	left := func() error { return &leftError{errors.New("kept in /tmp/x.md")} }
	notSaved := &app.DeskNotSavedError{Err: readmodel.ErrNotFound, Path: "/tmp/desk.jsonl"}
	results := map[string]tea.Msg{
		"a write":                       writeDoneMsg{err: left()},
		"a write wrapped":               writeDoneMsg{err: fmt.Errorf("could not: %w", left())},
		"a write of the desk":           writeDoneMsg{err: fmt.Errorf("x: %w", notSaved)},
		"a write said kept":             writeDoneMsg{status: "kept in /tmp/x.md", left: true, failed: true},
		"a write, its window gone":      writeDoneMsg{err: errors.New("no"), typed: "打った行", typedIn: -1},
		"a project's edit":              projectEditedMsg{project: "p1", err: left()},
		"a GitHub comment":              githubFieldsQueuedMsg{err: left()},
		"a change sent meanwhile":       unsentReplacedMsg{path: "/tmp/x.md", err: readmodel.ErrOpSending},
		"a change refused":              unsentReplacedMsg{path: "/tmp/x.md", err: errors.New("no")},
		"a change gone on":              unsentReplacedMsg{path: "/tmp/x.md", changed: true},
		"the editor of a change":        unsentEditorMsg{path: "/tmp/x.md", err: errors.New("no")},
		"an unreadable change":          unsentEditorMsg{path: "/nonexistent/x.md"},
		"a proposal's editor":           proposalEditorMsg{path: "/tmp/x.md", err: errors.New("no")},
		"an approval's, closed":         apvEditorDoneMsg{path: "/nonexistent/x.md"},
		"the editor of a task":          editDoneMsg{path: "/tmp/x.md", err: errors.New("no")},
		"the editor of a comment":       commentDoneMsg{path: "/tmp/x.md", err: errors.New("no")},
		"the editor of a status":        statusEditDoneMsg{path: "/tmp/x.md", err: errors.New("no")},
		"the editor of a brief":         briefEditDoneMsg{path: "/tmp/x.md", err: errors.New("no")},
		"the editor of a project":       projectEditDoneMsg{path: "/tmp/x.md", err: errors.New("no")},
		"the editor on this computer":   anchorEditDoneMsg{path: "/tmp/x.md", err: errors.New("no")},
		"an answer not put on the desk": askPlacedMsg{err: notSaved},
	}
	for name, msg := range results {
		h, _ := arriveHarness(t, viewsStore(t))
		h.m.askView.placing = true
		if h.m.unsaved() {
			t.Fatalf("%s: unsaved before", name)
		}
		if p, ok := msg.(askPlacedMsg); ok {
			p.seq, h.m.askView.phase = h.m.askView.seq, askAnswered
			msg = p
		}
		h.m.Update(msg)
		h.m.Update(revsMsg{})
		h.m.Update(syncDoneMsg{at: testNow})
		h.m.Update(tea.WindowSizeMsg{Width: 100, Height: 30})
		if !h.m.unsaved() {
			t.Errorf("%s: not held (status %q)", name, h.m.status)
		}
		h.m.Update(keyMsg("j"))
		if h.m.unsaved() {
			t.Errorf("%s: still held after a key (status %q)", name, h.m.status)
		}
	}
}

// --- the proposals written again ---

// Written again and then back to the answer's words, a proposal holds nothing: subtasks
// with and without notes, and a note; also when the editor changes the line ends.
func TestAttackClosingProposalsPutBack(t *testing.T) {
	t.Parallel()
	ends := map[string]func(string) string{
		"as it was":   func(s string) string { return s },
		"no newline":  func(s string) string { return strings.TrimRight(s, "\n") },
		"more lines":  func(s string) string { return "\n" + s + "\n\n\n" },
		"blank lines": func(s string) string { return strings.Replace(s, "\n\n", "\n\n\n\n", 1) },
		"CRLF":        func(s string) string { return strings.ReplaceAll(s, "\n", "\r\n") },
	}
	for name, end := range ends {
		for item := range 3 {
			t.Run(fmt.Sprintf("%s/%d", name, item), func(t *testing.T) {
				t.Parallel()
				h, _ := talkJa(t, 160, 40)
				original, again := "", false
				h.m.deps.RunEditor = fakeEditor(t, func(s string) string {
					if again {
						return end(original)
					}
					original = s
					return "書き直した " + s
				})
				h.openTalk()
				h.key("enter")
				for range item {
					h.key("j")
				}
				h.settle()
				h.key("e")
				if !h.m.unsaved() {
					t.Fatalf("written again: not held (%q)", h.m.status)
				}
				again = true
				h.settle()
				h.key("e")
				h.settle()
				h.key("esc", "esc")
				h.m.leftSaid = false
				if h.m.unsaved() {
					t.Errorf("put back (%q): still held, %v", original, h.m.rewritten)
				}
			})
		}
	}
}

// Only what was made is let go: the others written again stay, and one written once more
// while the first words are being made stays too.
func TestAttackClosingProposalsMadeLate(t *testing.T) {
	t.Parallel()
	for _, once := range []bool{false, true} {
		h, _ := talkJa(t, 160, 40)
		doc := "直した名前\n\n直した本文"
		h.m.deps.RunEditor = fakeEditor(t, func(string) string { return doc })
		h.openTalk()
		h.key("enter")
		h.settle()
		h.key("e", "a")
		h.settle()
		_, made := h.m.Update(keyMsg("y"))
		if made == nil || !h.m.proposals.applying {
			t.Fatalf("not being made: %q", h.m.status)
		}
		if once {
			h.m.proposals.applying = false // (the screen closed and opened again)
			doc = "そのあと直した名前\n\n直した本文"
			h.settle()
			h.key("esc", "esc")
			h.openTalk()
			h.key("enter")
			h.settle()
			h.key("e")
		}
		h.settle()
		h.key("esc", "esc")
		h.run(made)
		h.m.leftSaid = false
		if h.m.unsaved() != once {
			t.Errorf("written once more %v: unsaved %v (%v)", once, !once, h.m.rewritten)
		}
	}
}

// --- a real sync against the decision to end ---

// writesAsana is a fake Asana that counts what is written to it.
func writesAsana(t *testing.T, writes *atomic.Int32, connect time.Duration, delay func()) *fakeasana.Server {
	srv := fakeasana.New(t)
	srv.NotFound()
	srv.DataFunc("GET /users/me", func(*http.Request) string {
		time.Sleep(connect) // (the send begins only after it)
		return `{"gid":"me","name":"Me"}`
	})
	srv.Data("/workspaces", `[{"gid":"w1","name":"WS"}]`)
	srv.Data("GET /projects", `[]`)
	srv.Data("GET /tasks", `[]`)
	srv.Handle("PUT /tasks/{gid}", func(w http.ResponseWriter, r *http.Request) {
		delay()
		writes.Add(1)
		fakeasana.WriteData(w, fmt.Sprintf(`{"gid":%q,"name":"x","completed":true}`, r.PathValue("gid")))
	})
	srv.DataFunc("GET /tasks/{gid}", func(r *http.Request) string {
		return fmt.Sprintf(`{"gid":%q,"name":"ソファを買う","completed":false}`, r.PathValue("gid"))
	})
	srv.Handle("POST /batch", func(w http.ResponseWriter, _ *http.Request) {
		delay()
		writes.Add(1)
		fakeasana.WriteData(w, `[{"status_code":200,"body":{"data":{"gid":"t1","name":"x","completed":true}}}]`)
	})
	return srv
}

type watchedPort struct {
	*sync.Syncer
	done chan error
}

func (p watchedPort) RunWith(ctx context.Context, o readmodel.SyncOptions) (readmodel.SyncResult, error) {
	res, err := p.Syncer.RunWith(ctx, o)
	p.done <- err
	return res, err
}

type claimSeen struct {
	writes *atomic.Int32
	at     int32
}

func (c *claimSeen) Claim() bool   { c.at = c.writes.Load(); return true }
func (c *claimSeen) Answer(string) {}

// Asked to end again and again while a real sync connects, sends and fetches: whenever it
// is decided, nothing reaches Asana after.
func TestAttackClosingRealSyncSendsNothingAfter(t *testing.T) {
	t.Parallel()
	ended, before, after := 0, 0, 0
	for i := range 40 {
		ctx := context.Background()
		st := fixtureStore(t)
		if err := st.UpdateTaskLocal(ctx, "t1", map[string]any{"completed": true}, testNow); err != nil {
			t.Fatal(err)
		}
		if ops, err := st.PendingOps(ctx); err != nil || len(ops) != 1 {
			t.Fatalf("not queued: %+v %v", ops, err)
		}
		var writes atomic.Int32
		// (odd ones connect slowly: asked to end before the send; even ones send at once)
		srv := writesAsana(t, &writes, time.Duration(i%2)*150*time.Millisecond, func() { time.Sleep(time.Duration(i%3) * time.Millisecond) })
		api := asana.NewClient(srv.Client())
		api.BaseURL, api.MaxRetries = srv.URL, 0
		port := watchedPort{Syncer: &sync.Syncer{API: api, Store: st}, done: make(chan error, 8)}
		d := onStore(st, Deps{Now: func() time.Time { return testNow },
			Remote: connecting(func(context.Context) (app.AsanaPort, error) { return port, nil })})
		l := closingLoop(t, New(ctx, d))
		l.start(l.c.Init())
		time.Sleep(time.Duration(i) * 700 * time.Microsecond)
		q := &claimSeen{writes: &writes}
		deadline := time.Now().Add(20 * time.Second)
		for !l.c.EndedFromOutside() {
			if _, cmd := l.c.Update(QuitAsked(q)); cmd != nil {
				break
			}
			if time.Now().After(deadline) {
				t.Fatalf("%d: never ends: %q %q", i, l.c.Activity(), l.c.m.status)
			}
			select {
			case msg := <-l.msgs:
				l.send(msg)
			default:
				time.Sleep(100 * time.Microsecond)
			}
		}
		var err error
		select {
		case err = <-port.done:
		case <-time.After(20 * time.Second):
			t.Fatalf("%d: the sync never returned", i)
		}
		ended++
		if got := writes.Load(); got != q.at {
			t.Fatalf("%d: %d writes when it was decided to end, %d after the sync (%v)", i, q.at, got, err)
		}
		if q.at == 0 {
			before++
			ops, oerr := st.PendingOps(ctx)
			if oerr != nil || len(ops) != 1 || ops[0].Verify {
				t.Fatalf("%d: nothing was sent, but the outbox is %+v %v (%v)", i, ops, oerr, err)
			}
		} else {
			after++
		}
	}
	t.Logf("ended %d times: %d before anything was sent, %d after", ended, before, after)
}
