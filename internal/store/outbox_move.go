package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"

	"github.com/amasok/asagao/internal/domain/outbox"
)

// The one place that changes the state of an outbox entry (Issue #387): by an event, to
// where the table of domain/outbox (outbox.Next) says it goes from the state it is in.

// errOpState is the error of a write that needs an entry to move, and is of one whose state
// the event does not happen in: nothing of the write is kept.
var errOpState = errors.New("not in a state for it")

// opCols are the columns written along with the state (nil: left as it is).
type opCols struct {
	verify     *bool
	attempts   *int
	sentAt     *string // when it was first sent (since it was last known not to be there)
	lastSentAt *string
	lastError  *string
	conflict   *string // JSON
}

// moveOpTx moves entry id as ev does, and writes c with it. moved is false when ev does not
// happen to an entry in its state, and when there is no such entry (discarded while it was
// being sent): nothing is written then, c neither.
func moveOpTx(ctx context.Context, tx *sql.Tx, id int64, ev outbox.Event, c opCols) (moved bool, err error) {
	var from outbox.State
	err = tx.QueryRowContext(ctx, "SELECT state FROM outbox WHERE id = ?", id).Scan(&from)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	to, ok := outbox.Next(ev, from)
	if !ok {
		return false, nil
	}
	set, args := []string{"state = ?"}, []any{to}
	add := func(col string, v any) { set, args = append(set, col+" = ?"), append(args, v) }
	if c.verify != nil {
		add("verify", *c.verify)
	}
	if c.attempts != nil {
		add("attempts", *c.attempts)
	}
	if c.sentAt != nil {
		add("sent_at", *c.sentAt)
	}
	if c.lastSentAt != nil {
		add("last_sent_at", *c.lastSentAt)
	}
	if c.lastError != nil {
		add("last_error", *c.lastError)
	}
	if c.conflict != nil {
		add("conflict", *c.conflict)
	}
	// (the state read: the transaction holds the write lock from its start, so it is still
	// that one)
	res, err := tx.ExecContext(ctx, "UPDATE outbox SET "+strings.Join(set, ", ")+" WHERE id = ? AND state = ?", append(args, id, from)...)
	if err != nil {
		return false, err
	}
	n, err := res.RowsAffected()
	return n == 1, err
}

// mustMoveOpTx is moveOpTx for a write that rewrites more of the entry than its state: it is
// an error (errOpState) when the entry does not move.
func mustMoveOpTx(ctx context.Context, tx *sql.Tx, id int64, ev outbox.Event, c opCols) error {
	moved, err := moveOpTx(ctx, tx, id, ev, c)
	if err == nil && !moved {
		err = fmt.Errorf("outbox entry %d: %s: %w", id, ev, errOpState)
	}
	return err
}

// moveOp is moveOpTx in a transaction of its own.
func (s *Store) moveOp(ctx context.Context, id int64, ev outbox.Event, c opCols) error {
	return s.tx(ctx, func(tx *sql.Tx) error {
		_, err := moveOpTx(ctx, tx, id, ev, c)
		return err
	})
}

// moveSavedTx moves the entry saveOp is about to write to op.State, by ev. One already in
// that state stays there, unless always is set (saveOpAs): then ev has to happen to it. An
// entry that is gone is left to the write, which finds nothing to change.
func moveSavedTx(ctx context.Context, tx *sql.Tx, op *Op, ev outbox.Event, always bool) error {
	var from outbox.State
	err := tx.QueryRowContext(ctx, "SELECT state FROM outbox WHERE id = ?", op.ID).Scan(&from)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	if from == op.State && !always {
		return nil
	}
	if to, ok := outbox.Next(ev, from); !ok || to != op.State {
		return fmt.Errorf("outbox entry %d: %s from %s to %s: %w", op.ID, ev, from, op.State, errOpState)
	}
	return mustMoveOpTx(ctx, tx, op.ID, ev, opCols{})
}
