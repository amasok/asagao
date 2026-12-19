//go:build unix

package mcpserver

import (
	"strings"
	"testing"

	"github.com/amasok/asagao/internal/tuictl"
)

// approvals and approvals_lane (Issue #303 design.md 6.2): the list of the approvals,
// filtered by approvals_lane, else by the server's lane (asagao mcp --lane), else as the
// TUI has it; alone.
func TestOpenInTUIApprovals(t *testing.T) {
	dir := tuiSockDir(t)
	got := fakeTUI(t, dir, "", true, tuictl.StateHeld)
	cs := connectEn(t, openServer(t, dir))
	for _, c := range []struct {
		args map[string]any
		want tuictl.Request
	}{
		{map[string]any{"approvals": true}, tuictl.Request{Approvals: true}},
		{map[string]any{"approvals": true, "approvals_lane": "prj-b"}, tuictl.Request{Approvals: true, ApprovalsLane: "prj-b"}},
		{map[string]any{"approvals_lane": "prj-b"}, tuictl.Request{Approvals: true, ApprovalsLane: "prj-b"}},
	} {
		if res := call(t, cs, "open_in_tui", c.args, nil); res.IsError {
			t.Fatalf("%v: %s", c.args, toolError(res))
		}
		r := received(t, got)
		r.V, r.Op, r.From = 0, "", ""
		if r != c.want {
			t.Errorf("%v: handed %+v (want %+v)", c.args, r, c.want)
		}
	}
	for _, args := range []map[string]any{
		{"approvals": true, "task": "1203455468597469"},
		{"approvals": true, "project": "窓口改善"},
		{"approvals_lane": "prj-b", "view": "今週"},
		{"approvals": true, "approval": "apv_abcdefghijklmnopqrst"},
		{"approvals_lane": "prj-b", "approval": "apv_abcdefghijklmnopqrst"},
		{"approvals": true, "approvals_lane": "a/b"},
		{"approvals": true, "approvals_lane": "a\x1b[2J"},
		{"approvals": true, "approvals_lane": strings.Repeat("a", 65)},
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

	// the server's lane is the default; approvals_lane goes first
	s := openServer(t, dir)
	s.Lane = "prj-a"
	cs2 := connect(t, s)
	if res := call(t, cs2, "open_in_tui", map[string]any{"approvals": true}, nil); res.IsError {
		t.Fatal(toolError(res))
	}
	if r := received(t, got); !r.Approvals || r.ApprovalsLane != "prj-a" {
		t.Errorf("handed %+v", r)
	}
	if res := call(t, cs2, "open_in_tui", map[string]any{"approvals": true, "approvals_lane": "prj-b"}, nil); res.IsError {
		t.Fatal(toolError(res))
	}
	if r := received(t, got); r.ApprovalsLane != "prj-b" {
		t.Errorf("handed %+v", r)
	}
}
