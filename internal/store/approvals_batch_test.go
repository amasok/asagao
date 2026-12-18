package store

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/amasok/asagao/internal/audit"
	"github.com/amasok/asagao/internal/domain/approval"
	"github.com/amasok/asagao/internal/domain/desk"
	"github.com/amasok/asagao/internal/readmodel"
)

// A batch's approval (Issue #294 段 1, tasks.md 1.3・1.8): made being built, finished only
// with all of its entries, taken back otherwise; never approved while it is not built.

// asBatch is an agent's call (mcp:x) building batch id, with reason.
func asBatch(id, reason string) context.Context {
	ctx := audit.WithWho(context.Background(), audit.Who{By: "mcp:x", Tool: "write_batch"})
	d := approval.Queue(id, "mcp:x", "write_batch")
	d.Building, d.Rationale = true, reason
	return approval.WithDecision(ctx, d)
}

func tuiCtx() context.Context { return audit.WithWho(context.Background(), audit.Who{By: "tui"}) }

func approvalRow(t *testing.T, s *Store, id string) (state string, building int, rationale string) {
	t.Helper()
	must(t, s.db.QueryRow("SELECT state, building, rationale FROM approvals WHERE id = ?", id).Scan(&state, &building, &rationale))
	return state, building, decodeRationale(rationale)
}

// A reason keeps the characters every read strips (bidi, U+2028, tag characters): the
// screens show them as what they are (design-batch.md 4 章).
func TestRationaleKeepsWhatReadsStrip(t *testing.T) {
	s := approvalStore(t)
	reason := "期日は‮ここ 次の行 \U000E0041 \"引用\" \\"
	ctx := asBatch(testApprovalID, reason)
	must(t, s.UpdateTaskLocal(ctx, "t1", map[string]any{"due_on": "2026-12-24"}, testNow))
	rec, err := s.GetApprovalRecord(context.Background(), testApprovalID)
	must(t, err)
	if rec.Rationale != reason {
		t.Fatalf("rationale = %q", rec.Rationale)
	}
}

// The call ended (EndApproval sealed it) after taking it back failed: the sweep still
// takes it back (design-batch.md 3 章).
func TestSealedBatchLeftBeingBuiltIsTakenBack(t *testing.T) {
	s := approvalStore(t)
	buildBatch(t, s)
	must(t, s.SealApproval(context.Background(), testApprovalID, testNow))
	must(t, s.SealStaleApprovals(context.Background(), time.Now().Add(2*SealAfter)))
	if state, _, _ := approvalRow(t, s, testApprovalID); state != approval.StateAbandoned {
		t.Fatalf("state = %s", state)
	}
	if ops := allOps(t, s); len(ops) != 0 {
		t.Fatalf("ops left = %+v", ops)
	}
}

// a batch's create of a task, and a set_parent under it
func buildBatch(t *testing.T, s *Store) (ctx context.Context, created string) {
	t.Helper()
	ctx = asBatch(testApprovalID, "理由")
	g, err := s.CreateTaskLocal(ctx, NewTask{Name: "v1.0", WorkspaceGID: "w1", Subtype: "milestone"}, testNow)
	must(t, err)
	must(t, s.UpdateTaskLocal(ctx, "t1", map[string]any{"due_on": "2026-12-24"}, testNow))
	return ctx, g
}

func TestBatchApprovalIsNotApprovableWhileBuilt(t *testing.T) {
	s := approvalStore(t)
	ctx, _ := buildBatch(t, s)
	state, building, rationale := approvalRow(t, s, testApprovalID)
	if state != approval.StateAwaiting || building != approval.BuildBuilding || rationale != "理由" {
		t.Fatalf("row = %s %d %q", state, building, rationale)
	}
	must(t, s.SealApproval(context.Background(), testApprovalID, testNow))
	_, err := s.ApproveApproval(tuiCtx(), ApproveRequest{ID: testApprovalID, By: "user:tui", Sign: func([]byte) (string, error) { return "s", nil }})
	if !errors.Is(err, ErrApprovalNotReady) {
		t.Fatalf("approve while built = %v", err)
	}
	items, err := s.ListApprovals(context.Background(), true)
	must(t, err)
	if len(items) != 0 {
		t.Fatalf("listed = %+v", items)
	}
	if a, _, _ := s.ApprovalCounts(context.Background()); a != 0 {
		t.Fatalf("counted %d", a)
	}
	must(t, s.FinishBatch(ctx, testApprovalID, [][]int{{1}, {2}}))
	if _, building, _ := approvalRow(t, s, testApprovalID); building != approval.BuildDone {
		t.Fatalf("building = %d", building)
	}
	rec, err := s.GetApprovalRecord(context.Background(), testApprovalID)
	must(t, err)
	if rec.Edits.InputOf(1) != 1 || rec.Edits.InputOf(2) != 2 {
		t.Fatalf("input_n = %v", rec.Edits.InputN)
	}
}

// An entry a later write of the batch dropped (set the field back, moved the task back)
// is only left out of input_n: the batch is finished.
func TestFinishBatchLeavesOutWhatALaterWriteDropped(t *testing.T) {
	s := approvalStore(t)
	ctx, _ := buildBatch(t, s)
	must(t, s.FinishBatch(ctx, testApprovalID, [][]int{{1}, {2}, {3}}))
	if state, building, _ := approvalRow(t, s, testApprovalID); state != approval.StateAwaiting || building != approval.BuildDone {
		t.Fatalf("row = %s %d", state, building)
	}
	rec, err := s.GetApprovalRecord(context.Background(), testApprovalID)
	must(t, err)
	if rec.Edits.InputOf(1) != 1 || rec.Edits.InputOf(2) != 2 || rec.Edits.InputOf(3) != 0 {
		t.Fatalf("input_n = %v", rec.Edits.InputN)
	}
}

// FinishBatch finds the batch taken back meanwhile (by the sweep, design.md 7 章 2e).
func TestFinishBatchFindsTheBatchTakenBack(t *testing.T) {
	s := approvalStore(t)
	ctx, g := buildBatch(t, s)
	must(t, s.SealStaleApprovals(context.Background(), time.Now().Add(2*SealAfter)))
	err := s.FinishBatch(ctx, testApprovalID, [][]int{{1}, {2}})
	if !errors.Is(err, ErrBatchGone) {
		t.Fatalf("err = %v", err)
	}
	if state, _, _ := approvalRow(t, s, testApprovalID); state != approval.StateAbandoned {
		t.Fatalf("state = %s", state)
	}
	if ops := allOps(t, s); len(ops) != 0 {
		t.Fatalf("ops left = %+v", ops)
	}
	if _, err := s.GetTask(context.Background(), g); err == nil {
		t.Fatal("the created task is left")
	}
}

// Another call (another ID, or another writer) cannot finish nor take back the batch.
func TestBatchOnlyItsOwnCall(t *testing.T) {
	s := approvalStore(t)
	buildBatch(t, s)
	other := asBatch("apv_zzzzzzzzzzzzzzzzzzzz", "")
	if err := s.FinishBatch(other, testApprovalID, [][]int{{1}}); err == nil {
		t.Error("another call finished it")
	}
	if _, err := s.AbandonApproval(other, testApprovalID); err == nil {
		t.Error("another call took it back")
	}
	if _, err := s.AbandonApproval(tuiCtx(), testApprovalID); err == nil {
		t.Error("the TUI took it back")
	}
	if state, building, _ := approvalRow(t, s, testApprovalID); state != approval.StateAwaiting || building != approval.BuildBuilding {
		t.Fatalf("row = %s %d", state, building)
	}
}

// Taking back a batch the user added a local subtask under removes nothing: it is left
// failed to be built, never approved (design.md 7 章 2d).
func TestAbandonLeavesWhatIsNotItsOwn(t *testing.T) {
	s := approvalStore(t)
	ctx, g := buildBatch(t, s)
	sub, err := s.CreateTaskLocal(tuiCtx(), NewTask{Name: "文言の確認", ParentGID: g}, testNow)
	must(t, err)
	outside, err := s.AbandonApproval(ctx, testApprovalID)
	must(t, err)
	if len(outside) == 0 || outside[0].GID != sub || outside[0].Name != "文言の確認" {
		t.Fatalf("outside = %+v", outside)
	}
	if state, building, _ := approvalRow(t, s, testApprovalID); state != approval.StateAwaiting || building != approval.BuildFailed {
		t.Fatalf("row = %s %d", state, building)
	}
	if _, err := s.GetTask(context.Background(), sub); err != nil {
		t.Fatalf("the user's subtask: %v", err)
	}
	// the call writing on is refused
	if err := s.UpdateTaskLocal(ctx, "t1", map[string]any{"name": "x"}, testNow); !errors.Is(err, approval.ErrSealed) {
		t.Fatalf("a write on = %v", err)
	}
	items, err := s.ListApprovals(context.Background(), true)
	must(t, err)
	if len(items) != 1 || items[0].State != approval.StateBuildFailed {
		t.Fatalf("list --all = %+v", items)
	}
	if items, _ := s.ListApprovals(context.Background(), false); len(items) != 0 {
		t.Fatalf("list = %+v", items)
	}
	// finishing it, or taking it back again, says it is left (another process may have
	// marked it so)
	if err := s.FinishBatch(ctx, testApprovalID, [][]int{{1}, {2}}); !errors.Is(err, ErrBatchLeft) {
		t.Fatalf("finish = %v", err)
	}
	if again, err := s.AbandonApproval(ctx, testApprovalID); err != nil || len(again) == 0 {
		t.Fatalf("abandon again = %+v, %v", again, err)
	}
	// the user discards it, with the subtask
	must(t, s.DiscardApproval(tuiCtx(), testApprovalID, testNow, false))
	items, err = s.ListApprovals(context.Background(), true)
	must(t, err)
	if len(items) != 1 || items[0].State != approval.StateDiscarded {
		t.Fatalf("list --all after discard = %+v", items)
	}
}

// A batch left being built (the process stopped) is taken back once stale, not sealed,
// with no activity row; an ID taken back is never made again.
func TestStaleBatchIsTakenBack(t *testing.T) {
	s := approvalStore(t)
	buildBatch(t, s)
	before := activityCount(t, s)
	must(t, s.SealStaleApprovals(context.Background(), time.Now().Add(2*SealAfter)))
	if state, _, _ := approvalRow(t, s, testApprovalID); state != approval.StateAbandoned {
		t.Fatalf("state = %s", state)
	}
	if ops := allOps(t, s); len(ops) != 0 {
		t.Fatalf("ops left = %+v", ops)
	}
	if n := activityCount(t, s); n != before {
		t.Fatalf("activity rows %d → %d", before, n)
	}
	if _, err := s.CreateTaskLocal(asBatch(testApprovalID, ""), NewTask{Name: "again", WorkspaceGID: "w1"}, testNow); !errors.Is(err, approval.ErrSealed) {
		t.Fatalf("made again = %v", err)
	}
}

func activityCount(t *testing.T, s *Store) int {
	t.Helper()
	var n int
	must(t, s.db.QueryRow("SELECT count(*) FROM desk_activity WHERE approval_id <> ''").Scan(&n))
	return n
}

// An approval's activity row says it was changed by a person, and nothing of what.
func TestApprovalRowSaysEdited(t *testing.T) {
	s := approvalStore(t)
	ctx := asQueue(testApprovalID, "update_task")
	must(t, s.UpdateTaskLocal(ctx, "t1", map[string]any{"due_on": "2026-12-24"}, testNow))
	must(t, s.SealApproval(context.Background(), testApprovalID, testNow))
	_, err := s.db.Exec("UPDATE approvals SET edited_by = 'user:tui' WHERE id = ?", testApprovalID)
	must(t, err)
	must(t, s.DiscardApproval(tuiCtx(), testApprovalID, testNow, false))
	page, err := s.DeskActivityAfter(context.Background(), 0, 100)
	must(t, err)
	var got []readmodel.DeskActivity
	for _, a := range page.Rows {
		if a.Action == string(desk.ActionApprovalRejected) {
			got = append(got, a)
		}
	}
	if len(got) != 1 || !got[0].Edited {
		t.Fatalf("rows = %+v", got)
	}
}
