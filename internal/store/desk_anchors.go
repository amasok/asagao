package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"github.com/amasok/asagao/internal/domain/desk"
	"github.com/amasok/asagao/internal/domain/gid"
	"github.com/amasok/asagao/internal/readmodel"
)

// Local-only things placed on an Asana task (Issue #151, design 2 章 and 5 章): subtasks
// whose parent_gid is the task's gid (they and theirs have no project), and a thread of
// comments whose task_gid is it. They are desk rows like the others (never sent, kept by
// syncs and resets); desk_anchors remembers the task's name as last known, so that they
// can still be shown when the task leaves the cache (deleted in Asana, no access, another
// account). Only a task in the cache can take new ones.

// anchorKindTask is desk_anchors.kind of an Asana task.
const anchorKindTask = "task"

// ErrNotAnchor reports a place given for local-only things that is not an Asana task in
// the cache (readmodel's ErrNotFound, so that the entry points tell it as a missing task).
var ErrNotAnchor = fmt.Errorf("not an Asana task in the cache: %w", ErrNotFound)

// anchorTask checks that g is an Asana task in the cache that local-only things can be
// placed on, and records it (its name, now) in desk_anchors. It returns the task's name.
func (w *deskWrite) anchorTask(g string) (string, error) {
	if !desk.IsAnchor(g) {
		return "", fmt.Errorf("%q: %w", g, ErrNotAnchor)
	}
	var name string
	err := w.tx.QueryRowContext(w.ctx, "SELECT name FROM tasks WHERE gid = ?", g).Scan(&name)
	if errors.Is(err, sql.ErrNoRows) {
		return "", fmt.Errorf("Asana task %s: %w", g, ErrNotAnchor)
	} else if err != nil {
		return "", err
	}
	if err := w.checkNotDeleted(OpDeleteTask, g, "タスク"); err != nil {
		return "", err
	}
	name = desk.OneLine(name)
	_, err = w.exec(`INSERT INTO desk_anchors(gid, kind, name, created_at, changed_at) VALUES(?1, ?2, ?3, ?4, ?4)
		ON CONFLICT(gid) DO UPDATE SET name = ?3, changed_at = ?4`, g, anchorKindTask, name, w.at)
	return name, err
}

// touchAnchor records that what hangs on Asana task g changed now (its name too, when
// the task is in the cache). Nothing when g is not an anchor.
func (w *deskWrite) touchAnchor(g string) error {
	if !desk.IsAnchor(g) {
		return nil
	}
	name, cached, err := w.cachedName("tasks", g)
	if err != nil {
		return err
	}
	_, err = w.exec(`INSERT INTO desk_anchors(gid, kind, name, created_at, changed_at) VALUES(?1, ?2, ?3, ?4, ?4)
		ON CONFLICT(gid) DO UPDATE SET changed_at = ?4, name = CASE WHEN ?5 THEN ?3 ELSE desk_anchors.name END`,
		g, anchorKindTask, name, w.at, cached)
	return err
}

// anchorName is the name of Asana task g: the cache's, else as last known ("" for none).
func anchorName(ctx context.Context, q dbQuerier, g string) (string, error) {
	var name string
	err := q.QueryRowContext(ctx, `SELECT COALESCE((SELECT name FROM tasks WHERE gid = ?1),
		(SELECT name FROM desk_anchors WHERE gid = ?1), '')`, g).Scan(&name)
	return desk.OneLine(name), err
}

// anchorOf returns the Asana task desk task t hangs on (through its parents), "" when it
// is in a local project.
func anchorOf(ctx context.Context, q dbQuerier, t readmodel.DeskTaskRow) (string, error) {
	for i := 0; i < 1000 && t.ProjectGID == ""; i++ {
		if t.ParentGID == "" {
			return "", nil
		}
		if desk.IsAnchor(t.ParentGID) {
			return t.ParentGID, nil
		}
		var err error
		if t, err = deskTaskRow(ctx, q, t.ParentGID); err != nil {
			return "", err
		}
	}
	return "", nil
}

// touchAnchorOf is touchAnchor of the Asana task t hangs on, or touchPlace of the Asana
// project and section it is placed in, if any.
func (w *deskWrite) touchAnchorOf(t readmodel.DeskTaskRow) error {
	if desk.IsAnchor(t.ProjectGID) {
		project, section, err := placedOf(w.ctx, w.tx, t)
		if err != nil {
			return err
		}
		return w.touchPlace(project, section)
	}
	if t.ProjectGID != "" {
		return nil
	}
	a, err := anchorOf(w.ctx, w.tx, t)
	if err != nil {
		return err
	}
	return w.touchAnchor(a)
}

// checkAnchorSubtasks refuses one more subtask right under Asana task g when it has
// desk.MaxAnchorSubtasks already. It runs in the write's transaction, which holds the
// write lock, so that two processes adding at once do not pass it both.
func (w *deskWrite) checkAnchorSubtasks(g string) error {
	var n int
	if err := w.tx.QueryRowContext(w.ctx, "SELECT count(*) FROM desk_tasks t WHERE t.parent_gid = ? AND "+deskTaskShown, g).Scan(&n); err != nil {
		return err
	}
	if n >= desk.MaxAnchorSubtasks {
		return fmt.Errorf("手元のサブタスクは 1 つの Asana のタスクに %d 件までです: %w", desk.MaxAnchorSubtasks, ErrDeskFull)
	}
	return nil
}

// checkThread refuses one more comment in the thread of Asana task g when it is full, or
// when all threads together are (desk.MaxThreadComments, desk.MaxPlacedComments).
func (w *deskWrite) checkThread(g string, more int) error {
	var n, all int
	if err := w.tx.QueryRowContext(w.ctx, `SELECT
		(SELECT count(*) FROM desk_comments WHERE task_gid = ?1),
		(SELECT count(*) FROM desk_comments WHERE task_gid NOT LIKE ?2)`, g, gid.DeskPrefix+"%").Scan(&n, &all); err != nil {
		return err
	}
	if n+more > desk.MaxThreadComments {
		return fmt.Errorf("この会話は %d 件までです。古い発言を消してください: %w", desk.MaxThreadComments, ErrDeskFull)
	}
	if all+more > desk.MaxPlacedComments {
		return fmt.Errorf("手元の会話の発言は全部で %d 件までです。古い会話を消してください: %w", desk.MaxPlacedComments, ErrDeskFull)
	}
	return nil
}

// errPlacedSend refuses to send a local-only task that hangs on an Asana task (its
// subtasks' tree has no project) or is placed in an Asana project: sending those comes
// later (Issue #151, design 段 4). Move it to a local project first.
func errPlacedSend(t readmodel.DeskTaskRow) error {
	if desk.IsAnchor(t.ProjectGID) {
		return fmt.Errorf("task %s is placed in an Asana project; sending it is not supported yet (move it to a local project with move_task first)", t.GID)
	}
	return fmt.Errorf("task %s hangs on an Asana task; sending it is not supported yet (move it to a local project with move_task first)", t.GID)
}

// isPlacedRoot reports whether t (the root of a send) is placed on Asana: hangs on an
// Asana task, or is in an Asana project.
func isPlacedRoot(t readmodel.DeskTaskRow) bool {
	return t.ProjectGID == "" || desk.IsAnchor(t.ProjectGID)
}

// ErrDeskFull reports a write refused because a limit of the desk is reached (Issue
// #151, design 9 章): readmodel's, for the entry points.
var ErrDeskFull = readmodel.ErrDeskFull

// DeskAnchored returns what hangs on Asana task g: its local-only subtasks (right under
// it) and the newest `newest` comments of its thread (oldest first; all for newest <= 0),
// with how many there are.
func (s *Store) DeskAnchored(ctx context.Context, g string, newest int) (readmodel.DeskAnchored, error) {
	out := readmodel.DeskAnchored{TaskGID: g, Subtasks: []readmodel.TaskSummary{}, Comments: []readmodel.DeskCommentRow{}}
	if !desk.IsAnchor(g) {
		return out, nil
	}
	err := s.deskRead(ctx, func(tx *sql.Tx) error {
		var err error
		if out.Name, err = anchorName(ctx, tx, g); err != nil {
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
		if err := tx.QueryRowContext(ctx, "SELECT count(*) FROM desk_comments WHERE task_gid = ?", g).Scan(&out.CommentsTotal); err != nil {
			return err
		}
		offset := 0
		if newest > 0 && out.CommentsTotal > newest {
			offset = out.CommentsTotal - newest
		}
		out.Comments, err = threadRows(ctx, tx, g, offset, newest)
		return err
	})
	return out, err
}

// DeskThread returns limit comments (all for limit <= 0) of the thread of Asana task g,
// oldest first, from offset on, and how many there are.
func (s *Store) DeskThread(ctx context.Context, g string, offset, limit int) ([]readmodel.DeskCommentRow, int, error) {
	var out []readmodel.DeskCommentRow
	var total int
	if !desk.IsAnchor(g) {
		return nil, 0, nil
	}
	err := s.deskRead(ctx, func(tx *sql.Tx) error {
		if err := tx.QueryRowContext(ctx, "SELECT count(*) FROM desk_comments WHERE task_gid = ?", g).Scan(&total); err != nil {
			return err
		}
		var err error
		out, err = threadRows(ctx, tx, g, offset, limit)
		return err
	})
	return out, total, err
}

func threadRows(ctx context.Context, q dbQuerier, g string, offset, limit int) ([]readmodel.DeskCommentRow, error) {
	if limit <= 0 {
		limit = -1
	}
	if offset < 0 {
		offset = 0
	}
	out, err := deskRows(ctx, q, scanDeskComment, "SELECT "+deskCommentColumns+
		" FROM desk_comments WHERE task_gid = ? ORDER BY created_at, rowid LIMIT ? OFFSET ?", g, limit, offset)
	if out == nil {
		out = []readmodel.DeskCommentRow{}
	}
	return out, err
}

// DeskAnchors returns the rows of desk_anchors of the gids (all for none).
func (s *Store) DeskAnchors(ctx context.Context, gids ...string) ([]readmodel.DeskAnchorRow, error) {
	var out []readmodel.DeskAnchorRow
	err := s.deskRead(ctx, func(tx *sql.Tx) error {
		var err error
		out, err = deskAnchorRows(ctx, tx, gids)
		return err
	})
	return out, err
}

func deskAnchorRows(ctx context.Context, q dbQuerier, gids []string) ([]readmodel.DeskAnchorRow, error) {
	scan := func(scan func(...any) error) (readmodel.DeskAnchorRow, error) {
		var a readmodel.DeskAnchorRow
		err := scan(&a.GID, &a.Kind, &a.Name, &a.ProjectGID, &a.CreatedAt, &a.ChangedAt)
		return a, err
	}
	const cols = "SELECT gid, kind, name, project_gid, created_at, changed_at FROM desk_anchors"
	if len(gids) == 0 {
		return deskRows(ctx, q, scan, cols+" ORDER BY changed_at DESC, gid")
	}
	var out []readmodel.DeskAnchorRow
	for _, g := range gids {
		rows, err := deskRows(ctx, q, scan, cols+" WHERE gid = ?", g)
		if err != nil {
			return nil, err
		}
		out = append(out, rows...)
	}
	return out, nil
}

// anchorsOfRows returns the desk_anchors rows of the Asana tasks rows hang on (a task's
// parent, a comment's task), for what a delete keeps.
func anchorsOfRows(ctx context.Context, q dbQuerier, rows readmodel.DeskRows) ([]readmodel.DeskAnchorRow, error) {
	seen := map[string]bool{}
	var gids []string
	add := func(g string) {
		if desk.IsAnchor(g) && !seen[g] {
			seen[g] = true
			gids = append(gids, g)
		}
	}
	for _, t := range rows.Tasks {
		add(t.ParentGID)
		add(t.ProjectGID) // placed in an Asana project, and its section
		add(t.SectionGID)
	}
	for _, c := range rows.Comments {
		add(c.TaskGID)
	}
	if len(gids) == 0 {
		return nil, nil
	}
	return deskAnchorRows(ctx, q, gids)
}

// restoreAnchor puts back the desk_anchors row of a restore (when there is none: a row is
// kept, so only a store that lost it, or rows of another store, lack it).
func (w *deskWrite) restoreAnchor(a readmodel.DeskAnchorRow) error {
	if !desk.IsAnchor(a.GID) {
		return nil
	}
	kind, project := anchorKindTask, ""
	switch a.Kind {
	case anchorKindProject:
		kind = a.Kind
	case anchorKindSection:
		if desk.IsAnchor(a.ProjectGID) {
			kind, project = a.Kind, a.ProjectGID
		}
	}
	_, err := w.exec(`INSERT INTO desk_anchors(gid, kind, name, project_gid, created_at, changed_at) VALUES(?, ?, ?, ?, ?, ?)
		ON CONFLICT(gid) DO NOTHING`, a.GID, kind, desk.OneLine(a.Name), project, a.CreatedAt, w.at)
	return err
}
