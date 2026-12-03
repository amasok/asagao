package store

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"

	"github.com/amasok/asagao/internal/asana/model"
	"github.com/amasok/asagao/internal/domain/desk"
	"github.com/amasok/asagao/internal/readmodel"
)

// Issue #151 (stage 1a): attacks on the placed subtasks and threads.

func attackCount(t *testing.T, s *Store, q string, args ...any) int {
	t.Helper()
	var n int
	if err := s.db.QueryRowContext(context.Background(), q, args...).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

// openSecond opens a second Store (a second process) on the file of s.
func openSecond(t *testing.T, s *Store) *Store {
	t.Helper()
	var path string
	if err := s.db.QueryRowContext(context.Background(), "SELECT file FROM pragma_database_list WHERE name='main'").Scan(&path); err != nil {
		t.Fatal(err)
	}
	s2, err := Open(context.Background(), path)
	must(t, err)
	t.Cleanup(func() { s2.Close() })
	return s2
}

// Two processes (two Stores on one file) adding at once never pass the limit.
func TestAttackThreadLimitTwoProcesses(t *testing.T) {
	ctx := context.Background()
	s1 := anchoredStore(t)
	s2 := openSecond(t, s1)
	for i := 0; i < desk.MaxThreadComments-5; i++ {
		if _, err := s1.DeskAddComment(ctx, anchorGID, fmt.Sprint(i), desk.ByCLI, testNow); err != nil {
			t.Fatal(err)
		}
	}
	var wg sync.WaitGroup
	for k, s := range []*Store{s1, s2, s1, s2} {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := 0; i < 10; i++ {
				_, err := s.DeskAddComment(ctx, anchorGID, fmt.Sprintf("%d-%d", k, i), desk.ByCLI, testNow)
				if err != nil && !errors.Is(err, readmodel.ErrDeskFull) {
					t.Errorf("unexpected: %v", err)
				}
			}
		}()
	}
	wg.Wait()
	if n := attackCount(t, s1, "SELECT count(*) FROM desk_comments WHERE task_gid = ?", anchorGID); n != desk.MaxThreadComments {
		t.Errorf("thread has %d comments, want exactly %d", n, desk.MaxThreadComments)
	}
}

func TestAttackSubtaskLimitTwoProcesses(t *testing.T) {
	ctx := context.Background()
	s1 := anchoredStore(t)
	s2 := openSecond(t, s1)
	for i := 0; i < desk.MaxAnchorSubtasks-5; i++ {
		if _, err := s1.DeskCreateTask(ctx, desk.NewTask{Name: fmt.Sprint(i), ParentGID: anchorGID}, desk.ByCLI, testNow); err != nil {
			t.Fatal(err)
		}
	}
	var wg sync.WaitGroup
	for k, s := range []*Store{s1, s2, s1, s2} {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := 0; i < 10; i++ {
				_, err := s.DeskCreateTask(ctx, desk.NewTask{Name: fmt.Sprintf("%d-%d", k, i), ParentGID: anchorGID}, desk.ByCLI, testNow)
				if err != nil && !errors.Is(err, readmodel.ErrDeskFull) {
					t.Errorf("unexpected: %v", err)
				}
			}
		}()
	}
	wg.Wait()
	if n := attackCount(t, s1, "SELECT count(*) FROM desk_tasks WHERE parent_gid = ?", anchorGID); n != desk.MaxAnchorSubtasks {
		t.Errorf("%d subtasks under the task, want exactly %d", n, desk.MaxAnchorSubtasks)
	}
}

// Moving a local project's task under a full Asana task is refused.
func TestAttackSetParentIntoFullAnchor(t *testing.T) {
	ctx := context.Background()
	s := anchoredStore(t)
	for i := 0; i < desk.MaxAnchorSubtasks; i++ {
		if _, err := s.DeskCreateTask(ctx, desk.NewTask{Name: fmt.Sprint(i), ParentGID: anchorGID}, desk.ByCLI, testNow); err != nil {
			t.Fatal(err)
		}
	}
	g, err := s.DeskCreateTask(ctx, desk.NewTask{Name: "outside"}, desk.ByCLI, testNow)
	must(t, err)
	if err := s.DeskSetParent(ctx, g, anchorGID, Position{}, desk.ByCLI, testNow); !errors.Is(err, readmodel.ErrDeskFull) {
		t.Errorf("set_parent into a full task: %v", err)
	}
}

// Restoring puts tasks back under a task that has filled up meanwhile: the limit holds.
func TestAttackRestoreCountsSubtaskLimit(t *testing.T) {
	ctx := context.Background()
	s := anchoredStore(t)
	first, err := s.DeskCreateTask(ctx, desk.NewTask{Name: "first", ParentGID: anchorGID}, desk.ByTUI, testNow)
	must(t, err)
	rows, err := s.DeskDeleteTask(ctx, first, desk.ByTUI, testNow, nil)
	must(t, err)
	for i := 0; i < desk.MaxAnchorSubtasks; i++ {
		if _, err := s.DeskCreateTask(ctx, desk.NewTask{Name: fmt.Sprint(i), ParentGID: anchorGID}, desk.ByCLI, testNow); err != nil {
			t.Fatal(err)
		}
	}
	_, _ = s.DeskRestore(ctx, rows, desk.ByTUI, testNow)
	if n := attackCount(t, s, "SELECT count(*) FROM desk_tasks WHERE parent_gid = ?", anchorGID); n > desk.MaxAnchorSubtasks {
		t.Errorf("restore passed the limit: %d subtasks under one task", n)
	}
}

// Restoring comments counts the thread limit.
func TestAttackRestoreCountsThreadLimit(t *testing.T) {
	ctx := context.Background()
	s := anchoredStore(t)
	c, err := s.DeskAddComment(ctx, anchorGID, "first", desk.ByTUI, testNow)
	must(t, err)
	rows, err := s.DeskDeleteComment(ctx, c, desk.ByTUI, testNow, nil)
	must(t, err)
	for i := 0; i < desk.MaxThreadComments; i++ {
		if _, err := s.DeskAddComment(ctx, anchorGID, fmt.Sprint(i), desk.ByCLI, testNow); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := s.DeskRestore(ctx, rows, desk.ByTUI, testNow); !errors.Is(err, readmodel.ErrDeskFull) {
		t.Errorf("restore into a full thread: %v", err)
	}
	if n := attackCount(t, s, "SELECT count(*) FROM desk_comments WHERE task_gid = ?", anchorGID); n != desk.MaxThreadComments {
		t.Errorf("%d comments", n)
	}
}

// Rights: only the author edits; the author and the TUI delete.
func TestAttackThreadRights(t *testing.T) {
	ctx := context.Background()
	s := anchoredStore(t)
	by := desk.ByMCPClient("claude-code")
	c, err := s.DeskAddComment(ctx, anchorGID, "mine", by, testNow)
	must(t, err)
	for _, other := range []string{desk.ByCLI, desk.ByCLIAgent, desk.ByMCP, desk.ByMCPClient("claude-code2"), desk.ByMCPClient("Claude-Code"), desk.BySystem, "mcp:claude-code "} {
		if err := s.DeskEditComment(ctx, c, "x", other, testNow); !errors.Is(err, desk.ErrNotAuthor) {
			t.Errorf("edit by %q: %v", other, err)
		}
		if _, err := s.DeskDeleteComment(ctx, c, other, testNow, nil); !errors.Is(err, desk.ErrNotAuthor) {
			t.Errorf("delete by %q: %v", other, err)
		}
	}
	if err := s.DeskEditComment(ctx, c, "x", desk.ByTUI, testNow); !errors.Is(err, desk.ErrNotAuthor) {
		t.Errorf("TUI edits an agent's comment: %v", err)
	}
	if err := s.DeskEditComment(ctx, c, "x", "", testNow); err == nil {
		t.Error("edit by nobody")
	}
	if n := attackCount(t, s, "SELECT count(*) FROM desk_comments WHERE gid = ? AND text_md = 'mine'", c); n != 1 {
		t.Fatal("the comment changed or went")
	}
	c2, err := s.DeskAddComment(ctx, anchorGID, "cli", desk.ByCLI, testNow)
	must(t, err)
	if err := s.DeskEditComment(ctx, c2, "cli2", desk.ByCLIAgent, testNow); !errors.Is(err, desk.ErrNotAuthor) {
		t.Errorf("cli:agent edits cli: %v", err)
	}
	if _, err := s.DeskDeleteComment(ctx, c2, desk.ByTUI, testNow, nil); err != nil {
		t.Errorf("TUI deletes: %v", err)
	}
}

// A place that is not an Asana task in the cache writes nothing.
func TestAttackAnchorSpoof(t *testing.T) {
	ctx := context.Background()
	s := anchoredStore(t)
	must(t, s.UpsertTasks(ctx, []model.Task{{GID: "Abc", Name: "upper", Workspace: &model.Ref{GID: "w1"}}}))
	places := []string{"desk:x", "local:x", "gh:PVTI_1", "../1201", "1201/..", "12 01", " 1201", "1201 ", "1201\n", "ABC", "Abc", "", "-1", "_1",
		strings.Repeat("9", 5000), "%31%32", "1201%00", "1201\x00", "9999"}
	for _, p := range places {
		if _, err := s.DeskAddComment(ctx, p, "x", desk.ByCLI, testNow); err == nil {
			t.Errorf("comment on %q written", p)
		}
		if _, err := s.DeskCreateTask(ctx, desk.NewTask{Name: "x", ParentGID: p}, desk.ByCLI, testNow); err == nil && p != "" {
			t.Errorf("subtask of %q made", p)
		}
	}
	if n := attackCount(t, s, "SELECT count(*) FROM desk_comments"); n != 0 {
		t.Errorf("%d comments written", n)
	}
	if n := attackCount(t, s, "SELECT count(*) FROM desk_anchors"); n != 0 {
		t.Errorf("%d anchors written", n)
	}
	if n := attackCount(t, s, "SELECT count(*) FROM desk_tasks WHERE name = 'x'"); n != 1 { // only the one with no parent
		t.Errorf("%d tasks written, want 1 (the top-level one)", n)
	}
}

// Over-long text is refused; a refused write leaves no anchor row behind.
func TestAttackCommentSizeAndNoAnchorOnFailure(t *testing.T) {
	ctx := context.Background()
	s := anchoredStore(t)
	if _, err := s.DeskAddComment(ctx, anchorGID, strings.Repeat("あ", 65001), desk.ByCLI, testNow); err == nil {
		t.Error("65001 characters accepted")
	}
	if _, err := s.DeskAddComment(ctx, anchorGID, strings.Repeat("あ", 65000), desk.ByCLI, testNow); err != nil {
		t.Errorf("65000 characters: %v", err)
	}
	if _, err := s.DeskAddComment(ctx, anchorGID, " \n\t　", desk.ByCLI, testNow); err == nil {
		t.Error("blank accepted")
	}
	s2 := anchoredStore(t)
	if _, err := s2.DeskAddComment(ctx, anchorGID, strings.Repeat("a", 70000), desk.ByCLI, testNow); err == nil {
		t.Fatal("accepted")
	}
	if n := attackCount(t, s2, "SELECT count(*) FROM desk_anchors"); n != 0 {
		t.Errorf("a refused comment left %d anchor rows", n)
	}
}

// Syncs (prune), reset and a store without anchor rows.
func TestAttackSyncAndResetKeepPlaced(t *testing.T) {
	ctx := context.Background()
	s := anchoredStore(t)
	a, err := s.DeskCreateTask(ctx, desk.NewTask{Name: "sub", ParentGID: anchorGID}, desk.ByCLI, testNow)
	must(t, err)
	_, err = s.DeskAddComment(ctx, anchorGID, "hi", desk.ByCLI, testNow)
	must(t, err)
	_, err = s.PruneTasks(ctx, map[string]bool{})
	must(t, err)
	if n := attackCount(t, s, "SELECT count(*) FROM tasks WHERE gid = ?", anchorGID); n != 0 {
		t.Fatal("the task was not pruned: test setup")
	}
	check := func(when string) {
		t.Helper()
		got, err := s.DeskAnchored(ctx, anchorGID, 10)
		must(t, err)
		if len(got.Subtasks) != 1 || got.CommentsTotal != 1 || got.Name == "" {
			t.Errorf("%s: %+v", when, got)
		}
		if n := attackCount(t, s, "SELECT count(*) FROM desk_anchors"); n != 1 {
			t.Errorf("%s: %d anchor rows", when, n)
		}
	}
	check("after prune")
	if _, err := s.Reset(ctx, true, testNow); err != nil {
		t.Fatal(err)
	}
	check("after reset")
	if _, err := s.db.ExecContext(ctx, "DELETE FROM desk_anchors"); err != nil {
		t.Fatal(err)
	}
	got, err := s.DeskAnchored(ctx, anchorGID, 10)
	must(t, err)
	if len(got.Subtasks) != 1 || got.CommentsTotal != 1 {
		t.Errorf("without desk_anchors: %+v", got)
	}
	rows, err := s.DeskDeleteTask(ctx, a, desk.ByTUI, testNow, nil)
	must(t, err)
	if _, err := s.DeskRestore(ctx, rows, desk.ByTUI, testNow); err != nil {
		t.Errorf("restore without a desk_anchors row: %v", err)
	}
	r, err := s.DeskTaskRecord(ctx, a)
	must(t, err)
	if r.ParentGID != anchorGID || r.ProjectGID != "" {
		t.Errorf("restored to %q / %q", r.ParentGID, r.ProjectGID)
	}
}

// A grandchild tree deleted and restored after the anchor left the cache, and the export
// groups it by the task, apart from local projects.
func TestAttackTreeRestoreAndExport(t *testing.T) {
	ctx := context.Background()
	s := anchoredStore(t)
	must(t, s.UpsertTasks(ctx, []model.Task{{GID: "1202", Name: "other", Workspace: &model.Ref{GID: "w1"}}}))
	a, err := s.DeskCreateTask(ctx, desk.NewTask{Name: "a", ParentGID: anchorGID}, desk.ByTUI, testNow)
	must(t, err)
	b, err := s.DeskCreateTask(ctx, desk.NewTask{Name: "b", ParentGID: a}, desk.ByTUI, testNow)
	must(t, err)
	c, err := s.DeskCreateTask(ctx, desk.NewTask{Name: "c", ParentGID: b}, desk.ByTUI, testNow)
	must(t, err)
	_, err = s.DeskCreateTask(ctx, desk.NewTask{Name: "x", ParentGID: "1202"}, desk.ByTUI, testNow)
	must(t, err)
	_, err = s.DeskCreateTask(ctx, desk.NewTask{Name: "local project task"}, desk.ByTUI, testNow)
	must(t, err)
	_, err = s.DeskAddComment(ctx, "1202", "t2", desk.ByTUI, testNow)
	must(t, err)
	exp, err := s.DeskExport(ctx)
	must(t, err)
	var names []string
	for _, tk := range exp.Tasks {
		names = append(names, tk.Name)
	}
	if len(exp.Tasks) != 5 || len(exp.Anchors) != 2 {
		t.Errorf("export tasks %v anchors %+v", names, exp.Anchors)
	}
	rows, err := s.DeskDeleteTask(ctx, a, desk.ByTUI, testNow, nil)
	must(t, err)
	if len(rows.Tasks) != 3 {
		t.Fatalf("deleted %d tasks, want 3", len(rows.Tasks))
	}
	dropFromCache(t, s, anchorGID)
	if _, err := s.db.ExecContext(ctx, "DELETE FROM desk_anchors"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.DeskRestore(ctx, rows, desk.ByTUI, testNow); err != nil {
		t.Fatalf("restore: %v", err)
	}
	for _, g := range []string{a, b, c} {
		r, err := s.DeskTaskRecord(ctx, g)
		must(t, err)
		if r.ProjectGID != "" {
			t.Errorf("%s in project %q", g, r.ProjectGID)
		}
	}
	if n := attackCount(t, s, "SELECT count(*) FROM desk_anchors WHERE gid = ?", anchorGID); n != 1 {
		t.Errorf("desk_anchors rows for the task after restore: %d", n)
	}
}

// Sending (to Asana, to GitHub) a task of the tree is refused and changes nothing.
func TestAttackSendRefusesPlaced(t *testing.T) {
	ctx := context.Background()
	s := anchoredStore(t)
	a, err := s.DeskCreateTask(ctx, desk.NewTask{Name: "a", ParentGID: anchorGID}, desk.ByTUI, testNow)
	must(t, err)
	b, err := s.DeskCreateTask(ctx, desk.NewTask{Name: "b", ParentGID: a}, desk.ByTUI, testNow)
	must(t, err)
	for _, g := range []string{a, b} {
		if _, err := s.DeskSendTask(ctx, sendInput(g), desk.ByTUI, testNow); err == nil {
			t.Errorf("send of %s accepted", g)
		}
		if _, err := s.QueueGitHubSend(ctx, readmodel.GitHubSend{TaskGID: g}, testNow); err == nil {
			t.Errorf("GitHub send of %s accepted", g)
		}
	}
	if n := attackCount(t, s, "SELECT count(*) FROM outbox"); n != 0 {
		t.Errorf("%d outbox rows", n)
	}
}
