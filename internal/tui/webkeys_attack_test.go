package tui

import (
	"errors"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
)

// Attack tests of the passkeys' screen (Issue #247 stage 2).

// The browser could not be opened: the server just started is stopped, nothing is saved.
func TestWebKeysAttackOpenFailureStopsTheServer(t *testing.T) {
	f := newWKFixture(t, true)
	f.m.deps.OpenLoopback = func(string) error { return errors.New("no display") }
	f.key("!")
	f.step(f.press("P"))
	f.step(f.press("a"))
	waitClosed(t, f.reg.closed)
	if f.m.wk == nil || f.m.wk.reg != nil || f.creds.count() != 0 {
		t.Fatalf("wk %+v", f.m.wk)
	}
	// y after it saves nothing
	f.clock.add(webSettle)
	f.run(f.press("y"))
	if f.creds.count() != 0 {
		t.Fatal("saved")
	}
}

// y before the key was received (still waiting) saves nothing; other keys are not y.
func TestWebKeysAttackYBeforeTheKey(t *testing.T) {
	f := newWKFixture(t, true)
	f.key("!")
	f.step(f.press("P"))
	f.step(f.press("a"))
	f.clock.add(webSettle)
	for _, k := range []string{"y", "Y", "enter", " ", "a"} {
		f.press(k)
	}
	if f.creds.count() != 0 || f.regr.started != 1 {
		t.Fatalf("saved %d, started %d", f.creds.count(), f.regr.started)
	}
}

// A key press other than y (Y, enter, space) never saves the key received.
func TestWebKeysAttackOnlyLowerYSaves(t *testing.T) {
	f := newWKFixture(t, true)
	f.receive()
	f.clock.add(webSettle)
	for _, k := range []string{"Y", " ", "z", "j"} {
		if cmd := f.press(k); cmd != nil {
			f.step(cmd)
		}
	}
	_, cmd := f.m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	if cmd != nil {
		f.step(cmd)
	}
	if f.creds.count() != 0 {
		t.Fatal("saved by another key")
	}
}

// y just before the settle time ends is refused; at the time it saves (boundary).
func TestWebKeysAttackSettleBoundary(t *testing.T) {
	f := newWKFixture(t, true)
	f.receive()
	f.clock.add(webSettle - 1)
	if cmd := f.press("y"); cmd != nil || f.creds.count() != 0 {
		t.Fatal("y one nanosecond early was accepted")
	}
	f.clock.add(1)
	f.step(f.step(f.press("y")))
	if f.creds.count() != 1 {
		t.Fatalf("saved %d", f.creds.count())
	}
}

// y twice saves once.
func TestWebKeysAttackYTwiceSavesOnce(t *testing.T) {
	f := newWKFixture(t, true)
	f.receive()
	f.clock.add(webSettle)
	cmd := f.press("y")
	if again := f.press("y"); again != nil {
		f.step(again)
	}
	f.step(f.step(cmd))
	if f.creds.adds != 1 {
		t.Fatalf("saved %d times", f.creds.adds)
	}
}

// Messages of a screen closed (a stale registration) do not save or reopen anything.
func TestWebKeysAttackStaleReceivedAfterClose(t *testing.T) {
	f := newWKFixture(t, true)
	f.key("!")
	f.step(f.press("P"))
	next := f.step(f.press("a")) // started: waits for the key
	_, cmd := f.m.Update(tea.KeyPressMsg{Code: tea.KeyEscape})
	f.step(cmd)
	waitClosed(t, f.reg.closed)
	f.step(next) // the key arrives after the screen was left
	f.clock.add(webSettle)
	f.run(f.press("y"))
	if f.creds.count() != 0 {
		t.Fatal("saved from a closed registration")
	}
	if s := f.screen(); strings.Contains(s, "受け付けました") {
		t.Fatalf("the stale key is shown:\n%s", s)
	}
}
