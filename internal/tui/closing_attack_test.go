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
	stdsync "sync"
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
		"arrive": func(t *testing.T) *harness {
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

// heldChild is a child process that says when it has the screen, and has it until it is let
// go.
type heldChild struct {
	cmd   *exec.Cmd
	began *os.File // it writes a line there
	gate  *os.File // it reads there until this is closed
}

func newHeldChild(t *testing.T) *heldChild {
	t.Helper()
	began, says, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	reads, gate, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		for _, f := range []*os.File{began, says, reads, gate} {
			f.Close() // (gate may be closed already)
		}
	})
	c := &heldChild{cmd: exec.Command("sh", "-c", `echo >&3; read -r x <&4; exit 0`), began: began, gate: gate}
	c.cmd.ExtraFiles = []*os.File{says, reads}
	return c
}

func (c *heldChild) waitBegan(t *testing.T) {
	t.Helper()
	_ = c.began.SetReadDeadline(time.Now().Add(20 * time.Second))
	if _, err := c.began.Read(make([]byte, 1)); err != nil {
		t.Fatalf("the child never began: %v", err)
	}
}

// childEnded is the message of a child's end, on its way to the Model.
type childEnded struct{ msg tea.Msg }

// Asked while an editor or the images have the screen (the real program, tea.ExecProcess),
// it never ends, whichever of the request and the child's end is handled first.
func TestAttackClosingAskedDuringExec(t *testing.T) {
	t.Parallel()
	const (
		requestFirst = "the request first"
		endFirst     = "the child's end first"
		either       = "as they come"
	)
	for _, images := range []bool{false, true} {
		for i, order := range []string{requestFirst, endFirst, either, either, either} {
			t.Run(fmt.Sprintf("images %v/%s/%d", images, order, i), func(t *testing.T) {
				file := filepath.Join(t.TempDir(), "edited.md")
				if err := os.WriteFile(file, []byte("x\n"), 0o600); err != nil {
					t.Fatal(err)
				}
				child := newHeldChild(t)
				h, _ := arriveHarness(t, viewsStore(t))
				h.m.deps.RunEditor = func(_ string, done func(error) tea.Msg) tea.Cmd {
					return tea.ExecProcess(child.cmd, func(err error) tea.Msg { return childEnded{done(err)} })
				}
				h.m.deps.ViewImages = func([]string) tea.Cmd {
					return tea.ExecProcess(child.cmd, func(error) tea.Msg { return childEnded{ImagesClosed()} })
				}
				c := NewClosing(h.m)
				ended := make(chan tea.Msg, 1) // the child's end came to the loop
				filter := func(_ tea.Model, msg tea.Msg) tea.Msg {
					end, ok := msg.(childEnded)
					if !ok {
						return msg
					}
					ended <- end.msg
					if order == requestFirst {
						return nil // (the test sends it once the request was answered)
					}
					return end.msg
				}
				// (no input: a child would wait for the end of a pipe's)
				p := tea.NewProgram(c, tea.WithInput(nil), tea.WithOutput(io.Discard), tea.WithoutSignalHandler(), tea.WithWindowSize(100, 30),
					tea.WithFilter(filter))
				done := make(chan error, 1)
				go func() { _, err := p.Run(); done <- err }()
				untilIdle(t, c) // (else what Init reads is still counted, and the answer is busy whatever else)
				if images {
					p.Send(imagesReadyMsg{paths: []string{file}})
				} else {
					p.Send(editReadyMsg{gid: "t1", path: file})
				}
				child.waitBegan(t)
				childEnd := func() tea.Msg {
					t.Helper()
					select {
					case msg := <-ended:
						return msg
					case <-time.After(20 * time.Second):
						t.Fatal("the child's end never came")
						return nil
					}
				}
				q := &answered{why: make(chan string, 1)}
				if order == endFirst {
					child.gate.Close()
					childEnd()
					p.Send(QuitAsked(q)) // (the loop takes it after the end's Update)
				} else {
					go p.Send(QuitAsked(q)) // (the loop takes it once the child ended)
					child.gate.Close()
				}
				select {
				case why := <-q.why:
					if why == "" || q.claimed.Load() {
						t.Fatal("it ends over the child")
					}
				case <-time.After(20 * time.Second):
					t.Fatal("no answer")
				}
				if order == requestFirst {
					p.Send(childEnd())
				}
				p.Quit()
				select {
				case <-done:
				case <-time.After(20 * time.Second):
					t.Fatal("it does not end")
				}
			})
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

// writesAsana is a fake Asana that counts what is written to it. came is called as each
// request comes, before anything is done for it.
func writesAsana(t *testing.T, writes *atomic.Int32, came func()) *fakeasana.Server {
	srv := fakeasana.New(t)
	srv.NotFound()
	answer := func(pattern string, data func(r *http.Request) string) {
		srv.DataFunc(pattern, func(r *http.Request) string { came(); return data(r) })
	}
	is := func(data string) func(*http.Request) string { return func(*http.Request) string { return data } }
	answer("GET /users/me", is(`{"gid":"me","name":"Me"}`))
	answer("/workspaces", is(`[{"gid":"w1","name":"WS"}]`))
	answer("GET /projects", is(`[]`))
	answer("GET /tasks", is(`[]`))
	answer("PUT /tasks/{gid}", func(r *http.Request) string {
		writes.Add(1)
		return fmt.Sprintf(`{"gid":%q,"name":"x","completed":true}`, r.PathValue("gid"))
	})
	answer("GET /tasks/{gid}", func(r *http.Request) string {
		return fmt.Sprintf(`{"gid":%q,"name":"ソファを買う","completed":false}`, r.PathValue("gid"))
	})
	answer("POST /batch", func(*http.Request) string {
		writes.Add(1)
		return `[{"status_code":200,"body":{"data":{"gid":"t1","name":"x","completed":true}}}]`
	})
	return srv
}

type watchedPort struct {
	*sync.Syncer
	done    chan error
	sending *atomic.Bool // between BeginSend and its end
	gate    func()       // called before BeginSend (it may be nil)
}

func (p watchedPort) RunWith(ctx context.Context, o readmodel.SyncOptions) (readmodel.SyncResult, error) {
	begin := o.BeginSend
	o.BeginSend = func() (func(), bool) {
		if p.gate != nil {
			p.gate()
		}
		end, ok := begin()
		if !ok {
			return end, false
		}
		p.sending.Store(true)
		return func() { p.sending.Store(false); end() }, true
	}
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

// Asked to end at each request of a real sync, while it connects, sends and fetches: whenever
// it is decided, nothing reaches Asana after.
func TestAttackClosingRealSyncSendsNothingAfter(t *testing.T) {
	t.Parallel()
	before, sending, after := 0, 0, 0
	for n := int32(1); ; n++ {
		s := endAtRequest(t, n)
		switch {
		case s.sending:
			sending++
		case s.writes == 0:
			before++
		default:
			after++
		}
		if !s.came { // (asked once the sync was over: it has no more requests)
			break
		}
		if n > 100 {
			t.Fatal("the sync never ends")
		}
	}
	if before == 0 || sending == 0 || after == 0 {
		t.Errorf("asked %d times before anything was sent, %d while sending, %d after", before, sending, after)
	}
}

// The same, asked at the very moment the sync is about to send: whichever comes first.
func TestAttackClosingAgainstTheSend(t *testing.T) {
	t.Parallel()
	before := 0
	const times = 10
	for range times {
		for _, n := range []int32{atGate, pastGate} {
			if endAtRequest(t, n).writes == 0 {
				before++
			}
		}
	}
	t.Logf("ended %d times of %d before it sent", before, 2*times)
}

// endAtRequest's n for the moment the sync asks whether it may send: asked to end as the sync
// is let go (it is asked first, mostly), and once it goes (the sync is first, mostly).
const (
	atGate   = 0
	pastGate = -1
)

// endedSync is how endAtRequest went: whether the sync had that many requests, whether it
// was sending then, and the writes when it was decided to end.
type endedSync struct {
	came, sending bool
	writes        int32
}

// endAtRequest runs a sync that has a change to send, and asks to end from its request n on
// until it is decided. The request waits until it was asked once; at the gate, the sync goes
// on as it is asked.
func endAtRequest(t *testing.T, n int32) (out endedSync) {
	t.Helper()
	ctx := context.Background()
	st := fixtureStore(t)
	if err := st.UpdateTaskLocal(ctx, "t1", map[string]any{"completed": true}, testNow); err != nil {
		t.Fatal(err)
	}
	if ops, err := st.PendingOps(ctx); err != nil || len(ops) != 1 {
		t.Fatalf("not queued: %+v %v", ops, err)
	}
	var writes, requests atomic.Int32
	came, on, goes := make(chan struct{}), make(chan struct{}), make(chan struct{})
	goOn := stdsync.OnceFunc(func() { close(on) })
	stop := stdsync.OnceFunc(func() { close(came); <-on; close(goes) })
	srv := writesAsana(t, &writes, func() {
		if requests.Add(1) == n {
			stop()
		}
	})
	t.Cleanup(goOn) // (before the server's Close, which waits for the request)
	api := asana.NewClient(srv.Client())
	api.BaseURL, api.MaxRetries = srv.URL, 0
	port := watchedPort{Syncer: &sync.Syncer{API: api, Store: st}, done: make(chan error, 8), sending: &atomic.Bool{}}
	if n <= atGate {
		port.gate = stop
	}
	d := onStore(st, Deps{Now: func() time.Time { return testNow },
		Remote: connecting(func(context.Context) (app.AsanaPort, error) { return port, nil })})
	l := closingLoop(t, New(ctx, d))
	l.start(l.c.Init())
	var err error
	over := false
	l.until(fmt.Sprintf("request %d", n), func() bool {
		select {
		case <-came:
			out.came = true
		case err = <-port.done:
			over = true
		default:
		}
		return out.came || over
	})
	if n <= atGate && !out.came {
		t.Fatalf("the sync never asked whether it may send: %v", err)
	}
	q := &claimSeen{writes: &writes}
	ended := func() bool {
		if !l.c.EndedFromOutside() {
			l.c.Update(QuitAsked(q))
		}
		return l.c.EndedFromOutside()
	}
	if n <= atGate {
		l.untilActivity(ActivityIdle) // (else what Init reads still counts, and it is busy)
		goOn()
		if n == pastGate {
			<-goes
		}
	} else if out.came && port.sending.Load() {
		out.sending = true
		if ended() {
			t.Fatalf("request %d: ended while a change was being sent", n)
		}
		goOn()
	}
	l.until("ended", ended)
	goOn()
	if !over {
		select {
		case err = <-port.done:
		case <-time.After(20 * time.Second):
			t.Fatalf("request %d: the sync never returned", n)
		}
	}
	out.writes = q.at
	if got := writes.Load(); got != q.at {
		t.Fatalf("request %d: %d writes when it was decided to end, %d after the sync (%v)", n, q.at, got, err)
	}
	if q.at == 0 {
		ops, oerr := st.PendingOps(ctx)
		if oerr != nil || len(ops) != 1 || ops[0].Verify {
			t.Fatalf("request %d: nothing was sent, but the outbox is %+v %v (%v)", n, ops, oerr, err)
		}
	}
	return out
}
