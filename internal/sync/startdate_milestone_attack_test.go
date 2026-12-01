package sync

import (
	"context"
	"testing"
	"time"

	"github.com/amasok/asagao/internal/store"
)

// Attack tests for #62: a task made a milestone while Asana has a start date the cache
// did not know. The change of type goes out of the entry, everything else stays.

// The entry also completes the task and moves the due date: they are sent, and the cache
// keeps them while the type goes back.
func TestAttackMilestoneWithdrawKeepsOtherFields(t *testing.T) {
	f, s, st := setupStart(t, map[string]any{"due_on": "2026-12-10", "resource_subtype": "default_task"})
	ctx := context.Background()
	s.now = func() time.Time { return now }
	if err := st.UpdateTaskLocal(ctx, "t1", map[string]any{"resource_subtype": "milestone", "completed": true,
		"due_on": "2026-12-20", "name": "N"}, now); err != nil {
		t.Fatal(err)
	}
	f.task["start_on"] = "2026-12-01"
	res, err := s.Push(ctx)
	if err != nil || res.Failed != 0 || len(res.Discarded) != 1 {
		t.Fatalf("push = %+v, %v (puts %v)", res, err, f.puts)
	}
	if len(f.puts) != 1 {
		t.Fatalf("puts = %v", f.puts)
	}
	put := f.puts[0]
	if _, ok := put["resource_subtype"]; ok || put["completed"] != true || put["due_on"] != "2026-12-20" || put["name"] != "N" {
		t.Fatalf("put = %v", put)
	}
	d, _ := st.GetTask(ctx, "t1")
	if !d.Completed || d.DueOn != "2026-12-20" || d.Name != "N" || d.StartOn != "2026-12-01" || d.ResourceSubtype == "milestone" || d.Pending {
		t.Fatalf("t1 = %+v", d)
	}
	if ops, _ := st.ListOps(ctx); len(ops) != 0 {
		t.Fatalf("ops = %+v", ops)
	}
}

// An edit made after the milestone one (folded in) is sent and shown, not undone by the restore.
func TestAttackMilestoneWithdrawLaterEditStays(t *testing.T) {
	f, s, st := setupStart(t, map[string]any{"due_on": "2026-12-10", "resource_subtype": "default_task"})
	ctx := context.Background()
	s.now = func() time.Time { return now }
	if err := st.UpdateTaskLocal(ctx, "t1", map[string]any{"resource_subtype": "milestone"}, now); err != nil {
		t.Fatal(err)
	}
	if err := st.UpdateTaskLocal(ctx, "t1", map[string]any{"name": "後"}, now); err != nil {
		t.Fatal(err)
	}
	if err := st.UpdateTaskLocal(ctx, "t1", map[string]any{"completed": true}, now); err != nil {
		t.Fatal(err)
	}
	f.task["start_on"] = "2026-12-01"
	res, err := s.Push(ctx)
	if err != nil || res.Failed != 0 || len(res.Discarded) != 1 {
		t.Fatalf("push = %+v, %v (puts %v)", res, err, f.puts)
	}
	if f.task["name"] != "後" || f.task["completed"] != true || f.task["resource_subtype"] == "milestone" {
		t.Fatalf("server = %v", f.task)
	}
	d, _ := st.GetTask(ctx, "t1")
	if d.Name != "後" || !d.Completed || d.ResourceSubtype == "milestone" || d.Pending {
		t.Fatalf("t1 = %+v", d)
	}
}

// A second push after the withdrawal sends and discards nothing more.
func TestAttackMilestoneWithdrawIdempotent(t *testing.T) {
	f, s, st := setupStart(t, map[string]any{"due_on": "2026-12-10", "resource_subtype": "default_task"})
	ctx := context.Background()
	s.now = func() time.Time { return now }
	if err := st.UpdateTaskLocal(ctx, "t1", map[string]any{"resource_subtype": "milestone", "name": "N"}, now); err != nil {
		t.Fatal(err)
	}
	f.task["start_on"] = "2026-12-01"
	if _, err := s.Push(ctx); err != nil {
		t.Fatal(err)
	}
	n := len(f.puts)
	res, err := s.Push(ctx)
	if err != nil || res.Sent != 0 || len(res.Discarded) != 0 || len(f.puts) != n {
		t.Fatalf("second push = %+v, %v (puts %v)", res, err, f.puts)
	}
}

// Boundaries: when Asana has no start date to lose, the type is sent.
func TestAttackMilestoneBoundaries(t *testing.T) {
	for _, tc := range []struct {
		name   string
		server map[string]any
		omit   bool
	}{
		{"start null", map[string]any{"start_on": nil}, false},
		{"start empty string", map[string]any{"start_on": ""}, false},
		{"GET without start_on", map[string]any{}, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			task := map[string]any{"due_on": "2026-12-10", "resource_subtype": "default_task"}
			for k, v := range tc.server {
				task[k] = v
			}
			f, s, st := setupStart(t, task)
			f.omitStart = tc.omit
			ctx := context.Background()
			if err := st.UpdateTaskLocal(ctx, "t1", map[string]any{"resource_subtype": "milestone"}, now); err != nil {
				t.Fatal(err)
			}
			res, err := s.Push(ctx)
			if err != nil || res.Failed != 0 || res.Sent != 1 || len(res.Discarded) != 0 || f.task["resource_subtype"] != "milestone" {
				t.Fatalf("push = %+v, %v (task %v)", res, err, f.task)
			}
		})
	}
}

// Already a milestone in Asana (with whatever start date): the type is not a change, nothing is withdrawn.
func TestAttackMilestoneAlreadyMilestoneInAsana(t *testing.T) {
	f, s, st := setupStart(t, map[string]any{"due_on": "2026-12-10", "resource_subtype": "default_task"})
	ctx := context.Background()
	s.now = func() time.Time { return now }
	if err := st.UpdateTaskLocal(ctx, "t1", map[string]any{"resource_subtype": "milestone", "name": "N"}, now); err != nil {
		t.Fatal(err)
	}
	f.task["resource_subtype"] = "milestone"
	f.task["start_on"] = "2026-12-01"
	res, err := s.Push(ctx)
	if err != nil || res.Failed != 0 || len(res.Discarded) != 0 || f.task["name"] != "N" {
		t.Fatalf("push = %+v, %v (task %v)", res, err, f.task)
	}
}

// The change clears the start date as well: sent as it is, nothing withdrawn, no plan mark.
func TestAttackMilestoneWithStartCleared(t *testing.T) {
	f, s, st := setupStart(t, map[string]any{"due_on": "2026-12-10", "resource_subtype": "default_task", "start_on": "2026-12-01"})
	ctx := context.Background()
	s.now = func() time.Time { return now }
	if err := st.UpdateTaskLocal(ctx, "t1", map[string]any{"resource_subtype": "milestone", "start_on": ""}, now); err != nil {
		t.Fatal(err)
	}
	res, err := s.Push(ctx)
	if err != nil || res.Failed != 0 || len(res.Discarded) != 0 || f.task["resource_subtype"] != "milestone" || f.task["start_on"] != nil {
		t.Fatalf("push = %+v, %v (task %v puts %v)", res, err, f.task, f.puts)
	}
	noStartMark(t, st)
}

// A task made offline: the milestone edit is folded into its create (no GET, no start
// date), and is sent as it is.
func TestAttackMilestoneOfflineCreate(t *testing.T) {
	f, s, st := setupStart(t, nil)
	ctx := context.Background()
	s.now = func() time.Time { return now }
	gid, err := st.CreateTaskLocal(ctx, store.NewTask{Name: "M", ProjectGID: "p1", DueOn: "2026-12-10"}, now)
	if err != nil {
		t.Fatal(err)
	}
	if err := st.UpdateTaskLocal(ctx, gid, map[string]any{"resource_subtype": "milestone"}, now); err != nil {
		t.Fatal(err)
	}
	res, err := s.Push(ctx)
	if err != nil || res.Failed != 0 || len(res.Discarded) != 0 || f.created["resource_subtype"] != "milestone" {
		t.Fatalf("push = %+v, %v (created %v)", res, err, f.created)
	}
	real, err := st.RealGID(ctx, gid)
	if err != nil {
		t.Fatal(err)
	}
	if d, _ := st.GetTask(ctx, real); d == nil || d.ResourceSubtype != "milestone" || d.Pending {
		t.Fatalf("created = %+v", d)
	}
}

// WithdrawMilestone on an entry without a milestone change leaves it as it is.
func TestAttackWithdrawMilestoneNothingToTake(t *testing.T) {
	_, _, st := setupStart(t, map[string]any{"due_on": "2026-12-10"})
	ctx := context.Background()
	if err := st.UpdateTaskLocal(ctx, "t1", map[string]any{"name": "N"}, now); err != nil {
		t.Fatal(err)
	}
	ops, _ := st.ListOps(ctx)
	if len(ops) != 1 {
		t.Fatalf("ops = %+v", ops)
	}
	rest, d, err := st.WithdrawMilestone(ctx, ops[0].ID, "r", now)
	if err != nil || rest == nil || d.Reason != "" {
		t.Fatalf("rest %+v discard %+v err %v", rest, d, err)
	}
	if ops, _ := st.ListOps(ctx); len(ops) != 1 {
		t.Fatalf("ops = %+v", ops)
	}
	if ds, _ := st.PendingDiscards(ctx); len(ds) != 0 {
		t.Fatalf("discards = %+v", ds)
	}
}

// A task of a custom type made a milestone: the withdrawal puts the custom type back.
func TestAttackMilestoneWithdrawRestoresCustomType(t *testing.T) {
	f, s, st := setupStart(t, map[string]any{"due_on": "2026-12-10", "resource_subtype": "custom",
		"custom_type": map[string]any{"gid": "ct1"}, "custom_type_status_option": map[string]any{"gid": "cs1"}})
	ctx := context.Background()
	s.now = func() time.Time { return now }
	before, _ := st.GetTask(ctx, "t1")
	if err := st.UpdateTaskLocal(ctx, "t1", map[string]any{"resource_subtype": "milestone", "name": "N"}, now); err != nil {
		t.Fatal(err)
	}
	f.task["start_on"] = "2026-12-01"
	res, err := s.Push(ctx)
	if err != nil || res.Failed != 0 || len(res.Discarded) != 1 {
		t.Fatalf("push = %+v, %v (puts %v)", res, err, f.puts)
	}
	after, _ := st.GetTask(ctx, "t1")
	if after.ResourceSubtype != before.ResourceSubtype || after.Name != "N" {
		t.Fatalf("before %+v after %+v", before, after)
	}
}

// A later edit that is a separate entry (the first one is being sent, so it is not folded
// into): it stays queued and shown, and the withdrawal leaves it alone.
func TestAttackWithdrawMilestoneLaterEntryStays(t *testing.T) {
	_, _, st := setupStart(t, map[string]any{"due_on": "2026-12-10", "resource_subtype": "default_task"})
	ctx := context.Background()
	if err := st.UpdateTaskLocal(ctx, "t1", map[string]any{"resource_subtype": "milestone", "name": "A"}, now); err != nil {
		t.Fatal(err)
	}
	ops, _ := st.ListOps(ctx)
	if ok, err := st.BeginSend(ctx, ops[0].ID, now); !ok || err != nil {
		t.Fatalf("begin send %v %v", ok, err)
	}
	if err := st.UpdateTaskLocal(ctx, "t1", map[string]any{"completed": true, "name": "B"}, now); err != nil {
		t.Fatal(err)
	}
	if ops, _ := st.ListOps(ctx); len(ops) != 2 {
		t.Fatalf("expected a separate later entry: %+v", ops)
	}
	rest, d, err := st.WithdrawMilestone(ctx, ops[0].ID, "r", now)
	if err != nil || rest == nil || d.Reason != "r" {
		t.Fatalf("rest %+v discard %+v err %v", rest, d, err)
	}
	got, _ := st.GetTask(ctx, "t1")
	if got.Name != "B" || !got.Completed || got.ResourceSubtype == "milestone" || !got.Pending {
		t.Fatalf("t1 = %+v", got)
	}
	ops, _ = st.ListOps(ctx)
	if len(ops) != 2 || ops[0].State != store.OpPending {
		t.Fatalf("ops = %+v", ops)
	}
}
