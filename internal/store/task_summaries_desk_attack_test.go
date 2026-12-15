package store

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/amasok/asagao/internal/app"
	"github.com/amasok/asagao/internal/asana"
	"github.com/amasok/asagao/internal/domain/desk"
	"github.com/amasok/asagao/internal/readmodel"
)

// Attacks on TaskSummaries / GitHubLinkedTasks reading desk tasks (Issue #263 段 2).

// Many gids (over the 500 of a chunk), Asana and desk mixed: every one on the desk or
// cached is found once; those sent, deleted or unknown are not.
func TestAttackTaskSummariesDeskManyMixed(t *testing.T) {
	ctx := context.Background()
	s, first := deskForLinks(t)
	p := deskProjectAny(t, s)
	gids := []string{first}
	for i := 0; i < 1100; i++ {
		g, err := s.DeskCreateTask(ctx, desk.NewTask{ProjectGID: p, Name: fmt.Sprintf("d%d", i)}, desk.ByTUI, testNow)
		must(t, err)
		gids = append(gids, g)
	}
	var tasks []asana.Task
	for i := 0; i < 700; i++ {
		g := fmt.Sprintf("9%04d", i)
		tasks = append(tasks, asana.Task{GID: g, Name: "a" + g})
		gids = append(gids, g)
	}
	must(t, s.UpsertTasks(ctx, tasks))
	sent := gids[5]
	sendDeskToAsana(t, s, sent, "888")
	gone := gids[900]
	_, err := s.DeskDeleteTask(ctx, gone, desk.ByTUI, testNow, func(readmodel.DeskRows) error { return nil })
	must(t, err)
	// interleave the Asana ones with the desk ones and add unknowns and duplicates
	mixed := []string{"desk:ffffffffffffffff", "123456789", "desk:" + strings.Repeat("0", 16)}
	for i := range gids {
		mixed = append(mixed, gids[len(gids)-1-i])
	}
	mixed = append(mixed, first, "9"+"0001")
	sums, err := s.TaskSummaries(ctx, mixed)
	must(t, err)
	want := 1 + 1100 - 2 + 700 // the first, the desk ones but the sent and the deleted, the Asana ones
	if len(sums) != want {
		t.Fatalf("%d summaries, want %d", len(sums), want)
	}
	for _, g := range []string{sent, gone, "desk:ffffffffffffffff", "123456789"} {
		if _, ok := sums[g]; ok {
			t.Errorf("%s is among the summaries", g)
		}
	}
	for i := 0; i < 700; i += 233 {
		g := fmt.Sprintf("9%04d", i)
		if sums[g].Name != "a"+g || sums[g].Place.IsDesk() {
			t.Errorf("%s: %+v", g, sums[g])
		}
	}
	if v := sums[first]; v.Name != "PR を結ぶ" || !v.Place.IsDesk() {
		t.Errorf("first: %+v", v)
	}
	// the input is not changed
	if mixed[0] != "desk:ffffffffffffffff" || mixed[1] != "123456789" {
		t.Errorf("the input was rewritten: %v", mixed[:3])
	}
	// none at all
	if m, err := s.TaskSummaries(ctx, nil); err != nil || len(m) != 0 {
		t.Errorf("nil: %v %v", m, err)
	}
	if m, err := s.TaskSummaries(ctx, []string{"desk:"}); err != nil || len(m) != 0 {
		t.Errorf("bare desk: %v %v", m, err)
	}
}

// A desk task's name with a control character comes out of TaskSummaries without it (the
// CLI and the MCP print it).
func TestAttackTaskSummariesDeskNameControl(t *testing.T) {
	ctx := context.Background()
	s, _ := deskForLinks(t)
	g := newDeskTask(t, s, "x\x1b]0;owned\x07y\x1b[2Jz")
	sums, err := s.TaskSummaries(ctx, []string{g})
	must(t, err)
	if n := sums[g].Name; strings.ContainsAny(n, "\x1b\x07") {
		t.Errorf("a control character in the name %q", n)
	}
	// a name written straight into the table (not through the create) is cleaned as well
	_, err = s.db.ExecContext(ctx, "UPDATE desk_tasks SET name = ? WHERE gid = ?", "p\x1b[31mq\x07", g)
	must(t, err)
	sums, err = s.TaskSummaries(ctx, []string{g})
	must(t, err)
	if n := sums[g].Name; strings.ContainsAny(n, "\x1b\x07") {
		t.Errorf("a control character in the stored name %q", n)
	}
}

// pr show's tasks: only desk tasks on the desk, those sent (to Asana or GitHub) and
// deleted are not, and linking again after a restore brings it back.
func TestAttackGitHubLinkedTasksDeskStates(t *testing.T) {
	ctx := context.Background()
	s, a := deskForLinks(t)
	toAsana := newDeskTask(t, s, "Asana へ")
	toGitHub := newDeskTask(t, s, "GitHub へ")
	deleted := newDeskTask(t, s, "消す")
	saveDeskPull(t, s, "PR_a")
	for _, g := range []string{a, toAsana, toGitHub, deleted} {
		must(t, s.SetPullLink(ctx, readmodel.ManualLink{Pull: "gh:PR_a", Task: g, Actor: "tui"}, ghNow))
	}
	sendDeskToAsana(t, s, toAsana, "777")
	_, err := s.db.ExecContext(ctx, `INSERT INTO item_links(kind, src_place, src_id, dst_place, dst_id, state)
		VALUES('sent', 'desk', ?, 'github', 'gh:PVTI_x', 'done')`, toGitHub)
	must(t, err)
	_, err = s.DeskDeleteTask(ctx, deleted, desk.ByTUI, testNow, func(readmodel.DeskRows) error { return nil })
	must(t, err)
	tasks, err := s.GitHubLinkedTasks(ctx, "gh:PR_a")
	must(t, err)
	for _, g := range []string{toAsana, toGitHub, deleted} {
		for _, got := range tasks {
			if got == g {
				t.Errorf("%s among the linked tasks %v", g, tasks)
			}
		}
	}
	found := false
	for _, got := range tasks {
		found = found || got == a
	}
	if !found {
		t.Errorf("the desk task is not among %v", tasks)
	}
	// whatever is asked for, the names of those not on the desk are not given
	sums, err := s.TaskSummaries(ctx, tasks)
	must(t, err)
	for _, g := range []string{toGitHub, deleted, toAsana} {
		if _, ok := sums[g]; ok {
			t.Errorf("a name for %s: %+v", g, sums[g])
		}
	}
}

// A desk task never gets pr_field_mismatch, even when the cache holds a PR field value
// for its gid and a pull request is linked (the field is an Asana task's).
func TestAttackDeskNoFieldMismatch(t *testing.T) {
	ctx := context.Background()
	s, a := deskForLinks(t)
	saveDeskPull(t, s, "PR_a")
	must(t, s.SetPullLink(ctx, readmodel.ManualLink{Pull: "gh:PR_a", Task: a, Actor: "tui"}, ghNow))
	_, err := s.db.ExecContext(ctx, `INSERT INTO custom_fields(gid, name, type) VALUES('901','PR','text')`)
	must(t, err)
	_, err = s.db.ExecContext(ctx, `INSERT INTO tasks(gid, name) VALUES(?, 'x')`, a)
	must(t, err)
	_, err = s.db.ExecContext(ctx, `INSERT INTO task_custom_fields(task_gid, field_gid, position, value) VALUES(?, '901', 0, '"o/r#9"')`, a)
	must(t, err)
	_, err = s.LoginGitHub(ctx)
	must(t, err)
	v, err := app.Query{Pulls: s}.PullsOfTask(ctx, a)
	must(t, err)
	if v.FieldMismatch != nil {
		t.Errorf("a field mismatch on a desk task: %+v", v.FieldMismatch)
	}
	tasks := []readmodel.TaskSummary{{GID: a}}
	must(t, app.Query{Pulls: s}.FillPRFieldMismatch(ctx, tasks))
	if tasks[0].PRFieldMismatch != nil {
		t.Errorf("FillPRFieldMismatch on a desk task: %+v", tasks[0].PRFieldMismatch)
	}
}
