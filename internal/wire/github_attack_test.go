package wire

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"

	_ "modernc.org/sqlite"

	"github.com/amasok/asagao/internal/app"
	"github.com/amasok/asagao/internal/asana/model"
	"github.com/amasok/asagao/internal/github"
	"github.com/amasok/asagao/internal/readmodel"
	"github.com/amasok/asagao/internal/settings"
	"github.com/amasok/asagao/internal/store"
	"github.com/amasok/asagao/internal/testsupport/fakegithub"
)

// attackPull is one pull request node as GitHub's GraphQL answers it.
func attackPull(id, repo, assoc, title, body, branch, author string) map[string]any {
	return map[string]any{
		"id": id, "number": 7, "title": title, "body": body, "headRefName": branch, "isDraft": false,
		"state": "OPEN", "updatedAt": "2099-01-01T00:00:00Z", "authorAssociation": assoc,
		"author": map[string]any{"login": author}, "repository": map[string]any{"nameWithOwner": repo},
	}
}

func attackPage(t *testing.T, hasNext bool, nodes ...any) string {
	t.Helper()
	b, err := json.Marshal(map[string]any{
		"viewer":    map[string]any{"id": "U_me", "login": "me"},
		"rateLimit": map[string]any{"remaining": 4900, "resetAt": "2026-12-02T10:00:00Z", "cost": 1},
		"repository": map[string]any{"pullRequests": map[string]any{
			"pageInfo": map[string]any{"hasNextPage": hasNext, "endCursor": "c1"}, "nodes": nodes}},
	})
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

type attackWorld struct {
	st    *store.Store
	path  string
	f     *fakegithub.Server
	p     app.Provider
	links *app.PullLinks
}

func newAttackWorld(t *testing.T) *attackWorld {
	t.Helper()
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "store.db")
	st, err := store.Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	if _, err := st.LoginGitHub(ctx); err != nil {
		t.Fatal(err)
	}
	f := fakegithub.New(t)
	cfg := settings.Config{}
	cfg.GitHub.Repos = []string{"o/r"}
	p, err := gitHub(ctx, st, cfg, func(context.Context) (string, error) { return "github_pat_SECRET", nil }, nil,
		github.WithEndpoint(f.URL+"/graphql"), github.WithHTTPClient(f.Client()))
	if err != nil {
		t.Fatal(err)
	}
	return &attackWorld{st: st, path: path, f: f, p: p, links: PullLinks(st)}
}

func (w *attackWorld) sync(t *testing.T) readmodel.PlaceSyncResult {
	t.Helper()
	res, err := w.p.Sync(context.Background(), readmodel.SyncOptions{Interactive: true})
	if err != nil || len(res.Providers) != 1 {
		t.Fatalf("sync: %+v, %v", res, err)
	}
	return res.Providers[0]
}

type countingFinder struct{ asked atomic.Int32 }

func (c *countingFinder) TaskByCustomID(context.Context, string) (string, error) {
	c.asked.Add(1)
	return "", readmodel.ErrNotFound
}

// An outside author (NONE) writing a cached task's gid gets the pull request linked (the
// design links whoever wrote it); a ten-digit number that is no cached task, and a gid
// written only in the branch of a task that is not cached, link nothing.
func TestAttackExternalPullLinkedOnlyToCachedTasks(t *testing.T) {
	ctx := context.Background()
	w := newAttackWorld(t)
	if err := w.st.UpsertTasks(ctx, []model.Task{{GID: "1204567890123456", Name: "mine"}}); err != nil {
		t.Fatal(err)
	}
	w.f.Answer("RepoPulls", attackPage(t, false,
		attackPull("PR_ext", "o/r", "NONE", "fix", "see https://app.asana.com/0/1/1204567890123456 and https://app.asana.com/0/1/1700000000", "x", "stranger"),
		attackPull("PR_ghost", "o/r", "NONE", "fix", "https://app.asana.com/0/1/1204567890999999", "x", "stranger"),
	))
	if res := w.sync(t); res.Pulls != 2 {
		t.Fatalf("res = %+v", res)
	}
	if _, err := w.links.Resolve(ctx, nil); err != nil {
		t.Fatal(err)
	}
	if got, _ := w.st.GitHubLinkedTasks(ctx, "gh:PR_ext"); !slices.Equal(got, []string{"1204567890123456"}) {
		t.Errorf("PR_ext linked to %v", got)
	}
	if got, _ := w.st.GitHubLinkedTasks(ctx, "gh:PR_ghost"); len(got) != 0 {
		t.Errorf("a task that is not cached was linked: %v", got)
	}
	// The task arrives with an Asana sync: the next resolving links it without GitHub.
	if err := w.st.UpsertTasks(ctx, []model.Task{{GID: "1204567890999999", Name: "later"}}); err != nil {
		t.Fatal(err)
	}
	n := len(w.f.Queries())
	if _, err := w.links.Resolve(ctx, nil); err != nil {
		t.Fatal(err)
	}
	if got, _ := w.st.GitHubLinkedTasks(ctx, "gh:PR_ghost"); !slices.Equal(got, []string{"1204567890999999"}) {
		t.Errorf("PR_ghost after its task was cached: %v", got)
	}
	if len(w.f.Queries()) != n {
		t.Error("resolving asked GitHub")
	}
}

// A pull request writing 60 custom IDs (and many pull requests writing 10 each) cannot
// make a sync ask Asana for more than 20; what is not asked is tried at the next sync.
func TestAttackCustomIDAsksAreCappedPerSync(t *testing.T) {
	ctx := context.Background()
	w := newAttackWorld(t)
	var many strings.Builder
	for i := range 60 {
		fmt.Fprintf(&many, "asana#ENG-%d ", 1000+i)
	}
	nodes := []any{attackPull("PR_many", "o/r", "NONE", "t", many.String(), "x", "stranger")}
	for p := range 5 {
		var b strings.Builder
		for i := range 10 {
			fmt.Fprintf(&b, "asana#OPS-%d ", p*100+i)
		}
		nodes = append(nodes, attackPull(fmt.Sprintf("PR_%d", p), "o/r", "MEMBER", "t", b.String(), "x", "me"))
	}
	w.f.Answer("RepoPulls", attackPage(t, false, nodes...))
	w.sync(t)
	find := &countingFinder{}
	if _, err := w.links.Resolve(ctx, find); err != nil {
		t.Fatal(err)
	}
	if n := find.asked.Load(); n != 20 { // the design's number, not the constant
		t.Errorf("asked Asana %d times in one sync, want 20", n)
	}
	find2 := &countingFinder{}
	if _, err := w.links.Resolve(ctx, find2); err != nil {
		t.Fatal(err)
	}
	if n := find2.asked.Load(); n > 20 {
		t.Errorf("asked Asana %d times in the next sync", n)
	}
	// Not asked more than once per pull request version: 6 pull requests, 110 IDs in all.
	if total := find.asked.Load() + find2.asked.Load(); total > 110 {
		t.Errorf("asked %d times for 110 IDs", total)
	}
}

// What GitHub sends in forms asagao does not keep is dropped before anything is stored or
// asked: a malformed node id or repository, a huge title and body, control characters in
// the login. The token is nowhere in the result.
func TestAttackMalformedAndHugePullRequests(t *testing.T) {
	ctx := context.Background()
	w := newAttackWorld(t)
	bad := []any{
		attackPull("PR bad id", "o/r", "NONE", "t", "https://app.asana.com/0/1/1204567890123456", "x", "a"),
		attackPull("PR_slash", "o/r/../x", "NONE", "t", "https://app.asana.com/0/1/1204567890123456", "x", "a"),
		attackPull("PR_dots", "../..", "NONE", "t", "https://app.asana.com/0/1/1204567890123456", "x", "a"),
		attackPull("PR_"+strings.Repeat("x", 200), "o/r", "NONE", "t", "https://app.asana.com/0/1/1204567890123456", "x", "a"),
		attackPull("PR_semi;drop", "o/r", "NONE", "t", "https://app.asana.com/0/1/1204567890123456", "x", "a"),
	}
	// A body whose reference starts after the first 64 KiB is not read.
	late := attackPull("PR_late", "o/r", "NONE", "t", strings.Repeat("a", 70<<10)+" https://app.asana.com/0/1/1204567890123456", "x", "a")
	ok := attackPull("PR_ok", "o/r", "NONE", strings.Repeat("あ", 5000), "asana#ENG-1", "b\x1b[31m", "evil\x1b[31m")
	w.f.Answer("RepoPulls", attackPage(t, false, append(bad, late, ok)...))
	res := w.sync(t)
	if res.Pulls != 1 || res.Error != "" {
		t.Fatalf("res = %+v, want only the well-formed pull request kept", res)
	}
	open, err := w.st.GitHubOpenRefs(ctx)
	if err != nil || len(open) != 1 || open[0].ID != "gh:PR_ok" {
		t.Fatalf("open = %+v, %v", open, err)
	}
	db, err := sql.Open("sqlite", w.path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	var title, author string
	if err := db.QueryRowContext(ctx, "SELECT title, author FROM gh_pulls WHERE id = 'gh:PR_ok'").Scan(&title, &author); err != nil {
		t.Fatal(err)
	}
	if n := len([]rune(title)); n != 512 {
		t.Errorf("title kept with %d characters, want 512", n)
	}
	if author != "" {
		t.Errorf("a login with control characters was kept: %q", author)
	}
	for _, q := range w.f.Queries() {
		b, _ := json.Marshal(q)
		if strings.Contains(string(b), "SECRET") {
			t.Errorf("the token is in a query: %s", b)
		}
	}
}
