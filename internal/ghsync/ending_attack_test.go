package ghsync

import (
	"context"
	"errors"
	gosync "sync"
	"testing"
	"time"

	"github.com/amasok/asagao/internal/readmodel"
)

// Shut at any moment of a sync (only while nothing is being sent, as the TUI decides,
// Issue #368), the gate lets nothing reach GitHub after. The moments are those when it asks
// to send or has sent, and its looks at the clock while it sends nothing: the gate is shut
// at the first of them, then at the second, and so on.
func TestAttackSyncGateShutAtAnyTime(t *testing.T) {
	early, late := 0, 0
	for i := 1; ; i++ {
		e := newPushEnv(t, 2)
		e.queue(t, "PVT_1", item0, "o_done", "U_me")
		var mu gosync.Mutex
		moments, open, shut, at := 0, 0, false, 0
		moment := func() { // (with mu held)
			if open > 0 || shut {
				return
			}
			if moments++; moments == i {
				shut, at = true, e.setCount()
			}
		}
		now := e.p.cfg.Now
		e.p.cfg.Now = func() time.Time {
			mu.Lock()
			defer mu.Unlock()
			moment()
			return now()
		}
		begin := func() (func(), bool) {
			mu.Lock()
			defer mu.Unlock()
			moment()
			if shut {
				return nil, false
			}
			open++
			return func() {
				mu.Lock()
				defer mu.Unlock()
				open--
				moment()
			}, true
		}
		_, err := e.p.Sync(context.Background(), readmodel.SyncOptions{Interactive: true, BeginSend: begin})
		if !shut { // (the sync has fewer moments)
			if err != nil || e.setCount() != 1 {
				t.Errorf("never shut: %d sent, %v", e.setCount(), err)
			}
			break
		}
		if len(e.f.sets) != at || open != 0 {
			t.Fatalf("%d: %d sent when shut, %d after (open %d, %v)", i, at, len(e.f.sets), open, err)
		}
		if at == 0 {
			early++
			if ops := e.ops(t); errors.Is(err, readmodel.ErrEnding) && (len(ops) != 1 || ops[0].Verify) {
				t.Fatalf("%d: nothing sent, the outbox is %+v", i, ops)
			}
		} else {
			late++
		}
	}
	t.Logf("shut before the send %d times, after %d", early, late)
	if early == 0 || late == 0 {
		t.Error("not shut both before and after the send")
	}
}
