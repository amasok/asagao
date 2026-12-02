package ghsync

import (
	"context"
	"errors"
	"testing"
	"time"

	ghmodel "github.com/amasok/asagao/internal/github/model"
	"github.com/amasok/asagao/internal/readmodel"
	"github.com/amasok/asagao/internal/store"
)

// bumpingClient bumps GitHub's login generation while a details request is on its way, as a
// login in another process would.
type bumpingClient struct {
	*fakeClient
	st *store.Store
}

func (b bumpingClient) PullDetails(ctx context.Context, id string) (ghmodel.PullDetails, error) {
	if _, err := b.st.BumpGitHubGeneration(ctx); err != nil {
		panic(err)
	}
	return b.fakeClient.PullDetails(ctx, id)
}

func keptPull(t *testing.T) (*store.Store, *fakeClient, *Provider, *time.Time) {
	t.Helper()
	st := openStore(t)
	f := newFake()
	f.repos["amasok/asagao"] = []ghmodel.Pull{pr("PR_1", "amasok/asagao", t0, taskRef)}
	now := t0
	p := provider(f, st, Config{Repos: []string{"amasok/asagao"}, Now: func() time.Time { return now }})
	syncOnce(t, p)
	f.nodes["PR_1"] = pr("PR_1", "amasok/asagao", t0, taskRef)
	return st, f, p, &now
}

// A login in the middle of a fetch: the details are not written (nothing of the old
// account's PR lands in the new generation).
func TestDetailsGenerationChangesMidFetch(t *testing.T) {
	ctx := context.Background()
	st, f, p, _ := keptPull(t)
	p.c = bumpingClient{f, st}
	fakeDetails["PR_1"] = ghmodel.Details{Threads: []ghmodel.Thread{{Path: "a.go", Comments: []ghmodel.Comment{{Body: "x"}}}}}
	t.Cleanup(func() { delete(fakeDetails, "PR_1") })
	if err := p.Details(ctx, "PR_1"); err == nil {
		t.Fatal("no error after the generation changed")
	}
	if d, err := st.GitHubPullDetail(ctx, "PR_1"); err == nil && (len(d.Threads) != 0 || d.DetailsFetchedAt != "") {
		t.Errorf("details written at another generation: %+v", d)
	}
}

// Another account's token (the viewer differs): neither details nor a missing mark are
// written, whether GitHub answered or said not found.
func TestDetailsOtherViewerWritesNothing(t *testing.T) {
	ctx := context.Background()
	st, f, p, now := keptPull(t)
	*now = t0.Add(time.Hour)
	f.viewer = ghmodel.Viewer{ID: "U_other", Login: "other"}
	fakeDetails["PR_1"] = ghmodel.Details{Threads: []ghmodel.Thread{{Path: "a.go"}}}
	t.Cleanup(func() { delete(fakeDetails, "PR_1") })
	if err := p.Details(ctx, "PR_1"); !errors.Is(err, readmodel.ErrGitHubGeneration) {
		t.Errorf("answered: %v", err)
	}
	delete(f.nodes, "PR_1")
	*now = now.Add(DetailsInterval) // (the first ask counts against the interval)
	if err := p.Details(ctx, "PR_1"); !errors.Is(err, readmodel.ErrGitHubGeneration) {
		t.Errorf("not found: %v", err)
	}
	d, err := st.GitHubPullDetail(ctx, "PR_1")
	if err != nil || d.Missing || len(d.Threads) != 0 || d.DetailsFetchedAt != "" {
		t.Errorf("written for another account: %+v, %v", d, err)
	}
}

// A failure (500) writes nothing; it counts against the interval (an agent asking again
// and again after a failure uses no more points), and the next try after it is made; the
// clock stepping back does not make the details unreachable for hours.
func TestDetailsFailureAndClockStepBack(t *testing.T) {
	ctx := context.Background()
	_, f, p, now := keptPull(t)
	*now = t0.Add(time.Hour)
	f.fail[f.requests+1] = errors.New("github: 500")
	if err := p.Details(ctx, "PR_1"); err == nil {
		t.Fatal("no error")
	}
	asked := f.requests
	if err := p.Details(ctx, "PR_1"); err != nil || f.requests != asked {
		t.Fatalf("asked again within the interval after a failure: %v", err)
	}
	*now = now.Add(DetailsInterval)
	if err := p.Details(ctx, "PR_1"); err != nil || f.requests != asked+1 {
		t.Fatalf("not tried again after the interval: %v", err)
	}
	*now = t0 // the clock went back an hour
	if err := p.Details(ctx, "PR_1"); err != nil || f.requests != asked+2 {
		t.Errorf("with the clock back, details were not fetched: %v (%d)", err, f.requests-asked)
	}
}

// The interval's edge: at exactly 60 s GitHub is asked again; one nanosecond less, not.
func TestDetailsIntervalEdge(t *testing.T) {
	ctx := context.Background()
	_, f, p, now := keptPull(t)
	*now = t0.Add(time.Hour)
	if err := p.Details(ctx, "PR_1"); err != nil {
		t.Fatal(err)
	}
	asked := f.requests
	*now = now.Add(DetailsInterval - time.Nanosecond)
	if err := p.Details(ctx, "PR_1"); err != nil || f.requests != asked {
		t.Errorf("asked within the interval (%d)", f.requests-asked)
	}
	*now = now.Add(time.Nanosecond)
	if err := p.Details(ctx, "PR_1"); err != nil || f.requests != asked+1 {
		t.Errorf("not asked at the interval (%d)", f.requests-asked)
	}
}

// Few points left after the fetch pause the sync and the details; a pause ending exactly now
// lets them through.
func TestDetailsLowRateAndPauseEdge(t *testing.T) {
	ctx := context.Background()
	_, f, p, now := keptPull(t)
	*now = t0.Add(time.Hour)
	reset := now.Add(10 * time.Minute)
	f.rate = ghmodel.Rate{Known: true, Remaining: LowRemaining - 1, ResetAt: reset}
	if err := p.Details(ctx, "PR_1"); err != nil {
		t.Fatal(err)
	}
	asked := f.requests
	*now = now.Add(DetailsInterval + time.Second)
	var rl *ghmodel.RateLimitedError
	if err := p.Details(ctx, "PR_1"); !errors.As(err, &rl) || f.requests != asked {
		t.Fatalf("not paused: %v (%d)", err, f.requests-asked)
	}
	*now = reset
	f.rate = ghmodel.Rate{Known: true, Remaining: 4000, ResetAt: reset.Add(time.Hour)}
	if err := p.Details(ctx, "PR_1"); err != nil || f.requests != asked+1 {
		t.Errorf("not let through when the pause ends: %v (%d)", err, f.requests-asked)
	}
}

// Fetching details keeps a link made by hand and one taken off by an agent.
func TestDetailsKeepManualLinks(t *testing.T) {
	ctx := context.Background()
	st, f, p, now := keptPull(t)
	const other = "1209999999999999"
	if err := st.SetPullLink(ctx, readmodel.ManualLink{Pull: "gh:PR_1", Task: other, Actor: "tui"}, t0); err != nil {
		t.Fatal(err)
	}
	if err := st.SetPullLink(ctx, readmodel.ManualLink{Pull: "gh:PR_1", Task: "1204567890123456", Actor: "mcp:x", Agent: true, Remove: true}, t0); err != nil {
		t.Fatal(err)
	}
	*now = t0.Add(time.Hour)
	f.nodes["PR_1"] = pr("PR_1", "amasok/asagao", t0, taskRef)
	if err := p.Details(ctx, "PR_1"); err != nil {
		t.Fatal(err)
	}
	m, err := st.TaskPulls(ctx, []string{other, "1204567890123456"})
	if err != nil || len(m[other]) != 1 || len(m["1204567890123456"]) != 0 {
		t.Errorf("links after details: %+v, %v", m, err)
	}
	if rm, _ := st.PullsRemovedByAI(ctx, "1204567890123456"); len(rm) != 1 {
		t.Errorf("the removal by the agent was lost: %+v", rm)
	}
}
