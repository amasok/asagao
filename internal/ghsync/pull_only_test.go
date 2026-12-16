package ghsync

import (
	"context"
	"testing"
	"time"

	"github.com/amasok/asagao/internal/readmodel"
)

// A sync that only pulls (Issue #272) sends none of GitHub's queued changes, before or
// after the fetch: they stay queued and push.remaining says how many. The fetch still runs.
func TestSyncPullOnlySendsNothing(t *testing.T) {
	e := newPushEnv(t, 2)
	e.queue(t, "PVT_1", item0, "o_done", "U_me")
	e.queue(t, "PVT_1", itemN(1), "o_done", "U_me")
	e.now = e.now.Add(time.Minute)
	res, err := e.p.Sync(context.Background(), readmodel.SyncOptions{Interactive: true, PullOnly: true})
	if err != nil {
		t.Fatalf("sync: %v", err)
	}
	got := res.Providers[0]
	e.f.mu.Lock()
	sets := len(e.f.sets)
	e.f.mu.Unlock()
	if sets != 0 || e.fakeStatus("PVT_1", item0) == "o_done" {
		t.Fatalf("a pull-only sync sent %d set(s) to GitHub", sets)
	}
	if got.Push == nil || got.Push.Remaining != 2 || got.Push.Sent != 0 {
		t.Fatalf("push = %+v, want remaining 2", got.Push)
	}
	if n := len(e.ops(t)); n != 2 {
		t.Fatalf("outbox has %d entries, want the 2 queued", n)
	}
	if got.Skipped != "" || got.Error != "" {
		t.Fatalf("the fetch should still run: %+v", got)
	}
	// Without PullOnly the same sync sends them.
	res2 := syncAt(t, e.p, &e.now, e.now.Add(2*time.Minute), true)
	if res2.Push == nil || res2.Push.Sent != 2 {
		t.Fatalf("the next sync should send them: %+v", res2.Push)
	}
}
