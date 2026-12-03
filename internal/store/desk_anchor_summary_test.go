package store

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/amasok/asagao/internal/asana/model"
	"github.com/amasok/asagao/internal/domain/desk"
)

// Issue #151: what hangs on each Asana task in brief (the TUI's ⌂ 2/4, ⌂ 進み具合, ⌂ 置き
// 場所が見つからない).
func TestDeskAnchorSummaries(t *testing.T) {
	ctx := context.Background()
	s := anchoredStore(t)
	must(t, s.UpsertProjects(ctx, "w1", []model.Project{{GID: "p1", Name: "Webサイト改修"}}, "me"))
	must(t, s.UpsertTasks(ctx, []model.Task{
		{GID: anchorGID, Name: "#123 ログインが落ちる", Workspace: &model.Ref{GID: "w1"}, Memberships: []model.Membership{{Project: &model.Ref{GID: "p1"}}}},
		{GID: "1202", Name: "#124 画像", Workspace: &model.Ref{GID: "w1"}, Completed: true},
		{GID: "1203", Name: "#125 何もない", Workspace: &model.Ref{GID: "w1"}},
	}))
	agent := desk.ByMCPClient("claude-code")
	a, err := s.DeskCreateTask(ctx, desk.NewTask{Name: "再現", ParentGID: anchorGID}, agent, testNow)
	must(t, err)
	_, err = s.DeskCreateTask(ctx, desk.NewTask{Name: "直す", ParentGID: anchorGID}, agent, testNow)
	must(t, err)
	_, err = s.DeskCreateTask(ctx, desk.NewTask{Name: "孫は数えない", ParentGID: a}, agent, testNow)
	must(t, err)
	done := true
	_, err = s.DeskUpdateTask(ctx, a, desk.TaskChanges{Completed: &done}, desk.ByTUI, testNow.Add(time.Minute), nil)
	must(t, err)
	_, err = s.DeskAddComment(ctx, "1202", "古い", agent, testNow)
	must(t, err)
	_, err = s.DeskAddComment(ctx, "1202", "テストは 3 件\n足しました。"+strings.Repeat("あ", 1000), desk.ByMCPClient("gemini"), testNow.Add(2*time.Minute))
	must(t, err)

	got, err := s.DeskAnchorSummaries(ctx)
	must(t, err)
	if len(got) != 2 {
		t.Fatalf("summaries = %+v, want the 2 tasks with something on them", got)
	}
	img, login := got[0], got[1] // the newest change first
	if img.TaskGID != "1202" || img.Comments != 2 || img.Subtasks != 0 || !img.Completed || !img.Found ||
		img.LastBy != "mcp:gemini" || !strings.HasPrefix(img.LastText, "テストは 3 件") || len([]rune(img.LastText)) != anchorLastTextMax {
		t.Errorf("1202 = %+v", img)
	}
	if login.TaskGID != anchorGID || login.Done != 1 || login.Subtasks != 2 || login.Comments != 0 ||
		login.Project != "Webサイト改修" || login.LastBy != desk.ByTUI || login.Name != "#123 ログインが落ちる" {
		t.Errorf("%s = %+v", anchorGID, login)
	}

	placed, err := s.DeskPlacedAnchors(ctx)
	must(t, err)
	if placed[a] != "#123 ログインが落ちる" || placed[anchorGID] != "#123 ログインが落ちる" || placed["1202"] != "#124 画像" {
		t.Errorf("placed anchors = %v", placed)
	}
	for g, name := range placed {
		if g != a && g != anchorGID && g != "1202" && name != "#123 ログインが落ちる" { // (the grandchild: the same task)
			t.Errorf("%s hangs on %q", g, name)
		}
	}
	if len(placed) != 5 {
		t.Errorf("placed anchors = %v, want the 3 subtasks and the 2 tasks", placed)
	}

	// The task leaves the cache: still there, by its name as last known, not found.
	dropFromCache(t, s, anchorGID)
	got, err = s.DeskAnchorSummaries(ctx)
	must(t, err)
	for _, g := range got {
		if g.TaskGID == anchorGID && (g.Found || g.Name != "#123 ログインが落ちる" || g.Subtasks != 2) {
			t.Errorf("a task not in the cache = %+v", g)
		}
	}
}
