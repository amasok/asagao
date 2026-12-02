package store

import (
	"context"
	"testing"
	"time"
)

func TestRecentDiscards(t *testing.T) {
	ctx := context.Background()
	s := newTestStore(t)
	now := time.Date(2026, 11, 13, 10, 0, 0, 0, time.UTC)
	for _, gid := range []string{"t1", "t2", "t3"} {
		if _, err := s.AddCommentLocal(ctx, gid, "メモ "+gid, UserRef{GID: "me"}, now); err != nil {
			t.Fatal(err)
		}
		if _, err := s.DiscardDeletedTask(ctx, gid, "deleted", now); err != nil {
			t.Fatal(err)
		}
	}
	pending, _ := s.PendingDiscards(ctx)
	if err := s.MarkDiscardsNotified(ctx, []int64{pending[0].ID}); err != nil {
		t.Fatal(err)
	}
	got, err := s.RecentDiscards(ctx, 2)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || got[0].Payload["text"] != "メモ t3" || got[1].Payload["text"] != "メモ t2" {
		t.Fatalf("newest first, limited: %+v", got)
	}
	all, _ := s.RecentDiscards(ctx, 10)
	if len(all) != 3 || all[2].Payload["text"] != "メモ t1" {
		t.Fatalf("notified ones are listed too: %+v", all)
	}
}

// Issue #127: the record of dropped changes keeps the newest DiscardsKept rows; older
// ones go when one more is recorded, except those the user was not told about yet.
func TestDiscardsKeptBounded(t *testing.T) {
	ctx := context.Background()
	s := newTestStore(t)
	now := time.Date(2026, 12, 2, 10, 0, 0, 0, time.UTC)
	const unnotified, extra = 3, 10
	insert := func(notified int) {
		t.Helper()
		if _, err := s.db.ExecContext(ctx, `INSERT INTO discarded_changes(kind, summary, discarded_at, notified)
			VALUES('add_comment', '古い', ?, ?)`, formatTime(now), notified); err != nil {
			t.Fatal(err)
		}
	}
	for range unnotified {
		insert(0) // ids 1..3: never shown
	}
	for range DiscardsKept + extra {
		insert(1)
	}
	if _, err := s.AddCommentLocal(ctx, "t1", "新しいメモ", UserRef{GID: "me"}, now); err != nil {
		t.Fatal(err)
	}
	if _, err := s.DiscardDeletedTask(ctx, "t1", "deleted", now); err != nil {
		t.Fatal(err)
	}
	var total, oldestNotified int64
	if err := s.db.QueryRowContext(ctx, "SELECT count(*) FROM discarded_changes").Scan(&total); err != nil {
		t.Fatal(err)
	}
	if want := int64(DiscardsKept + unnotified); total != want {
		t.Fatalf("rows = %d, want %d (newest %d plus the older unshown)", total, want, DiscardsKept)
	}
	if err := s.db.QueryRowContext(ctx, "SELECT min(id) FROM discarded_changes WHERE notified = 1").Scan(&oldestNotified); err != nil {
		t.Fatal(err)
	}
	// rows 1..(3+510+1); the newest 500 start at 15, so 4..14 went
	if want := int64(unnotified + extra + 2); oldestNotified != want {
		t.Fatalf("oldest notified id = %d, want %d (oldest ones go first)", oldestNotified, want)
	}
	pending, err := s.PendingDiscards(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(pending) != unnotified+1 || pending[0].ID != 1 || pending[unnotified].Payload["text"] != "新しいメモ" {
		t.Fatalf("unshown ones stay: %+v", pending)
	}
}
