package sync

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"slices"
	"strings"
	gosync "sync"
	"testing"
	"time"

	"github.com/amasok/asagao/internal/asana"
	"github.com/amasok/asagao/internal/asana/model"
	"github.com/amasok/asagao/internal/domain/desk"
)

// Attack tests for Syncer.Run with the tasks listed in local projects by reference
// (Issue #313 stage 2, design-tests.md 9): the projects of the references are fetched,
// those added only for them are dropped again, the missing ones are fetched again by gid
// 20 at a time, and a failing answer does not lose them.

// linkAsana is lazyAsana plus POST /batch (what TasksByGID sends) and GET /tasks/<gid>.
// found are the tasks it has (by gid); every other gid answers 404.
type linkAsana struct {
	*lazyAsana
	mu       gosync.Mutex
	found    map[string]string // gid -> project
	batches  [][]string        // gids of each POST /batch
	batchErr int               // status of POST /batch, when not 0
}

func (f *linkAsana) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodPost && r.URL.Path == "/batch" {
		f.lazyAsana.mu.Lock()
		f.lazyAsana.log = append(f.lazyAsana.log, "POST /batch")
		f.lazyAsana.mu.Unlock()
		body, _ := io.ReadAll(r.Body)
		var req struct {
			Data struct {
				Actions []struct {
					RelativePath string `json:"relative_path"`
				} `json:"actions"`
			} `json:"data"`
		}
		_ = json.Unmarshal(body, &req)
		var gids []string
		var results []string
		for _, a := range req.Data.Actions {
			g := strings.TrimPrefix(a.RelativePath, "/tasks/")
			gids = append(gids, g)
			if p, ok := f.found[g]; ok {
				results = append(results, fmt.Sprintf(`{"status_code":200,"body":{"data":%s}}`, lazyTask(g, p, false, 0)))
			} else {
				results = append(results, `{"status_code":404,"body":{"errors":[{"message":"not found"}]}}`)
			}
		}
		f.mu.Lock()
		f.batches = append(f.batches, gids)
		status := f.batchErr
		f.mu.Unlock()
		if status != 0 {
			w.WriteHeader(status)
			fmt.Fprint(w, `{"errors":[{"message":"no"}]}`)
			return
		}
		fmt.Fprintf(w, `{"data":[%s]}`, strings.Join(results, ","))
		return
	}
	f.lazyAsana.ServeHTTP(w, r)
}

func (f *linkAsana) batched() [][]string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.batches)
}

func setupLink(t *testing.T) (*lazyEnv, *linkAsana) {
	t.Helper()
	fake := &linkAsana{lazyAsana: &lazyAsana{t: t}, found: map[string]string{}}
	srv := httptest.NewServer(fake)
	t.Cleanup(srv.Close)
	ctx := context.Background()
	st, err := openStore(t, ctx, filepath.Join(t.TempDir(), "store.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	api := asana.NewClient(srv.Client())
	api.BaseURL = srv.URL
	e := &lazyEnv{fake: fake.lazyAsana, api: api, st: st, now: lazyNow}
	e.s = &Syncer{API: api, Store: st, Cfg: lazyCfg, now: func() time.Time { return e.now }}
	return e, fake
}

func localProject(t *testing.T, e *lazyEnv) string {
	t.Helper()
	p, err := e.st.DeskCreateProject(context.Background(), desk.NewProject{Name: "窓口"}, desk.ByTUI, lazyNow)
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func tasksOf(log []string, project string) int {
	n := 0
	for _, l := range log {
		if strings.HasPrefix(l, "GET /tasks ") && strings.Contains(l, " project="+project) {
			n++
		}
	}
	return n
}

// m1 is in p3, a project nobody opened: a reference to m1 makes the next sync fetch p3;
// removing the reference stops that again (not the project's tasks that were stored).
func TestSyncRunFetchesAndDropsReferencedProject(t *testing.T) {
	e, fake := setupLink(t)
	ctx := context.Background()
	e.run(t)
	if n := tasksOf(fake.requests(), "p3"); n != 0 {
		t.Fatalf("p3 fetched before any reference: %d", n)
	}
	p := localProject(t, e)
	if _, err := e.st.DeskLink(ctx, []string{"m1"}, p, "", desk.ByTUI, lazyNow); err != nil {
		t.Fatal(err)
	}
	fake.reset()
	res := e.run(t)
	if tasksOf(fake.requests(), "p3") == 0 {
		t.Fatalf("p3 not fetched for the reference to m1: %v", fake.requests())
	}
	if res.LinkProjects != 1 || res.LinkProjectsOver != 0 {
		t.Errorf("LinkProjects %d over %d, want 1 and 0", res.LinkProjects, res.LinkProjectsOver)
	}
	if !e.cached(t, "c1") {
		t.Error("c1 of the referenced project p3 was not cached")
	}
	// a second sync fetches it again (it stays wanted while the reference stays)
	fake.reset()
	e.run(t)
	if len(touches(fake.requests(), "p3")) == 0 {
		t.Error("p3 no longer synced while the reference stays")
	}
	// the reference goes: p3 is not fetched any more
	if _, _, err := e.st.DeskUnlink(ctx, []string{"m1"}, "", desk.ByTUI, lazyNow); err != nil {
		t.Fatal(err)
	}
	e.run(t)
	fake.reset()
	res = e.run(t)
	if n := touches(fake.requests(), "p3"); len(n) != 0 {
		t.Errorf("p3 still synced after the last reference went: %v", n)
	}
	if res.LinkProjects != 0 {
		t.Errorf("LinkProjects = %d after the last reference went", res.LinkProjects)
	}
}

// A project the user opened is not dropped when its references go (WantProject, favorites).
func TestSyncRunKeepsOpenedReferencedProject(t *testing.T) {
	e, fake := setupLink(t)
	ctx := context.Background()
	e.run(t)
	p := localProject(t, e)
	if _, err := e.st.DeskLink(ctx, []string{"m1"}, p, "", desk.ByTUI, lazyNow); err != nil {
		t.Fatal(err)
	}
	e.run(t) // p3 fetched for the reference
	if _, err := e.st.WantProject(ctx, "p3"); err != nil {
		t.Fatal(err)
	}
	if _, _, err := e.st.DeskUnlink(ctx, []string{"m1"}, "", desk.ByTUI, lazyNow); err != nil {
		t.Fatal(err)
	}
	e.run(t)
	fake.reset()
	e.run(t)
	if len(touches(fake.requests(), "p3")) == 0 {
		t.Error("p3, opened by the user, was dropped with the last reference")
	}
}

// More than 50 referenced projects: 50 are fetched, the rest counted, nothing fails.
func TestSyncRunCountsReferencedProjectsOver(t *testing.T) {
	e, _ := setupLink(t)
	ctx := context.Background()
	e.run(t)
	p := localProject(t, e)
	var tasks []model.Task
	var gids []string
	for i := range desk.MaxLinkSyncProjects + 7 {
		g := fmt.Sprintf("9%03d", i)
		gids = append(gids, g)
		tasks = append(tasks, model.Task{GID: g, Name: g, Workspace: &model.Ref{GID: "w1"},
			Memberships: []model.Membership{{Project: &model.Ref{GID: fmt.Sprintf("q%03d", i)}}}})
	}
	if err := e.st.UpsertTasks(ctx, tasks); err != nil {
		t.Fatal(err)
	}
	if _, err := e.st.DeskLink(ctx, gids, p, "", desk.ByTUI, lazyNow); err != nil {
		t.Fatal(err)
	}
	res := e.run(t)
	if res.LinkProjects != desk.MaxLinkSyncProjects || res.LinkProjectsOver != 7 {
		t.Errorf("LinkProjects %d over %d, want %d and 7", res.LinkProjects, res.LinkProjectsOver, desk.MaxLinkSyncProjects)
	}
}

// References whose task is not in the cache are fetched again by gid, 20 per sync and
// those looked for longest ago first; what Asana gives is cached, what it does not
// stays listed (missing) and is asked for again later, the other 20 first.
func TestSyncRunRefetchesMissingReferencesTwentyAtATime(t *testing.T) {
	e, fake := setupLink(t)
	ctx := context.Background()
	e.run(t)
	p := localProject(t, e)
	var tasks []model.Task
	var gids []string
	for i := range 45 {
		g := fmt.Sprintf("8%03d", i)
		gids = append(gids, g)
		tasks = append(tasks, model.Task{GID: g, Name: "参照" + g, Workspace: &model.Ref{GID: "w1"}})
	}
	if err := e.st.UpsertTasks(ctx, tasks); err != nil {
		t.Fatal(err)
	}
	if _, err := e.st.DeskLink(ctx, gids, p, "", desk.ByTUI, lazyNow); err != nil {
		t.Fatal(err)
	}
	for _, g := range gids {
		if err := dropTask(e, g); err != nil {
			t.Fatal(err)
		}
	}
	// Asana has only the first of them
	fake.found["8000"] = "p3"
	e.run(t)
	b := fake.batched()
	if len(b) == 0 {
		t.Fatalf("no POST /batch: %v", e.fake.requests())
	}
	asked := map[string]int{}
	for _, one := range b {
		for _, g := range one {
			asked[g]++
		}
	}
	if len(asked) != desk.MaxLinkChecks {
		t.Fatalf("asked for %d gids in the first sync, want %d", len(asked), desk.MaxLinkChecks)
	}
	if !e.cached(t, "8000") {
		t.Error("8000 was found but not cached")
	}
	e.now = e.now.Add(time.Minute)
	e.run(t)
	e.now = e.now.Add(time.Minute)
	e.run(t)
	seen := map[string]bool{}
	for _, one := range fake.batched() {
		for _, g := range one {
			seen[g] = true
		}
	}
	for _, g := range gids[1:] {
		if !seen[g] {
			t.Errorf("%s never looked for after three syncs (20 per sync)", g)
		}
	}
	links, err := e.st.DeskLinksOf(ctx, p)
	if err != nil {
		t.Fatal(err)
	}
	if len(links) != 45 {
		t.Fatalf("%d references left, want 45 (missing ones are kept)", len(links))
	}
	missing := 0
	for _, l := range links {
		if l.Missing {
			missing++
		}
	}
	if missing != 44 {
		t.Errorf("%d missing, want 44", missing)
	}
}

// A 5xx on the batch is not the references' end: they stay, the sync goes on.
func TestSyncRunRefetchFailureKeepsReferences(t *testing.T) {
	e, fake := setupLink(t)
	ctx := context.Background()
	e.run(t)
	p := localProject(t, e)
	if err := e.st.UpsertTasks(ctx, []model.Task{{GID: "8100", Name: "消えた", Workspace: &model.Ref{GID: "w1"}}}); err != nil {
		t.Fatal(err)
	}
	if _, err := e.st.DeskLink(ctx, []string{"8100"}, p, "", desk.ByTUI, lazyNow); err != nil {
		t.Fatal(err)
	}
	if err := dropTask(e, "8100"); err != nil {
		t.Fatal(err)
	}
	fake.batchErr = http.StatusBadRequest // (a 5xx is retried with waits: 30 s; the client then reads them one by one)
	e.s.Cfg.CompletedDays = 14
	if _, err := e.s.Run(ctx, false); err != nil {
		t.Logf("sync with a batch 500: %v (an error is acceptable, losing the reference is not)", err)
	}
	links, err := e.st.DeskLinksOf(ctx, p)
	if err != nil || len(links) != 1 {
		t.Fatalf("references after a failing batch: %+v, %v", links, err)
	}
	// and a full sync that prunes the cache does not drop the reference either
	fake.batchErr = 0
	if _, err := e.s.Run(ctx, true); err != nil {
		t.Fatal(err)
	}
	if links, err := e.st.DeskLinksOf(ctx, p); err != nil || len(links) != 1 {
		t.Fatalf("references after a full sync: %+v, %v", links, err)
	}
}

// dropTask removes task g from the cache (as a prune does), keeping the rest of what the
// first lazy sync stored.
func dropTask(e *lazyEnv, g string) error {
	keep := map[string]bool{"m1": true, "m2": true, "b1": true, "b2": true, "b1-sub": true, "b2-sub": true}
	for i := range 45 {
		keep[fmt.Sprintf("8%03d", i)] = true
	}
	keep["8100"] = true
	delete(keep, g)
	_, err := e.st.PruneTasks(context.Background(), keep)
	return err
}
