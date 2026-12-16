package store

import (
	"context"
	"fmt"
	"slices"
	"testing"
	"time"

	"github.com/amasok/asagao/internal/domain/desk"
)

// Issue #267 attack tests: activity_dropped kept by log, DeskActivityAfter's one state, and
// the TUI's DeskActivity left as it was.

// Recent sends (an hour) stay past the 500; the dropped mark is the newest row really
// dropped, not a kept send's id, and sends older than an hour are dropped like the rest.
func TestAttackActivityDroppedSkipsKeptSends(t *testing.T) {
	ctx := context.Background()
	s := openDeskStore(t)
	a, err := s.DeskCreateTask(ctx, desk.NewTask{Name: "t"}, desk.ByTUI, testNow)
	must(t, err)
	// a send near the start (kept: within the hour of the writes below) and an old one
	recent := putActivity(t, s, deskTime(testNow.Add(10*time.Minute)), desk.ActionSendCommentAuto)
	old := putActivity(t, s, deskTime(testNow.Add(-3*time.Hour)), desk.ActionSendCommentAuto)
	for i := range desk.ActivityKept + 3 {
		_, err := s.DeskUpdateTask(ctx, a, desk.TaskChanges{Name: ptr(fmt.Sprint("n", i))}, desk.ByTUI, testNow.Add(time.Duration(i)*time.Millisecond+20*time.Minute), nil)
		must(t, err)
	}
	var n int
	must(t, s.db.QueryRow("SELECT COUNT(*) FROM desk_activity WHERE id = ?", recent).Scan(&n))
	if n != 1 {
		t.Fatal("a send of the last hour was dropped")
	}
	must(t, s.db.QueryRow("SELECT COUNT(*) FROM desk_activity WHERE id = ?", old).Scan(&n))
	if n != 0 {
		t.Fatal("an old send was kept")
	}
	got, ok := activityDroppedKey(t, s)
	var maxGone int64
	must(t, s.db.QueryRow(`SELECT MIN(id) - 1 FROM desk_activity WHERE action != ?`, string(desk.ActionSendCommentAuto)).Scan(&maxGone))
	if !ok || got != maxGone {
		t.Fatalf("activity_dropped = %d (%v), want %d", got, ok, maxGone)
	}
	// the key and the fallback agree, so that old stores and new ones read the same
	page, err := s.DeskActivityAfter(ctx, 0, 1)
	must(t, err)
	_, err = s.db.Exec("DELETE FROM desk_meta WHERE key = ?", deskMetaActivityDropped)
	must(t, err)
	page2, err := s.DeskActivityAfter(ctx, 0, 1)
	must(t, err)
	if page.Dropped != page2.Dropped {
		t.Fatalf("with the key %d, without %d", page.Dropped, page2.Dropped)
	}
}

// Writes that drop nothing leave activity_dropped alone (no key, then the same value).
func TestAttackActivityDroppedUntouchedWhenNothingDropped(t *testing.T) {
	ctx := context.Background()
	s := openDeskStore(t)
	a, err := s.DeskCreateTask(ctx, desk.NewTask{Name: "t"}, desk.ByTUI, testNow)
	must(t, err)
	for i := range 20 {
		_, err := s.DeskUpdateTask(ctx, a, desk.TaskChanges{Name: ptr(fmt.Sprint("n", i))}, desk.ByTUI, testNow.Add(time.Duration(i+1)*time.Second), nil)
		must(t, err)
	}
	if v, ok := activityDroppedKey(t, s); ok {
		t.Fatalf("activity_dropped = %d with nothing dropped", v)
	}
	page, err := s.DeskActivityAfter(ctx, 0, 5)
	must(t, err)
	if page.Dropped != 0 {
		t.Fatalf("Dropped = %d, want 0 (no row dropped, none lower than the first id)", page.Dropped)
	}
}

// Each write past the 500 raises the mark by exactly the rows it drops: the newest id gone
// is always the newest id kept less 500 (nothing else is gone with no sends).
func TestAttackActivityDroppedFollowsTheEdge(t *testing.T) {
	ctx := context.Background()
	s := openDeskStore(t)
	a, err := s.DeskCreateTask(ctx, desk.NewTask{Name: "t"}, desk.ByTUI, testNow)
	must(t, err)
	var prev int64
	for i := range desk.ActivityKept + 30 {
		_, err := s.DeskUpdateTask(ctx, a, desk.TaskChanges{Name: ptr(fmt.Sprint("n", i))}, desk.ByTUI, testNow.Add(time.Duration(i+1)*time.Second), nil)
		must(t, err)
		var maxID, cnt int64
		must(t, s.db.QueryRow("SELECT MAX(id), COUNT(*) FROM desk_activity").Scan(&maxID, &cnt))
		got, _ := activityDroppedKey(t, s)
		if got < prev {
			t.Fatalf("write %d: activity_dropped fell from %d to %d", i, prev, got)
		}
		prev = got
		if cnt > desk.ActivityKept+1 { // (the row written is counted before the drop? never more than 500)
			t.Fatalf("write %d: %d rows kept", i, cnt)
		}
		if maxID > desk.ActivityKept && got != maxID-desk.ActivityKept {
			t.Fatalf("write %d: newest %d, dropped %d", i, maxID, got)
		}
	}
}

// A write that fails (rolled back) neither adds a row nor moves the mark nor uses a seq a
// reader has seen.
func TestAttackActivityRollbackLeavesNoTrace(t *testing.T) {
	ctx := context.Background()
	s := openDeskStore(t)
	_, err := s.DeskCreateTask(ctx, desk.NewTask{Name: "t"}, desk.ByTUI, testNow)
	must(t, err)
	before, err := s.DeskActivityAfter(ctx, 0, 0)
	must(t, err)
	if _, err := s.DeskUpdateTask(ctx, "desk:nope", desk.TaskChanges{Name: ptr("x")}, desk.ByTUI, testNow.Add(time.Second), nil); err == nil {
		t.Fatal("update of a missing task succeeded")
	}
	after, err := s.DeskActivityAfter(ctx, 0, 0)
	must(t, err)
	if after.MaxID != before.MaxID || len(after.Rows) != len(before.Rows) || after.Dropped != before.Dropped {
		t.Fatalf("before %+v, after a failed write %+v", before, after)
	}
}

// limit 1 with one row, limit larger than the rows, a negative limit (all), an after beyond
// the newest, after the newest: HasMore only when a row really follows.
func TestAttackDeskActivityAfterBounds(t *testing.T) {
	ctx := context.Background()
	s := openDeskStore(t)
	var ids []int64
	for range 3 {
		ids = append(ids, putActivity(t, s, deskTime(testNow), desk.ActionCreateTask))
	}
	for _, tc := range []struct {
		after   int64
		limit   int
		want    []int64
		hasMore bool
	}{
		{0, 1, ids[:1], true},
		{0, 2, ids[:2], true},
		{0, 3, ids, false},
		{0, 4, ids, false},
		{0, 500, ids, false},
		{0, -1, ids, false},
		{ids[2], 1, nil, false},
		{ids[2] + 10, 1, nil, false},
		{-5, 0, ids, false},
		{ids[1], 1, ids[2:], false},
	} {
		page, err := s.DeskActivityAfter(ctx, tc.after, tc.limit)
		must(t, err)
		var got []int64
		for _, r := range page.Rows {
			got = append(got, r.ID)
		}
		if !slices.Equal(got, tc.want) || page.HasMore != tc.hasMore || page.MaxID != ids[2] {
			t.Errorf("after %d limit %d: rows %v has_more %v max %d", tc.after, tc.limit, got, page.HasMore, page.MaxID)
		}
	}
}

// Reading changes nothing: no row, no mark, and the store's rev stays (a reader must not
// look like a writer to the TUI).
func TestAttackDeskActivityAfterReadsOnly(t *testing.T) {
	ctx := context.Background()
	s := openDeskStore(t)
	putActivity(t, s, deskTime(testNow), desk.ActionCreateTask)
	var rev1, rev2 string
	_ = s.db.QueryRow("SELECT COALESCE((SELECT value FROM desk_meta WHERE key = ?), '')", deskMetaRev).Scan(&rev1)
	for range 3 {
		_, err := s.DeskActivityAfter(ctx, 0, 1)
		must(t, err)
	}
	_ = s.db.QueryRow("SELECT COALESCE((SELECT value FROM desk_meta WHERE key = ?), '')", deskMetaRev).Scan(&rev2)
	if rev1 != rev2 {
		t.Fatalf("rev %q -> %q by a read", rev1, rev2)
	}
	if _, ok := activityDroppedKey(t, s); ok {
		t.Fatal("a read wrote activity_dropped")
	}
	// a cancelled context is an error, not an empty page
	cctx, cancel := context.WithCancel(ctx)
	cancel()
	if _, err := s.DeskActivityAfter(cctx, 0, 1); err == nil {
		t.Fatal("a cancelled read returned no error")
	}
}

// The TUI's DeskActivity still reads newest first, limit 0 = 500, after an id, with the
// dropping in log behind it.
func TestAttackDeskActivityTUIUnchanged(t *testing.T) {
	ctx := context.Background()
	s := openDeskStore(t)
	a, err := s.DeskCreateTask(ctx, desk.NewTask{Name: "t"}, desk.ByTUI, testNow)
	must(t, err)
	for i := range desk.ActivityKept + 10 {
		_, err := s.DeskUpdateTask(ctx, a, desk.TaskChanges{Name: ptr(fmt.Sprint("n", i))}, desk.ByTUI, testNow.Add(time.Duration(i+1)*time.Second), nil)
		must(t, err)
	}
	rows, err := s.DeskActivity(ctx, 0, 0)
	must(t, err)
	if len(rows) != desk.ActivityKept {
		t.Fatalf("limit 0: %d rows, want %d", len(rows), desk.ActivityKept)
	}
	for i := 1; i < len(rows); i++ {
		if rows[i].ID >= rows[i-1].ID {
			t.Fatalf("not newest first at %d: %d then %d", i, rows[i-1].ID, rows[i].ID)
		}
	}
	rows, err = s.DeskActivity(ctx, rows[2].ID, 0)
	must(t, err)
	if len(rows) != 2 {
		t.Fatalf("after the third newest: %d rows, want 2", len(rows))
	}
	rows, err = s.DeskActivity(ctx, 0, 3)
	must(t, err)
	if len(rows) != 3 || rows[0].Name == "" && rows[0].Action == "" {
		t.Fatalf("limit 3: %+v", rows)
	}
}
