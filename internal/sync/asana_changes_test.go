package sync

import (
	"context"
	"net/http"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/amasok/asagao/internal/testsupport/fakeasana"
)

// Issue #279 段 2a: Run's pull records the changes to my tasks; the first sync does not.
func TestRunRecordsChangesToMyTasks(t *testing.T) {
	task := func(due, assignee string) string {
		return `[{"gid":"t1","name":"Mine","due_on":"` + due + `","assignee":{"gid":"` + assignee + `"},
			"modified_at":"2026-12-16T00:30:00Z","memberships":[{"project":{"gid":"p1"},"section":{"gid":"s1"}}]},
			{"gid":"t2","name":"Theirs","due_on":"` + due + `","assignee":{"gid":"u2"},
			"memberships":[{"project":{"gid":"p1"},"section":{"gid":"s1"}}]}]`
	}
	tasks := task("2026-12-20", "u1")
	srv := fakeasana.New(t)
	srv.NotFound()
	srv.Data("/users/me", `{"gid":"u1","name":"Me"}`)
	srv.Data("/workspaces", `[{"gid":"w1","name":"WS"}]`)
	srv.Data("/projects", `[{"gid":"p1","name":"Mine","members":[{"gid":"u1"}]}]`)
	srv.Data("/projects/p1/sections", `[{"gid":"s1","name":"Todo"}]`)
	srv.Handle("/tasks", func(w http.ResponseWriter, r *http.Request) { fakeasana.WriteData(w, tasks) })

	ctx := context.Background()
	st, err := openStore(t, ctx, filepath.Join(t.TempDir(), "store.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	now := time.Date(2026, 12, 16, 0, 0, 0, 0, time.UTC)
	s := &Syncer{API: fakeClient(srv), Store: st, Cfg: Config{CompletedDays: 14}, now: func() time.Time { return now }}
	count := func() int {
		t.Helper()
		page, err := st.AsanaChangesAfter(ctx, 0, 0)
		if err != nil {
			t.Fatal(err)
		}
		return len(page.Rows)
	}

	if _, err := s.Run(ctx, false); err != nil {
		t.Fatal(err)
	}
	if n := count(); n != 0 {
		t.Fatalf("the first sync recorded %d rows", n)
	}
	now = now.Add(time.Hour)
	tasks = task("2026-12-24", "u1")
	for range 2 { // the second finds nothing new
		if _, err := s.Run(ctx, false); err != nil {
			t.Fatal(err)
		}
	}
	page, err := st.AsanaChangesAfter(ctx, 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	if len(page.Rows) != 1 || page.Rows[0].TaskGID != "t1" || !slices.Equal(page.Rows[0].Changed, []string{"due"}) {
		t.Fatalf("rows = %+v", page.Rows)
	}
	// taken off me: recorded
	tasks = task("2026-12-24", "u2")
	if _, err := s.Run(ctx, false); err != nil {
		t.Fatal(err)
	}
	if n := count(); n != 2 {
		t.Fatalf("rows = %d after t1 was assigned to another", n)
	}
}
