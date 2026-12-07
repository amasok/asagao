package store

import (
	"context"
	"errors"
	"testing"

	"github.com/amasok/asagao/internal/audit"
)

// queueDue queues one update of t1's due date as the TUI, and returns its entry.
func queueDue(t *testing.T, s *Store) Op {
	t.Helper()
	must(t, s.UpdateTaskLocal(asTUI(context.Background()), "t1", map[string]any{"due_on": "2026-11-25"}, testNow))
	ops, err := s.ListOps(context.Background())
	if err != nil || len(ops) != 1 {
		t.Fatalf("ops = %v, %v", ops, err)
	}
	return ops[0]
}

func reasonCode(l map[string]any) any {
	r, _ := l["reason"].(map[string]any)
	return r["code"]
}

// The user's discard is one discarded line (user_discarded) by the user's entry point:
// no queued line that cancels it (that is a local write's superseded).
func TestAuditUserDiscardIsOneLine(t *testing.T) {
	s, lines := auditStore(t)
	op := queueDue(t, s)
	ctx := audit.WithWho(context.Background(), audit.Who{By: "mcp:claude-code", Tool: "resolve_outbox"})
	must(t, s.DiscardOp(ctx, op.ID))
	ls := lines()
	if len(ls) != 2 {
		t.Fatalf("lines = %v", ls)
	}
	l := ls[1]
	if l["event"] != "result" || l["result"] != "discarded" || reasonCode(l) != "user_discarded" ||
		l["by"] != "mcp:claude-code" || l["tool"] != "resolve_outbox" || l["op"] != float64(op.ID) || l["cancels"] != nil {
		t.Fatalf("line = %v", l)
	}
}

// retry puts the entry back with its attempts from zero: a queued line of the whole entry.
func TestAuditRetryIsQueued(t *testing.T) {
	s, lines := auditStore(t)
	op := queueDue(t, s)
	ctx := context.Background()
	must(t, s.CountAttempt(ctx, op.ID, testNow))
	must(t, s.MarkOpFailed(ctx, op.ID, errors.New("boom")))
	must(t, s.RetryOp(audit.WithWho(ctx, audit.Who{By: "cli", Tool: "outbox resolve"}), op.ID))
	ls := lines()
	if len(ls) != 2 {
		t.Fatalf("lines = %v", ls)
	}
	l := ls[1]
	if l["event"] != "queued" || l["by"] != "cli" || l["tool"] != "outbox resolve" || l["op"] != float64(op.ID) {
		t.Fatalf("line = %v", l)
	}
	if c := change(t, l, "due_on"); c["before"] != "2026-11-20" || c["after"] != "2026-11-25" {
		t.Fatalf("due_on = %v", c)
	}
}

// keep_local takes Asana's values as the base: the queued line goes from them to the
// entry's (saveOp's own comparison would show nothing).
func TestAuditKeepLocalIsQueuedOverAsanasValue(t *testing.T) {
	s, lines := auditStore(t)
	op := queueDue(t, s)
	ctx := context.Background()
	must(t, s.MarkOpConflict(ctx, op.ID, map[string]any{"due_on": "2026-12-01"}))
	must(t, s.ResolveKeepLocal(asTUI(ctx), op.ID))
	ls := lines()
	if len(ls) != 2 {
		t.Fatalf("lines = %v", ls)
	}
	l := ls[1]
	if l["event"] != "queued" || l["by"] != "tui" || l["op"] != float64(op.ID) {
		t.Fatalf("line = %v", l)
	}
	if c := change(t, l, "due_on"); c["before"] != "2026-12-01" || c["after"] != "2026-11-25" {
		t.Fatalf("due_on = %v", c)
	}
}

// A reset that deletes unsent entries writes a discarded line (reset) for each.
func TestAuditResetDiscardsEachUnsent(t *testing.T) {
	s, lines := auditStore(t)
	op := queueDue(t, s)
	if _, err := s.ResetUpTo(audit.WithWho(context.Background(), audit.Who{By: "cli", Tool: "reset"}), AnyUnsent, testNow); err != nil {
		t.Fatal(err)
	}
	ls := lines()
	if len(ls) != 2 {
		t.Fatalf("lines = %v", ls)
	}
	l := ls[1]
	if l["result"] != "discarded" || reasonCode(l) != "reset" || l["op"] != float64(op.ID) || l["by"] != "cli" {
		t.Fatalf("line = %v", l)
	}
}

// ResultRecord is the entry's line: what it changes from base to payload, its attempts,
// no tool of its own (the push says push).
func TestResultRecordOfAnEntry(t *testing.T) {
	s, _ := auditStore(t)
	op := queueDue(t, s)
	op.Attempts = 3
	r := s.ResultRecord(asTUI(context.Background()), op)
	if r.Event != audit.EventResult || r.Op != op.ID || r.Attempts != 3 || r.Tool != "" || r.Place != "asana" ||
		r.Target == nil || r.Target.GID != "t1" || r.QueuedAt.IsZero() {
		t.Fatalf("record = %+v", r)
	}
	if len(r.Changes) != 1 || r.Changes[0].Name != "due_on" || r.Changes[0].Before != "2026-11-20" || r.Changes[0].After != "2026-11-25" {
		t.Fatalf("changes = %+v", r.Changes)
	}
}
