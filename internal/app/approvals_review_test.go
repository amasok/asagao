package app_test

import (
	"context"
	"net/http"
	"strings"
	gosync "sync"
	"testing"
	"time"

	"github.com/amasok/asagao/internal/asana"
	"github.com/amasok/asagao/internal/domain/approval"
	"github.com/amasok/asagao/internal/domain/task"
	"github.com/amasok/asagao/internal/testsupport/fakeasana"
)

// The review of stage 2a (Issue #246): approved deletes and creates with a section end
// done, Asana's control characters do not hold an approval, and approved entries are
// never sent in a batch.

// An approved delete_task ends done (the delete keeps the approval's sent entries).
func TestApprovalDeleteEndsDone(t *testing.T) {
	e := newApvEnv(t)
	e.srv.Handle("DELETE /tasks/t1", func(w http.ResponseWriter, r *http.Request) {
		fakeasana.WriteValue(w, http.StatusOK, map[string]any{})
	})
	e.queue(func(ctx context.Context) error {
		if err := e.st.UpdateTaskLocal(ctx, "t1", map[string]any{"due_on": "2026-12-24"}, e.now); err != nil {
			return err
		}
		_, err := e.st.DeleteTaskLocal(ctx, "t1", e.now)
		return err
	})
	e.approve()
	e.push()
	if n := e.srv.Count("DELETE /tasks/t1"); n != 1 {
		t.Fatalf("deletes = %d", n)
	}
	if s, r := e.state(); s != approval.StateDone {
		t.Fatalf("state = %s (%s)", s, r)
	}
}

// An approved create with a section whose move fails (503) is not held: the move goes on
// the next push, and the approval is done.
func TestApprovalCreateWithSectionMoveRetried(t *testing.T) {
	e := newApvEnv(t)
	ctx := context.Background()
	if err := e.st.UpsertProjects(ctx, "w1", []asana.Project{{GID: "p1", Name: "P", Members: []asana.Ref{{GID: "me"}}}}, "me"); err != nil {
		t.Fatal(err)
	}
	if err := e.st.ReplaceSections(ctx, "p1", []asana.Section{{GID: "s0", Name: "A"}, {GID: "s1", Name: "B"}}); err != nil {
		t.Fatal(err)
	}
	var mu gosync.Mutex
	moves, failMoves := 0, true // every move of the first push is answered 503
	e.srv.Handle("POST /tasks", func(w http.ResponseWriter, r *http.Request) {
		fakeasana.WriteValue(w, http.StatusCreated, map[string]any{"gid": "t9", "name": "新しい", "resource_subtype": "default_task",
			"created_at": time.Now().UTC().Format(time.RFC3339), "workspace": map[string]any{"gid": "w1"},
			"memberships": []any{map[string]any{"project": map[string]any{"gid": "p1"}, "section": map[string]any{"gid": "s0"}}}})
	})
	e.srv.Handle("GET /tasks/t9", func(w http.ResponseWriter, r *http.Request) {
		fakeasana.WriteValue(w, http.StatusOK, map[string]any{"gid": "t9", "name": "新しい", "resource_subtype": "default_task",
			"workspace":   map[string]any{"gid": "w1"},
			"memberships": []any{map[string]any{"project": map[string]any{"gid": "p1"}, "section": map[string]any{"gid": "s0"}}}})
	})
	e.srv.Handle("GET /sections/s1/tasks", func(w http.ResponseWriter, r *http.Request) {
		fakeasana.WriteValue(w, http.StatusOK, []any{})
	})
	e.srv.Handle("POST /sections/s1/addTask", func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		moves++
		if failMoves {
			fakeasana.WriteError(w, http.StatusServiceUnavailable, "busy")
			return
		}
		fakeasana.WriteValue(w, http.StatusOK, map[string]any{})
	})
	e.queue(func(ctx context.Context) error {
		_, err := e.st.CreateTaskLocal(ctx, task.NewTask{WorkspaceGID: "w1", ProjectGID: "p1", SectionGID: "s1", Name: "新しい"}, e.now)
		return err
	})
	e.approve()
	e.push()
	if s, r := e.state(); s == approval.StateHeld || s == approval.StateFailed {
		t.Fatalf("after the 503: %s (%s)", s, r)
	}
	mu.Lock()
	failMoves = false
	mu.Unlock()
	e.push()
	if s, r := e.state(); s != approval.StateDone {
		t.Fatalf("state = %s (%s)", s, r)
	}
	if n := e.srv.Count("POST /tasks"); n != 1 {
		t.Fatalf("creates = %d", n)
	}
	mu.Lock()
	defer mu.Unlock()
	if moves < 2 {
		t.Fatalf("moves = %d", moves)
	}
}

// A task whose name in Asana holds control characters: approving its rename sends it
// (the before read is kept as the store keeps it), it is not held at every push.
func TestApprovalControlCharactersInAsana(t *testing.T) {
	e := newApvEnv(t)
	e.fake.mu.Lock()
	e.fake.name = "ログイン‮の不具合\x1b[31m"
	e.fake.mu.Unlock()
	e.queue(func(ctx context.Context) error {
		return e.st.UpdateTaskLocal(ctx, "t1", map[string]any{"name": "ログインの不具合を直す"}, e.now)
	})
	sc, err := e.apv.Prepare(e.ctx, apvID)
	if err != nil {
		t.Fatal(err)
	}
	if n, _ := sc.Entries[0].Before["name"].(string); strings.ContainsAny(n, "‮\x1b") {
		t.Fatalf("before shown = %q", n)
	}
	e.approve()
	e.push()
	if s, r := e.state(); s != approval.StateDone {
		t.Fatalf("state = %s (%s)", s, r)
	}
	if p, _, _ := e.counts(); p != 1 {
		t.Fatalf("puts = %d", p)
	}
}

// The entries of an approval on two tasks are not sent in one batch: the first one's
// signature broken, neither is sent.
func TestApprovalEntriesNeverBatched(t *testing.T) {
	e := newApvEnv(t)
	ctx := context.Background()
	if err := e.st.UpsertTasks(ctx, []asana.Task{{GID: "t2", Name: "二つ目", DueOn: "2026-12-20", Workspace: &asana.Ref{GID: "w1"}}}); err != nil {
		t.Fatal(err)
	}
	t2 := map[string]any{"gid": "t2", "name": "二つ目", "due_on": "2026-12-20", "completed": false, "notes": "", "html_notes": "<body></body>",
		"resource_subtype": "default_task", "workspace": map[string]any{"gid": "w1"}, "memberships": []any{}, "tags": []any{},
		"followers": []any{}, "custom_fields": []any{}, "dependencies": []any{}}
	e.srv.Handle("GET /tasks/t2", func(w http.ResponseWriter, r *http.Request) { fakeasana.WriteValue(w, http.StatusOK, t2) })
	e.srv.Handle("PUT /tasks/t2", func(w http.ResponseWriter, r *http.Request) { fakeasana.WriteValue(w, http.StatusOK, t2) })
	e.srv.Handle("POST /batch", func(w http.ResponseWriter, r *http.Request) {
		fakeasana.WriteError(w, http.StatusInternalServerError, "no batch here")
	})
	e.queue(func(ctx context.Context) error {
		if err := e.st.UpdateTaskLocal(ctx, "t1", map[string]any{"due_on": "2026-12-24"}, e.now); err != nil {
			return err
		}
		return e.st.UpdateTaskLocal(ctx, "t2", map[string]any{"due_on": "2026-12-25"}, e.now)
	})
	e.approve()
	e.exec("UPDATE outbox SET signature = ? WHERE approval_id = ? AND approval_seq = 1", strings.Repeat("ab", 32), apvID)
	e.push()
	if n := e.srv.Count("POST /batch"); n != 0 {
		t.Fatalf("batches = %d", n)
	}
	if p, _, _ := e.counts(); p != 0 || e.srv.Count("PUT /tasks/t2") != 0 {
		t.Fatal("sent")
	}
	if s, _ := e.state(); s != approval.StateHeld {
		t.Fatalf("state = %s", s)
	}
}
