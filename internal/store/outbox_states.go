package store

import (
	"context"
	"strings"

	"github.com/amasok/asagao/internal/domain/outbox"
)

// The conditions on the outbox's state column. They are made here only, from the sets of
// domain/outbox (outbox.Reapplied, …): the store's other files write no state's name in
// their SQL (archtest, Issue #387), so that which entries a query takes is said by a set's
// name, and a state added is decided in one place.

// stateSQL is the condition that column col ("state", "o.state") is one of s. The names are
// written in it, not bound: they are constants.
func stateSQL(col string, s outbox.StateSet) string {
	var b strings.Builder
	b.WriteString(col + " IN (")
	for i, st := range s {
		if i > 0 {
			b.WriteString(", ")
		}
		b.WriteString("'" + string(st) + "'")
	}
	b.WriteString(")")
	return b.String()
}

// stateIn is the condition on the state of the entries a lookup folds into: s, or, for a
// call whose writes wait for approval, its entries' state (they are never pending,
// conflicted or failed).
func stateIn(ctx context.Context, s outbox.StateSet) string {
	if mode, _, _ := approvalModeOf(ctx); mode == modeQueue {
		s = outbox.StateSet{outbox.StateAwaitingApproval}
	}
	return stateSQL("state", s)
}
