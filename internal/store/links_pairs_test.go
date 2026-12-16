package store

import (
	"cmp"
	"context"
	"slices"
	"testing"

	"github.com/amasok/asagao/internal/domain/desk"
	"github.com/amasok/asagao/internal/readmodel"
)

// Every pair of a pull request and a task at once (Issue #266, design 7 章 1・2・3).

type pairFixture struct {
	s                     *Store
	onDesk, sent, deleted string
	tasks                 []string
	pulls                 []string
}

// pairStore keeps pull requests and links of every kind (design 7 章 1).
func pairStore(t *testing.T) pairFixture {
	t.Helper()
	ctx := context.Background()
	s, onDesk := deskForLinks(t)
	p, err := s.DeskCreateProject(ctx, desk.NewProject{Name: "別"}, desk.ByTUI, testNow)
	must(t, err)
	mk := func(name string) string {
		g, err := s.DeskCreateTask(ctx, desk.NewTask{ProjectGID: p, Name: name}, desk.ByTUI, testNow)
		must(t, err)
		return g
	}
	sent, deleted := mk("送る"), mk("消す")
	sendDeskToAsana(t, s, sent, "999")
	_, err = s.DeskDeleteTask(ctx, deleted, desk.ByTUI, testNow, func(readmodel.DeskRows) error { return nil })
	must(t, err)

	exec := func(q string, args ...any) {
		t.Helper()
		_, err := s.db.ExecContext(ctx, q, args...)
		must(t, err)
	}
	exec(`INSERT INTO gh_state(key, value) VALUES('viewer_login', 'me')`)
	exec(`INSERT INTO gh_pulls(id, repo, number, title, author, author_association, state, updated_at)
		VALUES('gh:PR_1', 'amasok/Asagao', 2, '直す', 'me', 'NONE', 'open', '2026-12-01T00:00:00Z'),
		      ('gh:PR_2', 'other/repo', 1, '外', 'alice', 'NONE', 'merged', '2026-12-02T00:00:00Z'),
		      ('gh:PR_m', '', 0, '', '', '', '', '')`)
	exec(`UPDATE gh_pulls SET missing = 1 WHERE id = 'gh:PR_m'`)
	link := func(pull, task, state, origin, actor string) {
		t.Helper()
		place := "asana"
		if len(task) > 5 && task[:5] == "desk:" {
			place = "desk"
		}
		exec(`INSERT INTO item_links(kind, src_place, src_id, dst_place, dst_id, state, origin, actor)
			VALUES('ref', 'github', ?, ?, ?, ?, ?, ?)`, pull, place, task, state, origin, actor)
	}
	link("gh:PR_1", "111", "active", "text", "")
	link("gh:PR_1", "222", "active", "manual", "tui")
	link("gh:PR_2", "111", "active", "text", "")
	link("gh:PR_2", "111", "active", "manual", "cli:agent")
	link("gh:PR_2", "333", "active", "text", "")
	link("gh:PR_2", "333", "removed", "manual", "mcp:claude")
	link("gh:PR_1", "444", "removed", "manual", "tui")
	link("gh:PR_1", onDesk, "active", "text", "")
	link("gh:PR_1", sent, "active", "text", "")
	link("gh:PR_1", deleted, "active", "manual", "tui")
	link("gh:PR_none", "555", "active", "manual", "tui")
	link("gh:PR_m", "666", "active", "text", "")
	return pairFixture{s: s, onDesk: onDesk, sent: sent, deleted: deleted,
		tasks: []string{"111", "222", "333", "444", "555", "666", onDesk, sent, deleted},
		pulls: []string{"gh:PR_1", "gh:PR_2", "gh:PR_m", "gh:PR_none"}}
}

type pairKey struct {
	Pull, Task, Link, Actor string
	Removed                 bool
}

func keysOf(ps []readmodel.PullLinkPair) []pairKey {
	out := make([]pairKey, len(ps))
	for i, p := range ps {
		out[i] = pairKey{p.Pull.ID, p.Task, p.Link, p.Actor, p.Removed}
	}
	return out
}

// 7 章 1: every pair, in the order of design 1 章, none to a desk task sent or deleted.
func TestPullLinkIndexAll(t *testing.T) {
	f := pairStore(t)
	got, err := f.s.PullLinkIndex(context.Background(), nil)
	must(t, err)
	want := []pairKey{
		{"gh:PR_1", "111", "text", "", false},
		{"gh:PR_1", "222", "manual", "tui", false},
		{"gh:PR_1", "444", "manual", "tui", true},
		{"gh:PR_1", f.onDesk, "text", "", false},
		{"gh:PR_2", "111", "manual", "cli:agent", false},
		{"gh:PR_2", "333", "manual", "mcp:claude", true},
		{"gh:PR_m", "666", "text", "", false},
		{"gh:PR_none", "555", "manual", "tui", false},
	}
	if k := keysOf(got); !slices.Equal(k, want) {
		t.Fatalf("pairs:\n got %v\nwant %v", k, want)
	}
	p1, p2, pm, pn := got[0].Pull, got[4].Pull, got[6].Pull, got[7].Pull
	if p1.Repo != "amasok/Asagao" || p1.Number != 2 || p1.URL != "https://github.com/amasok/Asagao/pull/2" || p1.External || p1.State != "open" || p1.Title != "直す" {
		t.Errorf("own pull = %+v", p1)
	}
	if !p2.External || p2.Author != "alice" || p2.State != "merged" {
		t.Errorf("outsider's pull = %+v", p2)
	}
	if !pm.Missing || pm.Repo != "" || pm.Pending {
		t.Errorf("missing pull = %+v", pm)
	}
	if !pn.Pending || pn.Repo != "" || pn.URL != "" {
		t.Errorf("pending pull = %+v", pn)
	}
}

// 7 章 2: the pairs not removed are TaskPulls' for every task and GitHubLinkedTasks' for
// every pull request.
func TestPullLinkIndexMatchesTheOtherReads(t *testing.T) {
	ctx := context.Background()
	f := pairStore(t)
	all, err := f.s.PullLinkIndex(ctx, nil)
	must(t, err)
	byTask, err := f.s.TaskPulls(ctx, f.tasks)
	must(t, err)
	for _, task := range f.tasks {
		var want, got []pairKey
		for _, p := range all {
			if p.Task == task && !p.Removed {
				want = append(want, pairKey{p.Pull.ID, task, p.Link, p.Actor, false})
			}
		}
		for _, p := range byTask[task] {
			got = append(got, pairKey{p.ID, task, p.Link, p.Actor, false})
		}
		slices.SortFunc(got, func(a, b pairKey) int { return cmp.Compare(a.Pull, b.Pull) })
		slices.SortFunc(want, func(a, b pairKey) int { return cmp.Compare(a.Pull, b.Pull) })
		if !slices.Equal(got, want) {
			t.Errorf("task %s: TaskPulls %v, index %v", task, got, want)
		}
	}
	for _, pull := range f.pulls {
		var want []string
		for _, p := range all {
			if p.Pull.ID == pull && !p.Removed {
				want = append(want, p.Task)
			}
		}
		got, err := f.s.GitHubLinkedTasks(ctx, pull)
		must(t, err)
		slices.Sort(want)
		if !slices.Equal(got, want) {
			t.Errorf("pull %s: GitHubLinkedTasks %v, index %v", pull, got, want)
		}
	}
}

// 7 章 3: repos (lower case, as the app gives them) match whatever case GitHub keeps, and
// leave out the pull requests not kept.
func TestPullLinkIndexRepos(t *testing.T) {
	f := pairStore(t)
	got, err := f.s.PullLinkIndex(context.Background(), []string{"amasok/asagao"})
	must(t, err)
	for _, p := range got {
		if p.Pull.ID != "gh:PR_1" {
			t.Fatalf("other pull with repos: %+v", p)
		}
	}
	if len(got) != 4 {
		t.Fatalf("pairs of amasok/asagao = %d, want 4", len(got))
	}
	got, err = f.s.PullLinkIndex(context.Background(), []string{"amasok/asagao", "other/repo"})
	must(t, err)
	if len(got) != 6 {
		t.Fatalf("pairs of both = %d, want 6", len(got))
	}
}
