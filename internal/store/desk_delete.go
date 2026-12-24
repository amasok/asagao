package store

import (
	"context"
	"database/sql"
	"fmt"
	"time"

	"github.com/amasok/asagao/internal/domain/desk"
	"github.com/amasok/asagao/internal/domain/gid"
	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/readmodel"
)

// Deleting local-only things (Issue #99, design.md 5 章 "消えないこと"). A delete removes a
// task with its subtasks (and theirs) and their comments, or a project with its sections,
// tasks and comments, explicitly: the tables have no foreign key actions. Before anything
// is removed, the rows are handed to keep in the same transaction (the caller writes them
// to backups/desk-deleted.jsonl, to restore them later); when keep fails, nothing is
// removed. A delete that would remove something being sent to Asana (sent_to "local:...")
// is refused: its create is in the outbox, and the desk row is what it comes back to.

// ErrDeskSending reports a delete refused because something it would remove is being sent
// to Asana (it waits for the sync): readmodel.ErrDeskSending, for the entry points.
var ErrDeskSending = readmodel.ErrDeskSending

// DeskTaskDeletion returns what deleting a local-only task removes: it, its subtasks (and
// theirs) and their comments. It refuses as DeskDeleteTask does.
func (s *Store) DeskTaskDeletion(ctx context.Context, g string) (readmodel.DeskRows, error) {
	var out readmodel.DeskRows
	err := s.deskRead(ctx, func(tx *sql.Tx) error {
		var err error
		out, err = deskTaskDeletion(ctx, tx, g)
		return err
	})
	return out, err
}

// DeskDeleteTask deletes a local-only task with its subtasks and comments, after handing
// them to keep (nil: nothing kept), and returns them.
func (s *Store) DeskDeleteTask(ctx context.Context, g string, by string, now time.Time, keep func(readmodel.DeskRows) error) (readmodel.DeskRows, error) {
	return s.DeskDeleteTaskShown(ctx, g, by, readmodel.DeleteAll, now, keep)
}

// DeskDeleteTaskShown is DeskDeleteTask done only while no more than shown subtasks
// (counted with theirs) go with the task, compared in the transaction: else nothing is
// deleted (readmodel.ErrMoreSubtasks).
func (s *Store) DeskDeleteTaskShown(ctx context.Context, g string, by string, shown int, now time.Time, keep func(readmodel.DeskRows) error) (readmodel.DeskRows, error) {
	var out readmodel.DeskRows
	err := s.deskTx(ctx, by, now, func(w *deskWrite) error {
		var err error
		if out, err = deskTaskDeletion(w.ctx, w.tx, g); err != nil {
			return err
		}
		if shown != readmodel.DeleteAll && len(out.Tasks)-1 > shown {
			return readmodel.ErrMoreSubtasks
		}
		t := out.Tasks[0]
		anchor, err := anchorOf(w.ctx, w.tx, t)
		if err != nil {
			return err
		}
		projects, err := taskProjectsTx(w.ctx, w.tx, g) // (while it and its parents are there)
		if err != nil {
			return err
		}
		linked, err := linkedProjectsTx(w.ctx, w.tx, g)
		if err != nil {
			return err
		}
		if anchor != "" || desk.IsAnchor(t.ProjectGID) { // (the Asana task, or project and section)
			if out.Anchors, err = anchorsOfRows(w.ctx, w.tx, readmodel.DeskRows{Tasks: []readmodel.DeskTaskRow{t,
				{ParentGID: anchor}}}); err != nil {
				return err
			}
		}
		if err := w.keepRows(keep, &out); err != nil {
			return err
		}
		if err := w.touchAnchorOf(t); err != nil { // (while its parents are there)
			return err
		}
		if err := w.deleteRows(out); err != nil {
			return err
		}
		if err := w.touchAnchor(anchor); err != nil {
			return err
		}
		return w.logWith(desk.ActionDeleteTask, g, t.ProjectGID, t.Name, projects, linked)
	})
	if err != nil {
		return readmodel.DeskRows{}, err
	}
	return out, nil
}

func deskTaskDeletion(ctx context.Context, q dbQuerier, g string) (readmodel.DeskRows, error) {
	var out readmodel.DeskRows
	if err := checkDeskGID("task", g); err != nil {
		return out, err
	}
	t, err := deskTaskRow(ctx, q, g)
	if err != nil {
		return out, err
	}
	if t.SentTo != "" && !gid.IsLocal(t.SentTo) {
		return out, sentError("task", g, t.SentTo, "")
	}
	subs, err := deskDescendants(ctx, q, g)
	if err != nil {
		return out, err
	}
	out.Tasks = append([]readmodel.DeskTaskRow{t}, subs...)
	if out.Comments, err = deskCommentsOf(ctx, q, taskGIDs(out.Tasks)); err != nil {
		return out, err
	}
	return out, checkNotSending(out)
}

// DeskProjectDeletion returns what deleting a local project removes: it, its sections,
// its tasks and their comments. It refuses as DeskDeleteProject does.
func (s *Store) DeskProjectDeletion(ctx context.Context, g string) (readmodel.DeskRows, error) {
	var out readmodel.DeskRows
	err := s.deskRead(ctx, func(tx *sql.Tx) error {
		var err error
		out, err = deskProjectDeletion(ctx, tx, g)
		return err
	})
	return out, err
}

// DeskDeleteProject deletes a local project with its sections, tasks and comments, after
// handing them to keep (nil: nothing kept), and returns them. The default project (作業
// メモ) may be deleted: the next task without a project makes a new one.
func (s *Store) DeskDeleteProject(ctx context.Context, g string, by string, now time.Time, keep func(readmodel.DeskRows) error) (readmodel.DeskRows, error) {
	return s.DeskDeleteProjectShown(ctx, g, by, readmodel.DeleteAll, now, keep)
}

// DeskDeleteProjectShown is DeskDeleteProject done only while the project has no more than
// shown tasks (subtasks too), compared in the transaction: else nothing is deleted
// (readmodel.ErrMoreTasks).
func (s *Store) DeskDeleteProjectShown(ctx context.Context, g string, by string, shown int, now time.Time, keep func(readmodel.DeskRows) error) (readmodel.DeskRows, error) {
	var out readmodel.DeskRows
	err := s.deskTx(ctx, by, now, func(w *deskWrite) error {
		var err error
		if out, err = deskProjectDeletion(w.ctx, w.tx, g); err != nil {
			return err
		}
		if shown != readmodel.DeleteAll && len(out.Tasks) > shown {
			return readmodel.ErrMoreTasks
		}
		if err := w.keepRows(keep, &out); err != nil {
			return err
		}
		if err := w.deleteRows(out); err != nil {
			return err
		}
		if _, err := w.exec("DELETE FROM desk_meta WHERE key = ? AND value = ?", deskMetaDefaultProject, g); err != nil {
			return err
		}
		return w.log(desk.ActionDeleteProject, g, g, out.Projects[0].Name)
	})
	if err != nil {
		return readmodel.DeskRows{}, err
	}
	return out, nil
}

func deskProjectDeletion(ctx context.Context, q dbQuerier, g string) (readmodel.DeskRows, error) {
	var out readmodel.DeskRows
	if err := checkDeskGID("project", g); err != nil {
		return out, err
	}
	p, err := deskProjectRow(ctx, q, g)
	if err != nil {
		return out, err
	}
	if p.SendingSince != "" {
		return out, fmt.Errorf("local project %s: %w", g, ErrDeskSending)
	}
	out.Projects = []readmodel.DeskProjectRow{p}
	if out.Sections, err = deskSections(ctx, q, g); err != nil {
		return out, err
	}
	if out.Tasks, err = deskRows(ctx, q, scanDeskTask, "SELECT "+deskTaskColumns+
		" FROM desk_tasks WHERE project_gid = ? ORDER BY parent_gid <> '', position, rowid", g); err != nil {
		return out, err
	}
	if out.Comments, err = deskCommentsOf(ctx, q, taskGIDs(out.Tasks)); err != nil {
		return out, err
	}
	if out.Links, err = deskProjectLinks(ctx, q, g); err != nil { // (Issue #313)
		return out, err
	}
	return out, checkNotSending(out)
}

// DeskCommentDeletion returns what deleting a comment of a local-only task removes.
func (s *Store) DeskCommentDeletion(ctx context.Context, g string) (readmodel.DeskRows, error) {
	var out readmodel.DeskRows
	err := s.deskRead(ctx, func(tx *sql.Tx) error {
		c, err := deskCommentRow(ctx, tx, g)
		if err != nil {
			return err
		}
		out.Comments = []readmodel.DeskCommentRow{c}
		return checkNotSending(out)
	})
	return out, err
}

// DeskDeleteComment deletes a comment of a local-only task or of a thread (only who wrote
// it and the user in the TUI may), after handing it to keep (nil: nothing kept), and
// returns it.
func (s *Store) DeskDeleteComment(ctx context.Context, g string, by string, now time.Time, keep func(readmodel.DeskRows) error) (readmodel.DeskRows, error) {
	return s.DeskDeleteCommentExpect(ctx, g, by, nil, now, keep)
}

// DeskDeleteCommentExpect is DeskDeleteComment done only while the comment's Markdown is
// still expect.Text (nil: whatever it is), compared in the transaction: else nothing is
// deleted (readmodel.ErrCommentChanged).
func (s *Store) DeskDeleteCommentExpect(ctx context.Context, g string, by string, expect *readmodel.CommentExpect, now time.Time, keep func(readmodel.DeskRows) error) (readmodel.DeskRows, error) {
	var out readmodel.DeskRows
	err := s.deskTx(ctx, by, now, func(w *deskWrite) error {
		c, at, err := w.writableComment(g, false)
		if err != nil {
			return err
		}
		if err := expectDeskComment(w, c, expect); err != nil {
			return err
		}
		out.Comments = []readmodel.DeskCommentRow{c}
		if out.Anchors, err = anchorsOfRows(w.ctx, w.tx, out); err != nil {
			return err
		}
		if err := w.keepRows(keep, &out); err != nil {
			return err
		}
		if err := w.deleteRows(out); err != nil {
			return err
		}
		return w.logRow(activityRow{action: desk.ActionDeleteComment, target: at.target, project: at.project, name: at.name, comment: g})
	})
	if err != nil {
		return readmodel.DeskRows{}, err
	}
	return out, nil
}

// DeskDeleteAnchored deletes everything placed on Asana task g (Issue #151): its local-only
// subtasks (with theirs), their comments and its thread, in one transaction, after
// handing them to keep (nil: nothing kept), with one activity row (so that they are put
// back at once). Refused when something of it is being sent to Asana; ErrNotFound when
// nothing is placed on g.
func (s *Store) DeskDeleteAnchored(ctx context.Context, g string, by string, now time.Time, keep func(readmodel.DeskRows) error) (readmodel.DeskRows, error) {
	var out readmodel.DeskRows
	if !desk.IsAnchor(g) {
		return out, fmt.Errorf("%q: %w", g, ErrNotAnchor)
	}
	err := s.deskTx(ctx, by, now, func(w *deskWrite) error {
		subs, err := deskDescendants(w.ctx, w.tx, g)
		if err != nil {
			return err
		}
		for _, t := range subs {
			if t.SentTo == "" || gid.IsLocal(t.SentTo) { // (one sent is a mark of where it went)
				out.Tasks = append(out.Tasks, t)
			}
		}
		if out.Comments, err = deskCommentsOf(w.ctx, w.tx, append([]string{g}, taskGIDs(out.Tasks)...)); err != nil {
			return err
		}
		if len(out.Tasks)+len(out.Comments) == 0 {
			return fmt.Errorf("nothing is placed on Asana task %s: %w", g, ErrNotFound)
		}
		if err := checkNotSending(out); err != nil {
			return err
		}
		if out.Anchors, err = deskAnchorRows(w.ctx, w.tx, []string{g}); err != nil {
			return err
		}
		name, err := anchorName(w.ctx, w.tx, g)
		if err != nil {
			return err
		}
		projects, err := taskProjectsTx(w.ctx, w.tx, g)
		if err != nil {
			return err
		}
		linked, err := linkedProjectsTx(w.ctx, w.tx, g)
		if err != nil {
			return err
		}
		if err := w.keepRows(keep, &out); err != nil {
			return err
		}
		if err := w.deleteRows(out); err != nil {
			return err
		}
		if err := w.touchAnchor(g); err != nil {
			return err
		}
		return w.logWith(desk.ActionDeleteAnchored, g, "", name, projects, linked)
	})
	if err != nil {
		return readmodel.DeskRows{}, err
	}
	return out, nil
}

func keepRows(keep func(readmodel.DeskRows) error, rows readmodel.DeskRows) error {
	if keep == nil {
		return nil
	}
	if err := keep(rows); err != nil {
		return i18n.Errorf(tDeleteNotKept, err)
	}
	return nil
}

// checkNotSending refuses rows that hold something being sent to Asana.
func checkNotSending(rows readmodel.DeskRows) error {
	for _, t := range rows.Tasks {
		if gid.IsLocal(t.SentTo) {
			return fmt.Errorf("local task %s (%s): %w", t.GID, t.SentTo, ErrDeskSending)
		}
	}
	for _, c := range rows.Comments {
		if gid.IsLocal(c.SentTo) {
			return fmt.Errorf("local comment %s (%s): %w", c.GID, c.SentTo, ErrDeskSending)
		}
		// a thread comment that may be in Asana is looked for there by the next sync: kept
		// until then, as writableComment keeps it (Issue #151 段 4)
		if c.SendState() == readmodel.CommentMaybe && desk.IsAnchor(c.TaskGID) {
			return fmt.Errorf("local comment %s (may be in Asana since %s): %w", c.GID, c.MaybeInAsanaSince, ErrDeskSending)
		}
	}
	return nil
}

// deleteRows deletes the rows (by gid), children first, with their sends (the rows keep
// them: DeskRestore puts them back).
func (w *deskWrite) deleteRows(rows readmodel.DeskRows) error {
	for _, c := range rows.Comments {
		if _, err := w.exec("DELETE FROM desk_comments WHERE gid = ?", c.GID); err != nil {
			return err
		}
		if err := dropSendTx(w.ctx, w.tx, deskRef(c.GID)); err != nil {
			return err
		}
	}
	for i := len(rows.Tasks) - 1; i >= 0; i-- {
		if _, err := w.exec("DELETE FROM desk_tasks WHERE gid = ?", rows.Tasks[i].GID); err != nil {
			return err
		}
		if _, err := w.exec("DELETE FROM desk_field_values WHERE task_gid = ?", rows.Tasks[i].GID); err != nil {
			return err
		}
		// its links, on either side (Issue #296, design.md 3.5): rows.Deps keeps them
		if _, err := w.exec("DELETE FROM desk_task_deps WHERE task_gid = ?1 OR dependency_gid = ?1", rows.Tasks[i].GID); err != nil {
			return err
		}
		if err := dropSendTx(w.ctx, w.tx, deskRef(rows.Tasks[i].GID)); err != nil {
			return err
		}
	}
	for _, sec := range rows.Sections {
		if _, err := w.exec("DELETE FROM desk_sections WHERE gid = ?", sec.GID); err != nil {
			return err
		}
	}
	for _, p := range rows.Projects {
		if _, err := w.exec("DELETE FROM desk_projects WHERE gid = ?", p.GID); err != nil {
			return err
		}
		// the Asana tasks listed in it (Issue #313): rows.Links keeps them
		if _, err := w.exec("DELETE FROM desk_links WHERE project_gid = ?", p.GID); err != nil {
			return err
		}
		if err := dropSendTx(w.ctx, w.tx, deskRef(p.GID)); err != nil {
			return err
		}
	}
	return nil
}

func taskGIDs(ts []readmodel.DeskTaskRow) []string {
	out := make([]string, len(ts))
	for i, t := range ts {
		out[i] = t.GID
	}
	return out
}
