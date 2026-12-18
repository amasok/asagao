package store

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/amasok/asagao/internal/asana"
	"github.com/amasok/asagao/internal/domain/desk"
	"github.com/amasok/asagao/internal/domain/outbox"
	"github.com/amasok/asagao/internal/readmodel"
)

// The dependencies of local-only tasks (Issue #296, openspec/changes/archive/2026-12-18-desk-assignee design.md
// 3 章, 10 章 5〜9).

func depTask(t *testing.T, s *Store, name, by string) string {
	t.Helper()
	g, err := s.DeskCreateTask(context.Background(), desk.NewTask{Name: name}, by, testNow)
	must(t, err)
	return g
}

// A link is written with its two sides, counted in the lists and shown by name; a
// dependency completed no longer counts.
func TestDeskDepsAddAndCount(t *testing.T) {
	ctx := context.Background()
	s := openDeskStore(t)
	a := depTask(t, s, "組み立てる", desk.ByTUI)
	b := depTask(t, s, "部品を買う", desk.ByTUI)
	later := testNow.Add(time.Minute)
	_, err := s.DeskUpdateTask(ctx, b, desk.TaskChanges{AddDependents: []string{a}}, desk.ByCLI, later, nil)
	must(t, err)
	deps, dependents, err := s.DeskDependencies(ctx, a)
	must(t, err)
	if !slices.Equal(depGIDs(deps), []string{b}) || len(dependents) != 0 || deps[0].Name != "部品を買う" {
		t.Fatalf("a: deps %+v dependents %+v", deps, dependents)
	}
	// the waiting side changed (design.md 3.4)
	r, err := s.DeskTaskRecord(ctx, a)
	must(t, err)
	if r.ChangedAt != deskTime(later) || r.ChangedBy != desk.ByCLI {
		t.Fatalf("a not touched: %q by %q", r.ChangedAt, r.ChangedBy)
	}
	da, err := s.DeskTask(ctx, a)
	must(t, err)
	if da.OpenDependencies != 1 || !slices.Equal(depGIDs(da.Dependencies), []string{b}) {
		t.Fatalf("a detail %+v deps %+v", da.TaskSummary, da.Dependencies)
	}
	list, err := s.DeskTasks(ctx, readmodel.TaskFilter{})
	must(t, err)
	for _, x := range list {
		if (x.GID == a && x.OpenDependencies != 1) || (x.GID == b && x.OpenDependents != 1) {
			t.Fatalf("counts %+v", x)
		}
	}
	_, err = s.DeskUpdateTask(ctx, b, desk.TaskChanges{Completed: ptr(true)}, desk.ByTUI, later, nil)
	must(t, err)
	da, err = s.DeskTask(ctx, a)
	must(t, err)
	if da.OpenDependencies != 0 {
		t.Fatalf("a still waits: %d", da.OpenDependencies)
	}
}

// What a link may not be: itself, a cycle (three steps), a task not local or gone, and a
// change refused writes none of its fields.
func TestDeskDepsRefused(t *testing.T) {
	ctx := context.Background()
	s := openDeskStore(t)
	a := depTask(t, s, "A", desk.ByTUI)
	b := depTask(t, s, "B", desk.ByTUI)
	c := depTask(t, s, "C", desk.ByTUI)
	_, err := s.DeskUpdateTask(ctx, a, desk.TaskChanges{AddDeps: []string{b}}, desk.ByTUI, testNow, nil)
	must(t, err)
	_, err = s.DeskUpdateTask(ctx, b, desk.TaskChanges{AddDeps: []string{c}}, desk.ByTUI, testNow, nil)
	must(t, err)
	for name, ch := range map[string]desk.TaskChanges{
		"self":       {AddDeps: []string{a}},
		"cycle":      {AddDependents: []string{c}},
		"asana gid":  {AddDeps: []string{"1234567890"}},
		"local:":     {AddDeps: []string{"local:abc"}},
		"missing":    {AddDeps: []string{"desk:0123456789abcdef"}},
		"self minus": {RemoveDeps: []string{a}},
	} {
		ch.Name = ptr("変えた")
		_, err := s.DeskUpdateTask(ctx, a, ch, aiBy, testNow, nil)
		if err == nil {
			t.Errorf("%s: no error", name)
		}
		r, err := s.DeskTaskRecord(ctx, a)
		must(t, err)
		if r.Name != "A" {
			t.Fatalf("%s: the name was written with a refused link", name)
		}
	}
	// the cycle is said as one
	if _, err := s.DeskUpdateTask(ctx, c, desk.TaskChanges{AddDeps: []string{a}}, desk.ByTUI, testNow, nil); !errors.Is(err, desk.ErrDependency) {
		t.Fatalf("cycle: %v", err)
	}
	deps, _, err := s.DeskDependencies(ctx, c)
	must(t, err)
	if len(deps) != 0 {
		t.Fatalf("c got %+v", deps)
	}
}

// At most desk.MaxDependencies links a task, both ways counted.
func TestDeskDepsLimit(t *testing.T) {
	ctx := context.Background()
	s := openDeskStore(t)
	a := depTask(t, s, "多い", desk.ByTUI)
	var others []string
	for i := range desk.MaxDependencies {
		others = append(others, depTask(t, s, fmt.Sprintf("前提 %d", i), desk.ByTUI))
	}
	_, err := s.DeskUpdateTask(ctx, a, desk.TaskChanges{AddDeps: others[:20]}, desk.ByTUI, testNow, nil)
	must(t, err)
	_, err = s.DeskUpdateTask(ctx, a, desk.TaskChanges{AddDependents: others[20:]}, desk.ByTUI, testNow, nil)
	must(t, err)
	one := depTask(t, s, "31 件目", desk.ByTUI)
	if _, err := s.DeskUpdateTask(ctx, a, desk.TaskChanges{AddDeps: []string{one}}, desk.ByTUI, testNow, nil); !errors.Is(err, desk.ErrDependency) {
		t.Fatalf("the 31st: %v", err)
	}
	if _, err := s.DeskUpdateTask(ctx, one, desk.TaskChanges{AddDependents: []string{a}}, desk.ByTUI, testNow, nil); !errors.Is(err, desk.ErrDependency) {
		t.Fatalf("the 31st from the other side: %v", err)
	}
	// a remove and an add in one change: the remove first
	if _, err := s.DeskUpdateTask(ctx, a, desk.TaskChanges{RemoveDeps: others[:1], AddDeps: []string{one}}, desk.ByTUI, testNow, nil); err != nil {
		t.Fatalf("replace at the limit: %v", err)
	}
}

// An agent may not take the user's task off as a dependency until it is done
// (design.md 4.2); the user may.
func TestDeskDepsProtected(t *testing.T) {
	ctx := context.Background()
	s := openDeskStore(t)
	waiting := depTask(t, s, "AI の作業", aiBy)
	mine := depTask(t, s, "確かめる", desk.ByTUI)
	_, err := s.DeskUpdateTask(ctx, waiting, desk.TaskChanges{AddDeps: []string{mine}}, aiBy, testNow, nil)
	must(t, err)
	for _, c := range []struct {
		g  string
		ch desk.TaskChanges
	}{
		{waiting, desk.TaskChanges{RemoveDeps: []string{mine}}},
		{mine, desk.TaskChanges{RemoveDependents: []string{waiting}}},
	} {
		if _, err := s.DeskUpdateTask(ctx, c.g, c.ch, aiBy, testNow, nil); !errors.Is(err, desk.ErrProtected) {
			t.Fatalf("agent removed it: %v", err)
		}
	}
	_, err = s.DeskUpdateTask(ctx, mine, desk.TaskChanges{Completed: ptr(true)}, desk.ByTUI, testNow, nil)
	must(t, err)
	_, err = s.DeskUpdateTask(ctx, waiting, desk.TaskChanges{RemoveDeps: []string{mine}}, aiBy, testNow, nil)
	must(t, err)
	// the user removes a link of an incomplete task
	_, err = s.DeskUpdateTask(ctx, mine, desk.TaskChanges{Completed: ptr(false), AddDependents: []string{waiting}}, desk.ByTUI, testNow, nil)
	must(t, err)
	_, err = s.DeskUpdateTask(ctx, waiting, desk.TaskChanges{RemoveDeps: []string{mine}}, desk.ByTUI, testNow, nil)
	must(t, err)
}

// An agent may not end the wait from the waiting side either: while its task waits on the
// user's incomplete task, it may not complete, delete or send it (design.md 4.2). The
// error names the dependency; the user may; once the user's task is done, the agent may.
func TestDeskDepsWaiterHeldByProtected(t *testing.T) {
	ctx := context.Background()
	s := newTestStore(t)
	waiting := depTask(t, s, "AI の作業", aiBy)
	sub, err := s.DeskCreateTask(ctx, desk.NewTask{Name: "AI の子", ParentGID: waiting}, aiBy, testNow)
	must(t, err)
	mine := depTask(t, s, "利用者の確認", desk.ByTUI)
	other := depTask(t, s, "AI の前提", aiBy) // an agent's dependency holds nothing
	_, err = s.DeskUpdateTask(ctx, waiting, desk.TaskChanges{AddDeps: []string{mine, other}}, aiBy, testNow, nil)
	must(t, err)
	_, err = s.DeskUpdateTask(ctx, sub, desk.TaskChanges{AddDeps: []string{mine}}, aiBy, testNow, nil)
	must(t, err)
	held := func(what string, err error) {
		t.Helper()
		if !errors.Is(err, desk.ErrProtected) || !strings.Contains(err.Error(), "利用者の確認") {
			t.Errorf("%s: %v", what, err)
		}
	}
	_, err = s.DeskUpdateTask(ctx, waiting, desk.TaskChanges{Completed: ptr(true)}, aiBy, testNow, nil)
	held("complete", err)
	_, err = s.DeskDeleteTask(ctx, waiting, aiBy, testNow, nil)
	held("delete", err)
	_, err = s.DeskSendTask(ctx, sendInput(waiting), aiBy, testNow)
	held("send", err)
	held("dry run", s.DeskCheckAgentSend(ctx, aiBy, []string{waiting}, true, ""))
	_, err = s.DeskDeleteTask(ctx, sub, aiBy, testNow, nil)
	held("delete the subtask", err)
	// a parent not waiting: its delete and its send take the waiting subtask too
	parent := depTask(t, s, "待たない親", aiBy)
	child, err := s.DeskCreateTask(ctx, desk.NewTask{Name: "待つ子", ParentGID: parent}, aiBy, testNow)
	must(t, err)
	_, err = s.DeskUpdateTask(ctx, child, desk.TaskChanges{AddDeps: []string{mine}}, aiBy, testNow, nil)
	must(t, err)
	_, err = s.DeskDeleteTask(ctx, parent, aiBy, testNow, nil)
	held("delete the parent", err)
	_, err = s.DeskSendTask(ctx, sendInput(parent), aiBy, testNow)
	held("send the parent with its subtasks", err)
	// waiting on an agent's task, or on the user's task done or sent, holds nothing
	free := depTask(t, s, "AI だけを待つ", aiBy)
	_, err = s.DeskUpdateTask(ctx, free, desk.TaskChanges{AddDeps: []string{other}}, aiBy, testNow, nil)
	must(t, err)
	_, err = s.DeskUpdateTask(ctx, free, desk.TaskChanges{Completed: ptr(true)}, aiBy, testNow, nil)
	must(t, err)
	sentMine := depTask(t, s, "上げた利用者の", desk.ByTUI)
	onSent := depTask(t, s, "上げたものを待つ", aiBy)
	_, err = s.DeskUpdateTask(ctx, onSent, desk.TaskChanges{AddDeps: []string{sentMine}}, aiBy, testNow, nil)
	must(t, err)
	res, err := s.DeskSendTask(ctx, sendInput(sentMine), desk.ByTUI, testNow)
	must(t, err)
	_, err = s.db.ExecContext(ctx, "DELETE FROM outbox")
	must(t, err)
	must(t, recordResultDB(ctx, s, resultPrefixTask, res.TaskGID, "777"))
	_, err = s.SettleDeskSends(ctx, testNow.Add(time.Hour))
	must(t, err)
	_, err = s.DeskUpdateTask(ctx, onSent, desk.TaskChanges{Completed: ptr(true)}, aiBy, testNow, nil)
	must(t, err)
	r, err := s.DeskTaskRecord(ctx, waiting)
	must(t, err)
	if r.Completed {
		t.Fatal("completed by the agent")
	}
	// the user may; and once the user's task is done, so may the agent
	_, err = s.DeskUpdateTask(ctx, mine, desk.TaskChanges{Completed: ptr(true)}, desk.ByTUI, testNow, nil)
	must(t, err)
	_, err = s.DeskUpdateTask(ctx, waiting, desk.TaskChanges{Completed: ptr(true)}, aiBy, testNow, nil)
	must(t, err)
	_, err = s.DeskDeleteTask(ctx, sub, aiBy, testNow, nil)
	must(t, err)
	_, err = s.DeskUpdateTask(ctx, mine, desk.TaskChanges{Completed: ptr(false)}, desk.ByTUI, testNow, nil)
	must(t, err)
	// a completed waiting task waits on nothing: the agent may delete it
	_, err = s.DeskDeleteTask(ctx, waiting, aiBy, testNow, nil)
	must(t, err)
	w2 := depTask(t, s, "人の作業", desk.ByTUI)
	_, err = s.DeskUpdateTask(ctx, w2, desk.TaskChanges{AddDeps: []string{mine}}, desk.ByTUI, testNow, nil)
	must(t, err)
	_, err = s.DeskUpdateTask(ctx, w2, desk.TaskChanges{Completed: ptr(true)}, desk.ByCLI, testNow, nil)
	must(t, err)
}

// blocked, blocking and blocking_agent (design.md 5.2).
func TestDeskDepsFilters(t *testing.T) {
	ctx := context.Background()
	s := openDeskStore(t)
	agentTask := depTask(t, s, "AI 待ち", aiBy)
	myTask := depTask(t, s, "自分の待ち", desk.ByTUI)
	dep1 := depTask(t, s, "前提 1", desk.ByTUI)
	dep2 := depTask(t, s, "前提 2", desk.ByTUI)
	free := depTask(t, s, "関係ない", desk.ByTUI)
	_, err := s.DeskUpdateTask(ctx, agentTask, desk.TaskChanges{AddDeps: []string{dep1}}, aiBy, testNow, nil)
	must(t, err)
	_, err = s.DeskUpdateTask(ctx, myTask, desk.TaskChanges{AddDeps: []string{dep2}}, desk.ByTUI, testNow, nil)
	must(t, err)
	names := func(f readmodel.TaskFilter) []string {
		ts, err := s.DeskTasks(ctx, f)
		must(t, err)
		var out []string
		for _, x := range ts {
			out = append(out, x.GID)
		}
		slices.Sort(out)
		return out
	}
	sorted := func(gs ...string) []string { slices.Sort(gs); return gs }
	if got := names(readmodel.TaskFilter{Blocked: true}); !slices.Equal(got, sorted(agentTask, myTask)) {
		t.Errorf("blocked %v", got)
	}
	if got := names(readmodel.TaskFilter{Blocking: true}); !slices.Equal(got, sorted(dep1, dep2)) {
		t.Errorf("blocking %v", got)
	}
	if got := names(readmodel.TaskFilter{BlockingAgent: true}); !slices.Equal(got, []string{dep1}) {
		t.Errorf("blocking_agent %v", got)
	}
	// A done dependency keeps no one waiting, even in a list with the completed (--all).
	_, err = s.DeskUpdateTask(ctx, dep1, desk.TaskChanges{Completed: ptr(true)}, desk.ByTUI, testNow, nil)
	must(t, err)
	if got := names(readmodel.TaskFilter{Blocking: true}); !slices.Equal(got, []string{dep2}) { // (Completed nil: all)
		t.Errorf("blocking after dep1 done: %v", got)
	}
	if got := names(readmodel.TaskFilter{BlockingAgent: true}); len(got) != 0 {
		t.Errorf("blocking_agent after dep1 done: %v", got)
	}
	_ = free
}

// A delete takes the links with it and its backup puts them back (design.md 3.5).
func TestDeskDepsDeleteRestore(t *testing.T) {
	ctx := context.Background()
	s := openDeskStore(t)
	a := depTask(t, s, "待つ", desk.ByTUI)
	b := depTask(t, s, "前提", desk.ByTUI)
	_, err := s.DeskUpdateTask(ctx, a, desk.TaskChanges{AddDeps: []string{b}}, desk.ByTUI, testNow, nil)
	must(t, err)
	rows, err := s.DeskDeleteTask(ctx, b, desk.ByTUI, testNow, nil)
	must(t, err)
	if len(rows.Deps) != 1 {
		t.Fatalf("kept %+v", rows.Deps)
	}
	var n int
	must(t, s.db.QueryRowContext(ctx, "SELECT count(*) FROM desk_task_deps").Scan(&n))
	if n != 0 {
		t.Fatalf("%d links left", n)
	}
	out, err := s.DeskRestore(ctx, rows, desk.ByTUI, testNow)
	must(t, err)
	deps, _, err := s.DeskDependencies(ctx, a)
	must(t, err)
	if !slices.Equal(depGIDs(deps), []string{b}) || out.DepsDropped != 0 {
		t.Fatalf("restored %+v dropped %d", deps, out.DepsDropped)
	}
}

// A backup edited to add a link between tasks it does not restore, or a cycle, has them
// dropped, not written.
func TestDeskDepsRestoreDropsForeign(t *testing.T) {
	ctx := context.Background()
	s := openDeskStore(t)
	a := depTask(t, s, "A", desk.ByTUI)
	b := depTask(t, s, "B", desk.ByTUI)
	c := depTask(t, s, "C", desk.ByTUI)
	_, err := s.DeskUpdateTask(ctx, a, desk.TaskChanges{AddDeps: []string{b}}, desk.ByTUI, testNow, nil)
	must(t, err)
	rows, err := s.DeskDeleteTask(ctx, c, desk.ByTUI, testNow, nil)
	must(t, err)
	rows.Deps = append(rows.Deps,
		readmodel.DeskDepRow{TaskGID: b, DependencyGID: a}, // neither restored
		readmodel.DeskDepRow{TaskGID: c, DependencyGID: c}, // itself
	)
	out, err := s.DeskRestore(ctx, rows, desk.ByTUI, testNow)
	must(t, err)
	if out.DepsDropped != 2 {
		t.Fatalf("dropped %d", out.DepsDropped)
	}
	var n int
	must(t, s.db.QueryRowContext(ctx, "SELECT count(*) FROM desk_task_deps").Scan(&n))
	if n != 1 {
		t.Fatalf("%d links", n)
	}
}

// A dependency sent to Asana is done when the cache has it completed; not in the cache, it
// is not done and says so (design.md 3.3・5.4).
func TestDeskDepsSentDependencyDoneInCache(t *testing.T) {
	ctx := context.Background()
	s := newTestStore(t)
	waiting, err := s.DeskCreateTask(ctx, desk.NewTask{Name: "待つ"}, desk.ByTUI, testNow)
	must(t, err)
	dep, err := s.DeskCreateTask(ctx, desk.NewTask{Name: "上げる前提"}, desk.ByTUI, testNow)
	must(t, err)
	_, err = s.DeskUpdateTask(ctx, waiting, desk.TaskChanges{AddDeps: []string{dep}}, desk.ByTUI, testNow, nil)
	must(t, err)
	res, err := s.DeskSendTask(ctx, sendInput(dep), desk.ByTUI, testNow)
	must(t, err)
	if len(res.DependenciesSent) != 0 {
		t.Fatalf("a one-sided link queued: %+v", res.DependenciesSent)
	}
	_, err = s.db.ExecContext(ctx, "DELETE FROM outbox")
	must(t, err)
	must(t, recordResultDB(ctx, s, resultPrefixTask, res.TaskGID, "12345"))
	_, err = s.SettleDeskSends(ctx, testNow.Add(time.Hour))
	must(t, err)
	open := func() (int, readmodel.DependencyView) {
		d, err := s.DeskTask(ctx, waiting)
		must(t, err)
		if len(d.Dependencies) != 1 {
			t.Fatalf("deps %+v", d.Dependencies)
		}
		return d.OpenDependencies, d.Dependencies[0]
	}
	if n, v := open(); n != 1 || !v.NotInCache || v.SentTo != "12345" || v.Completed {
		t.Fatalf("not in the cache: %d %+v", n, v)
	}
	must(t, s.UpsertTasks(ctx, []asana.Task{{GID: "12345", Name: "上げる前提"}}))
	if n, v := open(); n != 1 || v.NotInCache || v.Completed {
		t.Fatalf("incomplete in the cache: %d %+v", n, v)
	}
	must(t, s.UpsertTasks(ctx, []asana.Task{{GID: "12345", Name: "上げる前提", Completed: true}}))
	if n, v := open(); n != 0 || !v.Completed {
		t.Fatalf("completed in the cache: %d %+v", n, v)
	}
}

// blocked narrows Asana's tasks too: those waiting on a dependency not completed.
func TestDeskDepsBlockedAsana(t *testing.T) {
	ctx := context.Background()
	s := newTestStore(t)
	must(t, s.UpsertTasks(ctx, []asana.Task{{GID: "t1", Name: "待つ"}, {GID: "t2", Name: "前提"}, {GID: "t3", Name: "関係ない"}}))
	must(t, s.SetDependencyLocal(ctx, "t1", "t2", true, testNow))
	got, err := s.ListTasks(ctx, readmodel.TaskFilter{Blocked: true})
	must(t, err)
	if len(got) != 1 || got[0].GID != "t1" {
		t.Fatalf("blocked %+v", got)
	}
	must(t, s.UpsertTasks(ctx, []asana.Task{{GID: "t2", Name: "前提", Completed: true}}))
	got, err = s.ListTasks(ctx, readmodel.TaskFilter{Blocked: true})
	must(t, err)
	if len(got) != 0 {
		t.Fatalf("blocked after done %+v", got)
	}
	for _, f := range []readmodel.TaskFilter{{Blocking: true}, {BlockingAgent: true}} {
		if got, err := s.ListTasks(ctx, f); err != nil || len(got) != 0 {
			t.Errorf("%+v listed Asana's %+v %v", f, got, err)
		}
	}
}

// A link moves the desk's rev on, as any write does (design.md 3.4).
func TestDeskDepsMoveRev(t *testing.T) {
	ctx := context.Background()
	s := openDeskStore(t)
	a := depTask(t, s, "A", desk.ByTUI)
	b := depTask(t, s, "B", desk.ByTUI)
	before, err := s.DeskRev(ctx)
	must(t, err)
	_, err = s.DeskUpdateTask(ctx, b, desk.TaskChanges{AddDependents: []string{a}}, desk.ByTUI, testNow, nil)
	must(t, err)
	after, err := s.DeskRev(ctx)
	must(t, err)
	if after <= before {
		t.Fatalf("rev %d -> %d", before, after)
	}
}

// A send with both sides queues an add_dependency after the creates; a link to a task
// left on the desk stays (design-send.md 6.2).
func TestDeskDepsSendQueues(t *testing.T) {
	ctx := context.Background()
	s := newTestStore(t)
	top, err := s.DeskCreateTask(ctx, desk.NewTask{Name: "親"}, desk.ByTUI, testNow)
	must(t, err)
	sub, err := s.DeskCreateTask(ctx, desk.NewTask{Name: "子", ParentGID: top}, desk.ByTUI, testNow)
	must(t, err)
	stay, err := s.DeskCreateTask(ctx, desk.NewTask{Name: "残る"}, desk.ByTUI, testNow)
	must(t, err)
	_, err = s.DeskUpdateTask(ctx, top, desk.TaskChanges{AddDeps: []string{sub, stay}}, desk.ByTUI, testNow, nil)
	must(t, err)
	res, err := s.DeskSendTask(ctx, sendInput(top), desk.ByTUI, testNow)
	must(t, err)
	if len(res.DependenciesSent) != 1 || res.DependenciesSent[0].DependencyGID != sub {
		t.Fatalf("sent %+v", res.DependenciesSent)
	}
	ops, err := s.ListOps(ctx)
	must(t, err)
	var deps []Op
	lastCreate := -1
	for i, op := range ops {
		switch op.Kind {
		case OpAddDependency:
			deps = append(deps, op)
			if lastCreate > i {
				t.Fatalf("the dependency before a create: %+v", ops)
			}
		case OpCreateTask:
			lastCreate = i
		}
	}
	if len(deps) != 1 {
		t.Fatalf("queued %+v", deps)
	}
	p, err := outbox.PayloadOf[outbox.Dependency](deps[0])
	must(t, err)
	if p.Dependency == "" || deps[0].TaskGID == "" {
		t.Fatalf("payload %+v op %+v", p, deps[0])
	}
	// the links stay on the desk
	rows, err := s.DeskDepRows(ctx, []string{top})
	must(t, err)
	if len(rows) != 2 {
		t.Fatalf("links %+v", rows)
	}
}
