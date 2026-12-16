package sync

import (
	"context"
	"errors"
	"net/http"
	"path/filepath"
	"testing"

	"github.com/amasok/asagao/internal/asana"
	"github.com/amasok/asagao/internal/store"
)

// Asana's revision (Issue #283, openspec asana-rev design.md 2・6 章): a sync and a send
// that took the push lock raise it once at their end, also after an error or a cancel; a
// sync skipped for the lock does not.

func asanaRev(t *testing.T, st *store.Store) int64 {
	t.Helper()
	r, err := st.Revs(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	return r.Asana
}

func TestAsanaRevOnceASync(t *testing.T) {
	fake := &fakeAsana{t: t, projectTasks: `[]`}
	srv := fake.serve()
	ctx := context.Background()
	st, err := openStore(t, ctx, filepath.Join(t.TempDir(), "store.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	s := &Syncer{API: fakeClient(srv), Store: st, Cfg: Config{CompletedDays: 14}}
	before := asanaRev(t, st)
	if _, err := s.Run(ctx, false); err != nil {
		t.Fatal(err)
	}
	if got := asanaRev(t, st); got != before+1 {
		t.Fatalf("a sync raised it %d times", got-before)
	}

	// Skipped for another process's lock: not raised.
	other, err := openStore(t, ctx, st.Path())
	if err != nil {
		t.Fatal(err)
	}
	defer other.Close()
	unlock, err := other.TryLockPush()
	if err != nil {
		t.Fatal(err)
	}
	before = asanaRev(t, st)
	if _, err := s.Run(ctx, false); !errors.Is(err, ErrPushBusy) {
		t.Fatalf("run while locked: %v", err)
	}
	unlock()
	if got := asanaRev(t, st); got != before {
		t.Fatalf("a skipped sync raised it: %d -> %d", before, got)
	}

	// Cancelled while it fetches: raised once all the same.
	cctx, cancel := context.WithCancel(ctx)
	fake.duringPull = func() { cancel() }
	before = asanaRev(t, st)
	if _, err := s.Run(cctx, true); err == nil {
		t.Fatal("a cancelled sync succeeded")
	}
	if got := asanaRev(t, st); got != before+1 {
		t.Fatalf("a cancelled sync raised it %d times", got-before)
	}
}

// A sync that sends what is queued first (pushLocked, its own rewrites of the outbox)
// raises it once all the same.
func TestAsanaRevOnceASyncThatSends(t *testing.T) {
	fake := &fakeAsana{t: t, projectTasks: `[]`}
	srv := fake.serve()
	ctx := context.Background()
	st, err := openStore(t, ctx, filepath.Join(t.TempDir(), "store.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	s := &Syncer{API: fakeClient(srv), Store: st, Cfg: Config{CompletedDays: 14}}
	if _, err := s.Run(ctx, false); err != nil {
		t.Fatal(err)
	}
	if err := st.UpsertTasks(ctx, []asana.Task{{GID: "t9", Name: "T9", Workspace: &asana.Ref{GID: "w1"}}}); err != nil {
		t.Fatal(err)
	}
	if err := st.UpdateTaskLocal(ctx, "t9", map[string]any{"name": "送る"}, now); err != nil {
		t.Fatal(err)
	}
	before := asanaRev(t, st)
	res, err := s.Run(ctx, false)
	if err != nil || res.Push.Sent != 1 || len(fake.puts) != 1 {
		t.Fatalf("sync = %+v %v (puts %v)", res.Push, err, fake.puts)
	}
	if got := asanaRev(t, st); got != before+1 {
		t.Fatalf("a sync that sent raised it %d times", got-before)
	}
}

func TestAsanaRevOnceASend(t *testing.T) {
	_, _, s, st := setupPush(t)
	ctx := context.Background()
	if err := st.UpdateTaskLocal(ctx, "t1", map[string]any{"name": "B"}, now); err != nil {
		t.Fatal(err)
	}
	before := asanaRev(t, st)
	res, err := s.Push(ctx)
	if err != nil || res.Sent != 1 {
		t.Fatalf("push = %+v %v", res, err)
	}
	if got := asanaRev(t, st); got != before+1 {
		t.Fatalf("a send raised it %d times (its own rewrites of the outbox count too?)", got-before)
	}
}

func TestAsanaRevASendThatFailed(t *testing.T) {
	ws, _, s, st := setupPush(t)
	ctx := context.Background()
	if err := st.UpdateTaskLocal(ctx, "t1", map[string]any{"name": "B"}, now); err != nil {
		t.Fatal(err)
	}
	ws.setHook(func(rw http.ResponseWriter, r *http.Request) bool {
		if r.URL.Path == "/users/me" {
			rw.WriteHeader(http.StatusServiceUnavailable)
			return true
		}
		return false
	})
	before := asanaRev(t, st)
	if _, err := s.Push(ctx); err == nil {
		t.Fatal("push succeeded")
	}
	if got := asanaRev(t, st); got != before+1 {
		t.Fatalf("a failed send raised it %d times", got-before)
	}
}
