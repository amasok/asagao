package sync

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/amasok/asagao/internal/readmodel"
	"github.com/amasok/asagao/internal/store"
)

// When a project's tasks last matched Asana's, and the projects the last sync skipped
// (Issue #339, agent-info design-sync.md 5 and 6).

// syncedAt is the project's tasks_synced_at as project list shows it ("" when left out).
func syncedAt(t *testing.T, st *store.Store, project string) string {
	t.Helper()
	ps, err := st.ListProjects(context.Background(), false)
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range ps {
		if p.GID == project {
			if p.TasksSyncedAt == nil {
				return ""
			}
			return p.TasksSyncedAt.Format(time.RFC3339)
		}
	}
	t.Fatalf("no project %s", project)
	return ""
}

func lastSyncAt(t *testing.T, st *store.Store) string {
	t.Helper()
	at, err := st.LastSyncAt(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	return at.Format(time.RFC3339)
}

func wantSynced(t *testing.T, e *eventsEnv, want string) {
	t.Helper()
	if got := syncedAt(t, e.st, "p1"); got != want {
		t.Errorf("tasks_synced_at %q, want %q", got, want)
	}
}

func stampOf(e *eventsEnv) string { return e.now.Format(time.RFC3339) }

// fail answers the requests to path with status.
func fail(path string, status int) func(http.ResponseWriter, *http.Request) bool {
	return func(w http.ResponseWriter, r *http.Request) bool {
		if r.URL.Path != path {
			return false
		}
		w.WriteHeader(status)
		fmt.Fprint(w, `{"errors":[{"message":"no"}]}`)
		return true
	}
}

// chain serves the events T0 -> T1 -> ... : named[i] is what happened between Ti and Ti+1.
func chain(named ...[]string) func(string) (int, string) {
	return func(token string) (int, string) {
		var k int
		if _, err := fmt.Sscanf(token, "T%d", &k); err != nil {
			return http.StatusPreconditionFailed, `{"errors":[{"message":"no token"}],"sync":"T0"}`
		}
		var evs []string
		for _, n := range named[min(k, len(named)):] {
			for _, gid := range n {
				evs = append(evs, taskEvent(gid, "changed"))
			}
		}
		return 200, eventsJSON(evs, fmt.Sprint("T", max(k, len(named))), false)
	}
}

func TestTasksSyncedAdvances(t *testing.T) {
	e := setupEvents(t)
	e.fake.events = chain()
	e.run(t, 0)
	wantSynced(t, e, stampOf(e))
	e.run(t, 5*time.Minute) // nothing changed
	wantSynced(t, e, stampOf(e))
	if lastSyncAt(t, e.st) != stampOf(e) {
		t.Errorf("last_sync %s", lastSyncAt(t, e.st))
	}
	if res := e.run(t, time.Hour); !res.Poll || res.Full {
		t.Fatalf("setup: want a poll: %+v", res)
	}
	wantSynced(t, e, stampOf(e))
}

// Asana could not give the events: the time stays until they are read again.
func TestTasksSyncedStaysWithoutEvents(t *testing.T) {
	e := setupEvents(t)
	e.fake.events = chain()
	e.run(t, 0)
	was := stampOf(e)
	e.fake.events = func(string) (int, string) { return 503, `{}` }
	e.run(t, 5*time.Minute)
	wantSynced(t, e, was)
	e.fake.events = chain()
	e.run(t, 5*time.Minute)
	wantSynced(t, e, stampOf(e))
}

// The project is skipped while t2 changes; then the tasks its events name cannot be fetched,
// and modified_since from the last sync does not tell of t2. The events are read again by
// the sync after, which takes t2's change (design-sync.md 5.4).
func TestSkippedThenBatchFailureLosesNothing(t *testing.T) {
	e := setupEvents(t)
	e.fake.events = chain()
	e.run(t, 0)
	was := stampOf(e)

	e.fake.setTask("t2", "changed while skipped", "")
	e.fake.events = chain([]string{"t2"})
	e.fake.setHook(func(w http.ResponseWriter, r *http.Request) bool { // p1 is refused
		return fail("/batch", 502)(w, r) || (r.URL.Query().Get("project") == "p1" && fail("/tasks", 403)(w, r))
	})
	if res := e.run(t, 5*time.Minute); len(res.Skipped) != 1 {
		t.Fatalf("setup: skipped %+v", res.Skipped)
	}
	wantSynced(t, e, was)

	e.fake.setHook(func(w http.ResponseWriter, r *http.Request) bool {
		if r.URL.Path == "/tasks" && r.URL.Query().Get("project") == "p1" { // t2 changed before
			fmt.Fprint(w, `{"data":[]}`)
			return true
		}
		return fail("/batch", 502)(w, r)
	})
	if res := e.run(t, 5*time.Minute); len(res.Skipped) != 0 || res.Fallbacks != 1 {
		t.Fatalf("setup: %+v", res)
	}
	if e.token(t) != "T0" {
		t.Errorf("token %q saved past the tasks not fetched", e.token(t))
	}
	wantSynced(t, e, was)

	e.fake.setHook(nil)
	e.run(t, 5*time.Minute)
	if got := e.taskName(t, "t2"); got != "changed while skipped" {
		t.Errorf("t2 %q: the change made while the project was skipped is lost", got)
	}
	if e.token(t) != "T1" {
		t.Errorf("token %q", e.token(t))
	}
	wantSynced(t, e, stampOf(e))
}

// A task that always answers 500 holds the events' token, but not the sync, and only until
// the next full sync: each sync asks for it once, and after the full one no more.
func TestTaskThatAlwaysFails(t *testing.T) {
	e := setupEvents(t)
	e.fake.events = chain()
	e.run(t, 0)
	was := stampOf(e)
	e.fake.events = chain([]string{"sub"}) // (a subtask: a listing of the project has it not)
	e.fake.setHook(func(w http.ResponseWriter, r *http.Request) bool {
		if r.URL.Path != "/batch" {
			return false
		}
		e.fake.log = append(e.fake.log, "FAILED BATCH")
		fmt.Fprint(w, `{"data":[{"status_code":500,"body":{"errors":[{"message":"broken"}]}}]}`)
		return true
	})
	for range 3 {
		res := e.run(t, 5*time.Minute)
		if res.Fallbacks != 1 || len(e.fake.calls("FAILED BATCH")) != 1 || len(e.fake.calls("GET /tasks project=p1")) != 1 {
			t.Fatalf("result %+v\n%v", res, e.fake.log)
		}
		if lastSyncAt(t, e.st) != stampOf(e) || e.token(t) != "T0" {
			t.Fatalf("last_sync %s token %s", lastSyncAt(t, e.st), e.token(t))
		}
		wantSynced(t, e, was)
	}
	if res := e.run(t, FullSyncInterval); !res.Full {
		t.Fatalf("setup: want a full sync: %+v", res)
	}
	wantSynced(t, e, stampOf(e))
	if e.token(t) != "T1" {
		t.Errorf("token %q after the full sync", e.token(t))
	}
	e.run(t, 5*time.Minute)
	if got := e.fake.calls("FAILED BATCH"); len(got) != 0 {
		t.Errorf("asked again after the full sync: %v", got)
	}
	wantSynced(t, e, stampOf(e))
}

// A task that is gone or refused (404, 403) is no failure: the token goes on.
func TestGoneTaskAdvances(t *testing.T) {
	for _, status := range []int{403, 404} {
		t.Run(fmt.Sprint(status), func(t *testing.T) {
			e := setupEvents(t)
			e.fake.events = chain()
			e.run(t, 0)
			e.fake.events = chain([]string{"t1"})
			e.fake.setHook(func(w http.ResponseWriter, r *http.Request) bool {
				if r.URL.Path != "/batch" {
					return false
				}
				fmt.Fprintf(w, `{"data":[{"status_code":%d,"body":{"errors":[{"message":"no"}]}}]}`, status)
				return true
			})
			if res := e.run(t, 5*time.Minute); res.Fallbacks != 0 || e.token(t) != "T1" {
				t.Fatalf("%+v token %q", res, e.token(t))
			}
			wantSynced(t, e, stampOf(e))
		})
	}
}

// More events than one sync reads, or a page that fails: the time stays until the rest is read.
func TestTasksSyncedWaitsForAllEvents(t *testing.T) {
	for _, failing := range []bool{false, true} {
		t.Run(fmt.Sprint("page fails ", failing), func(t *testing.T) {
			e := setupEvents(t)
			e.fake.events = chain()
			e.run(t, 0)
			was := stampOf(e)
			pages, down := maxEventPages+3, failing
			e.fake.events = func(token string) (int, string) {
				var k int
				_, _ = fmt.Sscanf(token, "T%d", &k)
				if down && k == 2 {
					return 502, `{}`
				}
				return 200, eventsJSON(nil, fmt.Sprint("T", min(k+1, pages)), k+1 < pages)
			}
			e.run(t, 5*time.Minute)
			wantSynced(t, e, was)
			down = false
			e.run(t, 5*time.Minute)
			if failing { // T2 + 20 pages: one more is left
				wantSynced(t, e, was)
				e.run(t, 5*time.Minute)
			}
			wantSynced(t, e, stampOf(e))
		})
	}
}

// An older version synced the same store (the token moved, the record did not), or the store
// was just updated: left out or as it was until everything is fetched again.
func TestTasksSyncedNeedsAKnownStart(t *testing.T) {
	ctx := context.Background()
	e := setupEvents(t)
	e.fake.events = chain()
	e.run(t, 0)
	was := stampOf(e)
	if err := e.st.SetEventsToken(ctx, "p1", "T7"); err != nil {
		t.Fatal(err)
	}
	e.run(t, 5*time.Minute)
	wantSynced(t, e, was)
	if err := e.st.SetSyncState(ctx, "tasks_synced:p1", ""); err != nil {
		t.Fatal(err)
	}
	e.run(t, 5*time.Minute)
	wantSynced(t, e, "")
	e.now = e.now.Add(5 * time.Minute)
	if _, err := e.s.Run(ctx, true); err != nil {
		t.Fatal(err)
	}
	wantSynced(t, e, stampOf(e))
}

// A sync that fails on a subtask records nothing.
func TestTasksSyncedNotOnFailedSubtasks(t *testing.T) {
	e := setupEvents(t)
	e.fake.events = chain()
	e.run(t, 0)
	was := stampOf(e)
	e.fake.setTask("t3", "new", `,"num_subtasks":1`)
	e.fake.events = func(string) (int, string) { return 200, eventsJSON([]string{taskEvent("t3", "added")}, "T1", false) }
	e.fake.setHook(fail("/tasks/t3/subtasks", 500))
	e.now = e.now.Add(5 * time.Minute)
	if _, err := e.s.Run(context.Background(), false); err == nil {
		t.Fatal("setup: the sync should fail")
	}
	wantSynced(t, e, was)
	e.fake.setHook(nil)
	e.run(t, 5*time.Minute)
	wantSynced(t, e, stampOf(e))
}

func lastSkippedOf(t *testing.T, st *store.Store) []readmodel.SkippedProject {
	t.Helper()
	stats, err := st.Stats(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	return stats.Skipped
}

func TestSkippedProjectIsRecorded(t *testing.T) {
	for _, status := range []int{403, 404, 429, 503} {
		t.Run(fmt.Sprint(status), func(t *testing.T) {
			e, fake := setupFailing(t)
			e.run(t)
			was := syncedAt(t, e.st, "p2")
			if was == "" {
				t.Fatal("no tasks_synced_at after the first sync")
			}
			if sk := lastSkippedOf(t, e.st); sk == nil || len(sk) != 0 {
				t.Errorf("skipped %#v, want empty and not nil", sk)
			}
			fake.setFail("p2", status)
			e.now = e.now.Add(2 * time.Hour) // a poll: the projects are fetched
			e.run(t)
			if sk := lastSkippedOf(t, e.st); len(sk) != 1 || sk[0].GID != "p2" || sk[0].Status != status {
				t.Errorf("skipped %+v", sk)
			}
			if got := syncedAt(t, e.st, "p2"); got != was {
				t.Errorf("p2 %s, want %s", got, was)
			}
			if got := syncedAt(t, e.st, "p1"); got != lastSyncAt(t, e.st) {
				t.Errorf("p1 %s, last_sync %s", got, lastSyncAt(t, e.st))
			}
			// a sync that stops changes neither
			last := lastSyncAt(t, e.st)
			fake.setFail("p1", http.StatusUnauthorized)
			e.now = e.now.Add(2 * time.Hour)
			if _, err := e.s.Run(context.Background(), false); err == nil {
				t.Fatal("setup: a 401 should stop the sync")
			}
			if sk := lastSkippedOf(t, e.st); len(sk) != 1 || lastSyncAt(t, e.st) != last {
				t.Errorf("after a sync that stopped: skipped %+v last_sync %s", sk, lastSyncAt(t, e.st))
			}
			fake.setFail("p1", 0)
			fake.setFail("p2", 0)
			e.run(t)
			if sk := lastSkippedOf(t, e.st); sk == nil || len(sk) != 0 {
				t.Errorf("skipped %#v after p2 answered", sk)
			}
		})
	}
}

// The completed tasks of p2 cannot be fetched: by the sync itself, or after it by
// FetchCompleted. p2 is in the list, and has no time until they are fetched.
func TestCompletedTasksSkipped(t *testing.T) {
	for _, deferred := range []bool{false, true} {
		t.Run(fmt.Sprint("deferred ", deferred), func(t *testing.T) {
			ctx := context.Background()
			e, fake := setupAttack(t)
			e.s.DeferCompleted = deferred
			fake.setFail(func(r *http.Request) int {
				q := r.URL.Query()
				if r.URL.Path == "/tasks" && q.Get("project") == "p2" && strings.HasPrefix(q.Get("completed_since"), lazyWindow[:10]) {
					return 403
				}
				return 0
			})
			first := lazyNow.Format(time.RFC3339)
			e.run(t)
			if deferred {
				if got := syncedAt(t, e.st, "p1"); got != "" {
					t.Errorf("p1 %q before its completed tasks came", got)
				}
				e.now = e.now.Add(time.Second)
				if _, err := e.s.FetchCompleted(ctx); err != nil {
					t.Fatal(err)
				}
				if _, err := e.s.FetchCompleted(ctx); err != nil { // again: once in the list
					t.Fatal(err)
				}
			}
			if got := syncedAt(t, e.st, "p1"); got != first {
				t.Errorf("p1 %q, want %q", got, first)
			}
			if got := syncedAt(t, e.st, "p2"); got != "" {
				t.Errorf("p2 %q without its completed tasks", got)
			}
			if sk := lastSkippedOf(t, e.st); len(sk) != 1 || sk[0].GID != "p2" {
				t.Errorf("skipped %+v", sk)
			}
			fake.setFail(nil)
			if _, err := e.s.FetchCompleted(ctx); err != nil {
				t.Fatal(err)
			}
			if got := syncedAt(t, e.st, "p2"); got != first {
				t.Errorf("p2 %q after its completed tasks came, want %q", got, first)
			}
		})
	}
}

// A project opened by itself: the start of that fetch, later than last_sync.
func TestOpenProjectTasksSynced(t *testing.T) {
	ctx := context.Background()
	e := setupLazy(t, Config{CompletedDays: 14, LazyProjects: true})
	e.run(t)
	if got := syncedAt(t, e.st, "p1"); got != "" {
		t.Errorf("p1 %q though never fetched", got)
	}
	e.now = e.now.Add(time.Minute)
	if _, err := e.s.OpenProject(ctx, "p1", true); err != nil {
		t.Fatal(err)
	}
	opened := e.now.Format(time.RFC3339)
	if got := syncedAt(t, e.st, "p1"); got != opened {
		t.Errorf("p1 %q, want %q", got, opened)
	}
	e.now = e.now.Add(time.Minute)
	if _, err := e.s.OpenProject(ctx, "p1", true); err != nil { // nothing is fetched
		t.Fatal(err)
	}
	if got := syncedAt(t, e.st, "p1"); got != opened {
		t.Errorf("p1 %q, want %q", got, opened)
	}
}
