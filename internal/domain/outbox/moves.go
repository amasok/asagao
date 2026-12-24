package outbox

import "fmt"

// Event is something that happens to an outbox entry and may move it to another state
// (Next). Two kinds of them look at the state the entry is in differently:
//
//   - What starts a send, or takes back one that did not go, happens in the one state it is
//     meant for only.
//   - What records something that already happened in the other place (it arrived, or it may
//     have) is never lost because the entry is in another state than expected: its approval
//     may have been stopped, or approved again, while it was on its way. A record lost there
//     is a change sent twice later.
type Event int

const (
	// EventBegin: a push takes the entry to send it.
	EventBegin Event = iota
	// EventRelease: it was not sent after all.
	EventRelease
	// EventRecover: the push that was sending it died (the store has it verified unless
	// sending it again is harmless).
	EventRecover
	// EventUnsure: it may or may not have arrived; it is to be verified.
	EventUnsure
	// EventArrive: an entry of an approval arrived.
	EventArrive
	// EventFollow: what the entry creates was made, and the entry becomes its next step
	// (outside approvals only).
	EventFollow
	// EventDiffer: the other place has another value than the entry was based on.
	EventDiffer
	// EventRefuse: the other place refused it, or it cannot be sent.
	EventRefuse
	// EventShrink: part of it was withdrawn while sending; the rest is to be sent.
	EventShrink
	// EventRequeue: the user retries, corrects or adds to it.
	EventRequeue
	// EventApprove: the user approved its approval.
	EventApprove
	// EventStop: its approval stopped (held or failed).
	EventStop
)

var eventNames = [...]string{"begin", "release", "recover", "unsure", "arrive", "follow", "differ", "refuse",
	"shrink", "requeue", "approve", "stop"}

// Events are all of them.
var Events = func() []Event {
	all := make([]Event, len(eventNames))
	for i := range all {
		all[i] = Event(i)
	}
	return all
}()

func (e Event) String() string {
	if e < 0 || int(e) >= len(eventNames) {
		return fmt.Sprintf("event %d", int(e))
	}
	return eventNames[e]
}

// moves are where each event takes an entry, by the state it is in. A state not listed is
// one the event does not happen in. One that leads to itself is an event recorded in the
// entry's other columns.
var moves = map[Event]map[State]State{
	EventBegin:   {StatePending: StateSending},
	EventRelease: {StateSending: StatePending},
	EventRecover: {StateSending: StatePending},
	EventUnsure: {
		StatePending:          StatePending,
		StateSending:          StatePending,
		StateConflict:         StateConflict,
		StateFailed:           StateFailed,
		StateAwaitingApproval: StateAwaitingApproval,
	},
	EventArrive: {
		StatePending:          StateSent,
		StateSending:          StateSent,
		StateConflict:         StateSent,
		StateFailed:           StateSent,
		StateAwaitingApproval: StateSent,
		StateSent:             StateSent,
	},
	EventFollow: {
		StatePending:  StatePending,
		StateSending:  StatePending,
		StateConflict: StatePending,
		StateFailed:   StatePending,
	},
	EventDiffer: {
		StatePending:          StateConflict,
		StateSending:          StateConflict,
		StateConflict:         StateConflict,
		StateAwaitingApproval: StateConflict,
	},
	EventRefuse: {
		StatePending:          StateFailed,
		StateSending:          StateFailed,
		StateConflict:         StateFailed,
		StateFailed:           StateFailed,
		StateAwaitingApproval: StateFailed,
	},
	EventShrink: {StateSending: StatePending},
	EventRequeue: {
		StatePending:  StatePending,
		StateConflict: StatePending,
		StateFailed:   StatePending,
	},
	EventApprove: {
		StatePending:          StatePending,
		StateSending:          StatePending,
		StateConflict:         StatePending,
		StateFailed:           StatePending,
		StateAwaitingApproval: StatePending,
	},
	EventStop: {
		StatePending:          StateAwaitingApproval,
		StateSending:          StateAwaitingApproval,
		StateConflict:         StateAwaitingApproval,
		StateFailed:           StateAwaitingApproval,
		StateAwaitingApproval: StateAwaitingApproval,
	},
}

// Next is the state ev takes an entry in state from to; ok is false when ev does not happen
// to an entry in that state, which is then left as it is.
func Next(ev Event, from State) (to State, ok bool) {
	to, ok = moves[ev][from]
	return to, ok
}
