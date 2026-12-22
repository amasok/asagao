package sync

import (
	"bytes"
	"context"
	"io"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/amasok/asagao/internal/domain/desk"
	"github.com/amasok/asagao/internal/readmodel"
)

// Issue #319 (openspec/changes/archive/2026-12-22-local-project-gids design.md 10 章): a sync records the
// changes to another's task listed in a local project by reference, once, with the local
// project; and no local project's gid is in anything Asana receives, a send included.
func TestSyncRecordsListedTaskAndSendsNoLocalGID(t *testing.T) {
	e := setupEvents(t)
	ctx := context.Background()
	const theirs = `,"assignee":{"gid":"u2"}`
	e.fake.setTask("t1", "One", theirs)
	e.fake.setTask("t2", "Two", theirs)
	var puts int
	e.fake.setHook(func(w http.ResponseWriter, r *http.Request) bool {
		b, _ := io.ReadAll(r.Body)
		r.Body = io.NopCloser(bytes.NewReader(b))
		if s := r.URL.String() + string(b); strings.Contains(s, "desk:") || strings.Contains(s, "desk%3A") {
			t.Errorf("%s %s has a local gid: %s", r.Method, r.URL, b)
		}
		for k, v := range r.Header {
			if strings.Contains(strings.Join(v, " "), "desk:") {
				t.Errorf("header %s has a local gid: %v", k, v)
			}
		}
		if r.Method == http.MethodPut && r.URL.Path == "/tasks/t2" {
			puts++
			e.fake.tasks["t2"] = `{"gid":"t2","name":"Mine now","memberships":[{"project":{"gid":"p1"}}]` + theirs + `}`
			_, _ = io.WriteString(w, `{"data":`+e.fake.tasks["t2"]+`}`)
			return true
		}
		return false
	})
	e.run(t, 0)
	p, err := e.st.DeskCreateProject(ctx, desk.NewProject{Name: "窓口"}, desk.ByTUI, e.now)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := e.st.DeskLink(ctx, []string{"t1", "t2"}, p, "", desk.ByTUI, e.now); err != nil {
		t.Fatal(err)
	}
	if err := e.st.UpdateTaskLocal(ctx, "t2", map[string]any{"name": "Mine now"}, e.now); err != nil {
		t.Fatal(err)
	}
	e.fake.setTask("t1", "One", theirs+`,"completed":true`)
	e.fake.events = func(string) (int, string) {
		return 200, eventsJSON([]string{taskEvent("t1", "changed"), taskEvent("t2", "changed")}, "T1", false)
	}
	e.run(t, 5*time.Minute)
	e.run(t, 5*time.Minute)
	if puts != 1 {
		t.Fatalf("t2 was sent %d times", puts)
	}
	want := func(n int, op string) {
		t.Helper()
		got := changeRows(t, e.st)
		if len(got) != n || got[n-1].Op != op || got[n-1].TaskGID != "t1" || !slices.Equal(got[n-1].LocalProjectGIDs, []string{p}) {
			t.Fatalf("rows = %+v, want %d, the last a %s of t1 in %s", got, n, op, p)
		}
	}
	want(1, readmodel.AsanaChangeTaskChanged)

	e.fake.mu.Lock()
	delete(e.fake.tasks, "t1")
	e.fake.mu.Unlock()
	e.fake.events = func(string) (int, string) {
		return 200, eventsJSON([]string{taskEvent("t1", "deleted")}, "T2", false)
	}
	e.run(t, 5*time.Minute)
	e.run(t, 5*time.Minute)
	want(2, readmodel.AsanaChangeTaskRemoved)
}
