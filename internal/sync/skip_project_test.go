package sync

import (
	"context"
	"fmt"
	"maps"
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
	"github.com/amasok/asagao/internal/readmodel"
)

// A project that fails alone does not stop the sync (#222): lazyAsana, with every project
// synced (AllProjects), where the requests for one project can be made to fail.
type failingAsana struct {
	*lazyAsana
	mu   gosync.Mutex
	fail map[string]int // project gid -> status of its task and section listings
}

func (f *failingAsana) setFail(project string, status int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if status == 0 {
		delete(f.fail, project)
	} else {
		f.fail[project] = status
	}
}

func (f *failingAsana) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	fail := maps.Clone(f.fail)
	f.mu.Unlock()
	for project, status := range fail {
		if (r.URL.Path == "/tasks" && r.URL.Query().Get("project") == project) ||
			r.URL.Path == "/projects/"+project+"/sections" {
			f.lazyAsana.mu.Lock()
			f.lazyAsana.log = append(f.lazyAsana.log, "FAIL "+r.Method+" "+r.URL.Path+" project="+project)
			f.lazyAsana.mu.Unlock()
			w.WriteHeader(status)
			fmt.Fprint(w, `{"errors":[{"message":"refused"}]}`)
			return
		}
	}
	f.lazyAsana.ServeHTTP(w, r)
}

func setupFailing(t *testing.T) (*lazyEnv, *failingAsana) {
	t.Helper()
	fake := &failingAsana{lazyAsana: &lazyAsana{t: t}, fail: map[string]int{}}
	srv := httptest.NewServer(fake)
	t.Cleanup(srv.Close)
	st, err := openStore(t, context.Background(), filepath.Join(t.TempDir(), "store.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	api := asana.NewClient(srv.Client())
	api.BaseURL = srv.URL
	api.MaxRetries = 0 // a 5xx or 429 that outlasted the retries
	e := &lazyEnv{fake: fake.lazyAsana, api: api, st: st, now: lazyNow}
	e.s = &Syncer{API: api, Store: st, Cfg: Config{CompletedDays: 14, LazyProjects: true, AllProjects: true},
		now: func() time.Time { return e.now }}
	return e, fake
}

func (e *lazyEnv) token(t *testing.T, project string) string {
	t.Helper()
	tok, err := e.st.EventsToken(context.Background(), project)
	if err != nil {
		t.Fatal(err)
	}
	return tok
}

// The middle project fails with a status that concerns it only: the projects before and
// after it are synced and keep their tokens and states, the failed one is reported, and
// the next sync fetches it (and only it) again.
func TestSyncSkipsProjectThatFailsAlone(t *testing.T) {
	for _, c := range []struct {
		status int
		reason string
	}{
		{http.StatusForbidden, readmodel.SkipForbidden},
		{http.StatusNotFound, readmodel.SkipNotFound},
		{http.StatusInternalServerError, readmodel.SkipServerError},
		{http.StatusServiceUnavailable, readmodel.SkipServerError},
		{http.StatusTooManyRequests, readmodel.SkipRateLimited},
	} {
		t.Run(fmt.Sprint(c.status), func(t *testing.T) {
			e, fake := setupFailing(t)
			fake.setFail("p2", c.status)
			res := e.run(t)
			want := []readmodel.SkippedProject{{GID: "p2", Name: "Fav", Status: c.status, Reason: c.reason}}
			if !slices.Equal(res.Skipped, want) {
				t.Fatalf("skipped %+v, want %+v", res.Skipped, want)
			}
			if res.Projects != 2 {
				t.Errorf("projects synced %d, want 2", res.Projects)
			}
			for _, gid := range []string{"a1", "a2", "c1", "c2"} {
				if !e.cached(t, gid) {
					t.Errorf("%s of a project around the failed one is not cached", gid)
				}
			}
			for _, p := range []string{"p1", "p3"} {
				if e.token(t, p) == "" || e.projectState(t, p) != readmodel.TasksAll {
					t.Errorf("%s: token %q, state %q; want both saved", p, e.token(t, p), e.projectState(t, p))
				}
			}
			if e.token(t, "p2") != "" || e.projectState(t, "p2") != "" {
				t.Errorf("p2: token %q, state %q; want neither saved", e.token(t, "p2"), e.projectState(t, "p2"))
			}

			// Next sync, Asana answers again: p2 alone is fetched again.
			fake.setFail("p2", 0)
			e.fake.reset()
			res = e.run(t)
			if len(res.Skipped) != 0 {
				t.Errorf("skipped again: %+v", res.Skipped)
			}
			for _, q := range taskQueries(e.fake.requests()) {
				if strings.Contains(q, "project=p1") || strings.Contains(q, "project=p3") {
					t.Errorf("a project synced before is fetched again: %s", q)
				}
			}
			if len(touches(taskQueries(e.fake.requests()), "p2")) == 0 {
				t.Error("the skipped p2 is not fetched again")
			}
			if !e.cached(t, "b1") || e.token(t, "p2") == "" || e.projectState(t, "p2") != readmodel.TasksAll {
				t.Errorf("p2 after the retry: b1 cached %v, token %q, state %q", e.cached(t, "b1"), e.token(t, "p2"), e.projectState(t, "p2"))
			}
		})
	}
}

// A rejected token would fail for every project: the sync stops as before, and saves no
// token (the next sync reads the same events again).
func TestSyncStopsOnUnauthorizedProject(t *testing.T) {
	e, fake := setupFailing(t)
	fake.setFail("p2", http.StatusUnauthorized)
	res, err := e.s.Run(context.Background(), false)
	if err == nil {
		t.Fatal("the sync did not fail on a 401")
	}
	if len(res.Skipped) != 0 {
		t.Errorf("skipped %+v on a 401", res.Skipped)
	}
	if got := touches(e.fake.requests(), "p3"); len(got) > 0 {
		t.Errorf("the sync went on after a 401: %v", got)
	}
	for _, p := range []string{"p1", "p2", "p3"} {
		if tok := e.token(t, p); tok != "" {
			t.Errorf("%s token %q saved by a sync that failed", p, tok)
		}
	}
}

// A full sync that skips a project keeps what is cached of it (its tasks and subtasks):
// it was not fetched, it is not gone.
func TestFullSyncKeepsSkippedProjectsTasks(t *testing.T) {
	e, fake := setupFailing(t)
	e.run(t)
	for _, gid := range []string{"b1", "b1-sub", "b2", "b2-sub"} {
		if !e.cached(t, gid) {
			t.Fatalf("%s not cached by the first sync", gid)
		}
	}
	fake.setFail("p2", http.StatusForbidden)
	res, err := e.s.Run(context.Background(), true)
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Skipped) != 1 || res.Skipped[0].GID != "p2" {
		t.Fatalf("skipped %+v, want p2", res.Skipped)
	}
	for _, gid := range []string{"b1", "b1-sub", "b2", "b2-sub", "a1", "c1"} {
		if !e.cached(t, gid) {
			t.Errorf("%s removed by the full sync", gid)
		}
	}
}

// Asana not answering for projects in a row is Asana failing (or the rate limit, which is
// per token): the sync stops instead of waiting for each project's retries in turn, and
// advances nothing.
func TestSyncStopsWhenAsanaDoesNotAnswerInARow(t *testing.T) {
	for _, status := range []int{http.StatusServiceUnavailable, http.StatusTooManyRequests} {
		t.Run(fmt.Sprint(status), func(t *testing.T) {
			e, fake := setupFailing(t)
			for _, p := range []string{"p1", "p2", "p3"} {
				fake.setFail(p, status)
			}
			_, err := e.s.Run(context.Background(), false)
			if err == nil {
				t.Fatal("the sync succeeded although Asana answered for no project")
			}
			if got := touches(e.fake.requests(), "p3"); len(got) > 0 {
				t.Errorf("the sync went on to p3 after two projects in a row: %v", got)
			}
			if last, err := e.st.LastSyncAt(context.Background()); err != nil || !last.IsZero() {
				t.Errorf("last sync %v (%v), want none", last, err)
			}
		})
	}
}

// A single project Asana does not answer for, alone: the sync fails (nothing was synced).
func TestSyncFailsWhenTheOnlyProjectIsNotAnswered(t *testing.T) {
	e, fake := setupFailing(t)
	e.s.Cfg.AllProjects = false // only the favorite p2
	fake.setFail("p2", http.StatusInternalServerError)
	if _, err := e.s.Run(context.Background(), false); err == nil {
		t.Fatal("the sync succeeded although its only project failed")
	}
}

// The skipped project's name and gid come from Asana: they are made safe for a terminal,
// as the MCP sync shows them as they are.
func TestSkipProjectNameIsTermSafe(t *testing.T) {
	err := &model.Error{Status: http.StatusForbidden}
	sk, ok := skipProject(err, projectRef{gid: "1\x1b[2J2", name: "Work\x1b]52;c;eA==\x07"})
	if !ok {
		t.Fatal("a 403 is not skipped")
	}
	if strings.ContainsAny(sk.Name+sk.GID, "\x1b\x07") {
		t.Errorf("control characters kept: %q %q", sk.Name, sk.GID)
	}
}
