package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/amasok/asagao/internal/domain/desk"
	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/readmodel"
)

// Comments of local-only tasks (Issue #99), as Markdown, and the thread of an Asana task
// (Issue #151): comments whose task_gid is the Asana task's gid. Of both, only who wrote
// one may change it (desk.CanEditComment, desk.CanDeleteComment; Issue #324).

var errEmptyComment = i18n.Errorf(tEmptyComment)

// DeskAddComment adds a comment to a local-only task, or to the thread of Asana task task
// (in the cache; desk.IsAnchor), and returns its gid.
func (s *Store) DeskAddComment(ctx context.Context, task, textMD string, by string, now time.Time) (string, error) {
	return s.DeskAddCommentExpect(ctx, task, textMD, by, nil, now)
}

// DeskAddCommentExpect is DeskAddComment written only while by's comments on task are
// still expect's (nil: whatever they are; deskCommentsMine), compared in the write's
// transaction: else nothing is written (readmodel.ErrCommentChanged), so that the same
// expect adds one comment (Issue #191).
func (s *Store) DeskAddCommentExpect(ctx context.Context, task, textMD string, by string, expect *readmodel.CommentsMine, now time.Time) (string, error) {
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
		if expect != nil {
			mine, err := deskCommentsMine(w.ctx, w.tx, task, w.by)
			if err != nil {
				return err
			}
			if !mine.Same(*expect) {
				return readmodel.ErrCommentChanged
			}
			if err := useConfirm(w.ctx, w.tx, expect.Token, task, expect.Used, w.at); err != nil {
				return err
			}
		}
		// (after the comparison: what was written already is not refused for the limits)
		if w.by == desk.ByChrome {
			if err := w.checkChromeRate(now); err != nil {
				return err
			}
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
		if w.by != desk.ByTUI && w.by != desk.ByChrome { // (the extension's user is a person: Issue #436)
			// An agent writes again: the task awaits a reply though its clock is behind the
			// comment that needed none, which awaitingQuery would still take as the last.
			if _, err := w.exec("UPDATE desk_comments SET reply_waived_at = '' WHERE task_gid = ? AND reply_waived_at <> ''", task); err != nil {
				return err
			}
		}
		return w.logRow(activityRow{action: desk.ActionAddComment, target: at.target, project: at.project, name: at.name, comment: g})
	})
	if err != nil {
		return "", err
	}
	return g, nil
}

// checkChromeRate refuses one more comment of the Chrome extension at now when it wrote
// desk.ChromeCommentsPerMinute in the last minute or desk.ChromeCommentsPerHour in the last
// hour (desk.ErrChromeRate), over all tasks: counted in the write's transaction, so that two
// hosts at once do not both pass (Issue #436). The comments still there are counted, in the
// order they were written; a time that cannot be read counts as now.
func (w *deskWrite) checkChromeRate(now time.Time) error {
	rows, err := w.tx.QueryContext(w.ctx, `SELECT created_at FROM desk_comments WHERE created_by = ?
		ORDER BY rowid DESC LIMIT ?`, desk.ByChrome, desk.ChromeCommentsPerHour)
	if err != nil {
		return err
	}
	defer rows.Close()
	minute, hour := 0, 0
	for rows.Next() {
		var at string
		if err := rows.Scan(&at); err != nil {
			return err
		}
		t, err := time.Parse(time.RFC3339Nano, at)
		if err != nil {
			t = now
		}
		if t.After(now.Add(-time.Hour)) {
			hour++
		}
		if t.After(now.Add(-time.Minute)) {
			minute++
		}
	}
	if err := rows.Err(); err != nil {
		return err
	}
	if minute >= desk.ChromeCommentsPerMinute || hour >= desk.ChromeCommentsPerHour {
		return desk.ErrChromeRate
	}
	return nil
}

// DeskCommentsMine is how many comments of task (a local-only task, or the conversation of
// an Asana task) by wrote, and the last one's gid: what DeskAddCommentExpect compares.
func (s *Store) DeskCommentsMine(ctx context.Context, task, by string) (readmodel.CommentsMine, error) {
	return deskCommentsMine(ctx, s.db, task, by)
}

// DeskCommentAfter is the text of the newest comment by wrote on task, when it is newer
// than by's comment last ("" for none): ok is false when there is none newer, and when last
// is no longer there (which came first cannot be told then). After an add refused with
// readmodel.ErrCommentChanged, it tells whether the same text was written already (Issue
// #436, chrome-inline design-write.md 2 章).
func (s *Store) DeskCommentAfter(ctx context.Context, task, by, last string) (text string, ok bool, err error) {
	err = s.deskRead(ctx, func(tx *sql.Tx) error {
		var newest string
		switch err := tx.QueryRowContext(ctx, `SELECT gid, text_md FROM desk_comments
			WHERE task_gid = ? AND created_by = ? ORDER BY rowid DESC LIMIT 1`, task, by).Scan(&newest, &text); {
		case errors.Is(err, sql.ErrNoRows):
			return nil
		case err != nil:
			return err
		}
		if last == "" {
			ok = true
			return nil
		}
		if newest == last {
			return nil
		}
		var n int
		if err := tx.QueryRowContext(ctx, "SELECT count(*) FROM desk_comments WHERE gid = ? AND task_gid = ? AND created_by = ?",
			last, task, by).Scan(&n); err != nil {
			return err
		}
		ok = n > 0
		return nil
	})
	if err != nil || !ok {
		return "", false, err
	}
	return text, true, nil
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

// writableComment reads comment g for a write (it, and its task, must still be local) by
// someone with the right to it: change it (edit) only who wrote it, delete it who wrote it
// or the user (in the TUI); else *NotAuthorError, after every other reason to refuse. A
// comment of a thread may be written while its Asana task is not in the cache (it is the
// user's, kept on this computer).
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
	thread := desk.IsAnchor(c.TaskGID)
	refused := edit && !desk.CanEditComment(w.by, c.CreatedBy) || !edit && !desk.CanDeleteComment(w.by, c.CreatedBy)
	notAuthor := &NotAuthorError{Author: c.CreatedBy, Edit: edit, Thread: thread}
	if !thread {
		t, err := w.writableTask(c.TaskGID)
		if err != nil {
			return c, commentAt{}, err
		}
		if refused { // (Issue #324)
			return c, commentAt{}, notAuthor
		}
		return c, commentAt{target: t.GID, project: t.ProjectGID, name: t.Name}, w.touchAnchorOf(t)
	}
	if refused {
		return c, commentAt{}, notAuthor
	}
	name, err := anchorName(w.ctx, w.tx, c.TaskGID)
	if err != nil {
		return c, commentAt{}, err
	}
	return c, commentAt{target: c.TaskGID, name: name}, w.touchAnchor(c.TaskGID)
}

// NotAuthorError is a local comment changed (Edit) or deleted by someone who may not:
// it wraps desk.ErrNotAuthor, and says who wrote it (as desk_comments.created_by has it).
type NotAuthorError = readmodel.NotAuthorError

// DeskEditComment replaces the text of a comment of a local-only task or of a thread
// (only who wrote it may).
func (s *Store) DeskEditComment(ctx context.Context, g, textMD string, by string, now time.Time) error {
	return s.DeskEditCommentExpect(ctx, g, textMD, by, nil, now)
}

// DeskEditCommentExpect is DeskEditComment written only while the comment's Markdown is
// still expect.Text (nil: whatever it is), compared in the write's transaction: else
// nothing is written (readmodel.ErrCommentChanged).
func (s *Store) DeskEditCommentExpect(ctx context.Context, g, textMD string, by string, expect *readmodel.CommentExpect, now time.Time) error {
	if isBlank(textMD) {
		return errEmptyComment
	}
	if err := desk.CheckComment(textMD); err != nil {
		return err
	}
	return s.deskTx(ctx, by, now, func(w *deskWrite) error {
		c, at, err := w.writableComment(g, true)
		if err != nil {
			return err
		}
		if err := expectDeskComment(w, c, expect); err != nil {
			return err
		}
		return w.editComment(c, at, textMD)
	})
}

// editComment writes textMD as the text of c, at at (as writableComment gave them).
func (w *deskWrite) editComment(c readmodel.DeskCommentRow, at commentAt, textMD string) error {
	// (another text may ask again: "no reply needed" was said of the old one, Issue #326)
	if _, err := w.exec("UPDATE desk_comments SET text_md = ?, changed_at = ?, reply_waived_at = '' WHERE gid = ?", textMD, w.at, c.GID); err != nil {
		return err
	}
	r := activityRow{action: desk.ActionEditComment, target: at.target, project: at.project, name: at.name, comment: c.GID}
	if desk.CanUndoChange(w.by) { // the user's own: only who wrote a comment changes it (Issue #329)
		is, err := deskCommentRow(w.ctx, w.tx, c.GID) // (as it is read back)
		if err != nil {
			return err
		}
		r.before = changedFields(commentFields(c), commentFields(is))
	}
	return w.logRow(r)
}

// deskCommentsMine is how many comments of task (a local-only task or a thread) by wrote,
// and the last one's gid: the one written last (rowid), not the one with the latest time,
// which is another when the clock was set back.
func deskCommentsMine(ctx context.Context, q dbQuerier, task, by string) (readmodel.CommentsMine, error) {
	var m readmodel.CommentsMine
	err := q.QueryRowContext(ctx, `SELECT count(*), COALESCE((SELECT gid FROM desk_comments
			WHERE task_gid = ?1 AND created_by = ?2 ORDER BY rowid DESC LIMIT 1), '')
		FROM desk_comments WHERE task_gid = ?1 AND created_by = ?2`, task, by).Scan(&m.Count, &m.Last)
	return m, err
}

// DeskCommentRecord reads comment g as it is now (Issue #191), checked as by's edit (edit)
// or delete of it at now would check it (who wrote it, whether it was sent; Issue #194),
// so that a dry run refuses what the write would refuse. Nothing is written: the checks
// run in a transaction rolled back.
func (s *Store) DeskCommentRecord(ctx context.Context, g, by string, edit bool, now time.Time) (readmodel.DeskCommentRow, error) {
	var c readmodel.DeskCommentRow
	err := s.deskTx(ctx, by, now, func(w *deskWrite) error {
		var err error
		if c, _, err = w.writableComment(g, edit); err != nil {
			return err
		}
		return errDeskDryRun
	})
	if !errors.Is(err, errDeskDryRun) {
		return readmodel.DeskCommentRow{}, err
	}
	return c, nil
}

// errDeskDryRun rolls back the transaction of a check that writes nothing.
var errDeskDryRun = errors.New("desk: dry run")

// expectDeskComment refuses a write with a confirm token (expect not nil) to comment c
// when its Markdown is no longer expect.Text, or the token was used
// (readmodel.ErrCommentChanged); else it records the token as used, in w's transaction.
func expectDeskComment(w *deskWrite, c readmodel.DeskCommentRow, expect *readmodel.CommentExpect) error {
	if expect == nil {
		return nil
	}
	if c.TextMD != expect.Text {
		return readmodel.ErrCommentChanged
	}
	return useConfirm(w.ctx, w.tx, expect.Token, c.GID, expect.Used, w.at)
}

// DeskCommentTarget is task (a local-only task, or the Asana task of a thread) as a
// comment's dry run shows it: its name, its project's name and by's comments on it.
// ErrNotFound when it is neither.
func (s *Store) DeskCommentTarget(ctx context.Context, task, by string) (readmodel.CommentTarget, error) {
	t := readmodel.CommentTarget{TaskGID: task, Projects: []string{}}
	if desk.IsAnchor(task) {
		name, err := anchorName(ctx, s.db, task)
		if err != nil {
			return t, err
		}
		t.TaskName = name
	} else {
		if err := checkDeskGID("task", task); err != nil {
			return t, err
		}
		row, err := deskTaskRow(ctx, s.db, task)
		if err != nil {
			return t, err
		}
		t.TaskName = desk.OneLine(row.Name)
		if row.ProjectGID != "" {
			if p, err := deskProjectRow(ctx, s.db, row.ProjectGID); err == nil {
				t.Projects = append(t.Projects, desk.OneLine(p.Name))
			} else if !errors.Is(err, ErrNotFound) {
				return t, err
			}
		}
	}
	var err error
	t.Mine, err = deskCommentsMine(ctx, s.db, task, by)
	return t, err
}

func isBlank(s string) bool {
	for _, r := range s {
		if r != ' ' && r != '\t' && r != '\n' && r != '\r' && r != '　' {
			return false
		}
	}
	return true
}
