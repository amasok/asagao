//go:build unix

package mcpserver

import (
	"os"
	"strings"
	"testing"
	"time"

	"github.com/amasok/asagao/internal/testsupport/poll"
	"github.com/amasok/asagao/internal/tuictl"
	"github.com/amasok/asagao/internal/wire"
)

// open_in_tui (Issue #297, design.md 4 章): a TUI is played by a socket of tuictl that
// keeps what it is handed.

var openTestStore = tuictl.StoreMark("/tmp/asagao-open-test/store.db")

func tuiSockDir(t *testing.T) string {
	t.Helper()
	d, err := os.MkdirTemp("/tmp", "mo") // (a socket's path is short)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(d) })
	return d
}

// playedTUI is a TUI that fakeTUI plays, with what it is handed.
type playedTUI struct {
	got  <-chan tuictl.Request
	self tuictl.Running
}

// fakeTUI listens in dir as a TUI (named name, or none) that answers state, and gives
// what it is handed.
func fakeTUI(t *testing.T, dir, name string, accepts bool, state string) playedTUI {
	t.Helper()
	got := make(chan tuictl.Request, 16)
	start := time.Now().Add(-time.Minute).Truncate(time.Second)
	o := tuictl.Options{Dir: dir,
		Info: tuictl.Info{PID: os.Getpid(), PPID: os.Getppid(), Name: name, Accepts: accepts, Store: openTestStore,
			StartedAt: start, LastInputAt: start, Folder: "/tmp"},
		Deliver: func(req tuictl.Request, _ time.Time, reply chan<- string) { got <- req; reply <- state }}
	if name != "" {
		lock, _, err := tuictl.TryLockName(dir, name)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(lock.Release)
		o.Lock = lock
	}
	l, err := tuictl.Listen(o)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(l.Close)
	return playedTUI{got: got, self: tuictl.Running{Path: l.Path(), Info: o.Info}}
}

func openServer(t *testing.T, dir string) *Server {
	t.Helper()
	return &Server{app: wire.AgentUseCases(seed(t)), TUIDir: dir, TUIStore: openTestStore, TUIFolder: "/tmp"}
}

func received(t *testing.T, tui playedTUI) tuictl.Request {
	t.Helper()
	select {
	case r := <-tui.got:
		return r
	case <-time.After(5 * time.Second):
		t.Fatal("the TUI was handed nothing")
	}
	return tuictl.Request{}
}

// nothingReceived fails the test when the TUI was handed anything not received yet. It hands
// the TUI a request of its own, by the same socket, and looks at what came before it (a TUI
// that takes no more this minute refuses that one: then at what is there once it has).
func nothingReceived(t *testing.T, tui playedTUI) {
	t.Helper()
	mark := tuictl.Request{V: 1, Op: tuictl.OpOpen, From: "the test's mark", Task: "1"}
	var answer tuictl.Kind
	poll.Until(t, "the TUI answers", func() bool { // (one whose socket was moved makes it again)
		answer = tuictl.Send(tui.self, mark)
		return answer != tuictl.KindNotRunning
	})
	switch {
	case answer.Delivered():
		if r := received(t, tui); r != mark {
			t.Fatalf("the TUI was handed %+v", r)
		}
	case answer == tuictl.KindTooMany:
		select {
		case r := <-tui.got:
			t.Fatalf("the TUI was handed %+v", r)
		default:
		}
	default:
		t.Fatalf("the TUI answered the mark %s", answer)
	}
}

// The TUI is handed it as the agent (mcp:<client>), never as cli: it holds it, whatever
// it is doing (the TUI's side: tui's arrive tests). The answer is asagao open --json's.
func TestOpenInTUIHandsItAsTheAgent(t *testing.T) {
	dir := tuiSockDir(t)
	got := fakeTUI(t, dir, "", true, tuictl.StateHeld)
	cs := connectAs(t, openServer(t, dir), "claude-code")
	var out tuictl.Result
	res := call(t, cs, "open_in_tui", map[string]any{"task": "1203455468597469"}, &out)
	if res.IsError {
		t.Fatal(toolError(res))
	}
	r := received(t, got)
	if r.From != "mcp:claude-code" || r.Task != "1203455468597469" || r.Project != "" || r.Approval != "" {
		t.Fatalf("handed %+v", r)
	}
	if !out.Delivered || out.V != 1 || out.State != "held" || out.ChosenBy != "only" || out.Candidates != 1 ||
		out.PID != os.Getpid() || out.TUI == nil || out.TUI.PID != os.Getpid() || out.Reason != "" {
		t.Fatalf("answer %+v", out)
	}
}

// An Asana URL is made its gid; a project with its view, and an approval alone, go as they are.
func TestOpenInTUIValues(t *testing.T) {
	dir := tuiSockDir(t)
	got := fakeTUI(t, dir, "", true, tuictl.StateHeld)
	cs := connect(t, openServer(t, dir))
	for _, c := range []struct {
		args map[string]any
		want tuictl.Request
	}{
		{map[string]any{"task": "https://app.asana.com/0/1201/1203455468597469"}, tuictl.Request{Task: "1203455468597469"}},
		{map[string]any{"project": " 窓口改善 ", "view": "今週"}, tuictl.Request{Project: "窓口改善", View: "今週"}},
		{map[string]any{"task": "desk:abc"}, tuictl.Request{Task: "desk:abc"}},
		{map[string]any{"approval": "apv_abcdefghijklmnopqrst"}, tuictl.Request{Approval: "apv_abcdefghijklmnopqrst"}},
	} {
		var out tuictl.Result
		if res := call(t, cs, "open_in_tui", c.args, &out); res.IsError {
			t.Fatalf("%v: %s", c.args, toolError(res))
		}
		r := received(t, got)
		r.V, r.Op, r.From = 0, "", ""
		if r != c.want || !out.Delivered {
			t.Errorf("%v: handed %+v (want %+v), answer %+v", c.args, r, c.want, out)
		}
	}
}

// A value of the wrong form is the tool's error, and nothing is handed.
func TestOpenInTUIBadValues(t *testing.T) {
	dir := tuiSockDir(t)
	got := fakeTUI(t, dir, "", true, tuictl.StateHeld)
	cs := connectEn(t, openServer(t, dir))
	for _, args := range []map[string]any{
		{},
		{"view": "今週"},
		{"task": "   "},
		{"task": "local:1"},
		{"task": "gh:new:1"},
		{"task": "a name"},
		{"task": "12\x1b[2J"},
		{"project": "a\nb"},
		{"project": strings.Repeat("a", 257)},
		{"approval": "apv_abcdefghijklmnopqrst", "task": "1203455468597469"},
		{"approval": "apv_abcdefghijklmnopqrst#1"},
		{"approval": "nope"},
		{"task": "1203455468597469", "lane": "a/b"},
		{"task": "1203455468597469", "lane": strings.Repeat("a", 65)},
		{"task": "1203455468597469", "lane": "prj", "to_pid": 1},
		{"task": "1203455468597469", "to_pid": -1},
	} {
		res := call(t, cs, "open_in_tui", args, nil)
		if !res.IsError {
			t.Errorf("%v: not refused", args)
		}
		if msg := toolError(res); strings.Contains(msg, "\x1b") {
			t.Errorf("%v: the error has a control character: %q", args, msg)
		}
	}
	nothingReceived(t, got)
}

// No TUI is an answer, not an error: not_running (design.md 4 章).
func TestOpenInTUINotRunning(t *testing.T) {
	cs := connect(t, openServer(t, tuiSockDir(t)))
	for _, args := range []map[string]any{
		{"task": "1203455468597469"},
		{"task": "1203455468597469", "lane": "prj"},
		{"task": "1203455468597469", "to_pid": 999999},
	} {
		var out tuictl.Result
		res := call(t, cs, "open_in_tui", args, &out)
		if res.IsError {
			t.Fatalf("%v: %s", args, toolError(res))
		}
		if out.Delivered || out.Reason != "not_running" || out.V != 1 || out.State != "" {
			t.Errorf("%v: %+v", args, out)
		}
	}
}

// A TUI started with a name is told only by its name: a call without one does not reach it
// (design-name.md 決定 9), and a call with another name reaches no other TUI.
func TestOpenInTUINamed(t *testing.T) {
	dir := tuiSockDir(t)
	named := fakeTUI(t, dir, "prj", true, tuictl.StateHeld)
	cs := connect(t, openServer(t, dir))
	var out tuictl.Result
	call(t, cs, "open_in_tui", map[string]any{"task": "1203455468597469"}, &out)
	if out.Delivered || out.Reason != "not_running" {
		t.Fatalf("without a name: %+v", out)
	}
	nothingReceived(t, named)

	unnamed := fakeTUI(t, dir, "", true, tuictl.StateHeld)
	out = tuictl.Result{}
	call(t, cs, "open_in_tui", map[string]any{"task": "1203455468597469", "lane": "other"}, &out)
	if out.Delivered || out.Reason != "not_running" || out.Lane != "other" {
		t.Fatalf("another name: %+v", out)
	}
	nothingReceived(t, named)
	nothingReceived(t, unnamed)

	out = tuictl.Result{}
	call(t, cs, "open_in_tui", map[string]any{"task": "1203455468597469", "lane": "prj"}, &out)
	if !out.Delivered || out.ChosenBy != "lane" || out.Lane != "prj" || out.Candidates != 1 {
		t.Fatalf("by name: %+v", out)
	}
	if r := received(t, named); r.Task != "1203455468597469" {
		t.Fatalf("handed %+v", r)
	}
	nothingReceived(t, unnamed)
}

// A refusal is an answer: reason refused with what it was in detail.
func TestOpenInTUIRefused(t *testing.T) {
	dir := tuiSockDir(t)
	fakeTUI(t, dir, "", false, tuictl.StateHeld) // [ui] remote_open = false
	cs := connect(t, openServer(t, dir))
	var out tuictl.Result
	res := call(t, cs, "open_in_tui", map[string]any{"task": "1203455468597469"}, &out)
	if res.IsError {
		t.Fatal(toolError(res))
	}
	if out.Delivered || out.Reason != "refused" || out.Detail != "off" {
		t.Fatalf("%+v", out)
	}

	dir2 := tuiSockDir(t)
	fakeTUI(t, dir2, "", true, "something else") // the TUI found the values wrong
	out = tuictl.Result{}
	call(t, connect(t, openServer(t, dir2)), "open_in_tui", map[string]any{"task": "1203455468597469"}, &out)
	if out.Delivered || out.Reason != "refused" || out.Detail != "bad_target" {
		t.Fatalf("%+v", out)
	}
}

// The TUI's limit of opens a minute holds against an agent calling in a loop.
func TestOpenInTUITooMany(t *testing.T) {
	dir := tuiSockDir(t)
	got := fakeTUI(t, dir, "", true, tuictl.StateHeld)
	cs := connect(t, openServer(t, dir))
	for i := range tuictl.MaxOpensPerMinute {
		var out tuictl.Result
		call(t, cs, "open_in_tui", map[string]any{"task": "1203455468597469"}, &out)
		if !out.Delivered {
			t.Fatalf("call %d: %+v", i+1, out)
		}
		received(t, got)
	}
	var out tuictl.Result
	call(t, cs, "open_in_tui", map[string]any{"task": "1203455468597469"}, &out)
	if out.Delivered || out.Reason != "refused" || out.Detail != "too_many" {
		t.Fatalf("%+v", out)
	}
	nothingReceived(t, got)
}

// A client's long name is cut to what the TUI takes as who asks (128 bytes), at a
// character's boundary, so that the TUI does not refuse it.
func TestOpenInTUILongClientName(t *testing.T) {
	dir := tuiSockDir(t)
	got := fakeTUI(t, dir, "", true, tuictl.StateHeld)
	cs := connectAs(t, openServer(t, dir), strings.Repeat("あ", 64))
	var out tuictl.Result
	call(t, cs, "open_in_tui", map[string]any{"task": "1203455468597469"}, &out)
	if !out.Delivered {
		t.Fatalf("%+v", out)
	}
	r := received(t, got)
	name, ok := strings.CutPrefix(r.From, "mcp:")
	if !ok || len(name) > 128 || name != strings.Repeat("あ", 42) {
		t.Fatalf("from %q", r.From)
	}
}

// It writes no data: the read-only server has it too.
func TestOpenInTUIReadOnly(t *testing.T) {
	dir := tuiSockDir(t)
	got := fakeTUI(t, dir, "", true, tuictl.StateHeld)
	s := openServer(t, dir)
	s.ReadOnly, s.PullOnly = true, true
	var out tuictl.Result
	if res := call(t, connect(t, s), "open_in_tui", map[string]any{"task": "1203455468597469"}, &out); res.IsError {
		t.Fatal(toolError(res))
	}
	if !out.Delivered {
		t.Fatalf("%+v", out)
	}
	received(t, got)
}
