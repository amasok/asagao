package outbox

import "slices"

// State is the state of an outbox entry (the outbox state column).
type State string

const (
	StatePending  State = "pending"
	StateConflict State = "conflict"
	StateFailed   State = "failed"
	// StateSending is the state of an entry while Push is sending it.
	StateSending State = "sending"
	// StateAwaitingApproval is the state of an entry of an approval not approved yet
	// (Issue #246): no push sends it, and the counts of the outbox leave it out.
	StateAwaitingApproval State = "awaiting_approval"
	// StateSent is the state of an entry of an approval sent, kept until its approval ends.
	StateSent State = "sent"
)

// States are all of them, as an entry goes through them.
var States = []State{StatePending, StateSending, StateConflict, StateFailed, StateAwaitingApproval, StateSent}

// StateSet is a set of states: which entries something is about. The ones with a name are
// below; the store's SQL is made from them (stateSQL). A set lists the states in it, never
// those left out: for a state added, each is decided (state_test.go).
type StateSet []State

// Has reports whether st is in s.
func (s StateSet) Has(st State) bool { return slices.Contains(s, st) }

var (
	// Reapplied are the entries applied again over what a pull stored: not one failed (the
	// other place's value is shown), nor one sent (it has it).
	Reapplied = StateSet{StatePending, StateSending, StateConflict, StateAwaitingApproval}
	// Undelivered are the entries whose change is not in its place yet, whatever keeps it.
	Undelivered = StateSet{StatePending, StateSending, StateConflict, StateFailed, StateAwaitingApproval}
	// Waiting are the entries counted as still to be sent.
	Waiting = StateSet{StatePending, StateSending}
	// Marked are the entries that mark what they change as unsent in a list: a failed one
	// too, not one awaiting approval, which has a mark of its own.
	Marked = StateSet{StatePending, StateSending, StateConflict, StateFailed}
	// Overlaid are the entries whose value is shown as the field's: not one awaiting
	// approval, which the user has not accepted.
	Overlaid = StateSet{StatePending, StateSending, StateConflict}
	// Foldable are the entries a later change of the same thing is folded into.
	Foldable = StateSet{StatePending, StateConflict}
	// NotSending are the entries that may be dropped: a push has not got them in hand.
	NotSending = StateSet{StatePending, StateConflict, StateFailed, StateAwaitingApproval, StateSent}
)
