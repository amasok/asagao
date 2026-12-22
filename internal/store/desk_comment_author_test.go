package store

import (
	"context"
	"errors"
	"path/filepath"
	"testing"

	"github.com/amasok/asagao/internal/domain/desk"
	"github.com/amasok/asagao/internal/readmodel"
)

// Issue #324: a local-only task's comment is changed only by who wrote it, and deleted by
// them and the user in the TUI; the activity rows of a comment name it (comment_gid).

const (
	writerA = "mcp:a"
	writerB = "mcp:b"
)

// taskComment makes a local-only task with a comment by by.
func taskComment(t *testing.T, s *Store, by string) (task, comment string) {
	t.Helper()
	task, err := s.DeskCreateTask(context.Background(), desk.NewTask{Name: "手順"}, desk.ByTUI, testNow)
	must(t, err)
	comment, err = s.DeskAddComment(context.Background(), task, "元の文", by, testNow)
	must(t, err)
	return task, comment
}

// wantNotAuthor checks that err refuses by who wrote it, in the words of a task's comment.
func wantNotAuthor(t *testing.T, what string, err error, author string, edit bool) {
	t.Helper()
	var na *readmodel.NotAuthorError
	if !errors.Is(err, desk.ErrNotAuthor) || !errors.As(err, &na) {
		t.Errorf("%s: %v, want NotAuthorError", what, err)
		return
	}
	if na.Author != author || na.Edit != edit || na.Thread {
		t.Errorf("%s: %+v", what, na)
	}
}

func TestDeskTaskCommentRights(t *testing.T) {
	ctx := context.Background()
	s := openDeskStore(t)
	_, a := taskComment(t, s, writerA)
	_, u := taskComment(t, s, desk.ByTUI)
	before := deskDump(t, s)

	expect := &readmodel.CommentExpect{Text: "元の文", Token: "tok"}
	keep := func(readmodel.DeskRows) error { t.Error("a refused delete was kept"); return nil }
	for _, by := range []string{writerB, desk.ByCLIAgent, desk.ByCLI, desk.ByTUI} {
		wantNotAuthor(t, "edit by "+by, s.DeskEditComment(ctx, a, "x", by, testNow), writerA, true)
		wantNotAuthor(t, "edit with a token by "+by, s.DeskEditCommentExpect(ctx, a, "x", by, expect, testNow), writerA, true)
		_, err := s.DeskCommentRecord(ctx, a, by, true, testNow)
		wantNotAuthor(t, "dry run of an edit by "+by, err, writerA, true)
	}
	for _, c := range []struct{ gid, author, by string }{
		{a, writerA, writerB}, {a, writerA, desk.ByCLI}, {a, writerA, desk.ByCLIAgent},
		{u, desk.ByTUI, writerB}, {u, desk.ByTUI, desk.ByCLI}, {u, desk.ByTUI, desk.ByCLIAgent},
	} {
		_, err := s.DeskDeleteComment(ctx, c.gid, c.by, testNow, keep)
		wantNotAuthor(t, "delete by "+c.by, err, c.author, false)
		_, err = s.DeskDeleteCommentExpect(ctx, c.gid, c.by, expect, testNow, keep)
		wantNotAuthor(t, "delete with a token by "+c.by, err, c.author, false)
		_, err = s.DeskCommentRecord(ctx, c.gid, c.by, false, testNow)
		wantNotAuthor(t, "dry run of a delete by "+c.by, err, c.author, false)
	}
	if after := deskDump(t, s); after != before {
		t.Errorf("a refused write changed something:\n%s\nwas\n%s", after, before)
	}

	must(t, s.DeskEditComment(ctx, a, "直した", writerA, testNow))
	if _, err := s.DeskCommentRecord(ctx, a, desk.ByTUI, false, testNow); err != nil {
		t.Errorf("dry run of a delete in the TUI: %v", err)
	}
	if _, err := s.DeskDeleteComment(ctx, a, desk.ByTUI, testNow, nil); err != nil {
		t.Errorf("delete in the TUI: %v", err)
	}
	_, a2 := taskComment(t, s, writerA)
	if _, err := s.DeskDeleteComment(ctx, a2, writerA, testNow, nil); err != nil {
		t.Errorf("delete by its writer: %v", err)
	}
}

// What else refuses the write (its task sent, being sent or gone) is said first, as before.
func TestDeskTaskCommentRightsComeLast(t *testing.T) {
	ctx := context.Background()
	s := openDeskStore(t)
	sent, cSent := taskComment(t, s, writerA)
	sending, cSending := taskComment(t, s, writerA)
	setSent(t, s, sent, "done", "1209", "")
	setSent(t, s, sending, sendSending, "local:1", deskTime(testNow))
	gone, cGone := taskComment(t, s, writerA)
	_, err := s.db.ExecContext(ctx, "DELETE FROM desk_tasks WHERE gid = ?", gone)
	must(t, err)
	for _, edit := range []bool{true, false} {
		for name, c := range map[string]string{"sent": cSent, "sending": cSending, "gone": cGone} {
			_, own := s.DeskCommentRecord(ctx, c, writerA, edit, testNow)
			_, other := s.DeskCommentRecord(ctx, c, writerB, edit, testNow)
			if own == nil || other == nil || own.Error() != other.Error() || errors.Is(other, desk.ErrNotAuthor) {
				t.Errorf("%s, edit %v: its writer %v, another %v", name, edit, own, other)
			}
		}
	}
}

// A comment without a writer: nobody changes it, the TUI deletes it.
func TestDeskTaskCommentWithoutWriter(t *testing.T) {
	ctx := context.Background()
	s := openDeskStore(t)
	_, c := taskComment(t, s, writerA)
	_, err := s.db.ExecContext(ctx, "UPDATE desk_comments SET created_by = '' WHERE gid = ?", c)
	must(t, err)
	for _, by := range []string{writerA, desk.ByTUI, desk.ByCLI} {
		wantNotAuthor(t, "edit by "+by, s.DeskEditComment(ctx, c, "x", by, testNow), "", true)
	}
	_, err = s.DeskDeleteComment(ctx, c, writerA, testNow, nil)
	wantNotAuthor(t, "delete by "+writerA, err, "", false)
	_, err = s.DeskDeleteComment(ctx, c, desk.ByTUI, testNow, nil)
	must(t, err)
}

// The writer stays through a delete and a restore, a send that leaves the comment in the
// memo and one that comes back; asagao's own work and the delete of a task or a project
// never ask who wrote the comments (design.md 5 章).
func TestDeskTaskCommentKeepsItsWriter(t *testing.T) {
	ctx := context.Background()
	s := newTestStore(t)
	checkWriter := func(what, c string) {
		t.Helper()
		wantNotAuthor(t, what, s.DeskEditComment(ctx, c, "x", desk.ByTUI, testNow), writerA, true)
		if err := s.DeskEditComment(ctx, c, "また直した", writerA, testNow); err != nil {
			t.Errorf("%s: edit by its writer: %v", what, err)
		}
	}

	_, c := taskComment(t, s, writerA)
	rows, err := s.DeskDeleteComment(ctx, c, desk.ByTUI, testNow, nil)
	must(t, err)
	_, err = s.DeskRestore(ctx, rows, desk.ByTUI, testNow)
	must(t, err)
	checkWriter("restored by the TUI", c)

	// a task deleted by someone else, with it, and put back
	task, c := taskComment(t, s, writerA)
	rows, err = s.DeskDeleteTask(ctx, task, writerB, testNow, nil)
	must(t, err)
	if len(rows.Comments) != 1 {
		t.Fatalf("deleted %+v", rows)
	}
	_, err = s.DeskRestore(ctx, rows, writerB, testNow)
	must(t, err)
	checkWriter("its task restored", c)

	// sent by the TUI without the comment: it goes to the memo
	_, err = s.DeskSendTask(ctx, sendInput(task), desk.ByTUI, testNow)
	must(t, err)
	if err := s.DeskEditComment(ctx, c, "x", writerA, testNow); err == nil {
		t.Error("a comment changed while its task is being sent")
	}
	ops, err := s.ListOps(ctx)
	must(t, err)
	rec, err := s.DeskTaskRecord(ctx, task)
	must(t, err)
	must(t, s.CompleteCreate(ctx, ops[len(ops)-1].ID, rec.SentTo, "777", nil))
	memo, err := s.DeskMemoTask(ctx, task)
	must(t, err)
	if d, err := s.DeskTask(ctx, memo); err != nil || len(d.Stories) != 1 || d.Stories[0].GID != c {
		t.Fatalf("memo %+v %v", d.Stories, err)
	}
	checkWriter("in the memo", c)

	// a project deleted by another, with the comments in it
	p, err := s.DeskCreateProject(ctx, desk.NewProject{Name: "p"}, desk.ByTUI, testNow)
	must(t, err)
	in, err := s.DeskCreateTask(ctx, desk.NewTask{ProjectGID: p, Name: "x"}, desk.ByTUI, testNow)
	must(t, err)
	_, err = s.DeskAddComment(ctx, in, "a", writerA, testNow)
	must(t, err)
	if rows, err := s.DeskDeleteProject(ctx, p, writerB, testNow, nil); err != nil || len(rows.Comments) != 1 {
		t.Errorf("delete of a project: %+v %v", rows.Comments, err)
	}
}

// Every row of a comment names it, a thread's and a task's; the others name none.
func TestDeskActivityCommentGID(t *testing.T) {
	ctx := context.Background()
	s := anchoredStore(t)
	newest := func() readmodel.DeskActivity {
		t.Helper()
		acts, err := s.DeskActivity(ctx, 0, 1)
		must(t, err)
		return acts[0]
	}
	check := func(action desk.Action, target, comment string) {
		t.Helper()
		if a := newest(); a.Action != string(action) || a.TargetGID != target || a.CommentGID != comment {
			t.Errorf("row %+v, want %s of %s on %s", a, action, comment, target)
		}
	}
	task, err := s.DeskCreateTask(ctx, desk.NewTask{Name: "手順"}, desk.ByTUI, testNow)
	must(t, err)
	check(desk.ActionCreateTask, task, "")
	for _, on := range []string{task, anchorGID} {
		c, err := s.DeskAddComment(ctx, on, "一", writerA, testNow)
		must(t, err)
		check(desk.ActionAddComment, on, c)
		must(t, s.DeskEditComment(ctx, c, "二", writerA, testNow))
		check(desk.ActionEditComment, on, c)
		rows, err := s.DeskDeleteComment(ctx, c, writerA, testNow, nil)
		must(t, err)
		check(desk.ActionDeleteComment, on, c)
		_, err = s.DeskRestore(ctx, rows, desk.ByTUI, testNow)
		must(t, err)
		if a := newest(); a.Action != string(desk.ActionRestore) || a.CommentGID != "" {
			t.Errorf("restore row %+v", a)
		}
	}
	for _, auto := range []bool{false, true} {
		c, err := s.DeskAddComment(ctx, anchorGID, "送る", writerA, testNow)
		must(t, err)
		sent, err := s.DeskSendComment(ctx, readmodel.DeskCommentSend{GID: c, Text: "x", HTML: "<body>x</body>", Me: "me", Auto: auto}, writerA, testNow)
		must(t, err)
		action := desk.ActionSendComment
		if auto {
			action = desk.ActionSendCommentAuto
		}
		check(action, anchorGID, c) // (the local comment, not the story)
		if sent.StoryGID == c {
			t.Errorf("sent %+v", sent)
		}
	}
	page, err := s.DeskActivityAfter(ctx, 0, 0)
	must(t, err)
	if last := page.Rows[len(page.Rows)-1]; last.CommentGID == "" {
		t.Errorf("DeskActivityAfter's last row has no comment: %+v", last)
	}
}

// A store of migration 46 reads its rows without a comment after 47.
func TestMigrate47ActivityCommentGID(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "store.db")
	s := openNew(t, path)
	rollbackTo(t, s.db, 46)
	_, err := s.db.Exec(`INSERT INTO desk_activity(at, by, action, target_gid, name) VALUES('x', 'tui', 'add_comment', 't1', '')`)
	must(t, err)
	must(t, s.Close())
	s, err = Open(ctx, path)
	must(t, err)
	defer s.Close()
	acts, err := s.DeskActivity(ctx, 0, 0)
	must(t, err)
	if len(acts) != 1 || acts[0].CommentGID != "" || acts[0].TargetGID != "t1" {
		t.Fatalf("activity = %+v", acts)
	}
}
