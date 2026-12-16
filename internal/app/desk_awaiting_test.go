package app_test

import (
	"strings"
	"testing"
	"time"

	"github.com/amasok/asagao/internal/app"
	"github.com/amasok/asagao/internal/domain/desk"
	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/readmodel"
)

// Issue #282 (design 5.2): the list of the tasks awaiting the user's reply, and the rows
// marked in the other lists and in a task read.
func TestListAwaitingReply(t *testing.T) {
	e := newDeskEnv(t)
	agent := desk.ByMCPClient("claude-code")
	l, err := e.st.DeskCreateTask(e.ctx, desk.NewTask{Name: "ローカルで聞く"}, desk.ByTUI, e.now)
	e.must(err)
	quiet, err := e.st.DeskCreateTask(e.ctx, desk.NewTask{Name: "聞いていない"}, desk.ByTUI, e.now)
	e.must(err)
	_, err = e.st.DeskAddComment(e.ctx, "t1", "スレッドで聞く (担当なし)", agent, e.now.Add(time.Minute))
	e.must(err)
	_, err = e.st.DeskAddComment(e.ctx, l, "ローカルで聞く", desk.ByCLIAgent, e.now.Add(2*time.Minute))
	e.must(err)
	_, err = e.st.DeskAddComment(e.ctx, "a1", "私のタスクで聞く", agent, e.now.Add(3*time.Minute))
	e.must(err)
	_, err = e.st.DeskAddComment(e.ctx, "a1", "答えました", desk.ByTUI, e.now.Add(4*time.Minute))
	e.must(err)
	q := e.uc.Query()
	gids := func(ts []readmodel.TaskSummary) string {
		var s []string
		for _, t := range ts {
			s = append(s, t.GID)
		}
		return strings.Join(s, ",")
	}
	awaiting := func(f readmodel.TaskFilter, where app.Where) ([]readmodel.TaskSummary, error) {
		t.Helper()
		f.AwaitingReply = true
		f.AssigneeGIDs = []string{"me"} // only the default: it filters neither place
		r, err := q.ListTasksNoted(e.ctx, app.TaskList{Filter: f, Where: where, AssigneeDefaulted: true})
		return r.Tasks, err
	}

	// No where: Asana's and the local-only, anyone's, the newest question first.
	got, err := awaiting(readmodel.TaskFilter{}, app.Where{})
	e.must(err)
	if gids(got) != l+",t1" || !got[0].AwaitingReply || got[0].AwaitingReplyBy != desk.ByCLIAgent || got[1].AwaitingReplyBy != agent {
		t.Fatalf("awaiting = %s %+v", gids(got), got)
	}
	// limit cuts after the two places are put in order.
	if got, err = awaiting(readmodel.TaskFilter{Limit: 1}, app.Where{}); err != nil || gids(got) != l {
		t.Errorf("limit 1 = %s, %v", gids(got), err)
	}
	if got, err = awaiting(readmodel.TaskFilter{}, app.WhereAsana); err != nil || gids(got) != "t1" {
		t.Errorf("where asana = %s, %v", gids(got), err)
	}
	if got, err = awaiting(readmodel.TaskFilter{}, app.WhereAll); err != nil || gids(got) != l+",t1" {
		t.Errorf("where all = %s, %v", gids(got), err)
	}
	// GIDs (a search's): what is in both; none in both is none (not every task).
	if got, err = awaiting(readmodel.TaskFilter{GIDs: []string{"t1", "a1", quiet}}, app.Where{}); err != nil || gids(got) != "t1" {
		t.Errorf("gids = %s, %v", gids(got), err)
	}
	if got, err = awaiting(readmodel.TaskFilter{GIDs: []string{quiet, "a2"}}, app.Where{}); err != nil || got == nil || len(got) != 0 {
		t.Errorf("no gid in both = %+v, %v", got, err)
	}
	// An assignee asked for filters Asana's (and leaves the local-only out).
	r, err := q.ListTasksNoted(e.ctx, app.TaskList{Filter: readmodel.TaskFilter{AwaitingReply: true, AssigneeGIDs: []string{"me"}}})
	if err != nil || len(r.Tasks) != 0 {
		t.Errorf("assignee me = %s, %v", gids(r.Tasks), err)
	}

	// Refused: by change time, and GitHub's items only.
	if _, err := awaiting(readmodel.TaskFilter{ModifiedAfter: "2026-01-01T00:00:00Z", SortByModified: true}, app.Where{}); err == nil ||
		!strings.Contains(i18n.Message(i18n.En, err), "--modified-within") {
		t.Errorf("modified within: %v", err)
	}
	if _, err := awaiting(readmodel.TaskFilter{}, app.WhereGitHub); err == nil || !strings.Contains(i18n.Message(i18n.En, err), "local conversations") {
		t.Errorf("where github: %v", err)
	}
	if _, err := awaiting(readmodel.TaskFilter{ProjectGID: "gh:PVT_x"}, app.Where{}); err == nil || !strings.Contains(i18n.Message(i18n.En, err), "local conversations") {
		t.Errorf("a GitHub Project: %v", err)
	}

	// The same time: by gid, as the store orders them.
	_, err = e.st.DeskAddComment(e.ctx, "t1", "同じ時刻", agent, e.now.Add(2*time.Minute))
	e.must(err)
	if got, err = awaiting(readmodel.TaskFilter{}, app.Where{}); err != nil || len(got) != 2 {
		t.Fatalf("the same time = %s, %v", gids(got), err)
	}
	aw, err := e.st.DeskAwaitingReplies(e.ctx)
	e.must(err)
	if gids(got) != aw[0].TaskGID+","+aw[1].TaskGID {
		t.Errorf("the same time = %s, the store's %+v", gids(got), aw)
	}

	// The other lists mark the rows (and leave the others as they were).
	all, err := q.ListTasksWhere(e.ctx, app.TaskList{Where: app.WhereAll})
	e.must(err)
	marked := map[string]bool{}
	for _, t := range all {
		if t.AwaitingReply {
			marked[t.GID] = true
		} else if t.AwaitingReplyAt != "" || t.AwaitingReplyBy != "" {
			e.t.Errorf("%s not awaiting has %+v", t.GID, t)
		}
	}
	if len(marked) != 2 || !marked["t1"] || !marked[l] {
		t.Errorf("marked = %v", marked)
	}
	// A task read.
	for g, want := range map[string]bool{"t1": true, l: true, "a1": false, quiet: false} {
		r, err := q.ReadTask(e.ctx, g)
		e.must(err)
		if r.Task.AwaitingReply != want {
			t.Errorf("ReadTask(%s).AwaitingReply = %v", g, !want)
		}
	}
}
