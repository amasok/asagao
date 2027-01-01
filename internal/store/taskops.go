package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"maps"
	"slices"
	"time"

	"github.com/amasok/asagao/internal/asana/model"
	"github.com/amasok/asagao/internal/audit"
	"github.com/amasok/asagao/internal/domain/outbox"
	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/readmodel"
)

func init() {
	registerUndo(OpSetParent, func(ctx context.Context, tx *sql.Tx, op *Op, _ outbox.SetParent) error {
		parent, ok := op.Base["parent"].(string)
		if !ok {
			return nil
		}
		parent, err := realTaskGID(ctx, tx, parent) // (made offline, and created since)
		if err != nil {
			return err
		}
		if err := setParent(ctx, tx, op.TaskGID, parent); err != nil {
			return err
		}
		base := maps.Clone(op.Base)
		base["parent"] = parent
		return restoreSubtaskPosition(ctx, tx, op.TaskGID, base)
	})
	registerEditor(entryEditor{
		keys:    func(Op, []string) []string { return []string{"parent"} },
		check:   checkSetParentEntry,
		refresh: refreshByUndo,
		apply: func(ctx context.Context, tx *sql.Tx, op Op) error {
			p, _ := outbox.BestEffortPayload[outbox.SetParent](op)
			if err := setParent(ctx, tx, op.TaskGID, p.Parent); err != nil {
				return err
			}
			return placeSubtask(ctx, tx, op.TaskGID, p.Parent, insertPosition(p.InsertBefore, p.InsertAfter))
		},
	}, OpSetParent)
}

// checkSetParentEntry is the check of a parent change's entries: the parent, and the
// subtask of it the task goes next to.
func checkSetParentEntry(ctx context.Context, tx *sql.Tx, c *entryCheck, k string) error {
	v := outbox.FieldStr(*c.next, k)
	switch k {
	case "parent":
		name, err := checkParentTx(ctx, tx, c, v)
		if err != nil {
			return err
		}
		if v != "" {
			c.names["parent_name"] = name
		}
	case "insert_before", "insert_after":
		return checkAnchorTx(ctx, tx, c, v)
	}
	return nil
}

// Position is where a task goes among its siblings (model.Position).
type Position = model.Position

// Kinds of the task operations of #32 (outbox's).
const (
	OpDeleteTask = outbox.KindDeleteTask
	OpSetParent  = outbox.KindSetParent
)

// deletedTasks lists the gids of the tasks whose delete is queued, and of their subtasks
// (Asana deletes them with it): they are hidden from the lists until the delete is sent
// (and removed), or shown again when it is discarded. A delete sent and kept for its
// approval hides nothing: the task is back in the cache only when Asana has it again.
var deletedTasks = `(WITH RECURSIVE gone(gid) AS (
	SELECT task_gid FROM outbox WHERE kind = 'delete_task' AND ` + stateSQL("state", outbox.Undelivered) + `
	UNION SELECT c.gid FROM tasks c JOIN gone ON c.parent_gid = gone.gid)
	SELECT gid FROM gone)`

// DeletePlan is readmodel.DeletePlan.
type DeletePlan = readmodel.DeletePlan

// PlanDeleteTask tells what DeleteTaskLocal would do with task gid, without changing
// anything (for a confirmation, or a dry run).
func (s *Store) PlanDeleteTask(ctx context.Context, gid string) (DeletePlan, error) {
	var p DeletePlan
	err := s.tx(ctx, func(tx *sql.Tx) error {
		var err error
		p, err = planDelete(ctx, tx, gid)
		return err
	})
	return p, err
}

func planDelete(ctx context.Context, tx *sql.Tx, gid string) (DeletePlan, error) {
	p := DeletePlan{GID: gid, Local: IsLocalGID(gid)}
	err := tx.QueryRowContext(ctx, "SELECT name FROM tasks WHERE gid = ?", gid).Scan(&p.Name)
	if errors.Is(err, sql.ErrNoRows) {
		return p, fmt.Errorf("task %s: %w", gid, ErrNotFound)
	}
	if err != nil {
		return p, err
	}
	err = tx.QueryRowContext(ctx, `WITH RECURSIVE sub(gid) AS (
			SELECT ? UNION SELECT t.gid FROM tasks t JOIN sub ON t.parent_gid = sub.gid)
		SELECT (SELECT count(*) - 1 FROM sub),
			(SELECT count(*) FROM outbox WHERE task_gid IN (SELECT gid FROM sub) AND kind <> 'delete_task' AND `+stateSQL("state", outbox.Undelivered)+`)`, gid).
		Scan(&p.Subtasks, &p.Queued)
	return p, err
}

// DeleteTaskLocal deletes task gid and its subtasks. A task never sent to Asana is removed
// at once, with every change queued for it. Otherwise the delete is queued: the task is
// hidden (see deletedTasks) until Push sends it, and discarding the entry brings it back
// with the changes queued for it. Deleting a task whose delete is queued does nothing.
func (s *Store) DeleteTaskLocal(ctx context.Context, gid string, now time.Time) (DeletePlan, error) {
	return s.DeleteTaskShownLocal(ctx, gid, readmodel.DeleteAll, now)
}

// DeleteTaskShownLocal is DeleteTaskLocal done only while no more than shown subtasks
// (counted with theirs) go with the task, compared in the transaction: else nothing is
// deleted (readmodel.ErrMoreSubtasks).
func (s *Store) DeleteTaskShownLocal(ctx context.Context, gid string, shown int, now time.Time) (DeletePlan, error) {
	var p DeletePlan
	err := s.tx(ctx, func(tx *sql.Tx) error {
		var err error
		if p, err = deleteTaskTx(ctx, tx, gid, now); err != nil {
			return err
		}
		if shown != readmodel.DeleteAll && p.Subtasks > shown { // (p is as it was before; this undoes the delete)
			return readmodel.ErrMoreSubtasks
		}
		return nil
	})
	return p, err
}

// deleteTaskTx is DeleteTaskLocal within tx (moving an Asana task to the desk deletes it
// in the transaction that copies it, Issue #99).
func deleteTaskTx(ctx context.Context, tx *sql.Tx, gid string, now time.Time) (DeletePlan, error) {
	var p DeletePlan
	err := func() error {
		var err error
		if p, err = planDelete(ctx, tx, gid); err != nil {
			return err
		}
		if p.Local {
			return deleteLocalTask(ctx, tx, gid)
		}
		var n int
		if err := tx.QueryRowContext(ctx, "SELECT count(*) FROM outbox WHERE kind = ? AND task_gid = ? AND "+stateSQL("state", outbox.Undelivered), OpDeleteTask, gid).Scan(&n); err != nil || n > 0 {
			return err
		}
		// Subtasks made offline go now: their creates would only be deleted again.
		rows, err := tx.QueryContext(ctx, `WITH RECURSIVE sub(gid) AS (
				SELECT ? UNION SELECT t.gid FROM tasks t JOIN sub ON t.parent_gid = sub.gid)
			SELECT gid FROM sub WHERE gid LIKE 'local:%'`, gid)
		if err != nil {
			return err
		}
		locals, err := scanStrings(rows)
		if err != nil {
			return err
		}
		for _, l := range locals {
			if err := deleteLocalTask(ctx, tx, l); err != nil && !errors.Is(err, ErrNotFound) {
				return err
			}
		}
		op := &Op{Kind: OpDeleteTask, TaskGID: gid, State: OpPending, CreatedAt: formatTime(now)}
		return savePayload(ctx, tx, op, outbox.DeleteTask{Name: p.Name})
	}()
	return p, err
}

// deleteLocalTask removes a task created offline (and not sent) as discarding its create
// does. A create being sent cannot be taken back.
func deleteLocalTask(ctx context.Context, tx *sql.Tx, gid string) error {
	var id int64
	var kind Kind
	var state outbox.State
	err := tx.QueryRowContext(ctx, "SELECT id, kind, state FROM outbox WHERE task_gid = ? AND kind IN (?, ?) ORDER BY id LIMIT 1",
		gid, OpCreateTask, OpDuplicateTask).Scan(&id, &kind, &state)
	if errors.Is(err, sql.ErrNoRows) {
		// sent meanwhile (the gid is replaced), or already gone
		return fmt.Errorf("task %s: %w", gid, ErrNotFound)
	}
	if err != nil {
		return err
	}
	if state == OpSending {
		return fmt.Errorf("outbox entry %d: %w", id, ErrOpSending)
	}
	return discardLocalTask(ctx, tx, gid, kind == OpCreateTask)
}

// CompleteDelete records that Asana deleted the task of entry id: the task, its subtasks
// and every change still queued for them are removed, and then the local files of their
// attachments (downloaded, or copied for an upload or kept for a delete; #43).
func (s *Store) CompleteDelete(ctx context.Context, id int64, gid string) error {
	var files []string
	err := s.completeOp(ctx, id, func(tx *sql.Tx) error {
		var err error
		files, err = removeTaskTree(ctx, tx, gid, id)
		return err
	})
	if err != nil {
		return err
	}
	for _, f := range files {
		_ = s.RemoveAttachmentFile(f) // only inside the attachments folder; a file left is no loss
	}
	return nil
}

// removeTaskTree removes task gid, its subtasks, their dependencies and the changes queued
// for them. It returns the local attachment files they had, to delete once it is saved.
// The entries of approvals already sent, and entry done (the delete being completed) when
// it is an approval's, stay: they are kept, sent, until their approval is settled (#246).
func removeTaskTree(ctx context.Context, tx *sql.Tx, gid string, done int64) ([]string, error) {
	files, err := taskTreeFiles(ctx, tx, gid, true)
	if err != nil {
		return nil, err
	}
	rows, err := tx.QueryContext(ctx, `WITH RECURSIVE sub(gid) AS (
			SELECT ?1 UNION SELECT t.gid FROM tasks t JOIN sub ON t.parent_gid = sub.gid)
		SELECT o.id FROM outbox o WHERE o.task_gid IN (SELECT gid FROM sub)
			AND NOT (o.approval_id <> '' AND (o.state = ?2 OR o.id = ?3)) ORDER BY o.id`, gid, outbox.StateSent, done)
	if err != nil {
		return nil, err
	}
	ids, err := scanIDs(rows)
	if err != nil {
		return nil, err
	}
	var parent string
	if err := scanIfAny(tx.QueryRowContext(ctx, "SELECT parent_gid FROM tasks WHERE gid = ?", gid), &parent); err != nil {
		return nil, err
	}
	for _, id := range ids {
		if err := dropQueued(ctx, tx, id); err != nil {
			return nil, err
		}
	}
	for _, q := range []string{
		`WITH RECURSIVE sub(gid) AS (SELECT ? UNION SELECT t.gid FROM tasks t JOIN sub ON t.parent_gid = sub.gid)
		DELETE FROM task_dependencies WHERE task_gid IN (SELECT gid FROM sub) OR dependency_gid IN (SELECT gid FROM sub)`,
		`WITH RECURSIVE sub(gid) AS (SELECT ? UNION SELECT t.gid FROM tasks t JOIN sub ON t.parent_gid = sub.gid)
		DELETE FROM tasks WHERE gid IN (SELECT gid FROM sub)`,
	} {
		if _, err := tx.ExecContext(ctx, q, gid); err != nil {
			return nil, err
		}
	}
	if parent != "" {
		_, err = tx.ExecContext(ctx, "UPDATE tasks SET num_subtasks = max(0, num_subtasks - 1) WHERE gid = ?", parent)
	}
	return files, err
}

// taskTreeFiles lists the local attachment files of task gid and its subtasks: downloaded
// ones, and the copies kept by their queued attachment deletes and (with uploads) uploads.
// Without uploads, a file a queued upload still refers to is left out: the upload is
// recorded as a dropped change that shows where its copy is, to get the file back.
func taskTreeFiles(ctx context.Context, tx *sql.Tx, gid string, uploads bool) ([]string, error) {
	const sub = `WITH RECURSIVE sub(gid) AS (SELECT ? UNION SELECT t.gid FROM tasks t JOIN sub ON t.parent_gid = sub.gid)`
	rows, err := tx.QueryContext(ctx, sub+` SELECT local_path FROM attachments WHERE parent_gid IN (SELECT gid FROM sub) AND local_path <> ''`, gid)
	if err != nil {
		return nil, err
	}
	files, err := scanStrings(rows)
	if err != nil {
		return nil, err
	}
	ops, err := opsWhere(ctx, tx, nil, `kind IN (?, ?) AND task_gid IN (`+sub+` SELECT gid FROM sub)`,
		OpUploadAttachment, OpDeleteAttachment, gid)
	if err != nil {
		return nil, err
	}
	var ups []string
	for _, op := range ops {
		if p := attachmentPath(op); p != "" && op.Kind == OpUploadAttachment {
			ups = append(ups, p)
		} else if p != "" {
			files = append(files, p)
		}
	}
	if uploads {
		files = append(files, ups...)
	} else {
		files = slices.DeleteFunc(files, func(f string) bool { return slices.Contains(ups, f) })
	}
	slices.Sort(files)
	return slices.Compact(files), nil
}

// attachmentPath returns the local file an upload_attachment sends or a delete_attachment
// keeps, as far as its payload reads ("" for none, or another kind).
func attachmentPath(op Op) string {
	switch op.Kind {
	case OpUploadAttachment:
		p, _ := outbox.BestEffortPayload[outbox.UploadAttachment](op)
		return p.Path
	case OpDeleteAttachment:
		p, _ := outbox.BestEffortPayload[outbox.DeleteAttachment](op)
		return p.Path
	}
	return ""
}

// SetParentLocal makes task gid a subtask of parent ("" for a top-level task), at pos
// among the parent's subtasks (gids of subtasks, optional), and queues it. Consecutive
// changes of a task are one entry; changing back to the parent it had removes it.
func (s *Store) SetParentLocal(ctx context.Context, gid, parent string, pos Position, now time.Time) error {
	if gid == parent {
		return i18n.Errorf(tSubtaskSelf)
	}
	if parent == "" && !pos.IsZero() {
		return i18n.Errorf(tUnparentPosition)
	}
	if pos.Before != "" && pos.After != "" {
		return i18n.Errorf(tBeforeAndAfter)
	}
	return s.tx(ctx, func(tx *sql.Tx) error {
		if err := refuseDeleted(ctx, tx, gid, parent, pos.Before, pos.After); err != nil {
			return err
		}
		var current string
		err := tx.QueryRowContext(ctx, "SELECT parent_gid FROM tasks WHERE gid = ?", gid).Scan(&current)
		if errors.Is(err, sql.ErrNoRows) {
			return fmt.Errorf("task %s: %w", gid, ErrNotFound)
		}
		if err != nil {
			return err
		}
		var parentName string
		if parent != "" {
			err := tx.QueryRowContext(ctx, "SELECT name FROM tasks WHERE gid = ?", parent).Scan(&parentName)
			if errors.Is(err, sql.ErrNoRows) {
				return fmt.Errorf("task %s: %w", parent, ErrNotFound)
			}
			if err != nil {
				return err
			}
			// not under itself: walk up from the new parent
			var n int
			if err := tx.QueryRowContext(ctx, `WITH RECURSIVE up(gid) AS (
					SELECT ? UNION SELECT t.parent_gid FROM tasks t JOIN up ON t.gid = up.gid WHERE t.parent_gid <> '')
				SELECT count(*) FROM up WHERE gid = ?`, parent, gid).Scan(&n); err != nil {
				return err
			}
			if n > 0 {
				return i18n.Errorf(tSubtaskUnderOwn)
			}
		}
		for _, anchor := range []string{pos.Before, pos.After} {
			if anchor == "" {
				continue
			}
			var p string
			err := tx.QueryRowContext(ctx, "SELECT parent_gid FROM tasks WHERE gid = ?", anchor).Scan(&p)
			if errors.Is(err, sql.ErrNoRows) {
				return fmt.Errorf("task %s: %w", anchor, ErrNotFound)
			}
			if err != nil {
				return err
			}
			if p != parent || anchor == gid {
				return i18n.Errorf(tAnchorNotSibling, anchor)
			}
		}
		if current == parent && pos.IsZero() {
			return nil
		}
		op, err := findOp(ctx, tx, OpSetParent, gid)
		if err != nil {
			return err
		}
		if op == nil {
			var position sql.NullInt64
			if err := tx.QueryRowContext(ctx, "SELECT subtask_position FROM tasks WHERE gid = ?", gid).Scan(&position); err != nil {
				return err
			}
			base := map[string]any{"parent": current}
			if current != "" { // a top-level task has no place among subtasks
				if err := recordPlace(ctx, tx, base, subtaskList(current), gid, position); err != nil {
					return err
				}
			}
			op = &Op{Kind: OpSetParent, TaskGID: gid, Base: base,
				State: OpPending, CreatedAt: formatTime(now)}
		}
		if err := setParent(ctx, tx, gid, parent); err != nil {
			return err
		}
		if op.Base["parent"] == parent && pos.IsZero() { // back where it started
			if err := restoreSubtaskPosition(ctx, tx, gid, op.Base); err != nil {
				return err
			}
			if op.ID == 0 {
				return nil
			}
			if err := dropQueued(ctx, tx, op.ID); err != nil {
				return err
			}
			return checkQueuedDeletes(ctx, tx, gid)
		}
		// Without a place, Asana puts it last, as the cache does with a place not known.
		if err := placeSubtask(ctx, tx, gid, parent, pos); err != nil {
			return err
		}
		if !pos.IsZero() && op.ID != 0 {
			// A place is next to a task that may have moved since: go after those moves.
			if err := requeue(ctx, tx, op, now); err != nil {
				return err
			}
		}
		return savePayload(ctx, tx, op, outbox.SetParent{Parent: parent, ParentName: parentName,
			InsertBefore: pos.Before, InsertAfter: pos.After})
	})
}

// setParent moves a task under parent ("" none) locally, keeping the parents' subtask
// counts right. Its place among the new parent's subtasks is not known until placed
// (placeSubtask).
func setParent(ctx context.Context, tx *sql.Tx, gid, parent string) error {
	var current string
	if err := tx.QueryRowContext(ctx, "SELECT parent_gid FROM tasks WHERE gid = ?", gid).Scan(&current); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil // gone meanwhile
		}
		return err
	}
	if current == parent {
		return nil
	}
	for _, q := range []struct {
		sql string
		arg string
	}{
		{"UPDATE tasks SET num_subtasks = max(0, num_subtasks - 1) WHERE gid = ?", current},
		{"UPDATE tasks SET num_subtasks = num_subtasks + 1 WHERE gid = ?", parent},
	} {
		if q.arg == "" {
			continue
		}
		if _, err := tx.ExecContext(ctx, q.sql, q.arg); err != nil {
			return err
		}
	}
	_, err := tx.ExecContext(ctx, "UPDATE tasks SET parent_gid = ?, subtask_position = NULL WHERE gid = ?", parent, gid)
	return err
}

// restoreSubtaskPosition gives a task back its place among its parent's subtasks that
// base (of a parent change it no longer makes) recorded, when it recorded one.
func restoreSubtaskPosition(ctx context.Context, tx *sql.Tx, gid string, base map[string]any) error {
	parent, _ := base["parent"].(string)
	return restorePlace(ctx, tx, base, subtaskList(parent), gid, func(p sql.NullInt64) error {
		_, err := tx.ExecContext(ctx, "UPDATE tasks SET subtask_position = ? WHERE gid = ?", p, gid)
		return err
	})
}

// reapplySetParent keeps an unsent parent change of a task after a pull. An unreadable
// payload (held) is applied as far as it reads.
func reapplySetParent(ctx context.Context, tx *sql.Tx, gid string) error {
	op, err := findLastOp(ctx, tx, `SELECT id FROM outbox
		WHERE kind = ? AND task_gid = ? AND `+stateSQL("state", outbox.Reapplied)+` ORDER BY id DESC LIMIT 1`, OpSetParent, gid)
	if op == nil || err != nil {
		return err
	}
	p, _ := outbox.BestEffortPayload[outbox.SetParent](*op)
	// Only the parent: the parents' subtask counts are the local ones (SetParentLocal
	// counted the change) until a pull of the parent itself brings Asana's. Its place
	// stays if the pull had it under that parent already, else it goes where the change
	// puts it.
	if _, err = tx.ExecContext(ctx, `UPDATE tasks SET parent_gid = ?1,
		subtask_position = CASE WHEN parent_gid = ?1 THEN subtask_position END WHERE gid = ?2`, p.Parent, gid); err != nil {
		return err
	}
	return placeSubtask(ctx, tx, gid, p.Parent, insertPosition(p.InsertBefore, p.InsertAfter))
}

// refuseDeleted refuses to use tasks whose delete is queued (or that go with one): Asana
// would delete a task moved under them, and a place next to them does not last.
func refuseDeleted(ctx context.Context, tx *sql.Tx, gids ...string) error {
	for _, g := range gids {
		if g == "" {
			continue
		}
		var n int
		if err := tx.QueryRowContext(ctx, "SELECT count(*) FROM "+deletedTasks+" WHERE gid = ?", g).Scan(&n); err != nil {
			return err
		}
		if n > 0 {
			return i18n.Errorf(tTaskDeleting, g)
		}
	}
	return nil
}

// TaskDeletesQueuedIn reports whether a delete is queued (in any state) for a task in
// section sectionGID, or for its parent: Asana deletes only an empty section, so its
// delete waits for them.
func (s *Store) TaskDeletesQueuedIn(ctx context.Context, sectionGID string) (bool, error) {
	var n int
	err := s.db.QueryRowContext(ctx, `SELECT count(*) FROM task_memberships WHERE section_gid = ?
		AND task_gid IN `+deletedTasks, sectionGID).Scan(&n)
	return n > 0, err
}

// TaskDeleteQueued reports whether a delete is queued (in any state) for task gid, or for a
// task it is a subtask of.
func (s *Store) TaskDeleteQueued(ctx context.Context, gid string) (bool, error) {
	var n int
	err := s.db.QueryRowContext(ctx, "SELECT count(*) FROM "+deletedTasks+" WHERE gid = ?", gid).Scan(&n)
	return n > 0, err
}

// requeue takes entry op out of its place in the queue: saving it adds it at the end
// (with its base), after the changes queued since. The record has the old number's
// discarded line (requeued) and, once it is saved, the new number's queued line with the
// old number (prev_op).
func requeue(ctx context.Context, tx *sql.Tx, op *Op, now time.Time) error {
	old, err := dropQueuedOp(withDropWhy(ctx, audit.ReasonRequeued), tx, op.ID)
	if err != nil {
		return err
	}
	if buf := auditBufOf(tx); buf != nil && old != nil {
		buf.requeued[op] = *old
	}
	op.ID, op.CreatedAt = 0, formatTime(now)
	return nil
}

// undoSetParentsTo discards the parent changes that put a task under gid, which is going
// away (a task never sent, discarded or dropped): the tasks go back to their parents.
// record (nil: none) gets each change before it is dropped.
func undoSetParentsTo(ctx context.Context, tx *sql.Tx, gid string, record func(op *Op) error) error {
	if gid == "" {
		return nil
	}
	ops, err := opsWhere(ctx, tx, nil, "kind = ?", OpSetParent)
	if err != nil {
		return err
	}
	for _, op := range ops {
		p, _ := outbox.BestEffortPayload[outbox.SetParent](op)
		if p.Parent == "" {
			continue
		}
		// (the entry keeps the local gid of a parent made offline and created since)
		if to, err := realTaskGID(ctx, tx, p.Parent); err != nil {
			return err
		} else if to != gid && p.Parent != gid {
			continue
		}
		// (read again: discarding one may have changed or removed another)
		op, err := getOpTx(ctx, tx, op.ID)
		if errors.Is(err, ErrNotFound) {
			continue
		}
		if err != nil {
			return err
		}
		if record != nil {
			if err := record(op); err != nil {
				return err
			}
		}
		if err := discardOpTx(ctx, tx, op); err != nil {
			return err
		}
	}
	return nil
}

// undoSetParentsInto is undoSetParentsTo for task gid and every subtask under it, from the
// top: a task that goes back out of the tree keeps the changes that put others under it.
func undoSetParentsInto(ctx context.Context, tx *sql.Tx, gid string, record func(op *Op) error) error {
	done := map[string]bool{}
	for next := gid; next != ""; {
		done[next] = true
		if err := undoSetParentsTo(ctx, tx, next, record); err != nil {
			return err
		}
		tree, err := queryStrings(ctx, tx, `WITH RECURSIVE sub(gid, depth) AS (
				SELECT ?, 0 UNION SELECT t.gid, depth + 1 FROM tasks t JOIN sub ON t.parent_gid = sub.gid WHERE depth < 100)
			SELECT gid FROM sub ORDER BY depth, gid`, gid)
		if err != nil {
			return err
		}
		next = ""
		if i := slices.IndexFunc(tree, func(g string) bool { return !done[g] }); i >= 0 {
			next = tree[i]
		}
	}
	return nil
}

func scanStrings(rows *sql.Rows) ([]string, error) {
	defer rows.Close()
	var out []string
	for rows.Next() {
		var v string
		if err := rows.Scan(&v); err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, rows.Err()
}

// ResolveMoveNear resolves where moving task taskGID next to task anchor puts it: the
// project as ResolveMove picks it, and the section anchor is in there.
func (s *Store) ResolveMoveNear(ctx context.Context, taskGID, project, anchor string) (projectGID, sectionGID string, err error) {
	if projectGID, err = s.resolveMoveProject(ctx, taskGID, project); err != nil {
		return "", "", err
	}
	err = s.db.QueryRowContext(ctx, "SELECT section_gid FROM task_memberships WHERE task_gid = ? AND project_gid = ?", anchor, projectGID).Scan(&sectionGID)
	if errors.Is(err, sql.ErrNoRows) || (err == nil && sectionGID == "") {
		return "", "", i18n.Errorf(tAnchorNoSection, anchor)
	}
	return projectGID, sectionGID, err
}
