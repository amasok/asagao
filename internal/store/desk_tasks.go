package store

import (
	"context"
	"database/sql"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/amasok/asagao/internal/domain/desk"
	"github.com/amasok/asagao/internal/domain/gid"
	"github.com/amasok/asagao/internal/readmodel"
)

// Local-only tasks (Issue #99). A task of a project is in one of its sections (the first
// one unless said otherwise); a subtask is in its parent's project, in no section. The
// order is position: among the top-level tasks of a section, or among the subtasks of a
// parent.

// deskTaskShown is the condition (on desk_tasks as t) of the tasks that are on the desk:
// not sent to Asana, or being sent ("local:..."). A task sent to Asana stays as a mark
// (its gid, name and where it went) that lists leave out.
var deskTaskShown = deskNotDone("t")

// writableTask reads task g for a write: ErrNotFound, or *readmodel.DeskSentError while
// it is being sent to Asana or once it was.
func (w *deskWrite) writableTask(g string) (readmodel.DeskTaskRow, error) {
	if err := checkDeskGID("task", g); err != nil {
		return readmodel.DeskTaskRow{}, err
	}
	t, err := deskTaskRow(w.ctx, w.tx, g)
	if err != nil {
		return t, err
	}
	return t, sentError("task", g, t.SentTo, "")
}

// DeskCreateTask creates a local-only task and returns its gid. With ParentGID it is a
// subtask (after the parent's others); else it goes to ProjectGID's SectionGID (its first
// section when ""), after the others there; with neither, to the default project (作業メモ,
// created in the same transaction when there is none).
func (s *Store) DeskCreateTask(ctx context.Context, nt desk.NewTask, by string, now time.Time) (string, error) {
	return s.DeskCreateTaskFields(ctx, nt, nil, by, now)
}

// DeskCreateTaskFields is DeskCreateTask with the local values sets of the custom fields
// of where the task is placed (Issue #280, design.md 4.1), checked as DeskSetFields checks
// them and written in the same transaction: the task and its values, or nothing.
func (s *Store) DeskCreateTaskFields(ctx context.Context, nt desk.NewTask, sets []readmodel.DeskFieldSet, by string, now time.Time) (string, error) {
	if err := nt.Check(); err != nil {
		return "", err
	}
	g := newDeskGID()
	err := s.deskTx(ctx, by, now, func(w *deskWrite) error {
		if err := w.createTask(g, nt); err != nil {
			return err
		}
		if len(sets) == 0 {
			return nil
		}
		t, err := deskTaskRow(w.ctx, w.tx, g)
		if err != nil {
			return err
		}
		usable, err := deskFieldsOf(w.ctx, w.tx, t)
		if err != nil {
			return err
		}
		for _, f := range sets {
			if f.Value == nil || f.Append != "" || f.Check {
				return fmt.Errorf("custom field %s: a task being created takes a value only", f.FieldGID)
			}
			if _, _, err := w.setField(g, usable, f.FieldGID, normalizeCFValue(f.Value)); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return "", err
	}
	return g, nil
}

// createTask is DeskCreateTask's write of task g within w.
func (w *deskWrite) createTask(g string, nt desk.NewTask) error {
	{
		project, section, parent := nt.ProjectGID, nt.SectionGID, nt.ParentGID
		anchor := "" // the Asana task the new task hangs on (Issue #151)
		var parentRow readmodel.DeskTaskRow
		switch {
		case desk.IsAnchor(parent): // right under an Asana task: no project
			if _, err := w.anchorTask(parent); err != nil {
				return err
			}
			if err := w.checkAnchorSubtasks(parent); err != nil {
				return err
			}
			project, section, anchor = "", "", parent
		case parent != "":
			p, err := w.writableTask(parent)
			if err != nil {
				return err
			}
			project, section = p.ProjectGID, ""
			if project == "" { // under a task that hangs on an Asana task
				if anchor, err = anchorOf(w.ctx, w.tx, p); err != nil {
					return err
				}
			}
			parentRow = p
		case project == "" && section != "":
			var err error
			if project, err = w.projectOfSection(section); err != nil {
				return err
			}
		case project == "":
			var err error
			if project, err = w.defaultProject(); err != nil {
				return err
			}
		}
		switch {
		case parent == "": // in a section of a local or an Asana project (Issue #151)
			var err error
			if section, err = w.placeIn(project, section, 1); err != nil {
				return err
			}
		case desk.IsAnchor(project): // under a task placed in an Asana project
			if err := w.checkProjectTasks(project, 1); err != nil {
				return err
			}
		case project != "":
			if _, err := w.writableProject(project); err != nil {
				return err
			}
		}
		if err := w.touchAnchor(anchor); err != nil {
			return err
		}
		if parent == "" {
			if err := w.touchPlace(project, section); err != nil {
				return err
			}
		} else if desk.IsAnchor(project) {
			if err := w.touchAnchorOf(parentRow); err != nil {
				return err
			}
		}
		completedAt := ""
		if nt.Completed {
			completedAt = w.at
		}
		assignee := nt.AssigneeFor(w.by) // (Issue #296, design.md 2.2)
		assigneeBy, assigneeAt := "", ""
		if assignee != "" {
			assigneeBy, assigneeAt = w.by, w.at
		}
		if assignee == desk.AssigneeMe && !nt.Completed {
			if err := w.checkAgentAssignedMe(); err != nil {
				return err
			}
		}
		if _, err := w.exec(`INSERT INTO desk_tasks(gid, project_gid, section_gid, parent_gid, name, notes_md,
			completed, completed_at, due_on, start_on, position, created_at, created_by, changed_at, changed_by, resource_subtype,
			assignee, assignee_by, assignee_at)
			VALUES(?1, ?2, ?3, ?4, ?5, ?6, ?7, ?8, ?9, ?10,
				(SELECT COALESCE(max(position), 0) + 1 FROM desk_tasks WHERE project_gid = ?2 AND section_gid = ?3 AND parent_gid = ?4),
				?11, ?12, ?11, ?12, ?13, ?14, ?15, ?16)`,
			g, project, section, parent, nt.Name, nt.NotesMD, nt.Completed, completedAt, nt.DueOn, nt.StartOn,
			w.at, w.by, desk.SubtypeOf(nt.Subtype), assignee, assigneeBy, assigneeAt); err != nil {
			return err
		}
		return w.log(desk.ActionCreateTask, g, project, nt.Name)
	}
}

// sectionOf checks that section is one of project's, or returns the project's first
// section for "".
func (w *deskWrite) sectionOf(project, section string) (string, error) {
	if section == "" {
		return w.firstSection(project)
	}
	sec, err := w.writableSection(section)
	if err != nil {
		return "", err
	}
	if sec.ProjectGID != project {
		return "", fmt.Errorf("local section %s is not in local project %s: %w", section, project, ErrNotFound)
	}
	return section, nil
}

// DeskUpdateTask changes fields of a local-only task. When c.ReadChangedAt is set and
// the task changed since (another process wrote it), the changes are still written, and
// overwritten is the task as it was just before; else it is nil. It is handed to keep
// (nil: nothing kept) in the same transaction, before the write: when keep fails,
// nothing is written (what was overwritten is never lost).
func (s *Store) DeskUpdateTask(ctx context.Context, g string, c desk.TaskChanges, by string, now time.Time,
	keep func(readmodel.DeskTaskRow) error) (overwritten *readmodel.DeskTaskRow, err error) {
	// Before the task is looked up: a task not found has its changes kept in a backup
	// file, which a text over the limits must not reach either.
	if err := c.CheckText(); err != nil {
		return nil, err
	}
	err = s.deskTx(ctx, by, now, func(w *deskWrite) error {
		overwritten = nil
		return w.updateTask(g, c, keep, &overwritten)
	})
	if err != nil {
		return nil, err
	}
	return overwritten, nil
}

// updateTask is DeskUpdateTask inside a write: *overwritten is set when the task changed
// since c.ReadChangedAt. The row it logs keeps what the fields were before (desk_undo.go).
func (w *deskWrite) updateTask(g string, c desk.TaskChanges, keep func(readmodel.DeskTaskRow) error, overwritten **readmodel.DeskTaskRow) error {
	t, err := w.writableTask(g)
	if err != nil {
		return err
	}
	was := t
	if err := c.Check(t.StartOn, t.DueOn, t.ResourceSubtype); err != nil {
		return err
	}
	if c.Empty() {
		return nil
	}
	// an agent may not take a task off the user (Issue #296, design.md 4.2): the
	// assignee and the completion together, before anything is written
	var assignee *string
	if c.Assignee != nil {
		a, _ := desk.ParseAssignee(*c.Assignee) // (CheckText read it)
		if a != t.Assignee {
			assignee = &a
		}
	}
	if err := w.checkAgentWrite(t, desk.AgentWrite{Assignee: assignee,
		Complete: c.Completed != nil && *c.Completed}); err != nil {
		return err
	}
	// one more incomplete task an agent made the user's (made so now, or reopened)
	// is counted against desk.MaxAgentAssignedMe
	countedAfter := func() bool {
		a, by, done := t.Assignee, t.AssigneeBy, t.Completed
		if assignee != nil {
			a, by = *assignee, w.by
		}
		if c.Completed != nil {
			done = *c.Completed
		}
		return a == desk.AssigneeMe && desk.IsAI(by) && !done
	}
	countedBefore := t.Assignee == desk.AssigneeMe && desk.IsAI(t.AssigneeBy) && !t.Completed
	if countedAfter() && !countedBefore {
		if err := w.checkAgentAssignedMe(); err != nil {
			return err
		}
	}
	if c.ReadChangedAt != "" && c.ReadChangedAt != t.ChangedAt {
		*overwritten = &was
	}
	action := desk.ActionUpdateTask
	sets, args := []string{}, []any{}
	set := func(col string, v any) {
		sets = append(sets, col+" = ?")
		args = append(args, v)
	}
	if c.Name != nil {
		set("name", *c.Name)
		t.Name = *c.Name
	}
	if c.NotesMD != nil {
		set("notes_md", *c.NotesMD)
	}
	if c.DueOn != nil {
		set("due_on", *c.DueOn)
	}
	if c.StartOn != nil {
		set("start_on", *c.StartOn)
	}
	if c.Subtype != nil {
		set("resource_subtype", desk.SubtypeOf(*c.Subtype))
	}
	if assignee != nil {
		set("assignee", *assignee)
		if *assignee == "" {
			set("assignee_by", "")
			set("assignee_at", "")
		} else {
			set("assignee_by", w.by)
			set("assignee_at", w.at)
		}
	}
	if c.Completed != nil && *c.Completed != t.Completed {
		set("completed", *c.Completed)
		if *c.Completed {
			set("completed_at", w.at)
		} else {
			set("completed_at", "")
		}
		if c.Name == nil && c.NotesMD == nil && c.DueOn == nil && c.StartOn == nil && c.Subtype == nil && assignee == nil &&
			!c.HasDeps() {
			action = desk.ActionReopenTask
			if *c.Completed {
				action = desk.ActionCompleteTask
			}
		}
	}
	// its dependencies and dependents (Issue #296, design.md 3.4): in the same
	// transaction, so that a link refused writes nothing of the fields either
	waiting, err := w.applyDeps(t, c)
	if err != nil {
		return err
	}
	for _, wg := range waiting { // (the waiting tasks change; t itself below)
		if wg != g {
			if err := w.touchDepWaiting(wg); err != nil {
				return err
			}
		}
	}
	if len(sets) == 0 && !slices.Contains(waiting, g) {
		*overwritten = nil
		return nil // completed as it was: nothing changes
	}
	if *overwritten != nil && keep != nil {
		if err := keep(**overwritten); err != nil {
			return err
		}
	}
	set("changed_at", w.at)
	set("changed_by", w.by)
	if _, err := w.exec("UPDATE desk_tasks SET "+strings.Join(sets, ", ")+" WHERE gid = ?", append(args, g)...); err != nil {
		return err
	}
	if err := w.touchAnchorOf(t); err != nil {
		return err
	}
	is, err := deskTaskRow(w.ctx, w.tx, g) // (as it is read back)
	if err != nil {
		return err
	}
	return w.logRow(activityRow{action: action, target: g, project: t.ProjectGID, name: t.Name,
		before: changedFields(taskFields(was), taskFields(is))})
}

// DeskMoveTask moves a local-only task to section (of project; its first one when "") of
// a local project, before pos.Before or after pos.After (a task of that section), or to
// the end of it. A subtask becomes a top-level task; its subtasks go with it.
func (s *Store) DeskMoveTask(ctx context.Context, g, project, section string, pos Position, by string, now time.Time) error {
	return s.deskTx(ctx, by, now, func(w *deskWrite) error {
		t, err := w.writableTask(g)
		if err != nil {
			return err
		}
		oldAnchor, err := anchorOf(w.ctx, w.tx, t)
		if err != nil {
			return err
		}
		if err := w.touchAnchor(oldAnchor); err != nil {
			return err
		}
		if project == "" && section != "" {
			if project, err = w.projectOfSection(section); err != nil {
				return err
			}
		}
		if project == "" {
			project = t.ProjectGID
		}
		if project == "" { // a task that hangs on an Asana task: say where to
			return fmt.Errorf("task %s hangs on an Asana task; give the project to move it to: %w", g, ErrNotFound)
		}
		more := 0 // the tasks coming into the project: it and its subtasks
		if project != t.ProjectGID {
			subs, err := deskDescendants(w.ctx, w.tx, g)
			if err != nil {
				return err
			}
			more = 1 + len(subs)
		}
		if section, err = w.placeIn(project, section, more); err != nil {
			return err
		}
		oldProject, oldSection, err := placedOf(w.ctx, w.tx, t)
		if err != nil {
			return err
		}
		if err := w.touchPlace(oldProject, oldSection); err != nil {
			return err
		}
		if _, err := w.exec(`UPDATE desk_tasks SET project_gid = ?, section_gid = ?, parent_gid = '', changed_at = ?, changed_by = ?
			WHERE gid = ?`, project, section, w.at, w.by, g); err != nil {
			return err
		}
		if err := w.touchPlace(project, section); err != nil {
			return err
		}
		if err := w.placeTask(g, project, section, "", pos); err != nil {
			return err
		}
		if err := w.moveDescendants(g, project); err != nil {
			return err
		}
		return w.log(desk.ActionMoveTask, g, project, t.Name)
	})
}

// DeskSetParent makes a local-only task a subtask of parent (another local-only task, not
// one of its own subtasks), before pos.Before or after pos.After (one of the parent's
// subtasks), or last. parent "" makes it a top-level task, in the first section of its
// project.
func (s *Store) DeskSetParent(ctx context.Context, g, parent string, pos Position, by string, now time.Time) error {
	return s.deskTx(ctx, by, now, func(w *deskWrite) error {
		t, err := w.writableTask(g)
		if err != nil {
			return err
		}
		project, section := t.ProjectGID, ""
		oldAnchor, err := anchorOf(w.ctx, w.tx, t)
		if err != nil {
			return err
		}
		if err := w.touchAnchor(oldAnchor); err != nil {
			return err
		}
		if err := w.touchAnchorOf(t); err != nil { // (placed in an Asana project)
			return err
		}
		switch {
		case desk.IsAnchor(parent): // right under an Asana task (Issue #151): no project
			if t.ParentGID != parent {
				if _, err := w.anchorTask(parent); err != nil {
					return err
				}
				if err := w.checkAnchorSubtasks(parent); err != nil {
					return err
				}
			}
			project = ""
		case parent == "" && t.ProjectGID == "":
			return fmt.Errorf("task %s hangs on an Asana task; move it to a local project (move_task) to make it a top-level task there", g)
		case parent != "":
			p, err := w.writableTask(parent)
			if err != nil {
				return err
			}
			if parent == g {
				return fmt.Errorf("task %s cannot be its own parent", g)
			}
			subs, err := deskDescendants(w.ctx, w.tx, g)
			if err != nil {
				return err
			}
			for _, sub := range subs {
				if sub.GID == parent {
					return fmt.Errorf("task %s is a subtask of %s: it cannot be its parent", parent, g)
				}
			}
			project = p.ProjectGID
			if desk.IsAnchor(project) && project != t.ProjectGID { // into an Asana project (Issue #151)
				if err := w.checkProjectTasks(project, 1+len(subs)); err != nil {
					return err
				}
			}
			if err := w.touchAnchorOf(p); err != nil { // (the Asana task or project it is under)
				return err
			}
		case t.ParentGID == "":
			section = t.SectionGID // already top-level: it stays where it is
		}
		if parent == "" && section == "" {
			if section, err = w.placeIn(project, "", 0); err != nil {
				return err
			}
		}
		if _, err := w.exec(`UPDATE desk_tasks SET project_gid = ?, section_gid = ?, parent_gid = ?, changed_at = ?, changed_by = ?
			WHERE gid = ?`, project, section, parent, w.at, w.by, g); err != nil {
			return err
		}
		if err := w.placeTask(g, project, section, parent, pos); err != nil {
			return err
		}
		if err := w.moveDescendants(g, project); err != nil {
			return err
		}
		if err := w.touchAnchor(parent); err != nil {
			return err
		}
		return w.log(desk.ActionSetParent, g, project, t.Name)
	})
}

// placeTask puts task g at pos among its siblings: the subtasks of parent, or the
// top-level tasks of section.
func (w *deskWrite) placeTask(g, project, section, parent string, pos Position) error {
	var q string
	var args []any
	if parent != "" {
		q, args = "SELECT gid FROM desk_tasks WHERE parent_gid = ? ORDER BY position, rowid", []any{parent}
	} else {
		q, args = "SELECT gid FROM desk_tasks WHERE project_gid = ? AND section_gid = ? AND parent_gid = '' ORDER BY position, rowid",
			[]any{project, section}
	}
	rows, err := w.tx.QueryContext(w.ctx, q, args...)
	if err != nil {
		return err
	}
	var order []string
	for rows.Next() {
		var s string
		if err := rows.Scan(&s); err != nil {
			rows.Close()
			return err
		}
		order = append(order, s)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}
	order, err = deskPlace(order, g, pos)
	if err != nil {
		return err
	}
	return w.renumber("desk_tasks", order)
}

// moveDescendants puts the subtasks of g (and theirs) in project.
func (w *deskWrite) moveDescendants(g, project string) error {
	subs, err := deskDescendants(w.ctx, w.tx, g)
	if err != nil {
		return err
	}
	for _, sub := range subs {
		if sub.ProjectGID == project {
			continue
		}
		if _, err := w.exec("UPDATE desk_tasks SET project_gid = ? WHERE gid = ?", project, sub.GID); err != nil {
			return err
		}
	}
	return nil
}

// --- reading ---

// DeskTasks returns the local-only tasks the filter selects, as the cache's ListTasks
// does: by project and section (their top-level tasks), parent (its subtasks), completion,
// due date, change time (ModifiedAfter, SortByModified), text (Query: name, notes and
// comments) and gids. Their assignee is LocalAssignees (Issue #296: me, agent, "" for
// none); without it, a filter on an Asana assignee or a tag selects none; custom fields
// are their local values (each field, any of its values).
// WorkspaceGID is not looked at (the desk is in no workspace).
// Without SortByModified they come in the desk's order: project, then its top-level
// tasks by section and position, then the subtasks.
func (s *Store) DeskTasks(ctx context.Context, f readmodel.TaskFilter) ([]readmodel.TaskSummary, error) {
	if (len(f.AssigneeGIDs) > 0 && f.LocalAssignees == nil) || len(f.Tags) > 0 || (f.GIDs != nil && len(f.GIDs) == 0) ||
		(f.LocalAssignees != nil && len(f.LocalAssignees) == 0) {
		return nil, nil
	}
	for _, m := range f.Fields {
		if m.Field == "" {
			return nil, nil
		}
	}
	where := []string{deskTaskShown}
	var args []any
	add := func(cond string, a ...any) {
		where = append(where, cond)
		args = append(args, a...)
	}
	for _, m := range f.Fields { // their local values (Issue #151 段 3), as fieldCondition does for Asana's
		cond, a := deskFieldCondition(m.Field) // (narrowed here, decided on the fields shown below)
		add(cond, a...)
	}
	if f.ProjectGID != "" {
		add("t.project_gid = ?", f.ProjectGID)
	}
	if f.SectionGID != "" {
		add("t.section_gid = ?", f.SectionGID)
	}
	if f.ParentGID != "" {
		add("t.parent_gid = ?", f.ParentGID)
	} else if len(f.ParentGIDs) > 0 {
		cond, a := inList("t.parent_gid", f.ParentGIDs)
		add(cond, a...)
	} else if f.ProjectGID != "" || f.SectionGID != "" {
		add("t.parent_gid = ''")
	}
	if len(f.LocalAssignees) > 0 { // (Issue #296, design.md 5.3)
		cond, a := inList("t.assignee", f.LocalAssignees)
		add(cond, a...)
	}
	if f.Blocked { // (Issue #296, design.md 5.2)
		add(deskOpenDependenciesOf("t") + " > 0")
	}
	// a task done no longer keeps anyone waiting, even when the list has completed ones
	// (--all; design.md 5.2)
	if f.Blocking {
		add(deskOpenDependentsOf("t", false) + " > 0 AND NOT " + deskDepDone("t"))
	}
	if f.BlockingAgent {
		add(deskOpenDependentsOf("t", true) + " > 0 AND NOT " + deskDepDone("t"))
	}
	if f.Subtype != "" { // a task or a milestone (Issue #293); another kind selects none
		add("t.resource_subtype = ?", f.Subtype)
	}
	if f.Completed != nil {
		add("t.completed = ?", *f.Completed)
	}
	if f.DueBefore != "" {
		add("t.due_on <> '' AND t.due_on <= ?", f.DueBefore)
	}
	if f.DueAfter != "" {
		add("t.due_on <> '' AND t.due_on >= ?", f.DueAfter)
	}
	if f.ModifiedAfter != "" {
		if at, err := time.Parse(time.RFC3339, f.ModifiedAfter); err == nil {
			add("t.changed_at >= ?", deskTime(at))
		} else {
			add("t.changed_at >= ?", f.ModifiedAfter)
		}
	}
	if q := strings.TrimSpace(f.Query); q != "" {
		like := "%" + escapeLike(q) + "%"
		add(`(t.name LIKE ? ESCAPE '\' OR t.notes_md LIKE ? ESCAPE '\'
			OR EXISTS (SELECT 1 FROM desk_comments c WHERE c.task_gid = t.gid AND c.text_md LIKE ? ESCAPE '\'))`, like, like, like)
	}
	if len(f.GIDs) > 0 {
		marks := strings.TrimSuffix(strings.Repeat("?, ", len(f.GIDs)), ", ")
		var a []any
		for _, g := range f.GIDs {
			a = append(a, g)
		}
		add("t.gid IN ("+marks+")", a...)
	}
	order := `COALESCE((SELECT p.position FROM desk_projects p WHERE p.gid = t.project_gid), 0), t.parent_gid <> '',
		COALESCE((SELECT s.position FROM desk_sections s WHERE s.gid = t.section_gid), 0), t.parent_gid, t.position, t.rowid`
	if f.SortByModified {
		order = "t.changed_at DESC, t.rowid DESC"
	}
	q := "SELECT " + deskTaskColumnsOf("t") + " FROM desk_tasks t WHERE " + strings.Join(where, " AND ") + " ORDER BY " + order
	if f.Limit > 0 && len(f.Fields) == 0 { // (with a field filter: after it)
		q += fmt.Sprintf(" LIMIT %d", f.Limit)
	}
	var out []readmodel.TaskSummary
	err := s.deskRead(ctx, func(tx *sql.Tx) error {
		rows, err := deskRows(ctx, tx, scanDeskTask, q, args...)
		if err != nil {
			return err
		}
		for _, r := range rows {
			v, err := deskTaskSummary(ctx, tx, r)
			if err != nil {
				return err
			}
			if !deskFieldsMatch(v.CustomFields, f.Fields) {
				continue
			}
			out = append(out, v)
			if f.Limit > 0 && len(out) == f.Limit {
				break
			}
		}
		return fillDeskDepCounts(ctx, tx, out) // (Issue #296: one read for them all)
	})
	return out, err
}

// escapeLike escapes the wildcards of LIKE (with ESCAPE '\').
func escapeLike(s string) string {
	return strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`).Replace(s)
}

// DeskTask returns a local-only task with its subtasks and comments (ErrNotFound for
// none). A task sent to Asana is returned as the mark it left (its name, no notes).
func (s *Store) DeskTask(ctx context.Context, g string) (readmodel.TaskDetail, error) {
	var out readmodel.TaskDetail
	err := s.deskRead(ctx, func(tx *sql.Tx) error {
		t, err := deskTaskRow(ctx, tx, g)
		if err != nil {
			return err
		}
		sum, err := deskTaskSummary(ctx, tx, t)
		if err != nil {
			return err
		}
		out = readmodel.TaskDetail{TaskSummary: sum, Notes: t.NotesMD, CreatedAt: t.CreatedAt,
			Subtasks: []readmodel.TaskSummary{}, Stories: []readmodel.StoryView{},
			Attachments: []readmodel.AttachmentView{}, Followers: []readmodel.UserRef{},
			Dependencies: []readmodel.DependencyView{}, Dependents: []readmodel.DependencyView{}}
		if t.ParentGID != "" {
			out.Parent = &readmodel.TaskRef{GID: t.ParentGID, Name: sum.ParentName}
		}
		// Every custom field it can have, and apart the values it can no longer (段 3).
		if out.CustomFields, out.DetachedFields, err = deskTaskFields(ctx, tx, t, false); err != nil {
			return err
		}
		subs, err := deskRows(ctx, tx, scanDeskTask, "SELECT "+deskTaskColumnsOf("t")+" FROM desk_tasks t WHERE t.parent_gid = ? AND "+
			deskTaskShown+" ORDER BY t.position, t.rowid", g)
		if err != nil {
			return err
		}
		for _, sub := range subs {
			v, err := deskTaskSummary(ctx, tx, sub)
			if err != nil {
				return err
			}
			out.Subtasks = append(out.Subtasks, v)
		}
		one := []readmodel.TaskSummary{out.TaskSummary} // its links (Issue #296)
		if err := fillDeskDepCounts(ctx, tx, one); err != nil {
			return err
		}
		out.TaskSummary = one[0]
		if err := fillDeskDepCounts(ctx, tx, out.Subtasks); err != nil {
			return err
		}
		if out.Dependencies, out.Dependents, err = deskDependencies(ctx, tx, g); err != nil {
			return err
		}
		cs, err := deskCommentsOf(ctx, tx, []string{g})
		if err != nil {
			return err
		}
		for _, c := range cs {
			out.Stories = append(out.Stories, readmodel.StoryView{GID: c.GID, Type: "comment", ResourceSubtype: "comment_added",
				Text: c.TextMD, CreatedBy: &readmodel.UserRef{Name: c.CreatedBy}, CreatedAt: c.CreatedAt, SourceBy: c.SourceBy})
		}
		return nil
	})
	return out, err
}

// deskTaskSummaries puts in out the list views of the desk tasks among gids that are on the
// desk (not sent, not deleted), by gid (TaskSummaries: a pull request's linked tasks).
func (s *Store) deskTaskSummaries(ctx context.Context, gids []string, out map[string]readmodel.TaskSummary) error {
	return s.deskRead(ctx, func(tx *sql.Tx) error {
		for len(gids) > 0 {
			chunk := gids[:min(len(gids), 500)]
			gids = gids[len(chunk):]
			args := make([]any, len(chunk))
			for i, g := range chunk {
				args[i] = g
			}
			rows, err := deskRows(ctx, tx, scanDeskTask, "SELECT "+deskTaskColumnsOf("t")+" FROM desk_tasks t WHERE t.gid IN (?"+
				strings.Repeat(", ?", len(chunk)-1)+") AND "+deskTaskShown, args...)
			if err != nil {
				return err
			}
			var vs []readmodel.TaskSummary
			for _, r := range rows {
				v, err := deskTaskSummary(ctx, tx, r)
				if err != nil {
					return err
				}
				vs = append(vs, v)
			}
			if err := fillDeskDepCounts(ctx, tx, vs); err != nil { // (Issue #296)
				return err
			}
			for _, v := range vs {
				out[v.GID] = v
			}
		}
		return nil
	})
}

// deskTaskSummary is the list view of task row t.
func deskTaskSummary(ctx context.Context, q dbQuerier, t readmodel.DeskTaskRow) (readmodel.TaskSummary, error) {
	v := readmodel.TaskSummary{GID: t.GID, Name: t.Name, ResourceSubtype: desk.SubtypeOf(t.ResourceSubtype), Completed: t.Completed,
		CompletedAt: t.CompletedAt, DueOn: t.DueOn, StartOn: t.StartOn, ParentGID: t.ParentGID, ModifiedAt: t.ChangedAt,
		Place: gid.PlaceDesk, CreatedBy: t.CreatedBy, ChangedBy: t.ChangedBy, ChangedAt: t.ChangedAt,
		LocalAssignee: t.Assignee, LocalAssigneeBy: t.AssigneeBy, LocalAssigneeAt: t.AssigneeAt,
		MaybeInAsana:  t.MaybeInAsanaSince != "" && t.MaybePlace != gid.PlaceGitHub.String(),
		MaybeOnGitHub: t.MaybeInAsanaSince != "" && t.MaybePlace == gid.PlaceGitHub.String()}
	if gid.IsLocal(t.SentTo) || gid.IsGitHubNew(t.SentTo) { // being sent to Asana, or to GitHub (Issue #106)
		v.SendingTo = t.SentTo
	}
	if desk.IsAnchor(t.ParentGID) { // right under an Asana task (Issue #151): its name
		name, err := anchorName(ctx, q, t.ParentGID)
		if err != nil {
			return v, err
		}
		v.ParentName = name
	} else if t.ParentGID != "" {
		if err := q.QueryRowContext(ctx, "SELECT name FROM desk_tasks WHERE gid = ?", t.ParentGID).Scan(&v.ParentName); err != nil && err != sql.ErrNoRows {
			return v, err
		}
		var err error
		if v.ProjectName, _, err = deskPlaceNames(ctx, q, t.ProjectGID, ""); err != nil {
			return v, err
		}
	} else if t.ProjectGID != "" {
		m := readmodel.MembershipView{ProjectGID: t.ProjectGID, SectionGID: t.SectionGID}
		var err error
		if m.ProjectName, m.SectionName, err = deskPlaceNames(ctx, q, t.ProjectGID, t.SectionGID); err != nil {
			return v, err
		}
		v.Memberships = []readmodel.MembershipView{m}
	}
	// In an Asana project, or under an Asana task (no project): the fields of where it is.
	v.PlacedInAsana = desk.IsAnchor(t.ProjectGID) || t.ProjectGID == ""
	// The local values of custom fields (Issue #151 段 3), of the fields it can have.
	var err error
	if v.CustomFields, _, err = deskTaskFields(ctx, q, t, true); err != nil {
		return v, err
	}
	err = q.QueryRowContext(ctx, "SELECT count(*) FROM desk_tasks t WHERE t.parent_gid = ? AND "+deskTaskShown, t.GID).Scan(&v.NumSubtasks)
	return v, err
}

// DeskCounts returns how many local-only projects and tasks there are (a project or task
// sent to Asana is not counted), how many of the tasks are incomplete, and how many tasks
// are being sent to Asana.
func (s *Store) DeskCounts(ctx context.Context) (readmodel.DeskCounts, error) {
	var out readmodel.DeskCounts
	err := s.deskRead(ctx, func(tx *sql.Tx) error {
		if err := tx.QueryRowContext(ctx, "SELECT count(*) FROM desk_projects p WHERE "+deskNotDone("p")).Scan(&out.Projects); err != nil {
			return err
		}
		return tx.QueryRowContext(ctx, `SELECT
			COALESCE(sum(CASE WHEN `+deskNotSent("t")+` THEN 1 ELSE 0 END), 0),
			COALESCE(sum(CASE WHEN `+deskNotSent("t")+` AND t.completed = 0 THEN 1 ELSE 0 END), 0),
			COALESCE(sum(CASE WHEN `+sendIn("t", sendSending)+` THEN 1 ELSE 0 END), 0)
			FROM desk_tasks t`).Scan(&out.Tasks, &out.OpenTasks, &out.Sending)
	})
	return out, err
}
