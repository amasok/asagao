package app_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/amasok/asagao/internal/app"
	"github.com/amasok/asagao/internal/audit"
	"github.com/amasok/asagao/internal/domain/approval"
)

// The leftovers of stage 3 (Issue #246 段 4): the read path writes nothing (an approval
// whose call never ended is seen as sealed, not sealed: MCP's --read-only reads it too),
// and Prepare refuses an approval one of whose entries was dropped.

// List and Show of an approval left unsealed for longer than SealAfter see it as sealed,
// and leave its sealed_at as it was.
func TestApprovalReadPathDoesNotSeal(t *testing.T) {
	e := newApvEnv(t)
	ctx := audit.WithWho(context.Background(), audit.Who{By: "mcp:x", Tool: "update_task"})
	ctx = approval.WithDecision(ctx, approval.Queue(apvID, "mcp:x", "update_task"))
	if err := e.st.UpdateTaskLocal(ctx, "t1", map[string]any{"due_on": "2026-12-24"}, e.now); err != nil {
		t.Fatal(err)
	}
	sealedAt := func() string {
		t.Helper()
		var s string
		if err := e.db().QueryRow("SELECT sealed_at FROM approvals WHERE id = ?", apvID).Scan(&s); err != nil {
			t.Fatal(err)
		}
		return s
	}
	// written now: not stale yet
	reads := &app.Approvals{Store: e.st, Clock: func() time.Time { return time.Now() }}
	items, err := reads.List(context.Background(), false)
	if err != nil || len(items) != 1 || items[0].Sealed {
		t.Fatalf("fresh: items = %+v, %v", items, err)
	}
	// its call never ended: older than SealAfter
	reads.Clock = func() time.Time { return time.Now().Add(approval.SealAfter + time.Minute) }
	items, err = reads.List(context.Background(), true)
	if err != nil || len(items) != 1 || !items[0].Sealed {
		t.Fatalf("stale: items = %+v, %v", items, err)
	}
	d, err := reads.Show(context.Background(), apvID)
	if err != nil || !d.Sealed {
		t.Fatalf("show = %+v, %v", d, err)
	}
	if s := sealedAt(); s != "" {
		t.Fatalf("the read path sealed it: sealed_at = %q", s)
	}
	// the TUI's Prepare (a path that writes) seals it
	e.apv.Clock = reads.Clock
	if _, err := e.apv.Prepare(e.ctx, apvID); err != nil {
		t.Fatal(err)
	}
	if s := sealedAt(); s == "" {
		t.Fatal("Prepare did not seal it")
	}
}

// Prepare refuses an approval one of whose entries is gone (it would only fail when sent):
// approval.ErrIncomplete, and nothing is shown for approving.
func TestApprovalPrepareIncomplete(t *testing.T) {
	e := newApvEnv(t)
	e.queue(func(ctx context.Context) error {
		if err := e.st.UpdateTaskLocal(ctx, "t1", map[string]any{"due_on": "2026-12-24"}, e.now); err != nil {
			return err
		}
		return e.st.UpdateTaskLocal(ctx, "t1", map[string]any{"name": "別の名前"}, e.now)
	})
	if _, err := e.apv.Prepare(e.ctx, apvID); err != nil {
		t.Fatalf("whole: %v", err)
	}
	e.exec("DELETE FROM outbox WHERE id = (SELECT max(id) FROM outbox WHERE approval_id = ?)", apvID)
	sc, err := e.apv.Prepare(e.ctx, apvID)
	if !errors.Is(err, approval.ErrIncomplete) {
		t.Fatalf("prepare = %v", err)
	}
	if len(sc.Entries) != 0 || sc.Fingerprint != "" {
		t.Fatalf("shown: %+v", sc)
	}
}
