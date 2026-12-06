package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/amasok/asagao/internal/domain/outbox"
	"github.com/amasok/asagao/internal/domain/plan"
	"github.com/amasok/asagao/internal/domain/task"
	"github.com/amasok/asagao/internal/readmodel"
)

// A task's start date (start_on) needs a due date and does not come after it (Asana's
// rules, task.CheckDates), and a workspace whose plan lacks start dates (a recent 402,
// plan.StartOn) is not given one. Both are checked before an edit is queued, so
// an entry Asana would refuse is never made.

// checkTaskDates checks the dates of task gid after changes (cur: its values now). It
// does nothing when the edit changes neither date.
func checkTaskDates(ctx context.Context, tx *sql.Tx, gid string, cur, changes map[string]any, now time.Time) error {
	newStart, startSet := changes["start_on"].(string)
	newDue, dueSet := changes["due_on"].(string)
	if !startSet && !dueSet {
		return nil
	}
	start, _ := cur["start_on"].(string)
	due, _ := cur["due_on"].(string)
	var err error
	if startSet {
		start = newStart
	}
	if dueSet {
		due = newDue
	} else if due == "" {
		if due, err = dueAtDay(ctx, tx, gid); err != nil {
			return err
		}
	}
	if err = task.CheckDates(start, due, dueSet && newDue == ""); err != nil {
		return err
	}
	if startSet && newStart != "" {
		ws, err := taskWorkspace(ctx, tx, gid)
		if err != nil {
			return err
		}
		return startOnOffered(ctx, tx, ws, now)
	}
	return nil
}

// dueAtDay is the day (local time) of a task's due time, for a task due at a time whose
// due_on is empty ("" if it has none).
func dueAtDay(ctx context.Context, q dbQuerier, gid string) (string, error) {
	var at string
	if err := q.QueryRowContext(ctx, "SELECT COALESCE(due_at, '') FROM tasks WHERE gid = ?", gid).Scan(&at); err != nil {
		return "", err
	}
	if at == "" {
		return "", nil
	}
	t, err := time.Parse(time.RFC3339, at)
	if err != nil {
		return "", nil
	}
	return t.Local().Format(time.DateOnly), nil
}

// startOnOffered returns a *readmodel.PlanUnavailableError while a recent 402 hides start
// dates in workspace ws.
func startOnOffered(ctx context.Context, q dbQuerier, ws string, now time.Time) error {
	var v string
	err := q.QueryRowContext(ctx, "SELECT value FROM sync_state WHERE key = ?", planKey(plan.StartOn, ws)).Scan(&v)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	if plan.OffFor(v, now) {
		return &readmodel.PlanUnavailableError{Feature: plan.StartOn}
	}
	return nil
}

// taskWorkspace is TaskWorkspace within q.
func taskWorkspace(ctx context.Context, q dbQuerier, taskGID string) (string, error) {
	var ws string
	err := q.QueryRowContext(ctx, `SELECT COALESCE(NULLIF(t.workspace_gid, ''),
		(SELECT p.workspace_gid FROM task_memberships m JOIN projects p ON p.gid = m.project_gid
			WHERE m.task_gid = t.gid ORDER BY m.rowid LIMIT 1), '')
		FROM tasks t WHERE t.gid = ?`, taskGID).Scan(&ws)
	if errors.Is(err, sql.ErrNoRows) {
		return "", fmt.Errorf("task %s: %w", taskGID, ErrNotFound)
	}
	return ws, err
}

// WithdrawStartOn takes the start date out of entry id (an update_task, create_task or
// update_project (#178) Asana refused because the workspace's plan lacks start dates), so
// the rest of the change can still be sent: the start date is recorded as a dropped change
// with reason (PendingDiscards), the task's (project's) local start date goes back to what it was, and the entry
// is put back in the queue. An update that changed nothing else is removed (rest is nil).
func (s *Store) WithdrawStartOn(ctx context.Context, id int64, reason string, now time.Time) (rest *Op, d Discard, err error) {
	err = s.tx(ctx, func(tx *sql.Tx) error {
		op, err := getOpTx(ctx, tx, id)
		if err != nil {
			return err
		}
		var startOn *string // the start date the entry sends, taken out of it
		take := func(f **string) { startOn, *f = *f, nil }
		switch op.Kind {
		case OpUpdateTask:
			err = outbox.EditPayload(op, func(p *outbox.UpdateTask) { take(&p.StartOn) })
		case OpCreateTask:
			err = outbox.EditPayload(op, func(p *outbox.CreateTask) { take(&p.StartOn) })
		case OpUpdateProject:
			err = outbox.EditPayload(op, func(p *outbox.UpdateProject) { take(&p.StartOn) })
		}
		if err != nil {
			return err
		}
		if startOn == nil {
			_, err := tx.ExecContext(ctx, "UPDATE outbox SET state = 'pending' WHERE id = ? AND state = 'sending'", id)
			rest = op
			return err
		}
		start := Op{ID: op.ID, Kind: OpUpdateTask, TaskGID: op.TaskGID, Base: map[string]any{"start_on": op.Base["start_on"]}}
		if op.Kind == OpUpdateProject {
			start.Kind = OpUpdateProject
			err = outbox.SetPayload(&start, outbox.UpdateProject{StartOn: startOn})
		} else {
			err = outbox.SetPayload(&start, outbox.UpdateTask{StartOn: startOn})
		}
		if err != nil {
			return err
		}
		if d, err = s.recordDiscard(ctx, tx, &start, reason, now); err != nil {
			return err
		}
		was, _ := op.Base["start_on"].(string) // a create had none
		delete(op.Base, "start_on")
		update := op.Kind == OpUpdateTask || op.Kind == OpUpdateProject
		if update && len(op.Payload) == 0 {
			if _, err := tx.ExecContext(ctx, "DELETE FROM outbox WHERE id = ?", id); err != nil {
				return err
			}
		} else {
			op.State = OpPending
			if err := saveOp(ctx, tx, op); err != nil {
				return err
			}
			rest = op
		}
		if op.Kind == OpUpdateProject {
			if _, err := tx.ExecContext(ctx, "UPDATE projects SET start_on = ? WHERE gid = ?", was, op.TaskGID); err != nil {
				return err
			}
			return reapplyProjectUpdates(ctx, tx) // a later edit's start date stays shown
		}
		if _, err := tx.ExecContext(ctx, "UPDATE tasks SET start_on = ? WHERE gid = ?", was, op.TaskGID); err != nil {
			return err
		}
		return reapplyUpdates(ctx, tx, op.TaskGID) // a later edit's start date stays shown
	})
	return rest, d, err
}

// RecordStartOnIgnored records, as a dropped change with reason (PendingDiscards), the
// start date start that a change to task taskGID sent and Asana answered without keeping
// (the plan may lack start dates, #62). The change itself was applied and is done; the
// task is stored as Asana answered it.
func (s *Store) RecordStartOnIgnored(ctx context.Context, taskGID, start, reason string, now time.Time) (d Discard, err error) {
	op := Op{Kind: OpUpdateTask, TaskGID: taskGID}
	if err := outbox.SetPayload(&op, outbox.UpdateTask{StartOn: &start}); err != nil {
		return d, err
	}
	err = s.tx(ctx, func(tx *sql.Tx) error {
		d, err = s.recordDiscard(ctx, tx, &op, reason, now)
		return err
	})
	return d, err
}
