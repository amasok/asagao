package sync

import (
	"context"
	"testing"

	"github.com/amasok/asagao/internal/domain/outbox"
	"github.com/amasok/asagao/internal/store"
)

// A dependency queued with the local tasks sent together (Issue #296, design-send.md 6.2)
// names the dependency by its "local:" gid: while that task's create is still in the
// outbox (failed, held, or not sent yet), the dependency waits for it instead of going out
// as a 404 and being dropped.
func TestDependencyWaitsForItsDependencysCreate(t *testing.T) {
	_, _, _, st := setupPush(t)
	ctx := context.Background()
	local, err := st.CreateTaskLocal(ctx, store.NewTask{Name: "前提", ProjectGID: "p1"}, now)
	if err != nil {
		t.Fatal(err)
	}
	p := &Pusher{Store: st}
	for _, k := range []outbox.Kind{outbox.KindAddDependency, outbox.KindRemoveDependency} {
		op := outbox.Op{ID: 999, Kind: k, TaskGID: "t1", Payload: map[string]any{"dependency": local}}
		wait, err := p.waitsForCreate(ctx, op)
		if err != nil || !wait {
			t.Errorf("%s on a dependency not created: wait %v, %v", k, wait, err)
		}
		op.Payload = map[string]any{"dependency": "t2"}
		if wait, err := p.waitsForCreate(ctx, op); err != nil || wait {
			t.Errorf("%s on a real task: wait %v, %v", k, wait, err)
		}
	}
}
