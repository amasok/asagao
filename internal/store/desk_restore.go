package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/amasok/asagao/internal/domain/desk"
	"github.com/amasok/asagao/internal/domain/gid"
	"github.com/amasok/asagao/internal/readmodel"
)

// Putting back what a delete removed (design.md 4 章 "手元の動き", 5 章), reading single
// rows for the use cases, and the rows of `asagao local export`.

// ErrDeskExists reports a restore of something that is on the desk already (it was put
// back before, or never deleted): readmodel's, so that the front ends can tell it.
var ErrDeskExists = readmodel.ErrDeskExists

// DeskRestore puts back rows a delete removed (as DeskDeleteTask, DeskDeleteProject or
// DeskDeleteComment returned them), with the same gids, as by at now. A task whose
// project is gone (or sent to Asana) goes to the default project (作業メモ), one whose
// section is gone to its project's first section, and one whose parent is gone becomes a
// top-level task; those are in Moved. A comment whose task is gone is an error
// (ErrNotFound): its task is to be put back first. Nothing is written on an error, and a
// gid already on the desk is ErrDeskExists.
func (s *Store) DeskRestore(ctx context.Context, rows readmodel.DeskRows, by string, now time.Time) (readmodel.DeskRestored, error) {
	var out readmodel.DeskRestored
	err := s.deskTx(ctx, by, now, func(w *deskWrite) error {
		out = readmodel.DeskRestored{}
		return w.restore(rows, &out)
	})
	if err != nil {
		return readmodel.DeskRestored{}, err
	}
	return out, nil
}

func (w *deskWrite) exists(table, g string) (bool, error) {
	q := map[string]string{
		"desk_projects": "SELECT count(*) FROM desk_projects WHERE gid = ?",
		"desk_sections": "SELECT count(*) FROM desk_sections WHERE gid = ?",
		"desk_tasks":    "SELECT count(*) FROM desk_tasks WHERE gid = ?",
		"desk_comments": "SELECT count(*) FROM desk_comments WHERE gid = ?",
	}[table]
	if q == "" {
		return false, fmt.Errorf("exists: unknown table %s", table)
	}
	var n int
	err := w.tx.QueryRowContext(w.ctx, q, g).Scan(&n)
	return n > 0, err
}

func (w *deskWrite) restore(rows readmodel.DeskRows, out *readmodel.DeskRestored) error {
	if len(rows.Projects)+len(rows.Tasks)+len(rows.Comments) == 0 {
		return errors.New("nothing to restore")
	}
	for _, p := range rows.Projects {
		if err := checkDeskGID("project", p.GID); err != nil {
			return err
		}
		if ok, err := w.exists("desk_projects", p.GID); err != nil {
			return err
		} else if ok {
			return fmt.Errorf("local project %s: %w", p.GID, ErrDeskExists)
		}
		if _, err := w.exec(`INSERT INTO desk_projects(gid, name, notes_md, color, archived, position, created_at, created_by,
			changed_at, changed_by)
			VALUES(?, ?, ?, ?, ?, (SELECT COALESCE(max(position), 0) + 1 FROM desk_projects), ?, ?, ?, ?)`,
			p.GID, p.Name, p.NotesMD, p.Color, p.Archived, p.CreatedAt, p.CreatedBy, w.at, w.by); err != nil {
			return err
		}
		// Sent to Asana: done again (a claim being held is not put back, as before).
		if p.SentTo != "" && !gid.IsLocal(p.SentTo) {
			if err := restoreSendTx(w.ctx, w.tx, deskRef(p.GID), sentRow{state: sendDone, dstID: p.SentTo}, w.at); err != nil {
				return err
			}
		}
		out.Projects = append(out.Projects, p.GID)
	}
	for _, sec := range rows.Sections {
		if err := checkDeskGID("section", sec.GID); err != nil {
			return err
		}
		if ok, err := w.exists("desk_sections", sec.GID); err != nil {
			return err
		} else if ok {
			return fmt.Errorf("local section %s: %w", sec.GID, ErrDeskExists)
		}
		if _, err := w.exec("INSERT INTO desk_sections(gid, project_gid, name, position) VALUES(?, ?, ?, ?)",
			sec.GID, sec.ProjectGID, sec.Name, sec.Position); err != nil {
			return err
		}
	}
	// The names of the Asana tasks the rows hang on (Issue #151), when the store lost them.
	for _, a := range rows.Anchors {
		if err := w.restoreAnchor(a); err != nil {
			return err
		}
	}
	// Tasks come parents first (as the deletes return them); where a task goes is decided
	// before its subtasks, which follow their parent.
	placed := map[string]string{} // restored task -> its project
	for _, t := range rows.Tasks {
		if err := checkDeskGID("task", t.GID); err != nil {
			return err
		}
		if ok, err := w.exists("desk_tasks", t.GID); err != nil {
			return err
		} else if ok {
			return fmt.Errorf("local task %s: %w", t.GID, ErrDeskExists)
		}
		project, section, parent, moved, err := w.restorePlace(t, placed)
		if err != nil {
			return err
		}
		position := t.Position
		if moved {
			position = 0 // last, below
			out.Moved = append(out.Moved, t.GID)
		}
		// Its kind (Issue #293, design.md 4 章): a backup written before the desk had kinds
		// has none, and one edited by hand may have any: a task unless it is a milestone,
		// and a milestone without a start date (as Asana keeps one).
		subtype, startOn := desk.SubtypeOf(t.ResourceSubtype), t.StartOn
		if subtype == desk.SubtypeMilestone {
			startOn = ""
		}
		assignee, assigneeBy, assigneeAt := restoredAssignee(t)
		if _, err := w.exec(`INSERT INTO desk_tasks(gid, project_gid, section_gid, parent_gid, name, notes_md, completed,
			completed_at, due_on, start_on, position, created_at, created_by, changed_at, changed_by, memo_for, resource_subtype,
			assignee, assignee_by, assignee_at)
			VALUES(?1, ?2, ?3, ?4, ?5, ?6, ?7, ?8, ?9, ?10,
				CASE WHEN ?11 > 0 THEN ?11 ELSE (SELECT COALESCE(max(position), 0) + 1 FROM desk_tasks
					WHERE project_gid = ?2 AND section_gid = ?3 AND parent_gid = ?4) END,
				?12, ?13, ?14, ?15, ?16, ?17, ?18, ?19, ?20)`,
			t.GID, project, section, parent, t.Name, t.NotesMD, t.Completed, t.CompletedAt, t.DueOn, startOn,
			position, t.CreatedAt, t.CreatedBy, w.at, w.by, t.MemoFor, subtype, assignee, assigneeBy, assigneeAt); err != nil {
			return err
		}
		if err := restoreSendTx(w.ctx, w.tx, deskRef(t.GID), deskTaskSentRow(t), w.at); err != nil {
			return err
		}
		placed[t.GID] = project
		out.Tasks = append(out.Tasks, t.GID)
	}
	if err := w.restoreFields(rows.Fields, out.Tasks); err != nil { // (Issue #151 段 3)
		return err
	}
	if err := w.restoreDeps(rows.Deps, out); err != nil { // (Issue #296)
		return err
	}
	if err := w.restoreLinks(rows.Links, out); err != nil { // (Issue #313)
		return err
	}
	for _, c := range rows.Comments {
		if err := checkDeskGID("comment", c.GID); err != nil {
			return err
		}
		if ok, err := w.exists("desk_comments", c.GID); err != nil {
			return err
		} else if ok {
			return fmt.Errorf("local comment %s: %w", c.GID, ErrDeskExists)
		}
		if desk.IsAnchor(c.TaskGID) { // a thread's: back on its Asana task, cached or not
			if err := w.checkThread(c.TaskGID, 1); err != nil {
				return err
			}
			if err := w.touchAnchor(c.TaskGID); err != nil {
				return err
			}
		} else if _, ok := placed[c.TaskGID]; !ok {
			if _, err := w.writableTask(c.TaskGID); err != nil {
				return fmt.Errorf("the task of comment %s: %w", c.GID, err)
			}
		}
		if _, err := w.exec(`INSERT INTO desk_comments(gid, task_gid, text_md, created_at, created_by, changed_at, source_by, reply_waived_at)
			VALUES(?, ?, ?, ?, ?, ?, ?, ?)`, c.GID, c.TaskGID, c.TextMD, c.CreatedAt, c.CreatedBy, w.at, c.SourceBy, c.ReplyWaivedAt); err != nil {
			return err
		}
		r := sentRow{state: deskSentState(c.SentTo, c.MaybeInAsanaSince, "")}
		switch r.state {
		case sendSending, sendDone:
			r.dstID = c.SentTo
		case sendMaybe:
			r.since = c.MaybeInAsanaSince
		}
		if err := restoreSendTx(w.ctx, w.tx, deskRef(c.GID), r, w.at); err != nil {
			return err
		}
		out.Comments = append(out.Comments, c.GID)
	}
	return w.logRestore(rows, placed)
}

// restorePlace is where a task being put back goes: its project, section and parent as
// they were when they are still there, else as DeskRestore says (moved).
func (w *deskWrite) restorePlace(t readmodel.DeskTaskRow, placed map[string]string) (project, section, parent string, moved bool, err error) {
	project, section, parent = t.ProjectGID, t.SectionGID, t.ParentGID
	if desk.IsAnchor(parent) { // right under an Asana task (Issue #151): back there, cached or not
		if err := w.checkAnchorSubtasks(parent); err != nil {
			return "", "", "", false, err
		}
		return "", "", parent, false, w.touchAnchor(parent)
	}
	// In an Asana project (Issue #151): counted, and kept there.
	inProject := func(p string) error {
		if !desk.IsAnchor(p) {
			return nil
		}
		return w.checkProjectTasks(p, 1)
	}
	if parent != "" {
		if p, ok := placed[parent]; ok {
			return p, "", parent, false, inProject(p)
		}
		pt, err := deskTaskRow(w.ctx, w.tx, parent)
		switch {
		case err == nil && pt.SentTo == "":
			if err := w.touchAnchorOf(pt); err != nil {
				return "", "", "", false, err
			}
			return pt.ProjectGID, "", parent, false, inProject(pt.ProjectGID)
		case err != nil && !errors.Is(err, ErrNotFound):
			return "", "", "", false, err
		}
		parent, section, moved = "", "", true // the parent is gone (or in Asana): top-level
	}
	if desk.IsAnchor(project) { // placed in an Asana project: back there, cached or not
		if err := inProject(project); err != nil {
			return "", "", "", false, err
		}
		if section == "" { // (a subtask whose parent is gone: the project's first section)
			if section, err = w.placedSection(project, ""); err != nil {
				return "", "", "", false, err
			}
		}
		return project, section, "", moved, w.touchPlace(project, section)
	}
	if _, err := w.writableProject(project); err != nil {
		if !errors.Is(err, ErrNotFound) && !errors.Is(err, ErrDeskSent) && !errors.Is(err, ErrNotDesk) {
			return "", "", "", false, err
		}
		if project, err = w.defaultProject(); err != nil {
			return "", "", "", false, err
		}
		section, moved = "", true
	}
	if section != "" {
		sec, err := deskSectionRow(w.ctx, w.tx, section)
		if err != nil && !errors.Is(err, ErrNotFound) {
			return "", "", "", false, err
		}
		if err != nil || sec.ProjectGID != project {
			section, moved = "", true
		}
	}
	if section == "" {
		if section, err = w.firstSection(project); err != nil {
			return "", "", "", false, err
		}
	}
	return project, section, "", moved, nil
}

// logRestore records the restore: one row for each project put back, else for the first
// task, else for the task of the first comment.
func (w *deskWrite) logRestore(rows readmodel.DeskRows, placed map[string]string) error {
	switch {
	case len(rows.Projects) > 0:
		for _, p := range rows.Projects {
			if err := w.log(desk.ActionRestore, p.GID, p.GID, p.Name); err != nil {
				return err
			}
		}
		return nil
	case len(rows.Tasks) > 0:
		t := rows.Tasks[0]
		return w.log(desk.ActionRestore, t.GID, placed[t.GID], t.Name)
	default:
		if a := rows.Comments[0].TaskGID; desk.IsAnchor(a) {
			name, err := anchorName(w.ctx, w.tx, a)
			if err != nil {
				return err
			}
			return w.log(desk.ActionRestore, a, "", name)
		}
		t, err := deskTaskRow(w.ctx, w.tx, rows.Comments[0].TaskGID)
		if err != nil {
			return err
		}
		return w.log(desk.ActionRestore, t.GID, t.ProjectGID, t.Name)
	}
}

// DeskTaskRecord returns the row of a local-only task as it is (ErrNotFound for none),
// marks of tasks sent to Asana included: what a use case reads to tell where a task is,
// or where it went (SentTo).
func (s *Store) DeskTaskRecord(ctx context.Context, g string) (readmodel.DeskTaskRow, error) {
	var out readmodel.DeskTaskRow
	err := s.deskRead(ctx, func(tx *sql.Tx) error {
		var err error
		out, err = deskTaskRow(ctx, tx, g)
		return err
	})
	return out, err
}

// DeskMemoTask returns the local-only task that holds the comments left on the desk when
// task g was sent to Asana ("" for none).
func (s *Store) DeskMemoTask(ctx context.Context, g string) (string, error) {
	var out string
	err := s.db.QueryRowContext(ctx, `SELECT t.gid FROM desk_tasks t WHERE t.memo_for = ? AND `+deskTaskShown+`
		ORDER BY t.rowid DESC LIMIT 1`, g).Scan(&out)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	return out, err
}

// DeskExport returns everything on the desk, for `asagao local export`: the projects (in
// their order) with their sections, tasks and comments. The marks of what was sent to
// Asana are left out (a project sent whose tasks are all sent too, a task or a comment
// sent); what is being sent is in, as it is still on the desk.
func (s *Store) DeskExport(ctx context.Context) (readmodel.DeskRows, error) {
	var out readmodel.DeskRows
	err := s.deskRead(ctx, func(tx *sql.Tx) error {
		var err error
		if out.Projects, err = deskRows(ctx, tx, scanDeskProject, "SELECT "+deskProjectColumnsOf("p")+` FROM desk_projects p
			WHERE `+deskNotDone("p")+` OR EXISTS (SELECT 1 FROM desk_tasks t WHERE t.project_gid = p.gid AND `+deskTaskShown+`)
			ORDER BY p.position, p.rowid`); err != nil {
			return err
		}
		for _, p := range out.Projects {
			secs, err := deskSections(ctx, tx, p.GID)
			if err != nil {
				return err
			}
			out.Sections = append(out.Sections, secs...)
			ts, err := deskRows(ctx, tx, scanDeskTask, "SELECT "+deskTaskColumnsOf("t")+` FROM desk_tasks t
				WHERE t.project_gid = ? AND `+deskTaskShown+` ORDER BY t.parent_gid <> '',
				COALESCE((SELECT s.position FROM desk_sections s WHERE s.gid = t.section_gid), 0), t.parent_gid, t.position, t.rowid`, p.GID)
			if err != nil {
				return err
			}
			out.Tasks = append(out.Tasks, ts...)
			cs, err := deskCommentsOf(ctx, tx, taskGIDs(ts))
			if err != nil {
				return err
			}
			for _, c := range cs {
				if c.SentTo == "" || gid.IsLocal(c.SentTo) {
					out.Comments = append(out.Comments, c)
				}
			}
		}
		if err := exportPlaced(ctx, tx, &out); err != nil {
			return err
		}
		if err := exportPlacedProjects(ctx, tx, &out); err != nil {
			return err
		}
		if out.Fields, err = deskFieldRows(ctx, tx, taskGIDs(out.Tasks)); err != nil { // (Issue #151 段 3)
			return err
		}
		if out.Deps, err = deskDepRows(ctx, tx, taskGIDs(out.Tasks)); err != nil { // (Issue #296)
			return err
		}
		out.Links, err = deskLinksExport(ctx, tx, out.Projects) // (Issue #313)
		return err
	})
	return out, err
}

// exportPlaced adds to out what is placed on Asana tasks (Issue #151): the tasks of each
// (parents first), the comments of them and the thread, and the rows of desk_anchors. All
// the comments of a thread are in (one sent stays on the desk, as done).
func exportPlaced(ctx context.Context, q dbQuerier, out *readmodel.DeskRows) error {
	anchors, err := deskRows(ctx, q, func(scan func(...any) error) (string, error) {
		var g string
		return g, scan(&g)
	}, `SELECT gid FROM (
			SELECT parent_gid AS gid FROM desk_tasks WHERE project_gid = '' AND parent_gid NOT LIKE ?1 AND parent_gid <> ''
			UNION SELECT task_gid FROM desk_comments WHERE task_gid NOT LIKE ?1)
		ORDER BY gid`, gid.DeskPrefix+"%")
	if err != nil {
		return err
	}
	var placed []string
	for _, a := range anchors {
		if !desk.IsAnchor(a) {
			continue
		}
		ts, err := deskDescendants(ctx, q, a)
		if err != nil {
			return err
		}
		var shown []readmodel.DeskTaskRow
		for _, t := range ts {
			if t.SentTo == "" || gid.IsLocal(t.SentTo) {
				shown = append(shown, t)
			}
		}
		cs, err := deskCommentsOf(ctx, q, append([]string{a}, taskGIDs(shown)...))
		if err != nil {
			return err
		}
		if len(shown) == 0 && len(cs) == 0 {
			continue
		}
		out.Tasks = append(out.Tasks, shown...)
		for _, c := range cs {
			if desk.IsAnchor(c.TaskGID) || c.SentTo == "" || gid.IsLocal(c.SentTo) {
				out.Comments = append(out.Comments, c)
			}
		}
		placed = append(placed, a)
	}
	if len(placed) == 0 {
		return nil
	}
	rows, err := deskAnchorRows(ctx, q, placed)
	if err != nil {
		return err
	}
	have := map[string]readmodel.DeskAnchorRow{}
	for _, r := range rows {
		have[r.GID] = r
	}
	for _, a := range placed { // a row is kept for each; one lost is named from the cache
		r, ok := have[a]
		if !ok {
			r = readmodel.DeskAnchorRow{GID: a, Kind: anchorKindTask}
		}
		if r.Name, err = anchorName(ctx, q, a); err != nil {
			return err
		}
		out.Anchors = append(out.Anchors, r)
	}
	return nil
}

// exportPlacedProjects adds to out the local-only tasks placed in Asana projects (Issue
// #151 段 2): each project's (top-level tasks first), their comments, and the project's
// row of desk_anchors (Kind "project", named from the cache or as last known).
func exportPlacedProjects(ctx context.Context, q dbQuerier, out *readmodel.DeskRows) error {
	projects, err := deskRows(ctx, q, func(scan func(...any) error) (string, error) {
		var g string
		return g, scan(&g)
	}, `SELECT DISTINCT t.project_gid FROM desk_tasks t WHERE t.project_gid <> '' AND t.project_gid NOT LIKE ? AND `+deskTaskShown+`
		ORDER BY t.project_gid`, gid.DeskPrefix+"%")
	if err != nil {
		return err
	}
	for _, p := range projects {
		if !desk.IsAnchor(p) {
			continue
		}
		ts, err := deskRows(ctx, q, scanDeskTask, "SELECT "+deskTaskColumnsOf("t")+` FROM desk_tasks t
			WHERE t.project_gid = ? AND `+deskTaskShown+` ORDER BY t.parent_gid <> '', t.section_gid, t.parent_gid, t.position, t.rowid`, p)
		if err != nil {
			return err
		}
		out.Tasks = append(out.Tasks, ts...)
		cs, err := deskCommentsOf(ctx, q, taskGIDs(ts))
		if err != nil {
			return err
		}
		for _, c := range cs {
			if c.SentTo == "" || gid.IsLocal(c.SentTo) {
				out.Comments = append(out.Comments, c)
			}
		}
		r := readmodel.DeskAnchorRow{GID: p, Kind: anchorKindProject}
		if rows, err := deskAnchorRows(ctx, q, []string{p}); err != nil {
			return err
		} else if len(rows) > 0 {
			r = rows[0]
		}
		if r.Name, err = placeName(ctx, q, "projects", p); err != nil {
			return err
		}
		out.Anchors = append(out.Anchors, r)
	}
	return nil
}
