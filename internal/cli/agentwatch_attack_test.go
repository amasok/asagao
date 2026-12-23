package cli

import (
	"context"
	"database/sql"
	"strings"
	"testing"
	"time"

	usecase "github.com/amasok/asagao/internal/app"
	"github.com/amasok/asagao/internal/domain/agentwatch"
	"github.com/amasok/asagao/internal/store"
)

// Attacks on agent wait (Issue #361): a store another process holds, a full table of
// watchers, the watcher of another way in.

// While another connection holds the write lock the wait goes on, says so once on stderr,
// and records itself at a beat after the lock is gone.
func TestAttackAgentWaitStoreLocked(t *testing.T) {
	e := newAgentWaitEnv(t)
	db, err := sql.Open("sqlite", e.path+"?_pragma=busy_timeout(5000)&_txlock=immediate")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	tx, err := db.Begin()
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()
	var real []time.Duration
	last := time.Now()
	e.each = func(n int) {
		real = append(real, time.Since(last))
		switch n {
		case 12: // one beat failed under the lock
			if err := tx.Rollback(); err != nil {
				t.Error(err)
			}
		case 24:
			if w := e.watcher(); w.ID == "" || w.Waiting != 1 {
				t.Errorf("not recorded after the lock: %+v", w)
			}
		}
		last = time.Now()
	}
	out, errOut, err := e.run(context.Background(), "wait", "--json", "--wait", "25s")
	res := decode[agentWaited](t, out)
	if err != nil || res.Status != usecase.WaitTimeout || e.slept != 25 {
		t.Fatalf("%q, %v after %d", out, err, e.slept)
	}
	if strings.Count(errOut, "\n") != 1 || strings.Contains(errOut, res.Watcher) {
		t.Errorf("stderr: %q", errOut)
	}
	for i, d := range real {
		if d > 3*time.Second {
			t.Errorf("stood still for %s before sleep %d", d, i+1)
		}
	}
	if w := e.watcher(); w.Waiting != 0 {
		t.Errorf("after it: %+v", w)
	}
}

// With 64 watchers there the wait goes on and says so; once one is gone it is recorded.
func TestAttackAgentWaitWatchersFull(t *testing.T) {
	e := newAgentWaitEnv(t)
	var ids []string
	e.store(func(ctx context.Context, st *store.Store) error {
		for range agentwatch.MaxWatchers {
			id := usecase.NewWatcherID()
			ids = append(ids, id)
			if err := st.PutWatcher(ctx, agentwatch.Watcher{ID: id, By: "mcp:other", Via: agentwatch.ViaMCP, Waiting: 1}, e.now); err != nil {
				return err
			}
		}
		return nil
	})
	id := usecase.NewWatcherID()
	recorded := func() (found bool) {
		e.store(func(ctx context.Context, st *store.Store) error {
			ws, err := st.Watchers(ctx)
			for _, w := range ws {
				found = found || w.ID == id
			}
			return err
		})
		return found
	}
	e.each = func(n int) {
		switch n {
		case 2:
			if recorded() {
				t.Error("recorded over the limit")
			}
			e.store(func(ctx context.Context, st *store.Store) error { return st.EndWatcher(ctx, ids[0], e.now) })
		case 12:
			if !recorded() {
				t.Error("not recorded once there is room")
			}
		}
	}
	out, errOut, err := e.run(context.Background(), "wait", "--watcher", id, "--wait", "15s")
	if err != nil || e.slept != 15 || strings.Count(errOut, "\n") != 1 || strings.Contains(errOut, id) || !strings.Contains(out, "--watcher "+id) {
		t.Errorf("%q %q %v after %d", out, errOut, err, e.slept)
	}
}

// The id of an MCP server's watcher is refused without saying it, and its row is left as it
// is.
func TestAttackAgentWaitMCPWatcher(t *testing.T) {
	e := newAgentWaitEnv(t)
	id := usecase.NewWatcherID()
	e.store(func(ctx context.Context, st *store.Store) error {
		return st.PutWatcher(ctx, agentwatch.Watcher{ID: id, By: "mcp:other", Via: agentwatch.ViaMCP, Waiting: 1}, e.now)
	})
	for range 2 {
		out, errOut, err := e.run(context.Background(), "wait", "--watcher", id, "--wait", "1s")
		if err == nil || strings.Contains(out+errOut+err.Error(), id) || e.slept != 0 {
			t.Errorf("%q %q %v", out, errOut, err)
		}
		e.now = e.now.Add(time.Hour) // gone long ago: still not to be taken over
	}
	if w := e.watcher(); w.By != "mcp:other" || w.Via != agentwatch.ViaMCP {
		t.Errorf("%+v", w)
	}
}
