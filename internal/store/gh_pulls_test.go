package store

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	ghmodel "github.com/amasok/asagao/internal/github/model"
	"github.com/amasok/asagao/internal/readmodel"
)

var ghNow = time.Date(2026, 12, 2, 9, 0, 0, 0, time.UTC)

func pulled(id string, updated time.Time, refs ...readmodel.PullRef) readmodel.PulledPR {
	return readmodel.PulledPR{Pull: ghmodel.Pull{ID: id, Repo: "amasok/asagao", Number: 1, Title: "t", State: "open",
		Reviews: []ghmodel.Review{{Author: "bob", State: "approved"}}, UpdatedAt: updated}, Refs: refs}
}

// A pull request without references is kept only when kept already or linked; one with
// references is kept with its references open.
func TestSaveGitHubKeepsOnlyReferring(t *testing.T) {
	ctx := context.Background()
	st := openGH(t)
	w := readmodel.GitHubSave{Pulls: []readmodel.PulledPR{
		pulled("PR_a", ghNow, readmodel.PullRef{TaskGID: "1204567890123456"}),
		pulled("PR_b", ghNow),
	}, State: map[string]string{"pulls:amasok/asagao": "2026-12-02T09:00:00Z", "generation": "99"}}
	if _, err := st.SaveGitHub(ctx, 0, w, ghNow); err != nil {
		t.Fatal(err)
	}
	if n := count(t, st, "SELECT count(*) FROM gh_pulls"); n != 1 {
		t.Fatalf("kept %d pull requests, want only the referring one", n)
	}
	if g, _ := st.GitHubGeneration(ctx); g != 0 {
		t.Errorf("the state set the generation: %d", g)
	}
	open, err := st.GitHubOpenRefs(ctx)
	if err != nil || len(open) != 1 || open[0].ID != "gh:PR_a" || open[0].Refs[0].TaskGID != "1204567890123456" {
		t.Fatalf("open = %+v, %v", open, err)
	}
	stt, _ := st.GitHubState(ctx)
	if stt["pulls:amasok/asagao"] != "2026-12-02T09:00:00Z" {
		t.Errorf("state = %v", stt)
	}
}

// Another generation writes nothing.
func TestSaveGitHubGeneration(t *testing.T) {
	ctx := context.Background()
	st := openGH(t)
	if _, err := st.BumpGitHubGeneration(ctx); err != nil {
		t.Fatal(err)
	}
	w := readmodel.GitHubSave{Pulls: []readmodel.PulledPR{pulled("PR_a", ghNow, readmodel.PullRef{TaskGID: "1"})},
		State: map[string]string{"k": "v"}}
	if _, err := st.SaveGitHub(ctx, 0, w, ghNow); !errors.Is(err, readmodel.ErrGitHubGeneration) {
		t.Fatalf("err = %v", err)
	}
	if n := count(t, st, "SELECT count(*) FROM gh_pulls") + count(t, st, "SELECT count(*) FROM gh_state WHERE key = 'k'"); n != 0 {
		t.Error("an old generation wrote")
	}
	if err := st.SetGitHubState(ctx, 0, map[string]string{"k": "v"}); !errors.Is(err, readmodel.ErrGitHubGeneration) {
		t.Errorf("SetGitHubState err = %v", err)
	}
	// ResetFirst empties the cache and moves the generation on.
	if _, err := st.SaveGitHub(ctx, 1, w, ghNow); err != nil {
		t.Fatal(err)
	}
	g, err := st.SaveGitHub(ctx, 1, readmodel.GitHubSave{ResetFirst: true}, ghNow)
	if err != nil || g != 2 || count(t, st, "SELECT count(*) FROM gh_pulls") != 0 {
		t.Errorf("reset: gen %d, %v", g, err)
	}
}

// Resolving links the text's tasks; references gone from the text drop its links, the
// links by hand stay; the same references keep their resolution.
func TestGitHubRefs(t *testing.T) {
	ctx := context.Background()
	st := openGH(t)
	ref := readmodel.PullRef{TaskGID: "111"}
	save := func(p readmodel.PulledPR) {
		t.Helper()
		if _, err := st.SaveGitHub(ctx, 0, readmodel.GitHubSave{Pulls: []readmodel.PulledPR{p}}, ghNow); err != nil {
			t.Fatal(err)
		}
	}
	save(pulled("PR_a", ghNow, ref))
	must(t, st.SetGitHubRefs(ctx, "gh:PR_a", []string{"111"}, false, "", ghNow))
	_, err := st.db.ExecContext(ctx, `INSERT INTO item_links(kind, src_place, src_id, dst_place, dst_id, state, origin, actor)
		VALUES('ref', 'github', 'gh:PR_a', 'asana', '222', 'active', 'manual', 'tui')`)
	must(t, err)
	if got, _ := st.GitHubLinkedTasks(ctx, "gh:PR_a"); !slices.Equal(got, []string{"111", "222"}) {
		t.Fatalf("linked = %v", got)
	}
	save(pulled("PR_a", ghNow, ref)) // the same references: resolved still
	if open, _ := st.GitHubOpenRefs(ctx); len(open) != 0 {
		t.Errorf("the same references were opened again: %+v", open)
	}
	save(pulled("PR_a", ghNow)) // the reference removed from the body
	if got, _ := st.GitHubLinkedTasks(ctx, "gh:PR_a"); !slices.Equal(got, []string{"222"}) {
		t.Errorf("after the reference went: %v", got)
	}
	// The linked pull request is to fetch again while open, and is never pruned.
	if ids, _ := st.GitHubPullsToRefetch(ctx); !slices.Equal(ids, []string{"PR_a"}) {
		t.Errorf("refetch = %v", ids)
	}
	if _, err := st.SaveGitHub(ctx, 0, readmodel.GitHubSave{PruneBefore: ghNow.Add(time.Hour)}, ghNow); err != nil {
		t.Fatal(err)
	}
	if count(t, st, "SELECT count(*) FROM gh_pulls") != 1 {
		t.Error("a linked pull request was pruned")
	}
	// Missing marks it; refetching clears the mark.
	if _, err := st.SaveGitHub(ctx, 0, readmodel.GitHubSave{Missing: []string{"PR_a"}}, ghNow); err != nil {
		t.Fatal(err)
	}
	if count(t, st, "SELECT missing FROM gh_pulls") != 1 {
		t.Error("not marked missing")
	}
	// A pull request no longer kept is left alone by SetGitHubRefs.
	must(t, st.SetGitHubRefs(ctx, "gh:PR_zz", []string{"111"}, false, "", ghNow))
	if count(t, st, "SELECT count(*) FROM item_links WHERE src_id = 'gh:PR_zz'") != 0 {
		t.Error("linked a pull request not kept")
	}
}

// A pair removed by hand is not shown even when the text refers to it; linking by hand
// twice is one row.
func TestManualLinks(t *testing.T) {
	ctx := context.Background()
	st := openGH(t)
	if _, err := st.SaveGitHub(ctx, 0, readmodel.GitHubSave{Pulls: []readmodel.PulledPR{pulled("PR_a", ghNow, readmodel.PullRef{TaskGID: "111"})}}, ghNow); err != nil {
		t.Fatal(err)
	}
	must(t, st.SetGitHubRefs(ctx, "gh:PR_a", []string{"111"}, false, "", ghNow))
	must(t, st.UnlinkManual(ctx, "gh:PR_a", "111", "tui", ghNow))
	if got, _ := st.GitHubLinkedTasks(ctx, "gh:PR_a"); len(got) != 0 {
		t.Errorf("a removed pair is shown: %v", got)
	}
	must(t, st.LinkManual(ctx, "gh:PR_a", "222", "cli:agent", ghNow))
	must(t, st.LinkManual(ctx, "gh:PR_a", "222", "mcp:x", ghNow))
	if n := count(t, st, "SELECT count(*) FROM item_links WHERE origin = 'manual' AND dst_id = '222' AND actor = 'mcp:x'"); n != 1 {
		t.Errorf("manual rows = %d", n)
	}
	if got, _ := st.GitHubLinkedTasks(ctx, "gh:PR_a"); !slices.Equal(got, []string{"222"}) {
		t.Errorf("linked = %v", got)
	}
}

func TestPruneUnlinked(t *testing.T) {
	ctx := context.Background()
	st := openGH(t)
	old := ghNow.AddDate(0, 0, -40)
	w := readmodel.GitHubSave{Pulls: []readmodel.PulledPR{pulled("PR_old", old, readmodel.PullRef{TaskGID: "1"}),
		pulled("PR_new", ghNow, readmodel.PullRef{TaskGID: "1"})}}
	if _, err := st.SaveGitHub(ctx, 0, w, ghNow); err != nil {
		t.Fatal(err)
	}
	if _, err := st.SaveGitHub(ctx, 0, readmodel.GitHubSave{PruneBefore: ghNow.AddDate(0, 0, -30)}, ghNow); err != nil {
		t.Fatal(err)
	}
	if count(t, st, "SELECT count(*) FROM gh_pulls WHERE id = 'gh:PR_new'") != 1 || count(t, st, "SELECT count(*) FROM gh_pulls") != 1 {
		t.Error("prune")
	}
}

func TestCachedTasks(t *testing.T) {
	ctx := context.Background()
	st := openGH(t)
	_, err := st.db.ExecContext(ctx, "INSERT INTO tasks(gid, name) VALUES ('111', 'a')")
	must(t, err)
	got, err := st.CachedTasks(ctx, []string{"111", "222"})
	if err != nil || !got["111"] || got["222"] {
		t.Errorf("cached = %v, %v", got, err)
	}
}

func TestTryLockGitHub(t *testing.T) {
	st := openGH(t)
	unlock, err := st.TryLockGitHub()
	if err != nil {
		t.Fatal(err)
	}
	other, err := Open(context.Background(), st.path)
	must(t, err)
	defer other.Close()
	if _, err := other.TryLockGitHub(); !errors.Is(err, readmodel.ErrGitHubBusy) {
		t.Errorf("a second lock: %v", err)
	}
	unlock()
	u2, err := other.TryLockGitHub()
	if err != nil {
		t.Fatal(err)
	}
	u2()
}
