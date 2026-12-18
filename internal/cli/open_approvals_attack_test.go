package cli

import (
	"strings"
	"testing"

	"github.com/amasok/asagao/internal/tuictl"
)

// Attacks on asagao open --lane / --approvals / --approvals-lane (Issue #303).

// The old --name is gone (no alias), and --lane goes with --approvals-lane as two
// different things: the TUI chosen, and the filter asked for.
func TestOpenApprovalsAttackNameGoneAndLaneSplit(t *testing.T) {
	dir, store := openEnv(t)
	if _, errOut, code := runSplit(t, testWiring(), "open", "--name", "prj-a", "--approvals"); code == 0 {
		t.Errorf("--name still works: %q", errOut)
	}
	if _, errOut, code := runSplit(t, testWiring(), "open", "--lane", "prj-a", "--approvals-lane", "prj-b", "--to", "1"); code != 1 {
		t.Errorf("--lane with --to: code %d %q", code, errOut)
	}
	f := runFakeTUI(t, dir, store, "prj-a", "/", true)
	if _, errOut, code := runSplit(t, testWiring(), "open", "--lane", "prj-a", "--approvals-lane", "prj-b"); code != 0 {
		t.Fatalf("code %d %q", code, errOut)
	}
	got := f.requests()
	if len(got) != 1 || !got[0].Approvals || got[0].ApprovalsLane != "prj-b" {
		t.Fatalf("handed %+v", got)
	}
	// a TUI that is not of the lane asked for is never handed it
	if _, _, code := runSplit(t, testWiring(), "open", "--lane", "prj-zzz", "--approvals"); code == 0 {
		t.Error("handed to a TUI of another lane")
	}
	if n := len(f.requests()); n != 1 {
		t.Errorf("the TUI of prj-a was handed %d", n)
	}
}

// Malformed lanes (control characters, long, "..") are refused before any socket, in --lane
// as in --approvals-lane, and their text does not reach the error as a control.
func TestOpenApprovalsAttackBadLanes(t *testing.T) {
	dir, store := openEnv(t)
	f := runFakeTUI(t, dir, store, "", "/", true)
	for _, lane := range []string{"..", "../x", "a\nb", "a\x1b]0;x\x07", strings.Repeat("a", 65), "a b", "-a", "é", "a‮b", "a\x00"} {
		for _, args := range [][]string{
			{"open", "--approvals", "--approvals-lane", lane},
			{"open", "--approvals-lane", lane},
			{"open", "--approvals", "--lane", lane},
		} {
			_, errOut, code := runSplit(t, testWiring(), args...)
			if code == 0 {
				t.Errorf("%q: accepted", args)
			}
			if strings.Contains(errOut, "\x1b") || strings.Contains(errOut, "\x07") {
				t.Errorf("%q: control characters in the error %q", args, errOut)
			}
		}
	}
	if n := len(f.requests()); n != 0 {
		t.Errorf("a refused request reached the TUI: %d", n)
	}
}

// A refused or unknown answer of the TUI is told for approvals; success states pass.
func TestOpenApprovalsAttackStates(t *testing.T) {
	dir, store := openEnv(t)
	f := runFakeTUI(t, dir, store, "prj-a", "/", true)
	for _, state := range []string{tuictl.StateHeld, tuictl.StateOpened} {
		f.mu.Lock()
		f.state = state
		f.mu.Unlock()
		if _, errOut, code := runSplit(t, testWiring(), "open", "--lane", "prj-a", "--approvals"); code != 0 {
			t.Errorf("%s: code %d %q", state, code, errOut)
		}
	}
	f.mu.Lock()
	f.state = tuictl.ErrBadTarget
	f.mu.Unlock()
	_, errOut, code := runSplit(t, testWiring(), "open", "--lane", "prj-a", "--approvals")
	if code == 0 || !strings.Contains(errOut, "prj-a") {
		t.Errorf("code %d %q", code, errOut)
	}
}
