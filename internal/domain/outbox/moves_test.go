package outbox

import "testing"

// Where every event takes an entry of every state (Issue #387, design-state.md 2.2): "" is
// an event that does not happen in that state.
func TestNext(t *testing.T) {
	const (
		p, s, c, f, a, d = StatePending, StateSending, StateConflict, StateFailed, StateAwaitingApproval, StateSent
		no               = State("")
	)
	columns := []State{p, s, c, f, a, d}
	want := map[Event][6]State{
		//             pending, sending, conflict, failed, awaiting_approval, sent
		EventBegin:   {s, no, no, no, no, no},
		EventRelease: {no, p, no, no, no, no},
		EventRecover: {no, p, no, no, no, no},
		EventUnsure:  {p, p, c, f, a, no},
		EventArrive:  {d, d, d, d, d, d},
		EventFollow:  {p, p, p, p, no, no},
		EventDiffer:  {c, c, c, no, c, no},
		EventRefuse:  {f, f, f, f, f, no},
		EventShrink:  {no, p, no, no, no, no},
		EventRequeue: {p, no, p, p, no, no},
		EventApprove: {p, p, p, p, p, no},
		EventStop:    {a, a, a, a, a, no},
	}
	if len(columns) != len(States) || len(want) != len(Events) || len(moves) != len(Events) {
		t.Errorf("%d columns of %d states, %d (%d) lines of %d events", len(columns), len(States), len(want), len(moves), len(Events))
	}
	for _, ev := range Events {
		row, ok := want[ev]
		if !ok {
			t.Errorf("%s is not in the table", ev)
			continue
		}
		for i, from := range columns {
			if to, ok := Next(ev, from); to != row[i] || ok != (row[i] != no) {
				t.Errorf("%s of an entry %s: %q, %v; want %q", ev, from, to, ok, row[i])
			}
		}
	}
	for _, from := range []State{"", "new"} {
		if to, ok := Next(EventArrive, from); ok || to != "" {
			t.Errorf("state %q: %q, %v", from, to, ok)
		}
	}
	if to, ok := Next(Event(len(Events)), StatePending); ok || to != "" {
		t.Errorf("no event: %q, %v", to, ok)
	}
}

func TestEventNames(t *testing.T) {
	if n := int(EventStop) + 1; n != len(Events) {
		t.Errorf("%d events, %d names", n, len(Events))
	}
	if got := EventStop.String() + ", " + Event(-1).String() + ", " + Event(99).String(); got != "stop, event -1, event 99" {
		t.Error(got)
	}
}
