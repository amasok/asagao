package approval

// State is where an approval is (the approvals state column, and the state of the lists).
// An outbox entry of an approval is outbox.StateAwaitingApproval until it is approved. An
// approved one is sending until all of its entries are sent (done), or a check stops it
// (held) or Asana refuses it (failed).
type State string

const (
	StateAwaiting  State = "awaiting_approval"
	StateSending   State = "sending"
	StateHeld      State = "held"
	StateFailed    State = "failed"
	StateDone      State = "done"
	StateDiscarded State = "discarded"
	// StateAbandoned is an approval whose batch was taken back before it was finished (a
	// write of it was refused, or it was left being built): its entries are gone, its row is
	// kept so that its ID is never made again (design-batch.md 3 章).
	StateAbandoned State = "abandoned"
	// StateBuildFailed is how the lists show an approval whose batch could not be taken back
	// by itself (Build = BuildFailed): it cannot be approved, only discarded. It is never the
	// state column.
	StateBuildFailed State = "build_failed"
)

// Approvable reports whether an approval in s may be approved (again): it awaits, is held
// or failed. Its call must have ended too (Choosable), and its batch be built.
func (s State) Approvable() bool {
	switch s {
	case StateAwaiting, StateHeld, StateFailed:
		return true
	}
	return false
}

// Listed reports whether an approval in s is one the lists count: one that has not ended,
// a batch that failed to be built among them.
func (s State) Listed() bool {
	return s.Approvable() || s == StateSending || s == StateBuildFailed
}

// Choosable reports whether an approval as a list has it may be shown to approve or
// discard: its call ended (sealed), and it is Approvable (not sending, done nor discarded).
func Choosable(s State, sealed bool) bool { return sealed && s.Approvable() }
