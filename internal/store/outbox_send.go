package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/amasok/asagao/internal/asana/model"
	"github.com/amasok/asagao/internal/domain/approval"
	"github.com/amasok/asagao/internal/domain/outbox"
	"github.com/amasok/asagao/internal/readmodel"
)

// Sending outbox entries (used by sync.Push).
//
// An entry goes pending → sending (BeginSend) → removed (Complete*) once Asana accepted it.
// Each Complete* method updates the local tables with Asana's response and removes the
// entry in one transaction, so a crash can never leave a sent entry queued (which would
// send it again) or a removed entry whose local gids were not replaced.
//
// Sometimes we cannot tell whether Asana applied an entry: a 5xx answer, a dropped
// connection, or a process that died while the entry was "sending". Sending it again is
// harmless for most entries, but would duplicate a create (task, comment, attachment,
// status update, tag). Such an entry goes back to pending with verify set: the next Push
// first looks in Asana for what it would have created since sent_at, and either records
// that (no resend) or sends it again. Only when Asana cannot tell (e.g. several candidates)
// is the entry marked failed for the user (sync's ambiguousMessage).

// OpSending is the state of an entry while Push is sending it (outbox.StateSending).
const OpSending = outbox.StateSending

// ErrOpSending is returned when an entry that is being sent is retried or discarded (an
// alias of readmodel.ErrOpSending, so that internal/app can match it).
var ErrOpSending = readmodel.ErrOpSending

// BeginSend marks a pending entry as being sent at now. It returns false if the entry is no
// longer pending (sent, discarded or resolved by someone else in the meantime). An entry
// being verified keeps its first sent_at, so the check looks back far enough.
func (s *Store) BeginSend(ctx context.Context, id int64, now time.Time) (begun bool, err error) {
	err = s.tx(ctx, func(tx *sql.Tx) error {
		var verify bool
		var sentAt string
		if err := scanIfAny(tx.QueryRowContext(ctx, "SELECT verify, sent_at FROM outbox WHERE id = ?", id), &verify, &sentAt); err != nil {
			return err
		}
		if !verify || sentAt == "" {
			sentAt = formatTime(now)
		}
		begun, err = moveOpTx(ctx, tx, id, outbox.EventBegin, opCols{sentAt: &sentAt})
		return err
	})
	return begun && err == nil, err
}

// CountAttempt records that entry id is about to be sent (attempts counts requests that
// may have reached Asana; see sync.maxSendAttempts).
func (s *Store) CountAttempt(ctx context.Context, id int64, now time.Time) error {
	_, err := s.exec(ctx, "UPDATE outbox SET attempts = attempts + 1, last_sent_at = ? WHERE id = ?", formatTime(now), id)
	return err
}

// ReleaseNotSent puts back an entry whose request never left (no connection): the attempt
// counted for it is taken back.
func (s *Store) ReleaseNotSent(ctx context.Context, id int64) error {
	return s.tx(ctx, func(tx *sql.Tx) error { return releaseCountedTx(ctx, tx, id, opCols{}) })
}

// releaseCountedTx puts back entry id, not sent, takes back the attempt counted for it, and
// writes c with it.
func releaseCountedTx(ctx context.Context, tx *sql.Tx, id int64, c opCols) error {
	var attempts int
	if err := scanIfAny(tx.QueryRowContext(ctx, "SELECT attempts FROM outbox WHERE id = ?", id), &attempts); err != nil {
		return err
	}
	c.attempts = new(max(0, attempts-1))
	_, err := moveOpTx(ctx, tx, id, outbox.EventRelease, c)
	return err
}

// ReleaseOp puts an entry that was not sent (e.g. we are offline) back in the queue.
func (s *Store) ReleaseOp(ctx context.Context, id int64) error {
	return s.moveOp(ctx, id, outbox.EventRelease, opCols{})
}

// CancelSend takes back a BeginSend of entry id nothing was sent after (the entry changed
// just before it): it is queued again with sentAt, the sent_at it had before. With the one
// BeginSend set it would be taken for an entry that may have arrived.
func (s *Store) CancelSend(ctx context.Context, id int64, sentAt string) error {
	return s.moveOp(ctx, id, outbox.EventRelease, opCols{sentAt: &sentAt})
}

// CancelCountedSend is CancelSend of an entry whose attempt was counted since (CountAttempt):
// that is taken back too.
func (s *Store) CancelCountedSend(ctx context.Context, id int64, sentAt string) error {
	return s.tx(ctx, func(tx *sql.Tx) error { return releaseCountedTx(ctx, tx, id, opCols{sentAt: &sentAt}) })
}

// MarkOpVerify puts back in the queue an entry that may or may not have reached Asana: the
// next push checks Asana before sending it again. note (may be empty) is shown as its
// last_error meanwhile. One whose approval was stopped while it was being sent stays
// awaiting approval, marked all the same: approved again, it is checked first.
func (s *Store) MarkOpVerify(ctx context.Context, id int64, note string) error {
	return s.moveOp(ctx, id, outbox.EventUnsure, opCols{verify: new(true), lastError: &note})
}

// HoldOp records why a pending entry is not sent (this version cannot read it, see
// sync/unreadable.go): it stays in the queue as it is, note shown as its last error.
func (s *Store) HoldOp(ctx context.Context, id int64, note string) error {
	_, err := s.exec(ctx, "UPDATE outbox SET last_error = ? WHERE id = ? AND "+stateSQL("state", outbox.StateSet{OpPending}), note, id)
	return err
}

// ClearVerify records that Asana does not have what entry id would create, so it is sent
// again (and gets a new sent_at). It returns false, and changes nothing, if the entry is no
// longer being sent (its approval was stopped while Asana was asked): it must not be sent
// then, and stays to be verified.
func (s *Store) ClearVerify(ctx context.Context, id int64) (bool, error) {
	res, err := s.exec(ctx, "UPDATE outbox SET verify = 0, last_error = '' WHERE id = ? AND "+stateSQL("state", outbox.StateSet{OpSending}), id)
	if err != nil {
		return false, err
	}
	n, err := res.RowsAffected()
	return n == 1, err
}

// SafeToResend reports whether sending op twice has the same effect as sending it once.
// Creating things (tasks, comments, attachments, status updates, tags) is not.
func (s *Store) SafeToResend(ctx context.Context, op Op) (bool, error) {
	return safeToResend(ctx, s.db, op)
}

type queryer interface {
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
}

// safeToResend is outbox.SafeToResend, looking up whether a local tag was created.
func safeToResend(ctx context.Context, q queryer, op Op) (bool, error) {
	return outbox.SafeToResend(op, func(tag string) (bool, error) {
		var real string
		err := q.QueryRowContext(ctx, "SELECT value FROM sync_state WHERE key = ?", resultPrefixTag+tag).Scan(&real)
		if errors.Is(err, sql.ErrNoRows) {
			return false, nil
		}
		return err == nil && real != "", err
	})
}

// RecoverInterruptedOps handles entries left "sending" by a process that died while
// sending them: they are queued again, to be verified first if resending is not harmless.
// It must only be called while holding the push lock (see TryLockPush).
func (s *Store) RecoverInterruptedOps(ctx context.Context) (requeued, verify int, err error) {
	return s.recoverInterrupted(ctx, placeAsana)
}

// recoverInterrupted is RecoverInterruptedOps for the entries of place (each place's
// sender holds its own lock: it requeues its own entries only).
func (s *Store) recoverInterrupted(ctx context.Context, place string) (requeued, verify int, err error) {
	err = s.tx(ctx, func(tx *sql.Tx) error {
		rows, err := tx.QueryContext(ctx, "SELECT id FROM outbox WHERE "+stateSQL("state", outbox.StateSet{OpSending})+" AND place = ? ORDER BY id", place)
		if err != nil {
			return err
		}
		var ids []int64
		for rows.Next() {
			var id int64
			if err := rows.Scan(&id); err != nil {
				rows.Close()
				return err
			}
			ids = append(ids, id)
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return err
		}
		for _, id := range ids {
			op, err := getOpTx(ctx, tx, id)
			if err != nil {
				return err
			}
			safe, err := safeToResend(ctx, tx, *op)
			if err != nil {
				return err
			}
			var c opCols
			if safe {
				requeued++
			} else {
				c.verify = new(true)
				verify++
			}
			if _, err := moveOpTx(ctx, tx, id, outbox.EventRecover, c); err != nil {
				return err
			}
		}
		return nil
	})
	return requeued, verify, err
}

// completeOp runs fn and removes entry id in one transaction.
func (s *Store) completeOp(ctx context.Context, id int64, fn func(*sql.Tx) error) error {
	return s.tx(ctx, func(tx *sql.Tx) error {
		if err := fn(tx); err != nil {
			return err
		}
		// what the send moves in Asana (modified_at) is not recorded as a change (Issue #279)
		var task string
		if err := tx.QueryRowContext(ctx, "SELECT task_gid FROM outbox WHERE id = ?", id).Scan(&task); err != nil && !errors.Is(err, sql.ErrNoRows) {
			return err
		}
		if err := markSent(ctx, tx, task); err != nil {
			return err
		}
		return finishSentTx(ctx, tx, id) // an approval's is kept, sent
	})
}

// MoveTarget is where a task created in Asana still has to be moved (outbox.MoveTarget).
type MoveTarget = outbox.MoveTarget

// CompleteCreate records that Asana created the task of entry id (create_task or
// duplicate_task) with gid real: the local gid is replaced everywhere and the entry is
// removed. If move is set, the entry becomes a pending move_task instead (keeping its
// place in the queue), so moving the task to its section is sent and retried like any move.
func (s *Store) CompleteCreate(ctx context.Context, id int64, local, real string, move *MoveTarget) error {
	return s.tx(ctx, func(tx *sql.Tx) error {
		if err := replaceLocalTaskGID(ctx, tx, local, real); err != nil {
			return err
		}
		if err := markSent(ctx, tx, real); err != nil { // (Issue #279)
			return err
		}
		if move == nil || move.Section == "" {
			return finishSentTx(ctx, tx, id) // an approval's is kept, sent
		}
		op, err := getOpTx(ctx, tx, id)
		if err != nil {
			return err
		}
		var name string
		if err := scanIfAny(tx.QueryRowContext(ctx, "SELECT name FROM sections WHERE gid = ?", move.Section), &name); err != nil {
			return err
		}
		op.Kind, op.TaskGID, op.State, op.LastError = OpMoveTask, real, OpPending, ""
		if err := outbox.SetPayload(op, outbox.MoveTask{Project: move.Project, Section: move.Section, SectionName: name}); err != nil {
			return err
		}
		op.Base = map[string]any{"section": move.From}
		if op.ApprovalID != "" {
			// An approval's create stays as approved, sent (its copy and signature are
			// the create's); the move it still needs is the push's own entry, outside the
			// approval: what it does (the section) is what was approved (#246).
			if err := finishSentTx(ctx, tx, id); err != nil {
				return err
			}
			op.ID, op.ApprovalID, op.ApprovalSeq, op.Approved, op.Signature, op.Verify = 0, "", 0, "", "", false
			return saveOp(approval.Managing(ctx), tx, op)
		}
		// A new change: not verified, and its own attempts.
		if _, err := tx.ExecContext(ctx, "UPDATE outbox SET kind = ?, task_gid = ?, verify = 0, attempts = 0 WHERE id = ?", op.Kind, op.TaskGID, id); err != nil {
			return err
		}
		return saveOpAs(ctx, tx, op, outbox.EventFollow)
	})
}

// CompleteComment records the comment Asana created for entry id.
func (s *Store) CompleteComment(ctx context.Context, id int64, localGID, taskGID string, st model.Story) error {
	return s.completeOp(ctx, id, func(tx *sql.Tx) error {
		if err := markSent(ctx, tx, taskGID); err != nil { // (Issue #279)
			return err
		}
		return replaceLocalStory(ctx, tx, localGID, taskGID, st)
	})
}

// CompleteUpload records the attachment Asana created for entry id.
func (s *Store) CompleteUpload(ctx context.Context, id int64, local, real, viewURL string) error {
	return s.completeOp(ctx, id, func(tx *sql.Tx) error { return replaceLocalAttachment(ctx, tx, local, real, viewURL) })
}

// CompleteStatus records the status update Asana created for entry id.
func (s *Store) CompleteStatus(ctx context.Context, id int64, local string, u model.StatusUpdate) error {
	return s.completeOp(ctx, id, func(tx *sql.Tx) error { return replaceLocalStatus(ctx, tx, local, u) })
}

// ensureResolvable is ensureNotSending for the outbox's resolve, retry and discard of
// entry op, which the write of ctx must be allowed to change (guardRows: an entry of an
// approval is not the outbox's to resolve, retry or discard).
func ensureResolvable(ctx context.Context, tx *sql.Tx, op *Op) error {
	if err := guardRows(ctx, tx, op.ID); err != nil {
		return err
	}
	if op.ApprovalID != "" && !approval.IsManaging(ctx) {
		return &approval.UsedError{ID: op.ApprovalID}
	}
	return ensureNotSending(op)
}

// ensureNotSending refuses to change an entry that Push is sending.
func ensureNotSending(op *Op) error {
	if op.State == OpSending {
		return fmt.Errorf("outbox entry %d: %w", op.ID, ErrOpSending)
	}
	return nil
}
