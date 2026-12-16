package sync

import (
	"context"
	"net/http"
	"path/filepath"
	"testing"
	"time"

	"github.com/amasok/asagao/internal/readmodel"
	"github.com/amasok/asagao/internal/store"
	"github.com/amasok/asagao/internal/testsupport/fakeasana"
)

// Issue #279 stage 2a (design-asana.md 10 章 3): only Run's pull records.

func changeRows(t *testing.T, st *store.Store) []readmodel.AsanaChange {
	t.Helper()
	page, err := st.AsanaChangesAfter(context.Background(), 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	return page.Rows
}

func mineTasks(due string, extra string) string {
	return `[{"gid":"t1","name":"Mine","due_on":"` + due + `","assignee":{"gid":"u1"},
		"modified_at":"2026-12-16T00:30:00Z","memberships":[{"project":{"gid":"p1"},"section":{"gid":"s1"}}]},
		{"gid":"t2","name":"Theirs","due_on":"` + due + `","assignee":{"gid":"u2"},
		"memberships":[{"project":{"gid":"p1"},"section":{"gid":"s1"}}]}` + extra + `]`
}

type changesEnv struct {
	st    *store.Store
	s     *Syncer
	tasks *string
	now   *time.Time
}

func setupChanges(t *testing.T, cfg Config, tasks string) changesEnv {
	t.Helper()
	srv := fakeasana.New(t)
	srv.NotFound()
	srv.Data("/users/me", `{"gid":"u1","name":"Me"}`)
	srv.Data("/workspaces", `[{"gid":"w1","name":"WS"}]`)
	srv.Data("/users/me/favorites", `[]`)
	srv.Data("/projects", `[{"gid":"p1","name":"Mine","members":[{"gid":"u1"}]}]`)
	srv.Data("/projects/p1/sections", `[{"gid":"s1","name":"Todo"}]`)
	srv.Data("/projects/p1/custom_field_settings", `[]`)
	cur := tasks
	srv.Handle("/tasks", func(w http.ResponseWriter, r *http.Request) { fakeasana.WriteData(w, cur) })
	ctx := context.Background()
	st, err := openStore(t, ctx, filepath.Join(t.TempDir(), "store.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	now := time.Date(2026, 12, 16, 0, 0, 0, 0, time.UTC)
	e := changesEnv{st: st, tasks: &cur, now: &now}
	e.s = &Syncer{API: fakeClient(srv), Store: st, Cfg: cfg, now: func() time.Time { return now }}
	return e
}

// OpenProject and FetchCompleted store the tasks through the same Puller.upsert, but
// record nothing; the sync that follows still does.
func TestAttackOpenProjectAndFetchCompletedRecordNothing(t *testing.T) {
	ctx := context.Background()
	e := setupChanges(t, Config{CompletedDays: 14, LazyProjects: true}, mineTasks("2026-12-20", ""))
	e.s.DeferCompleted = true
	if _, err := e.s.Run(ctx, false); err != nil {
		t.Fatal(err)
	}
	*e.now = e.now.Add(time.Hour)
	*e.tasks = mineTasks("2026-12-24", `,{"gid":"t9","name":"New","assignee":{"gid":"u1"},"modified_at":"2026-12-16T00:40:00Z"}`)
	res, err := e.s.OpenProject(ctx, "p1", false)
	if err != nil || !res.Fetched {
		t.Fatalf("OpenProject: %+v, %v", res, err)
	}
	if got := changeRows(t, e.st); len(got) != 0 {
		t.Fatalf("OpenProject recorded %+v", got)
	}
	*e.tasks = mineTasks("2026-12-28", "")
	if _, err := e.s.FetchCompleted(ctx); err != nil {
		t.Fatal(err)
	}
	if got := changeRows(t, e.st); len(got) != 0 {
		t.Fatalf("FetchCompleted recorded %+v", got)
	}
	// control: the next sync's pull does record a change
	*e.now = e.now.Add(time.Hour)
	*e.tasks = mineTasks("2027-01-05", "")
	if _, err := e.s.Run(ctx, false); err != nil {
		t.Fatal(err)
	}
	if got := changeRows(t, e.st); len(got) == 0 {
		t.Fatal("a sync's pull recorded nothing")
	}
}

// A full pull's PruneTasks deletes my task that Asana no longer returns, recording nothing.
func TestAttackPruneOfFullSyncRecordsNothing(t *testing.T) {
	ctx := context.Background()
	e := setupChanges(t, Config{CompletedDays: 14}, mineTasks("2026-12-20", ""))
	if _, err := e.s.Run(ctx, false); err != nil {
		t.Fatal(err)
	}
	*e.now = e.now.Add(time.Hour)
	*e.tasks = `[{"gid":"t2","name":"Theirs","due_on":"2026-12-20","assignee":{"gid":"u2"},
		"memberships":[{"project":{"gid":"p1"},"section":{"gid":"s1"}}]}]`
	res, err := e.s.Run(ctx, true)
	if err != nil {
		t.Fatal(err)
	}
	if res.Pruned == 0 {
		t.Fatalf("nothing pruned: %+v", res)
	}
	if got := changeRows(t, e.st); len(got) != 0 {
		t.Fatalf("the prune recorded %+v", got)
	}
}

// The events path: a task of mine that Asana answers 404 for (TasksByGID gone) is recorded
// as removed; another's is not.
func TestAttackEventsGoneRecordsMineOnly(t *testing.T) {
	e := setupEvents(t)
	e.fake.setTask("t1", "One", `,"assignee":{"gid":"u1"}`)
	e.fake.setTask("t2", "Two", `,"assignee":{"gid":"u2"}`)
	e.run(t, 0)
	if got := changeRows(t, e.st); len(got) != 0 {
		t.Fatalf("first sync recorded %+v", got)
	}
	e.fake.mu.Lock()
	delete(e.fake.tasks, "t1")
	delete(e.fake.tasks, "t2")
	e.fake.mu.Unlock()
	e.fake.events = func(string) (int, string) {
		return 200, eventsJSON([]string{taskEvent("t1", "deleted"), taskEvent("t2", "deleted")}, "T1", false)
	}
	e.run(t, 5*time.Minute)
	if e.taskName(t, "t1") != "" || e.taskName(t, "t2") != "" {
		t.Fatal("the gone tasks were not removed")
	}
	got := changeRows(t, e.st)
	if len(got) != 1 || got[0].Op != readmodel.AsanaChangeTaskRemoved || got[0].TaskGID != "t1" {
		t.Fatalf("rows = %+v", got)
	}
}
