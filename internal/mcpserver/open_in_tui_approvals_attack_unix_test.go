//go:build unix

package mcpserver

import (
	"strings"
	"testing"

	"github.com/amasok/asagao/internal/tuictl"
)

// Attacks on open_in_tui's lane / approvals / approvals_lane (Issue #303).

// lane picks the TUI and approvals_lane the filter: they are two things, and the old name
// is not taken as a lane.
func TestOpenInTUIApprovalsAttackLaneSplit(t *testing.T) {
	dir := tuiSockDir(t)
	got := fakeTUI(t, dir, "prj-a", true, tuictl.StateOpened)
	cs := connectEn(t, openServer(t, dir))
	if res := call(t, cs, "open_in_tui", map[string]any{"lane": "prj-a", "approvals": true, "approvals_lane": "prj-b"}, nil); res.IsError {
		t.Fatal(toolError(res))
	}
	if r := received(t, got); !r.Approvals || r.ApprovalsLane != "prj-b" {
		t.Errorf("handed %+v", r)
	}
	// a TUI of another lane is never handed it
	res := call(t, cs, "open_in_tui", map[string]any{"lane": "prj-zzz", "approvals": true}, nil)
	if res.IsError {
		t.Logf("refused: %s", toolError(res))
	}
	nothingReceived(t, got)
	// lane and to_pid are exclusive, also with approvals
	if res := call(t, cs, "open_in_tui", map[string]any{"lane": "prj-a", "to_pid": 1, "approvals": true}, nil); !res.IsError {
		t.Error("lane with to_pid was not refused")
	}
	nothingReceived(t, got)
}

// A server's lane that is not a valid lane (never set by the CLI, but a Server built
// directly) is not handed on as a filter.
func TestOpenInTUIApprovalsAttackServerLaneInvalid(t *testing.T) {
	dir := tuiSockDir(t)
	got := fakeTUI(t, dir, "", true, tuictl.StateOpened)
	s := openServer(t, dir)
	s.Lane = "a\x1b[31m"
	cs := connectEn(t, s)
	if res := call(t, cs, "open_in_tui", map[string]any{"approvals": true}, nil); res.IsError {
		t.Fatal(toolError(res))
	}
	if r := received(t, got); r.ApprovalsLane != "" {
		t.Errorf("handed the invalid lane %q", r.ApprovalsLane)
	}
}

// Malformed lanes in lane and approvals_lane are refused with no control character in the
// error, and nothing reaches the TUI.
func TestOpenInTUIApprovalsAttackBadLanes(t *testing.T) {
	dir := tuiSockDir(t)
	got := fakeTUI(t, dir, "", true, tuictl.StateOpened)
	cs := connectEn(t, openServer(t, dir))
	for _, lane := range []string{"..", "../x", "a\nb", "a\x1b]0;x\x07", strings.Repeat("a", 65), "a b", "é", "a‮b"} {
		for _, args := range []map[string]any{
			{"approvals": true, "approvals_lane": lane},
			{"approvals_lane": lane},
			{"approvals": true, "lane": lane},
		} {
			res := call(t, cs, "open_in_tui", args, nil)
			if !res.IsError {
				t.Errorf("%q: not refused", args)
				continue
			}
			if msg := toolError(res); strings.ContainsAny(msg, "\x1b\x07") {
				t.Errorf("%q: control characters in %q", args, msg)
			}
		}
	}
	nothingReceived(t, got)
}
