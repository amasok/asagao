package app_test

import (
	"context"
	"testing"

	"github.com/amasok/asagao/internal/app"
	"github.com/amasok/asagao/internal/audit"
	"github.com/amasok/asagao/internal/domain/approval"
)

// web_path of list and show follows the approval's state (Issue #247 段 4, design.md 5 章):
// /a/<ID> while asagao web may approve it (awaiting, held, failed), "" otherwise.
func TestAttackWebPathFollowsTheState(t *testing.T) {
	for st, want := range map[approval.State]bool{
		approval.StateAwaiting:  true,
		approval.StateHeld:      true,
		approval.StateFailed:    true,
		approval.StateSending:   false,
		approval.StateDone:      false,
		approval.StateDiscarded: false,
	} {
		t.Run(string(st), func(t *testing.T) {
			e := newApvEnv(t)
			ctx := audit.WithWho(context.Background(), audit.Who{By: "mcp:x", Tool: "update_task"})
			ctx = approval.WithDecision(ctx, approval.Queue(apvID, "mcp:x", "update_task"))
			if err := e.st.UpdateTaskLocal(ctx, "t1", map[string]any{"due_on": "2026-12-24"}, e.now); err != nil {
				t.Fatal(err)
			}
			if _, err := e.db().Exec(`UPDATE approvals SET state = ? WHERE id = ?`, st, apvID); err != nil {
				t.Fatal(err)
			}
			reads := &app.Approvals{Store: e.st, Clock: e.apv.Clock}
			items, err := reads.List(context.Background(), true)
			if err != nil || len(items) != 1 {
				t.Fatalf("list: %+v, %v", items, err)
			}
			d, err := reads.Show(context.Background(), apvID)
			if err != nil {
				t.Fatal(err)
			}
			wantPath := ""
			if want {
				wantPath = "/a/" + apvID
			}
			if items[0].WebPath != wantPath || d.WebPath != wantPath {
				t.Errorf("state %s: list %q, show %q, want %q", st, items[0].WebPath, d.WebPath, wantPath)
			}
		})
	}
}
