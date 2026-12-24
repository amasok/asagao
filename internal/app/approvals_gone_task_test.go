package app_test

import (
	"context"
	"testing"

	"github.com/amasok/asagao/internal/domain/outbox"
	"github.com/amasok/asagao/internal/store"
)

// Issue #393: an approval stopped part of the way names the task of its sent entry on both
// of its screens (the TUI's, and the read path's) after a full sync dropped the task.
func TestApprovalShowsTheSentEntryOfAGoneTask(t *testing.T) {
	e := newApvEnv(t)
	e.queue(func(ctx context.Context) error {
		if err := e.st.UpdateTaskLocal(ctx, "t1", map[string]any{"due_on": "2026-12-24"}, e.now); err != nil {
			return err
		}
		_, err := e.st.CreateTaskLocal(ctx, store.NewTask{Name: "新しいタスク", WorkspaceGID: "w1"}, e.now)
		return err
	})
	e.approve()
	ops, err := e.st.ApprovalOps(e.ctx, apvID)
	if err != nil || len(ops) != 2 {
		t.Fatalf("entries = %+v, %v", ops, err)
	}
	if err := e.st.CompleteApprovedOp(e.ctx, ops[0].ID); err != nil {
		t.Fatal(err)
	}
	if err := e.st.FailApproval(e.ctx, apvID, "断られた"); err != nil {
		t.Fatal(err)
	}
	if n, err := e.st.PruneTasks(e.ctx, map[string]bool{}); err != nil || n != 1 {
		t.Fatalf("pruned %d, %v, want t1 only", n, err)
	}
	sc, err := e.apv.Prepare(e.ctx, apvID)
	if err != nil {
		t.Fatal(err)
	}
	if len(sc.Entries) != 2 || sc.Entries[0].Op.State != outbox.StateSent || sc.Entries[0].Op.TaskName != "ログインの不具合" ||
		sc.Entries[0].Before["due_on"] != "2026-12-20" {
		t.Errorf("screen = %+v", sc.Entries)
	}
	d, err := e.apv.Show(e.ctx, apvID)
	if err != nil {
		t.Fatal(err)
	}
	if len(d.Ops) != 2 || d.Ops[0].Target.Name != "ログインの不具合" || len(d.Ops[0].Fields) != 1 {
		t.Errorf("shown = %+v", d.Ops)
	}
}
