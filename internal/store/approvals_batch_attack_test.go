package store

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/amasok/asagao/internal/audit"
	"github.com/amasok/asagao/internal/domain/approval"
)

// The attacks on a batch's approval (Issue #294 段 1): an approval half written is never
// approvable, what is not the batch's is never removed, and only the call that builds the
// batch can end it.

func bcount(t *testing.T, s *Store, q string, args ...any) int {
	t.Helper()
	var n int
	must(t, s.db.QueryRow(q, args...).Scan(&n))
	return n
}

func bApproveReq(id string) ApproveRequest {
	return ApproveRequest{ID: id, By: "user:tui", Sign: func([]byte) (string, error) { return "s", nil }}
}

// not approvable: not listed, not counted, refused by ApproveApproval.
func assertNotApprovable(t *testing.T, s *Store, id string) {
	t.Helper()
	if _, err := s.ApproveApproval(tuiCtx(), bApproveReq(id)); err == nil {
		t.Errorf("approval %s was approved", id)
	}
	items, err := s.ListApprovals(context.Background(), false)
	must(t, err)
	for _, it := range items {
		if it.ID == id {
			t.Errorf("approval %s is listed: %+v", id, it)
		}
	}
	if a, _, _ := s.ApprovalCounts(context.Background()); a != len(items) {
		t.Errorf("counted %d awaiting, listed %d", a, len(items))
	}
}

// Only the writer and the ID of the call that builds the batch can end or take it back.
func TestBatchAttackSpoofedCallers(t *testing.T) {
	s := approvalStore(t)
	buildBatch(t, s)
	web := audit.WithWho(context.Background(), audit.Who{By: "web"})
	otherWriter := approval.WithDecision(audit.WithWho(context.Background(), audit.Who{By: "mcp:y", Tool: "write_batch"}),
		approval.Queue(testApprovalID, "mcp:y", "write_batch"))
	ctxs := map[string]context.Context{
		"tui":              tuiCtx(),
		"web":              web,
		"background":       context.Background(),
		"managing":         approval.Managing(context.Background()),
		"another writer":   otherWriter,
		"another batch ID": asBatch("apv_zzzzzzzzzzzzzzzzzzzz", "x"),
	}
	for name, ctx := range ctxs {
		if err := s.FinishBatch(ctx, testApprovalID, [][]int{{1}, {2}}); err == nil {
			t.Errorf("%s: FinishBatch passed", name)
		}
		if _, err := s.AbandonApproval(ctx, testApprovalID); err == nil {
			t.Errorf("%s: AbandonApproval passed", name)
		}
	}
	if state, building, _ := approvalRow(t, s, testApprovalID); state != approval.StateAwaiting || building != approval.BuildBuilding {
		t.Fatalf("row = %s %d", state, building)
	}
	if n := len(allOps(t, s)); n != 2 {
		t.Fatalf("ops = %d", n)
	}
}

// Ending a finished or taken back batch again changes nothing: a built one stays
// approvable, a taken back one stays gone.
func TestBatchAttackFinishTwiceAndAfterAbandon(t *testing.T) {
	s := approvalStore(t)
	ctx, _ := buildBatch(t, s)
	must(t, s.FinishBatch(ctx, testApprovalID, [][]int{{1}, {2}}))
	if err := s.FinishBatch(ctx, testApprovalID, [][]int{{1}, {2}, {9}}); err == nil {
		t.Error("finished twice")
	}
	if _, err := s.AbandonApproval(ctx, testApprovalID); err != nil {
		t.Errorf("abandon of a built one: %v", err)
	}
	state, building, _ := approvalRow(t, s, testApprovalID)
	if state != approval.StateAwaiting || building != approval.BuildDone || len(allOps(t, s)) != 2 {
		t.Fatalf("a built batch was changed: %s %d, %d ops", state, building, len(allOps(t, s)))
	}

	s2 := approvalStore(t)
	ctx2, _ := buildBatch(t, s2)
	_, err := s2.AbandonApproval(ctx2, testApprovalID)
	must(t, err)
	if err := s2.FinishBatch(ctx2, testApprovalID, [][]int{{1}, {2}}); !errors.Is(err, ErrBatchGone) {
		t.Errorf("finish after abandon = %v", err)
	}
	if state, building, _ := approvalRow(t, s2, testApprovalID); state != approval.StateAbandoned || building != approval.BuildDone {
		t.Errorf("row = %s %d", state, building)
	}
	if _, err := s2.AbandonApproval(ctx2, testApprovalID); err != nil {
		t.Errorf("abandon twice: %v", err)
	}
	// nothing at all was written: an empty batch's finish is no error
	empty := asBatch("apv_eeeeeeeeeeeeeeeeeeee", "")
	if err := s2.FinishBatch(empty, "apv_eeeeeeeeeeeeeeeeeeee", nil); err != nil {
		t.Errorf("empty finish = %v", err)
	}
	if err := s2.FinishBatch(empty, "apv_eeeeeeeeeeeeeeeeeeee", [][]int{{1}}); !errors.Is(err, ErrBatchGone) {
		t.Errorf("a seq of an approval that is not there = %v", err)
	}
}

// What is not the batch's is never removed: a comment of the user on a task it creates,
// an entry of another approval that names it. The batch is left failed to be built.
func TestBatchAttackAbandonKeepsWhatIsNotItsOwn(t *testing.T) {
	cases := map[string]func(t *testing.T, s *Store, created string) func(){
		"user comment on the created task": func(t *testing.T, s *Store, g string) func() {
			_, err := s.AddCommentLocal(tuiCtx(), g, "利用者のコメント", UserRef{GID: "me"}, testNow)
			must(t, err)
			return func() {
				if n := bcount(t, s, "SELECT count(*) FROM outbox WHERE task_gid = ? AND approval_id = ''", g); n != 1 {
					t.Errorf("the user's comment entries = %d", n)
				}
			}
		},
		"another approval names the created task": func(t *testing.T, s *Store, g string) func() {
			must(t, s.SetParentLocal(asQueueBy(apvA, "mcp:y", "set_parent"), "t1", g, Position{}, testNow))
			return func() {
				if n := bcount(t, s, "SELECT count(*) FROM outbox WHERE approval_id = ?", apvA); n != 1 {
					t.Errorf("the other approval's entries = %d", n)
				}
			}
		},
		"user subtask of the created task": func(t *testing.T, s *Store, g string) func() {
			sub, err := s.CreateTaskLocal(tuiCtx(), NewTask{Name: "手元", ParentGID: g}, testNow)
			must(t, err)
			return func() {
				if _, err := s.GetTask(context.Background(), sub); err != nil {
					t.Errorf("the user's subtask: %v", err)
				}
			}
		},
	}
	for name, setup := range cases {
		t.Run(name, func(t *testing.T) {
			s := attackStore(t)
			ctx, g := buildBatch(t, s)
			check := setup(t, s, g)
			own := bcount(t, s, "SELECT count(*) FROM outbox WHERE approval_id = ?", testApprovalID)
			outside, err := s.AbandonApproval(ctx, testApprovalID)
			must(t, err)
			if len(outside) == 0 {
				t.Fatal("nothing outside was reported")
			}
			if state, building, _ := approvalRow(t, s, testApprovalID); state != approval.StateAwaiting || building != approval.BuildFailed {
				t.Fatalf("row = %s %d", state, building)
			}
			if n := bcount(t, s, "SELECT count(*) FROM outbox WHERE approval_id = ?", testApprovalID); n != own {
				t.Errorf("own entries %d → %d", own, n)
			}
			if _, err := s.GetTask(context.Background(), g); err != nil {
				t.Errorf("the created task was removed: %v", err)
			}
			check()
			must(t, s.SealApproval(context.Background(), testApprovalID, testNow))
			assertNotApprovable(t, s, testApprovalID)
		})
	}
}

// FinishBatch finding the batch left failed to be built by the sweep (something outside
// it) keeps it so (never approvable) and says it is left.
func TestBatchAttackFinishGoneWithOutside(t *testing.T) {
	s := approvalStore(t)
	ctx, g := buildBatch(t, s)
	_, err := s.CreateTaskLocal(tuiCtx(), NewTask{Name: "手元", ParentGID: g}, testNow)
	must(t, err)
	must(t, s.SealStaleApprovals(context.Background(), time.Now().Add(2*SealAfter)))
	if err := s.FinishBatch(ctx, testApprovalID, [][]int{{1}, {2}}); !errors.Is(err, ErrBatchLeft) {
		t.Fatalf("err = %v", err)
	}
	if _, building, _ := approvalRow(t, s, testApprovalID); building == approval.BuildDone {
		t.Fatal("it is approvable")
	}
	must(t, s.SealApproval(context.Background(), testApprovalID, testNow))
	assertNotApprovable(t, s, testApprovalID)
}

// A stale batch with what is not its own is not removed and never approvable.
func TestBatchAttackStaleKeepsWhatIsNotItsOwn(t *testing.T) {
	s := approvalStore(t)
	_, g := buildBatch(t, s)
	sub, err := s.CreateTaskLocal(tuiCtx(), NewTask{Name: "手元", ParentGID: g}, testNow)
	must(t, err)
	must(t, s.SealStaleApprovals(context.Background(), time.Now().Add(2*SealAfter)))
	if _, err := s.GetTask(context.Background(), sub); err != nil {
		t.Fatalf("the user's subtask: %v", err)
	}
	if state, building, _ := approvalRow(t, s, testApprovalID); state != approval.StateAwaiting || building != approval.BuildFailed {
		t.Fatalf("row = %s %d", state, building)
	}
	assertNotApprovable(t, s, testApprovalID)
	// sweeping again does not seal it into an approvable one
	must(t, s.SealStaleApprovals(context.Background(), time.Now().Add(4*SealAfter)))
	assertNotApprovable(t, s, testApprovalID)
}

// A batch half built cannot be approved even once sealed by hand, nor listed, nor counted.
func TestBatchAttackBuildingNeverApprovable(t *testing.T) {
	s := approvalStore(t)
	buildBatch(t, s)
	must(t, s.SealApproval(context.Background(), testApprovalID, testNow))
	assertNotApprovable(t, s, testApprovalID)
	// still has both its entries and its state after the refusals
	if state, building, _ := approvalRow(t, s, testApprovalID); state != approval.StateAwaiting || building != approval.BuildBuilding || len(allOps(t, s)) != 2 {
		t.Fatalf("row = %s %d, %d ops", state, building, len(allOps(t, s)))
	}
}

// The reason is kept in the approval's own row only: no other table (activity, audit,
// local activity, outbox) holds it.
func TestBatchAttackReasonOnlyInTheApprovalRow(t *testing.T) {
	s := approvalStore(t)
	const secret = "SECRETREASON-零"
	ctx := asBatch(testApprovalID, secret)
	_, err := s.CreateTaskLocal(ctx, NewTask{Name: "v1.0", WorkspaceGID: "w1", Subtype: "milestone"}, testNow)
	must(t, err)
	must(t, s.UpdateTaskLocal(ctx, "t1", map[string]any{"due_on": "2026-12-24"}, testNow))
	must(t, s.FinishBatch(ctx, testApprovalID, [][]int{{1}, {2}}))
	must(t, s.SealApproval(context.Background(), testApprovalID, testNow))
	must(t, s.DiscardApproval(tuiCtx(), testApprovalID, testNow, false))
	rows, err := s.db.Query("SELECT name FROM sqlite_master WHERE type = 'table'")
	must(t, err)
	var tables []string
	for rows.Next() {
		var n string
		must(t, rows.Scan(&n))
		tables = append(tables, n)
	}
	must(t, rows.Close())
	for _, tbl := range tables {
		if strings.HasPrefix(tbl, "sqlite_") || strings.Contains(tbl, "_fts") {
			continue
		}
		r, err := s.db.Query(`SELECT * FROM "` + tbl + `"`)
		if err != nil {
			continue
		}
		cols, _ := r.Columns()
		for r.Next() {
			vals := make([]any, len(cols))
			ptrs := make([]any, len(cols))
			for i := range vals {
				ptrs[i] = &vals[i]
			}
			if err := r.Scan(ptrs...); err != nil {
				break
			}
			for i, v := range vals {
				var str string
				switch x := v.(type) {
				case string:
					str = x
				case []byte:
					str = string(x)
				}
				if strings.Contains(str, secret) && !(tbl == "approvals" && cols[i] == "rationale") {
					t.Errorf("reason found in %s.%s", tbl, cols[i])
				}
			}
		}
		r.Close()
	}
}
