package store

import (
	"context"
	"errors"
	"time"

	"github.com/amasok/asagao/internal/domain/desk"
	"github.com/amasok/asagao/internal/readmodel"
)

// Comments of local-only tasks (Issue #99), as Markdown.

var errEmptyComment = errors.New("コメントが空です")

// DeskAddComment adds a comment to a local-only task and returns its gid.
func (s *Store) DeskAddComment(ctx context.Context, task, textMD string, by string, now time.Time) (string, error) {
	if isBlank(textMD) {
		return "", errEmptyComment
	}
	if err := desk.CheckComment(textMD); err != nil {
		return "", err
	}
	g := newDeskGID()
	err := s.deskTx(ctx, by, now, func(w *deskWrite) error {
		t, err := w.writableTask(task)
		if err != nil {
			return err
		}
		if _, err := w.exec(`INSERT INTO desk_comments(gid, task_gid, text_md, created_at, created_by, changed_at)
			VALUES(?, ?, ?, ?, ?, ?)`, g, task, textMD, w.at, w.by, w.at); err != nil {
			return err
		}
		return w.log(desk.ActionAddComment, task, t.ProjectGID, t.Name)
	})
	if err != nil {
		return "", err
	}
	return g, nil
}

// writableComment reads comment g for a write (it, and its task, must still be local).
func (w *deskWrite) writableComment(g string) (readmodel.DeskCommentRow, readmodel.DeskTaskRow, error) {
	if err := checkDeskGID("comment", g); err != nil {
		return readmodel.DeskCommentRow{}, readmodel.DeskTaskRow{}, err
	}
	c, err := deskCommentRow(w.ctx, w.tx, g)
	if err != nil {
		return c, readmodel.DeskTaskRow{}, err
	}
	if err := sentError("comment", g, c.SentTo, ""); err != nil {
		return c, readmodel.DeskTaskRow{}, err
	}
	t, err := w.writableTask(c.TaskGID)
	return c, t, err
}

// DeskEditComment replaces the text of a comment of a local-only task.
func (s *Store) DeskEditComment(ctx context.Context, g, textMD string, by string, now time.Time) error {
	if isBlank(textMD) {
		return errEmptyComment
	}
	if err := desk.CheckComment(textMD); err != nil {
		return err
	}
	return s.deskTx(ctx, by, now, func(w *deskWrite) error {
		_, t, err := w.writableComment(g)
		if err != nil {
			return err
		}
		if _, err := w.exec("UPDATE desk_comments SET text_md = ?, changed_at = ? WHERE gid = ?", textMD, w.at, g); err != nil {
			return err
		}
		return w.log(desk.ActionEditComment, t.GID, t.ProjectGID, t.Name)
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
