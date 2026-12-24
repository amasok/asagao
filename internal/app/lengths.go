package app

import (
	"context"

	"github.com/amasok/asagao/internal/domain/desk"
	"github.com/amasok/asagao/internal/readmodel"
)

// The lengths of what is written to Asana one at a time (Issue #383): the limits of the
// local-only data, of write_batch and of the approval screen (desk.MaxNameLen,
// desk.MaxTextLen), counted as they count, in the characters of the Markdown as written.
// The names are checked by the store too (CreateTaskLocal, UpdateTaskLocal,
// DuplicateTaskLocal); the texts only here, where the Markdown is: what Asana gets for it
// can be shorter by far (a link's text without its URL).

// checkCreateLens reports a task to create in Asana whose name or notes are too long.
func checkCreateLens(in CreateTaskInput) error {
	if err := desk.CheckNameLen(in.Name); err != nil {
		return err
	}
	return desk.CheckNotesLen(in.Notes)
}

// taskTextStore is what checkUpdateLens reads (*store.Store has it; without it, a text over
// the limit is refused as a new one).
type taskTextStore interface {
	GetTask(ctx context.Context, gid string) (*readmodel.TaskDetail, error)
}

// checkUpdateLens reports a new name or notes too long for the Asana task gid ("": not
// known, they are taken as changed). What the task has already, longer in Asana, is not
// refused when it is given again.
func (t *Tasks) checkUpdateLens(ctx context.Context, gid string, u TaskUpdate) error {
	var nameErr, notesErr error
	if u.Name != nil {
		nameErr = desk.CheckNameLen(*u.Name)
	}
	if u.Notes != nil {
		notesErr = desk.CheckNotesLen(*u.Notes)
	}
	if nameErr == nil && notesErr == nil {
		return nil
	}
	if st, ok := t.Store.(taskTextStore); ok && gid != "" {
		now, err := st.GetTask(ctx, gid)
		if err != nil {
			return err
		}
		if nameErr != nil && *u.Name == now.Name {
			nameErr = nil
		}
		if notesErr != nil && long(now.HTMLNotes, now.Notes) {
			html, plain := t.Text.TaskNotes(*u.Notes)
			if html == now.HTMLNotes || now.HTMLNotes == "" && plain == now.Notes {
				notesErr = nil
			}
		}
	}
	if nameErr != nil {
		return nameErr
	}
	return notesErr
}

// checkFootedLen reports an Asana comment too long with line, the agent's footer ("":
// none), which counts in the length.
func checkFootedLen(md, line string) error {
	if line != "" {
		md += "\n\n" + line
	}
	return desk.CheckComment(md)
}

// long reports whether a text of Asana's, as rich text or plain, can be what a Markdown
// over the limit is converted to: only then is the conversion of so long a text worth it.
func long(html, plain string) bool {
	return len(html) > desk.MaxTextLen || len(plain) > desk.MaxTextLen
}

// sameComment reports whether md is what the user's comment storyGID has already: longer
// in Asana, it is not refused when it is given again.
func (c *Comments) sameComment(ctx context.Context, storyGID, md, line string) bool {
	st, err := c.confirmStore()
	if err != nil {
		return false
	}
	now, err := st.OwnComment(ctx, storyGID)
	if err != nil || !long(now.HTMLText, now.Text) {
		return false
	}
	html, plain, err := footedComment(c.Text, md, line)
	return err == nil && now.Text == plain && (now.HTMLText == html || now.HTMLText == "")
}
