package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/amasok/asagao/internal/domain/approval"
	"github.com/amasok/asagao/internal/domain/desk"
	"github.com/amasok/asagao/internal/domain/outbox"
)

// The one place that changes the state of an approval (Issue #387): by an event, to where
// the table of domain/approval (approval.Next) says it goes from the state it is in.
// outbox_move.go is the same for the entries.

// approvalCols are the columns written along with an approval's state (nil: left as it is).
type approvalCols struct {
	reason      *string
	finishedAt  *string
	fingerprint *string
	approvedBy  *string
	approvedAt  *string
	building    *int
}

// moveApprovalTx moves approval id as ev does, and writes c with it. moved is false when ev
// does not happen to an approval in its state, and when there is no such approval: nothing
// is written then.
func moveApprovalTx(ctx context.Context, tx *sql.Tx, id string, ev approval.Event, c approvalCols) (moved bool, err error) {
	var from approval.State
	err = tx.QueryRowContext(ctx, "SELECT state FROM approvals WHERE id = ?", id).Scan(&from)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	to, ok := approval.Next(ev, from)
	if !ok {
		return false, nil
	}
	set, args := []string{"state = ?"}, []any{to}
	for _, f := range []struct {
		col string
		v   *string
	}{{"reason", c.reason}, {"finished_at", c.finishedAt}, {"fingerprint", c.fingerprint}, {"approved_by", c.approvedBy}, {"approved_at", c.approvedAt}} {
		if f.v != nil {
			set, args = append(set, f.col+" = ?"), append(args, *f.v)
		}
	}
	if c.building != nil {
		set, args = append(set, "building = ?"), append(args, *c.building)
	}
	res, err := tx.ExecContext(ctx, "UPDATE approvals SET "+strings.Join(set, ", ")+" WHERE id = ? AND state = ?", append(args, id, from)...)
	if err != nil {
		return false, err
	}
	n, err := res.RowsAffected()
	return n == 1, err
}

// mustMoveApprovalTx is moveApprovalTx for a write that moves the entries too: it is an
// error (errOpState) when the approval does not move.
func mustMoveApprovalTx(ctx context.Context, tx *sql.Tx, id string, ev approval.Event, c approvalCols) error {
	moved, err := moveApprovalTx(ctx, tx, id, ev, c)
	if err == nil && !moved {
		err = fmt.Errorf("approval %s: %s: %w", id, ev, errOpState)
	}
	return err
}

// stopApprovalTx stops approval id by ev (held, failed) with reason, when ev happens to it,
// and puts its entries not sent back awaiting approval.
func stopApprovalTx(ctx context.Context, tx *sql.Tx, id string, ev approval.Event, reason string) error {
	if moved, err := moveApprovalTx(ctx, tx, id, ev, approvalCols{reason: &reason}); err != nil || !moved {
		return err
	}
	rows, err := tx.QueryContext(ctx, "SELECT id FROM outbox WHERE approval_id = ? AND "+stateSQL("state", outbox.Undelivered)+" ORDER BY id", id)
	if err != nil {
		return err
	}
	defer rows.Close()
	var ids []int64
	for rows.Next() {
		var op int64
		if err := rows.Scan(&op); err != nil {
			return err
		}
		ids = append(ids, op)
	}
	if err := rows.Err(); err != nil {
		return err
	}
	for _, op := range ids {
		if err := moveApprovalOpTx(ctx, tx, op, outbox.EventStop, opCols{}); err != nil {
			return err
		}
	}
	// its row, only now that its state changed (Issue #292, design 10 章); the reason stays out
	action := desk.ActionApprovalHeld
	if ev == approval.EventFail {
		action = desk.ActionApprovalFailed
	}
	return noteApprovalTx(ctx, tx, id, action, desk.BySystem, time.Time{})
}

// moveApprovalOpTx moves entry id of an approval, not sent, by ev (its approval stopped, or
// was approved), and writes c with it: no conflict is left. One that is being sent may be on
// its way: it is to be verified before it is sent again, unless sending it again is harmless
// (as recoverInterrupted does; marked, it would go without being compared with Asana). One
// that cannot be read is not taken for harmless.
func moveApprovalOpTx(ctx context.Context, tx *sql.Tx, id int64, ev outbox.Event, c opCols) error {
	op, err := getOpTx(ctx, tx, id)
	if op == nil {
		return err
	}
	if op.State == OpSending {
		safe := err == nil
		if safe {
			if safe, err = safeToResend(ctx, tx, *op); err != nil {
				return err
			}
		}
		if !safe {
			c.verify = new(true)
		}
	}
	c.conflict = new("{}")
	return mustMoveOpTx(ctx, tx, id, ev, c)
}
