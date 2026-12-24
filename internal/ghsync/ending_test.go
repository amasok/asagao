package ghsync

import (
	"context"
	"errors"
	"testing"

	"github.com/amasok/asagao/internal/domain/outbox"
	"github.com/amasok/asagao/internal/readmodel"
)

// Once asagao is ending (SyncOptions.BeginSend, Issue #368), a sync sends GitHub nothing:
// neither before what it fetches nor after it, and what waits stays in the outbox.
func TestSyncStopsSendingWhenEnding(t *testing.T) {
	for at := 1; at <= 2; at++ {
		e := newPushEnv(t, 2)
		if at == 1 {
			e.queue(t, "PVT_1", item0, "o_done", "U_me")
		}
		asked, open := 0, 0
		_, err := e.p.Sync(context.Background(), readmodel.SyncOptions{Interactive: true, BeginSend: func() (func(), bool) {
			if asked++; asked >= at {
				return nil, false
			}
			open++
			return func() {
				open--
				e.queue(t, "PVT_1", item0, "o_done", "U_me") // (made meanwhile: the second send's)
			}, true
		}})
		if !errors.Is(err, readmodel.ErrEnding) {
			t.Errorf("%d: %v", at, err)
		}
		if len(e.f.sets) != 0 || asked != at || open != 0 {
			t.Errorf("%d: sets %v, asked %d, %d sendings not ended", at, e.f.sets, asked, open)
		}
		if ops := e.ops(t); len(ops) != 1 || ops[0].State != outbox.StatePending || ops[0].Verify {
			t.Errorf("%d: waiting %+v", at, ops)
		}
	}
}
