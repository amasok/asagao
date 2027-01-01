package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"time"

	"github.com/amasok/asagao/internal/domain/desk"
	"github.com/amasok/asagao/internal/domain/outbox"
	"github.com/amasok/asagao/internal/readmodel"
	"github.com/amasok/asagao/internal/termsafe"
)

// Changes to things deleted in Asana are dropped automatically (Asana answered 404), and
// recorded so the front ends can tell the user once what was dropped:
//
//	for _, d := range PendingDiscards(ctx) { show(d) }; MarkDiscardsNotified(ctx, ids)

// Discard is readmodel.Discard.
type Discard = readmodel.Discard

// DiscardsKept is how many dropped changes stay recorded (Issue #127), like the desk's
// activity (desk.ActivityKept): recording one more drops the older ones the user was
// already told about. Those not shown yet (notified = 0) stay, however many there are.
const DiscardsKept = 500

// DiscardDeletedTask drops a task that no longer exists in Asana: every queued change to
// it or to its subtasks (including subtasks created offline), and its rows in the store.
// Each dropped change is recorded (see PendingDiscards). The deletes it takes back
// (withdrawDelete) are returned with them.
func (s *Store) DiscardDeletedTask(ctx context.Context, taskGID, reason string, now time.Time) ([]Discard, error) {
	var out []Discard
	var files []string
	err := s.tx(ctx, func(tx *sql.Tx) error {
		last, err := lastDiscardTx(ctx, tx)
		if err != nil {
			return err
		}
		// tasks moved under it, or under its subtasks, go back to their parents, not away
		// with it
		out = nil
		if err := undoSetParentsInto(ctx, tx, taskGID, func(op *Op) error {
			d, err := s.recordDiscard(ctx, tx, op, reason, now)
			out = append(out, d)
			return err
		}); err != nil {
			return err
		}
		withdrawn, err := withdrawnDeletesTx(ctx, tx, last)
		if err != nil {
			return err
		}
		out = append(out, withdrawn...)
		if files, err = taskTreeFiles(ctx, tx, taskGID, false); err != nil {
			return err
		}
		rows, err := tx.QueryContext(ctx, `WITH RECURSIVE sub(gid) AS (
				SELECT ? UNION SELECT t.gid FROM tasks t JOIN sub ON t.parent_gid = sub.gid)
			SELECT o.id FROM outbox o WHERE o.task_gid IN (SELECT gid FROM sub) ORDER BY o.id`, taskGID)
		if err != nil {
			return err
		}
		ids, err := scanIDs(rows)
		if err != nil {
			return err
		}
		var parent string
		if err := scanIfAny(tx.QueryRowContext(ctx, "SELECT parent_gid FROM tasks WHERE gid = ?", taskGID), &parent); err != nil {
			return err
		}
		for _, id := range ids {
			op, err := getOpTx(ctx, tx, id)
			if err != nil {
				return err
			}
			d, err := s.recordDiscard(ctx, tx, op, reason, now)
			if err != nil {
				return err
			}
			out = append(out, d)
			// What it sent of the desk goes back there (Issue #99): Asana answered that its
			// target is gone, so only an earlier request may have made it.
			if err := deskReturnOp(ctx, tx, op, desk.ActionReturnRejected, true, now); err != nil {
				return err
			}
			if err := noteShrunkTx(ctx, tx, id); err != nil {
				return err
			}
			if _, err := tx.ExecContext(ctx, "DELETE FROM outbox WHERE id = ?", id); err != nil {
				return err
			}
			// the push's discarded line of it (gone), as dropQueued writes those its undoing
			// above dropped (Issue #190)
			if d, ok := pushDropping(ctx, tx); ok {
				pushDropLine(ctx, tx, d, op)
			}
		}
		if _, err := tx.ExecContext(ctx, `WITH RECURSIVE sub(gid) AS (
				SELECT ? UNION SELECT t.gid FROM tasks t JOIN sub ON t.parent_gid = sub.gid)
			DELETE FROM task_dependencies WHERE task_gid IN (SELECT gid FROM sub) OR dependency_gid IN (SELECT gid FROM sub)`, taskGID); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `WITH RECURSIVE sub(gid) AS (
				SELECT ? UNION SELECT t.gid FROM tasks t JOIN sub ON t.parent_gid = sub.gid)
			DELETE FROM tasks WHERE gid IN (SELECT gid FROM sub)`, taskGID); err != nil {
			return err
		}
		if parent != "" && IsLocalGID(taskGID) { // a local subtask was counted by its parent
			_, err = tx.ExecContext(ctx, "UPDATE tasks SET num_subtasks = max(0, num_subtasks - 1) WHERE gid = ?", parent)
		}
		return err
	})
	if err != nil {
		return out, err
	}
	for _, f := range files {
		_ = s.RemoveAttachmentFile(f) // only inside the attachments folder
	}
	return out, nil
}

// DiscardGoneOp drops one entry whose target other than its task (a section, project,
// tag, ...) was deleted in Asana, undoing its local change like DiscardOp. It may be
// "sending" (Push calls it while handling the entry). It returns the entry's record, then
// those of the deletes it takes back (withdrawDelete).
func (s *Store) DiscardGoneOp(ctx context.Context, id int64, reason string, now time.Time) ([]Discard, error) {
	var out []Discard
	err := s.tx(ctx, func(tx *sql.Tx) error {
		op, err := getOpTx(ctx, tx, id)
		if err != nil {
			return err
		}
		d, err := s.recordDiscard(ctx, tx, op, reason, now)
		if err != nil {
			return err
		}
		if err := discardOpTx(ctx, tx, op); err != nil {
			return err
		}
		withdrawn, err := withdrawnDeletesTx(ctx, tx, d.ID)
		out = append([]Discard{d}, withdrawn...)
		return err
	})
	return out, err
}

// DiscardChangedFieldOp drops the set_custom_field entry id, written with a confirm token,
// whose field Asana no longer has at the value that was confirmed (Issue #165): it is
// recorded with reason, and the field's local value becomes value (stored form) and
// display, Asana's, under the other unsent changes of the task's fields. It may be
// "sending" (Push calls it while handling the entry). The Discard is marked
// BeforeChanged.
func (s *Store) DiscardChangedFieldOp(ctx context.Context, id int64, reason string, value any, display string, now time.Time) (Discard, error) {
	var d Discard
	err := s.tx(ctx, func(tx *sql.Tx) error {
		op, err := getOpTx(ctx, tx, id)
		if err != nil {
			return err
		}
		if op.Kind != OpSetCustomField {
			return fmt.Errorf("outbox entry %d is not a custom field change", id)
		}
		p, err := outbox.PayloadOf[outbox.SetCustomField](*op)
		if err != nil {
			return err
		}
		if d, err = s.recordDiscard(ctx, tx, op, reason, now); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, "DELETE FROM outbox WHERE id = ?", id); err != nil {
			return err
		}
		if err := applyCustomField(ctx, tx, op.TaskGID, p.Field, value, display); err != nil {
			return err
		}
		return reapplyCustomFieldOps(ctx, tx, op.TaskGID)
	})
	d.BeforeChanged = err == nil
	return d, err
}

// PendingDiscards returns the dropped changes not shown to the user yet, oldest first.
func (s *Store) PendingDiscards(ctx context.Context) ([]Discard, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT `+discardColumns+` FROM discarded_changes WHERE notified = 0 ORDER BY id`)
	if err != nil {
		return nil, err
	}
	return scanDiscards(rows)
}

const discardColumns = `id, kind, task_gid, task_name, summary, reason, discarded_at, payload, place`

func scanDiscards(rows *sql.Rows) ([]Discard, error) {
	defer rows.Close()
	out := []Discard{}
	for rows.Next() {
		var d Discard
		var payload, place string
		if err := rows.Scan(&d.ID, &d.Kind, &d.TaskGID, &d.TaskName, &d.Summary, &d.Reason, &d.DiscardedAt, &payload, &place); err != nil {
			return nil, err
		}
		d.Place = opPlace(place)
		if err := termsafe.Unmarshal([]byte(payload), &d.Payload); err != nil {
			return nil, fmt.Errorf("discarded change %d: %w", d.ID, err)
		}
		out = append(out, d)
	}
	return out, rows.Err()
}

// MarkDiscardsNotified records that the user was told about these dropped changes.
func (s *Store) MarkDiscardsNotified(ctx context.Context, ids []int64) error {
	return s.tx(ctx, func(tx *sql.Tx) error {
		for _, id := range ids {
			if _, err := tx.ExecContext(ctx, "UPDATE discarded_changes SET notified = 1 WHERE id = ?", id); err != nil {
				return err
			}
		}
		return nil
	})
}

func (s *Store) recordDiscard(ctx context.Context, tx *sql.Tx, op *Op, reason string, now time.Time) (Discard, error) {
	return recordDiscardTx(ctx, tx, s.describeChange, op, reason, now)
}

// recordDiscardTx is recordDiscard, the summary by describe (nil: none is recorded, and
// the display describes the change from its kind and payload).
func recordDiscardTx(ctx context.Context, tx *sql.Tx, describe func(Op) string, op *Op, reason string, now time.Time) (Discard, error) {
	var name string
	if err := scanIfAny(tx.QueryRowContext(ctx, "SELECT name FROM tasks WHERE gid = ?", op.TaskGID), &name); err != nil {
		return Discard{}, err
	}
	if name == "" && op.Kind == OpUpdateProject {
		if err := scanIfAny(tx.QueryRowContext(ctx, "SELECT name FROM projects WHERE gid = ?", op.TaskGID), &name); err != nil {
			return Discard{}, err
		}
	}
	if op.Place == outbox.PlaceGitHub {
		name = outbox.GitHubItemName(*op)
	} else if name == "" {
		name = outbox.PayloadName(*op)
	}
	shown := outbox.ShownOp(*op) // (only shown from here on)
	d := Discard{Kind: op.Kind, TaskGID: op.TaskGID, TaskName: name, Reason: reason, DiscardedAt: formatTime(now),
		Payload: shown.Payload, Place: op.Place}
	if describe != nil {
		d.Summary = describe(*op)
	}
	payload, err := json.Marshal(nonNil(d.Payload))
	if err != nil {
		return d, err
	}
	res, err := tx.ExecContext(ctx, `INSERT INTO discarded_changes(kind, task_gid, task_name, summary, reason, discarded_at, payload, place)
		VALUES(?, ?, ?, ?, ?, ?, ?, ?)`, d.Kind, d.TaskGID, d.TaskName, d.Summary, d.Reason, d.DiscardedAt, string(payload), placeColumn(op))
	if err != nil {
		return d, err
	}
	if d.ID, err = res.LastInsertId(); err != nil {
		return d, err
	}
	if err := noteDropped(ctx, tx, d, placeColumn(op)); err != nil { // (Issue #279)
		return d, err
	}
	_, err = tx.ExecContext(ctx, `DELETE FROM discarded_changes WHERE notified = 1 AND id <=
		(SELECT id FROM discarded_changes ORDER BY id DESC LIMIT 1 OFFSET ?)`, DiscardsKept)
	return d, err
}

func scanIDs(rows *sql.Rows) ([]int64, error) {
	defer rows.Close()
	var ids []int64
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	return ids, rows.Err()
}
