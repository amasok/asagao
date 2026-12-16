package mcpserver

import (
	"context"
	"errors"
	"testing"

	"github.com/amasok/asagao/internal/store"
)

// On a --pull-only server resolve_outbox's discard and keep_remote, which drop a queued
// change unsent, are refused (recorded as pull_only) and change nothing; retry and
// keep_local only queue again and go on (Issue #272).
func TestPullOnlyResolveOutboxRefusesDrops(t *testing.T) {
	r := newPullOnlyRig(t)
	ctx := context.Background()
	cs := connectAsEn(t, r.s, "claude-code")
	mustCall(t, cs, "update_task", map[string]any{"gid": "t1", "due_on": "2026-12-24"}, nil)
	ops, err := r.st.ListOps(ctx)
	if err != nil || len(ops) != 1 {
		t.Fatalf("ops %v %v", ops, err)
	}
	id := ops[0].ID

	refused := func(action string) {
		t.Helper()
		before := r.outbox(t)
		path := pullOnlyAudit(t, r)
		wantError(t, cs, "resolve_outbox", map[string]any{"id": id, "action": action}, "--pull-only", action)
		pullOnlyReason(t, path, "resolve_outbox")
		if after := r.outbox(t); after != before {
			t.Errorf("%s changed the outbox:\n%s\n%s", action, before, after)
		}
	}

	// a conflict: keep_remote would drop the local change
	if err := r.st.MarkOpConflict(ctx, id, map[string]any{"due_on": "2026-12-01"}); err != nil {
		t.Fatal(err)
	}
	// keep_local and retry put the entry back in the queue, unsent
	requeued := func(action string) {
		t.Helper()
		var out WriteOutput
		mustCall(t, cs, "resolve_outbox", map[string]any{"id": id, "action": action}, &out)
		if out.Sent {
			t.Errorf("%s: sent: %+v", action, out)
		}
		if ops, err := r.st.ListOps(ctx); err != nil || len(ops) != 1 || ops[0].State != store.OpPending {
			t.Fatalf("%s: not queued again: %+v %v", action, ops, err)
		}
	}
	refused("keep_remote")
	requeued("keep_local")

	// a failed entry: discard would drop it
	if err := r.st.MarkOpFailed(ctx, id, errors.New("refused")); err != nil {
		t.Fatal(err)
	}
	refused("discard")
	requeued("retry")

	if w := r.writes(); len(w) != 0 {
		t.Fatalf("reached Asana or GitHub: %v", w)
	}
}

// Without --pull-only discard still drops the entry (the refusal is --pull-only's only).
func TestResolveOutboxDiscardWithoutPullOnly(t *testing.T) {
	r := newPullOnlyRig(t)
	ctx := context.Background()
	r.s.PullOnly = false
	cs := connectAsEn(t, r.s, "claude-code")
	if err := r.st.UpdateTaskLocal(tuiCtx(), "t1", map[string]any{"due_on": "2026-12-20"}, testNow); err != nil {
		t.Fatal(err)
	}
	ops, err := r.st.ListOps(ctx)
	if err != nil || len(ops) != 1 {
		t.Fatalf("ops %v %v", ops, err)
	}
	if err := r.st.MarkOpFailed(ctx, ops[0].ID, errors.New("refused")); err != nil {
		t.Fatal(err)
	}
	mustCall(t, cs, "resolve_outbox", map[string]any{"id": ops[0].ID, "action": "discard"}, nil)
	if ops, _ := r.st.ListOps(ctx); len(ops) != 0 {
		t.Fatalf("not discarded: %v", ops)
	}
}
