package store

import (
	"context"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/amasok/asagao/internal/domain/desk"
)

// Issue #267: the activity after an id, read as one state of the store.

// putActivity adds an activity row as it is (at, action), as log would, without dropping any.
func putActivity(t *testing.T, s *Store, at string, action desk.Action) int64 {
	t.Helper()
	r, err := s.db.Exec(`INSERT INTO desk_activity(at, by, action, target_gid, project_gid, name)
		VALUES(?, 'tui', ?, 'desk:t', 'desk:p', 'n')`, at, string(action))
	must(t, err)
	id, err := r.LastInsertId()
	must(t, err)
	return id
}

func activityDroppedKey(t *testing.T, s *Store) (int64, bool) {
	t.Helper()
	var v string
	if err := s.db.QueryRow("SELECT value FROM desk_meta WHERE key = ?", deskMetaActivityDropped).Scan(&v); err != nil {
		return 0, false
	}
	n, err := strconv.ParseInt(v, 10, 64)
	must(t, err)
	return n, true
}

func TestDeskActivityAfterPages(t *testing.T) {
	ctx := context.Background()
	s := openDeskStore(t)
	page, err := s.DeskActivityAfter(ctx, 0, 10)
	must(t, err)
	if len(page.Rows) != 0 || page.HasMore || page.MaxID != 0 || page.Dropped != 0 {
		t.Fatalf("an empty store: %+v", page)
	}
	var ids []int64
	for range 5 {
		ids = append(ids, putActivity(t, s, deskTime(testNow), desk.ActionCreateTask))
	}
	page, err = s.DeskActivityAfter(ctx, ids[0], 2)
	must(t, err)
	if len(page.Rows) != 2 || page.Rows[0].ID != ids[1] || page.Rows[1].ID != ids[2] || !page.HasMore || page.MaxID != ids[4] {
		t.Fatalf("after %d limit 2: %+v", ids[0], page)
	}
	page, err = s.DeskActivityAfter(ctx, ids[1], 3) // exactly as many as are left
	must(t, err)
	if len(page.Rows) != 3 || page.HasMore {
		t.Fatalf("after %d limit 3: %+v", ids[1], page)
	}
	page, err = s.DeskActivityAfter(ctx, 0, 0) // limit 0: all, not desk.ActivityKept nor none
	must(t, err)
	if len(page.Rows) != 5 || page.HasMore || page.Rows[0].ID != ids[0] {
		t.Fatalf("limit 0: %+v", page)
	}
}

// log remembers the newest id it drops, and never lowers it; a store from before the key
// reads the oldest id kept but the agent's sends, less one.
func TestDeskActivityDropped(t *testing.T) {
	ctx := context.Background()
	s := openDeskStore(t)
	a, err := s.DeskCreateTask(ctx, desk.NewTask{Name: "t"}, desk.ByTUI, testNow)
	must(t, err)
	if _, ok := activityDroppedKey(t, s); ok {
		t.Fatal("activity_dropped set while nothing was dropped")
	}
	for i := range desk.ActivityKept + 5 {
		_, err := s.DeskUpdateTask(ctx, a, desk.TaskChanges{Name: ptr("t" + strings.Repeat("x", i%3+1))}, desk.ByTUI, testNow.Add(time.Duration(i+1)*time.Second), nil)
		must(t, err)
	}
	var minKept int64
	must(t, s.db.QueryRow("SELECT MIN(id) FROM desk_activity").Scan(&minKept))
	got, ok := activityDroppedKey(t, s)
	if !ok || got != minKept-1 {
		t.Fatalf("activity_dropped = %d (%v), the oldest kept %d", got, ok, minKept)
	}
	page, err := s.DeskActivityAfter(ctx, 0, 1)
	must(t, err)
	if page.Dropped != got {
		t.Fatalf("Dropped = %d, want %d", page.Dropped, got)
	}

	// never lowered
	_, err = s.db.Exec("UPDATE desk_meta SET value = '999999' WHERE key = ?", deskMetaActivityDropped)
	must(t, err)
	_, err = s.DeskUpdateTask(ctx, a, desk.TaskChanges{Name: ptr("y")}, desk.ByTUI, testNow.Add(time.Hour), nil)
	must(t, err)
	if got, _ := activityDroppedKey(t, s); got != 999999 {
		t.Fatalf("activity_dropped lowered to %d", got)
	}

	// without the key: the oldest kept less one, an agent's send kept before it aside
	_, err = s.db.Exec("DELETE FROM desk_meta WHERE key = ?", deskMetaActivityDropped)
	must(t, err)
	_, err = s.db.Exec(`INSERT INTO desk_activity(id, at, by, action, target_gid, project_gid, name)
		VALUES(1, ?, 'mcp', ?, 't1', '', '')`, deskTime(testNow), string(desk.ActionSendCommentAuto))
	must(t, err)
	must(t, s.db.QueryRow("SELECT MIN(id) FROM desk_activity WHERE id > 1").Scan(&minKept))
	page, err = s.DeskActivityAfter(ctx, 0, 1)
	must(t, err)
	if page.Dropped != minKept-1 {
		t.Fatalf("Dropped without the key = %d, want %d", page.Dropped, minKept-1)
	}
}
