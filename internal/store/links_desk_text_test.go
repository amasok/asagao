package store

import (
	"context"
	"maps"
	"testing"

	"github.com/amasok/asagao/internal/domain/desk"
	"github.com/amasok/asagao/internal/readmodel"
)

// Pull requests linked to desk tasks from their text (Issue #263 段 3, design 3 章).

// saveDeskPull keeps pull request id with references refs, as a GitHub sync does.
func saveDeskPull(t *testing.T, s *Store, id string, refs ...readmodel.PullRef) {
	t.Helper()
	if _, err := s.SaveGitHub(context.Background(), 0, readmodel.GitHubSave{Pulls: []readmodel.PulledPR{pulled(id, ghNow, refs...)}}, ghNow); err != nil {
		t.Fatal(err)
	}
}

// resolveDesk links pull request id to tasks, as resolving does.
func resolveDesk(t *testing.T, s *Store, id string, tasks ...string) {
	t.Helper()
	must(t, s.SetGitHubRefs(context.Background(), id, ghVersion(t, s, id), tasks, false, "", ghNow))
}

// design 3.2: what a desk gid is linked as.
func TestDeskRefTargets(t *testing.T) {
	ctx := context.Background()
	s, a := deskForLinks(t)
	p, err := s.DeskCreateProject(ctx, desk.NewProject{Name: "別"}, desk.ByTUI, testNow)
	must(t, err)
	mk := func(name string) string {
		g, err := s.DeskCreateTask(ctx, desk.NewTask{ProjectGID: p, Name: name}, desk.ByTUI, testNow)
		must(t, err)
		return g
	}
	toAsana, toGitHub, sending, deleted := mk("Asana"), mk("GitHub"), mk("途中"), mk("消す")
	sendDeskToAsana(t, s, toAsana, "777")
	_, err = s.db.ExecContext(ctx, `INSERT INTO item_links(kind, src_place, src_id, dst_place, dst_id, state)
		VALUES('sent', 'desk', ?, 'github', 'gh:PVTI_x', 'done')`, toGitHub)
	must(t, err)
	_, err = s.DeskSendTask(ctx, sendInput(sending), desk.ByTUI, testNow)
	must(t, err)
	_, err = s.DeskDeleteTask(ctx, deleted, desk.ByTUI, testNow, func(readmodel.DeskRows) error { return nil })
	must(t, err)
	other := "desk:0123456789abcdef"
	got, err := s.DeskRefTargets(ctx, []string{a, toAsana, toGitHub, sending, deleted, other})
	must(t, err)
	want := map[string]string{a: a, toAsana: "777", sending: sending}
	if !maps.Equal(got, want) {
		t.Fatalf("targets = %v, want %v", got, want)
	}
}

// 8 章 9: the text's desk gid links the desk task; gone from the text, the link goes.
func TestDeskTextLink(t *testing.T) {
	s, a := deskForLinks(t)
	saveDeskPull(t, s, "PR_a", readmodel.PullRef{DeskID: a})
	resolveDesk(t, s, "gh:PR_a", a)
	if got := shownPulls(t, s, a); len(got) != 1 || got[0] != "gh:PR_a" {
		t.Fatalf("shown %v", got)
	}
	saveDeskPull(t, s, "PR_a", readmodel.PullRef{TaskGID: "111"})
	resolveDesk(t, s, "gh:PR_a")
	if n := linkRows(t, s, "desk", a); n != 0 {
		t.Fatalf("desk rows after the text dropped it = %d", n)
	}
}

// design 3.2: an outsider's pull request links a desk task too, marked as an outsider's.
func TestDeskTextLinkOutsider(t *testing.T) {
	ctx := context.Background()
	s, a := deskForLinks(t)
	p := pulled("PR_x", ghNow, readmodel.PullRef{DeskID: a})
	p.Author, p.AuthorAssociation = "stranger", "NONE"
	if _, err := s.SaveGitHub(ctx, 0, readmodel.GitHubSave{Pulls: []readmodel.PulledPR{p}}, ghNow); err != nil {
		t.Fatal(err)
	}
	resolveDesk(t, s, "gh:PR_x", a)
	m, err := s.TaskPulls(ctx, []string{a})
	must(t, err)
	if len(m[a]) != 1 || !m[a][0].External {
		t.Fatalf("pulls of %s = %+v", a, m[a])
	}
}

// 8 章 7b (the text): deleted, the pull request changes and is resolved again (the desk
// task not found); the link read from the text stays, and shows again once restored.
func TestDeskTextLinkKeptWhileDeleted(t *testing.T) {
	ctx := context.Background()
	s, a := deskForLinks(t)
	saveDeskPull(t, s, "PR_a", readmodel.PullRef{DeskID: a})
	resolveDesk(t, s, "gh:PR_a", a)
	var kept readmodel.DeskRows
	_, err := s.DeskDeleteTask(ctx, a, desk.ByTUI, testNow, func(r readmodel.DeskRows) error { kept = r; return nil })
	must(t, err)
	saveDeskPull(t, s, "PR_a", readmodel.PullRef{DeskID: a}, readmodel.PullRef{TaskGID: "111"})
	targets, err := s.DeskRefTargets(ctx, []string{a})
	must(t, err)
	if len(targets) != 0 {
		t.Fatalf("a deleted desk task resolved: %v", targets)
	}
	resolveDesk(t, s, "gh:PR_a") // what resolving gives: not the deleted task
	if n := linkRows(t, s, "desk", a); n != 1 {
		t.Fatalf("desk rows while deleted = %d", n)
	}
	if ids, err := s.GitHubPullsToRefetch(ctx); err != nil || len(ids) != 0 {
		t.Fatalf("refetched %v %v", ids, err)
	}
	_, err = s.DeskRestore(ctx, kept, desk.ByTUI, testNow)
	must(t, err)
	if got := shownPulls(t, s, a); len(got) != 1 {
		t.Fatalf("shown after restore %v", got)
	}
}

// design 3.3: a desk gid resolved before its task was sent to Asana is linked, in the
// write's transaction, as the Asana task; one sent to GitHub meanwhile is not linked.
func TestDeskTextLinkSentMeanwhile(t *testing.T) {
	ctx := context.Background()
	s, a := deskForLinks(t)
	b, err := s.DeskCreateTask(ctx, desk.NewTask{ProjectGID: deskProjectOf(t, s, a), Name: "GitHub へ"}, desk.ByTUI, testNow)
	must(t, err)
	saveDeskPull(t, s, "PR_a", readmodel.PullRef{DeskID: a}, readmodel.PullRef{DeskID: b})
	sendDeskToAsana(t, s, a, "777")
	_, err = s.db.ExecContext(ctx, `INSERT INTO item_links(kind, src_place, src_id, dst_place, dst_id, state)
		VALUES('sent', 'desk', ?, 'github', 'gh:PVTI_x', 'done')`, b)
	must(t, err)
	resolveDesk(t, s, "gh:PR_a", a, b) // as resolved before the sends
	if n := linkRows(t, s, "desk", a) + linkRows(t, s, "desk", b); n != 0 {
		t.Fatalf("desk rows = %d", n)
	}
	if n := linkRows(t, s, "asana", "777"); n != 1 {
		t.Fatalf("777 rows = %d", n)
	}
}

func deskProjectOf(t *testing.T, s *Store, g string) string {
	t.Helper()
	var p string
	must(t, s.db.QueryRowContext(context.Background(), "SELECT project_gid FROM desk_tasks WHERE gid = ?", g).Scan(&p))
	return p
}
