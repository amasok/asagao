package app

import (
	"context"

	"github.com/amasok/asagao/internal/domain/desk"
	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/readmodel"
)

// What hangs on an Asana task on this computer (Issue #151, design 5 章): its local-only
// subtasks and its thread. They are read from the desk only; Asana is never asked.

// ThreadShown is how many of the newest comments of a thread get_task and `task show`
// show (get_local_thread and `local thread` read the rest).
const ThreadShown = 10

// Anchored returns what hangs on Asana task g (the newest `newest` comments of its thread;
// all for newest <= 0). Nothing (an empty DeskAnchored) for a gid that is not an Asana
// task's, or without the desk.
func (q Query) Anchored(ctx context.Context, g string, newest int) (readmodel.DeskAnchored, error) {
	empty := readmodel.DeskAnchored{TaskGID: g, Subtasks: []readmodel.TaskSummary{}, Comments: []readmodel.DeskCommentRow{}}
	if q.Desk == nil || !desk.IsAnchor(g) {
		return empty, nil
	}
	return q.Desk.DeskAnchored(ctx, g, newest)
}

// CommentsMine is how many comments by wrote in the conversation of Asana task g, and the
// last one's gid (none for a gid that is not an Asana task's, or without the desk): what
// Desk.AddCommentExpect compares.
func (q Query) CommentsMine(ctx context.Context, g, by string) (readmodel.CommentsMine, error) {
	if q.Desk == nil || !desk.IsAnchor(g) {
		return readmodel.CommentsMine{}, nil
	}
	return q.Desk.DeskCommentsMine(ctx, g, by)
}

// CommentAfter is the text of the newest comment by wrote in the conversation of Asana
// task g, when it is newer than by's comment last ("" for none). ok is false when there is
// none newer, and when last is gone.
func (q Query) CommentAfter(ctx context.Context, g, by, last string) (text string, ok bool, err error) {
	if q.Desk == nil || !desk.IsAnchor(g) {
		return "", false, nil
	}
	return q.Desk.DeskCommentAfter(ctx, g, by, last)
}

// AnchorSummaries returns what hangs on each Asana task in brief, the newest change
// first (none without the desk): the TUI's list rows, ⌂ 進み具合 and ⌂ 置き場所が見つからない.
func (q Query) AnchorSummaries(ctx context.Context) ([]readmodel.DeskAnchorSummary, error) {
	if q.Desk == nil {
		return nil, nil
	}
	return q.Desk.DeskAnchorSummaries(ctx)
}

// PlacedAnchors returns the name of the Asana task each local-only task placed on one
// hangs on, and of each such Asana task (gid: name; none without the desk).
func (q Query) PlacedAnchors(ctx context.Context) (map[string]string, error) {
	if q.Desk == nil {
		return nil, nil
	}
	return q.Desk.DeskPlacedAnchors(ctx)
}

// Thread is a part of the thread of Asana task g: the comments from offset on (oldest
// first), at most limit of them and at most desk.ThreadReadMax characters of text in all
// (one comment always), with how many there are and where the next part starts (0: none).
type Thread struct {
	TaskGID  string                     `json:"task_gid"`
	Name     string                     `json:"name"`
	Comments []readmodel.DeskCommentRow `json:"comments"`
	Total    int                        `json:"total"`
	Next     int                        `json:"next_offset,omitempty"`
}

// ThreadLimit is the most comments one read of a thread returns.
const ThreadLimit = 50

// ReadThread reads the thread of Asana task g from offset on, at most limit comments
// (ThreadLimit for limit <= 0 or more).
func (q Query) ReadThread(ctx context.Context, g string, offset, limit int) (Thread, error) {
	if !desk.IsAnchor(g) {
		return Thread{}, i18n.Errorf(tErrThreadNotAnchor, g)
	}
	if q.Desk == nil {
		return Thread{}, errNoDesk
	}
	if limit <= 0 || limit > ThreadLimit {
		limit = ThreadLimit
	}
	if offset < 0 {
		offset = 0
	}
	a, err := q.Desk.DeskAnchored(ctx, g, 1) // for its name
	if err != nil {
		return Thread{}, err
	}
	cs, total, err := q.Desk.DeskThread(ctx, g, offset, limit)
	if err != nil {
		return Thread{}, err
	}
	out := Thread{TaskGID: g, Name: a.Name, Comments: []readmodel.DeskCommentRow{}, Total: total}
	size := 0
	for _, c := range cs {
		n := len([]rune(c.TextMD))
		if len(out.Comments) > 0 && size+n > desk.ThreadReadMax {
			break
		}
		size += n
		out.Comments = append(out.Comments, c)
	}
	if next := offset + len(out.Comments); next < total {
		out.Next = next
	}
	return out, nil
}

// ThreadNote is the note of a comment added to Asana task g (add_comment, `comment add`)
// when g has a thread on this computer: the comment went to Asana, where everyone sees
// it, and the thread is what stays here ("" when g has none). It is a guard against
// writing to Asana what was meant for the thread.
func (q Query) ThreadNote(ctx context.Context, l i18n.Lang, g string) string {
	if q.Desk == nil || !desk.IsAnchor(g) {
		return ""
	}
	_, total, err := q.Desk.DeskThread(ctx, g, 0, 1)
	if err != nil || total == 0 {
		return ""
	}
	return tThreadNote.N(l, total, g, total)
}
