package app_test

import (
	"errors"
	"testing"

	"github.com/amasok/asagao/internal/app"
	"github.com/amasok/asagao/internal/domain/desk"
	"github.com/amasok/asagao/internal/readmodel"
)

// Issue #194: a comment's confirm token writes once, and a desk comment's dry run checks
// what its write checks.

// A comment added with a token, then deleted: the same token does not add it again (the
// user's comments on the task are back to what they were when the token was made), and a
// new dry run gives a new token that adds it once.
func TestCommentConfirmUsedOnceAfterDelete(t *testing.T) {
	e := newDeskEnv(t)
	thread := app.CommentOp{Op: app.CommentOpAdd, GID: e.task(desk.NewTask{Name: "手元", ProjectGID: e.project("調べもの")}), MD: "メモ"}
	for _, op := range []app.CommentOp{{Op: app.CommentOpAdd, GID: "t1", MD: "直しました"}, thread} {
		p, err := e.comments().Plan(e.ctx, op)
		e.must(err)
		r, err := e.comments().Write(e.ctx, op, &p.Confirm)
		e.must(err)
		e.must(e.comments().Delete(e.ctx, r.GID()))
		if _, err := e.comments().Write(e.ctx, op, &p.Confirm); !errors.Is(err, app.ErrCommentConfirm) {
			t.Errorf("%s: the used token again: %v", op.GID, err)
		}
		q, err := e.comments().Plan(e.ctx, op)
		e.must(err)
		if q.Confirm == p.Confirm {
			t.Fatalf("%s: the dry run after the delete gives the used token: it can never be written", op.GID)
		}
		_, err = e.comments().Write(e.ctx, op, &q.Confirm)
		e.must(err)
		if _, err := e.comments().Write(e.ctx, op, &q.Confirm); !errors.Is(err, app.ErrCommentConfirm) {
			t.Errorf("%s: the new token twice: %v", op.GID, err)
		}
	}
	if n := commentCount(t, e, "t1"); n != 1 {
		t.Errorf("%d comments on t1, want 1", n)
	}
}

// A token made before another write with a token on the same target is refused, though
// what it was made from is back (Issue #194).
func TestCommentConfirmStaleAfterAnotherConfirm(t *testing.T) {
	e := newDeskEnv(t)
	op := app.CommentOp{Op: app.CommentOpAdd, GID: "t1", MD: "一"}
	p1, err := e.comments().Plan(e.ctx, op)
	e.must(err)
	other := app.CommentOp{Op: app.CommentOpAdd, GID: "t1", MD: "二"}
	p2, err := e.comments().Plan(e.ctx, other)
	e.must(err)
	r, err := e.comments().Write(e.ctx, other, &p2.Confirm)
	e.must(err)
	e.must(e.comments().Delete(e.ctx, r.GID()))
	if _, err := e.comments().Write(e.ctx, op, &p1.Confirm); !errors.Is(err, app.ErrCommentConfirm) {
		t.Errorf("a token older than another write with a token: %v", err)
	}
}

// An edit with a token, then the comment edited back: the token does not edit it again,
// and a new dry run's token does, once.
func TestCommentConfirmEditUsedOnce(t *testing.T) {
	e := newDeskEnv(t)
	r, err := e.comments().Add(e.ctx, "t1", "最初")
	e.must(err)
	c := r.GID()
	op := app.CommentOp{Op: app.CommentOpEdit, GID: c, MD: "直した"}
	p, err := e.comments().Plan(e.ctx, op)
	e.must(err)
	_, err = e.comments().Write(e.ctx, op, &p.Confirm)
	e.must(err)
	e.must(e.comments().Edit(e.ctx, c, "最初"))
	if _, err := e.comments().Write(e.ctx, op, &p.Confirm); !errors.Is(err, app.ErrCommentConfirm) {
		t.Errorf("the used token again: %v", err)
	}
	q, err := e.comments().Plan(e.ctx, op)
	e.must(err)
	if q.Confirm == p.Confirm {
		t.Fatal("the dry run after the edit back gives the used token")
	}
	_, err = e.comments().Write(e.ctx, op, &q.Confirm)
	e.must(err)
}

// A thread comment someone else wrote, or one sent to Asana: the dry run refuses what the
// edit or delete would refuse.
func TestCommentPlanDeskChecksAuthorAndSent(t *testing.T) {
	e := newDeskEnv(t)
	other, err := e.st.DeskAddComment(e.ctx, "t1", "ほかの人", "mcp:other", e.clock())
	e.must(err)
	for _, op := range []string{app.CommentOpEdit, app.CommentOpDelete} {
		_, err := e.comments().Plan(e.ctx, app.CommentOp{Op: op, GID: other, MD: "書き換え"})
		if !errors.Is(err, desk.ErrNotAuthor) {
			t.Errorf("%s of another's comment planned: %v", op, err)
		}
	}
	sent, err := e.st.DeskAddComment(e.ctx, "t1", "送った", deskBy, e.clock())
	e.must(err)
	e.setSent(sent, sentLink{state: "done", dst: "story9", since: "2026-12-01T00:00:00Z"})
	before := e.activity()
	if _, err := e.comments().Plan(e.ctx, app.CommentOp{Op: app.CommentOpEdit, GID: sent, MD: "書き換え"}); !errors.Is(err, readmodel.ErrDeskSent) {
		t.Errorf("edit of a sent comment planned: %v", err)
	}
	// a sent thread comment may be deleted (the Asana comment stays): planned as written
	if _, err := e.comments().Plan(e.ctx, app.CommentOp{Op: app.CommentOpDelete, GID: sent}); err != nil {
		t.Errorf("delete of a sent comment: %v", err)
	}
	// the checks wrote nothing
	if n := e.count("SELECT count(*) FROM desk_comments WHERE gid IN (?, ?)", other, sent); n != 2 {
		t.Errorf("%d comments left, want 2", n)
	}
	if after := e.activity(); len(after) != len(before) {
		t.Errorf("the dry runs logged activity: %v -> %v", before, after)
	}
}
