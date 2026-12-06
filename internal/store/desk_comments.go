package store

import (
	"context"
	"fmt"
	"time"

	"github.com/amasok/asagao/internal/domain/desk"
	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/readmodel"
)

// Comments of local-only tasks (Issue #99), as Markdown, and the thread of an Asana task
// (Issue #151): comments whose task_gid is the Asana task's gid, which only who wrote
// them may change (desk.CanEditComment, desk.CanDeleteComment).

var errEmptyComment = i18n.Errorf(tEmptyComment)

// DeskAddComment adds a comment to a local-only task, or to the thread of Asana task task
// (in the cache; desk.IsAnchor), and returns its gid.
func (s *Store) DeskAddComment(ctx context.Context, task, textMD string, by string, now time.Time) (string, error) {
	if isBlank(textMD) {
		return "", errEmptyComment
	}
	if err := desk.CheckComment(textMD); err != nil {
		return "", err
	}
	g := newDeskGID()
	err := s.deskTx(ctx, by, now, func(w *deskWrite) error {
		at, err := w.commentPlace(task)
		if err != nil {
			return err
		}
		if desk.IsAnchor(task) {
			if err := w.checkThread(task, 1); err != nil {
				return err
			}
		}
		if _, err := w.exec(`INSERT INTO desk_comments(gid, task_gid, text_md, created_at, created_by, changed_at)
			VALUES(?, ?, ?, ?, ?, ?)`, g, task, textMD, w.at, w.by, w.at); err != nil {
			return err
		}
		return w.log(desk.ActionAddComment, at.target, at.project, at.name)
	})
	if err != nil {
		return "", err
	}
	return g, nil
}

// commentAt is where a comment is, as the activity rows name it: its task (a desk task, or
// the Asana task of a thread), that task's local project ("" for a thread) and name.
type commentAt struct {
	target, project, name string
}

// commentPlace checks that task can take a comment now (a desk task still on the desk, or
// an Asana task in the cache: anchorTask records it) and says where that is.
func (w *deskWrite) commentPlace(task string) (commentAt, error) {
	if desk.IsAnchor(task) {
		name, err := w.anchorTask(task)
		return commentAt{target: task, name: name}, err
	}
	t, err := w.writableTask(task)
	if err != nil {
		return commentAt{}, err
	}
	return commentAt{target: t.GID, project: t.ProjectGID, name: t.Name}, w.touchAnchorOf(t)
}

// writableComment reads comment g for a write (it, and its task, must still be local).
// A comment of a thread may be written while its Asana task is not in the cache (it is
// the user's, kept on this computer), as by its rights say: change it (edit) only who
// wrote it, delete it who wrote it or the user (in the TUI).
func (w *deskWrite) writableComment(g string, edit bool) (readmodel.DeskCommentRow, commentAt, error) {
	if err := checkDeskGID("comment", g); err != nil {
		return readmodel.DeskCommentRow{}, commentAt{}, err
	}
	c, err := deskCommentRow(w.ctx, w.tx, g)
	if err != nil {
		return c, commentAt{}, err
	}
	switch thread := desk.IsAnchor(c.TaskGID); {
	case thread && c.SendState() == readmodel.CommentSent && !edit:
		// a thread comment sent (段 4) may be deleted: the Asana comment stays
	case thread && c.SendState() == readmodel.CommentMaybe:
		return c, commentAt{}, fmt.Errorf("comment %s may be in Asana (it is being looked for): %w", g, ErrDeskSending)
	default:
		if err := sentError("comment", g, c.SentTo, ""); err != nil {
			return c, commentAt{}, err
		}
	}
	if !desk.IsAnchor(c.TaskGID) {
		t, err := w.writableTask(c.TaskGID)
		if err != nil {
			return c, commentAt{}, err
		}
		return c, commentAt{target: t.GID, project: t.ProjectGID, name: t.Name}, w.touchAnchorOf(t)
	}
	if edit && !desk.CanEditComment(w.by, c.CreatedBy) || !edit && !desk.CanDeleteComment(w.by, c.CreatedBy) {
		return c, commentAt{}, &NotAuthorError{Author: c.CreatedBy, Edit: edit}
	}
	name, err := anchorName(w.ctx, w.tx, c.TaskGID)
	if err != nil {
		return c, commentAt{}, err
	}
	return c, commentAt{target: c.TaskGID, name: name}, w.touchAnchor(c.TaskGID)
}

// NotAuthorError is a thread comment changed (Edit) or deleted by someone who may not:
// it wraps desk.ErrNotAuthor, and says who wrote it (as desk_comments.created_by has it).
type NotAuthorError = readmodel.NotAuthorError

// DeskEditComment replaces the text of a comment of a local-only task, or of a thread
// (only who wrote it may).
func (s *Store) DeskEditComment(ctx context.Context, g, textMD string, by string, now time.Time) error {
	if isBlank(textMD) {
		return errEmptyComment
	}
	if err := desk.CheckComment(textMD); err != nil {
		return err
	}
	return s.deskTx(ctx, by, now, func(w *deskWrite) error {
		_, at, err := w.writableComment(g, true)
		if err != nil {
			return err
		}
		if _, err := w.exec("UPDATE desk_comments SET text_md = ?, changed_at = ? WHERE gid = ?", textMD, w.at, g); err != nil {
			return err
		}
		return w.log(desk.ActionEditComment, at.target, at.project, at.name)
	})
}

func isBlank(s string) bool {
	for _, r := range s {
		if r != ' ' && r != '\t' && r != '\n' && r != '\r' && r != '　' {
			return false
		}
	}
	return true
}
