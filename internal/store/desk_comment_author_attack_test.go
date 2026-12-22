package store

import (
	"context"
	"errors"
	"testing"

	"github.com/amasok/asagao/internal/domain/desk"
	"github.com/amasok/asagao/internal/readmodel"
)

// Issue #324, the scenes of design.md 9 章 the first tests leave out.

// A comment that went with its task's send and came back (the create dropped from the
// outbox) is still its writer's: not the sender's, though the TUI sent it.
func TestAttackCommentBackFromFailedSendKeepsWriter(t *testing.T) {
	ctx := context.Background()
	s := newTestStore(t)
	task, c := taskComment(t, s, writerA)
	in := sendInput(task)
	in.IncludeComments = true
	res, err := s.DeskSendTask(ctx, in, desk.ByTUI, testNow)
	must(t, err)
	if len(res.KeptLocal) != 0 {
		t.Fatalf("the comment did not go with the task: %+v", res)
	}
	if err := s.DeskEditComment(ctx, c, "x", writerA, testNow); err == nil || errors.Is(err, desk.ErrNotAuthor) {
		t.Errorf("edit while being sent: %v", err)
	}
	ops, err := s.ListOps(ctx)
	must(t, err)
	must(t, s.DiscardOp(ctx, ops[0].ID))

	for _, by := range []string{desk.ByTUI, writerB} {
		wantNotAuthor(t, "edit by "+by, s.DeskEditComment(ctx, c, "x", by, testNow), writerA, true)
	}
	_, err = s.DeskDeleteComment(ctx, c, writerB, testNow, nil)
	wantNotAuthor(t, "delete by "+writerB, err, writerA, false)
	must(t, s.DeskEditComment(ctx, c, "また直した", writerA, testNow))
}

// The task is made in Asana but its comment is not: it comes back to the memo task, still
// its writer's.
func TestAttackCommentBackToMemoKeepsWriter(t *testing.T) {
	ctx := context.Background()
	s := newTestStore(t)
	task, c := taskComment(t, s, writerA)
	in := sendInput(task)
	in.IncludeComments = true
	res, err := s.DeskSendTask(ctx, in, desk.ByTUI, testNow)
	must(t, err)
	ops, err := s.ListOps(ctx)
	must(t, err)
	must(t, s.CompleteCreate(ctx, ops[0].ID, res.TaskGID, "777", nil))
	ops, err = s.ListOps(ctx)
	must(t, err)
	if len(ops) != 1 {
		t.Fatalf("queued %+v", ops)
	}
	must(t, s.DiscardOp(ctx, ops[0].ID))

	memo, err := s.DeskMemoTask(ctx, task)
	must(t, err)
	if d, err := s.DeskTask(ctx, memo); err != nil || len(d.Stories) != 1 || d.Stories[0].GID != c {
		t.Fatalf("memo %+v %v", d.Stories, err)
	}
	wantNotAuthor(t, "edit by the sender", s.DeskEditComment(ctx, c, "x", desk.ByTUI, testNow), writerA, true)
	must(t, s.DeskEditComment(ctx, c, "また直した", writerA, testNow))
}

// A refused write uses no confirm token up: the writer's same token still writes, once.
func TestAttackRefusalSpendsNoCommentToken(t *testing.T) {
	ctx := context.Background()
	s := openDeskStore(t)
	_, c := taskComment(t, s, writerA)
	expect := &readmodel.CommentExpect{Text: "元の文", Token: "shared-token"}
	wantNotAuthor(t, "edit by another", s.DeskEditCommentExpect(ctx, c, "x", writerB, expect, testNow), writerA, true)
	_, err := s.DeskDeleteCommentExpect(ctx, c, writerB, expect, testNow, nil)
	wantNotAuthor(t, "delete by another", err, writerA, false)
	if n, err := s.CommentConfirmsUsed(ctx, c); err != nil || n != 0 {
		t.Errorf("tokens used after refusals: %d %v", n, err)
	}
	must(t, s.DeskEditCommentExpect(ctx, c, "元の文", writerA, expect, testNow))
	if err := s.DeskEditCommentExpect(ctx, c, "二度目", writerA, expect, testNow); !errors.Is(err, readmodel.ErrCommentChanged) {
		t.Errorf("the token used twice: %v", err)
	}
}

// A comment copied from Asana is the copier's, whatever the Asana writer is called: a
// writer named like another actor gets no right by it.
func TestAttackCopiedCommentIsTheCopiers(t *testing.T) {
	ctx := context.Background()
	s := anchoredStore(t)
	_, err := s.db.ExecContext(ctx, `INSERT INTO stories(gid, task_gid, type, text, created_by_name, created_at)
		VALUES('s1', ?, 'comment', 'Asana の文', ?, '2026-12-01T00:00:00Z')`, anchorGID, writerB)
	must(t, err)
	out, err := s.DeskCopyTask(ctx, readmodel.DeskCopy{TaskGID: anchorGID, IncludeComments: true}, writerA, testNow)
	must(t, err)
	d, err := s.DeskTask(ctx, out.TaskGID)
	must(t, err)
	if len(d.Stories) != 1 {
		t.Fatalf("copied %+v", d.Stories)
	}
	c := d.Stories[0].GID
	for _, by := range []string{writerB, desk.ByTUI} {
		wantNotAuthor(t, "edit by "+by, s.DeskEditComment(ctx, c, "x", by, testNow), writerA, true)
	}
	_, err = s.DeskDeleteComment(ctx, c, writerB, testNow, nil)
	wantNotAuthor(t, "delete by the Asana writer's name", err, writerA, false)
	must(t, s.DeskEditComment(ctx, c, "直した", writerA, testNow))
}

// The writer edits on one connection while the TUI deletes on another and a third actor
// tries both: whatever the order, the other is never let through, and what the delete
// keeps is what the comment last was.
func TestAttackCommentEditRacesDelete(t *testing.T) {
	ctx := context.Background()
	a := openDeskStore(t)
	b, err := Open(ctx, a.Path())
	must(t, err)
	t.Cleanup(func() { b.Close() })
	for i := range 20 {
		_, c := taskComment(t, a, writerA)
		var kept readmodel.DeskRows
		var edited, deleted, otherEdit, otherDelete error
		done := make(chan struct{}, 4)
		go func() { edited = a.DeskEditComment(ctx, c, "直した", writerA, testNow); done <- struct{}{} }()
		go func() {
			kept, deleted = b.DeskDeleteComment(ctx, c, desk.ByTUI, testNow, nil)
			done <- struct{}{}
		}()
		go func() { otherEdit = b.DeskEditComment(ctx, c, "乗っ取り", writerB, testNow); done <- struct{}{} }()
		go func() {
			_, otherDelete = a.DeskDeleteComment(ctx, c, writerB, testNow, nil)
			done <- struct{}{}
		}()
		for range 4 {
			<-done
		}
		if deleted != nil {
			t.Fatalf("%d: delete: %v", i, deleted)
		}
		if edited != nil && !errors.Is(edited, ErrNotFound) {
			t.Fatalf("%d: edit: %v", i, edited)
		}
		for what, err := range map[string]error{"edit": otherEdit, "delete": otherDelete} {
			if !errors.Is(err, desk.ErrNotAuthor) && !errors.Is(err, ErrNotFound) {
				t.Fatalf("%d: another's %s: %v", i, what, err)
			}
		}
		want := "元の文"
		if edited == nil {
			want = "直した"
		}
		if len(kept.Comments) != 1 || kept.Comments[0].TextMD != want || kept.Comments[0].CreatedBy != writerA {
			t.Fatalf("%d: kept %+v, edit %v", i, kept.Comments, edited)
		}
	}
}
