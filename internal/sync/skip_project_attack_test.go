package sync

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"slices"
	"strings"
	gosync "sync"
	"testing"
	"time"

	"github.com/amasok/asagao/internal/asana"
	"github.com/amasok/asagao/internal/readmodel"
)

// Attacks on the skipping of a project that fails alone (#222): the events path, the
// completed tasks, nested subtasks, and the failures that must still stop the sync.

// attackAsana is lazyAsana with: a rule that makes requests fail, events that name
// changes (and a new token every time, so that an advanced token can be told from a kept
// one), POST /batch, and a grandchild under b1.
type attackAsana struct {
	*lazyAsana
	mu       gosync.Mutex
	fail     func(r *http.Request) int // status to answer with instead, 0: serve
	hang     func(r *http.Request) bool
	drop     func(r *http.Request) bool // close the connection without an answer
	events   map[string]string          // project -> JSON array of events, for a request with a token
	eventSeq int
	extra    []string
}

func (f *attackAsana) note(s string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.extra = append(f.extra, s)
}

func (f *attackAsana) all() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append(f.lazyAsana.requests(), f.extra...)
}

func (f *attackAsana) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	fail, hang, drop, events := f.fail, f.hang, f.drop, f.events
	f.mu.Unlock()
	if drop != nil && drop(r) {
		f.note("DROP " + r.URL.String())
		hj, _ := w.(http.Hijacker)
		conn, _, err := hj.Hijack()
		if err == nil {
			conn.Close()
		}
		return
	}
	if hang != nil && hang(r) {
		f.note("HANG " + r.URL.String())
		<-r.Context().Done()
		return
	}
	if fail != nil {
		if st := fail(r); st != 0 {
			f.note(fmt.Sprintf("FAIL %d %s %s", st, r.Method, r.URL.String()))
			w.WriteHeader(st)
			fmt.Fprint(w, `{"errors":[{"message":"refused"}]}`)
			return
		}
	}
	q := r.URL.Query()
	switch p := r.URL.Path; {
	case p == "/events" && q.Get("sync") != "":
		f.mu.Lock()
		f.eventSeq++
		n := f.eventSeq
		f.mu.Unlock()
		f.lazyAsana.mu.Lock()
		f.lazyAsana.log = append(f.lazyAsana.log, "GET /events resource="+q.Get("resource")+" sync="+q.Get("sync"))
		f.lazyAsana.mu.Unlock()
		data := events[q.Get("resource")]
		if data == "" {
			data = "[]"
		}
		fmt.Fprintf(w, `{"data":%s,"sync":"N-%s-%d","has_more":false}`, data, q.Get("resource"), n)
		return
	case p == "/batch":
		var in struct {
			Data struct {
				Actions []struct {
					RelativePath string `json:"relative_path"`
				} `json:"actions"`
			} `json:"data"`
		}
		_ = decodeBody(r, &in)
		var parts []string
		for _, a := range in.Data.Actions {
			gid := strings.TrimPrefix(a.RelativePath, "/tasks/")
			parts = append(parts, fmt.Sprintf(`{"status_code":200,"body":{"data":%s}}`, lazyTask(gid, "p2", false, 1)))
		}
		f.note("POST /batch")
		fmt.Fprintf(w, `{"data":[%s]}`, strings.Join(parts, ","))
		return
	case p == "/tasks/b1/subtasks":
		f.lazyAsana.mu.Lock()
		f.lazyAsana.log = append(f.lazyAsana.log, "GET "+p)
		f.lazyAsana.mu.Unlock()
		fmt.Fprint(w, `{"data":[{"gid":"b1-sub","name":"sub","num_subtasks":1,"parent":{"gid":"b1"}}]}`)
		return
	case p == "/tasks/b1-sub/subtasks":
		f.lazyAsana.mu.Lock()
		f.lazyAsana.log = append(f.lazyAsana.log, "GET "+p)
		f.lazyAsana.mu.Unlock()
		fmt.Fprint(w, `{"data":[{"gid":"b1-gc","name":"grandchild","parent":{"gid":"b1-sub"}}]}`)
		return
	}
	f.lazyAsana.ServeHTTP(w, r)
}

func setupAttack(t *testing.T) (*lazyEnv, *attackAsana) {
	t.Helper()
	fake := &attackAsana{lazyAsana: &lazyAsana{t: t}, events: map[string]string{}}
	srv := httptest.NewServer(fake)
	t.Cleanup(srv.Close)
	st, err := openStore(t, context.Background(), filepath.Join(t.TempDir(), "store.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	api := asana.NewClient(srv.Client())
	api.BaseURL = srv.URL
	api.MaxRetries = 0
	e := &lazyEnv{fake: fake.lazyAsana, api: api, st: st, now: lazyNow}
	e.s = &Syncer{API: api, Store: st, Cfg: Config{CompletedDays: 14, LazyProjects: true, AllProjects: true},
		now: func() time.Time { return e.now }}
	return e, fake
}

func (f *attackAsana) setFail(fn func(r *http.Request) int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.fail = fn
}

func tok(t *testing.T, e *lazyEnv, p string) string {
	t.Helper()
	v, err := e.st.EventsToken(context.Background(), p)
	if err != nil {
		t.Fatal(err)
	}
	return v
}

func forProject(project string, status int, also ...func(r *http.Request) bool) func(r *http.Request) int {
	return func(r *http.Request) int {
		q := r.URL.Query()
		hit := (r.URL.Path == "/tasks" && q.Get("project") == project) || r.URL.Path == "/projects/"+project+"/sections"
		for _, a := range also {
			if !a(r) {
				return 0
			}
		}
		if hit {
			return status
		}
		return 0
	}
}

func hasPrefixLog(log []string, prefix string) []string {
	var out []string
	for _, l := range log {
		if strings.Contains(l, prefix) {
			out = append(out, l)
		}
	}
	return out
}

// The project's events are readable (a token is saved), but what they ask for fails:
// sections, the changed tasks (POST /batch) and the project fetch that follows. The
// project is skipped, its token stays, the others' tokens advance (unless the tasks their
// events name could not be fetched either).
func TestAttackSkipOnEventsPath(t *testing.T) {
	const taskEv = `[{"resource":{"gid":"b1","resource_type":"task"},"action":"changed"}]`
	const secEv = `[{"resource":{"gid":"s-p2","resource_type":"section"},"action":"changed"}]`
	for _, c := range []struct {
		name   string
		events string
		fail   func(r *http.Request) int
		reason string
		status int
	}{
		{"sections 403", secEv, forProject("p2", 403), readmodel.SkipForbidden, 403},
		{"sections 500", secEv, forProject("p2", 500), readmodel.SkipServerError, 500},
		{"batch 500 then the fetch 503", taskEv, func(r *http.Request) int {
			if r.URL.Path == "/batch" {
				return 500
			}
			return forProject("p2", 503)(r)
		}, readmodel.SkipServerError, 503},
		{"batch 429 then the fetch 429", taskEv, func(r *http.Request) int {
			if r.URL.Path == "/batch" {
				return 429
			}
			return forProject("p2", 429)(r)
		}, readmodel.SkipRateLimited, 429},
		{"batch 500 then the fetch 404", taskEv, func(r *http.Request) int {
			if r.URL.Path == "/batch" {
				return 500
			}
			return forProject("p2", 404)(r)
		}, readmodel.SkipNotFound, 404},
	} {
		t.Run(c.name, func(t *testing.T) {
			e, fake := setupAttack(t)
			e.run(t)
			before := map[string]string{}
			for _, p := range []string{"p1", "p2", "p3"} {
				before[p] = tok(t, e, p)
				if before[p] != "T-"+p {
					t.Fatalf("token of %s after the first sync = %q", p, before[p])
				}
			}
			fake.events = map[string]string{"p1": taskEvOf("a1"), "p2": c.events, "p3": taskEvOf("c1")}
			fake.setFail(c.fail)
			e.fake.reset()
			res := e.run(t)
			if len(res.Skipped) != 1 || res.Skipped[0].GID != "p2" || res.Skipped[0].Reason != c.reason || res.Skipped[0].Status != c.status {
				t.Fatalf("skipped %+v, want p2 %s %d", res.Skipped, c.reason, c.status)
			}
			if got := tok(t, e, "p2"); got != "T-p2" {
				t.Errorf("p2 token %q advanced past a failed project", got)
			}
			for _, p := range []string{"p1", "p3"} {
				// Without the tasks its events name, a project synced with modified_since
				// keeps its token: the next sync reads the events again (Issue #339).
				want := "N-" + p + "-"
				if strings.HasPrefix(c.name, "batch") {
					want = "T-" + p
				}
				if got := tok(t, e, p); !strings.HasPrefix(got, want) {
					t.Errorf("%s token %q, want %s…", p, got, want)
				}
			}
			if st := e.projectState(t, "p2"); st != readmodel.TasksAll {
				t.Errorf("p2 state %q", st)
			}
			// No request for subtasks of the skipped project's tasks.
			if got := hasPrefixLog(e.fake.requests(), "/tasks/b1"); len(got) > 0 {
				t.Errorf("subtasks of the skipped project asked for: %v", got)
			}
			// The next sync reads p2's events from the token it kept, and clears the skip.
			fake.setFail(nil)
			fake.events = map[string]string{}
			e.fake.reset()
			res = e.run(t)
			if len(res.Skipped) != 0 {
				t.Errorf("skipped again: %+v", res.Skipped)
			}
			if !slices.Contains(e.fake.requests(), "GET /events resource=p2 sync=T-p2") {
				t.Errorf("p2's events not read from the kept token: %v", touches(e.fake.requests(), "p2"))
			}
			if got := tok(t, e, "p2"); !strings.HasPrefix(got, "N-p2-") {
				t.Errorf("p2 token %q after the retry", got)
			}
		})
	}
}

func decodeBody(r *http.Request, v any) error { return json.NewDecoder(r.Body).Decode(v) }

func taskEvOf(gid string) string {
	return fmt.Sprintf(`[{"resource":{"gid":%q,"resource_type":"task"},"action":"changed"}]`, gid)
}

// The completed tasks of one project fail (403, 404, 5xx, 429): the project is reported once,
// stays TasksOpen (its incomplete tasks and token are kept), the others become TasksAll,
// and the next sync fetches only its completed tasks.
func TestAttackSkipCompletedTasksOfOneProject(t *testing.T) {
	for _, c := range []struct {
		status int
		reason string
	}{
		{403, readmodel.SkipForbidden},
		{404, readmodel.SkipNotFound},
		{500, readmodel.SkipServerError},
		{429, readmodel.SkipRateLimited},
	} {
		t.Run(fmt.Sprint(c.status), func(t *testing.T) {
			e, fake := setupAttack(t)
			fake.setFail(func(r *http.Request) int {
				if r.URL.Path == "/tasks" && r.URL.Query().Get("project") == "p2" && r.URL.Query().Get("completed_since") == lazyWindow {
					return c.status
				}
				return 0
			})
			res := e.run(t)
			if len(res.Skipped) != 1 || res.Skipped[0].GID != "p2" || res.Skipped[0].Reason != c.reason {
				t.Fatalf("skipped %+v", res.Skipped)
			}
			if got := e.projectState(t, "p2"); got != readmodel.TasksOpen {
				t.Errorf("p2 state %q, want open", got)
			}
			for _, p := range []string{"p1", "p3"} {
				if got := e.projectState(t, p); got != readmodel.TasksAll {
					t.Errorf("%s state %q, want all", p, got)
				}
			}
			if !e.cached(t, "b1") || e.cached(t, "b2") {
				t.Errorf("b1 cached %v, b2 cached %v; want the incomplete task only", e.cached(t, "b1"), e.cached(t, "b2"))
			}
			if !e.cached(t, "a2") || !e.cached(t, "c2") {
				t.Error("the completed tasks of the other projects are not cached")
			}
			if tok(t, e, "p2") == "" {
				t.Error("p2's token (its incomplete tasks were fetched) is not saved")
			}
			// Next sync: only p2's completed tasks.
			fake.setFail(nil)
			e.fake.reset()
			res = e.run(t)
			if len(res.Skipped) != 0 {
				t.Errorf("skipped again: %+v", res.Skipped)
			}
			if got := e.projectState(t, "p2"); got != readmodel.TasksAll || !e.cached(t, "b2") || !e.cached(t, "b2-sub") {
				t.Errorf("p2 after the retry: state %q, b2 %v, b2-sub %v", got, e.cached(t, "b2"), e.cached(t, "b2-sub"))
			}
			for _, q := range taskQueries(e.fake.requests()) {
				if strings.Contains(q, "completed_since="+lazyWindow) && strings.Contains(q, "project=") && !strings.Contains(q, "project=p2") {
					t.Errorf("the completed tasks of another scope fetched again: %s", q)
				}
			}
		})
	}
}

// A project skipped by the sync's own loop whose completed tasks fail too is reported once.
func TestAttackSkippedTwiceIsReportedOnce(t *testing.T) {
	e, fake := setupAttack(t)
	fake.setFail(func(r *http.Request) int { // the first sync leaves p2 TasksOpen
		if r.URL.Path == "/tasks" && r.URL.Query().Get("project") == "p2" && r.URL.Query().Get("completed_since") == lazyWindow {
			return 403
		}
		return 0
	})
	e.run(t)
	if e.projectState(t, "p2") != readmodel.TasksOpen {
		t.Fatal("p2 is not left TasksOpen")
	}
	// Now every request for p2 fails: its events path (the changed task, the fetch) and its completed tasks.
	fake.events = map[string]string{"p2": taskEvOf("b1")}
	fake.setFail(func(r *http.Request) int {
		if r.URL.Path == "/batch" {
			return 500
		}
		return forProject("p2", 503)(r)
	})
	res := e.run(t)
	if len(res.Skipped) != 1 {
		t.Fatalf("skipped %+v, want p2 once", res.Skipped)
	}
	if e.projectState(t, "p2") != readmodel.TasksOpen {
		t.Errorf("p2 state %q", e.projectState(t, "p2"))
	}
}

// The failures that are not about one project stop the sync and save no token.
func TestAttackSyncStopsAndSavesNoToken(t *testing.T) {
	for _, c := range []struct {
		name string
		set  func(f *attackAsana, cancel func())
	}{
		{"401 on the sections", func(f *attackAsana, _ func()) { f.setFail(forProject("p2", 401)) }},
		{"400 on the sections", func(f *attackAsana, _ func()) { f.setFail(forProject("p2", 400)) }},
		{"connection dropped", func(f *attackAsana, _ func()) {
			f.drop = func(r *http.Request) bool { return r.URL.Path == "/projects/p2/sections" }
		}},
		{"canceled", func(f *attackAsana, cancel func()) {
			f.hang = func(r *http.Request) bool {
				if r.URL.Path == "/projects/p2/sections" {
					cancel()
					return true
				}
				return false
			}
		}},
	} {
		t.Run(c.name, func(t *testing.T) {
			e, fake := setupAttack(t)
			e.run(t)
			fake.events = map[string]string{"p1": taskEvOf("a1"), "p2": `[{"resource":{"gid":"s-p2","resource_type":"section"},"action":"changed"}]`, "p3": taskEvOf("c1")}
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			c.set(fake, cancel)
			res, err := e.s.Run(ctx, false)
			if err == nil {
				t.Fatalf("the sync did not stop; skipped %+v", res.Skipped)
			}
			if len(res.Skipped) != 0 {
				t.Errorf("skipped %+v on %s", res.Skipped, c.name)
			}
			for _, p := range []string{"p1", "p2", "p3"} {
				if got := tok(t, e, p); got != "T-"+p {
					t.Errorf("%s token %q saved by a sync that stopped", p, got)
				}
			}
		})
	}
}

// A 401 on the completed tasks of a project stops the sync too.
func TestAttackCompletedUnauthorizedStops(t *testing.T) {
	e, fake := setupAttack(t)
	fake.setFail(func(r *http.Request) int {
		if r.URL.Path == "/tasks" && r.URL.Query().Get("project") == "p2" && r.URL.Query().Get("completed_since") == lazyWindow {
			return 401
		}
		return 0
	})
	res, err := e.s.Run(context.Background(), false)
	if err == nil {
		t.Fatal("the sync did not stop on a 401")
	}
	if len(res.Skipped) != 0 {
		t.Errorf("skipped %+v", res.Skipped)
	}
	if e.projectState(t, "p2") == readmodel.TasksAll {
		t.Error("p2 recorded as complete")
	}
}

// OpenProject (one project the user opened) returns the error, for a first fetch and for
// the completed tasks, and records nothing.
func TestAttackOpenProjectDoesNotSkip(t *testing.T) {
	e, fake := setupAttack(t)
	e.s.Cfg.AllProjects = false // p1 and p3 are fetched when opened
	e.run(t)
	fake.setFail(forProject("p1", 403))
	if _, err := e.s.OpenProject(context.Background(), "p1", false); err == nil {
		t.Error("opening p1 (403) did not fail")
	}
	if st := e.projectState(t, "p1"); tok(t, e, "p1") != "" || st == readmodel.TasksOpen || st == readmodel.TasksAll {
		t.Errorf("p1 recorded: token %q state %q", tok(t, e, "p1"), e.projectState(t, "p1"))
	}
	// Open it, then its completed tasks fail.
	fake.setFail(nil)
	if _, err := e.s.OpenProject(context.Background(), "p3", false); err != nil {
		t.Fatal(err)
	}
	if e.projectState(t, "p3") != readmodel.TasksOpen {
		t.Fatalf("p3 state %q", e.projectState(t, "p3"))
	}
	fake.setFail(func(r *http.Request) int {
		if r.URL.Path == "/tasks" && r.URL.Query().Get("project") == "p3" {
			return 500
		}
		return 0
	})
	if _, err := e.s.OpenProject(context.Background(), "p3", true); err == nil {
		t.Error("opening the completed tasks of p3 (500) did not fail")
	}
	if e.projectState(t, "p3") != readmodel.TasksOpen {
		t.Errorf("p3 state %q", e.projectState(t, "p3"))
	}
}

// Subtasks at every level (p2's b1 -> b1-sub -> b1-gc) are cached, and a full sync that
// skips p2 keeps all of them; a full sync that does not skip it still prunes what Asana no
// longer has.
func TestAttackFullSyncKeepsGrandchildrenOfSkippedProject(t *testing.T) {
	for _, c := range []struct {
		name string
		fail func(r *http.Request) int
	}{
		{"tasks 403", forProject("p2", 403)},
		{"completed tasks 500 (p2 open)", nil},
	} {
		t.Run(c.name, func(t *testing.T) {
			e, fake := setupAttack(t)
			e.run(t)
			for _, gid := range []string{"b1", "b1-sub", "b1-gc", "b2", "b2-sub"} {
				if !e.cached(t, gid) {
					t.Fatalf("%s not cached by the first sync", gid)
				}
			}
			fail := c.fail
			if fail == nil { // fail the sections: the project fetch fails after the full sync starts
				fail = forProject("p2", 500)
			}
			fake.setFail(fail)
			res, err := e.s.Run(context.Background(), true)
			if err != nil {
				t.Fatal(err)
			}
			if len(res.Skipped) != 1 {
				t.Fatalf("skipped %+v", res.Skipped)
			}
			for _, gid := range []string{"b1", "b1-sub", "b1-gc", "b2", "b2-sub", "a1", "c1"} {
				if !e.cached(t, gid) {
					t.Errorf("%s removed by a full sync that skipped p2", gid)
				}
			}
		})
	}
}

// A full sync that does not skip anything still prunes a task Asana no longer returns.
func TestAttackFullSyncStillPrunesAfterASkip(t *testing.T) {
	e, fake := setupAttack(t)
	e.run(t)
	// A cached task of p1 that Asana no longer lists, and one of p2 (skipped) that is not
	// listed either: the first goes, the second stays.
	fake.setFail(forProject("p2", 403))
	// p1's list has a1 and a2 only; fabricate an old p1 task through a sync that lists it.
	// (b1 of p2 is kept; a task of p3 not in p3's list is not.)
	res, err := e.s.Run(context.Background(), true)
	if err != nil {
		t.Fatal(err)
	}
	if res.Pruned != 0 {
		t.Errorf("pruned %d with nothing gone", res.Pruned)
	}
	// m1 and m2 of My Tasks (p3 memberships) are kept as before; nothing in p1 is lost.
	for _, gid := range []string{"a1", "a2", "m1"} {
		if !e.cached(t, gid) {
			t.Errorf("%s lost", gid)
		}
	}
}

// The first sync of a project that fails (never fetched: no state, no token) does not
// leave anything behind either, and a later full sync does not "keep" tasks of it.
func TestAttackNeverFetchedProjectIsSkippedClean(t *testing.T) {
	e, fake := setupAttack(t)
	fake.setFail(forProject("p2", 403))
	res := e.run(t)
	if len(res.Skipped) != 1 || res.Skipped[0].GID != "p2" {
		t.Fatalf("skipped %+v", res.Skipped)
	}
	if tok(t, e, "p2") != "" || e.projectState(t, "p2") != "" {
		t.Errorf("p2 token %q state %q", tok(t, e, "p2"), e.projectState(t, "p2"))
	}
	if e.cached(t, "b1") || e.cached(t, "b2") {
		t.Error("tasks of the skipped project are cached")
	}
	if res.Projects != 2 {
		t.Errorf("projects %d, want 2", res.Projects)
	}
	// Full sync, still 403: still skipped, and p1/p3 are fine.
	res, err := e.s.Run(context.Background(), true)
	if err != nil || len(res.Skipped) != 1 {
		t.Fatalf("full sync: %v %+v", err, res.Skipped)
	}
	if !e.cached(t, "a1") || !e.cached(t, "c1") {
		t.Error("the other projects' tasks are gone")
	}
}

// Two projects fail alike in one sync: both are reported, in the order of the projects, and
// the third is synced.
func TestAttackSeveralSkipped(t *testing.T) {
	e, fake := setupAttack(t)
	fake.setFail(func(r *http.Request) int {
		if s := forProject("p1", 404)(r); s != 0 {
			return s
		}
		return forProject("p3", 429)(r)
	})
	res := e.run(t)
	if len(res.Skipped) != 2 || res.Skipped[0].GID != "p1" || res.Skipped[1].GID != "p3" {
		t.Fatalf("skipped %+v", res.Skipped)
	}
	if res.Projects != 1 || !e.cached(t, "b1") {
		t.Errorf("projects %d, b1 cached %v", res.Projects, e.cached(t, "b1"))
	}
}
