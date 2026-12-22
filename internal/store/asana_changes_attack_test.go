package store

import (
	"context"
	"database/sql"
	"slices"
	"testing"
	"time"

	"github.com/amasok/asagao/internal/asana/model"
	"github.com/amasok/asagao/internal/readmodel"
)

// Issue #279 stage 2a: attacks on the record of the changes to my Asana tasks.

func badTrigger(t *testing.T, s *Store) {
	t.Helper()
	_, err := s.db.Exec(`CREATE TEMP TRIGGER refuse_bad BEFORE INSERT ON tasks WHEN NEW.gid = 'bad'
		BEGIN SELECT RAISE(ABORT, 'refused'); END`)
	must(t, err)
}

func noteN(t *testing.T, s *Store, n int) {
	t.Helper()
	ctx := context.Background()
	must(t, s.tx(ctx, func(tx *sql.Tx) error {
		for range n {
			if err := noteAsanaChange(ctx, tx, readmodel.AsanaChange{At: "x", Op: readmodel.AsanaChangeTaskChanged, TaskGID: "t1"}); err != nil {
				return err
			}
		}
		return nil
	}))
}

// Each field of 3 章 is named; the others' and modified_at-less changes are not.
func TestAttackPulledFieldNames(t *testing.T) {
	for _, c := range []struct {
		name string
		edit func(*model.Task)
		want []string
	}{
		{"notes", func(x *model.Task) { x.Notes = "n" }, []string{"notes"}},
		{"completed", func(x *model.Task) { x.Completed = true }, []string{"completed"}},
		{"start_on", func(x *model.Task) { x.StartOn = "2026-12-01" }, []string{"start_on"}},
		{"subtype", func(x *model.Task) { x.ResourceSubtype = "milestone" }, []string{"resource_subtype"}},
		{"parent", func(x *model.Task) { x.Parent = &model.Ref{GID: "t2"} }, []string{"parent"}},
		{"due_at", func(x *model.Task) { d := chNew; x.DueAt = &d }, []string{"due"}},
		{"unassigned", func(x *model.Task) { x.Assignee = nil }, []string{"assignee"}},
		{"two", func(x *model.Task) { x.Name, x.Notes = "a", "b" }, []string{"name", "notes"}},
		{"only modified_at", func(x *model.Task) {}, []string{"other"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			s := changesStore(t)
			x := myTask()
			x.ModifiedAt = chNew
			c.edit(&x)
			pullMine(t, s, x)
			got := changes(t, s)
			if len(got) != 1 || !slices.Equal(got[0].Changed, c.want) {
				t.Fatalf("rows = %+v, want %v", got, c.want)
			}
		})
	}
}

// A task that was another's and is assigned to me is recorded as changed (assignee).
func TestAttackPulledAssignedToMe(t *testing.T) {
	s := changesStore(t)
	x := othersTask()
	x.Assignee = &model.Ref{GID: "me"}
	x.ModifiedAt = chNew
	pullMine(t, s, x)
	got := changes(t, s)
	if len(got) != 1 || got[0].Op != readmodel.AsanaChangeTaskChanged || !slices.Equal(got[0].Changed, []string{"assignee"}) {
		t.Fatalf("rows = %+v", got)
	}
}

// A task new to the cache is added only when modified after since (the boundary excluded).
func TestAttackPulledAddedBoundary(t *testing.T) {
	s := changesStore(t)
	at := func(gid string, m time.Time) model.Task {
		return model.Task{GID: gid, Name: gid, Assignee: &model.Ref{GID: "me"}, ModifiedAt: m}
	}
	pullMine(t, s, at("e", chSince), at("a", chSince.Add(time.Nanosecond)), at("zero", time.Time{}))
	got := changes(t, s)
	if len(got) != 1 || got[0].TaskGID != "a" {
		t.Fatalf("rows = %+v", got)
	}
	// stored now: pulled again, not added again
	pullMine(t, s, at("a", chSince.Add(time.Nanosecond)))
	if n := len(changes(t, s)); n != 1 {
		t.Fatalf("rows = %d", n)
	}
}

// Fetched without custom fields (a partial answer) is not a change of them.
func TestAttackPartialDoesNotChangeCustomFields(t *testing.T) {
	s := changesStore(t)
	ctx := context.Background()
	x := myTask()
	txt := "v"
	x.CustomFields = []model.CustomField{{GID: "f1", Name: "F", ResourceSubtype: "text", TextValue: &txt}}
	must(t, s.UpsertTasks(ctx, []model.Task{x}))
	y := myTask()
	y.Partial, y.NoCustomType = true, true
	pullMine(t, s, y)
	if got := changes(t, s); len(got) != 0 {
		t.Fatalf("rows = %+v", got)
	}
	x.CustomFields[0].TextValue = strp("w")
	x.ModifiedAt = chNew
	pullMine(t, s, x)
	got := changes(t, s)
	if len(got) != 1 || !slices.Equal(got[0].Changed, []string{"custom_fields"}) {
		t.Fatalf("rows = %+v", got)
	}
}

// The echo of a send is kept out also when the task was pulled (pulled_at set) before the
// send; only the first modified_at-only pull after it, and only that.
func TestAttackEchoAfterEarlierPull(t *testing.T) {
	s := changesStore(t)
	ctx := context.Background()
	x := myTask()
	x.DueOn, x.ModifiedAt = "2026-12-30", chNew
	pullMine(t, s, x) // recorded; pulled_at is set
	var pulled string
	must(t, s.db.QueryRow("SELECT pulled_at FROM tasks WHERE gid = 't1'").Scan(&pulled))
	if pulled == "" {
		t.Fatal("pulled_at not set by a pull that wrote the task")
	}
	must(t, s.UpdateTaskLocal(ctx, "t1", map[string]any{"name": "N"}, chNew))
	ops, err := s.ListOps(ctx)
	must(t, err)
	must(t, s.CompleteOp(ctx, ops[0].ID))
	x.Name, x.ModifiedAt = "N", chNew.Add(time.Minute) // Asana's modified_at moved by my send
	pullMine(t, s, x)
	if n := len(changes(t, s)); n != 1 {
		t.Fatalf("the echo was recorded: %+v", changes(t, s))
	}
	x.ModifiedAt = chNew.Add(2 * time.Minute) // someone's comment
	pullMine(t, s, x)
	if got := changes(t, s); len(got) != 2 || !slices.Equal(got[1].Changed, []string{"other"}) {
		t.Fatalf("rows = %+v", got)
	}
}

// A send does not hide a real change that comes with its echo.
func TestAttackEchoWithRealChangeIsRecorded(t *testing.T) {
	s := changesStore(t)
	ctx := context.Background()
	must(t, s.UpdateTaskLocal(ctx, "t1", map[string]any{"name": "N"}, chNew))
	ops, err := s.ListOps(ctx)
	must(t, err)
	must(t, s.CompleteOp(ctx, ops[0].ID))
	x := myTask()
	x.Name, x.DueOn, x.ModifiedAt = "N", "2027-02-02", chNew
	pullMine(t, s, x)
	got := changes(t, s)
	if len(got) != 1 || !slices.Equal(got[0].Changed, []string{"due"}) {
		t.Fatalf("rows = %+v", got)
	}
}

// A pull that finds nothing changed after a send does not use up the echo guard wrongly:
// the guard ends at the first pull that read the task after the send.
func TestAttackEchoGuardEndsAfterUnchangedPull(t *testing.T) {
	s := changesStore(t)
	ctx := context.Background()
	must(t, s.UpdateTaskLocal(ctx, "t1", map[string]any{"name": "N"}, chNew))
	ops, err := s.ListOps(ctx)
	must(t, err)
	must(t, s.CompleteOp(ctx, ops[0].ID))
	x := myTask()
	x.Name = "N" // modified_at not moved yet
	pullMine(t, s, x)
	x.ModifiedAt = chNew // a later comment of someone else
	pullMine(t, s, x)
	if got := changes(t, s); len(got) != 1 || !slices.Equal(got[0].Changed, []string{"other"}) {
		t.Fatalf("rows = %+v", got)
	}
}

// A task created here: after CompleteCreate the pull's modified_at-only change is the echo.
func TestAttackCompleteCreateEcho(t *testing.T) {
	s := changesStore(t)
	ctx := context.Background()
	must(t, s.UpsertWorkspaces(ctx, []model.Workspace{{GID: "w1", Name: "W"}}))
	must(t, s.UpsertProjects(ctx, "w1", []model.Project{{GID: "p1", Name: "P"}}, "me"))
	local, err := s.CreateTaskLocal(ctx, NewTask{Name: "New", AssigneeGID: "me", ProjectGID: "p1"}, chNew)
	must(t, err)
	ops, err := s.ListOps(ctx)
	must(t, err)
	must(t, s.CompleteCreate(ctx, ops[0].ID, local, "555", nil))
	var sent string
	must(t, s.db.QueryRow("SELECT local_sent_at FROM tasks WHERE gid = '555'").Scan(&sent))
	if sent == "" {
		t.Fatal("local_sent_at not written for the real gid")
	}
	var assignee, name string
	must(t, s.db.QueryRow("SELECT assignee_gid, name FROM tasks WHERE gid = '555'").Scan(&assignee, &name))
	if assignee != "me" {
		t.Fatalf("the created task is not mine (%q): the test would prove nothing", assignee)
	}
	x := model.Task{GID: "555", Name: name, ModifiedAt: chNew, Assignee: &model.Ref{GID: assignee}}
	pullMine(t, s, x)
	for _, c := range changes(t, s) {
		if c.TaskGID == "555" && slices.Equal(c.Changed, []string{"other"}) {
			t.Fatalf("the create's echo was recorded: %+v", c)
		}
	}
}

// A pull that fails in the middle of a transaction leaves no row of it; with one task per
// transaction, the tasks before the failing one stay recorded (once, also when pulled again).
func TestAttackRollbackAcrossSlices(t *testing.T) {
	s := changesStore(t)
	ctx := context.Background()
	defer SetTaskWriteSlicesForTest(0, 0)() // one task per transaction
	badTrigger(t, s)
	a := myTask()
	a.DueOn, a.ModifiedAt = "2027-01-01", chNew
	b := model.Task{GID: "t3", Name: "B", Assignee: &model.Ref{GID: "me"}, ModifiedAt: chNew}
	if err := s.UpsertPulledTasks(ctx, []model.Task{a, b, {GID: "bad", Name: "x"}, {GID: "t9", Name: "z", Assignee: &model.Ref{GID: "me"}, ModifiedAt: chNew}},
		"me", chSince); err == nil {
		t.Fatal("the pull did not fail")
	}
	got := changes(t, s)
	if len(got) != 2 || got[0].TaskGID != "t1" || got[1].TaskGID != "t3" {
		t.Fatalf("rows = %+v", got)
	}
	// the same pull again, without the failing one: nothing is recorded twice
	pullMine(t, s, a, b)
	if n := len(changes(t, s)); n != 2 {
		t.Fatalf("rows = %d after the pull again", n)
	}
}

// Within one transaction (a long slice), a failure drops the rows of every task in it, and
// the pull again records each once.
func TestAttackRollbackWholeTransactionThenRetry(t *testing.T) {
	s := changesStore(t)
	ctx := context.Background()
	defer SetTaskWriteSlicesForTest(time.Hour, 0)()
	badTrigger(t, s)
	a := myTask()
	a.DueOn, a.ModifiedAt = "2027-01-01", chNew
	b := model.Task{GID: "t3", Name: "B", Assignee: &model.Ref{GID: "me"}, ModifiedAt: chNew}
	if err := s.UpsertPulledTasks(ctx, []model.Task{a, b, {GID: "bad", Name: "x"}}, "me", chSince); err == nil {
		t.Fatal("the pull did not fail")
	}
	if got := changes(t, s); len(got) != 0 {
		t.Fatalf("rows = %+v", got)
	}
	var due, pulled string
	must(t, s.db.QueryRow("SELECT due_on, pulled_at FROM tasks WHERE gid = 't1'").Scan(&due, &pulled))
	if due != "2026-12-20" || pulled != "" {
		t.Fatalf("the rolled back task was written: due %q pulled_at %q", due, pulled)
	}
	pullMine(t, s, a, b)
	if n := len(changes(t, s)); n != 2 {
		t.Fatalf("rows = %d after the retry", n)
	}
}

// DeleteGoneTasks: a task with a queued change stays and is not recorded; its subtask of
// mine under a task that goes is recorded; nothing before the first sync or without me.
func TestAttackDeleteGone(t *testing.T) {
	ctx := context.Background()
	t.Run("queued change stays", func(t *testing.T) {
		s := changesStore(t)
		must(t, s.UpdateTaskLocal(ctx, "t1", map[string]any{"name": "L"}, chNew))
		if _, err := s.DeleteGoneTasks(ctx, []string{"t1"}); err != nil {
			t.Fatal(err)
		}
		if got := changes(t, s); len(got) != 0 {
			t.Fatalf("rows = %+v", got)
		}
	})
	t.Run("subtask of mine under another's", func(t *testing.T) {
		s := changesStore(t)
		sub := model.Task{GID: "t3", Name: "S", Assignee: &model.Ref{GID: "me"}, Parent: &model.Ref{GID: "t2"}, ModifiedAt: chOld}
		must(t, s.UpsertTasks(ctx, []model.Task{sub}))
		if _, err := s.DeleteGoneTasks(ctx, []string{"t2"}); err != nil {
			t.Fatal(err)
		}
		got := changes(t, s)
		if len(got) != 1 || got[0].TaskGID != "t3" || got[0].Op != readmodel.AsanaChangeTaskRemoved {
			t.Fatalf("rows = %+v", got)
		}
	})
	t.Run("unknown gid and empty", func(t *testing.T) {
		s := changesStore(t)
		if _, err := s.DeleteGoneTasks(ctx, []string{"nope"}); err != nil {
			t.Fatal(err)
		}
		if _, err := s.DeleteGoneTasks(ctx, nil); err != nil {
			t.Fatal(err)
		}
		if got := changes(t, s); len(got) != 0 {
			t.Fatalf("rows = %+v", got)
		}
	})
	t.Run("before the first sync", func(t *testing.T) {
		s := openNew(t, t.TempDir()+"/store.db")
		must(t, s.SetMeGID(ctx, "me")) // no last sync
		must(t, s.UpsertTasks(ctx, []model.Task{myTask()}))
		if _, err := s.DeleteGoneTasks(ctx, []string{"t1"}); err != nil {
			t.Fatal(err)
		}
		if got := changes(t, s); len(got) != 0 {
			t.Fatalf("rows = %+v", got)
		}
	})
	t.Run("without me", func(t *testing.T) {
		s := openNew(t, t.TempDir()+"/store.db")
		must(t, s.SetLastSyncAt(ctx, chSince, nil))
		must(t, s.UpsertTasks(ctx, []model.Task{myTask()}))
		if _, err := s.DeleteGoneTasks(ctx, []string{"t1"}); err != nil {
			t.Fatal(err)
		}
		if got := changes(t, s); len(got) != 0 {
			t.Fatalf("rows = %+v", got)
		}
	})
}

// PruneTasks (the clean-up of a full pull) records nothing, mine or not.
func TestAttackPruneRecordsNothing(t *testing.T) {
	s := changesStore(t)
	n, err := s.PruneTasks(context.Background(), map[string]bool{})
	must(t, err)
	if n == 0 {
		t.Fatal("nothing was pruned")
	}
	if got := changes(t, s); len(got) != 0 {
		t.Fatalf("rows = %+v", got)
	}
}

// The 1000-row limit and the gap, at its edges.
func TestAttackKeptEdges(t *testing.T) {
	ctx := context.Background()
	s := changesStore(t)
	// an empty table
	page, err := s.AsanaChangesAfter(ctx, 0, 10)
	must(t, err)
	if len(page.Rows) != 0 || page.MaxID != 0 || page.Dropped != 0 || page.HasMore {
		t.Fatalf("empty: %+v", page)
	}
	noteN(t, s, AsanaChangesKept) // exactly the limit: nothing dropped
	page, err = s.AsanaChangesAfter(ctx, 0, 0)
	must(t, err)
	if len(page.Rows) != AsanaChangesKept || page.Dropped != 0 || page.MaxID != AsanaChangesKept {
		t.Fatalf("1000: rows %d max %d dropped %d", len(page.Rows), page.MaxID, page.Dropped)
	}
	noteN(t, s, 5)
	page, err = s.AsanaChangesAfter(ctx, 0, 0)
	must(t, err)
	if len(page.Rows) != AsanaChangesKept || page.Dropped != 5 || page.MaxID != AsanaChangesKept+5 || page.Rows[0].ID != 6 {
		t.Fatalf("1005: rows %d max %d dropped %d first %d", len(page.Rows), page.MaxID, page.Dropped, page.Rows[0].ID)
	}
	// limit edges: exactly limit rows left = no more; one more = more
	page, err = s.AsanaChangesAfter(ctx, AsanaChangesKept+5-3, 3)
	must(t, err)
	if len(page.Rows) != 3 || page.HasMore {
		t.Fatalf("exact: %d rows more %v", len(page.Rows), page.HasMore)
	}
	page, err = s.AsanaChangesAfter(ctx, AsanaChangesKept+5-4, 3)
	must(t, err)
	if len(page.Rows) != 3 || !page.HasMore || page.Rows[0].ID != AsanaChangesKept+2 {
		t.Fatalf("one more: %+v", page)
	}
	// after the newest or far past it: nothing
	page, err = s.AsanaChangesAfter(ctx, 1<<40, 10)
	must(t, err)
	if len(page.Rows) != 0 || page.HasMore || page.MaxID != AsanaChangesKept+5 {
		t.Fatalf("far: %+v", page)
	}
	// a negative limit reads all
	page, err = s.AsanaChangesAfter(ctx, 0, -1)
	must(t, err)
	if len(page.Rows) != AsanaChangesKept {
		t.Fatalf("negative limit: %d rows", len(page.Rows))
	}
}

// Rows all gone (another account) keep the newest id, and the gap says where it is.
func TestAttackNumbersDoNotGoBack(t *testing.T) {
	ctx := context.Background()
	s := changesStore(t)
	noteN(t, s, 3)
	if _, err := s.Reset(ctx, true, chNew); err != nil {
		t.Fatal(err)
	}
	must(t, s.SetMeGID(ctx, "other"))
	page, err := s.AsanaChangesAfter(ctx, 0, 0)
	must(t, err)
	if len(page.Rows) != 0 || page.MaxID != 3 || page.Dropped != 3 {
		t.Fatalf("emptied: %+v", page)
	}
	must(t, s.SetLastSyncAt(ctx, chSince, nil))
	noteN(t, s, 1)
	page, err = s.AsanaChangesAfter(ctx, 0, 0)
	must(t, err)
	if len(page.Rows) != 1 || page.Rows[0].ID != 4 || page.Dropped != 3 || page.MaxID != 4 {
		t.Fatalf("after one more: %+v", page)
	}
	// a reader that was at 3 reads 4 (and is not told of a gap by the numbers)
	page, err = s.AsanaChangesAfter(ctx, 3, 10)
	must(t, err)
	if len(page.Rows) != 1 || page.Rows[0].ID != 4 {
		t.Fatalf("from 3: %+v", page)
	}
}

// Another account's rows go, also when the account is set again to the first one after.
func TestAttackAccountSwitchBackAndForth(t *testing.T) {
	ctx := context.Background()
	s := changesStore(t)
	noteN(t, s, 2)
	must(t, s.SetMeGID(ctx, "u9"))
	must(t, s.SetMeGID(ctx, "me"))
	page, err := s.AsanaChangesAfter(ctx, 0, 0)
	must(t, err)
	if len(page.Rows) != 0 || page.MaxID != 2 {
		t.Fatalf("%+v", page)
	}
}

// Dropped writes: GitHub's and a reset's are not recorded; a reset's two reasons are not,
// others are.
func TestAttackWriteDroppedKinds(t *testing.T) {
	ctx := context.Background()
	s := changesStore(t)
	must(t, s.UpdateTaskLocal(ctx, "t1", map[string]any{"name": "A"}, chNew))
	// a reset with an unsent change
	if _, err := s.Reset(ctx, true, chNew); err != nil {
		t.Fatal(err)
	}
	ds, err := s.PendingDiscards(ctx)
	must(t, err)
	if len(ds) != 1 {
		t.Fatalf("discards = %+v", ds)
	}
	if got := changes(t, s); len(got) != 0 {
		t.Fatalf("a reset's drop was recorded: %+v", got)
	}
	// recordDiscard by reason
	must(t, s.UpsertTasks(ctx, []model.Task{myTask()}))
	for _, c := range []struct {
		reason string
		want   int
	}{
		{readmodel.DiscardReasonReset, 0},
		{readmodel.DiscardReasonResetReturned, 0},
		{readmodel.DiscardReasonRejected, 1},
		{"task deleted in Asana", 1},
	} {
		before := len(changes(t, s))
		op := &Op{Kind: OpUpdateTask, TaskGID: "t1", Payload: map[string]any{"name": "x"}}
		must(t, s.tx(ctx, func(tx *sql.Tx) error {
			_, err := s.recordDiscard(ctx, tx, op, c.reason, chNew)
			return err
		}))
		if n := len(changes(t, s)) - before; n != c.want {
			t.Errorf("reason %q: %d rows, want %d", c.reason, n, c.want)
		}
	}
}

// GitHub's dropped changes (a logout) leave no row.
func TestAttackGitHubDropNotRecorded(t *testing.T) {
	ctx := context.Background()
	st := openGH(t)
	must(t, st.SetMeGID(ctx, "me"))
	must(t, st.SetLastSyncAt(ctx, chSince, nil))
	projectWithStatus(t, st, "O_a", testNow)
	queue(t, st, statusWrite("O_b"))
	n, err := st.LogoutGitHub(ctx)
	must(t, err)
	if n != 1 {
		t.Fatalf("dropped %d", n)
	}
	if got := changes(t, st); len(got) != 0 {
		t.Fatalf("rows = %+v", got)
	}
}
