package store

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	ghmodel "github.com/amasok/asagao/internal/github/model"
	"github.com/amasok/asagao/internal/readmodel"
)

// TaskPulls reads each task's shown pull requests in one query: a pair read from the text
// and linked by hand is one ("manual", with its actor); a removed pair is not shown; a link
// whose pull request is not kept is pending; one missing is missing. The URL is built, the
// author association says whether it is external, and control characters do not come out.
func TestTaskPulls(t *testing.T) {
	ctx := context.Background()
	st := openGH(t)
	const t1, t2 = "1204567890123456", "1204567890123457"
	a := pulled("PR_a", ghNow, readmodel.PullRef{TaskGID: t1})
	a.Title, a.AuthorAssociation, a.Author = "直す\x1b[31m", "CONTRIBUTOR", "stranger"
	a.Requests = []ghmodel.Request{{Login: "carol\x07"}}
	b := pulled("PR_b", ghNow.Add(-time.Hour), readmodel.PullRef{TaskGID: t1}, readmodel.PullRef{TaskGID: t2})
	b.Number, b.AuthorAssociation = 2, "MEMBER"
	c := pulled("PR_c", ghNow, readmodel.PullRef{TaskGID: t2})
	w := readmodel.GitHubSave{Pulls: []readmodel.PulledPR{a, b, c}, State: map[string]string{"viewer_login": "me"}}
	if _, err := st.SaveGitHub(ctx, 0, w, ghNow); err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{"gh:PR_a", "gh:PR_b", "gh:PR_c"} {
		tasks := []string{t1}
		if p != "gh:PR_a" {
			tasks = []string{t2}
			if p == "gh:PR_b" {
				tasks = []string{t1, t2}
			}
		}
		if err := st.SetGitHubRefs(ctx, p, fetchedAt(t, st, p), tasks, false, "", ghNow); err != nil {
			t.Fatal(err)
		}
	}
	// a: also by hand (one, manual); c: removed by hand from t2; PR_new: linked, not kept.
	if err := st.LinkManual(ctx, "gh:PR_a", t1, "mcp:claude", ghNow); err != nil {
		t.Fatal(err)
	}
	if err := st.UnlinkManual(ctx, "gh:PR_c", t2, "cli:agent", ghNow); err != nil {
		t.Fatal(err)
	}
	if err := st.LinkManual(ctx, "gh:PR_new", t2, "tui", ghNow); err != nil {
		t.Fatal(err)
	}
	if _, err := st.SaveGitHub(ctx, 0, readmodel.GitHubSave{Missing: []string{"PR_gone"}, State: map[string]string{}}, ghNow); err != nil {
		t.Fatal(err)
	}
	if err := st.LinkManual(ctx, "gh:PR_gone", t2, "tui", ghNow); err != nil {
		t.Fatal(err)
	}

	got, err := st.TaskPulls(ctx, []string{t1, t2, "999"})
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || len(got[t1]) != 2 || len(got[t2]) != 3 {
		t.Fatalf("got %+v", got)
	}
	pa := got[t1][0]
	if pa.ID != "gh:PR_a" || pa.Link != "manual" || pa.Actor != "mcp:claude" || !pa.External || pa.Title != "直す[31m" ||
		pa.URL != "https://github.com/amasok/asagao/pull/1" || pa.Requested[0].Login != "carol" || pa.Task != t1 {
		t.Errorf("a = %+v", pa)
	}
	if pb := got[t1][1]; pb.ID != "gh:PR_b" || pb.Link != "text" || pb.External || pb.Number != 2 {
		t.Errorf("b = %+v", pb)
	}
	seen := map[string]readmodel.PullSummary{}
	for _, p := range got[t2] {
		seen[p.ID] = p
	}
	if _, ok := seen["gh:PR_c"]; ok {
		t.Error("a removed pair is shown")
	}
	if p := seen["gh:PR_new"]; !p.Pending || p.URL != "" {
		t.Errorf("not kept: %+v", p)
	}
	if p := seen["gh:PR_gone"]; !p.Missing || p.Pending {
		t.Errorf("missing: %+v", p)
	}

	removed, err := st.PullsRemovedByAI(ctx, t2)
	if err != nil || len(removed) != 1 || removed[0].ID != "gh:PR_c" || removed[0].Actor != "cli:agent" || removed[0].Number != 1 {
		t.Errorf("removed by AI = %+v, %v", removed, err)
	}
	if err := st.UnlinkManual(ctx, "gh:PR_b", t1, "tui", ghNow); err != nil {
		t.Fatal(err)
	}
	if removed, _ := st.PullsRemovedByAI(ctx, t1); len(removed) != 0 {
		t.Errorf("removed in the TUI is not the AI's: %+v", removed)
	}
}

func fetchedAt(t *testing.T, st *Store, id string) string {
	t.Helper()
	var v string
	if err := st.db.QueryRow("SELECT fetched_at FROM gh_pulls WHERE id = ?", id).Scan(&v); err != nil {
		t.Fatal(err)
	}
	return v
}

// The details are written with the pull request, at the generation only, and only over a
// pull request kept; they are read back with the tasks it is linked to.
func TestGitHubPullDetails(t *testing.T) {
	ctx := context.Background()
	st := openGH(t)
	const task = "1204567890123456"
	a := pulled("PR_a", ghNow, readmodel.PullRef{TaskGID: task})
	if _, err := st.SaveGitHub(ctx, 0, readmodel.GitHubSave{Pulls: []readmodel.PulledPR{a}, State: map[string]string{}}, ghNow); err != nil {
		t.Fatal(err)
	}
	if err := st.SetGitHubRefs(ctx, "gh:PR_a", fetchedAt(t, st, "gh:PR_a"), []string{task}, false, "", ghNow); err != nil {
		t.Fatal(err)
	}
	d, err := st.GitHubPullDetail(ctx, "PR_a")
	if err != nil || d.Threads != nil || d.DetailsFetchedAt != "" || len(d.Tasks) != 1 {
		t.Fatalf("before: %+v, %v", d, err)
	}
	kept, at, err := st.GitHubDetailsFetchedAt(ctx, "PR_a")
	if err != nil || !kept || !at.IsZero() {
		t.Fatalf("fetched at %v %v %v", kept, at, err)
	}

	a.CI = "failure"
	det := ghmodel.Details{Threads: []ghmodel.Thread{{Path: "x.go\x1b]0;t\x07", Comments: []ghmodel.Comment{{Author: "bob", Body: "本文\x1b[2J"}}}},
		Reviews: []ghmodel.ReviewBody{{Author: "bob", State: "approved", Body: "よい"}}, Omitted: 3}
	later := ghNow.Add(time.Minute)
	if err := st.SaveGitHubDetails(ctx, 0, a, det, later); err != nil {
		t.Fatal(err)
	}
	d, err = st.GitHubPullDetail(ctx, "gh:PR_a")
	if err != nil || len(d.Threads) != 1 || d.Omitted != 3 || d.CI != "failure" || len(d.ReviewBodies) != 1 || d.ReviewBodies[0].Body != "よい" {
		t.Fatalf("after: %+v, %v", d, err)
	}
	if th := d.Threads[0]; th.Path != "x.go]0;t" || th.Comments[0].Body != "本文[2J" {
		t.Errorf("control characters came out: %q %q", th.Path, th.Comments[0].Body)
	}
	if _, at, _ := st.GitHubDetailsFetchedAt(ctx, "PR_a"); !at.Equal(later) {
		t.Errorf("fetched at %v", at)
	}

	// Who wrote each text is decided when read (an outsider's comment on an insider's pull
	// request; what was kept is never taken for it), and HTML's characters keep their size.
	det2 := ghmodel.Details{Threads: []ghmodel.Thread{{Path: "y.go", Comments: []ghmodel.Comment{
		{Author: "bob", AuthorAssociation: "MEMBER", Body: "a", External: true},
		{Author: "stranger", AuthorAssociation: "CONTRIBUTOR", Body: "<b>&"}}}},
		Reviews: []ghmodel.ReviewBody{{Author: "x", AuthorAssociation: "NONE", State: "commented", Body: "<>"}}}
	if err := st.SaveGitHubDetails(ctx, 0, a, det2, later); err != nil {
		t.Fatal(err)
	}
	d, err = st.GitHubPullDetail(ctx, "gh:PR_a")
	if err != nil || len(d.Threads) != 1 || len(d.Threads[0].Comments) != 2 || len(d.ReviewBodies) != 1 {
		t.Fatalf("outsiders: %+v, %v", d, err)
	}
	if c := d.Threads[0].Comments; c[0].External || !c[1].External || c[1].Body != "<b>&" || !d.ReviewBodies[0].External {
		t.Errorf("outsiders: %+v %+v", c, d.ReviewBodies)
	}
	var raw string
	if err := st.db.QueryRowContext(ctx, "SELECT threads FROM gh_pulls WHERE id = 'gh:PR_a'").Scan(&raw); err != nil || !strings.Contains(raw, "<b>&") {
		t.Errorf("kept escaped: %q %v", raw, err)
	}

	if err := st.SaveGitHubDetails(ctx, 0, pulled("PR_unknown", ghNow), det, later); err != nil {
		t.Fatal(err)
	}
	if _, err := st.GitHubPullDetail(ctx, "PR_unknown"); !errors.Is(err, readmodel.ErrNotFound) {
		t.Errorf("a pull request not kept was written: %v", err)
	}
	if _, err := st.BumpGitHubGeneration(ctx); err != nil {
		t.Fatal(err)
	}
	if err := st.SaveGitHubDetails(ctx, 0, a, det, later); !errors.Is(err, readmodel.ErrGitHubGeneration) {
		t.Errorf("another generation: %v", err)
	}
}

// GitHub is in use once a login is recorded; not after a logout, nor for a sync's state left.
func TestGitHubViewInUse(t *testing.T) {
	ctx := context.Background()
	st := openGH(t)
	if v, err := st.GitHubView(ctx); err != nil || v.InUse {
		t.Fatalf("new: %+v %v", v, err)
	}
	if _, err := st.LoginGitHub(ctx); err != nil {
		t.Fatal(err)
	}
	if v, _ := st.GitHubView(ctx); !v.InUse {
		t.Error("logged in")
	}
	if err := st.ResetGitHub(ctx); err != nil {
		t.Fatal(err)
	}
	if v, _ := st.GitHubView(ctx); v.InUse {
		t.Error("logged out")
	}
	g, _ := st.GitHubGeneration(ctx)
	if _, err := st.SaveGitHub(ctx, g, readmodel.GitHubSave{State: map[string]string{"fetched_at": "2026-12-02T09:00:00Z",
		"synced_at": "2026-12-02T08:00:00Z", "last_error": "x", "login_problem": "1", "paused_until": "2026-12-02T10:00:00Z"}}, ghNow); err != nil {
		t.Fatal(err)
	}
	// A sync left without a login (gh's token, then the settings changed): not in use by
	// the store's say (the app adds the settings').
	v, _ := st.GitHubView(ctx)
	if v.InUse || v.SyncedAt.Hour() != 8 || v.AskedAt.Hour() != 9 || v.Error != "x" || !v.LoginProblem || v.PausedUntil.Hour() != 10 {
		t.Errorf("view %+v", v)
	}
}
