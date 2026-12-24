package store

import (
	"context"
	"database/sql"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/amasok/asagao/internal/asana/model"
	"github.com/amasok/asagao/internal/readmodel"
)

// Issue #279 段 2a: the record of the changes the sync's pull finds to my Asana tasks
// (design-asana.md 2・3 章, 10 章).

var (
	chSince = time.Date(2026, 12, 16, 0, 0, 0, 0, time.UTC)
	chOld   = chSince.Add(-time.Hour)
	chNew   = chSince.Add(time.Hour)
)

// changesStore is a store of account me synced before (last_sync set), with my task t1
// (due 2026-12-20, in p1/s1, tag g1) and another's t2.
func changesStore(t *testing.T) *Store {
	t.Helper()
	ctx := context.Background()
	s := openNew(t, filepath.Join(t.TempDir(), "store.db"))
	must(t, s.SetMeGID(ctx, "me"))
	must(t, s.SetLastSyncAt(ctx, chSince, nil))
	must(t, s.UpsertTasks(ctx, []model.Task{myTask(), othersTask()}))
	return s
}

func myTask() model.Task {
	return model.Task{GID: "t1", Name: "Mine", Assignee: &model.Ref{GID: "me"}, DueOn: "2026-12-20",
		ModifiedAt: chOld, Memberships: []model.Membership{{Project: &model.Ref{GID: "p1"}, Section: &model.Ref{GID: "s1"}}},
		Tags: []model.Ref{{GID: "g1", Name: "tag"}}}
}

func othersTask() model.Task {
	return model.Task{GID: "t2", Name: "Theirs", Assignee: &model.Ref{GID: "u2"}, ModifiedAt: chOld,
		Memberships: []model.Membership{{Project: &model.Ref{GID: "p1"}, Section: &model.Ref{GID: "s1"}}}}
}

func pullMine(t *testing.T, s *Store, tasks ...model.Task) {
	t.Helper()
	must(t, s.UpsertPulledTasks(context.Background(), tasks, "me", chSince))
}

func changes(t *testing.T, s *Store) []readmodel.AsanaChange {
	t.Helper()
	page, err := s.AsanaChangesAfter(context.Background(), 0, 0)
	must(t, err)
	return page.Rows
}

func TestPulledDueChangeIsRecordedOnce(t *testing.T) {
	s := changesStore(t)
	t1 := myTask()
	t1.DueOn, t1.ModifiedAt = "2026-12-24", chNew
	pullMine(t, s, t1)
	pullMine(t, s, t1) // the same again: no more
	got := changes(t, s)
	if len(got) != 1 {
		t.Fatalf("rows = %+v", got)
	}
	c := got[0]
	if c.Op != readmodel.AsanaChangeTaskChanged || c.TaskGID != "t1" || !slices.Equal(c.Changed, []string{"due"}) ||
		!slices.Equal(c.ProjectGIDs, []string{"p1"}) || c.ModifiedAt != "2026-12-16T01:00:00Z" || c.At == "" {
		t.Errorf("row = %+v", c)
	}
}

func TestPulledNotRecorded(t *testing.T) {
	s := changesStore(t)
	ctx := context.Background()
	// another's task
	t2 := othersTask()
	t2.Name, t2.ModifiedAt = "Renamed", chNew
	pullMine(t, s, t2)
	// my unsent local change only: the pull brings the same version
	must(t, s.UpdateTaskLocal(ctx, "t1", map[string]any{"name": "Local"}, chNew))
	pullMine(t, s, myTask())
	// Asana changed the field the unsent change wins over
	t1 := myTask()
	t1.Name = "Server"
	pullMine(t, s, t1)
	if got := changes(t, s); len(got) != 0 {
		t.Fatalf("rows = %+v", got)
	}
	// UpsertTasks (a send's read back, a search, OpenProject ...) records nothing
	t1.DueOn = "2027-01-01"
	must(t, s.UpsertTasks(ctx, []model.Task{t1}))
	// nor the first sync (no since)
	t1.DueOn = "2027-01-02"
	must(t, s.UpsertPulledTasks(ctx, []model.Task{t1}, "me", time.Time{}))
	if got := changes(t, s); len(got) != 0 {
		t.Fatalf("rows = %+v", got)
	}
}

func TestPulledUnassignMoveAndTags(t *testing.T) {
	s := changesStore(t)
	// moved to another section, tags changed: modified_at does not move
	t1 := myTask()
	t1.Memberships = []model.Membership{{Project: &model.Ref{GID: "p1"}, Section: &model.Ref{GID: "s2"}}}
	pullMine(t, s, t1)
	t1.Tags = []model.Ref{{GID: "g2", Name: "other"}}
	pullMine(t, s, t1)
	// assigned to someone else: before was me
	t1.Assignee = &model.Ref{GID: "u2"}
	pullMine(t, s, t1)
	got := changes(t, s)
	want := [][]string{{"projects"}, {"tags"}, {"assignee"}}
	if len(got) != len(want) {
		t.Fatalf("rows = %+v", got)
	}
	for i, w := range want {
		if !slices.Equal(got[i].Changed, w) {
			t.Errorf("row %d changed = %v, want %v", i, got[i].Changed, w)
		}
	}
	// no longer mine: its changes are not recorded
	t1.Name = "After"
	pullMine(t, s, t1)
	if n := len(changes(t, s)); n != 3 {
		t.Errorf("rows = %d after a change of another's task", n)
	}
}

func TestPulledCommentEchoIsNotRecorded(t *testing.T) {
	s := changesStore(t)
	ctx := context.Background()
	gid, err := s.AddCommentLocal(ctx, "t1", "hi", UserRef{GID: "me", Name: "Me"}, chNew)
	must(t, err)
	add := opsOfKind(t, s, OpAddComment)[0]
	if ok, err := s.BeginSend(ctx, add.ID, chNew); err != nil || !ok {
		t.Fatal(ok, err)
	}
	must(t, s.CompleteComment(ctx, add.ID, gid, "t1", model.Story{GID: "c1", Type: "comment", Text: "hi",
		CreatedBy: &model.Ref{GID: "me"}, CreatedAt: chNew}))
	t1 := myTask()
	t1.ModifiedAt = chNew // my comment moved modified_at only
	pullMine(t, s, t1)
	if got := changes(t, s); len(got) != 0 {
		t.Fatalf("my comment's echo recorded: %+v", got)
	}
	// after that pull, another's comment is recorded
	t1.ModifiedAt = chNew.Add(time.Minute)
	pullMine(t, s, t1)
	if got := changes(t, s); len(got) != 1 || !slices.Equal(got[0].Changed, []string{"other"}) {
		t.Fatalf("rows = %+v", got)
	}
}

func TestPulledTaskAdded(t *testing.T) {
	s := changesStore(t)
	old := model.Task{GID: "t3", Name: "Old", Assignee: &model.Ref{GID: "me"}, ModifiedAt: chOld}
	fresh := model.Task{GID: "t4", Name: "New", Assignee: &model.Ref{GID: "me"}, ModifiedAt: chNew,
		Memberships: []model.Membership{{Project: &model.Ref{GID: "p9"}}}}
	theirs := model.Task{GID: "t5", Name: "Theirs", Assignee: &model.Ref{GID: "u2"}, ModifiedAt: chNew}
	pullMine(t, s, old, fresh, theirs)
	got := changes(t, s)
	if len(got) != 1 || got[0].Op != readmodel.AsanaChangeTaskAdded || got[0].TaskGID != "t4" ||
		!slices.Equal(got[0].ProjectGIDs, []string{"p9"}) || len(got[0].Changed) != 0 {
		t.Fatalf("rows = %+v", got)
	}
}

func TestPulledRollbackLeavesNoRow(t *testing.T) {
	s := changesStore(t)
	defer SetTaskWriteSlicesForTest(time.Hour, 0)()
	_, err := s.db.Exec(`CREATE TEMP TRIGGER refuse_bad BEFORE INSERT ON tasks WHEN NEW.gid = 'bad'
		BEGIN SELECT RAISE(ABORT, 'refused'); END`)
	must(t, err)
	t1 := myTask()
	t1.DueOn = "2027-01-01"
	err = s.UpsertPulledTasks(context.Background(), []model.Task{t1, {GID: "bad", Name: "x"}}, "me", chSince)
	if err == nil {
		t.Fatal("the pull did not fail")
	}
	if got := changes(t, s); len(got) != 0 {
		t.Fatalf("rows of a rolled back pull: %+v", got)
	}
}

func TestDeleteGoneTasksRecordsMine(t *testing.T) {
	s := changesStore(t)
	if _, err := s.DeleteGoneTasks(context.Background(), []string{"t1", "t2"}); err != nil {
		t.Fatal(err)
	}
	got := changes(t, s)
	if len(got) != 1 || got[0].Op != readmodel.AsanaChangeTaskRemoved || got[0].TaskGID != "t1" ||
		!slices.Equal(got[0].ProjectGIDs, []string{"p1"}) {
		t.Fatalf("rows = %+v", got)
	}
}

func TestWriteDroppedRecorded(t *testing.T) {
	s := changesStore(t)
	ctx := context.Background()
	must(t, s.UpdateTaskLocal(ctx, "t1", map[string]any{"resource_subtype": "milestone", "name": "N"}, chNew))
	ops, err := s.ListOps(ctx)
	must(t, err)
	beginSend(t, s, ops[0].ID)
	_, d, err := s.WithdrawMilestone(ctx, ops[0].ID, "r", chNew)
	must(t, err)
	got := changes(t, s)
	if len(got) != 1 || got[0].Op != readmodel.AsanaChangeWriteDropped || got[0].TaskGID != "t1" ||
		got[0].DiscardID != d.ID || d.ID == 0 || got[0].WriteKind != string(OpUpdateTask) {
		t.Fatalf("rows = %+v (discard %+v)", got, d)
	}
	// a reset's discards are not recorded, and the rows stay
	if _, err := s.Reset(ctx, true, chNew); err != nil {
		t.Fatal(err)
	}
	if got := changes(t, s); len(got) != 1 {
		t.Fatalf("rows after a reset = %+v", got)
	}
}

func TestAsanaChangesKeptAndGap(t *testing.T) {
	s := changesStore(t)
	ctx := context.Background()
	err := s.tx(ctx, func(tx *sql.Tx) error {
		for range AsanaChangesKept + 1 {
			if err := noteAsanaChange(ctx, tx, readmodel.AsanaChange{At: "x", Op: readmodel.AsanaChangeTaskChanged, TaskGID: "t1"}); err != nil {
				return err
			}
		}
		return nil
	})
	must(t, err)
	page, err := s.AsanaChangesAfter(ctx, 0, 0)
	must(t, err)
	if len(page.Rows) != AsanaChangesKept || page.MaxID != AsanaChangesKept+1 || page.Dropped != 1 || page.Rows[0].ID != 2 {
		t.Fatalf("rows %d, max %d, dropped %d", len(page.Rows), page.MaxID, page.Dropped)
	}
	page, err = s.AsanaChangesAfter(ctx, 1000, 500)
	must(t, err)
	if len(page.Rows) != 1 || page.HasMore {
		t.Fatalf("after 1000: %+v", page)
	}
	// a reset keeps the rows and their seq
	if _, err := s.Reset(ctx, true, chNew); err != nil {
		t.Fatal(err)
	}
	page, err = s.AsanaChangesAfter(ctx, 0, 1)
	must(t, err)
	if page.MaxID != AsanaChangesKept+1 || page.Dropped != 1 || !page.HasMore {
		t.Fatalf("after a reset: %+v", page)
	}
}

func TestAnotherAccountEmptiesTheRecord(t *testing.T) {
	s := changesStore(t)
	ctx := context.Background()
	t1 := myTask()
	t1.DueOn = "2027-01-01"
	pullMine(t, s, t1)
	must(t, s.SetMeGID(ctx, "me")) // the same account: kept
	if n := len(changes(t, s)); n != 1 {
		t.Fatalf("rows = %d", n)
	}
	// a reset (sync_state goes) then a sync as someone else
	if _, err := s.Reset(ctx, true, chNew); err != nil {
		t.Fatal(err)
	}
	must(t, s.SetMeGID(ctx, "u9"))
	page, err := s.AsanaChangesAfter(ctx, 0, 0)
	must(t, err)
	if len(page.Rows) != 0 || page.MaxID != 1 || page.Dropped != 1 {
		t.Fatalf("after another account: %+v", page)
	}
}

func TestCompleteOpMarksSent(t *testing.T) {
	s := changesStore(t)
	ctx := context.Background()
	must(t, s.UpdateTaskLocal(ctx, "t1", map[string]any{"name": "N"}, chNew))
	ops, err := s.ListOps(ctx)
	must(t, err)
	must(t, s.CompleteOp(ctx, ops[0].ID))
	var sent string
	must(t, s.db.QueryRow("SELECT local_sent_at FROM tasks WHERE gid = 't1'").Scan(&sent))
	if sent == "" {
		t.Fatal("local_sent_at not written")
	}
}

// A time entry (or an attachment) sent moves the task's modified_at only: not recorded.
func TestPulledTimeEntryEchoIsNotRecorded(t *testing.T) {
	s := changesStore(t)
	ctx := context.Background()
	gid, err := s.AddTimeEntryLocal(ctx, "t1", 45, "2026-12-16", me, chNew)
	must(t, err)
	add := opsOfKind(t, s, OpAddTimeEntry)[0]
	if ok, err := s.BeginSend(ctx, add.ID, chNew); err != nil || !ok {
		t.Fatal(ok, err)
	}
	must(t, s.CompleteTimeEntry(ctx, add.ID, gid, "t1", model.TimeEntry{GID: "e9", DurationMinutes: 45, EnteredOn: "2026-12-16"}))
	t1 := myTask()
	t1.ModifiedAt = chNew
	pullMine(t, s, t1)
	if got := changes(t, s); len(got) != 0 {
		t.Fatalf("the time entry's echo recorded: %+v", got)
	}
}

// A store migrated from before the record knows whose it is (the account of sync_state):
// another account afterwards empties it even without a sync in between.
func TestMigrationKeepsTheRecordsAccount(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "store.db")
	s := openNew(t, path)
	must(t, s.SetSyncState(ctx, keyMeGID, "me"))
	idx := slices.IndexFunc(migrations, func(m string) bool { return strings.Contains(m, "CREATE TABLE asana_changes ") })
	if idx < 0 {
		t.Fatal("no migration of asana_changes")
	}
	rollbackTo(t, s.db, idx)
	s.Close()
	s, err := Open(ctx, path)
	must(t, err)
	defer s.Close()
	var v string
	must(t, s.db.QueryRow("SELECT value FROM asana_changes_meta WHERE key = 'me'").Scan(&v))
	if v != "me" {
		t.Fatalf("meta me = %q", v)
	}
}
