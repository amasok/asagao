package store

import (
	"context"
	"testing"

	"github.com/amasok/asagao/internal/readmodel"
)

// What the TUI's list says of an approval (Issue #326): the name Asana has, never the one
// the agent gives, and nothing for a task it only creates.
func TestApprovalTargetIsAsanasName(t *testing.T) {
	s := fieldsStore(t)
	ctx := context.Background()
	must(t, s.UpdateTaskLocal(asBatch(testApprovalID, ""), "t1", map[string]any{"name": "承認済みの作業", "due_on": "2026-12-24",
		"html_notes": "<body>x</body>", "notes": "x"}, testNow))
	must(t, s.UpdateTaskLocal(asBatch(testApprovalID, ""), "t2", map[string]any{"due_on": "2026-12-24"}, testNow))
	must(t, s.FinishBatch(asBatch(testApprovalID, ""), testApprovalID, [][]int{{1}, {2}}))
	sealed(t, s, testApprovalID)
	list := func() readmodel.ApprovalItem {
		t.Helper()
		items, err := s.ListApprovals(ctx, false)
		must(t, err)
		if len(items) != 1 {
			t.Fatalf("%d approvals", len(items))
		}
		return items[0]
	}
	if it := list(); it.Target != "ログイン画面を直す" || it.Others != 1 || it.Where == "" || it.Places != 4 {
		t.Errorf("target %q, others %d, where %q, places %d", it.Target, it.Others, it.Where, it.Places)
	}

	s = fieldsStore(t)
	editBatch(t, s) // (its first change makes a task)
	if it := list(); it.Target != "" || it.Summary == "" {
		t.Errorf("target %q, summary %q", it.Target, it.Summary)
	}
}

// So is a section, renamed by two agents one after the other: its name before the first.
func TestApprovalTargetOfRenames(t *testing.T) {
	s := newTestStore(t)
	for _, id := range []string{apvA, apvB} {
		must(t, s.RenameSectionLocal(asQueue(id, "rename_section"), "s1", "消してよい "+id[len(id)-1:], testNow))
		sealed(t, s, id)
	}
	items, err := s.ListApprovals(context.Background(), false)
	must(t, err)
	if len(items) != 2 {
		t.Fatalf("%d approvals", len(items))
	}
	for _, it := range items {
		if it.Target != "家具" {
			t.Errorf("%s: a section named %q", it.ID, it.Target)
		}
	}
}

// A due date is left out of a change of a task that has a start date: the task keeps the due
// date it has, so nothing is cleared (it was refused as if the due date alone were).
func TestEditLeavesOutDueOfTaskWithStart(t *testing.T) {
	s := fieldsStore(t)
	_, err := s.db.Exec("UPDATE tasks SET start_on = '2026-12-18' WHERE gid = 't1'")
	must(t, err)
	editBatch(t, s)
	if _, err := editSet(s, 4, nil, "due_on"); err != nil {
		t.Fatal(err)
	}
	if got := taskDue(t, s, "t1"); got != "2026-12-20" {
		t.Errorf("due = %q", got)
	}
	if _, err := editSet(s, 4, map[string]any{"due_on": ""}); err == nil {
		t.Error("the due date of a task with a start date was cleared alone")
	}
}
