package ghsync

import (
	"context"
	"errors"
	"testing"
	"time"

	ghmodel "github.com/amasok/asagao/internal/github/model"
	"github.com/amasok/asagao/internal/readmodel"
)

// details are what the fake answers for PullDetails (by node id).
var fakeDetails = map[string]ghmodel.Details{}

func (f *fakeClient) PullDetails(ctx context.Context, id string) (ghmodel.PullDetails, error) {
	if err := f.next("details " + id); err != nil {
		return ghmodel.PullDetails{Viewer: f.viewer}, err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	p, ok := f.nodes[id]
	if !ok {
		return ghmodel.PullDetails{Viewer: f.viewer, Rate: f.rate}, ghmodel.ErrPullNotFound
	}
	return ghmodel.PullDetails{Pull: p, Details: fakeDetails[id], Viewer: f.viewer, Rate: f.rate}, nil
}

// Details fetch a kept pull request's comments with it, once a minute at most; not while
// paused nor at another generation; a pull request not kept is not asked for; one gone is
// marked missing; a rate limit met pauses.
func TestDetails(t *testing.T) {
	ctx := context.Background()
	st := openStore(t)
	f := newFake()
	open := pr("PR_1", "amasok/asagao", t0, taskRef)
	f.repos["amasok/asagao"] = []ghmodel.Pull{open}
	now := t0
	p := provider(f, st, Config{Repos: []string{"amasok/asagao"}, Now: func() time.Time { return now }})
	syncOnce(t, p)

	open.CI = "failure"
	f.nodes["PR_1"] = open
	fakeDetails["PR_1"] = ghmodel.Details{Threads: []ghmodel.Thread{{Path: "a.go", Line: 3, Comments: []ghmodel.Comment{{Author: "bob", Body: "直して"}}}},
		Reviews: []ghmodel.ReviewBody{{Author: "bob", State: "changes_requested", Body: "全体に"}}}
	t.Cleanup(func() { delete(fakeDetails, "PR_1") })

	asked := f.requests
	if err := p.Details(ctx, "gh:PR_1"); err != nil {
		t.Fatal(err)
	}
	d, err := st.GitHubPullDetail(ctx, "gh:PR_1")
	if err != nil || len(d.Threads) != 1 || d.Threads[0].Comments[0].Body != "直して" || len(d.ReviewBodies) != 1 || d.CI != "failure" || d.DetailsFetchedAt == "" {
		t.Fatalf("detail %+v, %v", d, err)
	}
	if f.requests != asked+1 {
		t.Errorf("%d requests", f.requests-asked)
	}
	now = t0.Add(DetailsInterval - time.Second)
	if err := p.Details(ctx, "gh:PR_1"); err != nil || f.requests != asked+1 {
		t.Errorf("asked again within a minute: %v", err)
	}
	if err := p.Details(ctx, "gh:PR_unknown"); err != nil || f.requests != asked+1 {
		t.Errorf("a pull request not kept was asked for: %v", err)
	}

	// Gone: marked missing.
	now = t0.Add(2 * DetailsInterval)
	delete(f.nodes, "PR_1")
	if err := p.Details(ctx, "PR_1"); err != nil {
		t.Fatal(err)
	}
	if d, _ := st.GitHubPullDetail(ctx, "gh:PR_1"); !d.Missing {
		t.Errorf("not missing: %+v", d)
	}
	// Missing, or failing: not asked again within a minute either.
	asked = f.requests
	now = now.Add(DetailsInterval - time.Second)
	if err := p.Details(ctx, "PR_1"); err != nil || f.requests != asked {
		t.Errorf("a missing one asked again within a minute: %v, %d requests", err, f.requests-asked)
	}
	now = now.Add(DetailsInterval)
	f.fail[f.requests+1] = errors.New("502")
	if err := p.Details(ctx, "PR_1"); err == nil {
		t.Fatal("no failure")
	}
	asked = f.requests
	now = now.Add(DetailsInterval / 2)
	if err := p.Details(ctx, "PR_1"); err != nil || f.requests != asked {
		t.Errorf("a failed one asked again within a minute: %v, %d requests", err, f.requests-asked)
	}
	if s := state(t, st); len(s) == 0 || s[keyDetailsAsked+"PR_1"] == "" {
		t.Errorf("no mark of the ask: %v", s)
	}

	// A rate limit pauses; nothing is asked while paused.
	f.nodes["PR_1"] = open
	now = t0.Add(6 * DetailsInterval)
	f.fail[f.requests+1] = &ghmodel.RateLimitedError{Until: now.Add(10 * time.Minute)}
	var rl *ghmodel.RateLimitedError
	if err := p.Details(ctx, "PR_1"); !errors.As(err, &rl) {
		t.Fatalf("rate limit: %v", err)
	}
	asked = f.requests
	if err := p.Details(ctx, "PR_1"); !errors.As(err, &rl) || f.requests != asked {
		t.Errorf("paused: %v, %d requests", err, f.requests-asked)
	}
	if _, err := p.Pull(ctx, readmodel.PullSpec{ID: "gh:PR_1"}); !errors.As(err, &rl) || f.requests != asked {
		t.Errorf("paused, Pull: %v", err)
	}

	// Another generation: nothing asked.
	now = t0.Add(time.Hour)
	if _, err := st.BumpGitHubGeneration(ctx); err != nil {
		t.Fatal(err)
	}
	if err := p.Details(ctx, "PR_1"); !errors.Is(err, readmodel.ErrGitHubGeneration) || f.requests != asked {
		t.Errorf("another generation: %v", err)
	}
}

// A rate limit met by Pull (a link by hand) pauses GitHub's sync as one met by a sync.
func TestPullRecordsThePause(t *testing.T) {
	ctx := context.Background()
	st := openStore(t)
	f := newFake()
	p := provider(f, st, Config{})
	f.fail[1] = &ghmodel.RateLimitedError{Until: t0.Add(20 * time.Minute)}
	if _, err := p.Pull(ctx, readmodel.PullSpec{Repo: "amasok/asagao", Number: 5}); err == nil {
		t.Fatal("no error")
	}
	res := syncOnce(t, p)
	if res.Skipped != "rate_limit" || f.requests != 1 {
		t.Errorf("not paused: %+v, %d requests", res, f.requests)
	}
}

// A sync without an error records when it ended (synced_at); a refused token is a login
// problem the view says.
func TestSyncRecordsItsOutcome(t *testing.T) {
	ctx := context.Background()
	st := openStore(t)
	f := newFake()
	now := t0
	p := provider(f, st, Config{Now: func() time.Time { return now }})
	if _, err := st.LoginGitHub(ctx); err != nil {
		t.Fatal(err)
	}
	p.cfg.Generation = 1
	syncOnce(t, p)
	v, err := st.GitHubView(ctx)
	if err != nil || !v.InUse || !v.SyncedAt.Equal(t0) || v.Error != "" || v.LoginProblem {
		t.Fatalf("view %+v, %v", v, err)
	}
	now = t0.Add(time.Hour)
	f.repos["amasok/asagao"] = nil
	p.cfg.Repos = []string{"amasok/asagao"}
	f.fail[f.requests+1] = ghmodel.ErrUnauthorized
	if _, err := p.Sync(ctx, readmodel.SyncOptions{Interactive: true}); !errors.Is(err, readmodel.ErrTokenRefused) {
		t.Fatalf("err %v", err)
	}
	v, _ = st.GitHubView(ctx)
	if !v.SyncedAt.Equal(t0) || !v.AskedAt.Equal(now) || v.Error == "" || !v.LoginProblem {
		t.Errorf("view %+v", v)
	}
}
