package store

import (
	"context"
	"fmt"
	"testing"
	"time"
)

func seedDiscards(t *testing.T, s *Store, notified, n int) {
	t.Helper()
	for range n {
		if _, err := s.db.ExecContext(context.Background(), `INSERT INTO discarded_changes(kind, summary, discarded_at, notified)
			VALUES('add_comment', 'x', ?, ?)`, formatTime(time.Now()), notified); err != nil {
			t.Fatal(err)
		}
	}
}

func discardCount(t *testing.T, s *Store, where string) int {
	t.Helper()
	var n int
	if err := s.db.QueryRow("SELECT count(*) FROM discarded_changes " + where).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func dropOne(t *testing.T, s *Store, gid string) {
	t.Helper()
	ctx := context.Background()
	now := time.Date(2026, 12, 2, 10, 0, 0, 0, time.UTC)
	if _, err := s.AddCommentLocal(ctx, gid, "m", UserRef{GID: "me"}, now); err != nil {
		t.Fatal(err)
	}
	if _, err := s.DiscardDeletedTask(ctx, gid, "deleted", now); err != nil {
		t.Fatal(err)
	}
}

func TestDiscardsCapBoundary(t *testing.T) {
	for _, tc := range []struct{ seeded, want int }{
		{DiscardsKept - 2, DiscardsKept - 1}, // below: nothing goes
		{DiscardsKept - 1, DiscardsKept},     // exactly full after the record
		{DiscardsKept, DiscardsKept},         // 501 rows: the oldest goes
		{DiscardsKept + 1, DiscardsKept},
	} {
		t.Run(fmt.Sprint(tc.seeded), func(t *testing.T) {
			s := newTestStore(t)
			seedDiscards(t, s, 1, tc.seeded)
			dropOne(t, s, "t1")
			if got := discardCount(t, s, ""); got != tc.want {
				t.Fatalf("rows = %d, want %d", got, tc.want)
			}
			var minID int64
			_ = s.db.QueryRow("SELECT min(id) FROM discarded_changes").Scan(&minID)
			if want := int64(tc.seeded + 1 - tc.want + 1); minID != want {
				t.Fatalf("min id = %d, want %d", minID, want)
			}
		})
	}
}

// Many unshown rows: the notified ones older than the newest 500 rows all go, the
// unshown stay even beyond the cap.
func TestDiscardsCapManyUnshown(t *testing.T) {
	s := newTestStore(t)
	seedDiscards(t, s, 1, 50)
	seedDiscards(t, s, 0, DiscardsKept+100)
	dropOne(t, s, "t1")
	if got := discardCount(t, s, "WHERE notified = 1"); got != 0 {
		t.Fatalf("notified rows = %d, want 0", got)
	}
	if got := discardCount(t, s, "WHERE notified = 0"); got != DiscardsKept+101 {
		t.Fatalf("unshown rows = %d, want %d", got, DiscardsKept+101)
	}
	pending, err := s.PendingDiscards(context.Background())
	if err != nil || len(pending) != DiscardsKept+101 {
		t.Fatalf("pending = %d, %v", len(pending), err)
	}
}

// Unshown rows between notified ones: the old notified rows go, the old unshown stay,
// and the newest window is whole.
func TestDiscardsCapInterleaved(t *testing.T) {
	s := newTestStore(t)
	seedDiscards(t, s, 1, 5)
	seedDiscards(t, s, 0, 5)
	seedDiscards(t, s, 1, DiscardsKept-5)
	dropOne(t, s, "t1") // 506 rows; the newest 500 are ids 7..506, id 6 is unshown and stays
	if got := discardCount(t, s, ""); got != DiscardsKept+1 {
		t.Fatalf("total = %d", got)
	}
	if got := discardCount(t, s, "WHERE notified = 1 AND id < 7"); got != 0 {
		t.Fatalf("old notified remain: %d", got)
	}
	if got := discardCount(t, s, "WHERE notified = 0 AND id <= 10"); got != 5 {
		t.Fatalf("unshown dropped: %d", got)
	}
	if got := discardCount(t, s, "WHERE id >= 7"); got != DiscardsKept {
		t.Fatalf("newest window = %d", got)
	}
}

func TestDiscardsCapAfterMarkNotified(t *testing.T) {
	ctx := context.Background()
	s := newTestStore(t)
	seedDiscards(t, s, 0, DiscardsKept+20)
	dropOne(t, s, "t1")
	pending, _ := s.PendingDiscards(ctx)
	if len(pending) != DiscardsKept+21 {
		t.Fatalf("pending = %d", len(pending))
	}
	var ids []int64
	for _, d := range pending {
		ids = append(ids, d.ID)
	}
	if err := s.MarkDiscardsNotified(ctx, ids); err != nil {
		t.Fatal(err)
	}
	if got := discardCount(t, s, ""); got != DiscardsKept+21 {
		t.Fatalf("marking must not delete: %d", got)
	}
	dropOne(t, s, "t2")
	if got := discardCount(t, s, ""); got != DiscardsKept {
		t.Fatalf("rows = %d, want %d", got, DiscardsKept)
	}
	if p, _ := s.PendingDiscards(ctx); len(p) != 1 || p[0].Payload["text"] != "m" {
		t.Fatalf("pending: %+v", p)
	}
	recent, err := s.RecentDiscards(ctx, DiscardsKept+50)
	if err != nil || len(recent) != DiscardsKept {
		t.Fatalf("recent = %d, %v", len(recent), err)
	}
	if recent[0].ID < recent[len(recent)-1].ID {
		t.Fatal("RecentDiscards must be newest first")
	}
}

// One task with many queued changes dropped at once.
func TestDiscardsCapBulkDeleteTask(t *testing.T) {
	ctx := context.Background()
	s := newTestStore(t)
	now := time.Date(2026, 12, 2, 10, 0, 0, 0, time.UTC)
	seedDiscards(t, s, 1, 100)
	const n = DiscardsKept + 50
	for i := range n {
		if _, err := s.AddCommentLocal(ctx, "t1", fmt.Sprint("c", i), UserRef{GID: "me"}, now); err != nil {
			t.Fatal(err)
		}
	}
	got, err := s.DiscardDeletedTask(ctx, "t1", "deleted", now)
	if err != nil || len(got) != n {
		t.Fatalf("dropped %d, %v", len(got), err)
	}
	// all n are unshown, so all stay; the 100 old notified ones are gone
	if c := discardCount(t, s, ""); c != n {
		t.Fatalf("rows = %d, want %d", c, n)
	}
	pending, _ := s.PendingDiscards(ctx)
	if len(pending) != n || pending[0].Payload["text"] != "c0" {
		t.Fatalf("pending = %d", len(pending))
	}
}

// Reset wipes the record, then records the unsent changes again.
func TestDiscardsCapAfterReset(t *testing.T) {
	ctx := context.Background()
	s := newTestStore(t)
	now := time.Date(2026, 12, 2, 10, 0, 0, 0, time.UTC)
	seedDiscards(t, s, 1, DiscardsKept+30)
	seedDiscards(t, s, 0, 3)
	for i := range 4 {
		if _, err := s.AddCommentLocal(ctx, "t1", fmt.Sprint("c", i), UserRef{GID: "me"}, now); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := s.Reset(ctx, true, now); err != nil {
		t.Fatal(err)
	}
	if c := discardCount(t, s, ""); c != 4 {
		t.Fatalf("rows after reset = %d, want 4 (old record gone)", c)
	}
	p, _ := s.PendingDiscards(ctx)
	if len(p) != 4 {
		t.Fatalf("pending = %d", len(p))
	}
}
