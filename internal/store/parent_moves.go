package store

import (
	"context"
	"database/sql"
	"errors"
	"slices"
	"time"

	"github.com/amasok/asagao/internal/audit"
	"github.com/amasok/asagao/internal/domain/approval"
	"github.com/amasok/asagao/internal/domain/outbox"
	"github.com/amasok/asagao/internal/i18n"
)

// Deleting a task in Asana deletes what is still under it there (Issue #341): a subtask
// moved out of it here, while the move (set_parent) has not reached Asana, would go too.
// The delete waits for such moves (UnsentMovesOut, asked by the push), and is withdrawn
// when one of them is dropped, which puts the subtask back under the task (dropSetParent).

// parentMoves are the parent changes not in Asana yet, whatever keeps them (waiting to be
// sent, failed, awaiting approval, held, their new parent not created), by task.
type parentMoves struct {
	tasks []string          // in the order of their first change
	from  map[string]string // the parent Asana has: the base of the first change
	to    map[string]string // the parent the last change gives
	up    map[string]string // the cache's parents read so far
}

// unsentSetParents are the set_parent entries where (more conditions) selects that are not
// in Asana, in the order they were queued.
func unsentSetParents(ctx context.Context, q dbQuerier, where string, args ...any) ([]Op, error) {
	return opsWhere(ctx, q, nil, "kind = ? AND state <> ?"+where, append([]any{OpSetParent, outbox.StateSent}, args...)...)
}

func readParentMoves(ctx context.Context, q dbQuerier) (*parentMoves, error) {
	ops, err := unsentSetParents(ctx, q, "")
	if err != nil {
		return nil, err
	}
	m := &parentMoves{from: map[string]string{}, to: map[string]string{}, up: map[string]string{}}
	for _, op := range ops {
		if !slices.Contains(m.tasks, op.TaskGID) {
			m.tasks = append(m.tasks, op.TaskGID)
			if parent, ok := op.Base["parent"].(string); ok {
				if m.from[op.TaskGID], err = realTaskGID(ctx, q, parent); err != nil {
					return nil, err
				}
			}
		}
		p, _ := outbox.BestEffortPayload[outbox.SetParent](op)
		if m.to[op.TaskGID], err = realTaskGID(ctx, q, p.Parent); err != nil {
			return nil, err
		}
	}
	return m, nil
}

// realTaskGID is RealGID within a transaction: an entry keeps the local gid of a parent
// created since.
func realTaskGID(ctx context.Context, q dbQuerier, gid string) (string, error) {
	if !IsLocalGID(gid) {
		return gid, nil
	}
	var real string
	err := q.QueryRowContext(ctx, "SELECT value FROM sync_state WHERE key = ?", resultPrefixTask+gid).Scan(&real)
	if errors.Is(err, sql.ErrNoRows) || err == nil && real == "" {
		return gid, nil
	}
	return real, err
}

// under reports whether task gid is under root, by the parents moved says (from or to) and
// the cache's for the tasks it has none for.
func (m *parentMoves) under(ctx context.Context, q dbQuerier, moved map[string]string, gid, root string) (bool, error) {
	seen := map[string]bool{}
	for g := gid; g != "" && !seen[g]; {
		seen[g] = true
		parent, ok := moved[g]
		if !ok {
			if parent, ok = m.up[g]; !ok {
				err := q.QueryRowContext(ctx, "SELECT parent_gid FROM tasks WHERE gid = ?", g).Scan(&parent)
				if err != nil && !errors.Is(err, sql.ErrNoRows) {
					return false, err
				}
				m.up[g] = parent
			}
		}
		if parent == root {
			return true, nil
		}
		g = parent
	}
	return false, nil
}

// out are the tasks moved out of the tree of task root here that are still in it in Asana.
// (A task without a change of its own goes with the one above it that has one.)
func (m *parentMoves) out(ctx context.Context, q dbQuerier, root string) ([]string, error) {
	var out []string
	for _, g := range m.tasks {
		if g == root {
			continue
		}
		if in, err := m.under(ctx, q, m.from, g, root); err != nil {
			return nil, err
		} else if !in {
			continue
		}
		if in, err := m.under(ctx, q, m.to, g, root); err != nil {
			return nil, err
		} else if !in {
			out = append(out, g)
		}
	}
	return out, nil
}

// UnsentMovesOut returns the names (the gid of one without) of the tasks moved out of the
// tree of task gid whose move is not in Asana: deleting gid there would delete them too.
func (s *Store) UnsentMovesOut(ctx context.Context, gid string) ([]string, error) {
	m, err := readParentMoves(ctx, s.db)
	if err != nil {
		return nil, err
	}
	out, err := m.out(ctx, s.db, gid)
	if err != nil {
		return nil, err
	}
	for i, g := range out {
		out[i] = taskLabel(ctx, s.db, g)
	}
	return out, nil
}

func taskLabel(ctx context.Context, q dbQuerier, gid string) string {
	if name := taskName(ctx, q, gid); name != "" {
		return name
	}
	return gid
}

// dropSetParent drops set_parent entry op, undoing its change (discardOpTx). A task whose
// delete is queued and that a subtask would then be deleted with, after it had been moved
// out of it, is not deleted: nobody was asked about that subtask.
func dropSetParent(ctx context.Context, tx *sql.Tx, op *Op) error {
	deletes, err := opsWhere(ctx, tx, nil, "kind = ? AND state <> ?", OpDeleteTask, outbox.StateSent)
	if err != nil {
		return err
	}
	was := make([][]string, len(deletes))
	if len(deletes) > 0 {
		m, err := readParentMoves(ctx, tx)
		if err != nil {
			return err
		}
		for i, d := range deletes {
			if was[i], err = m.out(ctx, tx, d.TaskGID); err != nil {
				return err
			}
		}
	}
	if err := undoers[OpSetParent](ctx, tx, op); err != nil {
		return err
	}
	if err := dropQueued(ctx, tx, op.ID); err != nil {
		return err
	}
	if err := rebaseNextSetParent(ctx, tx, op); err != nil {
		return err
	}
	if len(deletes) == 0 {
		return nil
	}
	m, err := readParentMoves(ctx, tx)
	if err != nil {
		return err
	}
	for i, d := range deletes {
		out, err := m.out(ctx, tx, d.TaskGID)
		if err != nil {
			return err
		}
		for _, g := range was[i] {
			if slices.Contains(out, g) {
				continue
			}
			back, err := m.under(ctx, tx, m.from, g, d.TaskGID)
			if err != nil {
				return err
			}
			if back {
				if err := withdrawDelete(ctx, tx, &d, taskLabel(ctx, tx, g)); err != nil {
					return err
				}
				break
			}
		}
	}
	return nil
}

// rebaseNextSetParent makes the next unsent parent change of op's task, queued over the
// parent op (dropped) gave, start from the parent op started from, which is what Asana
// has, and shows again in the cache the parent the last change gives.
func rebaseNextSetParent(ctx context.Context, tx *sql.Tx, op *Op) error {
	later, err := unsentSetParents(ctx, tx, " AND task_gid = ? AND id > ?", op.TaskGID, op.ID)
	if err != nil || len(later) == 0 {
		return err
	}
	p, _ := outbox.BestEffortPayload[outbox.SetParent](*op)
	gave, err := realTaskGID(ctx, tx, p.Parent)
	if err != nil {
		return err
	}
	next := later[0]
	from, _ := next.Base["parent"].(string)
	if from, err = realTaskGID(ctx, tx, from); err != nil {
		return err
	}
	if _, ok := op.Base["parent"].(string); ok && from == gave {
		if err := saveSetParentBase(ctx, tx, next, op.Base); err != nil {
			return err
		}
	}
	for _, l := range slices.Backward(later) {
		if l.State == OpFailed { // (not shown over Asana's: reapplySetParent)
			continue
		}
		p, _ := outbox.BestEffortPayload[outbox.SetParent](l)
		parent, err := realTaskGID(ctx, tx, p.Parent)
		if err != nil {
			return err
		}
		if err := setParent(ctx, tx, l.TaskGID, parent); err != nil {
			return err
		}
		return placeSubtask(ctx, tx, l.TaskGID, parent, insertPosition(p.InsertBefore, p.InsertAfter))
	}
	return nil
}

// setParentSent records, once set_parent entry op is in Asana, that the other unsent
// parent changes of its task (one failed or awaiting approval before it) start from the
// parent it gave.
func setParentSent(ctx context.Context, tx *sql.Tx, op *Op) error {
	others, err := unsentSetParents(ctx, tx, " AND task_gid = ? AND id <> ?", op.TaskGID, op.ID)
	if err != nil || len(others) == 0 {
		return err
	}
	p, err := outbox.PayloadOf[outbox.SetParent](*op)
	if err != nil {
		return err
	}
	parent, err := realTaskGID(ctx, tx, p.Parent)
	if err != nil {
		return err
	}
	for _, o := range others {
		from, _ := o.Base["parent"].(string)
		if from, err = realTaskGID(ctx, tx, from); err != nil {
			return err
		}
		if from == parent {
			continue
		}
		if err := saveSetParentBase(ctx, tx, o, map[string]any{"parent": parent}); err != nil {
			return err
		}
	}
	return nil
}

// saveSetParentBase gives entry op another base; the approval it awaits gets its
// fingerprint again (as rebaseLaterTx does).
func saveSetParentBase(ctx context.Context, tx *sql.Tx, op Op, base map[string]any) error {
	if err := saveBaseTx(ctx, tx, op.ID, base); err != nil || op.ApprovalID == "" {
		return err
	}
	return finishQueueTx(ctx, tx, op.ApprovalID)
}

// withdrawDelete takes back delete d, not sent, since subtask name is under its task
// again. It is recorded as a dropped change with the reason. One of an approval is not
// dropped but held with the reason: the user approves it again, knowing, or discards it.
func withdrawDelete(ctx context.Context, tx *sql.Tx, d *Op, name string) error {
	if err := ensureNotSending(d); err != nil {
		return err
	}
	reason := tDeleteWithdrawn.F(i18n.Default(), name)
	if d.ApprovalID != "" {
		return stopApprovalTx(ctx, tx, d.ApprovalID, approval.StateHeld, reason,
			approval.StateAwaiting, approval.StateSending, approval.StateHeld, approval.StateFailed)
	}
	if _, err := recordDiscardTx(ctx, tx, nil, d, reason, time.Now()); err != nil {
		return err
	}
	return dropQueued(withDropWhy(ctx, audit.ReasonWithdrawn), tx, d.ID)
}
