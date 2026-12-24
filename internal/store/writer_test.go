package store

import (
	"context"
	"errors"
	"testing"

	"github.com/amasok/asagao/internal/audit"
	"github.com/amasok/asagao/internal/domain/approval"
)

// asInAsagao makes the store refuse a write without a writer as asagao itself does, not
// let it through as in the other tests (never in a parallel test: unnamedWrites is the
// package's).
func asInAsagao(t *testing.T) {
	t.Helper()
	unnamedWrites = false
	t.Cleanup(func() { unnamedWrites = true })
}

// A write that names no writer is refused, not sent without anyone's approval (Issue
// #385): queueing, changing and dropping entries, and throwing all of them away.
func TestWriteWithoutWriterIsRefused(t *testing.T) {
	ctx := context.Background()
	s := approvalStore(t)
	must(t, s.UpdateTaskLocal(asTUI(ctx), "t1", map[string]any{"name": "人の変更"}, testNow))
	before := allOps(t, s)
	id := before[0].ID
	asInAsagao(t)

	for name, ctx := range map[string]context.Context{
		"no writer":                   ctx,
		"empty writer":                audit.WithWho(ctx, audit.Who{Tool: "update_task"}),
		"a decision without a writer": approval.WithDecision(ctx, approval.Decision{}),
	} {
		for what, write := range map[string]func() error{
			"a new entry": func() error { _, err := s.AddCommentLocal(ctx, "t1", "x", UserRef{}, testNow); return err },
			"a fold":      func() error { return s.UpdateTaskLocal(ctx, "t1", map[string]any{"name": "x"}, testNow) },
			"a discard":   func() error { return s.DiscardOp(ctx, id) },
			"a reset":     func() error { _, err := s.Reset(ctx, true, testNow); return err },
			"GitHub's":    func() error { return s.ResetGitHub(ctx) },
		} {
			if err := write(); !errors.Is(err, approval.ErrNoWriter) {
				t.Errorf("%s, %s: %v", name, what, err)
			}
		}
	}
	if after := allOps(t, s); len(after) != 1 || after[0].ID != id || after[0].Payload["name"] != "人の変更" {
		t.Fatalf("a refused write changed the outbox: %+v", after)
	}

	// the named ones go on: the push's own, the approvals' own, the user's
	for name, ctx := range map[string]context.Context{
		"push": audit.Internal(ctx), "approvals": approval.Managing(ctx), "tui": asTUI(ctx),
	} {
		if err := s.UpdateTaskLocal(ctx, "t1", map[string]any{"notes": name}, testNow); err != nil {
			t.Errorf("%s: %v", name, err)
		}
	}
}

// Only the TUI's writer needs no decision: a name that only looks like it, or that no
// entry point has, does not write as the user.
func TestUnknownWriterNeedsDecision(t *testing.T) {
	s := approvalStore(t)
	for _, by := range []string{"tui ", "TUI", "tuix", "tui:x", "me", "system", "web2", "mcpx"} {
		ctx := audit.WithWho(context.Background(), audit.Who{By: by})
		if err := s.UpdateTaskLocal(ctx, "t1", map[string]any{"name": "x"}, testNow); !errors.Is(err, approval.ErrUndecided) {
			t.Errorf("%q: %v", by, err)
		}
	}
	if ops := allOps(t, s); len(ops) != 0 {
		t.Fatalf("ops = %+v", ops)
	}
}
