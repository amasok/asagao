package sync

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/amasok/asagao/internal/domain/plan"
	"github.com/amasok/asagao/internal/store"
	"github.com/amasok/asagao/internal/ui/format"
)

// #62: Asana answers a start date on a milestone with a 400 cannot_set_start_date_on_milestone
// (measured on the real Asana, an update and a create alike). The start date is taken
// out with the reason and the rest sent, as after a 402, but start dates are not marked as
// unavailable in the workspace: it is not the plan.

// noStartMark fails when start dates are marked as unavailable in w1.
func noStartMark(t *testing.T, st *store.Store) {
	t.Helper()
	if at, ok, err := st.PlanRefusedAt(context.Background(), plan.StartOn, "w1"); ok || err != nil {
		t.Fatalf("start dates marked unavailable in w1 at %v (%v)", at, err)
	}
}

// The task became a milestone in Asana after the start date was queued (the cache did not
// know it): the start date is not sent (Asana would answer 400) but dropped, the name is
// sent, and the cache learns that it is a milestone.
func TestPushMilestoneStartOnBlocked(t *testing.T) {
	f, s, st := setupStart(t, map[string]any{"due_on": "2026-12-10"})
	st.SetDescribeChange(format.DescribeChangeNow)
	ctx := context.Background()
	s.now = func() time.Time { return now }
	if err := st.UpdateTaskLocal(ctx, "t1", map[string]any{"name": "リリース", "start_on": "2026-12-01"}, now); err != nil {
		t.Fatal(err)
	}
	f.task["resource_subtype"] = "milestone"
	res, err := s.Push(ctx)
	if err != nil || res.Failed != 0 || res.Sent != 1 || len(res.Discarded) != 1 {
		t.Fatalf("push = %+v, %v (puts %v)", res, err, f.puts)
	}
	if d := res.Discarded[0]; !strings.Contains(d.Reason, "マイルストーン") || !strings.Contains(d.Reason, "2026-12-01") ||
		!strings.Contains(d.Summary, "開始日を 2026-12-01") {
		t.Fatalf("discard = %+v", d)
	}
	if f.task["name"] != "リリース" || f.task["start_on"] != nil {
		t.Fatalf("server task = %v", f.task)
	}
	for _, put := range f.puts {
		if _, ok := put["start_on"]; ok {
			t.Fatalf("the start date was sent: %v", f.puts)
		}
	}
	if d, _ := st.GetTask(ctx, "t1"); d.Name != "リリース" || d.StartOn != "" || d.Pending || d.ResourceSubtype != "milestone" {
		t.Fatalf("t1 = name %q start %q pending %v type %q", d.Name, d.StartOn, d.Pending, d.ResourceSubtype)
	}
	// Now known: the next start date is refused before it is queued.
	if err := st.UpdateTaskLocal(ctx, "t1", map[string]any{"start_on": "2026-12-02"}, now); err == nil {
		t.Fatal("a start date was queued on a known milestone")
	}
	if ops, _ := st.ListOps(ctx); len(ops) != 0 {
		t.Fatalf("ops = %+v", ops)
	}
	noStartMark(t, st)
}

// Only the start date (what realcheck sent), and Asana answers the PUT with the 400 (the
// task became a milestone after the GET): the entry is gone and the cache has no start
// date, as Asana; start dates stay offered in the workspace.
func TestPushMilestoneStartOnOnly400(t *testing.T) {
	f, s, st := setupStart(t, map[string]any{"due_on": "2026-12-10"})
	ctx := context.Background()
	s.now = func() time.Time { return now }
	if err := st.UpdateTaskLocal(ctx, "t1", map[string]any{"start_on": "2026-12-01"}, now); err != nil {
		t.Fatal(err)
	}
	f.milestoneOnWrite = true
	res, err := s.Push(ctx)
	if err != nil || res.Failed != 0 || len(res.Discarded) != 1 || len(f.puts) != 1 {
		t.Fatalf("push = %+v, %v (puts %v)", res, err, f.puts)
	}
	if ops, _ := st.ListOps(ctx); len(ops) != 0 {
		t.Fatalf("ops = %+v", ops)
	}
	noStartMark(t, st)
	if d, _ := st.GetTask(ctx, "t1"); d.StartOn != "" || d.Pending {
		t.Fatalf("t1 = start %q pending %v", d.StartOn, d.Pending)
	}
	if err := st.UpdateTaskLocal(ctx, "t1", map[string]any{"start_on": "2026-12-03"}, now); err != nil {
		t.Fatalf("a start date after the 400: %v", err)
	}
}

// A task created with a start date that Asana makes a milestone (a rule of the project):
// Asana refuses the create (400); it is created again without the start date.
func TestPushCreateMilestoneStartOn400(t *testing.T) {
	f, s, st := setupStart(t, nil)
	ctx := context.Background()
	s.now = func() time.Time { return now }
	gid, err := st.CreateTaskLocal(ctx, store.NewTask{Name: "リリース", ProjectGID: "p1", DueOn: "2026-12-10", StartOn: "2026-12-01"}, now)
	if err != nil {
		t.Fatal(err)
	}
	f.milestoneOnWrite = true
	res, err := s.Push(ctx)
	if err != nil || res.Failed != 0 || res.Sent != 1 || len(res.Discarded) != 1 {
		t.Fatalf("push = %+v, %v (created %v)", res, err, f.created)
	}
	if _, ok := f.created["start_on"]; ok || f.created["due_on"] != "2026-12-10" {
		t.Fatalf("created %v", f.created)
	}
	real, err := st.RealGID(ctx, gid)
	if err != nil {
		t.Fatal(err)
	}
	if d, _ := st.GetTask(ctx, real); d == nil || d.StartOn != "" || d.DueOn != "2026-12-10" {
		t.Fatalf("created task = %+v", d)
	}
	noStartMark(t, st)
}

// Another 400 to a start date is not taken for the milestone's: the entry fails as before.
func TestPushStartOnOther400Fails(t *testing.T) {
	f, s, st := setupStart(t, map[string]any{"due_on": "2026-12-10"})
	ctx := context.Background()
	s.now = func() time.Time { return now }
	if err := st.UpdateTaskLocal(ctx, "t1", map[string]any{"start_on": "2026-12-01"}, now); err != nil {
		t.Fatal(err)
	}
	f.badRequest = true
	res, err := s.Push(ctx)
	if err != nil || res.Failed != 1 || len(res.Discarded) != 0 {
		t.Fatalf("push = %+v, %v", res, err)
	}
	noStartMark(t, st)
}

// A start date set in Asana after the pull, and the task made a milestone here (the cache
// did not know the start date, so the edit was queued): Asana would answer 200 and drop
// the start date silently (measured on the real Asana, #62). The change of type is not
// sent but dropped with the reason, the rest is sent, and the cache learns the start
// date, so that the next try is refused before it is queued; clearing it with the change
// goes.
func TestPushMilestoneKeepsStartSetInAsana(t *testing.T) {
	f, s, st := setupStart(t, map[string]any{"due_on": "2026-12-10", "resource_subtype": "default_task"})
	st.SetDescribeChange(format.DescribeChangeNow)
	ctx := context.Background()
	s.now = func() time.Time { return now }
	if err := st.UpdateTaskLocal(ctx, "t1", map[string]any{"name": "リリース", "resource_subtype": "milestone"}, now); err != nil {
		t.Fatal(err)
	}
	f.task["start_on"] = "2026-12-01"
	res, err := s.Push(ctx)
	if err != nil || res.Failed != 0 || res.Sent != 1 || len(res.Discarded) != 1 {
		t.Fatalf("push = %+v, %v (puts %v)", res, err, f.puts)
	}
	if d := res.Discarded[0]; !strings.Contains(d.Reason, "マイルストーン") || !strings.Contains(d.Reason, "2026-12-01") {
		t.Fatalf("discard = %+v", d)
	}
	for _, put := range f.puts {
		if _, ok := put["resource_subtype"]; ok {
			t.Fatalf("the type was sent: %v", f.puts)
		}
	}
	if f.task["name"] != "リリース" || f.task["start_on"] != "2026-12-01" || f.task["resource_subtype"] == "milestone" {
		t.Fatalf("server task = %v", f.task)
	}
	if d, _ := st.GetTask(ctx, "t1"); d.Name != "リリース" || d.StartOn != "2026-12-01" || d.Pending || d.ResourceSubtype == "milestone" {
		t.Fatalf("t1 = name %q start %q pending %v type %q", d.Name, d.StartOn, d.Pending, d.ResourceSubtype)
	}
	if ops, _ := st.ListOps(ctx); len(ops) != 0 {
		t.Fatalf("ops = %+v", ops)
	}
	// Now known: refused before it is queued, and goes with the start date cleared.
	if err := st.UpdateTaskLocal(ctx, "t1", map[string]any{"resource_subtype": "milestone"}, now); err == nil {
		t.Fatal("a task with a start date was made a milestone")
	}
	if err := st.UpdateTaskLocal(ctx, "t1", map[string]any{"resource_subtype": "milestone", "start_on": ""}, now); err != nil {
		t.Fatal(err)
	}
	res, err = s.Push(ctx)
	if err != nil || res.Failed != 0 || res.Sent != 1 || len(res.Discarded) != 0 {
		t.Fatalf("push = %+v, %v (puts %v)", res, err, f.puts)
	}
	if f.task["resource_subtype"] != "milestone" || f.task["start_on"] != nil {
		t.Fatalf("server task = %v", f.task)
	}
	if d, _ := st.GetTask(ctx, "t1"); d.StartOn != "" || d.Pending || d.ResourceSubtype != "milestone" {
		t.Fatalf("t1 = start %q pending %v type %q", d.StartOn, d.Pending, d.ResourceSubtype)
	}
	noStartMark(t, st)
}

// Only the type: nothing is sent, the entry is gone, and the task stays a task with its
// start date, as in Asana.
func TestPushMilestoneOnlyKeepsStartSetInAsana(t *testing.T) {
	f, s, st := setupStart(t, map[string]any{"due_on": "2026-12-10", "resource_subtype": "default_task"})
	ctx := context.Background()
	s.now = func() time.Time { return now }
	if err := st.UpdateTaskLocal(ctx, "t1", map[string]any{"resource_subtype": "milestone"}, now); err != nil {
		t.Fatal(err)
	}
	f.task["start_on"] = "2026-12-01"
	res, err := s.Push(ctx)
	if err != nil || res.Failed != 0 || len(res.Discarded) != 1 || len(f.puts) != 0 {
		t.Fatalf("push = %+v, %v (puts %v)", res, err, f.puts)
	}
	if ops, _ := st.ListOps(ctx); len(ops) != 0 {
		t.Fatalf("ops = %+v", ops)
	}
	if d, _ := st.GetTask(ctx, "t1"); d.StartOn != "2026-12-01" || d.Pending || d.ResourceSubtype == "milestone" {
		t.Fatalf("t1 = start %q pending %v type %q", d.StartOn, d.Pending, d.ResourceSubtype)
	}
	if f.task["start_on"] != "2026-12-01" {
		t.Fatalf("server task = %v", f.task)
	}
}

// No start date in Asana: the task is made a milestone as before.
func TestPushMilestoneWithoutStartSent(t *testing.T) {
	f, s, st := setupStart(t, map[string]any{"due_on": "2026-12-10", "resource_subtype": "default_task"})
	ctx := context.Background()
	if err := st.UpdateTaskLocal(ctx, "t1", map[string]any{"resource_subtype": "milestone"}, now); err != nil {
		t.Fatal(err)
	}
	res, err := s.Push(ctx)
	if err != nil || res.Failed != 0 || res.Sent != 1 || len(res.Discarded) != 0 || f.task["resource_subtype"] != "milestone" {
		t.Fatalf("push = %+v, %v (task %v)", res, err, f.task)
	}
}
