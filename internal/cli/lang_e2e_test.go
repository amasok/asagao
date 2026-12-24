package cli

import (
	"bytes"
	"context"
	"net/http"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/amasok/asagao/internal/auth"
	"github.com/amasok/asagao/internal/domain/desk"
	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/testsupport/fakeasana"
	"github.com/amasok/asagao/internal/tui"
	"github.com/amasok/asagao/internal/xdg"
)

// e2eAsana is a fake Asana with ASCII data only: me (Alice) in workspace Office, project
// Home (sections Furniture and Paperwork) with my tasks t1 "Buy a sofa" (due, tagged, a
// comment) and t2 "File the forms", and a writable t1 / t2 and their comments. What it does
// not serve (inbox, goals, events, ...) is Asana's 404, which a sync treats as nothing there.
func e2eAsana(t *testing.T) *fakeasana.Server {
	t.Helper()
	srv := fakeasana.New(t)
	srv.Handle("/", func(w http.ResponseWriter, r *http.Request) {
		t.Logf("not served: %s %s", r.Method, r.URL.Path)
		fakeasana.WriteError(w, http.StatusNotFound, "not here")
	})
	srv.Me("42", "Alice")
	srv.Data("GET /workspaces", `[{"gid":"w1","name":"Office"}]`)
	srv.Data("GET /users", `[{"gid":"42","name":"Alice"},{"gid":"43","name":"Bob"}]`)
	srv.Data("GET /workspaces/w1/users", `[{"gid":"42","name":"Alice"},{"gid":"43","name":"Bob"}]`)
	srv.Data("GET /tags", `[{"gid":"g1","name":"urgent"}]`)
	srv.Data("GET /workspaces/w1/tags", `[{"gid":"g1","name":"urgent"}]`)
	srv.Data("GET /projects", `[{"gid":"p1","name":"Home","workspace":{"gid":"w1"},"members":[{"gid":"42"}]}]`)
	srv.Data("/projects/p1", `{"gid":"p1","name":"Home","notes":"Moving house","workspace":{"gid":"w1"},
		"owner":{"gid":"42","name":"Alice"},"members":[{"gid":"42","name":"Alice"}],"due_on":"2026-12-31"}`)
	srv.Data("GET /projects/p1/sections", `[{"gid":"s1","name":"Furniture"},{"gid":"s2","name":"Paperwork"}]`)
	// (the tasks' gids are numbers, as `git scan` reads #<gid> in a commit message)
	const t1 = `{"gid":"1001","name":"Buy a sofa","notes":"For the living room","due_on":"2026-12-20",
		"assignee":{"gid":"42","name":"Alice"},"workspace":{"gid":"w1"},"tags":[{"gid":"g1","name":"urgent"}],
		"modified_at":"2026-12-01T00:00:00Z",
		"memberships":[{"project":{"gid":"p1","name":"Home"},"section":{"gid":"s1","name":"Furniture"}}]}`
	const t2 = `{"gid":"1002","name":"File the forms","assignee":{"gid":"42","name":"Alice"},"workspace":{"gid":"w1"},
		"modified_at":"2026-12-01T00:00:00Z",
		"memberships":[{"project":{"gid":"p1","name":"Home"},"section":{"gid":"s2","name":"Paperwork"}}]}`
	srv.Data("GET /tasks", "["+t1+","+t2+"]")
	srv.Data("GET /sections/s1/tasks", "["+t1+"]")
	srv.Data("GET /sections/s2/tasks", "["+t2+"]")
	srv.Data("/tasks/1001", t1)
	srv.Data("/tasks/1002", t2)
	srv.Data("GET /tasks/{gid}/subtasks", `[]`)
	srv.Data("GET /tasks/{gid}/time_tracking_entries", `[]`)
	srv.Data("GET /tasks/1001/stories", `[{"gid":"c1","type":"comment","resource_subtype":"comment_added",
		"text":"Measured the room","created_at":"2026-12-01T09:00:00Z","created_by":{"gid":"43","name":"Bob"}}]`)
	srv.Data("POST /tasks/{gid}/stories", `{"gid":"c2","type":"comment","text":"ok","created_at":"2026-12-07T09:00:00Z","created_by":{"gid":"42","name":"Alice"}}`)
	srv.Data("GET /goals", `[]`)
	srv.Data("GET /portfolios", `[]`)
	srv.Data("GET /status_updates", `[]`)
	return srv
}

// e2eRun runs the CLI against srv and fails the test when it prints Japanese (stdout,
// stderr, or its error). It returns all that it said.
func e2eRun(t *testing.T, srv *fakeasana.Server, args ...string) string {
	t.Helper()
	cmd := newTestRoot(srv.URL)
	var out, errOut bytes.Buffer
	cmd.SetOut(&out)
	cmd.SetErr(&errOut)
	cmd.SetArgs(args)
	msg := ""
	if err := cmd.ExecuteContext(context.Background()); err != nil {
		msg = "error: " + cliMessage(err)
	}
	t.Logf("%v\n%s%s%s", args, out.String(), errOut.String(), msg) // (go test -v shows what it said)
	noJapanese(t, args, out.String(), errOut.String(), msg)
	return out.String() + errOut.String() + msg
}

// After a sync from Asana, in English, the main commands print no Japanese and the main
// screens of the TUI show none (#184 段 13, design 7 章: the data is ASCII).
func TestEnglishAfterSync(t *testing.T) {
	authTestEnv(t, "")
	t.Setenv(auth.EnvToken, "e2e-token")
	t.Setenv(desk.ActorEnv, "cli")
	for _, k := range desk.AgentEnvs {
		t.Setenv(k, "")
	}
	withLang(t, i18n.En)
	srv := e2eAsana(t)

	if out := e2eRun(t, srv, "sync"); !strings.Contains(out, "Synced") {
		t.Fatalf("sync did not sync:\n%s", out)
	}
	if out := e2eRun(t, srv, "task", "list"); !strings.Contains(out, "Buy a sofa") {
		t.Errorf("task list lost the synced task:\n%s", out)
	}
	if out := e2eRun(t, srv, "task", "show", "1001"); !strings.Contains(out, "Measured the room") {
		t.Errorf("task show did not fetch the comments:\n%s", out)
	}
	for _, args := range [][]string{
		{"sync", "status"},
		{"auth", "status"},
		{"task", "list", "--project", "Home", "--group-by", "section"},
		{"task", "show", "1001", "--offline"},
		{"search", "sofa"},
		{"project", "list"},
		{"project", "show", "Home"},
		{"project", "status", "Home"},
		{"section", "mine"},
		{"tag", "list"},
		{"inbox"},
		{"goal", "list"},
		{"portfolio", "list"},
		{"context"},
		{"time", "list", "1001"},
		{"comment", "add", "1001", "Measured twice"},
		{"local", "comment", "1001", "Ask Bob about the color"},
		{"local", "thread", "1001"},
		{"task", "complete", "1002"},
		{"outbox", "list"},
		{"outbox", "discarded"},
		{"sync"},
	} {
		e2eRun(t, srv, args...)
	}

	// git scan over a commit that names a synced task (#184 段 12 からの残り)
	if _, err := exec.LookPath("git"); err == nil {
		repo := t.TempDir()
		gitIn(t, repo, "init", "-q")
		gitIn(t, repo, "-c", "user.name=a", "-c", "user.email=a@example.com", "commit", "-q", "--allow-empty", "-m", "Measure the sofa asana#1001")
		t.Chdir(repo)
		if out := e2eRun(t, srv, "git", "scan", "--dry-run"); !strings.Contains(out, "Buy a sofa: Comment") {
			t.Errorf("git scan did not find asana#1001:\n%s", out)
		}
		e2eRun(t, srv, "git", "scan")
	}

	e2eTUI(t)
}

// e2eTUI draws the TUI's main screens over the synced store, in English, and fails on a
// screen with Japanese.
func e2eTUI(t *testing.T) {
	t.Helper()
	ctx := context.Background()
	st, err := openStore(t, ctx, filepath.Join(xdg.DataDir(), "store.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	now := time.Date(2026, 12, 7, 10, 0, 0, 0, time.Local)
	m := tui.New(ctx, tui.Deps{App: localFor(st).App.WithDesk(desk.ByTUI, t.TempDir()), Lang: i18n.En,
		Now: func() time.Time { return now }, BackupDir: t.TempDir()})
	h := &e2eHarness{t: t, m: m}
	h.send(tea.WindowSizeMsg{Width: 120, Height: 32})
	h.run(m.Init())

	check := func(name string, wants ...string) {
		t.Helper()
		s := h.screen()
		for _, w := range wants {
			if !strings.Contains(s, w) {
				t.Errorf("%s: no %q on the screen:\n%s", name, w, s)
			}
		}
		for _, l := range strings.Split(s, "\n") {
			if i18n.HasJapanese(l) {
				t.Errorf("%s: Japanese in English: %q", name, l)
			}
		}
		if t.Failed() {
			t.Logf("%s:\n%s", name, s)
		}
	}
	check("my tasks", "Buy a sofa")
	h.key("enter")
	check("my tasks detail", "For the living room")
	h.key("esc")
	h.key("?")
	check("help")
	h.key("esc")
	h.key(" ")
	check("menu")
	h.key("esc")
	// each place in the sidebar, counted from the top (My Tasks)
	for i, place := range []struct{ name, header string }{
		{"recent updates", "Recent updates "},
		{"local activity", "⌂ Local activity "}, // (under the title ⌂ Local)
		{"project Home", "Home "},
	} {
		h.key("h", "g")
		for range i + 1 {
			h.key("j")
		}
		h.key("l")
		check(place.name)
		if first, _, _ := strings.Cut(h.screen(), "\n"); !strings.HasPrefix(strings.TrimSpace(first), place.header) {
			t.Errorf("%s: the header is %q", place.name, first)
		}
	}
	// what waits, a tab for each
	h.key("!")
	for _, want := range []string{"Nothing awaits approval", "[To reply 0]", "[AI is waiting 0]", "[Not sent 0]"} {
		check("waiting: "+want, want)
		h.key("tab")
	}
	h.key("esc")
	h.key(" ", "g", "p")
	check("progress", "⌂ Progress")
	h.key("h", "g", "j", "j", "j", "j", "l") // (its row is in the sidebar while it is open)
	check("project list", "Furniture")
	h.key("enter")
	check("project detail", "Comments 2", "For the living room")
	h.key("]")
	check("project detail, comments", "[Comments 2]", "Measured the room")
	h.key("]")
	check("project detail, local", "[⌂ Local 1]", "Ask Bob about the color")
	h.key("esc", "esc") // (the first goes back to the tab of the fields)
	h.key("v", "2")
	check("board", "Paperwork")
	h.key("v", "3")
	check("timeline")
	h.key("v", "4")
	check("calendar")
	h.key("v", "1")
	for _, c := range []struct{ name, group, key, want string }{
		{"overview", "p", "o", "0 / 2 done"},
		{"status updates", "p", "l", "Status updates (Home)"},
		{"goals", "g", "g", "Goals"},
		{"portfolios", "g", "f", "Portfolios"},
	} {
		h.key(" ", c.group, c.key)
		check(c.name, c.want)
		h.key("esc")
	}
	check("back on the list", "Furniture")
}

// e2eHarness drives a tui.Model as a terminal would: a message, then the commands it gives
// back, until none is left.
type e2eHarness struct {
	t *testing.T
	m *tui.Model
}

func (h *e2eHarness) send(msg tea.Msg) {
	_, cmd := h.m.Update(msg)
	h.run(cmd)
}

func (h *e2eHarness) run(cmd tea.Cmd) {
	if cmd == nil {
		return
	}
	done := make(chan tea.Msg, 1)
	go func() { done <- cmd() }()
	select {
	case msg := <-done:
		switch msg := msg.(type) {
		case tea.BatchMsg:
			for _, c := range msg {
				h.run(c)
			}
		case nil:
		default:
			h.send(msg)
		}
	case <-time.After(5 * time.Second):
		h.t.Fatalf("command did not return within 5s")
	}
}

func (h *e2eHarness) key(keys ...string) {
	for _, k := range keys {
		var msg tea.KeyPressMsg
		switch k {
		case "enter":
			msg = tea.KeyPressMsg{Code: tea.KeyEnter}
		case "esc":
			msg = tea.KeyPressMsg{Code: tea.KeyEscape}
		case " ":
			msg = tea.KeyPressMsg{Code: tea.KeySpace, Text: " "}
		default:
			msg = tea.KeyPressMsg{Code: []rune(k)[0], Text: k}
		}
		h.send(msg)
	}
}

func (h *e2eHarness) screen() string { return ansi.Strip(h.m.View().Content) }
