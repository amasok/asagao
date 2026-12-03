package ghsync

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	ghmodel "github.com/amasok/asagao/internal/github/model"
	"github.com/amasok/asagao/internal/readmodel"
	"github.com/amasok/asagao/internal/store"
)

var t0 = time.Date(2026, 12, 2, 9, 0, 0, 0, time.UTC)

// fakeClient answers from pull requests by repository, a search list and ids; fail makes
// the n-th request (1-based) fail.
type fakeClient struct {
	mu       sync.Mutex
	repos    map[string][]ghmodel.Pull // newest first
	search   []ghmodel.Pull            // newest first
	nodes    map[string]ghmodel.Pull
	viewer   ghmodel.Viewer
	rate     ghmodel.Rate
	fail     map[int]error
	requests int
	queries  []string
	// The Projects (v2) (projects_test.go): by spec, the reasons of the missing ones, the
	// items by project id, the details by item id; itemFail fails the item pages asked
	// with that many items or more.
	projects    map[string]ghmodel.Project
	projMissing map[string]string
	items       map[string][]ghmodel.ProjectItem
	details     map[string]ghmodel.ItemDetails
	itemFail    map[int]error
	// Writing (push_test.go): the requests of fields set, an error for a field set
	// (by item id), and one for the next requests to set.
	sets     [][]ghmodel.FieldSet
	setFail  map[string]error
	setsFail []error
	// Sending desk tasks (send_test.go).
	send *fakeSend
}

func newFake() *fakeClient {
	return &fakeClient{repos: map[string][]ghmodel.Pull{}, nodes: map[string]ghmodel.Pull{},
		viewer: ghmodel.Viewer{ID: "U_me", Login: "me"}, fail: map[int]error{},
		projects: map[string]ghmodel.Project{}, projMissing: map[string]string{}, items: map[string][]ghmodel.ProjectItem{},
		details: map[string]ghmodel.ItemDetails{}, itemFail: map[int]error{}}
}

func (f *fakeClient) next(q string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.requests++
	f.queries = append(f.queries, q)
	return f.fail[f.requests]
}

func pageOf(all []ghmodel.Pull, after string) (ghmodel.Page, int) {
	start := 0
	if after != "" {
		fmt.Sscanf(after, "%d", &start)
	}
	end := min(start+50, len(all))
	p := ghmodel.Page{Pulls: all[start:end]}
	if end < len(all) {
		p.HasNext, p.EndCursor = true, fmt.Sprint(end)
	}
	return p, end
}

func (f *fakeClient) RepoPulls(ctx context.Context, repo, after string) (ghmodel.Page, error) {
	if err := f.next("repo " + repo + " " + after); err != nil {
		return ghmodel.Page{}, err
	}
	all, ok := f.repos[repo]
	if !ok {
		return ghmodel.Page{}, ghmodel.ErrRepoNotFound
	}
	p, _ := pageOf(all, after)
	p.Viewer, p.Rate = f.viewer, f.rate
	return p, nil
}

func (f *fakeClient) SearchPulls(ctx context.Context, q, after string) (ghmodel.Page, error) {
	if err := f.next("search " + q + " " + after); err != nil {
		return ghmodel.Page{}, err
	}
	var all []ghmodel.Pull
	_, b, _ := strings.Cut(q, "updated:<")
	before, _ := time.Parse(time.RFC3339, b)
	for _, p := range f.search {
		if before.IsZero() || p.UpdatedAt.Before(before) {
			all = append(all, p)
		}
	}
	p, _ := pageOf(all, after)
	p.Viewer, p.Rate = f.viewer, f.rate
	return p, nil
}

func (f *fakeClient) PullByNumber(ctx context.Context, repo string, number int) (ghmodel.Pull, ghmodel.Viewer, ghmodel.Rate, error) {
	if err := f.next(fmt.Sprintf("pull %s#%d", repo, number)); err != nil {
		return ghmodel.Pull{}, ghmodel.Viewer{}, ghmodel.Rate{}, err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, p := range f.nodes {
		if strings.EqualFold(p.Repo, repo) && p.Number == number {
			return p, f.viewer, f.rate, nil
		}
	}
	return ghmodel.Pull{}, f.viewer, f.rate, ghmodel.ErrPullNotFound
}

func (f *fakeClient) PullNodes(ctx context.Context, ids []string) (ghmodel.Nodes, error) {
	if err := f.next("nodes " + strings.Join(ids, ",")); err != nil {
		return ghmodel.Nodes{}, err
	}
	n := ghmodel.Nodes{Viewer: f.viewer, Rate: f.rate}
	for _, id := range ids {
		if p, ok := f.nodes[id]; ok {
			n.Pulls = append(n.Pulls, p)
		} else {
			n.Missing = append(n.Missing, id)
		}
	}
	return n, nil
}

// Pull fetches one pull request to link it, says whether it is of a watched repository or
// the viewer's, and writes nothing; it asks nothing while paused, at another generation, and
// gives nothing for another account than the cache's.
func TestPullToLink(t *testing.T) {
	ctx := context.Background()
	st := openStore(t)
	f := newFake()
	mine := pr("PR_m", "Amasok/Asagao", t0, taskRef)
	mine.Number, mine.Author = 5, "ME"
	other := pr("PR_o", "someone/else", t0, "")
	other.Number, other.Author = 6, "eve"
	f.nodes["PR_m"], f.nodes["PR_o"] = mine, other
	p := provider(f, st, Config{Repos: []string{"amasok/asagao"}})

	got, err := p.Pull(ctx, readmodel.PullSpec{Repo: "amasok/asagao", Number: 5})
	if err != nil || !got.Watched || !got.Mine || got.Pull.ID != "PR_m" || got.Pull.Body != "" || len(got.Pull.Refs) != 1 {
		t.Fatalf("got %+v, %v", got, err)
	}
	got, err = p.Pull(ctx, readmodel.PullSpec{ID: "gh:PR_o"})
	if err != nil || got.Watched || got.Mine || got.Pull.ID != "PR_o" {
		t.Fatalf("by id: %+v, %v", got, err)
	}
	if _, err := p.Pull(ctx, readmodel.PullSpec{ID: "gh:PR_gone"}); !errors.Is(err, ghmodel.ErrPullNotFound) {
		t.Errorf("gone: %v", err)
	}
	if n := len(pullsKept(t, st)); n != 0 {
		t.Errorf("Pull wrote %d pull requests", n)
	}

	asked := f.requests
	if _, err := st.SaveGitHub(ctx, 0, readmodel.GitHubSave{State: map[string]string{keyPausedUntil: t0.Add(time.Minute).Format(time.RFC3339)}}, t0); err != nil {
		t.Fatal(err)
	}
	var rl *ghmodel.RateLimitedError
	if _, err := p.Pull(ctx, readmodel.PullSpec{Repo: "amasok/asagao", Number: 5}); !errors.As(err, &rl) || f.requests != asked {
		t.Errorf("paused: %v, %d requests", err, f.requests-asked)
	}
	if _, err := st.SaveGitHub(ctx, 0, readmodel.GitHubSave{State: map[string]string{keyPausedUntil: "", keyViewerID: "U_other"}}, t0); err != nil {
		t.Fatal(err)
	}
	if _, err := p.Pull(ctx, readmodel.PullSpec{Repo: "amasok/asagao", Number: 5}); !errors.Is(err, readmodel.ErrGitHubGeneration) {
		t.Errorf("another account: %v", err)
	}
	// One the other account does not show answers the same (whether it exists is not told).
	for _, s := range []readmodel.PullSpec{{Repo: "amasok/asagao", Number: 99}, {ID: "gh:PR_gone"}} {
		if _, err := p.Pull(ctx, s); !errors.Is(err, readmodel.ErrGitHubGeneration) {
			t.Errorf("another account, %+v not shown: %v", s, err)
		}
	}
	if _, err := st.BumpGitHubGeneration(ctx); err != nil {
		t.Fatal(err)
	}
	asked = f.requests
	if _, err := p.Pull(ctx, readmodel.PullSpec{Repo: "amasok/asagao", Number: 5}); !errors.Is(err, readmodel.ErrGitHubGeneration) || f.requests != asked {
		t.Errorf("another generation: %v", err)
	}
}

func pr(id, repo string, updated time.Time, body string) ghmodel.Pull {
	return ghmodel.Pull{ID: id, Repo: repo, Number: 1, Title: "t " + id, Body: body, State: "open", UpdatedAt: updated}
}

const taskRef = "https://app.asana.com/0/1/1204567890123456"

func openStore(t *testing.T) *store.Store {
	t.Helper()
	st, err := store.Open(context.Background(), filepath.Join(t.TempDir(), "store.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	return st
}

func provider(c Client, st *store.Store, cfg Config) *Provider {
	if cfg.Now == nil {
		cfg.Now = func() time.Time { return t0 }
	}
	return New(c, st, cfg)
}

func syncOnce(t *testing.T, p *Provider) readmodel.PlaceSyncResult {
	t.Helper()
	res, err := p.Sync(context.Background(), readmodel.SyncOptions{Interactive: true})
	if len(res.Providers) != 1 {
		t.Fatalf("providers = %+v", res.Providers)
	}
	if err != nil && res.Providers[0].Error == "" {
		t.Errorf("an error without a message: %v", err)
	}
	return res.Providers[0]
}

func state(t *testing.T, st *store.Store) map[string]string {
	t.Helper()
	s, err := st.GitHubState(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func pullsKept(t *testing.T, st *store.Store) []string {
	t.Helper()
	open, err := st.GitHubOpenRefs(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	var ids []string
	for _, p := range open {
		ids = append(ids, p.ID)
	}
	return ids
}

// A first sync goes back 30 days, keeps only the pull requests with references, and moves
// the repository's mark to the newest.
func TestFirstSync(t *testing.T) {
	st := openStore(t)
	f := newFake()
	f.repos["o/r"] = []ghmodel.Pull{
		pr("PR_1", "o/r", t0.Add(-time.Hour), taskRef),
		pr("PR_2", "o/r", t0.Add(-2*time.Hour), "no reference"),
		pr("PR_old", "o/r", t0.AddDate(0, 0, -31), taskRef),
	}
	res := syncOnce(t, provider(f, st, Config{Repos: []string{"o/r"}}))
	if res.Error != "" || res.Pulls != 1 {
		t.Fatalf("res = %+v", res)
	}
	if got := strings.Join(pullsKept(t, st), ","); got != "gh:PR_1" {
		t.Errorf("kept %s", got)
	}
	s := state(t, st)
	if s["pulls:o/r"] != t0.Add(-time.Hour).Format(time.RFC3339) || s["viewer_id"] != "U_me" || s["fetched_at"] == "" {
		t.Errorf("state = %v", s)
	}
}

// A failure on page 3 leaves the mark; the next sync fetches what was left.
func TestFailureKeepsTheMark(t *testing.T) {
	st := openStore(t)
	f := newFake()
	var all []ghmodel.Pull
	for i := range 120 {
		all = append(all, pr(fmt.Sprintf("PR_%03d", i), "o/r", t0.Add(-time.Duration(i+1)*time.Minute), taskRef))
	}
	f.repos["o/r"] = all
	f.fail[3] = errors.New("502 bad gateway")
	p := provider(f, st, Config{Repos: []string{"o/r"}})
	res := syncOnce(t, p)
	if res.Error == "" {
		t.Fatal("no error")
	}
	if _, ok := state(t, st)["pulls:o/r"]; ok {
		t.Error("the mark moved after a failure")
	}
	if s := state(t, st)["last_error"]; !strings.Contains(s, "502") {
		t.Errorf("last_error = %q", s)
	}
	f.fail = map[int]error{}
	res = syncOnce(t, p)
	if res.Error != "" || len(pullsKept(t, st)) != 120 {
		t.Errorf("after the retry: %+v, %d kept", res, len(pullsKept(t, st)))
	}
	if state(t, st)["pulls:o/r"] != all[0].UpdatedAt.Format(time.RFC3339) {
		t.Error("the mark did not move")
	}
}

// The search fetches 4 pages at most and goes on from the oldest the next time; the whole
// sync asks at most 100 requests.
func TestSearchBounds(t *testing.T) {
	st := openStore(t)
	f := newFake()
	for i := range 1000 {
		f.search = append(f.search, pr(fmt.Sprintf("PR_s%04d", i), "x/y", t0.Add(-time.Duration(i+1)*time.Minute), taskRef))
	}
	p := provider(f, st, Config{Involves: true})
	res := syncOnce(t, p)
	if f.requests != 4 || res.Pulls != 200 {
		t.Fatalf("requests %d, pulls %d", f.requests, res.Pulls)
	}
	s := state(t, st)
	if s["search:involves"] != "" || s["search:involves:before"] != f.search[199].UpdatedAt.Format(time.RFC3339) {
		t.Errorf("state = %v", s)
	}
	syncOnce(t, p)
	if !strings.Contains(f.queries[4], "updated:<"+f.search[199].UpdatedAt.Format(time.RFC3339)) {
		t.Errorf("the next search did not go on: %s", f.queries[4])
	}
	// 100 repositories of 2 pages each: the sync stops at 100 requests.
	f2 := newFake()
	var repos []string
	for i := range 100 {
		r := fmt.Sprintf("o/r%d", i)
		repos = append(repos, r)
		for j := range 60 {
			f2.repos[r] = append(f2.repos[r], pr(fmt.Sprintf("PR_%d_%d", i, j), r, t0.Add(-time.Duration(j+1)*time.Minute), ""))
		}
	}
	st2 := openStore(t)
	res = syncOnce(t, provider(f2, st2, Config{Repos: repos, Involves: true}))
	if f2.requests != MaxRequests || len(res.Warnings) == 0 {
		t.Errorf("requests %d, warnings %v", f2.requests, res.Warnings)
	}
	if next := state(t, st2)["repos:next"]; next != "o/r50" {
		t.Errorf("next = %q", next)
	}
}

// The watched repositories' pull requests found by the search are skipped there.
func TestSearchSkipsWatched(t *testing.T) {
	st := openStore(t)
	f := newFake()
	f.repos["o/r"] = nil
	f.search = []ghmodel.Pull{pr("PR_w", "O/R", t0.Add(-time.Minute), taskRef), pr("PR_x", "x/y", t0.Add(-2*time.Minute), taskRef)}
	syncOnce(t, provider(f, st, Config{Repos: []string{"o/r"}, Involves: true}))
	if got := strings.Join(pullsKept(t, st), ","); got != "gh:PR_x" {
		t.Errorf("kept %s", got)
	}
}

// Busy, recent and paused syncs ask nothing.
func TestSkips(t *testing.T) {
	st := openStore(t)
	f := newFake()
	f.repos["o/r"] = nil
	now := t0
	p := provider(f, st, Config{Repos: []string{"o/r"}, Now: func() time.Time { return now }})
	syncOnce(t, p)
	n := f.requests
	now = t0.Add(30 * time.Second)
	res, _ := p.Sync(context.Background(), readmodel.SyncOptions{})
	if res.Providers[0].Skipped != "recent" || f.requests != n {
		t.Errorf("recent: %+v", res.Providers[0])
	}
	unlock, err := st.TryLockGitHub()
	if err != nil {
		t.Fatal(err)
	}
	other, err := store.Open(context.Background(), st.Path())
	if err != nil {
		t.Fatal(err)
	}
	defer other.Close()
	p2 := provider(f, other, Config{Repos: []string{"o/r"}, Now: func() time.Time { return now }})
	if r := syncOnce(t, p2); r.Skipped != "busy" || f.requests != n {
		t.Errorf("busy: %+v", r)
	}
	unlock()
	// Few points left: a pause until the reset, at most an hour.
	f.rate = ghmodel.Rate{Known: true, Remaining: 150, Cost: 1, ResetAt: t0.Add(3 * time.Hour)}
	r := syncOnce(t, p)
	if r.PausedUntil != t0.Add(30*time.Second+time.Hour).Format(time.RFC3339) {
		t.Errorf("paused until %q", r.PausedUntil)
	}
	n = f.requests
	now = now.Add(10 * time.Minute)
	if r := syncOnce(t, p); r.Skipped != "rate_limit" || f.requests != n {
		t.Errorf("paused: %+v", r)
	}
	// A rate limit error pauses too.
	now = now.Add(2 * time.Hour)
	f.rate = ghmodel.Rate{}
	f.fail[f.requests+1] = &ghmodel.RateLimitedError{Until: now.Add(10 * time.Minute)}
	if r := syncOnce(t, p); r.PausedUntil != now.Add(10*time.Minute).Format(time.RFC3339) {
		t.Errorf("rate limited: %+v", r)
	}
}

// A login since the connection (another generation) writes nothing.
func TestGenerationChanged(t *testing.T) {
	st := openStore(t)
	f := newFake()
	f.repos["o/r"] = []ghmodel.Pull{pr("PR_1", "o/r", t0.Add(-time.Hour), taskRef)}
	p := provider(f, st, Config{Repos: []string{"o/r"}})
	if _, err := st.BumpGitHubGeneration(context.Background()); err != nil {
		t.Fatal(err)
	}
	_, err := p.Sync(context.Background(), readmodel.SyncOptions{Interactive: true})
	if !errors.Is(err, readmodel.ErrGitHubGeneration) || f.requests != 0 || len(pullsKept(t, st)) != 0 {
		t.Errorf("err %v, requests %d", err, f.requests)
	}
}

// Another account: an old token gives up; the same token re-read empties the cache first.
func TestAccountChanged(t *testing.T) {
	ctx := context.Background()
	st := openStore(t)
	f := newFake()
	f.repos["o/r"] = []ghmodel.Pull{pr("PR_1", "o/r", t0.Add(-time.Hour), taskRef)}
	syncOnce(t, provider(f, st, Config{Repos: []string{"o/r"}}))
	f.viewer = ghmodel.Viewer{ID: "U_other", Login: "other"}
	f.repos["o/r"] = []ghmodel.Pull{pr("PR_2", "o/r", t0.Add(-30*time.Minute), taskRef)}
	stale := provider(f, st, Config{Repos: []string{"o/r"}, SameToken: func(context.Context) (bool, error) { return false, nil }})
	if _, err := stale.Sync(ctx, readmodel.SyncOptions{Interactive: true}); !errors.Is(err, readmodel.ErrGitHubGeneration) {
		t.Fatalf("err = %v", err)
	}
	if got := strings.Join(pullsKept(t, st), ","); got != "gh:PR_1" {
		t.Errorf("an old token wrote: %s", got)
	}
	same := provider(f, st, Config{Repos: []string{"o/r"}, SameToken: func(context.Context) (bool, error) { return true, nil }})
	res := syncOnce(t, same)
	if res.Error != "" || strings.Join(pullsKept(t, st), ",") != "gh:PR_2" || state(t, st)["viewer_id"] != "U_other" {
		t.Errorf("res %+v, kept %v", res, pullsKept(t, st))
	}
	if g, _ := st.GitHubGeneration(ctx); g != 1 || same.cfg.Generation != 1 {
		t.Errorf("generation %d / %d", g, same.cfg.Generation)
	}
	// The next sync of the same provider writes at the new generation.
	if r := syncOnce(t, same); r.Error != "" {
		t.Errorf("next: %+v", r)
	}
}

// A 401 is the token refused.
func TestUnauthorized(t *testing.T) {
	st := openStore(t)
	f := newFake()
	f.repos["o/r"] = nil
	f.fail[1] = ghmodel.ErrUnauthorized
	_, err := provider(f, st, Config{Repos: []string{"o/r"}}).Sync(context.Background(), readmodel.SyncOptions{Interactive: true})
	if !errors.Is(err, readmodel.ErrTokenRefused) {
		t.Errorf("err = %v", err)
	}
}

// The linked pull requests are fetched again (here after GitHub's cache was emptied), and
// the ones GitHub gives nothing for are missing.
func TestRefetchLinked(t *testing.T) {
	ctx := context.Background()
	st := openStore(t)
	f := newFake()
	f.nodes["PR_1"] = pr("PR_1", "a/b", t0.Add(-time.Hour), "")
	f.nodes["PR_1"] = func(p ghmodel.Pull) ghmodel.Pull { p.CI = "success"; return p }(f.nodes["PR_1"])
	linkManual(t, st, "gh:PR_1", "111")
	linkManual(t, st, "gh:PR_gone", "111")
	res := syncOnce(t, provider(f, st, Config{}))
	if res.Error != "" || res.Pulls != 1 || !strings.HasPrefix(f.queries[0], "nodes PR_1,PR_gone") {
		t.Fatalf("res %+v, queries %v", res, f.queries)
	}
	// PR_1 is kept (open: fetched again next time), PR_gone is no row to mark.
	ids, _ := st.GitHubPullsToRefetch(ctx)
	if strings.Join(ids, ",") != "PR_1,PR_gone" {
		t.Errorf("to refetch %v", ids)
	}
	// A pair removed by hand is not fetched again.
	if err := st.UnlinkManual(ctx, "gh:PR_gone", "111", "tui", t0); err != nil {
		t.Fatal(err)
	}
	if ids, _ := st.GitHubPullsToRefetch(ctx); strings.Join(ids, ",") != "PR_1" {
		t.Errorf("after the unlink: %v", ids)
	}
}

// A merged pull request linked from its text loses the link when the reference is removed
// from its body (it is not fetched again as linked: only through its repository).
func TestReferenceRemovedFromAMergedPull(t *testing.T) {
	ctx := context.Background()
	st := openStore(t)
	f := newFake()
	merged := pr("PR_1", "o/r", t0.Add(-time.Hour), taskRef)
	merged.State = "merged"
	f.repos["o/r"] = []ghmodel.Pull{merged}
	now := t0
	p := provider(f, st, Config{Repos: []string{"o/r"}, Now: func() time.Time { return now }})
	syncOnce(t, p)
	open, _ := st.GitHubOpenRefs(ctx)
	if len(open) != 1 {
		t.Fatalf("open = %+v", open)
	}
	if err := st.SetGitHubRefs(ctx, "gh:PR_1", open[0].Version, []string{"1204567890123456"}, false, "", now); err != nil {
		t.Fatal(err)
	}
	merged.Body, merged.UpdatedAt = "no reference now", t0.Add(-time.Minute)
	f.repos["o/r"] = []ghmodel.Pull{merged}
	now = t0.Add(time.Hour)
	syncOnce(t, p)
	if got, _ := st.GitHubLinkedTasks(ctx, "gh:PR_1"); len(got) != 0 {
		t.Errorf("still linked: %v", got)
	}
}

func linkManual(t *testing.T, st *store.Store, pullID, task string) {
	t.Helper()
	if err := st.LinkManual(context.Background(), pullID, task, "tui", t0); err != nil {
		t.Fatal(err)
	}
}

func TestMessageHidesNothingDangerous(t *testing.T) {
	if m := Message(errors.New("boom \x1b[31m")); strings.Contains(m, "\x1b") {
		t.Errorf("message = %q", m)
	}
}
