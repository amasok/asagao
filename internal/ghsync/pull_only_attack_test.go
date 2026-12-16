package ghsync

import (
	"context"
	"database/sql"
	"testing"
	"time"

	"github.com/amasok/asagao/internal/app"
	"github.com/amasok/asagao/internal/readmodel"
)

func (e *pushEnv) exec1(t *testing.T, q string, args ...any) {
	t.Helper()
	db, err := sql.Open("sqlite", e.st.Path())
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Exec(q, args...); err != nil {
		t.Fatal(q, err)
	}
}

func (e *pushEnv) setCount() int {
	e.f.mu.Lock()
	defer e.f.mu.Unlock()
	return len(e.f.sets)
}

// A pull-only sync still imports Projects and their Items, and says how many wait.
func TestPullOnlyStillImportsProjectItems(t *testing.T) {
	e := newPushEnv(t, 2)
	e.queue(t, "PVT_1", item0, "o_done", "U_me")
	e.now = e.now.Add(time.Minute)
	res, err := e.p.Sync(context.Background(), readmodel.SyncOptions{Interactive: true, PullOnly: true})
	if err != nil {
		t.Fatal(err)
	}
	got := res.Providers[0]
	if got.Projects != 1 || got.Items != 2 {
		t.Fatalf("the import did not run: %+v", got)
	}
	if got.Push == nil || got.Push.Remaining != 1 || e.setCount() != 0 {
		t.Fatalf("push %+v, sets %d", got.Push, e.setCount())
	}
}

// A pull-only sync does not call RecoverInterrupted: a "sending" row stays "sending",
// and is counted in remaining; the next ordinary sync takes it up.
func TestPullOnlyLeavesSendingRow(t *testing.T) {
	e := newPushEnv(t, 1)
	e.queue(t, "PVT_1", item0, "o_done", "U_me")
	e.exec1(t, `UPDATE outbox SET state = 'sending' WHERE place = 'github'`)
	e.now = e.now.Add(time.Minute)
	res, err := e.p.Sync(context.Background(), readmodel.SyncOptions{Interactive: true, PullOnly: true})
	if err != nil {
		t.Fatal(err)
	}
	if got := res.Providers[0].Push; got == nil || got.Remaining != 1 {
		t.Fatalf("push %+v, want remaining 1 (a sending row counts)", got)
	}
	ops := e.ops(t)
	if len(ops) != 1 || ops[0].State != "sending" || e.setCount() != 0 {
		t.Fatalf("the sending row was touched: %+v (sets %d)", ops, e.setCount())
	}
	res2 := syncAt(t, e.p, &e.now, e.now.Add(2*time.Minute), true)
	if e.setCount() != 1 || res2.Push == nil || res2.Push.Remaining != 0 {
		t.Fatalf("an ordinary sync should recover and send: %+v (sets %d)", res2.Push, e.setCount())
	}
}

// Nothing queued: remaining is 0 (the entry is there, but says nothing).
func TestPullOnlyNothingQueuedRemainingZero(t *testing.T) {
	e := newPushEnv(t, 1)
	e.now = e.now.Add(time.Minute)
	res, err := e.p.Sync(context.Background(), readmodel.SyncOptions{Interactive: true, PullOnly: true})
	if err != nil {
		t.Fatal(err)
	}
	if got := res.Providers[0].Push; got != nil && got.Remaining != 0 {
		t.Fatalf("push %+v", got)
	}
}

// Through a Remote restricted to pulling (a --read-only server): GitHub's queued
// change never reaches the fake, whatever the options say.
func TestReadOnlyRemoteSendsNothingToGitHub(t *testing.T) {
	e := newPushEnv(t, 1)
	e.queue(t, "PVT_1", item0, "o_done", "U_me")
	remote := app.NewRemote(app.RemoteConfig{GitHub: func(context.Context) (app.Provider, error) { return e.p, nil }})
	remote.RestrictToPull()
	e.now = e.now.Add(time.Minute)
	ctx := context.Background()
	for _, o := range []readmodel.SyncOptions{{}, {Interactive: true}, {ForceFull: true, Interactive: true}} {
		res, _ := remote.Sync(ctx, o)
		for _, pr := range res.Providers {
			if pr.Push != nil && pr.Push.Sent != 0 {
				t.Fatalf("sent: %+v", pr.Push)
			}
		}
	}
	rep := app.PushNow{}.PushGitHub(ctx, remote)
	if rep.Outcome == app.PushSent {
		t.Fatalf("PushGitHub sent: %+v", rep)
	}
	if e.setCount() != 0 || e.fakeStatus("PVT_1", item0) == "o_done" || len(e.ops(t)) != 1 {
		t.Fatalf("GitHub got a mutation (%d), ops %+v", e.setCount(), e.ops(t))
	}
	var remaining int
	res, _ := remote.Sync(ctx, readmodel.SyncOptions{Interactive: true})
	for _, pr := range res.Providers {
		if pr.Push != nil {
			remaining = pr.Push.Remaining
		}
	}
	if remaining != 1 {
		t.Fatalf("providers[].push.remaining = %d, want 1 (%+v)", remaining, res)
	}
}
