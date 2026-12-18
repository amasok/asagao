//go:build unix

package mcpserver

import (
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/amasok/asagao/internal/tuictl"
)

// Attack tests of open_in_tui (Issue #297 step 2): a forged writer, reaching a TUI that
// was not meant, values, the limit, and the answers of a TUI that does not answer.

func openHasControl(s string) bool {
	for _, r := range s {
		if r < 0x20 || r == 0x7f || (r >= 0x80 && r < 0xa0) || r == 0x2028 || r == 0x2029 {
			return true
		}
	}
	return false
}

// Whatever the client calls itself, the TUI is handed mcp:..., never cli, tui or cli:agent,
// on one line and within 128 bytes of name.
func TestAttackOpenInTUIClientNameCannotForgeTheWriter(t *testing.T) {
	for _, name := range []string{
		"cli", "cli:agent", "tui", "mcp:cli", "mcp:", "mcp", "a\nb", "a\r\nmcp:cli", "\x1b[2Jevil",
		"x\x00y", "tab\there", "\u0085next", " sep", "│bar", "   ", "\n", "\x1b",
		strings.Repeat("a", 127), strings.Repeat("a", 128), strings.Repeat("a", 129),
		strings.Repeat("a", 100000), strings.Repeat("😀", 5000), strings.Repeat("\n", 1000) + "cli",
		strings.Repeat("あ", 42) + "\x1b[31m",
	} {
		dir := tuiSockDir(t)
		got := fakeTUI(t, dir, "", true, tuictl.StateHeld)
		cs := connectAs(t, openServer(t, dir), name)
		var out tuictl.Result
		res := call(t, cs, "open_in_tui", map[string]any{"task": "1203455468597469"}, &out)
		if res.IsError {
			t.Errorf("%q: tool error %s", name, toolError(res))
			continue
		}
		if !out.Delivered || out.Reason != "" {
			t.Errorf("%.40q: not delivered: %+v", name, out)
			continue
		}
		r := received(t, got)
		if r.From != "mcp" && !strings.HasPrefix(r.From, "mcp:") {
			t.Errorf("%.40q: from %q is not an agent", name, r.From)
		}
		if openHasControl(r.From) || strings.ContainsAny(r.From, "\n\r") {
			t.Errorf("%.40q: from has a control character: %q", name, r.From)
		}
		if len(r.From) > 4+128 {
			t.Errorf("%.40q: from is %d bytes", name, len(r.From))
		}
	}
}

// Even with no client name at all the writer is the agent.
func TestAttackOpenInTUIEmptyClientName(t *testing.T) {
	dir := tuiSockDir(t)
	got := fakeTUI(t, dir, "", true, tuictl.StateHeld)
	cs := connectAs(t, openServer(t, dir), "")
	var out tuictl.Result
	call(t, cs, "open_in_tui", map[string]any{"task": "1203455468597469"}, &out)
	if !out.Delivered {
		t.Fatalf("%+v", out)
	}
	if r := received(t, got); r.From != "mcp" {
		t.Fatalf("from %q", r.From)
	}
}

// A TUI of another store is not handed anything, with or without a name.
func TestAttackOpenInTUIOtherStore(t *testing.T) {
	dir := tuiSockDir(t)
	plain := fakeTUI(t, dir, "", true, tuictl.StateHeld)
	named := fakeTUI(t, dir, "prj", true, tuictl.StateHeld)
	s := openServer(t, dir)
	s.TUIStore = tuictl.StoreMark("/tmp/asagao-open-test/another.db")
	cs := connect(t, s)
	for _, args := range []map[string]any{
		{"task": "1203455468597469"},
		{"task": "1203455468597469", "lane": "prj"},
		{"task": "1203455468597469", "to_pid": os.Getpid()},
	} {
		var out tuictl.Result
		res := call(t, cs, "open_in_tui", args, &out)
		if res.IsError {
			t.Fatalf("%v: %s", args, toolError(res))
		}
		if out.Delivered || out.Reason != "not_running" {
			t.Errorf("%v: %+v", args, out)
		}
	}
	nothingReceived(t, plain)
	nothingReceived(t, named)
}

// Names that look alike do not reach a named TUI (case, prefix, whitespace, the empty name
// is "no name" and so does not reach it either).
func TestAttackOpenInTUINameLookalikes(t *testing.T) {
	dir := tuiSockDir(t)
	named := fakeTUI(t, dir, "prj", true, tuictl.StateHeld)
	cs := connectEn(t, openServer(t, dir))
	for _, name := range []string{"PRJ", "pr", "prj2", "prj.", "prj-", " prj", "prj ", "prj\n", "../prj", "prj/../prj", "", "*"} {
		var out tuictl.Result
		res := call(t, cs, "open_in_tui", map[string]any{"task": "1203455468597469", "lane": name}, &out)
		if !res.IsError && out.Delivered {
			t.Errorf("name %q reached the TUI: %+v", name, out)
		}
	}
	nothingReceived(t, named)
}

// to_pid of a named TUI's pid or its parent's: the TUI is chosen by pid (a way the user
// can name it), but never another pid's.
func TestAttackOpenInTUIToPIDOfOther(t *testing.T) {
	dir := tuiSockDir(t)
	got := fakeTUI(t, dir, "", true, tuictl.StateHeld)
	cs := connect(t, openServer(t, dir))
	for _, pid := range []int{1, os.Getpid() + 100000, 1 << 30} {
		var out tuictl.Result
		call(t, cs, "open_in_tui", map[string]any{"task": "1203455468597469", "to_pid": pid}, &out)
		if out.Delivered || out.Reason != "not_running" {
			t.Errorf("to_pid %d: %+v", pid, out)
		}
	}
	nothingReceived(t, got)
	var out tuictl.Result
	call(t, cs, "open_in_tui", map[string]any{"task": "1203455468597469", "to_pid": os.Getpid()}, &out)
	if !out.Delivered || out.ChosenBy == "" {
		t.Errorf("to_pid of the TUI: %+v", out)
	}
	received(t, got)
}

// Values: control characters, size and form do not reach the TUI, and no error echoes a
// raw escape.
func TestAttackOpenInTUIValuesBlocked(t *testing.T) {
	dir := tuiSockDir(t)
	got := fakeTUI(t, dir, "", true, tuictl.StateHeld)
	cs := connectEn(t, openServer(t, dir))
	long := strings.Repeat("あ", 200)
	for _, args := range []map[string]any{
		{"task": "1203455468597469\n"},
		{"task": "1203455468597469\x00"},
		{"task": "\x1b]0;x\x07"},
		{"task": "‮123"},
		{"task": "123\u0085"},
		{"task": "123 "},
		{"task": strings.Repeat("1", 5000)},
		{"project": "p\x1b[31m"},
		{"project": "p\x00"},
		{"project": "p\u0085q"},
		{"project": long},
		{"project": "ok", "view": "v\nw"},
		{"project": "ok", "view": "v\x1b[2J"},
		{"project": "ok", "view": strings.Repeat("v", 300)},
		{"task": "1203455468597469", "view": "\x1b"},
		{"approval": "apv_abcdefghijklmnopqrst\n"},
		{"approval": "apv_abcdefghijklmnopqrst\x1b"},
		{"approval": "apv_" + strings.Repeat("a", 5000)},
		{"approval": "apv_abcdefghijklmnopqrst", "project": "x"},
		{"approval": "apv_abcdefghijklmnopqrst", "view": "x"},
		{"approval": "apv_abcdefghijklmnopqrst#1", "lane": "prj"},
		{"approval": "#1"},
		{"approval": " apv_abcdefghijklmnopqrst#"},
		{"task": "1203455468597469", "lane": "prj\n"},
		{"task": "1203455468597469", "lane": "pr j"},
		{"task": "1203455468597469", "lane": "\x1b"},
		{"task": "1203455468597469", "lane": "日本語"},
		{"task": "1203455468597469", "lane": strings.Repeat("a", 4096)},
		{"task": "1203455468597469", "to_pid": -1 << 40},
		{"task": "1203455468597469", "lane": "x", "to_pid": 1},
	} {
		res := call(t, cs, "open_in_tui", args, nil)
		if !res.IsError {
			t.Errorf("%.80v: not refused", args)
			continue
		}
		if msg := toolError(res); openHasControl(strings.ReplaceAll(msg, "\n", "")) || len(msg) > 2000 {
			t.Errorf("%.80v: the error is unsafe or huge (%d): %.100q", args, len(msg), msg)
		}
	}
	nothingReceived(t, got)
}

// A value on the edge of the limit is still handed (not refused for its size).
func TestAttackOpenInTUIEdgeValuesPass(t *testing.T) {
	dir := tuiSockDir(t)
	got := fakeTUI(t, dir, "", true, tuictl.StateHeld)
	cs := connect(t, openServer(t, dir))
	for _, args := range []map[string]any{
		{"project": strings.Repeat("a", 256)},
		{"task": "1203455468597469", "lane": strings.Repeat("a", 64)},
	} {
		var out tuictl.Result
		res := call(t, cs, "open_in_tui", args, &out)
		if res.IsError {
			// a 64-character name with no TUI of it is still an answer, not an error
			t.Errorf("%.60v: %s", args, toolError(res))
		}
	}
	received(t, got)
}

// The one-minute limit is the TUI's: it counts calls whatever the client is, and the
// refusal is an answer with detail too_many (not a tool error), for a named TUI too.
func TestAttackOpenInTUITooManyNamed(t *testing.T) {
	dir := tuiSockDir(t)
	got := fakeTUI(t, dir, "prj", true, tuictl.StateHeld)
	cs := connect(t, openServer(t, dir))
	for i := range tuictl.MaxOpensPerMinute {
		var out tuictl.Result
		call(t, cs, "open_in_tui", map[string]any{"task": "1203455468597469", "lane": "prj"}, &out)
		if !out.Delivered {
			t.Fatalf("call %d: %+v", i+1, out)
		}
		received(t, got)
	}
	// another client session shares the same limit
	cs2 := connectAs(t, openServer(t, dir), "other")
	var out tuictl.Result
	res := call(t, cs2, "open_in_tui", map[string]any{"task": "1203455468597469", "lane": "prj"}, &out)
	if res.IsError {
		t.Fatal(toolError(res))
	}
	if out.Delivered || out.Reason != "refused" || out.Detail != "too_many" || out.Lane != "prj" || out.TUI == nil {
		t.Fatalf("%+v", out)
	}
	nothingReceived(t, got)
}

// A refused call (bad values) does not count against the TUI's limit.
func TestAttackOpenInTUIBadValuesDoNotUseTheLimit(t *testing.T) {
	dir := tuiSockDir(t)
	got := fakeTUI(t, dir, "", true, tuictl.StateHeld)
	cs := connect(t, openServer(t, dir))
	for range tuictl.MaxOpensPerMinute * 2 {
		call(t, cs, "open_in_tui", map[string]any{"task": "a b"}, nil)
	}
	var out tuictl.Result
	call(t, cs, "open_in_tui", map[string]any{"task": "1203455468597469"}, &out)
	if !out.Delivered {
		t.Fatalf("%+v", out)
	}
	received(t, got)
}

// A named TUI whose lock is held but that does not answer: not_answering (an answer,
// not an error), and not forever.
func TestAttackOpenInTUINotAnswering(t *testing.T) {
	oldDial, oldEvery := tuictl.DialTimeout, tuictl.NotAnsweringEvery
	tuictl.DialTimeout, tuictl.NotAnsweringEvery = 100*time.Millisecond, 10*time.Millisecond
	t.Cleanup(func() { tuictl.DialTimeout, tuictl.NotAnsweringEvery = oldDial, oldEvery })

	dir := tuiSockDir(t)
	lock, _, err := tuictl.TryLockName(dir, "prj")
	if err != nil || lock == nil {
		t.Fatal(err)
	}
	t.Cleanup(lock.Release)
	ln, err := net.Listen("unix", filepath.Join(dir, "n-"+tuictl.NameKey("prj")+".sock"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ln.Close() })
	go func() { // accepts, never answers
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			defer c.Close()
		}
	}()
	cs := connect(t, openServer(t, dir))
	start := time.Now()
	var out tuictl.Result
	res := call(t, cs, "open_in_tui", map[string]any{"task": "1203455468597469", "lane": "prj"}, &out)
	if res.IsError {
		t.Fatal(toolError(res))
	}
	if out.Delivered || out.Reason != "not_answering" || out.Detail != "" || out.V != 1 || out.Lane != "prj" {
		t.Fatalf("%+v", out)
	}
	if time.Since(start) > 5*time.Second {
		t.Errorf("took %v", time.Since(start))
	}
}

// A name whose TUI answers as another name or store is not_running with the why in detail,
// and nothing is handed.
func TestAttackOpenInTUINameMismatchDetail(t *testing.T) {
	dir := tuiSockDir(t)
	// a TUI named "other" that has the socket file of "prj" (a copied or renamed file)
	named := fakeTUI(t, dir, "other", true, tuictl.StateHeld)
	if err := os.Rename(filepath.Join(dir, "n-"+tuictl.NameKey("other")+".sock"),
		filepath.Join(dir, "n-"+tuictl.NameKey("prj")+".sock")); err != nil {
		t.Skip("cannot move the socket:", err)
	}
	cs := connect(t, openServer(t, dir))
	var out tuictl.Result
	call(t, cs, "open_in_tui", map[string]any{"task": "1203455468597469", "lane": "prj"}, &out)
	if out.Delivered {
		t.Fatalf("handed to a TUI of another name: %+v", out)
	}
	if out.Reason != "not_running" {
		t.Errorf("%+v", out)
	}
	nothingReceived(t, named)
}

// Calls in parallel from several clients all get an answer (no panic, no hang, no more
// than the limit delivered).
func TestAttackOpenInTUIConcurrentFew(t *testing.T)  { concurrentOpens(t, 6) }
func TestAttackOpenInTUIConcurrentMany(t *testing.T) { concurrentOpens(t, 30) }

func concurrentOpens(t *testing.T, n int) {
	dir := tuiSockDir(t)
	got := fakeTUI(t, dir, "", true, tuictl.StateHeld)
	cs := connect(t, openServer(t, dir))
	res := make(chan tuictl.Result, n)
	for range n {
		go func() {
			var out tuictl.Result
			call(t, cs, "open_in_tui", map[string]any{"task": "1203455468597469"}, &out)
			res <- out
		}()
	}
	delivered, refused := 0, 0
	for range n {
		select {
		case o := <-res:
			switch {
			case o.Delivered:
				delivered++
			case o.Reason == "refused" && o.Detail == "too_many":
				refused++
			default:
				t.Errorf("%+v", o)
			}
		case <-time.After(20 * time.Second):
			t.Fatal("a call hung")
		}
	}
	if delivered != min(n, tuictl.MaxOpensPerMinute) || refused != n-delivered {
		t.Errorf("delivered %d, refused %d", delivered, refused)
	}
	_ = got
}
