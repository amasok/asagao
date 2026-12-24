package approval

import "fmt"

// Event is something that happens to an approval and moves it to another state (Next). Its
// entries move with it, by the events of domain/outbox. What else has to hold (its call
// ended, its batch is built, the push lock is held) is the store's to check: it is not a
// matter of the state.
type Event int

const (
	// EventApprove: the user approved it.
	EventApprove Event = iota
	// EventHold: a check before sending stopped it.
	EventHold
	// EventHoldForParent: a delete it has was taken back, a subtask being under the task
	// again. One stopped already is held for that now.
	EventHoldForParent
	// EventFail: the other place refused one of its entries, or one is gone.
	EventFail
	// EventFinish: all of its entries are sent.
	EventFinish
	// EventDiscard: the user threw it away.
	EventDiscard
	// EventAbandon: its batch was taken back before it was finished. Taking back its entries
	// must not hold it first (EventHoldForParent): a batch has no deletes, so it does not.
	// One that could would need StateHeld here.
	EventAbandon
)

var eventNames = [...]string{"approve", "hold", "hold for parent", "fail", "finish", "discard", "abandon"}

func (e Event) String() string {
	if e < 0 || int(e) >= len(eventNames) {
		return fmt.Sprintf("event %d", int(e))
	}
	return eventNames[e]
}

// moves are the states each event happens in, and where it takes the approval. Nothing
// happens to one that is done, discarded or abandoned.
var moves = map[Event]struct {
	from []State
	to   State
}{
	EventApprove:       {[]State{StateAwaiting, StateHeld, StateFailed}, StateSending},
	EventHold:          {[]State{StateAwaiting, StateSending}, StateHeld},
	EventHoldForParent: {[]State{StateAwaiting, StateSending, StateHeld, StateFailed}, StateHeld},
	EventFail:          {[]State{StateSending}, StateFailed},
	EventFinish:        {[]State{StateSending}, StateDone},
	EventDiscard:       {[]State{StateAwaiting, StateSending, StateHeld, StateFailed}, StateDiscarded},
	EventAbandon:       {[]State{StateAwaiting}, StateAbandoned},
}

// Next is the state ev takes an approval in state from to; ok is false when ev does not
// happen to one in that state, which is then left as it is.
func Next(ev Event, from State) (to State, ok bool) {
	m := moves[ev]
	for _, s := range m.from {
		if s == from {
			return m.to, true
		}
	}
	return "", false
}
