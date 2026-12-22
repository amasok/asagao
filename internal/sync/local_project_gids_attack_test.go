package sync

import (
	"context"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/amasok/asagao/internal/asana/model"
	"github.com/amasok/asagao/internal/domain/desk"
	"github.com/amasok/asagao/internal/store"
)

// Attacks on the local_project_gids of the rows of a whole sync (Issue #319).

const othersExtra = `,"assignee":{"gid":"u2"},"modified_at":"2026-11-13T00:00:00Z"`

func listTasks(t *testing.T, e *eventsEnv, tasks ...string) string {
	t.Helper()
	ctx := context.Background()
	p, err := e.st.DeskCreateProject(ctx, desk.NewProject{Name: "窓口"}, desk.ByTUI, e.now)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := e.st.DeskLink(ctx, tasks, p, "", desk.ByTUI, e.now); err != nil {
		t.Fatal(err)
	}
	return p
}

// hideFromLists serves p1's tasks without gid (the hook runs under the fake's lock).
func hideFromLists(e *eventsEnv, gid string) func(http.ResponseWriter, *http.Request) bool {
	return func(w http.ResponseWriter, r *http.Request) bool {
		if r.URL.Path != "/tasks" || r.URL.Query().Get("project") != "p1" {
			return false
		}
		var all []string
		for g, js := range e.fake.tasks {
			if g != gid {
				all = append(all, js)
			}
		}
		fmt.Fprintf(w, `{"data":[%s]}`, strings.Join(all, ","))
		return true
	}
}

// Listing a task of a project that was not synced: the sync then fetches it all, and the
// other tasks of it, new or changed, make no row.
func TestAttackSyncFirstSyncOfListedProject(t *testing.T) {
	e := setupEvents(t)
	ctx := context.Background()
	e.run(t, 0)
	other := &model.Ref{GID: "u2"}
	in := []model.Membership{{Project: &model.Ref{GID: "p2"}}}
	if err := e.st.UpsertTasks(ctx, []model.Task{
		{GID: "t5", Name: "old five", Assignee: other, Memberships: in},
		{GID: "t6", Name: "old six", Assignee: other, Memberships: in},
	}); err != nil {
		t.Fatal(err)
	}
	p := listTasks(t, e, "t5")
	task := func(g, name string) string {
		return fmt.Sprintf(`{"gid":%q,"name":%q,"memberships":[{"project":{"gid":"p2"}}]%s}`, g, name, othersExtra)
	}
	listed := 0
	e.fake.setHook(func(w http.ResponseWriter, r *http.Request) bool {
		q := r.URL.Query()
		switch {
		case r.URL.Path == "/projects":
			fmt.Fprint(w, `{"data":[{"gid":"p1","name":"P","members":[{"gid":"u1"}]},{"gid":"p2","name":"Q","members":[]}]}`)
		case r.URL.Path == "/projects/p2/sections", r.URL.Path == "/projects/p2/custom_field_settings":
			fmt.Fprint(w, `{"data":[]}`)
		case r.URL.Path == "/tasks" && q.Get("project") == "p2":
			listed++
			fmt.Fprintf(w, `{"data":[%s,%s,%s]}`, task("t5", "new five"), task("t6", "new six"), task("t7", "seven"))
		case r.URL.Path == "/events" && q.Get("resource") == "p2":
			w.WriteHeader(http.StatusPreconditionFailed)
			fmt.Fprint(w, `{"errors":[{"message":"Sync token invalid or too old"}],"sync":"Q0"}`)
		default:
			return false
		}
		return true
	})
	e.run(t, 5*time.Minute)
	if listed == 0 || e.taskName(t, "t7") != "seven" {
		t.Fatalf("p2 was not synced: %v", e.fake.log)
	}
	got := changeRows(t, e.st)
	if len(got) != 1 || got[0].TaskGID != "t5" || !slices.Equal(got[0].LocalProjectGIDs, []string{p}) {
		t.Fatalf("rows = %+v", got)
	}
}

// The first pull after listing: one row when what is cached is old, none when it is new.
func TestAttackSyncRightAfterListing(t *testing.T) {
	e := setupEvents(t)
	e.fake.setTask("t1", "One", othersExtra)
	e.fake.setTask("t2", "Two", othersExtra)
	e.run(t, 0)
	// t1 changed before it was listed and is not pulled yet; t2 did not
	e.fake.setTask("t1", "Changed before listing", othersExtra)
	p := listTasks(t, e, "t1", "t2")
	e.fake.events = func(string) (int, string) {
		return 200, eventsJSON([]string{taskEvent("t1", "changed"), taskEvent("t2", "changed")}, "T1", false)
	}
	e.run(t, 5*time.Minute)
	e.run(t, 5*time.Minute)
	got := changeRows(t, e.st)
	if len(got) != 1 || got[0].TaskGID != "t1" || !slices.Equal(got[0].LocalProjectGIDs, []string{p}) {
		t.Fatalf("rows = %+v", got)
	}
}

// A listed task the full sync pruned and the next fetches again by its gid: no row; nor
// after a reset, though the reference stays.
func TestAttackSyncRefetchAndResetRecordNothing(t *testing.T) {
	e := setupEvents(t)
	ctx := context.Background()
	e.run(t, 0)
	// t9 is in no project Asana lists: only its gid finds it
	if err := e.st.UpsertTasks(ctx, []model.Task{{GID: "t9", Name: "Nine", Assignee: &model.Ref{GID: "u2"}}}); err != nil {
		t.Fatal(err)
	}
	p := listTasks(t, e, "t9")
	gone := func() bool {
		d, err := e.st.GetTask(ctx, "t9")
		return err != nil || d.Name == ""
	}
	full := func() {
		t.Helper()
		e.now = e.now.Add(25 * time.Hour)
		if _, err := e.s.Run(ctx, true); err != nil {
			t.Fatal(err)
		}
	}
	full()
	if !gone() {
		t.Fatal("t9 was not pruned")
	}
	e.fake.mu.Lock()
	e.fake.tasks["t9"] = `{"gid":"t9","name":"Nine, renamed"` + othersExtra + `}`
	e.fake.mu.Unlock()
	// the project listing must not bring it
	e.fake.setHook(hideFromLists(e, "t9"))
	e.run(t, 5*time.Minute)
	if gone() || len(e.fake.calls("BATCH t9")) != 1 {
		t.Fatalf("t9 not fetched again: %v", e.fake.log)
	}
	if got := changeRows(t, e.st); len(got) != 0 {
		t.Fatalf("rows after the refetch = %+v", got)
	}

	if _, err := e.st.ResetUpTo(ctx, store.AnyUnsent, e.now); err != nil {
		t.Fatal(err)
	}
	e.run(t, 5*time.Minute)
	e.run(t, 5*time.Minute)
	if got := changeRows(t, e.st); len(got) != 0 {
		t.Fatalf("rows after a reset = %+v (window %s)", got, p)
	}
	if gone() {
		t.Fatal("t9 not fetched after the reset")
	}
}
