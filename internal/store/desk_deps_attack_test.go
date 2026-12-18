package store

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/amasok/asagao/internal/domain/desk"
	"github.com/amasok/asagao/internal/readmodel"
)

// Attacks on the dependencies of local-only tasks (Issue #296 段 2, design.md 3・4・5.4・10 章):
// what a change that is refused must not leave behind, the limits, the cycle check's
// bounds, who may take a link off, a hostile backup, and the links of a send.

func depCount(t *testing.T, s *Store) int {
	t.Helper()
	var n int
	must(t, s.db.QueryRowContext(context.Background(), "SELECT count(*) FROM desk_task_deps").Scan(&n))
	return n
}

func hasControl(s string) bool {
	return strings.ContainsFunc(s, func(r rune) bool { return r < 0x20 || r == 0x7f })
}

// AddDeps and AddDependents naming the same task: the second is a cycle with the first.
func TestAttackDepsBothSidesSameGID(t *testing.T) {
	ctx := context.Background()
	s := openDeskStore(t)
	a := depTask(t, s, "A", desk.ByTUI)
	b := depTask(t, s, "B", desk.ByTUI)
	_, err := s.DeskUpdateTask(ctx, a, desk.TaskChanges{Name: ptr("変えた"), AddDeps: []string{b}, AddDependents: []string{b}}, desk.ByTUI, testNow, nil)
	if !errors.Is(err, desk.ErrDependency) {
		t.Fatalf("a depends on b and b depends on a: %v", err)
	}
	if n := depCount(t, s); n != 0 {
		t.Fatalf("%d links written by a refused change", n)
	}
	if r, _ := s.DeskTaskRecord(ctx, a); r.Name != "A" {
		t.Fatalf("name written: %q", r.Name)
	}
	// the same in the other order of the lists is the same (lists are fixed: deps first)
	_, err = s.DeskUpdateTask(ctx, a, desk.TaskChanges{AddDependents: []string{b}, AddDeps: []string{b}}, desk.ByTUI, testNow, nil)
	if !errors.Is(err, desk.ErrDependency) {
		t.Fatalf("other order: %v", err)
	}
}

// The same gid many times is one link; a remove and an add of one link in one change leaves it.
func TestAttackDepsRepeatedGID(t *testing.T) {
	ctx := context.Background()
	s := openDeskStore(t)
	a := depTask(t, s, "A", desk.ByTUI)
	b := depTask(t, s, "B", desk.ByTUI)
	_, err := s.DeskUpdateTask(ctx, a, desk.TaskChanges{AddDeps: []string{b, b, b, b, b}}, desk.ByTUI, testNow, nil)
	must(t, err)
	if n := depCount(t, s); n != 1 {
		t.Fatalf("%d links", n)
	}
	_, err = s.DeskUpdateTask(ctx, a, desk.TaskChanges{RemoveDeps: []string{b}, AddDeps: []string{b}}, desk.ByTUI, testNow, nil)
	must(t, err)
	if n := depCount(t, s); n != 1 {
		t.Fatalf("after remove+add: %d links", n)
	}
	// 30 copies of one gid count as one link, not as 30 against the limit
	hub := depTask(t, s, "ハブ", desk.ByTUI)
	_, err = s.DeskUpdateTask(ctx, hub, desk.TaskChanges{AddDeps: slices.Repeat([]string{b}, desk.MaxDependencies)}, desk.ByTUI, testNow, nil)
	must(t, err)
	if n := depCount(t, s); n != 2 {
		t.Fatalf("%d links", n)
	}
}

// A change refused after some of its links went in writes none of them, nor the fields, nor
// moves the rev.
func TestAttackDepsRefusedWritesNothing(t *testing.T) {
	ctx := context.Background()
	s := openDeskStore(t)
	a := depTask(t, s, "A", desk.ByTUI)
	b := depTask(t, s, "B", desk.ByTUI)
	c := depTask(t, s, "C", desk.ByTUI)
	rev0, err := s.DeskRev(ctx)
	must(t, err)
	before, err := s.DeskTaskRecord(ctx, a)
	must(t, err)
	for name, ch := range map[string]desk.TaskChanges{
		"second is missing":  {AddDeps: []string{b, "desk:0123456789abcdef"}},
		"third is a cycle":   {AddDeps: []string{b}, AddDependents: []string{a}},
		"dependents refused": {AddDependents: []string{c}, AddDeps: []string{a}},
		"remove is self":     {AddDeps: []string{b}, RemoveDependents: []string{a}},
	} {
		ch.Name, ch.Completed = ptr("変えた"), ptr(true)
		if _, err := s.DeskUpdateTask(ctx, a, ch, desk.ByTUI, testNow.Add(5), nil); err == nil {
			t.Fatalf("%s: no error", name)
		}
		if n := depCount(t, s); n != 0 {
			t.Fatalf("%s: %d links written", name, n)
		}
		r, err := s.DeskTaskRecord(ctx, a)
		must(t, err)
		if r.Name != before.Name || r.Completed || r.ChangedAt != before.ChangedAt {
			t.Fatalf("%s: task written %+v", name, r)
		}
		if rev, _ := s.DeskRev(ctx); rev != rev0 {
			t.Fatalf("%s: rev moved %d -> %d", name, rev0, rev)
		}
	}
}

// The 30th link of the other task refused after the first links of the change went in:
// none stay.
func TestAttackDepsLimitHitMidChange(t *testing.T) {
	ctx := context.Background()
	s := openDeskStore(t)
	full := depTask(t, s, "満杯", desk.ByTUI)
	for i := range desk.MaxDependencies {
		x := depTask(t, s, fmt.Sprintf("x%d", i), desk.ByTUI)
		_, err := s.DeskUpdateTask(ctx, full, desk.TaskChanges{AddDeps: []string{x}}, desk.ByTUI, testNow, nil)
		must(t, err)
	}
	a := depTask(t, s, "A", desk.ByTUI)
	b := depTask(t, s, "B", desk.ByTUI)
	before := depCount(t, s)
	_, err := s.DeskUpdateTask(ctx, a, desk.TaskChanges{AddDeps: []string{b}, AddDependents: []string{full}}, desk.ByTUI, testNow, nil)
	if !errors.Is(err, desk.ErrDependency) {
		t.Fatalf("limit of the other side: %v", err)
	}
	if depCount(t, s) != before {
		t.Fatalf("links left by the refused change")
	}
	// a link already there at the limit is not a 31st
	x0 := func() string {
		deps, _, err := s.DeskDependencies(ctx, full)
		must(t, err)
		return deps[0].GID
	}()
	_, err = s.DeskUpdateTask(ctx, full, desk.TaskChanges{AddDeps: []string{x0}}, desk.ByTUI, testNow, nil)
	must(t, err)
	// removing the one it does not have, at the limit, changes nothing
	_, err = s.DeskUpdateTask(ctx, full, desk.TaskChanges{RemoveDeps: []string{b}}, desk.ByTUI, testNow, nil)
	must(t, err)
}

// The cycle check stops past desk.MaxDependencyWalk tasks and refuses the link; a long chain
// under it still finds its cycle.
func TestAttackDepsCycleWalkBounds(t *testing.T) {
	ctx := context.Background()
	s := openDeskStore(t)
	a := depTask(t, s, "A", desk.ByTUI)
	b := depTask(t, s, "B", desk.ByTUI)
	n := desk.MaxDependencyWalk + 5
	_, err := s.db.ExecContext(ctx, `WITH RECURSIVE n(i) AS (SELECT 1 UNION ALL SELECT i+1 FROM n WHERE i < ?1)
		INSERT INTO desk_task_deps(task_gid, dependency_gid, created_at, created_by)
		SELECT 'desk:f' || printf('%015d', i), 'desk:f' || printf('%015d', i+1), '', '' FROM n`, n)
	must(t, err)
	_, err = s.db.ExecContext(ctx, "INSERT INTO desk_task_deps(task_gid, dependency_gid) VALUES(?, 'desk:f000000000000001')", b)
	must(t, err)
	before := depCount(t, s)
	_, err = s.DeskUpdateTask(ctx, a, desk.TaskChanges{AddDeps: []string{b}}, desk.ByTUI, testNow, nil)
	if !errors.Is(err, desk.ErrDependency) {
		t.Fatalf("a chain past the walk limit: %v", err)
	}
	if depCount(t, s) != before {
		t.Fatalf("link written")
	}

	// 300 real tasks in a chain: closing it is a cycle
	s2 := openDeskStore(t)
	var chain []string
	for i := range 300 {
		chain = append(chain, depTask(t, s2, fmt.Sprintf("t%d", i), desk.ByTUI))
	}
	for i := 0; i+1 < len(chain); i++ {
		_, err := s2.db.ExecContext(ctx, "INSERT INTO desk_task_deps(task_gid, dependency_gid) VALUES(?, ?)", chain[i], chain[i+1])
		must(t, err)
	}
	_, err = s2.DeskUpdateTask(ctx, chain[len(chain)-1], desk.TaskChanges{AddDeps: []string{chain[0]}}, desk.ByTUI, testNow, nil)
	if !errors.Is(err, desk.ErrDependency) {
		t.Fatalf("closing the chain: %v", err)
	}
	_, err = s2.DeskUpdateTask(ctx, chain[0], desk.TaskChanges{AddDependents: []string{chain[len(chain)-1]}}, desk.ByTUI, testNow, nil)
	if !errors.Is(err, desk.ErrDependency) {
		t.Fatalf("closing the chain by a dependent: %v", err)
	}
	// a diamond is no cycle
	d1, d2 := depTask(t, s2, "d1", desk.ByTUI), depTask(t, s2, "d2", desk.ByTUI)
	top, bottom := depTask(t, s2, "top", desk.ByTUI), depTask(t, s2, "bottom", desk.ByTUI)
	for _, e := range [][2]string{{top, d1}, {top, d2}, {d1, bottom}} {
		_, err := s2.DeskUpdateTask(ctx, e[0], desk.TaskChanges{AddDeps: []string{e[1]}}, desk.ByTUI, testNow, nil)
		must(t, err)
	}
	_, err = s2.DeskUpdateTask(ctx, d2, desk.TaskChanges{AddDeps: []string{bottom}}, desk.ByTUI, testNow, nil)
	must(t, err)
}

// What a refused link says of a task is one line with no control characters, whatever its
// name is, and short.
func TestAttackDepsErrorNamesAreSafe(t *testing.T) {
	ctx := context.Background()
	s := openDeskStore(t)
	evil := "\x1b[31m赤\n偽の行\r\x07" + strings.Repeat("長", 500)
	a := depTask(t, s, "A", desk.ByTUI)
	b := depTask(t, s, "B", desk.ByTUI)
	for _, g := range []string{a, b} {
		_, err := s.db.ExecContext(ctx, "UPDATE desk_tasks SET name = ? WHERE gid = ?", evil, g)
		must(t, err)
	}
	_, err := s.DeskUpdateTask(ctx, a, desk.TaskChanges{AddDeps: []string{b}}, desk.ByTUI, testNow, nil)
	must(t, err)
	_, err = s.DeskUpdateTask(ctx, b, desk.TaskChanges{AddDeps: []string{a}}, desk.ByTUI, testNow, nil)
	if !errors.Is(err, desk.ErrDependency) {
		t.Fatalf("cycle: %v", err)
	}
	if m := err.Error(); hasControl(m) || len([]rune(m)) > 400 {
		t.Fatalf("cycle error: %q", m)
	}
	// a bad gid from the agent is not said back with its control characters
	_, err = s.DeskUpdateTask(ctx, a, desk.TaskChanges{AddDeps: []string{"desk:\x1b[31mzzzzzzzzzzzz"}}, desk.ByTUI, testNow, nil)
	if err == nil || hasControl(err.Error()) {
		t.Fatalf("bad gid: %q", err)
	}
	// the link line of a task with such a name
	deps, _, err := s.DeskDependencies(ctx, a)
	must(t, err)
	if len(deps) != 1 {
		t.Fatalf("%+v", deps)
	}
}

// A task sent to Asana cannot be linked, from either side.
func TestAttackDepsSentTaskRefused(t *testing.T) {
	ctx := context.Background()
	s := newTestStore(t)
	a := depTask(t, s, "送る", desk.ByTUI)
	b := depTask(t, s, "残る", desk.ByTUI)
	_, err := s.DeskSendTask(ctx, sendInput(a), desk.ByTUI, testNow)
	must(t, err)
	if _, err := s.DeskUpdateTask(ctx, b, desk.TaskChanges{AddDeps: []string{a}}, desk.ByTUI, testNow, nil); !errors.Is(err, desk.ErrDependency) && !errors.Is(err, ErrNotFound) {
		t.Fatalf("link to a sent task: %v", err)
	}
	if _, err := s.DeskUpdateTask(ctx, b, desk.TaskChanges{AddDependents: []string{a}}, desk.ByTUI, testNow, nil); err == nil {
		t.Fatal("dependent sent task")
	}
	if depCount(t, s) != 0 {
		t.Fatal("link written")
	}
}

// An agent that removes two links at once, one of them a protected task's, removes neither.
func TestAttackDepsAgentRemoveIsAllOrNothing(t *testing.T) {
	ctx := context.Background()
	s := openDeskStore(t)
	w := depTask(t, s, "AI の作業", aiBy)
	mine := depTask(t, s, "確かめて", desk.ByTUI)
	free := depTask(t, s, "AI の前提", aiBy)
	_, err := s.DeskUpdateTask(ctx, w, desk.TaskChanges{AddDeps: []string{free, mine}}, aiBy, testNow, nil)
	must(t, err)
	_, err = s.DeskUpdateTask(ctx, w, desk.TaskChanges{Name: ptr("変えた"), RemoveDeps: []string{free, mine}}, aiBy, testNow, nil)
	if !errors.Is(err, desk.ErrProtected) {
		t.Fatalf("%v", err)
	}
	if depCount(t, s) != 2 {
		t.Fatalf("%d links", depCount(t, s))
	}
	if r, _ := s.DeskTaskRecord(ctx, w); r.Name != "AI の作業" {
		t.Fatalf("name %q", r.Name)
	}
	// from the dependency side too
	_, err = s.DeskUpdateTask(ctx, mine, desk.TaskChanges{RemoveDependents: []string{w}, Name: ptr("x")}, aiBy, testNow, nil)
	if !errors.Is(err, desk.ErrProtected) {
		t.Fatalf("%v", err)
	}
	// the user's tasks that the agent is a stranger to still can be taken off: not protected
	_, err = s.DeskUpdateTask(ctx, w, desk.TaskChanges{RemoveDeps: []string{free}}, aiBy, testNow, nil)
	must(t, err)
}

// A backup edited by hand: links over the limit, cycles, forms of gid that are not tasks,
// the same link over and over, and a huge created_by are dropped, counted, not written.
func TestAttackDepsRestoreHostileBackup(t *testing.T) {
	ctx := context.Background()
	s := openDeskStore(t)
	victim := depTask(t, s, "消す", desk.ByTUI)
	var others []string
	for i := range desk.MaxDependencies + 10 {
		others = append(others, depTask(t, s, fmt.Sprintf("o%d", i), desk.ByTUI))
	}
	rows, err := s.DeskDeleteTask(ctx, victim, desk.ByTUI, testNow, nil)
	must(t, err)
	for _, o := range others {
		rows.Deps = append(rows.Deps, readmodel.DeskDepRow{TaskGID: victim, DependencyGID: o, CreatedAt: "x", CreatedBy: strings.Repeat("あ", 5000) + "\x1b[31m\n"})
	}
	bad := []string{"DESK:0123456789abcdef", "desk:0123456789abcde", "desk:0123456789abcdef0", "desk:0123456789abcdeg",
		"desk:0123456789abcdef\n", "local:zzz", "1234567890", "", "desk:0123456789abcdef\x00"}
	for _, g := range bad {
		rows.Deps = append(rows.Deps, readmodel.DeskDepRow{TaskGID: victim, DependencyGID: g}, readmodel.DeskDepRow{TaskGID: g, DependencyGID: victim})
	}
	out, err := s.DeskRestore(ctx, rows, desk.ByTUI, testNow)
	must(t, err)
	deps, _, err := s.DeskDependencies(ctx, victim)
	must(t, err)
	if len(deps) != desk.MaxDependencies {
		t.Fatalf("%d links restored", len(deps))
	}
	if want := 10 + 2*len(bad); out.DepsDropped != want {
		t.Errorf("dropped %d, want %d", out.DepsDropped, want)
	}
	rs, err := s.DeskDepRows(ctx, []string{victim})
	must(t, err)
	for _, r := range rs {
		if hasControl(r.CreatedBy) || len([]rune(r.CreatedBy)) > 200 || len([]rune(r.CreatedAt)) > 200 {
			t.Fatalf("created_by kept as %q", r.CreatedBy)
		}
	}
	// a restore twice does not double the links
	if _, err := s.DeskRestore(ctx, rows, desk.ByTUI, testNow); err != nil {
		t.Logf("second restore: %v", err)
	}
	if n := depCount(t, s); n > desk.MaxDependencies {
		t.Fatalf("%d links after a second restore", n)
	}
}

// A restore cannot get past the limit of a task already full, nor make a cycle among the
// tasks it brings back.
func TestAttackDepsRestoreLimitAndCycle(t *testing.T) {
	ctx := context.Background()
	s := openDeskStore(t)
	hub := depTask(t, s, "ハブ", desk.ByTUI)
	for i := range desk.MaxDependencies - 1 {
		x := depTask(t, s, fmt.Sprintf("h%d", i), desk.ByTUI)
		_, err := s.DeskUpdateTask(ctx, hub, desk.TaskChanges{AddDeps: []string{x}}, desk.ByTUI, testNow, nil)
		must(t, err)
	}
	r1, r2 := depTask(t, s, "戻す 1", desk.ByTUI), depTask(t, s, "戻す 2", desk.ByTUI)
	rows1, err := s.DeskDeleteTask(ctx, r1, desk.ByTUI, testNow, nil)
	must(t, err)
	rows2, err := s.DeskDeleteTask(ctx, r2, desk.ByTUI, testNow, nil)
	must(t, err)
	rows1.Tasks = append(rows1.Tasks, rows2.Tasks...)
	rows1.Deps = []readmodel.DeskDepRow{
		{TaskGID: r1, DependencyGID: hub}, {TaskGID: r2, DependencyGID: hub}, // the second is the 31st of hub
		{TaskGID: r1, DependencyGID: r2}, {TaskGID: r2, DependencyGID: r1}, // a cycle
	}
	out, err := s.DeskRestore(ctx, rows1, desk.ByTUI, testNow)
	must(t, err)
	_, hubDependents, err := s.DeskDependencies(ctx, hub)
	must(t, err)
	hubDeps, _, err := s.DeskDependencies(ctx, hub)
	must(t, err)
	if len(hubDeps)+len(hubDependents) > desk.MaxDependencies {
		t.Fatalf("hub has %d links", len(hubDeps)+len(hubDependents))
	}
	if out.DepsDropped < 2 {
		t.Errorf("dropped %d, want at least the 31st and the cycle", out.DepsDropped)
	}
	// no cycle among r1 and r2
	d1, _, err := s.DeskDependencies(ctx, r1)
	must(t, err)
	d2, _, err := s.DeskDependencies(ctx, r2)
	must(t, err)
	if slices.Contains(depGIDs(d1), r2) && slices.Contains(depGIDs(d2), r1) {
		t.Fatal("a cycle was restored")
	}
}

// A restore by an agent does not unlock anything: links come back, but the guard of the
// restored tasks stays (a restored task of the user's is still protected while waited on).
func TestAttackDepsRestoreByAgentKeepsLinksGuarded(t *testing.T) {
	ctx := context.Background()
	s := openDeskStore(t)
	w := depTask(t, s, "AI の作業", aiBy)
	mine := depTask(t, s, "確かめて", desk.ByTUI)
	_, err := s.DeskUpdateTask(ctx, w, desk.TaskChanges{AddDeps: []string{mine}}, aiBy, testNow, nil)
	must(t, err)
	rows, err := s.DeskDeleteTask(ctx, w, desk.ByTUI, testNow, nil)
	must(t, err)
	if _, err := s.DeskRestore(ctx, rows, aiBy, testNow); err != nil {
		t.Fatal(err)
	}
	if _, err := s.DeskUpdateTask(ctx, mine, desk.TaskChanges{Completed: ptr(true)}, aiBy, testNow, nil); !errors.Is(err, desk.ErrProtected) {
		t.Fatalf("after the restore: %v", err)
	}
}

// Adding or removing a link moves the waiting task's changed_by and the rev, and leaves
// the dependency task as it was; a link already there changes nothing.
func TestAttackDepsTouchesOnlyTheWaitingTask(t *testing.T) {
	ctx := context.Background()
	s := openDeskStore(t)
	a := depTask(t, s, "待つ", desk.ByTUI)
	b := depTask(t, s, "前提", desk.ByTUI)
	later := testNow.Add(10)
	bBefore, _ := s.DeskTaskRecord(ctx, b)
	rev0, _ := s.DeskRev(ctx)
	_, err := s.DeskUpdateTask(ctx, b, desk.TaskChanges{AddDependents: []string{a}}, aiBy, later, nil)
	must(t, err)
	ra, _ := s.DeskTaskRecord(ctx, a)
	rb, _ := s.DeskTaskRecord(ctx, b)
	if ra.ChangedBy != aiBy || ra.ChangedAt != deskTime(later) {
		t.Errorf("waiting task not touched: %+v", ra)
	}
	if rb.ChangedAt != bBefore.ChangedAt || rb.ChangedBy != bBefore.ChangedBy {
		t.Errorf("dependency task touched: %+v", rb)
	}
	rev1, _ := s.DeskRev(ctx)
	if rev1 <= rev0 {
		t.Errorf("rev %d -> %d", rev0, rev1)
	}
	// again: nothing changes
	_, err = s.DeskUpdateTask(ctx, b, desk.TaskChanges{AddDependents: []string{a}}, desk.ByCLI, later.Add(10), nil)
	must(t, err)
	ra2, _ := s.DeskTaskRecord(ctx, a)
	if ra2.ChangedAt != ra.ChangedAt || ra2.ChangedBy != ra.ChangedBy {
		t.Errorf("a no-op moved the waiting task: %+v", ra2)
	}
	// remove from the dependency side moves the waiting task
	_, err = s.DeskUpdateTask(ctx, b, desk.TaskChanges{RemoveDependents: []string{a}}, desk.ByCLI, later.Add(20), nil)
	must(t, err)
	ra3, _ := s.DeskTaskRecord(ctx, a)
	if ra3.ChangedBy != desk.ByCLI || ra3.ChangedAt != deskTime(later.Add(20)) {
		t.Errorf("remove did not touch it: %+v", ra3)
	}
}

// open_dependents counts the incomplete waiting tasks not sent, once each, and not a link
// to a task that is gone; waiting_agents only agents'. A dependency sent to Asana and not
// in the cache is not done.
func TestAttackDepsCounts(t *testing.T) {
	ctx := context.Background()
	s := openDeskStore(t)
	dep := depTask(t, s, "前提", desk.ByTUI)
	w1 := depTask(t, s, "AI 1", aiBy)
	w2 := depTask(t, s, "人 2", desk.ByTUI)
	w3 := depTask(t, s, "AI 3 完了", aiBy)
	for _, w := range []string{w1, w2, w3} {
		_, err := s.DeskUpdateTask(ctx, w, desk.TaskChanges{AddDeps: []string{dep}}, desk.ByTUI, testNow, nil)
		must(t, err)
	}
	_, err := s.DeskUpdateTask(ctx, w3, desk.TaskChanges{Completed: ptr(true)}, desk.ByTUI, testNow, nil)
	must(t, err)
	// a link whose waiting task is gone (a broken table)
	_, err = s.db.ExecContext(ctx, "INSERT INTO desk_task_deps(task_gid, dependency_gid) VALUES('desk:00000000000000aa', ?)", dep)
	must(t, err)
	d, err := s.DeskTask(ctx, dep)
	must(t, err)
	if d.OpenDependents != 2 || d.WaitingAgents != 1 {
		t.Fatalf("open_dependents %d waiting_agents %d", d.OpenDependents, d.WaitingAgents)
	}
	// a list of 5 reads the same
	for _, x := range mustDeskTasks(t, s, readmodel.TaskFilter{}) {
		if x.GID == dep && (x.OpenDependents != 2 || x.WaitingAgents != 1) {
			t.Fatalf("list %+v", x)
		}
	}
	// the dependency of w2 is gone: not counted as open
	_, err = s.db.ExecContext(ctx, "INSERT INTO desk_task_deps(task_gid, dependency_gid) VALUES(?, 'desk:00000000000000bb')", w2)
	must(t, err)
	d2, err := s.DeskTask(ctx, w2)
	must(t, err)
	if d2.OpenDependencies != 1 {
		t.Fatalf("w2 open_dependencies %d", d2.OpenDependencies)
	}
}

// A send queues the link once, whatever is repeated; the dependency of a link sent later
// stays on the desk.
func TestAttackDepsSendQueuesOnce(t *testing.T) {
	ctx := context.Background()
	s := newTestStore(t)
	top := depTask(t, s, "親", desk.ByTUI)
	sub, err := s.DeskCreateTask(ctx, desk.NewTask{Name: "子", ParentGID: top}, desk.ByTUI, testNow)
	must(t, err)
	_, err = s.DeskUpdateTask(ctx, top, desk.TaskChanges{AddDeps: []string{sub}}, desk.ByTUI, testNow, nil)
	must(t, err)
	count := func() int {
		ops, err := s.ListOps(ctx)
		must(t, err)
		n := 0
		for _, op := range ops {
			if op.Kind == OpAddDependency {
				n++
			}
		}
		return n
	}
	res, err := s.DeskSendTask(ctx, sendInput(top), desk.ByTUI, testNow)
	must(t, err)
	if count() != 1 || len(res.DependenciesSent) != 1 {
		t.Fatalf("ops %d sent %+v", count(), res.DependenciesSent)
	}
	// the same send again (already sent): no second link
	if _, err := s.DeskSendTask(ctx, sendInput(top), desk.ByTUI, testNow); err != nil {
		t.Logf("second send: %v", err)
	}
	if count() != 1 {
		t.Fatalf("%d add_dependency after a second send", count())
	}
	// the project loop's catch-up for the same tasks: what the sends queued is skipped
	if _, err := s.DeskQueueSentDeps(ctx, []string{top, sub}, res.DependenciesSent, desk.ByTUI, testNow); err != nil {
		t.Fatal(err)
	}
	if count() != 1 {
		t.Fatalf("%d add_dependency after the catch-up", count())
	}
}

// The links queued with a send go when the create they depend on is refused and comes
// back; the links on the desk stay.
func TestAttackDepsSendReturnDiscardsQueuedLinks(t *testing.T) {
	ctx := context.Background()
	for _, which := range []string{"dependency", "waiting"} {
		s := newTestStore(t)
		top := depTask(t, s, "親", desk.ByTUI)
		sub, err := s.DeskCreateTask(ctx, desk.NewTask{Name: "子", ParentGID: top}, desk.ByTUI, testNow)
		must(t, err)
		_, err = s.DeskUpdateTask(ctx, top, desk.TaskChanges{AddDeps: []string{sub}}, desk.ByTUI, testNow, nil)
		must(t, err)
		_, err = s.DeskSendTask(ctx, sendInput(top), desk.ByTUI, testNow)
		must(t, err)
		ops, err := s.ListOps(ctx)
		must(t, err)
		var dep Op
		for _, op := range ops {
			if op.Kind == OpAddDependency {
				dep = op
			}
		}
		if dep.ID == 0 {
			t.Fatalf("%s: no link queued: %+v", which, ops)
		}
		target := dep.TaskGID // the waiting task's create
		if which == "dependency" {
			target = ""
			for _, op := range ops {
				if op.Kind == OpCreateTask && op.TaskGID != dep.TaskGID {
					target = op.TaskGID
				}
			}
		}
		var create Op
		for _, op := range ops {
			if op.Kind == OpCreateTask && op.TaskGID == target {
				create = op
			}
		}
		if create.ID == 0 {
			t.Fatalf("%s: no create of %q in %+v", which, target, ops)
		}
		if err := s.DiscardOp(ctx, create.ID); err != nil {
			t.Logf("%s: discard of the create: %v", which, err)
			continue
		}
		ops, err = s.ListOps(ctx)
		must(t, err)
		for _, op := range ops {
			if op.Kind == OpAddDependency {
				t.Errorf("%s: the link %+v is still queued after its create went", which, op)
			}
		}
		if rows, err := s.DeskDepRows(ctx, []string{top, sub}); err != nil || len(rows) != 1 {
			t.Errorf("%s: links on the desk %+v %v", which, rows, err)
		}
	}
}

// A dependency is a field: an update with only links of a gid that is not a task changes
// nothing and says so without echoing control characters.
func TestAttackDepsStoreBadGIDs(t *testing.T) {
	ctx := context.Background()
	s := openDeskStore(t)
	a := depTask(t, s, "A", desk.ByTUI)
	for _, g := range []string{"", "desk:", "desk:\x1b[2J", "local:\n", strings.Repeat("x", 100000), "desk:0123456789ABCDEF"} {
		for _, ch := range []desk.TaskChanges{{AddDeps: []string{g}}, {AddDependents: []string{g}}, {RemoveDeps: []string{g}}, {RemoveDependents: []string{g}}} {
			_, err := s.DeskUpdateTask(ctx, a, ch, aiBy, testNow, nil)
			if err != nil && (hasControl(err.Error()) || len(err.Error()) > 2000) {
				t.Errorf("%q: error echoes the input: %.100q", g[:min(len(g), 20)], err)
			}
		}
	}
	if depCount(t, s) != 0 {
		t.Fatal("link written")
	}
}
