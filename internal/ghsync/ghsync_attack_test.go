package ghsync

import (
	"context"
	"database/sql"
	"errors"
	"path/filepath"
	"strings"
	"testing"
	"time"

	_ "modernc.org/sqlite"

	ghmodel "github.com/amasok/asagao/internal/github/model"
	"github.com/amasok/asagao/internal/readmodel"
	"github.com/amasok/asagao/internal/store"
)

// gateClient holds a repository request until release is closed, telling entered first.
type gateClient struct {
	*fakeClient
	entered chan struct{}
	release chan struct{}
}

func newGate() *gateClient {
	return &gateClient{fakeClient: newFake(), entered: make(chan struct{}, 4), release: make(chan struct{})}
}

func (g *gateClient) RepoPulls(ctx context.Context, repo, after string) (ghmodel.Page, error) {
	g.entered <- struct{}{}
	<-g.release
	return g.fakeClient.RepoPulls(ctx, repo, after)
}

func openStoreAt(t *testing.T) (*store.Store, string) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "store.db")
	st, err := store.Open(context.Background(), path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	return st, path
}

func ciOf(t *testing.T, path, id string) string {
	t.Helper()
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	var ci string
	if err := db.QueryRow("SELECT ci FROM gh_pulls WHERE id = ?", id).Scan(&ci); err != nil {
		t.Fatal(err)
	}
	return ci
}

// Only the CI changed (GitHub does not move updatedAt for it): the linked open pull
// request is fetched again at the next sync and shows the new CI, even though the
// repository's mark is past it and the pull request is not in the repository's page.
func TestAttackCIChangesWithoutUpdatedAt(t *testing.T) {
	st, path := openStoreAt(t)
	f := newFake()
	updated := t0.Add(-time.Hour)
	withCI := func(ci string) ghmodel.Pull {
		p := pr("PR_1", "o/r", updated, taskRef)
		p.CI = ci
		return p
	}
	f.repos["o/r"] = []ghmodel.Pull{withCI("pending")}
	p := provider(f, st, Config{Repos: []string{"o/r"}})
	syncOnce(t, p)
	if got := ciOf(t, path, "gh:PR_1"); got != "pending" {
		t.Fatalf("ci after the first sync = %q", got)
	}
	linkManual(t, st, "gh:PR_1", "111") // linked: fetched again whatever the marks say
	f.nodes["PR_1"] = withCI("success")
	f.repos["o/r"] = []ghmodel.Pull{withCI("success")} // the repository's page would stop at the mark
	if res := syncOnce(t, p); res.Error != "" {
		t.Fatalf("res = %+v", res)
	}
	if got := ciOf(t, path, "gh:PR_1"); got != "success" {
		t.Errorf("ci after the CI changed = %q, want success", got)
	}
	// Once merged it is no longer fetched again.
	m := withCI("success")
	m.State = "merged"
	f.nodes["PR_1"] = m
	syncOnce(t, p)
	f.queries = nil
	syncOnce(t, p)
	for _, q := range f.queries {
		if strings.HasPrefix(q, "nodes ") {
			t.Errorf("a merged pull request was fetched again: %v", f.queries)
		}
	}
}

// A logout (or login) made while a sync is waiting for GitHub: when the answer comes the
// sync writes nothing, so the pull requests it fetched with the old token do not come
// back after the cache was emptied.
func TestAttackLogoutDuringSyncWritesNothing(t *testing.T) {
	ctx := context.Background()
	st := openStore(t)
	g := newGate()
	g.repos["o/r"] = []ghmodel.Pull{pr("PR_1", "o/r", t0.Add(-time.Hour), taskRef)}
	p := provider(g, st, Config{Repos: []string{"o/r"}})
	done := make(chan error, 1)
	go func() {
		_, err := p.Sync(ctx, readmodel.SyncOptions{Interactive: true})
		done <- err
	}()
	<-g.entered
	if _, err := st.BumpGitHubGeneration(ctx); err != nil { // what auth logout does after the reset
		t.Fatal(err)
	}
	close(g.release)
	if err := <-done; !errors.Is(err, readmodel.ErrGitHubGeneration) {
		t.Errorf("err = %v, want the generation error", err)
	}
	if n := len(pullsKept(t, st)); n != 0 {
		t.Errorf("an old connection wrote %d pull requests", n)
	}
	if s := state(t, st); s["fetched_at"] != "" || s["pulls:o/r"] != "" {
		t.Errorf("an old connection wrote state: %v", s)
	}
}

// Two processes syncing at once (two handles of the file here): the second asks GitHub
// nothing and says it is busy; the first finishes normally.
func TestAttackTwoSyncsAtOnceAskOnce(t *testing.T) {
	ctx := context.Background()
	st, path := openStoreAt(t)
	other, err := store.Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	defer other.Close()
	g := newGate()
	g.repos["o/r"] = []ghmodel.Pull{pr("PR_1", "o/r", t0.Add(-time.Hour), taskRef)}
	first := provider(g, st, Config{Repos: []string{"o/r"}})
	second := provider(g.fakeClient, other, Config{Repos: []string{"o/r"}})
	done := make(chan readmodel.PlaceSyncResult, 1)
	go func() {
		res, _ := first.Sync(ctx, readmodel.SyncOptions{Interactive: true})
		done <- res.Providers[0]
	}()
	<-g.entered
	res, err := second.Sync(ctx, readmodel.SyncOptions{Interactive: true})
	if err != nil || len(res.Providers) != 1 || res.Providers[0].Skipped != "busy" {
		t.Errorf("second = %+v, %v", res, err)
	}
	if g.fakeClient.requests != 0 { // the first is still held before its request is answered
		t.Errorf("the second asked GitHub: %v", g.fakeClient.queries)
	}
	close(g.release)
	if r := <-done; r.Error != "" || r.Pulls != 1 || r.Skipped != "" {
		t.Errorf("first = %+v", r)
	}
	if g.fakeClient.requests != 1 {
		t.Errorf("requests = %d, want 1", g.fakeClient.requests)
	}
}

// The lock is released after a failed sync: the next sync runs, nothing is left to clear
// by hand.
func TestAttackLockIsReleasedAfterASync(t *testing.T) {
	st := openStore(t)
	f := newFake()
	f.repos["o/r"] = nil
	f.fail[1] = errors.New("boom")
	p := provider(f, st, Config{Repos: []string{"o/r"}})
	if res := syncOnce(t, p); res.Error == "" {
		t.Fatal("no error")
	}
	if res := syncOnce(t, p); res.Skipped != "" {
		t.Errorf("the second sync after a failure = %+v", res)
	}
}

// Two processes, one still with the old account's token and one with the new account's,
// syncing in turn: the new one empties the cache once, the old one gives up at the
// generation and never empties it back (design 5 章「動いているプロセス」).
func TestAttackOldAndNewTokensDoNotResetInTurn(t *testing.T) {
	ctx := context.Background()
	st := openStore(t)
	oldGH := newFake()
	oldGH.repos["o/r"] = []ghmodel.Pull{pr("PR_1", "o/r", t0.Add(-time.Hour), taskRef)}
	old := provider(oldGH, st, Config{Repos: []string{"o/r"}, SameToken: func(context.Context) (bool, error) { return true, nil }})
	if r := syncOnce(t, old); r.Error != "" {
		t.Fatalf("old account's first sync: %+v", r)
	}
	gen, err := st.BumpGitHubGeneration(ctx) // auth login with another account
	if err != nil {
		t.Fatal(err)
	}
	newGH := newFake()
	newGH.viewer = ghmodel.Viewer{ID: "U_other", Login: "other"}
	newGH.repos["o/r"] = []ghmodel.Pull{pr("PR_2", "o/r", t0.Add(-30*time.Minute), taskRef)}
	now := t0
	clock := func() time.Time { return now }
	cur := provider(newGH, st, Config{Repos: []string{"o/r"}, Generation: gen, Now: clock,
		SameToken: func(context.Context) (bool, error) { return true, nil }})
	if r := syncOnce(t, cur); r.Error != "" {
		t.Fatalf("new account's first sync: %+v", r)
	}
	after, _ := st.GitHubGeneration(ctx)
	if after != gen+1 {
		t.Fatalf("the new account's sync emptied the cache to generation %d, want %d", after, gen+1)
	}
	for i := range 3 {
		oldBefore := oldGH.requests
		if _, err := old.Sync(ctx, readmodel.SyncOptions{Interactive: true}); !errors.Is(err, readmodel.ErrGitHubGeneration) {
			t.Fatalf("round %d: the old token's sync = %v", i, err)
		}
		if oldGH.requests != oldBefore {
			t.Errorf("round %d: the old token asked GitHub %d times", i, oldGH.requests-oldBefore)
		}
		now = now.Add(2 * time.Minute)
		if r := syncOnce(t, cur); r.Error != "" || r.Skipped != "" {
			t.Fatalf("round %d: the new token's sync = %+v", i, r)
		}
		if g, _ := st.GitHubGeneration(ctx); g != after {
			t.Fatalf("round %d: generation %d, want %d (the cache was emptied again)", i, g, after)
		}
		if got := strings.Join(pullsKept(t, st), ","); got != "gh:PR_2" || state(t, st)["viewer_id"] != "U_other" {
			t.Fatalf("round %d: kept %s, viewer %s", i, got, state(t, st)["viewer_id"])
		}
	}
}
