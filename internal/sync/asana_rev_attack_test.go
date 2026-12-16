package sync

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"

	"github.com/amasok/asagao/internal/asana"
	"github.com/amasok/asagao/internal/store"
)

// Attack tests for Asana's revision (Issue #283).

// CreateProject stores the project in the cache: it raises the revision (once, at least).
func TestAsanaRevAttackCreateProjectRaises(t *testing.T) {
	ctx := context.Background()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/projects" && r.Method == http.MethodPost {
			fmt.Fprint(w, `{"data":{"gid":"P1","name":"新規","workspace":{"gid":"w1"}}}`)
			return
		}
		fmt.Fprint(w, `{"data":[]}`)
	}))
	defer srv.Close()
	st, err := openStore(t, ctx, filepath.Join(t.TempDir(), "store.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	_ = st.UpsertWorkspaces(ctx, []asana.Workspace{{GID: "w1"}})
	api := asana.NewClient(srv.Client())
	api.BaseURL = srv.URL
	api.MaxRetries = 0
	s := &Syncer{API: api, Store: st}
	before := asanaRev(t, st)
	if _, err := s.CreateProject(ctx, "新規", ""); err != nil {
		t.Fatal(err)
	}
	if got := asanaRev(t, st); got <= before {
		t.Fatalf("CreateProject did not raise the revision: %d -> %d", before, got)
	}
}

// InstantiateTask stores the task it made: it raises the revision, also when the
// request failed (the recovery may have stored something).
func TestAsanaRevAttackInstantiateTaskRaises(t *testing.T) {
	_, s, st, _ := setupTemplates(t)
	before := asanaRev(t, st)
	if _, err := s.InstantiateTask(context.Background(), tmplTask, ""); err != nil {
		t.Fatal(err)
	}
	if got := asanaRev(t, st); got <= before {
		t.Fatalf("InstantiateTask did not raise the revision: %d -> %d", before, got)
	}
}

// A send with several entries (a local task made, then changed, a comment) rewrites the
// outbox many times (pushLocked, replacing the local gid): the revision still goes up
// exactly once.
func TestAsanaRevAttackSendWithManyEntriesRaisesOnce(t *testing.T) {
	_, _, s, st := setupPush(t)
	ctx := context.Background()
	if _, err := st.CreateTaskLocal(ctx, store.NewTask{ProjectGID: "p1", Name: "新しい"}, now); err != nil {
		t.Fatal(err)
	}
	if err := st.UpdateTaskLocal(ctx, "t1", map[string]any{"name": "B"}, now); err != nil {
		t.Fatal(err)
	}
	if err := st.UpdateTaskLocal(ctx, "t1", map[string]any{"name": "C"}, now); err != nil {
		t.Fatal(err)
	}
	before := asanaRev(t, st)
	res, err := s.Push(ctx)
	if err != nil || res.Sent < 2 {
		t.Fatalf("push = %+v %v", res, err)
	}
	if got := asanaRev(t, st); got != before+1 {
		t.Fatalf("a send of %d entries raised it %d times", res.Sent, got-before)
	}
	// Nothing to send: the send still takes the lock and raises once (the same rule).
	before = asanaRev(t, st)
	if _, err := s.Push(ctx); err != nil {
		t.Fatal(err)
	}
	if got := asanaRev(t, st); got != before+1 {
		t.Fatalf("an empty send raised it %d times", got-before)
	}
}

// A send skipped for another process's lock does not raise it.
func TestAsanaRevAttackBusySendDoesNotRaise(t *testing.T) {
	_, _, s, st := setupPush(t)
	ctx := context.Background()
	other, err := openStore(t, ctx, st.Path())
	if err != nil {
		t.Fatal(err)
	}
	defer other.Close()
	unlock, err := other.TryLockPush()
	if err != nil {
		t.Fatal(err)
	}
	defer unlock()
	before := asanaRev(t, st)
	if _, err := s.Push(ctx); err == nil {
		t.Fatal("push while locked succeeded")
	}
	if got := asanaRev(t, st); got != before {
		t.Fatalf("a busy send raised it: %d -> %d", before, got)
	}
}
