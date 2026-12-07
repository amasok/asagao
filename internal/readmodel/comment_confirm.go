package readmodel

import "github.com/amasok/asagao/internal/i18n"

// A comment written with a confirm token (Issue #191): the store compares, in the write's
// transaction, the comment (an edit or a delete) or the task's comments (an add) with what
// they were when the token was made, and writes nothing when they changed.

// ErrCommentChanged refuses a comment write with a confirm token when the comment, or the
// task's comments of the user, are no longer what they were: nothing is written.
var ErrCommentChanged = i18n.Errorf(tCommentChanged)

// CommentExpect is what a comment must still be for a write with a confirm token: its
// text and html_text (an Asana comment), or its Markdown in Text (a local-only one).
// Token is the confirm token the write uses up (Issue #194; "" for none): a token used once
// is refused, and so is any while the comment used another number of tokens than Used.
type CommentExpect struct {
	Text, HTMLText string
	Token          string
	Used           int
}

// CommentsMine is how many comments of a task are the user's (by the logged-in user, or by
// who writes for a local-only task), and the gid of the last one ("" for none). An add with
// a confirm token is written only while they are still these, so that one token adds once.
// Token is the confirm token the add uses up (Issue #194; "" for none, and not compared
// with what the cache has): a token used once is refused, even when the comment it added
// was deleted since; and so is any while the task used another number of tokens than Used.
type CommentsMine struct {
	Count int
	Last  string
	Token string
	Used  int
}

// Same reports whether m and o are the same comments (Count and Last; Token and Used are
// not of them).
func (m CommentsMine) Same(o CommentsMine) bool {
	return m.Count == o.Count && m.Last == o.Last
}

// CommentTarget is the task a comment is on, as a comment's dry run shows it.
type CommentTarget struct {
	TaskGID  string
	TaskName string
	Projects []string
	Mine     CommentsMine
}

// CommentState is one of the user's comments as it is now.
type CommentState struct {
	GID, TaskGID   string
	Text, HTMLText string
}
