package approval

import "testing"

// Where every event takes an approval of every state (Issue #387, design-state.md 2.5): ""
// is an event that does not happen in that state.
func TestNext(t *testing.T) {
	const no = State("")
	columns := []State{StateAwaiting, StateSending, StateHeld, StateFailed, StateDone, StateDiscarded, StateAbandoned, StateBuildFailed, ""}
	want := map[Event][9]State{
		EventApprove:       {StateSending, no, StateSending, StateSending},
		EventHold:          {StateHeld, StateHeld},
		EventHoldForParent: {StateHeld, StateHeld, StateHeld, StateHeld},
		EventFail:          {no, StateFailed},
		EventFinish:        {no, StateDone},
		EventDiscard:       {StateDiscarded, StateDiscarded, StateDiscarded, StateDiscarded},
		EventAbandon:       {StateAbandoned},
	}
	if len(want) != len(eventNames) || len(moves) != len(eventNames) {
		t.Errorf("%d lines of the test, %d of the table, %d events", len(want), len(moves), len(eventNames))
	}
	for ev, row := range want {
		for i, from := range columns {
			if to, ok := Next(ev, from); to != row[i] || ok != (row[i] != no) {
				t.Errorf("%s of one %q: %q, %v; want %q", ev, from, to, ok, row[i])
			}
		}
	}
	if to, ok := Next(Event(len(eventNames)), StateSending); ok || to != "" {
		t.Errorf("no event: %q, %v", to, ok)
	}
	for _, s := range columns { // what may be approved is said in two places
		if _, ok := Next(EventApprove, s); ok != s.Approvable() {
			t.Errorf("%q: approvable %v, approve happens %v", s, s.Approvable(), ok)
		}
	}
	if got := EventAbandon.String() + ", " + Event(-1).String() + ", " + Event(99).String(); got != "abandon, event -1, event 99" {
		t.Error(got)
	}
}
