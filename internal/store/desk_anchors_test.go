package store

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/amasok/asagao/internal/asana/model"
	"github.com/amasok/asagao/internal/domain/desk"
	"github.com/amasok/asagao/internal/readmodel"
)

// Issue #151: local-only subtasks and a thread placed on an Asana task.

const anchorGID = "1201"

func anchoredStore(t *testing.T) *Store {
	t.Helper()
	s := openDeskStore(t)
	must(t, s.UpsertTasks(context.Background(), []model.Task{{GID: anchorGID, Name: "#123 ログインが\n落ちる", Workspace: &model.Ref{GID: "w1"}}}))
	return s
}

func dropFromCache(t *testing.T, s *Store, g string) {
	t.Helper()
	if _, err := s.db.ExecContext(context.Background(), "DELETE FROM tasks WHERE gid = ?", g); err != nil {
		t.Fatal(err)
	}
}

func TestDeskAnchorSubtasks(t *testing.T) {
	ctx := context.Background()
	s := anchoredStore(t)
	agent := desk.ByMCPClient("claude-code")
	a, err := s.DeskCreateTask(ctx, desk.NewTask{Name: "再現テストを書く", ParentGID: anchorGID}, agent, testNow)
	must(t, err)
	b, err := s.DeskCreateTask(ctx, desk.NewTask{Name: "手順 1", ParentGID: a}, agent, testNow)
	must(t, err)
	for _, g := range []string{a, b} {
		r, err := s.DeskTaskRecord(ctx, g)
		must(t, err)
		if r.ProjectGID != "" || r.SectionGID != "" {
			t.Errorf("%s is in project %q section %q, want none", g, r.ProjectGID, r.SectionGID)
		}
	}
	got, err := s.DeskAnchored(ctx, anchorGID, 10)
	must(t, err)
	if len(got.Subtasks) != 1 || got.Subtasks[0].GID != a || got.Subtasks[0].ParentName != "#123 ログインが 落ちる" {
		t.Fatalf("anchored subtasks = %+v", got.Subtasks)
	}
	if got.Name != "#123 ログインが 落ちる" {
		t.Errorf("name %q: want it on one line", got.Name)
	}
	// Not an Asana task in the cache: refused, nothing written.
	for _, p := range []string{"local:x", "gh:PVTI_1", "9999", "12/../1"} {
		if _, err := s.DeskCreateTask(ctx, desk.NewTask{Name: "x", ParentGID: p}, agent, testNow); err == nil {
			t.Errorf("a subtask of %q was made", p)
		}
	}
	// A subtask of the tree cannot be made top-level (it has no project); move_task does.
	if err := s.DeskSetParent(ctx, a, "", Position{}, agent, testNow); err == nil {
		t.Error("an anchored task was made top-level")
	}
	// A task of a local project moved under the Asana task: its tree leaves the project.
	p, err := s.DeskCreateTask(ctx, desk.NewTask{Name: "手元の親"}, agent, testNow)
	must(t, err)
	c, err := s.DeskCreateTask(ctx, desk.NewTask{Name: "手元の子", ParentGID: p}, agent, testNow)
	must(t, err)
	must(t, s.DeskSetParent(ctx, p, anchorGID, Position{}, agent, testNow))
	for _, g := range []string{p, c} {
		r, err := s.DeskTaskRecord(ctx, g)
		must(t, err)
		if r.ProjectGID != "" {
			t.Errorf("%s still in project %q", g, r.ProjectGID)
		}
	}
	// Sending one is not supported yet: refused, the tree kept.
	if _, err := s.DeskSendTask(ctx, sendInput(a), desk.ByTUI, testNow); err == nil || !strings.Contains(err.Error(), "hangs on an Asana task") {
		t.Errorf("send of an anchored task: %v", err)
	}
	if _, err := s.DeskSendRows(ctx, a, true); err == nil || !strings.Contains(err.Error(), "hangs on an Asana task") {
		t.Errorf("the rows of a dry run of an anchored task: %v", err) // (send_to_asana dry_run: refused too)
	}
	// The limit of subtasks right under one task.
	for i := 2; i < desk.MaxAnchorSubtasks; i++ {
		if _, err := s.DeskCreateTask(ctx, desk.NewTask{Name: fmt.Sprint(i), ParentGID: anchorGID}, agent, testNow); err != nil {
			t.Fatalf("subtask %d: %v", i, err)
		}
	}
	if _, err := s.DeskCreateTask(ctx, desk.NewTask{Name: "多すぎ", ParentGID: anchorGID}, agent, testNow); !errors.Is(err, readmodel.ErrDeskFull) {
		t.Errorf("subtask %d: %v, want ErrDeskFull", desk.MaxAnchorSubtasks+1, err)
	}
}

func TestDeskThread(t *testing.T) {
	ctx := context.Background()
	s := anchoredStore(t)
	agent, other := desk.ByMCPClient("claude-code"), desk.ByMCPClient("codex")
	c1, err := s.DeskAddComment(ctx, anchorGID, "原因はセッションの期限切れ", agent, testNow)
	must(t, err)
	_, err = s.DeskAddComment(ctx, anchorGID, "それで送って", desk.ByTUI, testNow)
	must(t, err)
	if _, err := s.DeskAddComment(ctx, "9999", "x", agent, testNow); !errors.Is(err, ErrNotFound) {
		t.Errorf("a thread on a task not in the cache: %v", err)
	}
	// Only who wrote it changes it; who wrote it and the user delete it.
	if err := s.DeskEditComment(ctx, c1, "書き換え", other, testNow); !errors.Is(err, desk.ErrNotAuthor) {
		t.Errorf("edit by another agent: %v", err)
	}
	if err := s.DeskEditComment(ctx, c1, "書き換え", desk.ByTUI, testNow); !errors.Is(err, desk.ErrNotAuthor) {
		t.Errorf("edit by the user of an agent's comment: %v", err)
	}
	if _, err := s.DeskDeleteComment(ctx, c1, other, testNow, nil); !errors.Is(err, desk.ErrNotAuthor) {
		t.Errorf("delete by another agent: %v", err)
	}
	must(t, s.DeskEditComment(ctx, c1, "原因はセッションの期限切れでした", agent, testNow))
	got, err := s.DeskAnchored(ctx, anchorGID, 1)
	must(t, err)
	if got.CommentsTotal != 2 || len(got.Comments) != 1 || got.Comments[0].TextMD != "それで送って" {
		t.Fatalf("newest 1 of the thread = %+v", got)
	}
	// Gone from the cache: kept and shown by its last name; no new comment, own ones editable.
	dropFromCache(t, s, anchorGID)
	got, err = s.DeskAnchored(ctx, anchorGID, 10)
	must(t, err)
	if got.CommentsTotal != 2 || got.Name != "#123 ログインが 落ちる" {
		t.Errorf("after the task left the cache: %+v", got)
	}
	if _, err := s.DeskAddComment(ctx, anchorGID, "x", agent, testNow); err == nil {
		t.Error("a comment was added to a task not in the cache")
	}
	must(t, s.DeskEditComment(ctx, c1, "まだ直せる", agent, testNow))
	// Deleted by the user (TUI), and put back where it was.
	rows, err := s.DeskDeleteComment(ctx, c1, desk.ByTUI, testNow, nil)
	must(t, err)
	if len(rows.Anchors) != 1 || rows.Anchors[0].GID != anchorGID {
		t.Errorf("kept anchors %+v", rows.Anchors)
	}
	if _, err := s.DeskRestore(ctx, rows, desk.ByTUI, testNow); err != nil {
		t.Fatalf("restore of a thread comment: %v", err)
	}
	cs, total, err := s.DeskThread(ctx, anchorGID, 0, 0)
	must(t, err)
	if total != 2 || len(cs) != 2 {
		t.Errorf("thread after restore: %d %+v", total, cs)
	}
}

func TestDeskThreadLimit(t *testing.T) {
	ctx := context.Background()
	s := anchoredStore(t)
	for i := 0; i < desk.MaxThreadComments; i++ {
		if _, err := s.DeskAddComment(ctx, anchorGID, fmt.Sprint(i), desk.ByCLI, testNow); err != nil {
			t.Fatalf("comment %d: %v", i, err)
		}
	}
	if _, err := s.DeskAddComment(ctx, anchorGID, "多すぎ", desk.ByCLI, testNow); !errors.Is(err, readmodel.ErrDeskFull) {
		t.Errorf("comment %d: %v, want ErrDeskFull", desk.MaxThreadComments+1, err)
	}
	cs, total, err := s.DeskThread(ctx, anchorGID, 490, 50)
	must(t, err)
	if total != desk.MaxThreadComments || len(cs) != 10 || cs[0].TextMD != "490" {
		t.Errorf("part of the thread: total %d, %d comments", total, len(cs))
	}
}

// A subtask deleted is put back under its Asana task, even when the task left the cache;
// the export has what is placed, by the task.
func TestDeskAnchorRestoreAndExport(t *testing.T) {
	ctx := context.Background()
	s := anchoredStore(t)
	a, err := s.DeskCreateTask(ctx, desk.NewTask{Name: "直す", ParentGID: anchorGID}, desk.ByTUI, testNow)
	must(t, err)
	_, err = s.DeskCreateTask(ctx, desk.NewTask{Name: "孫", ParentGID: a}, desk.ByTUI, testNow)
	must(t, err)
	_, err = s.DeskAddComment(ctx, anchorGID, "メモ", desk.ByTUI, testNow)
	must(t, err)
	rows, err := s.DeskExport(ctx)
	must(t, err)
	if len(rows.Tasks) != 2 || len(rows.Comments) != 1 || len(rows.Anchors) != 1 || rows.Anchors[0].Name != "#123 ログインが 落ちる" {
		t.Fatalf("export: tasks %d comments %d anchors %+v", len(rows.Tasks), len(rows.Comments), rows.Anchors)
	}
	deleted, err := s.DeskDeleteTask(ctx, a, desk.ByTUI, testNow, nil)
	must(t, err)
	dropFromCache(t, s, anchorGID)
	res, err := s.DeskRestore(ctx, deleted, desk.ByTUI, testNow)
	must(t, err)
	if len(res.Moved) != 0 || len(res.Tasks) != 2 {
		t.Errorf("restore = %+v, want both back in place", res)
	}
	r, err := s.DeskTaskRecord(ctx, a)
	must(t, err)
	if r.ParentGID != anchorGID || r.ProjectGID != "" {
		t.Errorf("restored to parent %q project %q", r.ParentGID, r.ProjectGID)
	}
}
