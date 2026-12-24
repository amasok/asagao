package store

import (
	"context"
	"database/sql"
	"errors"
	"slices"

	"github.com/amasok/asagao/internal/domain/outbox"
)

func init() {
	registerEditor(entryEditor{
		keys:    keyOf("project:", "project"), // (as a project's membership)
		check:   checkMoveEntry,
		base:    baseMoveEntry,
		refresh: refreshByUndo,
		apply:   reapplyMove,
	}, OpMoveTask)
}

// checkMoveEntry is the check of a move's entries: the project (one the task is in), the
// section of it, and the task it goes next to.
func checkMoveEntry(ctx context.Context, tx *sql.Tx, c *entryCheck, k string) error {
	v := outbox.FieldStr(*c.next, k)
	switch k {
	case "project":
		if _, err := checkProjectTx(ctx, tx, c.ws, v); err != nil {
			return err
		}
		return checkMemberTx(ctx, tx, c.op, v)
	case "section":
		name, err := checkSectionTx(ctx, tx, c.a, outbox.FieldStr(*c.next, "project"), v)
		if err != nil {
			return err
		}
		if v != "" {
			c.names["section_name"] = name
		}
	case "insert_before", "insert_after":
		return checkAnchorTx(ctx, tx, c, v)
	}
	return nil
}

// baseMoveEntry is the base of a move changed to be in another project: where the task is
// in that one.
func baseMoveEntry(ctx context.Context, tx *sql.Tx, op Op, next *Op) error {
	project := outbox.FieldStr(*next, "project")
	if project == outbox.FieldStr(op, "project") {
		return nil
	}
	base, err := moveBaseTx(ctx, tx, op.TaskGID, project)
	if err != nil {
		return err
	}
	next.Base = base
	return nil
}

// The order of tasks as Asana has it (#51).
//
// task_memberships.position is a task's place in its section, tasks.subtask_position its
// place among its parent's subtasks; only their order counts, within one section or one
// parent. They come from Asana's listings (SetProjectTaskOrder, SetSectionTaskOrder,
// SetSubtaskOrder), and a local move puts the task where Asana will (placeInSection,
// placeSubtask), so the cache shows the new order before it is sent. NULL is not known: a
// task stored before #51, moved to another section or parent, or created here. Such tasks
// come after the known ones, in the order used before (listOrder, subtaskOrder).

// listOrder is the order of ListTasks without a known position (and before #51).
const listOrder = "t.completed, t.due_on = '', t.due_on, t.due_at IS NULL, t.due_at, t.name"

// subtaskOrder is the order of a task's subtasks without a known position (and before #51).
const subtaskOrder = "t.created_at, t.gid"

// SetProjectTaskOrder records the order of a project's tasks as a full listing of it gives
// them (GET /tasks?project=, in the project's order). Tasks of the project not listed lose
// their place. Unsent moves of the project are put back where they go.
func (s *Store) SetProjectTaskOrder(ctx context.Context, projectGID string, gids []string) error {
	return s.tx(ctx, func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, "UPDATE task_memberships SET position = NULL WHERE project_gid = ?", projectGID); err != nil {
			return err
		}
		for i, g := range gids {
			if _, err := tx.ExecContext(ctx, "UPDATE task_memberships SET position = ? WHERE task_gid = ? AND project_gid = ?",
				i, g, projectGID); err != nil {
				return err
			}
		}
		return reapplyMoves(ctx, tx, projectGID)
	})
}

// SetSectionTaskOrder records the order of a section's tasks as Asana lists them (GET
// /sections/{gid}/tasks). Tasks of the section not listed lose their place; a listed task
// the cache has in another section is left alone. Unsent moves of the section's project
// are put back where they go. An unknown section is ignored.
func (s *Store) SetSectionTaskOrder(ctx context.Context, sectionGID string, gids []string) error {
	return s.tx(ctx, func(tx *sql.Tx) error {
		var project string
		err := tx.QueryRowContext(ctx, "SELECT project_gid FROM sections WHERE gid = ?", sectionGID).Scan(&project)
		if errors.Is(err, sql.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, "UPDATE task_memberships SET position = NULL WHERE section_gid = ? AND project_gid = ?",
			sectionGID, project); err != nil {
			return err
		}
		for i, g := range gids {
			if _, err := tx.ExecContext(ctx, "UPDATE task_memberships SET position = ? WHERE task_gid = ? AND section_gid = ? AND project_gid = ?",
				i, g, sectionGID, project); err != nil {
				return err
			}
		}
		return reapplyMoves(ctx, tx, project)
	})
}

// SetSubtaskOrder records the order of a task's subtasks as Asana lists them (GET
// /tasks/{gid}/subtasks). Subtasks not listed lose their place; a listed task the cache
// has under another parent is left alone. Unsent parent changes into it are put back
// where they go.
func (s *Store) SetSubtaskOrder(ctx context.Context, parentGID string, gids []string) error {
	return s.tx(ctx, func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, "UPDATE tasks SET subtask_position = NULL WHERE parent_gid = ?", parentGID); err != nil {
			return err
		}
		for i, g := range gids {
			if _, err := tx.ExecContext(ctx, "UPDATE tasks SET subtask_position = ? WHERE gid = ? AND parent_gid = ?",
				i, g, parentGID); err != nil {
				return err
			}
		}
		return reapplyParentMoves(ctx, tx, parentGID)
	})
}

// placeInSection puts a task, which the cache has in section (of project), where a move
// there puts it in Asana: next to pos.Before / pos.After, else at the top of the section
// when it came from another one (POST /sections/{gid}/addTask inserts at the top).
// Otherwise its place stays.
func placeInSection(ctx context.Context, tx *sql.Tx, gid, project, section string, pos Position, fromOther bool) error {
	var err error
	switch {
	case pos.Before != "":
		_, err = reorder(ctx, tx, sectionList(project, section), gid, pos.Before, false)
	case pos.After != "":
		_, err = reorder(ctx, tx, sectionList(project, section), gid, pos.After, true)
	case fromOther:
		_, err = reorder(ctx, tx, sectionList(project, section), gid, "", false)
	}
	return err
}

// placeSubtask puts a subtask next to pos.Before / pos.After among its parent's subtasks,
// as POST /tasks/{gid}/setParent does. Without a position its place stays.
func placeSubtask(ctx context.Context, tx *sql.Tx, gid, parent string, pos Position) error {
	var err error
	switch {
	case pos.Before != "":
		_, err = reorder(ctx, tx, subtaskList(parent), gid, pos.Before, false)
	case pos.After != "":
		_, err = reorder(ctx, tx, subtaskList(parent), gid, pos.After, true)
	}
	return err
}

// orderedList is a group of tasks that has an order: how to read it in order, and how to
// write a task's place in it.
type orderedList struct {
	query  string
	args   []any
	update string // args: position, task gid, then args
}

func sectionList(project, section string) orderedList {
	return orderedList{
		query: `SELECT m.task_gid FROM task_memberships m JOIN tasks t ON t.gid = m.task_gid
			WHERE m.project_gid = ? AND m.section_gid = ? ORDER BY m.position IS NULL, m.position, ` + listOrder,
		args:   []any{project, section},
		update: "UPDATE task_memberships SET position = ? WHERE task_gid = ? AND project_gid = ? AND section_gid = ?",
	}
}

func subtaskList(parent string) orderedList {
	return orderedList{
		query: `SELECT t.gid FROM tasks t WHERE t.parent_gid = ?
			ORDER BY t.subtask_position IS NULL, t.subtask_position, ` + subtaskOrder,
		args:   []any{parent},
		update: "UPDATE tasks SET subtask_position = ? WHERE gid = ? AND parent_gid = ?",
	}
}

// reorder moves gid in l just before (or after) anchor, or to the top when anchor is "",
// and numbers the list again. If gid or anchor is not in the list, nothing changes (moved
// is false).
func reorder(ctx context.Context, tx *sql.Tx, l orderedList, gid, anchor string, after bool) (moved bool, _ error) {
	list, err := l.read(ctx, tx)
	if err != nil {
		return false, err
	}
	i := slices.Index(list, gid)
	if i < 0 || anchor == gid {
		return false, nil
	}
	list = slices.Delete(list, i, i+1)
	at := 0
	if anchor != "" {
		if at = slices.Index(list, anchor); at < 0 {
			return false, nil
		}
		if after {
			at++
		}
	}
	list = slices.Insert(list, at, gid)
	for i, g := range list {
		if _, err := tx.ExecContext(ctx, l.update, append([]any{i, g}, l.args...)...); err != nil {
			return false, err
		}
	}
	return true, nil
}

func (l orderedList) read(ctx context.Context, tx *sql.Tx) ([]string, error) {
	rows, err := tx.QueryContext(ctx, l.query, l.args...)
	if err != nil {
		return nil, err
	}
	return scanStrings(rows)
}

// recordPlace adds to an outbox base where gid is in l, to give it back (restorePlace):
// "position" (nil if not known) and, when known, "after": the task just before it ("" if
// it is first).
func recordPlace(ctx context.Context, tx *sql.Tx, base map[string]any, l orderedList, gid string, position sql.NullInt64) error {
	base["position"] = positionValue(position)
	if !position.Valid {
		return nil
	}
	list, err := l.read(ctx, tx)
	if err != nil {
		return err
	}
	switch i := slices.Index(list, gid); {
	case i == 0:
		base["after"] = ""
	case i > 0:
		base["after"] = list[i-1]
	}
	return nil
}

// restorePlace gives gid back the place in l that base recorded (recordPlace): after the
// same task as then, or, if it is gone from l, the number it had. setNumber writes a
// number (or NULL). A base without a place leaves it as it is.
func restorePlace(ctx context.Context, tx *sql.Tx, base map[string]any, l orderedList, gid string,
	setNumber func(sql.NullInt64) error) error {
	p, ok := basePosition(base)
	if !ok {
		return nil
	}
	if !p.Valid {
		return setNumber(p)
	}
	if after, ok := base["after"].(string); ok {
		if moved, err := reorder(ctx, tx, l, gid, after, after != ""); err != nil || moved {
			return err
		}
	}
	return setNumber(p)
}

// insertPosition is the place an outbox payload asks for (insert_before / insert_after).
func insertPosition(before, after string) Position {
	return Position{Before: before, After: after}
}

// reapplyMoves puts the tasks with an unsent move in project where the moves put them,
// after a listing of Asana's order (which does not have them yet).
func reapplyMoves(ctx context.Context, tx *sql.Tx, project string) error {
	ops, err := opsWhere(ctx, tx, payloadIs(func(p outbox.MoveTask) bool { return project != "" && p.Project == project }),
		"kind = ? AND "+stateSQL("state", outbox.Reapplied), OpMoveTask)
	if err != nil {
		return err
	}
	for _, op := range ops {
		if err := reapplyMove(ctx, tx, op); err != nil {
			return err
		}
	}
	return nil
}

// reapplyMove applies an unsent move of a task (entry op) again: its section, and its
// place there. An unreadable payload (held) is applied as far as it reads.
func reapplyMove(ctx context.Context, tx *sql.Tx, op Op) error {
	p, _ := outbox.BestEffortPayload[outbox.MoveTask](op)
	if err := setSection(ctx, tx, op.TaskGID, p.Project, p.Section); err != nil {
		return err
	}
	from, _ := op.Base["section"].(string)
	return placeInSection(ctx, tx, op.TaskGID, p.Project, p.Section, insertPosition(p.InsertBefore, p.InsertAfter), from != p.Section)
}

// reapplyParentMoves puts the subtasks with an unsent, placed parent change into parent
// where the changes put them, after a listing of Asana's order.
func reapplyParentMoves(ctx context.Context, tx *sql.Tx, parent string) error {
	ops, err := opsWhere(ctx, tx, payloadIs(func(p outbox.SetParent) bool { return parent != "" && p.Parent == parent }),
		"kind = ? AND "+stateSQL("state", outbox.Reapplied), OpSetParent)
	if err != nil {
		return err
	}
	for _, op := range ops {
		p, _ := outbox.BestEffortPayload[outbox.SetParent](op)
		if err := placeSubtask(ctx, tx, op.TaskGID, parent, insertPosition(p.InsertBefore, p.InsertAfter)); err != nil {
			return err
		}
	}
	return nil
}

// sectionPosition is a task's place in its section of project (NULL if not known).
func sectionPosition(ctx context.Context, tx *sql.Tx, gid, project string) (sql.NullInt64, error) {
	var p sql.NullInt64
	err := tx.QueryRowContext(ctx, "SELECT position FROM task_memberships WHERE task_gid = ? AND project_gid = ?", gid, project).Scan(&p)
	if errors.Is(err, sql.ErrNoRows) {
		return p, nil
	}
	return p, err
}

// basePosition is the place an outbox entry's base recorded ("position"), if any.
func basePosition(base map[string]any) (sql.NullInt64, bool) {
	v, ok := base["position"]
	if !ok {
		return sql.NullInt64{}, false
	}
	f, ok := v.(float64)
	if !ok {
		return sql.NullInt64{}, true // recorded as not known
	}
	return sql.NullInt64{Int64: int64(f), Valid: true}, true
}

// positionValue is p as an outbox base value: its number, or nil if not known.
func positionValue(p sql.NullInt64) any {
	if !p.Valid {
		return nil
	}
	return p.Int64
}
