package store

import (
	"context"
	"errors"
	"testing"

	"github.com/amasok/asagao/internal/asana"
	"github.com/amasok/asagao/internal/domain/desk"
	"github.com/amasok/asagao/internal/readmodel"
)

// Issue #194: a confirm token is recorded with the write it allows, and refused once
// recorded, even when what the write compares has come back to what it was.
func TestCommentConfirmTokenUsedOnce(t *testing.T) {
	ctx := context.Background()
	s := newTestStore(t)
	must(t, s.SetMeGID(ctx, "me"))
	must(t, s.UpsertTasks(ctx, []asana.Task{{GID: "t1", Name: "タスク"}}))
	me := UserRef{GID: "me", Name: "Me"}

	mine := readmodel.CommentsMine{Token: "tok-add"}
	c, err := s.AddRichCommentLocalExpect(ctx, "t1", "x", "", me, &mine, testNow)
	must(t, err)
	must(t, s.DeleteCommentLocal(ctx, c, testNow))
	if _, err := s.AddRichCommentLocalExpect(ctx, "t1", "x", "", me, &mine, testNow); !errors.Is(err, readmodel.ErrCommentChanged) {
		t.Errorf("add with a used token: %v", err)
	}
	// another token made before the first was used (Used 0) is refused too
	mine.Token = "tok-add-2"
	if _, err := s.AddRichCommentLocalExpect(ctx, "t1", "x", "", me, &mine, testNow); !errors.Is(err, readmodel.ErrCommentChanged) {
		t.Errorf("add with a token older than a use: %v", err)
	}
	// a refused write records nothing: a token made after the use (Used 1) goes through once
	if n, err := s.CommentConfirmsUsed(ctx, "t1"); err != nil || n != 1 {
		t.Fatalf("t1 used %d, %v; want 1", n, err)
	}
	mine.Used = 1
	c, err = s.AddRichCommentLocalExpect(ctx, "t1", "x", "", me, &mine, testNow)
	must(t, err)

	ex := readmodel.CommentExpect{Text: "x", Token: "tok-edit"}
	must(t, s.EditCommentLocalExpect(ctx, c, "y", "", &ex, testNow))
	must(t, s.EditCommentLocal(ctx, c, "x", "", testNow))
	if err := s.EditCommentLocalExpect(ctx, c, "y", "", &ex, testNow); !errors.Is(err, readmodel.ErrCommentChanged) {
		t.Errorf("edit with a used token: %v", err)
	}
	ex.Token = "tok-edit" // the same token for a delete: used
	if err := s.DeleteCommentLocalExpect(ctx, c, &ex, testNow); !errors.Is(err, readmodel.ErrCommentChanged) {
		t.Errorf("delete with a used token: %v", err)
	}
	ex.Token = "tok-del" // made after the edit's use: Used 1
	if err := s.DeleteCommentLocalExpect(ctx, c, &ex, testNow); !errors.Is(err, readmodel.ErrCommentChanged) {
		t.Errorf("delete with Used 0 after a use: %v", err)
	}
	ex.Used = 1
	must(t, s.DeleteCommentLocalExpect(ctx, c, &ex, testNow))

	// the desk
	const by = "mcp:claude-code"
	proj, err := s.DeskCreateProject(ctx, desk.NewProject{Name: "調べもの"}, by, testNow)
	must(t, err)
	task, err := s.DeskCreateTask(ctx, desk.NewTask{Name: "手元", ProjectGID: proj}, by, testNow)
	must(t, err)
	dm := readmodel.CommentsMine{Token: "tok-desk-add"}
	dc, err := s.DeskAddCommentExpect(ctx, task, "一", by, &dm, testNow)
	must(t, err)
	_, err = s.DeskDeleteComment(ctx, dc, by, testNow, nil)
	must(t, err)
	if _, err := s.DeskAddCommentExpect(ctx, task, "一", by, &dm, testNow); !errors.Is(err, readmodel.ErrCommentChanged) {
		t.Errorf("desk add with a used token: %v", err)
	}
	dc, err = s.DeskAddComment(ctx, task, "一", by, testNow)
	must(t, err)
	dex := readmodel.CommentExpect{Text: "一", Token: "tok-desk-edit"}
	must(t, s.DeskEditCommentExpect(ctx, dc, "二", by, &dex, testNow))
	must(t, s.DeskEditComment(ctx, dc, "一", by, testNow))
	if err := s.DeskEditCommentExpect(ctx, dc, "二", by, &dex, testNow); !errors.Is(err, readmodel.ErrCommentChanged) {
		t.Errorf("desk edit with a used token: %v", err)
	}
	if _, err := s.DeskDeleteCommentExpect(ctx, dc, by, &dex, testNow, nil); !errors.Is(err, readmodel.ErrCommentChanged) {
		t.Errorf("desk delete with a used token: %v", err)
	}
	var n int
	must(t, s.db.QueryRowContext(ctx, "SELECT count(*) FROM comment_confirms_used").Scan(&n))
	if n != 6 { // tok-add, tok-add-2, tok-edit, tok-del, tok-desk-add, tok-desk-edit
		t.Errorf("%d tokens recorded, want 6", n)
	}
}

// The desk's dry run of an edit or delete (DeskCommentRecord) checks the comment as the
// write does, and writes nothing.
func TestDeskCommentRecordChecksAsTheWrite(t *testing.T) {
	ctx := context.Background()
	s := newTestStore(t)
	must(t, s.UpsertTasks(ctx, []asana.Task{{GID: "t1", Name: "タスク"}}))
	c, err := s.DeskAddComment(ctx, "t1", "ほかの人", "mcp:other", testNow)
	must(t, err)
	var rev0 int
	must(t, s.db.QueryRowContext(ctx, "SELECT count(*) FROM desk_activity").Scan(&rev0))
	for _, edit := range []bool{true, false} {
		if _, err := s.DeskCommentRecord(ctx, c, "mcp:claude-code", edit, testNow); !errors.Is(err, desk.ErrNotAuthor) {
			t.Errorf("edit %v by another: %v", edit, err)
		}
	}
	if rec, err := s.DeskCommentRecord(ctx, c, "mcp:other", true, testNow); err != nil || rec.TextMD != "ほかの人" {
		t.Errorf("by its author: %+v, %v", rec, err)
	}
	if _, err := s.DeskCommentRecord(ctx, c, desk.ByTUI, false, testNow); err != nil {
		t.Errorf("delete in the TUI: %v", err)
	}
	var rev1 int
	must(t, s.db.QueryRowContext(ctx, "SELECT count(*) FROM desk_activity").Scan(&rev1))
	if rev1 != rev0 {
		t.Errorf("the checks logged %d activities", rev1-rev0)
	}
}
