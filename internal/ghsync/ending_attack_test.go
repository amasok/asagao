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
// Issue #368), the gate lets nothing reach GitHub after.
func TestAttackSyncGateShutAtAnyTime(t *testing.T) {
	early, late := 0, 0
	for i := range 12 {
		e := newPushEnv(t, 2)
		e.queue(t, "PVT_1", item0, "o_done", "U_me")
		var mu gosync.Mutex
		open, shut, at := 0, false, 0
		begin := func() (func(), bool) {
			mu.Lock()
			defer mu.Unlock()
			if shut {
				return nil, false
			}
			open++
			return func() {
				mu.Lock()
				defer mu.Unlock()
				open--
			}, true
		}
		decided := make(chan struct{})
		go func() {
			defer close(decided)
			time.Sleep(time.Duration(i) * 300 * time.Microsecond)
			for {
				mu.Lock()
				if open == 0 {
					shut, at = true, len(e.f.sets)
					mu.Unlock()
					return
				}
				mu.Unlock()
				time.Sleep(20 * time.Microsecond)
			}
		}()
		_, err := e.p.Sync(context.Background(), readmodel.SyncOptions{Interactive: true, BeginSend: begin})
		<-decided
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
}
