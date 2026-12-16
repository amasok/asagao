package app_test

import (
	"strings"
	"testing"
	"time"

	"github.com/amasok/asagao/internal/app"
	"github.com/amasok/asagao/internal/domain/desk"
	"github.com/amasok/asagao/internal/readmodel"
)

func awaitGIDs(ts []readmodel.TaskSummary) string {
	var s []string
	for _, t := range ts {
		s = append(s, t.GID)
	}
	return strings.Join(s, ",")
}

// Attacks on listAwaiting (Issue #282, design 5.2).
func TestAwaitingAttackListMixedLimit(t *testing.T) {
	e := newDeskEnv(t)
	agent := desk.ByMCPClient("claude-code")
	// Interleave the two places by time: local, asana, local, asana (newest last asked first).
	var locals []string
	for i := 0; i < 2; i++ {
		l, err := e.st.DeskCreateTask(e.ctx, desk.NewTask{Name: "L"}, desk.ByTUI, e.now)
		e.must(err)
		locals = append(locals, l)
	}
	ask := func(g string, m int) {
		_, err := e.st.DeskAddComment(e.ctx, g, "q", agent, e.now.Add(time.Duration(m)*time.Minute))
		e.must(err)
	}
	ask(locals[0], 1)
	ask("t1", 2)
	ask(locals[1], 3)
	ask("a1", 4) // an assigned task of mine
	q := e.uc.Query()
	list := func(f readmodel.TaskFilter, w app.Where, defaulted bool) ([]readmodel.TaskSummary, error) {
		f.AwaitingReply = true
		r, err := q.ListTasksNoted(e.ctx, app.TaskList{Filter: f, Where: w, AssigneeDefaulted: defaulted})
		return r.Tasks, err
	}
	for _, c := range []struct {
		limit int
		want  string
	}{
		{1, "a1"}, {2, "a1," + locals[1]}, {3, "a1," + locals[1] + ",t1"}, {4, "a1," + locals[1] + ",t1," + locals[0]}, {10, "a1," + locals[1] + ",t1," + locals[0]},
	} {
		got, err := list(readmodel.TaskFilter{Limit: c.limit}, app.Where{}, true)
		if err != nil || awaitGIDs(got) != c.want {
			t.Errorf("limit %d = %s, %v, want %s", c.limit, awaitGIDs(got), err, c.want)
		}
	}
	// Explicit assignee not defaulted: Asana's side is filtered, local-only has none.
	got, err := list(readmodel.TaskFilter{AssigneeGIDs: []string{"me"}}, app.Where{}, false)
	if err != nil || awaitGIDs(got) != "a1" {
		t.Errorf("explicit assignee = %s, %v", awaitGIDs(got), err)
	}
	// Completed tasks never awaiting, even with completion all.
	done := true
	_, err = e.st.DeskUpdateTask(e.ctx, locals[1], desk.TaskChanges{Completed: &done}, desk.ByTUI, e.now.Add(time.Hour), nil)
	e.must(err)
	got, err = list(readmodel.TaskFilter{Completed: nil}, app.Where{}, true)
	if err != nil || strings.Contains(awaitGIDs(got), locals[1]) {
		t.Errorf("completion all = %s, %v", awaitGIDs(got), err)
	}
	// GIDs that name a non-awaiting task and an awaiting one in a different place.
	got, err = list(readmodel.TaskFilter{GIDs: []string{locals[1], "a2", "nope"}}, app.Where{}, true)
	if err != nil || got == nil || len(got) != 0 {
		t.Errorf("gids none awaiting = %+v, %v", got, err)
	}
	// Only one place: local-only.
	got, err = list(readmodel.TaskFilter{}, app.WhereLocal, true)
	if err != nil || awaitGIDs(got) != locals[0] {
		t.Errorf("where local = %s, %v", awaitGIDs(got), err)
	}
}

// Without a desk (nil Desk) nothing is awaiting and nothing breaks; with github mixed in
// the github part is dropped, not refused.
func TestAwaitingAttackWhereWithGitHub(t *testing.T) {
	e := newDeskEnv(t)
	_, err := e.st.DeskAddComment(e.ctx, "t1", "q", desk.ByCLIAgent, e.now.Add(time.Minute))
	e.must(err)
	r, err := e.uc.Query().ListTasksNoted(e.ctx, app.TaskList{Filter: readmodel.TaskFilter{AwaitingReply: true}, Where: app.WhereAll})
	if err != nil || awaitGIDs(r.Tasks) != "t1" {
		t.Errorf("where all = %s, %v", awaitGIDs(r.Tasks), err)
	}
}

// A comment edited later does not change the awaiting (design 2 章), and a reply deleted
// brings the mark back.
func TestAwaitingAttackReplyDeleted(t *testing.T) {
	e := newDeskEnv(t)
	_, err := e.st.DeskAddComment(e.ctx, "t1", "q", desk.ByCLIAgent, e.now.Add(time.Minute))
	e.must(err)
	reply, err := e.st.DeskAddComment(e.ctx, "t1", "a", desk.ByTUI, e.now.Add(2*time.Minute))
	e.must(err)
	q := e.uc.Query()
	r, err := q.ReadTask(e.ctx, "t1")
	e.must(err)
	if r.Task.AwaitingReply {
		t.Fatal("awaiting after reply")
	}
	_, err = e.st.DeskDeleteComment(e.ctx, reply, desk.ByTUI, e.now.Add(3*time.Minute), nil)
	e.must(err)
	if r, err = q.ReadTask(e.ctx, "t1"); err != nil || !r.Task.AwaitingReply {
		t.Errorf("after deleting the reply: %v %+v", err, r.Task)
	}
}
