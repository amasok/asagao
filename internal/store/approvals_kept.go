package store

import (
	"context"
	"database/sql"
	"errors"
	"maps"
	"strconv"

	"github.com/amasok/asagao/internal/domain/approval"
	"github.com/amasok/asagao/internal/termsafe"
)

// What the cache showed that an entry of an approval does not hold, kept while a person
// changes the approval to be shown again (Issue #407; approval.Edits.Kept). It is not in
// the entry's base: the base is in the approval's fingerprint and in what is signed.

// keeper is how a kind keeps what its entries do not hold.
type keeper struct {
	// read puts in kept (what was kept of op before) what the cache shows now of what op
	// changes that op does not hold, by names of the kind's own. It is read before op is
	// shown, and before it is undone.
	read func(ctx context.Context, tx *sql.Tx, op Op, kept map[string]any) error
	// show shows kept again where the cache lost it, once op is undone (undone) or shown
	// again. It leaves alone what the cache knows, and may note in kept what it showed.
	show func(ctx context.Context, tx *sql.Tx, op Op, kept map[string]any, undone bool) error
}

// kept is what is kept of entry seq (nil: nothing).
func (a editedApproval) kept(seq int) map[string]any { return a.edits.Kept[strconv.Itoa(seq)] }

// keep keeps kept of entry seq in place of what was (written with a's edits). A change of
// the user's own is of no approval (ReplaceOp): nothing is kept of it.
func (a editedApproval) keep(seq int, kept map[string]any) {
	switch {
	case a.edits.Kept == nil:
	case len(kept) == 0:
		delete(a.edits.Kept, strconv.Itoa(seq))
	default:
		a.edits.Kept[strconv.Itoa(seq)] = kept
	}
}

// readKeptTx is had, kept of entry op before, with what the cache shows of it now.
func readKeptTx(ctx context.Context, tx *sql.Tx, op Op, had map[string]any) (map[string]any, error) {
	out := maps.Clone(had)
	if out == nil {
		out = map[string]any{}
	}
	if k := entryEditors[op.Kind].keeper; k != nil {
		if err := k.read(ctx, tx, op, out); err != nil {
			return nil, err
		}
	}
	return out, nil
}

// showKeptTx shows kept, of entry op, again (keeper.show).
func showKeptTx(ctx context.Context, tx *sql.Tx, op Op, kept map[string]any, undone bool) error {
	k := entryEditors[op.Kind].keeper
	if k == nil || len(kept) == 0 {
		return nil
	}
	return k.show(ctx, tx, op, kept, undone)
}

// keptOfTx is what is kept of the entries of approval id, by seq.
func keptOfTx(ctx context.Context, tx *sql.Tx, id string) (map[string]map[string]any, error) {
	var raw string
	err := tx.QueryRowContext(ctx, "SELECT edits FROM approvals WHERE id = ?", id).Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	return approval.ParseEdits(raw, termsafe.Unmarshal).Kept, err
}
