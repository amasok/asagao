package store

import (
	"context"
	"database/sql"
	"errors"
	"slices"
	"strconv"
	"time"

	"github.com/amasok/asagao/internal/audit"
	"github.com/amasok/asagao/internal/domain/approval"
	"github.com/amasok/asagao/internal/domain/outbox"
	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/readmodel"
)

// Deleting a task in Asana deletes what is still under it there (Issue #341): a subtask
// moved out of it here, while the move (set_parent) has not reached Asana, would go too.
// The delete waits for such moves (UnsentMovesOut, asked by the push), and is withdrawn
// when one of them is dropped, which puts the subtask back under the task (dropSetParent).
// When the cache lacks a task between the two (Issue #345), only Asana can say whether the
// subtask is in the tree: the push asks it.

// parentMoves are the parent changes not in Asana yet, whatever keeps them (waiting to be
// sent, failed, awaiting approval, held, their new parent not created), by task. A task may
// have several, and a pull shows Asana's parent over a failed one, so which parent Asana
// has, and which one the user sees, is not one entry's to say: every parent an entry names
// counts, and the cache's too.
type parentMoves struct {
	tasks []string            // in the order of their first change
	from  map[string][]string // the parents Asana may have: the changes' bases
	to    map[string][]string // the parents the changes give
	up    map[string]string   // the cache's parents read so far
	lacks map[string]bool     // of them, the tasks not cached
}

// unsentSetParents are the set_parent entries where (more conditions) selects that are not
// in Asana, in the order they were queued.
func unsentSetParents(ctx context.Context, q dbQuerier, where string, args ...any) ([]Op, error) {
	return opsWhere(ctx, q, nil, "kind = ? AND "+stateSQL("state", outbox.Undelivered)+where, append([]any{OpSetParent}, args...)...)
}

func readParentMoves(ctx context.Context, q dbQuerier) (*parentMoves, error) {
	ops, err := unsentSetParents(ctx, q, "")
	if err != nil {
		return nil, err
	}
	m := &parentMoves{from: map[string][]string{}, to: map[string][]string{}, up: map[string]string{}, lacks: map[string]bool{}}
	for _, op := range ops {
		if !slices.Contains(m.tasks, op.TaskGID) {
			m.tasks = append(m.tasks, op.TaskGID)
		}
		if parent, ok := op.Base["parent"].(string); ok {
			if parent, err = realTaskGID(ctx, q, parent); err != nil {
				return nil, err
			}
			m.from[op.TaskGID] = append(m.from[op.TaskGID], parent)
		}
		p, _ := outbox.BestEffortPayload[outbox.SetParent](op)
		parent, err := realTaskGID(ctx, q, p.Parent)
		if err != nil {
			return nil, err
		}
		m.to[op.TaskGID] = append(m.to[op.TaskGID], parent)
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

// cached is the parent the cache shows task g under ("" none, or g is not cached: lacks).
func (m *parentMoves) cached(ctx context.Context, q dbQuerier, g string) (string, error) {
	parent, ok := m.up[g]
	if !ok {
		err := q.QueryRowContext(ctx, "SELECT parent_gid FROM tasks WHERE gid = ?", g).Scan(&parent)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return "", err
		}
		m.up[g], m.lacks[g] = parent, err != nil
	}
	return parent, nil
}

// ways is where the ways up from a task lead: some to the task asked about (in), some not
// (out: to the top, or round, as moves here and in Asana may put two tasks under each
// other), and some to a task whose parent is not known here (unsure; out too).
type ways struct{ in, out, unsure bool }

// under follows every parent moved says (from or to), and the cache's, up from task gid
// to root.
func (m *parentMoves) under(ctx context.Context, q dbQuerier, moved map[string][]string, gid, root string) (w ways, err error) {
	const onWay, done = 1, 2
	seen := map[string]int{}
	var up func(g string) error
	up = func(g string) error {
		seen[g] = onWay
		shown, err := m.cached(ctx, q, g)
		if err != nil {
			return err
		}
		if m.lacks[g] && len(moved[g]) == 0 && !IsLocalGID(g) { // (a local one is not in Asana)
			w.unsure = true
		}
		for _, parent := range append([]string{shown}, moved[g]...) {
			switch {
			case parent == root:
				w.in = true
			case parent == "" || seen[parent] == onWay:
				w.out = true
			case seen[parent] != done:
				if err := up(parent); err != nil {
					return err
				}
			}
		}
		seen[g] = done
		return nil
	}
	err = up(gid)
	return w, err
}

// out are the tasks moved out of the tree of task root here that may still be in it in
// Asana, and unsure those moved out of a place that may be in it, or not: the cache lacks a
// task above. (A task without a change of its own goes with the one above it that has one.)
func (m *parentMoves) out(ctx context.Context, q dbQuerier, root string) (out, unsure []string, err error) {
	for _, g := range m.tasks {
		if g == root {
			continue
		}
		from, err := m.under(ctx, q, m.from, g, root)
		if err != nil {
			return nil, nil, err
		}
		if !from.in && (!from.unsure || IsLocalGID(g) || IsLocalGID(root)) {
			continue
		}
		to, err := m.under(ctx, q, m.to, g, root)
		switch {
		case err != nil:
			return nil, nil, err
		case !to.out:
		case from.in:
			out = append(out, g)
		default:
			unsure = append(unsure, g)
		}
	}
	return out, unsure, nil
}

// UnsentMovesOut returns the tasks moved out of the tree of task gid, whose delete is entry
// id, that Asana would, or may, still delete with it.
func (s *Store) UnsentMovesOut(ctx context.Context, id int64, gid string) (readmodel.MovesOut, error) {
	var moves readmodel.MovesOut
	m, err := readParentMoves(ctx, s.db)
	if err != nil {
		return moves, err
	}
	out, unsure, err := m.out(ctx, s.db, gid)
	if err != nil {
		return moves, err
	}
	rows, err := s.db.QueryContext(ctx, "SELECT value FROM sync_state WHERE key GLOB ? ORDER BY key", deleteCheckKey(id, "*"))
	if err != nil {
		return moves, err
	}
	back, err := scanStrings(rows)
	if err != nil {
		return moves, err
	}
	var named readmodel.MovesOut
	for _, l := range []struct {
		gids  []string
		tasks *[]readmodel.TaskName
	}{{out, &named.Out}, {unsure, &named.Unsure}, {back, &named.Back}} {
		for _, g := range l.gids {
			name, err := taskLabel(ctx, s.db, g)
			if err != nil {
				return moves, err
			}
			*l.tasks = append(*l.tasks, readmodel.TaskName{GID: g, Name: name})
		}
	}
	return named, nil
}

func deleteCheckKey(id int64, subtask string) string {
	return keyDeleteCheck + strconv.FormatInt(id, 10) + ":" + subtask
}

// checkBeforeDelete keeps that the delete id waits for Asana to say whether subtask, whose
// move was dropped, is under the task (MovesOut.Back). What was kept for deletes that are
// gone goes (an entry's number is not used again).
func checkBeforeDelete(ctx context.Context, tx *sql.Tx, id int64, subtask string) error {
	if _, err := tx.ExecContext(ctx, `DELETE FROM sync_state WHERE key GLOB ?1 || '*' AND NOT EXISTS
		(SELECT 1 FROM outbox WHERE sync_state.key GLOB ?1 || id || ':*')`, keyDeleteCheck); err != nil {
		return err
	}
	_, err := tx.ExecContext(ctx, "INSERT OR REPLACE INTO sync_state(key, value) VALUES (?, ?)", deleteCheckKey(id, subtask), subtask)
	return err
}

// WithdrawDelete takes back the delete id, not sent: Asana has subtask (its name), whose
// move was dropped, under the task. It returns the record of the delete, none for one of an
// approval, which is held.
func (s *Store) WithdrawDelete(ctx context.Context, id int64, subtask string) ([]Discard, error) {
	var out []Discard
	err := s.tx(ctx, func(tx *sql.Tx) error {
		op, err := getOpTx(ctx, tx, id)
		if err != nil {
			return err
		}
		last, err := lastDiscardTx(ctx, tx)
		if err != nil {
			return err
		}
		if err := withdrawDelete(ctx, tx, op, subtask); err != nil {
			return err
		}
		// (approved again, knowing, it goes)
		if _, err := tx.ExecContext(ctx, "DELETE FROM sync_state WHERE key GLOB ?", deleteCheckKey(id, "*")); err != nil {
			return err
		}
		out, err = withdrawnDeletesTx(ctx, tx, last)
		return err
	})
	return out, err
}

func taskLabel(ctx context.Context, q dbQuerier, gid string) (string, error) {
	if name, err := taskName(ctx, q, gid); err != nil || name != "" {
		return name, err
	}
	return gid, nil
}

// dropSetParent drops set_parent entry op, undoing its change (discardOpTx). A task whose
// delete is queued and that a subtask would then be deleted with, after it had been moved
// out of it, is not deleted: nobody was asked about that subtask.
func dropSetParent(ctx context.Context, tx *sql.Tx, op *Op) error {
	deletes, err := opsWhere(ctx, tx, nil, "kind = ? AND "+stateSQL("state", outbox.Undelivered), OpDeleteTask)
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
			out, unsure, err := m.out(ctx, tx, d.TaskGID)
			if err != nil {
				return err
			}
			was[i] = append(out, unsure...)
		}
	}
	// A pull showed Asana's parent over a failed change: the cache keeps it, not the parent
	// the change started from, which may be older.
	pulled := false
	if p, err := outbox.PayloadOf[outbox.SetParent](*op); err == nil {
		gave, err := realTaskGID(ctx, tx, p.Parent)
		if err != nil {
			return err
		}
		now, err := taskCacheStr(ctx, tx, op.TaskGID, "parent_gid")
		if err != nil {
			return err
		}
		pulled = now != gave
	}
	if !pulled {
		if err := undoers[OpSetParent](ctx, tx, op); err != nil {
			return err
		}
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
		out, unsure, err := m.out(ctx, tx, d.TaskGID)
		if err != nil {
			return err
		}
		for _, g := range was[i] {
			if slices.Contains(out, g) || slices.Contains(unsure, g) {
				continue
			}
			back, err := m.under(ctx, tx, m.from, g, d.TaskGID)
			if err != nil {
				return err
			}
			if back.in {
				name, err := taskLabel(ctx, tx, g)
				if err != nil {
					return err
				}
				if err := withdrawDelete(ctx, tx, &d, name); err != nil {
					return err
				}
				break
			}
			if back.unsure {
				if err := checkBeforeDelete(ctx, tx, d.ID, g); err != nil {
					return err
				}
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
// parent it gave. The cache shows it under that parent (or the one a change left gives, as
// reapplySetParent does): a pull may have shown it under the old one while op was failed,
// and the delete of the old one, sent next, removes what is under it here.
func setParentSent(ctx context.Context, tx *sql.Tx, op *Op) error {
	others, err := unsentSetParents(ctx, tx, " AND task_gid = ? AND id <> ?", op.TaskGID, op.ID)
	if err != nil {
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
	shown, place := parent, p
	for _, o := range others {
		if o.State != OpFailed {
			place, _ = outbox.BestEffortPayload[outbox.SetParent](o)
			if shown, err = realTaskGID(ctx, tx, place.Parent); err != nil {
				return err
			}
		}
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
	cached, err := taskCacheStr(ctx, tx, op.TaskGID, "parent_gid")
	if err != nil {
		return err
	}
	if cached != shown {
		if err := setParent(ctx, tx, op.TaskGID, shown); err != nil {
			return err
		}
		if err := placeSubtask(ctx, tx, op.TaskGID, shown, insertPosition(place.InsertBefore, place.InsertAfter)); err != nil {
			return err
		}
	}
	return checkQueuedDeletes(ctx, tx, op.TaskGID)
}

// checkQueuedDeletes has the queued deletes ask Asana first whether subtask, just put where
// it is, is under their task (checkBeforeDelete), when the cache cannot say: the user was
// not told that it is, as they are when it can (refuseDeleted).
func checkQueuedDeletes(ctx context.Context, tx *sql.Tx, subtask string) error {
	if IsLocalGID(subtask) {
		return nil
	}
	deletes, err := opsWhere(ctx, tx, nil, "kind = ? AND "+stateSQL("state", outbox.Undelivered), OpDeleteTask)
	if err != nil || len(deletes) == 0 {
		return err
	}
	m, err := readParentMoves(ctx, tx)
	if err != nil {
		return err
	}
	for _, d := range deletes {
		if d.TaskGID == subtask {
			continue
		}
		if w, err := m.under(ctx, tx, m.from, subtask, d.TaskGID); err != nil {
			return err
		} else if w.unsure {
			if err := checkBeforeDelete(ctx, tx, d.ID, subtask); err != nil {
				return err
			}
		}
	}
	return nil
}

// withdrawnDeletesTx are the deletes taken back (withdrawDelete) by what tx dropped since
// the dropped change numbered after.
func withdrawnDeletesTx(ctx context.Context, tx *sql.Tx, after int64) ([]Discard, error) {
	rows, err := tx.QueryContext(ctx, `SELECT `+discardColumns+` FROM discarded_changes WHERE id > ? AND kind = ? ORDER BY id`, after, OpDeleteTask)
	if err != nil {
		return nil, err
	}
	ds, err := scanDiscards(rows)
	return slices.DeleteFunc(ds, func(d Discard) bool { return !d.Withdrawn() }), err
}

// lastDiscardTx is the number of the last dropped change.
func lastDiscardTx(ctx context.Context, tx *sql.Tx) (id int64, err error) {
	err = tx.QueryRowContext(ctx, "SELECT COALESCE(max(id), 0) FROM discarded_changes").Scan(&id)
	return id, err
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
