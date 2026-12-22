package sync

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/amasok/asagao/internal/domain/outbox"
	"github.com/amasok/asagao/internal/store"
)

// An unsent change given another value (Issue #326) is checked against Asana before it is
// sent like any other.
func TestPushReplaced(t *testing.T) {
	ctx := context.Background()
	puts := func(ws *writeServer) (n int) {
		for _, c := range ws.calls {
			if strings.HasPrefix(c, "PUT") {
				n++
			}
		}
		return n
	}
	only := func(t *testing.T, st *store.Store) outbox.Op {
		t.Helper()
		ops, err := st.ListOps(ctx)
		if err != nil || len(ops) != 1 {
			t.Fatalf("entries = %+v, %v", ops, err)
		}
		return ops[0]
	}
	conflicted := func(t *testing.T) (*writeServer, *Syncer, *store.Store) {
		ws, _, s, st := setupPush(t)
		_ = st.UpdateTaskLocal(ctx, "t1", map[string]any{"due_on": "2026-12-24"}, now)
		ws.tasks["t1"].DueOn = "2026-12-25"
		if res, err := s.Push(ctx); err != nil || res.Conflicts != 1 {
			t.Fatalf("push = %+v, %v", res, err)
		}
		if changed, err := st.ReplaceOp(ctx, only(t, st), map[string]any{"due_on": "2026-12-26"}); changed || err != nil {
			t.Fatal(changed, err)
		}
		return ws, s, st
	}
	t.Run("a conflict", func(t *testing.T) {
		ws, s, _ := conflicted(t)
		if res, err := s.Push(ctx); err != nil || res.Sent != 1 || ws.tasks["t1"].DueOn != "2026-12-26" || puts(ws) != 1 {
			t.Fatalf("push = %+v, %v, due %s, %v", res, err, ws.tasks["t1"].DueOn, ws.calls)
		}
	})
	t.Run("Asana changes again", func(t *testing.T) {
		ws, s, st := conflicted(t)
		ws.tasks["t1"].DueOn = "2026-12-28"
		if res, err := s.Push(ctx); err != nil || res.Conflicts != 1 || ws.tasks["t1"].DueOn != "2026-12-28" || puts(ws) != 0 {
			t.Fatalf("push = %+v, %v, %v", res, err, ws.calls)
		}
		if op := only(t, st); op.State != outbox.StateConflict || op.Conflict["due_on"] != "2026-12-28" {
			t.Errorf("op = %+v", op)
		}
	})
	t.Run("a failure", func(t *testing.T) {
		ws, _, s, st := setupPush(t)
		_ = st.UpdateTaskLocal(ctx, "t1", map[string]any{"due_on": "2026-12-24"}, now)
		if err := st.MarkOpFailed(ctx, only(t, st).ID, errors.New("403")); err != nil {
			t.Fatal(err)
		}
		ws.tasks["t1"].DueOn = "2026-12-28"
		if changed, err := st.ReplaceOp(ctx, only(t, st), map[string]any{"due_on": "2026-12-26"}); changed || err != nil {
			t.Fatal(changed, err)
		}
		if res, err := s.Push(ctx); err != nil || res.Conflicts != 1 || puts(ws) != 0 || ws.tasks["t1"].DueOn != "2026-12-28" {
			t.Fatalf("push = %+v, %v, %v", res, err, ws.calls)
		}
	})
}
