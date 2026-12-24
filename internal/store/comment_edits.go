package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/amasok/asagao/internal/asana/model"
	"github.com/amasok/asagao/internal/domain/desk"
	"github.com/amasok/asagao/internal/domain/outbox"
	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/readmodel"
)

func init() {
	registerUndo(OpAddComment, func(ctx context.Context, tx *sql.Tx, op *Op, p outbox.AddComment) error {
		gid := p.StoryGID
		if gid == "" {
			return nil
		}
		// A local-only comment being sent goes back to the desk (Issue #99).
		if err := deskReturnComment(ctx, tx, gid, desk.ActionReturn, sentSince(op, false, time.Time{}), time.Time{}); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, "DELETE FROM stories WHERE gid = ?", gid); err != nil {
			return err
		}
		return dropChangesOf(ctx, tx, gid, OpUpdateStory, OpDeleteStory)
	})
	registerUndo(OpUpdateStory, func(ctx context.Context, tx *sql.Tx, op *Op, p outbox.UpdateStory) error {
		return undoStoryOp(ctx, tx, op, p.Story)
	})
	registerUndo(OpDeleteStory, func(ctx context.Context, tx *sql.Tx, op *Op, p outbox.DeleteStory) error {
		return undoStoryOp(ctx, tx, op, p.Story)
	})
	registerUndo(OpUploadAttachment, func(ctx context.Context, tx *sql.Tx, op *Op, p outbox.UploadAttachment) error {
		gid := p.Attachment
		if _, err := tx.ExecContext(ctx, "DELETE FROM attachments WHERE gid = ?", gid); err != nil {
			return err
		}
		return dropChangesOf(ctx, tx, gid, OpDeleteAttachment)
	})
	registerUndo(OpDeleteAttachment, undoAttachmentDelete)

	e := entryEditor{
		// (none: keys are compared by the task, where another comment's text is no change of
		// this one's. Changing, taking out and putting back compare the text, editKeys)
		keys:    noKeys,
		check:   noCheck,
		refresh: noRefresh, // (applyEditTx shows it, once its base is saved)
	}
	e.apply, e.keeper = applyCommentEntry, &keeper{read: readCommentAuthor, show: showCommentAuthor}
	registerEditor(e, OpAddComment)
	e.keeper = nil
	e.apply = func(ctx context.Context, tx *sql.Tx, op Op) error { return applyStoryOp(ctx, tx, op.TaskGID, op) }
	registerEditor(e, OpUpdateStory)
}

// readCommentAuthor is the user, and the name they had, as the comment add_comment entry op
// adds shows its author.
func readCommentAuthor(ctx context.Context, tx *sql.Tx, op Op) (map[string]any, error) {
	r, err := getStoryRow(ctx, tx, outbox.FieldStr(op, "story_gid"))
	if errors.Is(err, ErrNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return map[string]any{"author": r.ByGID, "author_name": r.ByName}, nil
}

// showCommentAuthor gives the comment of op, shown again, the name its author had
// (readCommentAuthor): not when it is another user's now.
func showCommentAuthor(ctx context.Context, tx *sql.Tx, op Op, kept map[string]any, undone bool) error {
	if undone {
		return nil
	}
	_, err := tx.ExecContext(ctx, "UPDATE stories SET created_by_name = ? WHERE gid = ? AND created_by_gid = ?",
		kept["author_name"], outbox.FieldStr(op, "story_gid"), kept["author"])
	return err
}

// applyCommentEntry shows the comment of add_comment entry op again: the user's.
func applyCommentEntry(ctx context.Context, tx *sql.Tx, op Op) error {
	p, _ := outbox.BestEffortPayload[outbox.AddComment](op)
	if p.StoryGID == "" {
		return nil
	}
	me := ""
	if err := scanIfAny(tx.QueryRowContext(ctx, "SELECT value FROM sync_state WHERE key = ?", keyMeGID), &me); err != nil {
		return err
	}
	_, err := tx.ExecContext(ctx, `INSERT OR IGNORE INTO stories
		(gid, task_gid, type, resource_subtype, text, created_by_gid, created_by_name, created_at, html_text)
		VALUES(?, ?, 'comment', 'comment_added', ?, ?, COALESCE((SELECT name FROM users WHERE gid = ?), ''), ?, ?)`,
		p.StoryGID, op.TaskGID, p.Text, me, me, op.CreatedAt, p.HTMLText)
	return err
}

// Editing and deleting the user's comments, and deleting attachments (#34). As every other
// write, the change is applied to the local tables at once and queued in the outbox:
//
//   - update_story / delete_story / delete_attachment hold the comment's or attachment's
//     gid in payload ("story" / "attachment") and the task in task_gid;
//   - a comment or attachment not sent yet (a "local:" gid) is changed in its own create
//     while that has never been sent: an edit rewrites the add_comment, a delete discards
//     the add_comment or the upload_attachment. Once the create is being sent (or checked)
//     its payload must stay what was sent, so the change is queued with the local gid and
//     waits (sync.Push) until Asana has created it (the result recorded under "story:" /
//     "att:");
//   - refreshing a task's comments or attachments from Asana (ReplaceStories,
//     ReplaceAttachments) applies the queued edits and deletes again, so a list read
//     before they were sent does not bring the old text or the deleted item back.

const (
	OpUpdateStory      = outbox.KindUpdateStory
	OpDeleteStory      = outbox.KindDeleteStory
	OpDeleteAttachment = outbox.KindDeleteAttachment
)

// ErrNotOwnComment is returned when a comment that the logged-in user did not write is
// edited or deleted (Asana lets users change only their own comments).
var ErrNotOwnComment = i18n.Errorf(tNotOwnComment)

// storyRow is a stored comment, as kept in a delete_story's base to put it back.
type storyRow struct {
	GID, TaskGID, Type, Subtype, Text, HTMLText, ByGID, ByName, CreatedAt, Reactions string
}

func (r storyRow) base() map[string]any {
	return map[string]any{"task": r.TaskGID, "type": r.Type, "resource_subtype": r.Subtype, "text": r.Text,
		"html_text": r.HTMLText, "created_by_gid": r.ByGID, "created_by_name": r.ByName, "created_at": r.CreatedAt,
		"reactions": r.Reactions}
}

func getStoryRow(ctx context.Context, tx dbQuerier, gid string) (*storyRow, error) {
	var r storyRow
	err := tx.QueryRowContext(ctx, `SELECT gid, task_gid, type, resource_subtype, text, html_text, created_by_gid,
		created_by_name, created_at, reactions FROM stories WHERE gid = ?`, gid).
		Scan(&r.GID, &r.TaskGID, &r.Type, &r.Subtype, &r.Text, &r.HTMLText, &r.ByGID, &r.ByName, &r.CreatedAt, &r.Reactions)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, fmt.Errorf("comment %s: %w", gid, ErrNotFound)
	}
	return &r, err
}

// ownComment returns the comment gid if the logged-in user (me) wrote it.
func ownComment(ctx context.Context, tx dbQuerier, gid, me string) (*storyRow, error) {
	r, err := getStoryRow(ctx, tx, gid)
	if err != nil {
		return nil, err
	}
	if r.Type != "comment" {
		return nil, i18n.Errorf(tNotComment, gid)
	}
	if me == "" || r.ByGID != me {
		return nil, ErrNotOwnComment
	}
	return r, nil
}

// unsentCreate returns the create (kind) of a comment or attachment with a local gid, as
// long as it was never sent: until then it can be rewritten or dropped.
func unsentCreate(ctx context.Context, tx *sql.Tx, kind Kind, gid string) (*Op, error) {
	where, args := scoped(ctx, "kind = ? AND "+stateIn(ctx, outbox.StateSet{OpPending, OpFailed})+" AND verify = 0 AND sent_at = '' AND attempts = 0", kind)
	ops, err := opsWhere(ctx, tx, refIs(gid), where, args...)
	if err != nil || len(ops) == 0 {
		return nil, err
	}
	return &ops[0], nil
}

// OwnComment reads one of the user's comments as it is now (Issue #191): refused, as an
// edit is, when it is not a comment or someone else wrote it.
func (s *Store) OwnComment(ctx context.Context, storyGID string) (readmodel.CommentState, error) {
	me, err := s.MeGID(ctx)
	if err != nil {
		return readmodel.CommentState{}, err
	}
	r, err := ownComment(ctx, s.db, storyGID, me)
	if err != nil {
		return readmodel.CommentState{}, err
	}
	return readmodel.CommentState{GID: r.GID, TaskGID: r.TaskGID, Text: r.Text, HTMLText: r.HTMLText}, nil
}

// expectComment refuses a write with a confirm token (expect not nil) to row when its text
// is no longer what expect says, or the token was used (readmodel.ErrCommentChanged); else
// it records the token as used, in tx.
func expectComment(ctx context.Context, tx *sql.Tx, row *storyRow, expect *readmodel.CommentExpect, now time.Time) error {
	if expect == nil {
		return nil
	}
	if row.Text != expect.Text || row.HTMLText != expect.HTMLText {
		return readmodel.ErrCommentChanged
	}
	return useConfirm(ctx, tx, expect.Token, row.GID, expect.Used, formatTime(now))
}

// EditCommentLocal changes the text of one of the user's comments (htmlText, Asana rich
// text, is sent instead of text if set) and queues it.
func (s *Store) EditCommentLocal(ctx context.Context, storyGID, text, htmlText string, now time.Time) error {
	return s.EditCommentLocalExpect(ctx, storyGID, text, htmlText, nil, now)
}

// EditCommentLocalExpect is EditCommentLocal written only while the comment's text and
// html_text are still expect's (nil: whatever they are), compared in the write's
// transaction: else nothing is written (readmodel.ErrCommentChanged).
func (s *Store) EditCommentLocalExpect(ctx context.Context, storyGID, text, htmlText string, expect *readmodel.CommentExpect, now time.Time) error {
	if strings.TrimSpace(text) == "" {
		return i18n.Errorf(tEmptyComment)
	}
	me, err := s.MeGID(ctx)
	if err != nil {
		return err
	}
	return s.tx(ctx, func(tx *sql.Tx) error {
		row, err := ownComment(ctx, tx, storyGID, me)
		if err != nil {
			return err
		}
		if err := expectComment(ctx, tx, row, expect, now); err != nil {
			return err
		}
		if row.Text == text && row.HTMLText == htmlText {
			return nil
		}
		if _, err := tx.ExecContext(ctx, "UPDATE stories SET text = ?, html_text = ? WHERE gid = ?", text, htmlText, storyGID); err != nil {
			return err
		}
		if IsLocalGID(storyGID) {
			create, err := unsentCreate(ctx, tx, OpAddComment, storyGID)
			if err != nil {
				return err
			}
			if create != nil { // not sent yet: send the new text instead
				if err := outbox.EditPayload(create, func(p *outbox.AddComment) { p.Text, p.HTMLText = text, htmlText }); err != nil {
					return err
				}
				return saveOp(ctx, tx, create)
			}
			if err := ensureStoryCreateQueued(ctx, tx, OpAddComment, storyGID); err != nil {
				return err
			}
		}
		// Join the edit not sent yet, so its base stays the text before the first edit.
		op, err := findStoryOp(ctx, tx, OpUpdateStory, storyGID, outbox.StateSet{OpPending, OpFailed})
		if err != nil {
			return err
		}
		if op == nil {
			op = &Op{Kind: OpUpdateStory, TaskGID: row.TaskGID, State: OpPending, CreatedAt: formatTime(now),
				Base: map[string]any{"text": row.Text, "html_text": row.HTMLText}}
		}
		if op.Base["text"] == text && op.Base["html_text"] == htmlText { // back to what Asana has
			err := dropQueued(ctx, tx, op.ID)
			return err
		}
		if err := outbox.SetPayload(op, outbox.UpdateStory{Story: storyGID, Text: text, HTMLText: htmlText}); err != nil {
			return err
		}
		op.State, op.LastError = OpPending, ""
		return saveOp(ctx, tx, op)
	})
}

// DeleteCommentLocal deletes one of the user's comments and queues the delete.
func (s *Store) DeleteCommentLocal(ctx context.Context, storyGID string, now time.Time) error {
	return s.DeleteCommentLocalExpect(ctx, storyGID, nil, now)
}

// DeleteCommentLocalExpect is DeleteCommentLocal done only while the comment's text and
// html_text are still expect's (nil: whatever they are), as EditCommentLocalExpect.
func (s *Store) DeleteCommentLocalExpect(ctx context.Context, storyGID string, expect *readmodel.CommentExpect, now time.Time) error {
	me, err := s.MeGID(ctx)
	if err != nil {
		return err
	}
	return s.tx(ctx, func(tx *sql.Tx) error {
		row, err := ownComment(ctx, tx, storyGID, me)
		if err != nil {
			return err
		}
		if err := expectComment(ctx, tx, row, expect, now); err != nil {
			return err
		}
		if IsLocalGID(storyGID) {
			create, err := unsentCreate(ctx, tx, OpAddComment, storyGID)
			if err != nil {
				return err
			}
			if create != nil { // never sent: forget it (with the edits queued for it)
				return discardOpTx(ctx, tx, create)
			}
			if err := ensureStoryCreateQueued(ctx, tx, OpAddComment, storyGID); err != nil {
				return err
			}
		}
		if _, err := tx.ExecContext(ctx, "DELETE FROM stories WHERE gid = ?", storyGID); err != nil {
			return err
		}
		op := &Op{Kind: OpDeleteStory, TaskGID: row.TaskGID, Base: row.base(), State: OpPending, CreatedAt: formatTime(now)}
		return savePayload(ctx, tx, op, outbox.DeleteStory{Story: storyGID, Text: row.Text})
	})
}

// DeleteAttachmentLocal deletes an attachment of a task and queues the delete.
//
// The local file of the attachment (downloaded, or the copy of a file not uploaded yet) is
// removed with it: a file the user deleted must not stay on the computer. Discarding the
// delete puts the attachment back without it (it is downloaded again when opened). Only
// the copy that an upload being sent (or checked) may still need stays, until the delete
// is sent (payload "path", see sync.Push).
func (s *Store) DeleteAttachmentLocal(ctx context.Context, gid string, now time.Time) error {
	var remove string
	err := s.tx(ctx, func(tx *sql.Tx) error {
		row, err := getAttachmentRow(ctx, tx, gid)
		if err != nil {
			return err
		}
		path, _ := row["local_path"].(string)
		name, _ := row["name"].(string)
		payload := outbox.DeleteAttachment{Attachment: gid, Name: name}
		if IsLocalGID(gid) {
			create, err := unsentCreate(ctx, tx, OpUploadAttachment, gid)
			if err != nil {
				return err
			}
			if create != nil { // never uploaded: forget it, and its copy
				up, _ := outbox.BestEffortPayload[outbox.UploadAttachment](*create)
				remove = up.Path
				return discardOpTx(ctx, tx, create)
			}
			if err := ensureStoryCreateQueued(ctx, tx, OpUploadAttachment, gid); err != nil {
				return err
			}
			if path != "" { // the upload may be sent again from it
				payload.Path = path
				path = ""
			}
		}
		if path != "" {
			remove, row["local_path"] = path, ""
		}
		if _, err := tx.ExecContext(ctx, "DELETE FROM attachments WHERE gid = ?", gid); err != nil {
			return err
		}
		op := &Op{Kind: OpDeleteAttachment, TaskGID: row["parent_gid"].(string), Base: row, State: OpPending, CreatedAt: formatTime(now)}
		return savePayload(ctx, tx, op, payload)
	})
	if err == nil && remove != "" {
		if rerr := s.RemoveAttachmentFile(remove); rerr != nil {
			return i18n.Errorf(tAttachmentNotGone, remove, rerr)
		}
	}
	return err
}

// attachmentColumns are the attachments columns kept in a delete_attachment's base.
var attachmentColumns = []string{"parent_gid", "name", "resource_subtype", "host", "view_url", "permanent_url", "size", "created_at", "local_path"}

func getAttachmentRow(ctx context.Context, tx *sql.Tx, gid string) (map[string]any, error) {
	var parent, name, subtype, host, viewURL, permURL, createdAt, path string
	var size int64
	err := tx.QueryRowContext(ctx, `SELECT parent_gid, name, resource_subtype, host, view_url, permanent_url, size,
		created_at, local_path FROM attachments WHERE gid = ?`, gid).
		Scan(&parent, &name, &subtype, &host, &viewURL, &permURL, &size, &createdAt, &path)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, fmt.Errorf("attachment %s: %w", gid, ErrNotFound)
	}
	if err != nil {
		return nil, err
	}
	return map[string]any{"parent_gid": parent, "name": name, "resource_subtype": subtype, "host": host,
		"view_url": viewURL, "permanent_url": permURL, "size": size, "created_at": createdAt, "local_path": path}, nil
}

// ensureStoryCreateQueued checks that a comment or attachment with a local gid still has
// its create in the outbox (in any state): a change queued for it waits for that.
func ensureStoryCreateQueued(ctx context.Context, tx *sql.Tx, kind Kind, gid string) error {
	ops, err := opsWhere(ctx, tx, refIs(gid), "kind = ?", kind)
	if err != nil {
		return err
	}
	if len(ops) == 0 {
		return fmt.Errorf("%s: %w", gid, ErrNotFound)
	}
	// What one writer created and did not send is not another's to change or delete: an
	// agent's call the user's or another approval's, the user an approval's (Issue #246).
	for _, op := range ops {
		if err := guardRows(ctx, tx, op.ID); err != nil {
			return err
		}
	}
	return nil
}

// findStoryOp returns the newest entry of kind whose payload names gid (refOf), in one of
// states (stateIn).
func findStoryOp(ctx context.Context, tx *sql.Tx, kind Kind, gid string, states outbox.StateSet) (*Op, error) {
	where, args := scoped(ctx, "kind = ? AND "+stateIn(ctx, states), kind)
	return lastOpWhere(ctx, tx, refIs(gid), where, args...)
}

// reapplyStoryOps applies the queued edits and deletes of a task's comments to its stories
// again (after they were replaced by what Asana returned), in the order they were made. A
// failed one is not: Asana's version is shown, as for a failed task update. The comment
// they name is the one Asana created for it, for a local gid already sent (resolveResult);
// one whose payload does not read entirely (held) is applied as far as it reads.
func reapplyStoryOps(ctx context.Context, tx *sql.Tx, taskGID string) error {
	ops, err := opsWhere(ctx, tx, nil, "kind IN (?, ?) AND "+stateSQL("state", outbox.Reapplied), OpUpdateStory, OpDeleteStory)
	if err != nil {
		return err
	}
	for _, op := range ops {
		if err := applyStoryOp(ctx, tx, taskGID, op); err != nil {
			return err
		}
	}
	return nil
}

// applyStoryOp applies entry op, an edit or a delete of a comment, to the stories of a task.
func applyStoryOp(ctx context.Context, tx *sql.Tx, taskGID string, op Op) error {
	ref := refOf(op)
	if ref == "" {
		return nil
	}
	gid, err := resolveResult(ctx, tx, resultPrefixStory, ref)
	if err != nil {
		return err
	}
	if op.Kind == OpDeleteStory {
		_, err = tx.ExecContext(ctx, "DELETE FROM stories WHERE task_gid = ? AND gid = ?", taskGID, gid)
		return err
	}
	p, _ := outbox.BestEffortPayload[outbox.UpdateStory](op)
	return updateReadFields(ctx, tx, "stories", op, map[string]any{"text": p.Text, "html_text": p.HTMLText}, taskGID, gid)
}

// updateReadFields sets the columns of the row (task_gid, gid) of table to the values of
// fields (column → value, its payload key the same) whose key the payload of op holds,
// with a value that reads (outbox.ReadsField): one that does not read is left as it is,
// not cleared.
func updateReadFields(ctx context.Context, tx *sql.Tx, table string, op Op, fields map[string]any, taskGID, gid string) error {
	var sets []string
	var args []any
	for _, k := range slices.Sorted(maps.Keys(fields)) {
		if outbox.ReadsField(op, k) {
			sets = append(sets, k+" = ?")
			args = append(args, fields[k])
		}
	}
	if len(sets) == 0 {
		return nil
	}
	_, err := tx.ExecContext(ctx, "UPDATE "+table+" SET "+strings.Join(sets, ", ")+" WHERE task_gid = ? AND gid = ?", append(args, taskGID, gid)...)
	return err
}

// reapplyAttachmentDeletes removes again a task's attachments whose delete is queued.
func reapplyAttachmentDeletes(ctx context.Context, tx *sql.Tx, taskGID string) error {
	deleted, err := resolvedRefs(ctx, tx, resultPrefixAttachment, "kind = ? AND "+stateSQL("state", outbox.Reapplied), OpDeleteAttachment)
	if err != nil {
		return err
	}
	for gid := range deleted {
		if _, err := tx.ExecContext(ctx, "DELETE FROM attachments WHERE parent_gid = ? AND gid = ?", taskGID, gid); err != nil {
			return err
		}
	}
	return nil
}

// resolveResult returns what Asana created for a local gid (recorded under prefix), or
// gid itself.
func resolveResult(ctx context.Context, q queryer, prefix, gid string) (string, error) {
	if !IsLocalGID(gid) {
		return gid, nil
	}
	var real string
	err := q.QueryRowContext(ctx, "SELECT value FROM sync_state WHERE key = ?", prefix+gid).Scan(&real)
	if errors.Is(err, sql.ErrNoRows) {
		return gid, nil
	}
	return real, err
}

// undoStoryOp puts back what a discarded update_story or delete_story changed locally.
func undoStoryOp(ctx context.Context, tx *sql.Tx, op *Op, gid string) error {
	gid, err := resolveResult(ctx, tx, resultPrefixStory, gid)
	if err != nil {
		return err
	}
	str := func(k string) string { v, _ := op.Base[k].(string); return v }
	if op.Kind == OpUpdateStory {
		if _, ok := op.Base["text"]; !ok {
			return nil
		}
		_, err := tx.ExecContext(ctx, "UPDATE stories SET text = ?, html_text = ? WHERE gid = ?", str("text"), str("html_text"), gid)
		return err
	}
	if str("task") == "" {
		return nil
	}
	_, err = tx.ExecContext(ctx, `INSERT OR IGNORE INTO stories
		(gid, task_gid, type, resource_subtype, text, html_text, created_by_gid, created_by_name, created_at, reactions)
		SELECT ?, ?, ?, ?, ?, ?, ?, ?, ?, ? WHERE EXISTS (SELECT 1 FROM tasks WHERE gid = ?)`,
		gid, str("task"), str("type"), str("resource_subtype"), str("text"), str("html_text"), str("created_by_gid"),
		str("created_by_name"), str("created_at"), str("reactions"), str("task"))
	return err
}

// undoAttachmentDelete puts back an attachment whose delete is discarded.
func undoAttachmentDelete(ctx context.Context, tx *sql.Tx, op *Op, p outbox.DeleteAttachment) error {
	gid, err := resolveResult(ctx, tx, resultPrefixAttachment, p.Attachment)
	if err != nil {
		return err
	}
	parent, _ := op.Base["parent_gid"].(string)
	if parent == "" {
		return nil
	}
	args := []any{gid}
	for _, c := range attachmentColumns {
		v := op.Base[c]
		if c == "size" {
			f, _ := v.(float64) // JSON numbers
			v = int64(f)
		} else if _, ok := v.(string); !ok {
			v = ""
		}
		args = append(args, v)
	}
	args = append(args, parent)
	_, err = tx.ExecContext(ctx, `INSERT OR IGNORE INTO attachments(gid, `+strings.Join(attachmentColumns, ", ")+`)
		SELECT ?, ?, ?, ?, ?, ?, ?, ?, ?, ? WHERE EXISTS (SELECT 1 FROM tasks WHERE gid = ?)`, args...)
	return err
}

// dropChangesOf removes the queued changes (kinds) to a comment or attachment whose create
// is discarded: there is nothing left in Asana for them to change.
func dropChangesOf(ctx context.Context, tx *sql.Tx, gid string, kinds ...Kind) error {
	if gid == "" {
		return nil
	}
	for _, k := range kinds {
		ops, err := opsWhere(ctx, tx, refIs(gid), "kind = ? AND "+stateSQL("state", outbox.NotSending), k)
		if err != nil {
			return err
		}
		if _, err := deleteOps(ctx, tx, ops); err != nil {
			return err
		}
	}
	return nil
}

// LocalResult returns, for a comment, attachment or time entry with a local gid, what Asana created for
// it (kind readmodel.ResultStory, ResultAttachment or ResultTimeEntry) and whether its create is still in the
// outbox (waiting: a change to it waits for that). real is "" if none is recorded.
func (s *Store) LocalResult(ctx context.Context, kind readmodel.ResultKind, gid string) (real string, waiting bool, err error) {
	prefix, err := resultPrefix(kind)
	if err != nil {
		return "", false, err
	}
	if !IsLocalGID(gid) {
		return gid, false, nil
	}
	if err := s.db.QueryRowContext(ctx, "SELECT COALESCE((SELECT value FROM sync_state WHERE key = ?), '')", prefix+gid).Scan(&real); err != nil {
		return "", false, err
	}
	if real != "" {
		return real, false, nil
	}
	opKind := OpAddComment
	switch kind {
	case readmodel.ResultAttachment:
		opKind = OpUploadAttachment
	case readmodel.ResultTimeEntry:
		opKind = OpAddTimeEntry
	}
	waiting, err = anyOpWhere(ctx, s.db, refIs(gid), "kind = ?", opKind)
	return "", waiting, err
}

// ApplyStory records the comment Asana returned after an edit (its text as Asana keeps it).
func (s *Store) ApplyStory(ctx context.Context, gid, text, htmlText string) error {
	return s.tx(ctx, func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, "UPDATE stories SET text = ?, html_text = ? WHERE gid = ?", text, htmlText, gid); err != nil {
			return err
		}
		var task string
		err := tx.QueryRowContext(ctx, "SELECT task_gid FROM stories WHERE gid = ?", gid).Scan(&task)
		if errors.Is(err, sql.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		return reapplyStoryOps(ctx, tx, task) // a later edit queued meanwhile
	})
}

// reactionsJSON is the reactions column for a story's reaction_summary ("" for none).
func reactionsJSON(rs []model.Reaction) string {
	if len(rs) == 0 {
		return ""
	}
	b, err := json.Marshal(rs)
	if err != nil {
		return ""
	}
	return string(b)
}
