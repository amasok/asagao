package store

import (
	"context"
	"errors"
	"fmt"
	"testing"

	"github.com/amasok/asagao/internal/readmodel"
)

func manualRow(t *testing.T, st *Store, pull, task string) (state, actor string) {
	t.Helper()
	err := st.db.QueryRowContext(context.Background(), `SELECT state, actor FROM item_links WHERE origin = 'manual'
		AND src_id = ? AND dst_id = ?`, pull, task).Scan(&state, &actor)
	if err != nil {
		t.Fatalf("manual row of %s %s: %v", pull, task, err)
	}
	return state, actor
}

// An agent leaves what the TUI decided of a pair: it neither links again a pair the TUI
// removed, nor removes one the TUI linked, nor takes the row over by doing it again.
func TestSetPullLinkAgentLeavesTheTUI(t *testing.T) {
	ctx := context.Background()
	st := openGH(t)
	agent := func(remove bool) readmodel.ManualLink {
		return readmodel.ManualLink{Pull: "gh:PR_a", Task: "111", Actor: "mcp:x", Agent: true, Remove: remove}
	}
	must(t, st.UnlinkManual(ctx, "gh:PR_a", "111", "tui", ghNow))
	if err := st.SetPullLink(ctx, agent(false), ghNow); !errors.Is(err, readmodel.ErrPullUnlinkedInTUI) {
		t.Errorf("an agent linked a pair the TUI removed: %v", err)
	}
	must(t, st.SetPullLink(ctx, agent(true), ghNow)) // removed already: nothing to do
	if s, a := manualRow(t, st, "gh:PR_a", "111"); s != "removed" || a != "tui" {
		t.Errorf("the TUI's removal became %s by %s", s, a)
	}

	must(t, st.LinkManual(ctx, "gh:PR_a", "111", "tui", ghNow))
	if err := st.SetPullLink(ctx, agent(true), ghNow); !errors.Is(err, readmodel.ErrPullLinkedInTUI) {
		t.Errorf("an agent removed a pair the TUI linked: %v", err)
	}
	must(t, st.SetPullLink(ctx, agent(false), ghNow)) // linked already
	if s, a := manualRow(t, st, "gh:PR_a", "111"); s != "active" || a != "tui" {
		t.Errorf("the TUI's link became %s by %s (an agent could remove it next)", s, a)
	}

	// What an agent did, another agent (or the CLI) may undo.
	must(t, st.SetPullLink(ctx, readmodel.ManualLink{Pull: "gh:PR_b", Task: "111", Actor: "cli:agent", Agent: true}, ghNow))
	must(t, st.SetPullLink(ctx, readmodel.ManualLink{Pull: "gh:PR_b", Task: "111", Actor: "mcp:y", Agent: true, Remove: true}, ghNow))
	if s, a := manualRow(t, st, "gh:PR_b", "111"); s != "removed" || a != "mcp:y" {
		t.Errorf("got %s by %s", s, a)
	}
	// The TUI may do anything.
	must(t, st.LinkManual(ctx, "gh:PR_b", "111", "tui", ghNow))
	if s, a := manualRow(t, st, "gh:PR_b", "111"); s != "active" || a != "tui" {
		t.Errorf("got %s by %s", s, a)
	}
}

// A task takes Max pull requests by hand; linking one of them again is no new one; a
// removed one does not count.
func TestSetPullLinkMax(t *testing.T) {
	ctx := context.Background()
	st := openGH(t)
	link := func(pull string) error {
		return st.SetPullLink(ctx, readmodel.ManualLink{Pull: pull, Task: "111", Actor: "mcp:x", Agent: true, Max: 3}, ghNow)
	}
	for i := range 3 {
		must(t, link(fmt.Sprintf("gh:PR_%d", i)))
	}
	if err := link("gh:PR_x"); !errors.Is(err, readmodel.ErrPullLinkLimit) {
		t.Fatalf("the fourth: %v", err)
	}
	must(t, link("gh:PR_0"))
	must(t, st.SetPullLink(ctx, readmodel.ManualLink{Pull: "gh:PR_1", Task: "111", Actor: "mcp:x", Agent: true, Remove: true}, ghNow))
	must(t, link("gh:PR_x"))
	// Another task is not bounded by this one's.
	must(t, st.SetPullLink(ctx, readmodel.ManualLink{Pull: "gh:PR_y", Task: "222", Actor: "mcp:x", Agent: true, Max: 3}, ghNow))
	if n := count(t, st, "SELECT count(*) FROM item_links WHERE origin = 'manual' AND state = 'active' AND dst_id = '111'"); n != 3 {
		t.Errorf("active = %d", n)
	}
}

// The pull request fetched for the link is written with it, even without references; at
// another generation (a logout since) nothing is written.
func TestSetPullLinkFetched(t *testing.T) {
	ctx := context.Background()
	st := openGH(t)
	fp := &readmodel.FetchedPull{Pull: pulled("PR_n", ghNow), Generation: 0}
	must(t, st.SetPullLink(ctx, readmodel.ManualLink{Pull: "gh:PR_n", Task: "111", Actor: "tui", Fetched: fp}, ghNow))
	if id, err := st.GitHubPullOf(ctx, readmodel.PullSpec{Repo: "AMASOK/Asagao", Number: 1}); err != nil || id != "gh:PR_n" {
		t.Errorf("GitHubPullOf = %q, %v", id, err)
	}
	if got, _ := st.GitHubLinkedTasks(ctx, "gh:PR_n"); len(got) != 1 || got[0] != "111" {
		t.Errorf("linked = %v", got)
	}

	if _, err := st.BumpGitHubGeneration(ctx); err != nil {
		t.Fatal(err)
	}
	old := &readmodel.FetchedPull{Pull: pulled("PR_o", ghNow), Generation: 0}
	err := st.SetPullLink(ctx, readmodel.ManualLink{Pull: "gh:PR_o", Task: "111", Actor: "tui", Fetched: old}, ghNow)
	if !errors.Is(err, readmodel.ErrGitHubGeneration) {
		t.Fatalf("an old generation: %v", err)
	}
	if n := count(t, st, "SELECT count(*) FROM item_links WHERE src_id = 'gh:PR_o'") + count(t, st, "SELECT count(*) FROM gh_pulls WHERE id = 'gh:PR_o'"); n != 0 {
		t.Errorf("an old generation wrote %d rows", n)
	}
}

// GitHubPullOf finds a kept pull request by its id or repository and number, not one kept
// only as missing.
func TestGitHubPullOf(t *testing.T) {
	ctx := context.Background()
	st := openGH(t)
	if _, err := st.SaveGitHub(ctx, 0, readmodel.GitHubSave{Pulls: []readmodel.PulledPR{pulled("PR_a", ghNow, readmodel.PullRef{TaskGID: "111"})},
		Missing: []string{"PR_m"}}, ghNow); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		spec readmodel.PullSpec
		want string
	}{
		{readmodel.PullSpec{ID: "gh:PR_a"}, "gh:PR_a"},
		{readmodel.PullSpec{Repo: "amasok/asagao", Number: 1}, "gh:PR_a"},
		{readmodel.PullSpec{Repo: "amasok/asagao", Number: 2}, ""},
		{readmodel.PullSpec{Repo: "amasok/other", Number: 1}, ""},
		{readmodel.PullSpec{ID: "gh:PR_m"}, ""},
	} {
		got, err := st.GitHubPullOf(ctx, tc.spec)
		if tc.want == "" {
			if !errors.Is(err, readmodel.ErrNotFound) {
				t.Errorf("%+v: %q, %v", tc.spec, got, err)
			}
		} else if got != tc.want || err != nil {
			t.Errorf("%+v: %q, %v", tc.spec, got, err)
		}
	}
}

// The links made or removed by hand are what a sync does not bring back: a migration that
// cannot keep a copy stops for them (desk_irreplaceable.go).
func TestIrreplaceableManualLinks(t *testing.T) {
	ctx := context.Background()
	st := openGH(t)
	if _, err := st.SaveGitHub(ctx, 0, readmodel.GitHubSave{Pulls: []readmodel.PulledPR{pulled("PR_a", ghNow, readmodel.PullRef{TaskGID: "111"})}}, ghNow); err != nil {
		t.Fatal(err)
	}
	must(t, st.SetGitHubRefs(ctx, "gh:PR_a", ghVersion(t, st, "gh:PR_a"), []string{"111"}, false, "", ghNow))
	if got, err := st.irreplaceable(ctx); err != nil || got != "" {
		t.Fatalf("a link from the text is irreplaceable: %q, %v", got, err)
	}
	must(t, st.UnlinkManual(ctx, "gh:PR_a", "111", "tui", ghNow))
	if got, err := st.irreplaceable(ctx); err != nil || got != "手で結んだ・外した PR の結び付け" {
		t.Errorf("got %q, %v", got, err)
	}
	exec := func(q string) {
		t.Helper()
		if _, err := st.db.ExecContext(ctx, q); err != nil {
			t.Fatal(err)
		}
	}
	exec("CREATE TABLE desk_zzz (x)")
	exec("INSERT INTO desk_zzz VALUES(1)")
	if got, _ := st.irreplaceable(ctx); got != "ローカルだけのデータと手で結んだ・外した PR の結び付け" {
		t.Errorf("got %q", got)
	}
	exec("DROP TABLE item_links") // an older version
	if got, err := st.irreplaceable(ctx); err != nil || got != "ローカルだけのデータ" {
		t.Errorf("without item_links: %q, %v", got, err)
	}
}
