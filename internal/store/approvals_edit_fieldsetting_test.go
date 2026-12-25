package store

import (
	"context"
	"slices"
	"testing"

	"github.com/amasok/asagao/internal/asana"
)

// Taking "add the field to the project" out of an approval takes the values of that field
// with it, for the tasks that have the field by that project only (Issue #442): left in,
// Asana would refuse them. A task that has the field by another project too keeps its
// value, and so does a change of something else of the same task.
func TestExcludeFieldSettingTakesItsValues(t *testing.T) {
	s := newTestStore(t)
	bg := context.Background()
	must(t, s.UpsertProjects(bg, "w1", []asana.Project{{GID: "p1", Name: "P1"}, {GID: "p2", Name: "P2"}}, "me"))
	must(t, s.ReplaceProjectCustomFields(bg, "p1", []asana.CustomFieldSetting{
		{CustomField: asana.CustomField{GID: "cf9", Name: "メモ", ResourceSubtype: CFText}},
	}))
	in := func(projects ...string) []asana.Membership {
		var out []asana.Membership
		for _, p := range projects {
			out = append(out, asana.Membership{Project: &asana.Ref{GID: p}})
		}
		return out
	}
	must(t, s.UpsertTasks(bg, []asana.Task{
		{GID: "t2", Name: "p2 だけ", Workspace: &asana.Ref{GID: "w1"}, Memberships: in("p2")},
		{GID: "t3", Name: "p1 にも", Workspace: &asana.Ref{GID: "w1"}, Memberships: in("p1", "p2")},
	}))
	ctx := asBatch(testApprovalID, "理由")
	must(t, s.SetProjectFieldLocal(ctx, "p2", "cf9", true, testNow)) // [1]
	_, err := s.SetCustomFieldLocal(ctx, "t2", "cf9", "値", testNow)  // [2]
	must(t, err)
	_, err = s.SetCustomFieldLocal(ctx, "t3", "cf9", "値", testNow) // [3]
	must(t, err)
	must(t, s.UpdateTaskLocal(ctx, "t2", map[string]any{"due_on": "2026-12-24"}, testNow)) // [4]
	must(t, s.FinishBatch(ctx, testApprovalID, [][]int{{1}, {2}, {3}, {4}}))
	sealed(t, s, testApprovalID)

	// a value alone goes alone
	if rng := excludeRange(t, s, 2); !slices.Equal(rng.All, []int{2}) {
		t.Fatalf("range of the value = %+v", rng)
	}
	rng := excludeRange(t, s, 1)
	if !slices.Equal(rng.All, []int{1, 2}) || !slices.Equal(rng.Dependent, []int{2}) || rng.Rest != 2 || len(rng.Outside) != 0 {
		t.Fatalf("range = %+v, want the field's setting [1] with the value [2] that needs it", rng)
	}
	changed, err := exclude(s, shownNow(t, s), rng)
	must(t, err)
	if changed {
		t.Fatal("changed")
	}
	rec, err := s.GetApprovalRecord(bg, testApprovalID)
	must(t, err)
	var left []int
	for _, op := range rec.Ops {
		left = append(left, op.ApprovalSeq)
	}
	if !slices.Equal(left, []int{3, 4}) {
		t.Errorf("left %v, want [3 4]", left)
	}
}

// Two entries add the same field to the two projects of a task: taking one out leaves the
// task the field by the other, taking both out (at once, or by their group) takes the
// value too.
func TestExcludeBothFieldSettingsTakesTheValue(t *testing.T) {
	s := newTestStore(t)
	bg := context.Background()
	must(t, s.UpsertProjects(bg, "w1", []asana.Project{{GID: "p0", Name: "P0"}, {GID: "p1", Name: "P1"}, {GID: "p2", Name: "P2"}}, "me"))
	must(t, s.ReplaceProjectCustomFields(bg, "p0", []asana.CustomFieldSetting{
		{CustomField: asana.CustomField{GID: "cf9", Name: "メモ", ResourceSubtype: CFText}},
	}))
	must(t, s.UpsertTasks(bg, []asana.Task{
		{GID: "t2", Name: "別のタスク", Workspace: &asana.Ref{GID: "w1"}},
		{GID: "t3", Name: "両方に", Workspace: &asana.Ref{GID: "w1"},
			Memberships: []asana.Membership{{Project: &asana.Ref{GID: "p1"}}, {Project: &asana.Ref{GID: "p2"}}}},
	}))
	ctx := asBatch(testApprovalID, "理由")
	must(t, s.SetProjectFieldLocal(ctx, "p1", "cf9", true, testNow)) // [1]
	must(t, s.SetProjectFieldLocal(ctx, "p2", "cf9", true, testNow)) // [2]
	_, err := s.SetCustomFieldLocal(ctx, "t3", "cf9", "値", testNow)  // [3]
	must(t, err)
	must(t, s.UpdateTaskLocal(ctx, "t2", map[string]any{"due_on": "2026-12-24"}, testNow)) // [4]
	must(t, s.FinishBatch(ctx, testApprovalID, [][]int{{1}, {2}, {3}, {4}}))
	sealed(t, s, testApprovalID)

	if rng := excludeRange(t, s, 1); !slices.Equal(rng.All, []int{1}) {
		t.Errorf("range of one of the two = %+v, want it alone: the task has the field by p2", rng)
	}
	rng := excludeRange(t, s, 1, 2)
	if !slices.Equal(rng.All, []int{1, 2, 3}) || !slices.Equal(rng.Dependent, []int{3}) || rng.Rest != 1 {
		t.Fatalf("range of both = %+v, want the value [3] with them", rng)
	}
}
