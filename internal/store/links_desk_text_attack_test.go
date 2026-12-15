package store

import (
	"context"
	"slices"
	"testing"
	"time"

	"github.com/amasok/asagao/internal/app"
	"github.com/amasok/asagao/internal/asana"
	"github.com/amasok/asagao/internal/domain/desk"
	"github.com/amasok/asagao/internal/readmodel"
)

// Attacks on pull requests linked to desk tasks from their text (Issue #263 段 3), through
// the real store: app.PullLinks.Resolve over SaveGitHub / SetGitHubRefs.

func resolveAll(t *testing.T, s *Store) int {
	t.Helper()
	n, err := app.PullLinks{St: s}.Resolve(context.Background(), nil)
	must(t, err)
	return n
}

func newDeskTask(t *testing.T, s *Store, name string) string {
	t.Helper()
	g, err := s.DeskCreateTask(context.Background(), desk.NewTask{ProjectGID: deskProjectAny(t, s), Name: name}, desk.ByTUI, testNow)
	must(t, err)
	return g
}

func deskProjectAny(t *testing.T, s *Store) string {
	t.Helper()
	var p string
	must(t, s.db.QueryRowContext(context.Background(), "SELECT project_gid FROM desk_tasks LIMIT 1").Scan(&p))
	return p
}

func textRows(t *testing.T, s *Store, pull string) []string {
	t.Helper()
	rows, err := s.db.QueryContext(context.Background(), `SELECT dst_place || ':' || dst_id FROM item_links
		WHERE kind = 'ref' AND src_id = ? AND origin = 'text' ORDER BY 1`, pull)
	must(t, err)
	defer rows.Close()
	var out []string
	for rows.Next() {
		var d string
		must(t, rows.Scan(&d))
		out = append(out, d)
	}
	return out
}

// Resolve through the real store: on the desk, sent to Asana (uncached then cached), sent
// to GitHub, deleted, and another computer's id.
func TestAttackResolveDeskThroughStore(t *testing.T) {
	ctx := context.Background()
	s, onDesk := deskForLinks(t)
	toAsana := newDeskTask(t, s, "Asana へ")
	toGitHub := newDeskTask(t, s, "GitHub へ")
	deleted := newDeskTask(t, s, "消す")
	other := "desk:0123456789abcdef"
	sendDeskToAsana(t, s, toAsana, "777")
	_, err := s.db.ExecContext(ctx, `INSERT INTO item_links(kind, src_place, src_id, dst_place, dst_id, state)
		VALUES('sent', 'desk', ?, 'github', 'gh:PVTI_x', 'done')`, toGitHub)
	must(t, err)
	_, err = s.DeskDeleteTask(ctx, deleted, desk.ByTUI, testNow, func(readmodel.DeskRows) error { return nil })
	must(t, err)
	saveDeskPull(t, s, "PR_a", readmodel.PullRef{DeskID: onDesk}, readmodel.PullRef{DeskID: toAsana},
		readmodel.PullRef{DeskID: toGitHub}, readmodel.PullRef{DeskID: deleted}, readmodel.PullRef{DeskID: other})

	_, err = s.db.ExecContext(ctx, "DELETE FROM tasks WHERE gid = '777'") // the create cached it: take it out
	must(t, err)
	// the Asana task is not cached yet: only the desk task is linked, and it is tried again
	resolveAll(t, s)
	if got := textRows(t, s, "gh:PR_a"); !slices.Equal(got, []string{"desk:" + onDesk}) {
		t.Fatalf("rows before the cache has 777: %v", got)
	}
	open, err := s.GitHubOpenRefs(ctx)
	must(t, err)
	if len(open) != 1 {
		t.Fatalf("not tried again: %+v", open)
	}
	// 777 arrives with an Asana sync
	must(t, s.UpsertTasks(ctx, []asana.Task{{GID: "777", Name: "送った先"}}))
	resolveAll(t, s)
	if got := textRows(t, s, "gh:PR_a"); !slices.Equal(got, []string{"asana:777", "desk:" + onDesk}) {
		t.Fatalf("rows after: %v", got)
	}
	// the ones that can never resolve are not tried again
	if open, _ := s.GitHubOpenRefs(ctx); len(open) != 0 {
		t.Fatalf("still open: %+v", open)
	}
	for _, g := range []string{toGitHub, deleted, other} {
		if n := linkRows(t, s, "desk", g); n != 0 {
			t.Errorf("%s has %d rows", g, n)
		}
	}
	// pr show: the linked tasks and their names, the desk task's too (8 章 9); none of
	// those sent, deleted or never on the desk.
	tasks, err := s.GitHubLinkedTasks(ctx, "gh:PR_a")
	must(t, err)
	if !slices.Equal(tasks, []string{"777", onDesk}) {
		t.Errorf("linked tasks %v", tasks)
	}
	sums, err := s.TaskSummaries(ctx, append(tasks, toAsana, toGitHub, deleted, other))
	must(t, err)
	if sums["777"].Name != "送った先" {
		t.Errorf("summary of 777: %+v", sums["777"])
	}
	if v := sums[onDesk]; v.Name != "PR を結ぶ" || !v.Place.IsDesk() {
		t.Errorf("summary of the desk task: %+v", v)
	}
	if len(sums) != 2 {
		t.Errorf("summaries of tasks not on the desk: %+v", sums)
	}
}

// 8 章 7b (the body): delete, the pull request changes and syncs, restore: shown again,
// through Resolve and not only SetGitHubRefs.
func TestAttackResolveDeskDeleteChangeRestore(t *testing.T) {
	ctx := context.Background()
	s, a := deskForLinks(t)
	saveDeskPull(t, s, "PR_a", readmodel.PullRef{DeskID: a})
	resolveAll(t, s)
	var kept readmodel.DeskRows
	_, err := s.DeskDeleteTask(ctx, a, desk.ByTUI, testNow, func(r readmodel.DeskRows) error { kept = r; return nil })
	must(t, err)
	if got := shownPulls(t, s, a); len(got) != 0 {
		t.Fatalf("shown while deleted: %v", got)
	}
	// the pull request changes (still has the desk id, and an Asana gid) and is synced twice
	for i := 0; i < 2; i++ {
		p := pulled("PR_a", ghNow.Add(time.Duration(i+1)*time.Minute), readmodel.PullRef{DeskID: a}, readmodel.PullRef{TaskGID: "111"})
		_, err := s.SaveGitHub(ctx, 0, readmodel.GitHubSave{Pulls: []readmodel.PulledPR{p}}, ghNow)
		must(t, err)
		resolveAll(t, s)
	}
	if n := linkRows(t, s, "desk", a); n != 1 {
		t.Fatalf("desk rows while deleted = %d", n)
	}
	_, err = s.DeskRestore(ctx, kept, desk.ByTUI, testNow)
	must(t, err)
	if got := shownPulls(t, s, a); len(got) != 1 || got[0] != "gh:PR_a" {
		t.Fatalf("shown after restore: %v", got)
	}
}

// A pair removed by hand is not shown even when the body holds it; the text's row stays hidden.
func TestAttackDeskManualRemovedStaysHidden(t *testing.T) {
	ctx := context.Background()
	s, a := deskForLinks(t)
	saveDeskPull(t, s, "PR_a", readmodel.PullRef{DeskID: a})
	resolveAll(t, s)
	must(t, s.SetPullLink(ctx, readmodel.ManualLink{Pull: "gh:PR_a", Task: a, Actor: "tui", Remove: true}, ghNow))
	if got := shownPulls(t, s, a); len(got) != 0 {
		t.Fatalf("shown after removing by hand: %v", got)
	}
	resolveAll(t, s)
	resolveDesk(t, s, "gh:PR_a", a)
	if got := shownPulls(t, s, a); len(got) != 0 {
		t.Fatalf("shown again after resolving: %v", got)
	}
	if tasks, _ := s.GitHubLinkedTasks(ctx, "gh:PR_a"); slices.Contains(tasks, a) {
		t.Fatalf("pr show lists it: %v", tasks)
	}
	// linking by hand again shows it
	must(t, s.SetPullLink(ctx, readmodel.ManualLink{Pull: "gh:PR_a", Task: a, Actor: "tui"}, ghNow))
	if got := shownPulls(t, s, a); len(got) != 1 {
		t.Fatalf("not shown after linking again: %v", got)
	}
}

// Races between resolving and a send / delete: what was resolved before is fixed in the
// write's transaction.
func TestAttackDeskResolveRaces(t *testing.T) {
	ctx := context.Background()
	s, a := deskForLinks(t)
	b := newDeskTask(t, s, "b")
	c := newDeskTask(t, s, "c")
	saveDeskPull(t, s, "PR_a", readmodel.PullRef{DeskID: a}, readmodel.PullRef{DeskID: b}, readmodel.PullRef{DeskID: c})
	targets, err := s.DeskRefTargets(ctx, []string{a, b, c})
	must(t, err)
	if len(targets) != 3 {
		t.Fatalf("targets %v", targets)
	}
	// meanwhile: a is sent to Asana (777), b to GitHub, c is deleted
	sendDeskToAsana(t, s, a, "777")
	_, err = s.db.ExecContext(ctx, `INSERT INTO item_links(kind, src_place, src_id, dst_place, dst_id, state)
		VALUES('sent', 'desk', ?, 'github', 'gh:PVTI_x', 'done')`, b)
	must(t, err)
	_, err = s.DeskDeleteTask(ctx, c, desk.ByTUI, testNow, func(readmodel.DeskRows) error { return nil })
	must(t, err)
	resolveDesk(t, s, "gh:PR_a", a, b, c)
	if got := textRows(t, s, "gh:PR_a"); !slices.Equal(got, []string{"asana:777"}) {
		t.Fatalf("rows: %v", got)
	}
	// a and 777 together are one row
	resolveDesk(t, s, "gh:PR_a", a, "777")
	if got := textRows(t, s, "gh:PR_a"); !slices.Equal(got, []string{"asana:777"}) {
		t.Fatalf("rows with both: %v", got)
	}
}

// The caller may pass any desk id to SetGitHubRefs: no row is made for what is not on the desk.
func TestAttackSetGitHubRefsArbitraryDeskIDs(t *testing.T) {
	ctx := context.Background()
	s, a := deskForLinks(t)
	saveDeskPull(t, s, "PR_a", readmodel.PullRef{TaskGID: "111"})
	bogus := []string{
		"desk:0123456789abcdef", "desk:", "desk:../../etc", "desk:%", "desk:' OR 1=1 --", "desk:ABCDEF0123456789",
		"desk:" + a[6:], "desk:\x00", a + "0", a[:len(a)-1], "desk:" + a[5:] + " ",
	}
	resolveDesk(t, s, "gh:PR_a", append([]string{"111"}, bogus...)...)
	if got := textRows(t, s, "gh:PR_a"); !slices.Equal(got, []string{"asana:111"}) {
		t.Fatalf("rows: %v", got)
	}
	var n int
	must(t, s.db.QueryRowContext(ctx, "SELECT count(*) FROM item_links WHERE dst_place = 'desk'").Scan(&n))
	if n != 0 {
		t.Fatalf("%d desk rows", n)
	}
	// 600 ids (over the 500 of a query) all unknown, and one known among them
	var many []string
	for i := 0; i < 600; i++ {
		many = append(many, "desk:"+nthHexStore(i))
	}
	many = append(many, a)
	resolveDesk(t, s, "gh:PR_a", many...)
	if got := textRows(t, s, "gh:PR_a"); !slices.Equal(got, []string{"desk:" + a}) {
		t.Fatalf("rows with many: %v", got)
	}
	targets, err := s.DeskRefTargets(ctx, many)
	must(t, err)
	if len(targets) != 1 || targets[a] != a {
		t.Fatalf("targets %v", targets)
	}
	if targets, err := s.DeskRefTargets(ctx, nil); err != nil || len(targets) != 0 {
		t.Fatalf("empty: %v %v", targets, err)
	}
}

func nthHexStore(i int) string {
	const h = "0123456789abcdef"
	b := []byte("0000000000000000")
	for j := 15; i > 0 && j >= 0; j-- {
		b[j] = h[i%16]
		i /= 16
	}
	return string(b)
}

// A broken refs column does not stop SetGitHubRefs, and links made by hand are not touched.
func TestAttackSetGitHubRefsBrokenRefsKeepsManual(t *testing.T) {
	ctx := context.Background()
	s, a := deskForLinks(t)
	saveDeskPull(t, s, "PR_a", readmodel.PullRef{DeskID: a})
	resolveDesk(t, s, "gh:PR_a", a)
	must(t, s.SetPullLink(ctx, readmodel.ManualLink{Pull: "gh:PR_a", Task: "222", Actor: "tui"}, ghNow))
	_, err := s.db.ExecContext(ctx, "UPDATE gh_pulls SET refs = 'not json' WHERE id = 'gh:PR_a'")
	must(t, err)
	must(t, s.SetGitHubRefs(ctx, "gh:PR_a", ghVersion(t, s, "gh:PR_a"), nil, false, "", ghNow))
	if got := textRows(t, s, "gh:PR_a"); len(got) != 0 {
		t.Fatalf("text rows %v", got)
	}
	var n int
	must(t, s.db.QueryRowContext(ctx, "SELECT count(*) FROM item_links WHERE origin = 'manual' AND dst_id = '222'").Scan(&n))
	if n != 1 {
		t.Fatalf("manual rows = %d", n)
	}
}

// A stale version writes nothing, even with desk ids.
func TestAttackSetGitHubRefsStaleVersionDesk(t *testing.T) {
	ctx := context.Background()
	s, a := deskForLinks(t)
	saveDeskPull(t, s, "PR_a", readmodel.PullRef{DeskID: a})
	must(t, s.SetGitHubRefs(ctx, "gh:PR_a", "1999-01-01T00:00:00Z", []string{a}, false, "", ghNow))
	if n := linkRows(t, s, "desk", a); n != 0 {
		t.Fatalf("stale write made %d rows", n)
	}
	must(t, s.SetGitHubRefs(ctx, "gh:PR_none", "x", []string{a}, false, "", ghNow))
	if n := linkRows(t, s, "desk", a); n != 0 {
		t.Fatalf("a missing pull request made %d rows", n)
	}
}

// An outsider's pull request, through Resolve: linked and marked; hand-removed still hidden.
func TestAttackResolveDeskOutsider(t *testing.T) {
	ctx := context.Background()
	s, a := deskForLinks(t)
	p := pulled("PR_x", ghNow, readmodel.PullRef{DeskID: a})
	p.Author, p.AuthorAssociation = "stranger", "NONE"
	_, err := s.SaveGitHub(ctx, 0, readmodel.GitHubSave{Pulls: []readmodel.PulledPR{p}}, ghNow)
	must(t, err)
	resolveAll(t, s)
	m, err := s.TaskPulls(ctx, []string{a})
	must(t, err)
	if len(m[a]) != 1 || !m[a][0].External {
		t.Fatalf("pulls %+v", m[a])
	}
	must(t, s.SetPullLink(ctx, readmodel.ManualLink{Pull: "gh:PR_x", Task: a, Actor: "tui", Remove: true}, ghNow))
	resolveAll(t, s)
	if m, _ := s.TaskPulls(ctx, []string{a}); len(m[a]) != 0 {
		t.Fatalf("shown after removing by hand: %+v", m[a])
	}
}
