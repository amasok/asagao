package store

import (
	"context"
	"database/sql"
	"errors"
	"strconv"
	"testing"

	"github.com/amasok/asagao/internal/audit"
	"github.com/amasok/asagao/internal/readmodel"
)

// Asana's revision (Issue #283, openspec asana-rev design.md 2・3・6 章).

func revs(t *testing.T, s *Store) readmodel.Revs {
	t.Helper()
	r, err := s.Revs(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func asanaRevBy(t *testing.T, s *Store) string {
	t.Helper()
	var v string
	err := s.db.QueryRow("SELECT value FROM desk_meta WHERE key = ?", deskMetaAsanaRevBy).Scan(&v)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		t.Fatal(err)
	}
	return v
}

// This process raising it again and again keeps where it started; another process
// raising it in between starts it again; a broken asana_rev_by is written over.
func TestAsanaRevKeepsWhereThisProcessStarted(t *testing.T) {
	s := newTestStore(t)
	ctx := context.Background()
	base := revs(t, s).Asana
	must(t, s.BumpAsanaRev(ctx))
	must(t, s.BumpAsanaRev(ctx))
	r := revs(t, s)
	if r.Asana != base+2 || !r.AsanaMine || r.AsanaStart != base {
		t.Fatalf("after two raises by this process: %+v (base %d)", r, base)
	}
	must(t, BumpAsanaRevAsForTest(ctx, s, "other"))
	r = revs(t, s)
	if r.Asana != base+3 || r.AsanaMine {
		t.Fatalf("raised by another process: %+v", r)
	}
	if got, want := asanaRevBy(t, s), "other:"+itoa(base+2); got != want {
		t.Fatalf("asana_rev_by = %q, want %q", got, want)
	}
	must(t, s.BumpAsanaRev(ctx))
	r = revs(t, s)
	if r.Asana != base+4 || !r.AsanaMine || r.AsanaStart != base+3 {
		t.Fatalf("this process again after the other: %+v", r)
	}
	for _, broken := range []string{"", "nocolon", ":5", processToken + ":x"} {
		_, err := s.db.Exec(`INSERT INTO desk_meta(key, value) VALUES(?, ?)
			ON CONFLICT(key) DO UPDATE SET value = excluded.value`, deskMetaAsanaRevBy, broken)
		must(t, err)
		if r := revs(t, s); r.AsanaMine {
			t.Errorf("a broken asana_rev_by %q is taken for this process's: %+v", broken, r)
		}
		before := revs(t, s).Asana
		must(t, s.BumpAsanaRev(ctx))
		if r := revs(t, s); !r.AsanaMine || r.AsanaStart != before {
			t.Errorf("after a raise over %q: %+v (before %d)", broken, r, before)
		}
	}
}

func itoa(n int64) string { return strconv.FormatInt(n, 10) }

// A transaction taken back leaves nothing of a raise.
func TestAsanaRevRolledBackWithItsTransaction(t *testing.T) {
	s := newTestStore(t)
	ctx := context.Background()
	must(t, BumpAsanaRevAsForTest(ctx, s, "other"))
	before, by := revs(t, s), asanaRevBy(t, s)
	stop := errors.New("stop")
	err := s.tx(ctx, func(tx *sql.Tx) error {
		if err := bumpAsanaRev(ctx, tx); err != nil {
			return err
		}
		return stop
	})
	if !errors.Is(err, stop) {
		t.Fatal(err)
	}
	if r := revs(t, s); r != before || asanaRevBy(t, s) != by {
		t.Fatalf("a rolled-back raise changed it: %+v / %q, before %+v / %q", r, asanaRevBy(t, s), before, by)
	}
}

// A write queued in the outbox raises it; a sync's or a send's own rewrite (audit.Internal)
// does not; a discard, a retry, keeping the local value and a reset do.
func TestAsanaRevOnOutboxWrites(t *testing.T) {
	s := newTestStore(t)
	ctx := context.Background()
	rev := func() int64 { return revs(t, s).Asana }

	before := rev()
	must(t, s.UpdateTaskLocal(audit.Internal(ctx), "t1", map[string]any{"name": "中の書き直し"}, testNow))
	if rev() != before {
		t.Errorf("an internal rewrite raised it: %d -> %d", before, rev())
	}
	before = rev()
	must(t, s.UpdateTaskLocal(ctx, "t2", map[string]any{"name": "積む"}, testNow))
	if rev() <= before {
		t.Errorf("a queued write did not raise it")
	}
	ops, err := s.PendingOps(ctx)
	must(t, err)
	if len(ops) == 0 {
		t.Fatal("nothing queued")
	}
	id := ops[len(ops)-1].ID
	must(t, s.MarkOpFailed(ctx, id, errors.New("x")))
	before = rev()
	must(t, s.RetryOp(ctx, id))
	if rev() <= before {
		t.Errorf("RetryOp did not raise it")
	}
	must(t, s.MarkOpConflict(ctx, id, map[string]any{"name": "Asana の値"}))
	before = rev()
	must(t, s.ResolveKeepLocal(ctx, id))
	if rev() <= before {
		t.Errorf("ResolveKeepLocal did not raise it")
	}
	before = rev()
	must(t, s.DiscardOp(ctx, id))
	if rev() <= before {
		t.Errorf("DiscardOp did not raise it")
	}
	before = rev()
	if _, err := s.Reset(ctx, true, testNow); err != nil {
		t.Fatal(err)
	}
	if r := revs(t, s); r.Asana <= before || !r.AsanaMine {
		t.Errorf("Reset did not raise it: %+v (before %d)", r, before)
	}
}

// A write that sets a field back to the value it had drops its entry, without saveOp: it
// raises it all the same, unless it is a sync's or a send's own (audit.Internal).
func TestAsanaRevWhenAWriteDropsItsEntry(t *testing.T) {
	s := newTestStore(t)
	ctx := context.Background()
	orig, err := s.GetTask(ctx, "t1")
	must(t, err)
	must(t, s.UpdateTaskLocal(ctx, "t1", map[string]any{"due_on": "2026-12-31"}, testNow))
	before := revs(t, s).Asana
	must(t, s.UpdateTaskLocal(ctx, "t1", map[string]any{"due_on": orig.DueOn}, testNow))
	if ops, _ := s.PendingOps(ctx); len(ops) != 0 {
		t.Fatalf("the entry should be gone: %+v", ops)
	}
	if revs(t, s).Asana <= before {
		t.Errorf("setting the value back dropped the entry without raising it")
	}
	must(t, s.UpdateTaskLocal(ctx, "t1", map[string]any{"due_on": "2026-12-31"}, testNow))
	before = revs(t, s).Asana
	must(t, s.UpdateTaskLocal(audit.Internal(ctx), "t1", map[string]any{"due_on": orig.DueOn}, testNow))
	if got := revs(t, s).Asana; got != before {
		t.Errorf("an internal write that dropped the entry raised it: %d -> %d", before, got)
	}
}

// Discarding an approval goes through discardOpTx: it raises it.
func TestAsanaRevOnDiscardApproval(t *testing.T) {
	s := textFieldStore(t)
	ctx := context.Background()
	must(t, s.UpdateTaskLocal(asQueue(apvA, "update_task"), "t1", map[string]any{"due_on": "2026-12-24"}, testNow))
	sealed(t, s, apvA)
	before := revs(t, s).Asana
	must(t, s.DiscardApproval(ctx, apvA, testNow, false))
	if revs(t, s).Asana <= before {
		t.Errorf("DiscardApproval did not raise it")
	}
}
