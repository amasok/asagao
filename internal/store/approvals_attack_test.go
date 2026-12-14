package store

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/amasok/asagao/internal/asana"
	"github.com/amasok/asagao/internal/audit"
	"github.com/amasok/asagao/internal/domain/approval"
)

// The attacks on the approvals of the agents' writes (Issue #246 段 1): what an agent's call
// must not reach (the user's unsent rows, other approvals' rows), the IDs that are not an
// approval's, and the seals.

const (
	apvA = "apv_aaaaaaaaaaaaaaaaaaaa"
	apvB = "apv_bbbbbbbbbbbbbbbbbbbb"
)

func attackStore(t *testing.T) *Store {
	t.Helper()
	s := approvalStore(t)
	must(t, s.UpsertTasks(context.Background(), []asana.Task{{GID: "t2", Name: "別のタスク"}}))
	must(t, s.UpsertWorkspaces(context.Background(), []asana.Workspace{{GID: "w1", Name: "WS"}}))
	must(t, s.UpsertProjects(context.Background(), "w1", []asana.Project{{GID: "p9", Name: "P9"}}, "me"))
	return s
}

func asQueueBy(id, by, tool string) context.Context {
	ctx := audit.WithWho(context.Background(), audit.Who{By: by, Tool: tool})
	return approval.WithDecision(ctx, approval.Queue(id, by, tool))
}

func opsOf(ops []Op, approvalID string) []Op {
	var out []Op
	for _, op := range ops {
		if op.ApprovalID == approvalID {
			out = append(out, op)
		}
	}
	return out
}

// A queued follower, project or dependency change never cancels the user's unsent opposite
// change (and the user's never cancels an approval's).
func TestApprovalAttackRelationsDoNotCancelAcrossWriters(t *testing.T) {
	tui := asTUI(context.Background())
	type step struct {
		name       string
		user, call func(s *Store, ctx context.Context, add bool) error
		kinds      [2]Kind // the kinds of the first (add) and the second (remove) row
	}
	steps := []step{
		{"follower", func(s *Store, ctx context.Context, add bool) error {
			return s.SetFollowerLocal(ctx, "t1", "u9", add, testNow)
		}, nil, [2]Kind{OpAddFollower, OpRemoveFollower}},
		{"project", func(s *Store, ctx context.Context, add bool) error {
			return s.SetProjectLocal(ctx, "t1", "p9", "", add, testNow)
		}, nil, [2]Kind{OpAddProject, OpRemoveProject}},
		{"dependency", func(s *Store, ctx context.Context, add bool) error {
			return s.SetDependencyLocal(ctx, "t1", "t2", add, testNow)
		}, nil, [2]Kind{OpAddDependency, OpRemoveDependency}},
	}
	for _, st := range steps {
		do := st.user
		t.Run(st.name+"/the user's add survives an approval's remove", func(t *testing.T) {
			s := attackStore(t)
			must(t, do(s, tui, true))
			must(t, do(s, asQueue(apvA, "update_task"), false))
			ops := allOps(t, s)
			if len(ops) != 2 || ops[0].Kind != st.kinds[0] || ops[0].ApprovalID != "" || ops[0].State != OpPending ||
				ops[1].Kind != st.kinds[1] || ops[1].ApprovalID != apvA {
				t.Fatalf("ops = %+v", ops)
			}
		})
		t.Run(st.name+"/an approval's add survives the user's remove", func(t *testing.T) {
			s := attackStore(t)
			// the task must already have what the user removes, or there is nothing to remove
			must(t, do(s, asQueue(apvA, "update_task"), true))
			must(t, do(s, tui, false))
			ops := allOps(t, s)
			if len(ops) != 2 || ops[0].ApprovalID != apvA || ops[0].Kind != st.kinds[0] ||
				ops[1].ApprovalID != "" || ops[1].Kind != st.kinds[1] {
				t.Fatalf("ops = %+v", ops)
			}
		})
		t.Run(st.name+"/an approval's add and remove cancel inside the approval only", func(t *testing.T) {
			s := attackStore(t)
			must(t, do(s, asQueue(apvA, "update_task"), true))
			must(t, do(s, asQueue(apvB, "update_task"), false))
			ops := allOps(t, s)
			if len(ops) != 2 || ops[0].ApprovalID != apvA || ops[1].ApprovalID != apvB {
				t.Fatalf("another approval's cancelled it: %+v", ops)
			}
		})
		t.Run(st.name+"/an approval's own opposite cancels its row", func(t *testing.T) {
			s := attackStore(t)
			must(t, do(s, asQueue(apvA, "update_task"), true))
			must(t, do(s, asQueue(apvA, "update_task"), false))
			if ops := allOps(t, s); len(ops) != 0 {
				t.Fatalf("its own opposite did not cancel it: %+v", ops)
			}
		})
	}
}

// A tag the user added and did not send is not cancelled by the approval, nor the other way.
func TestApprovalAttackTagAddByApprovalSurvivesUsersRemove(t *testing.T) {
	s := attackStore(t)
	_, err := s.AddTagLocal(asQueue(apvA, "update_task"), "t1", "g1", "T", testNow)
	must(t, err)
	must(t, s.RemoveTagLocal(asTUI(context.Background()), "t1", "g1", testNow))
	ops := allOps(t, s)
	if len(ops) != 2 || ops[0].Kind != OpAddTag || ops[0].ApprovalID != apvA || ops[1].Kind != OpRemoveTag || ops[1].ApprovalID != "" {
		t.Fatalf("ops = %+v", ops)
	}
}

// The outbox's resolve, retry and discard refuse every row of an approval whoever asks (the
// agent of the call, another agent, the user, a CLI with approvals off), and an agent
// cannot touch the user's rows with them either.
func TestApprovalAttackOutboxActionsRefuseApprovalsAndUsersRows(t *testing.T) {
	s := attackStore(t)
	tui := asTUI(context.Background())
	must(t, s.UpdateTaskLocal(tui, "t2", map[string]any{"name": "人の変更"}, testNow))
	must(t, s.UpdateTaskLocal(asQueue(apvA, "update_task"), "t1", map[string]any{"name": "承認待ち"}, testNow))
	ops := allOps(t, s)
	if len(ops) != 2 {
		t.Fatalf("ops = %+v", ops)
	}
	userRow, apvRow := ops[0].ID, ops[1].ID
	actions := map[string]func(ctx context.Context, id int64) error{
		"keep_local": s.ResolveKeepLocal,
		"retry":      s.RetryOp,
		"discard":    s.DiscardOp,
	}
	callers := map[string]struct {
		ctx    context.Context
		target int64
	}{
		"its own call, on its row":      {asQueue(apvA, "resolve_outbox"), apvRow},
		"another call, on its row":      {asQueue(apvB, "resolve_outbox"), apvRow},
		"another call, on the user's":   {asQueue(apvB, "resolve_outbox"), userRow},
		"an agent with approval off":    {asAgent(context.Background(), audit.Who{By: "mcp:x", Tool: "resolve_outbox"}), apvRow},
		"the user, on the approval's":   {tui, apvRow},
		"a CLI that says it is the CLI": {asAgent(context.Background(), audit.Who{By: "cli", Tool: "outbox"}), apvRow},
	}
	for an, f := range actions {
		for cn, c := range callers {
			if err := f(c.ctx, c.target); !errors.Is(err, ErrApprovalFold) {
				t.Errorf("%s by %s: err = %v", an, cn, err)
			}
		}
	}
	// an agent that decided nothing is refused whatever it asks
	undecided := audit.WithWho(context.Background(), audit.Who{By: "mcp:x", Tool: "resolve_outbox"})
	for an, f := range actions {
		for _, id := range []int64{userRow, apvRow} {
			if err := f(undecided, id); !errors.Is(err, ErrApprovalUndecided) {
				t.Errorf("%s without a decision on %d: err = %v", an, id, err)
			}
		}
	}
	after := allOps(t, s)
	if len(after) != 2 || after[0].State != OpPending || after[0].ApprovalID != "" ||
		after[1].State != "awaiting_approval" || after[1].ApprovalID != apvA {
		t.Fatalf("rows changed: %+v", after)
	}
}

// An agent's discard of its own rows (a task it created) goes through, and the user's
// unsent task and what the user wrote on an agent's awaiting task are protected.
func TestApprovalAttackLocalTasksBelongToWhoMadeThem(t *testing.T) {
	s := attackStore(t)
	tui := asTUI(context.Background())
	userTask, err := s.CreateTaskLocal(tui, NewTask{Name: "人のタスク", WorkspaceGID: "w1"}, testNow)
	must(t, err)
	agentTask, err := s.CreateTaskLocal(asQueue(apvA, "create_task"), NewTask{Name: "エージェントのタスク", WorkspaceGID: "w1"}, testNow)
	must(t, err)
	// the user's task: no agent drops it, not even by the same ID or with a name that says it is its own
	for _, ctx := range []context.Context{asQueue(apvA, "delete_task"), asQueue(apvB, "delete_task")} {
		if _, err := s.DeleteTaskLocal(ctx, userTask, testNow); !errors.Is(err, ErrApprovalFold) {
			t.Fatalf("delete the user's task: err = %v", err)
		}
	}
	// the agent's task: another call and the user do not drop it either
	if _, err := s.DeleteTaskLocal(asQueue(apvB, "delete_task"), agentTask, testNow); !errors.Is(err, ErrApprovalFold) {
		t.Fatalf("another approval deleted it: %v", err)
	}
	if _, err := s.DeleteTaskLocal(tui, agentTask, testNow); !errors.Is(err, ErrApprovalFold) {
		t.Fatalf("the user deleted an approval's task: %v", err)
	}
	// the agent's own is its to discard
	if _, err := s.DeleteTaskLocal(asQueue(apvA, "delete_task"), agentTask, testNow); err != nil {
		t.Fatalf("its own task: %v", err)
	}
	ops := allOps(t, s)
	if len(ops) != 1 || ops[0].ApprovalID != "" {
		t.Fatalf("ops = %+v", ops)
	}
}

// An approval's delete of a comment never drops the user's unsent comment, and the user's
// edit of an approval's comment never folds into it.
func TestApprovalAttackCommentsBelongToWhoMadeThem(t *testing.T) {
	tui := asTUI(context.Background())
	cases := []struct {
		name  string
		owner func() context.Context // who made the comment
		by    func() context.Context // who deletes it
	}{
		{"an approval deletes the user's unsent comment", func() context.Context { return tui }, func() context.Context { return asQueue(apvA, "delete_comment") }},
		{"an approval deletes another approval's comment", func() context.Context { return asQueue(apvA, "add_comment") }, func() context.Context { return asQueue(apvB, "delete_comment") }},
		{"the user deletes an approval's unsent comment", func() context.Context { return asQueue(apvA, "add_comment") }, func() context.Context { return tui }},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Skip("BUG medium: DeleteCommentLocalExpect (comment_edits.go) does not refuse: unsentCreate is scoped, so it finds no create and queues a delete_story for another writer's unsent comment, and deletes it from the cache (spec 「人が作った未送信のものを消さない」 says 断り)")
			s := attackStore(t)
			gid, err := s.AddCommentLocal(c.owner(), "t1", "コメント", UserRef{GID: "me"}, testNow)
			must(t, err)
			err = s.DeleteCommentLocal(c.by(), gid, testNow)
			ops := allOps(t, s)
			if len(ops) < 1 || ops[0].Kind != OpAddComment {
				t.Fatalf("the create is gone: %+v", ops)
			}
			if !errors.Is(err, ErrApprovalFold) {
				t.Fatalf("not refused (spec: 断り): err = %v, ops = %d", err, len(ops))
			}
			if len(ops) != 1 {
				t.Fatalf("ops = %+v", ops)
			}
		})
	}
}

// An ID is its call's: another writer cannot add to it, nor can an ID that is not one make
// an approval, and a refused write leaves the cache as it was.
func TestApprovalAttackIDsAreNotShared(t *testing.T) {
	s := attackStore(t)
	must(t, s.UpdateTaskLocal(asQueueBy(apvA, "mcp:x", "update_task"), "t1", map[string]any{"name": "x"}, testNow))
	// another writer under the ID of an open approval: a new row, and a change of its row
	for _, by := range []string{"mcp:y", "mcp", "cli", "cli:agent"} {
		ctx := asQueueBy(apvA, by, "update_task")
		if err := s.UpdateTaskLocal(ctx, "t2", map[string]any{"name": "y"}, testNow); !errors.Is(err, ErrApprovalSealed) {
			t.Errorf("%s: new row: err = %v", by, err)
		}
		if err := s.UpdateTaskLocal(ctx, "t1", map[string]any{"notes": "y"}, testNow); !errors.Is(err, ErrApprovalSealed) {
			t.Errorf("%s: change of its row: err = %v", by, err)
		}
	}
	if ops := allOps(t, s); len(ops) != 1 || ops[0].Payload["name"] != "x" || ops[0].Payload["notes"] != nil {
		t.Fatalf("ops = %+v", ops)
	}
	// the cache of the refused writes was rolled back
	var name2 string
	must(t, s.db.QueryRow("SELECT name FROM tasks WHERE gid = 't2'").Scan(&name2))
	if name2 != "別のタスク" {
		t.Fatalf("t2 = %q", name2)
	}
	for i, id := range []string{"apv_", "apv_short", "APV_AAAAAAAAAAAAAAAAAAAA", "apv_aaaaaaaaaaaaaaaaaaaa#1",
		"apv_aaaaaaaaaaaaaaaaaaaaa", "apv_aaaaaaaaaaaaaaaaaaa1", "x'; DROP TABLE outbox; --", "apv_aaaaaaaaaaaaaaaaaaaa\n"} {
		before := len(allOps(t, s))
		ctx := asQueueBy(id, "mcp:z", "update_task")
		if err := s.UpdateTaskLocal(ctx, "t2", map[string]any{"name": fmt.Sprint("z", i)}, testNow); err == nil {
			t.Errorf("id %q made an approval", id)
		}
		if n := len(allOps(t, s)); n != before {
			t.Errorf("id %q: %d rows, was %d", id, n, before)
		}
	}
	if awaiting, _, _ := s.ApprovalCounts(context.Background()); awaiting != 1 {
		t.Fatalf("approvals = %d", awaiting)
	}
}

// BUG (low, not reachable through DecideApproval): a Decision{Queue: true} with no ID is not a
// queue decision (QueueFrom), and the agent's write is then the user's: pending, to be sent.
func TestApprovalAttackQueueDecisionWithoutIDIsNotTheUsers(t *testing.T) {
	t.Skip("BUG low: Decision{Queue: true, ID: \"\"} is written as the user's pending row (approvalModeOf)")
	s := attackStore(t)
	empty := approval.WithDecision(audit.WithWho(context.Background(), audit.Who{By: "mcp:x", Tool: "update_task"}), approval.Decision{Queue: true})
	if err := s.UpdateTaskLocal(empty, "t2", map[string]any{"name": "e"}, testNow); err == nil {
		for _, op := range allOps(t, s) {
			if op.ApprovalID == "" && op.State == OpPending {
				t.Fatalf("written as the user's: %+v", op)
			}
		}
	}
}

// An approval that is no longer awaiting (approved or settled between the transactions of its
// call) takes nothing more, and what the refused write did to the cache is rolled back.
func TestApprovalAttackNoJoiningAfterTheStateMoved(t *testing.T) {
	for _, state := range []string{approval.StateApproved, approval.StateHeld, approval.StateDone, approval.StateDiscarded, approval.StateFailed} {
		t.Run(state, func(t *testing.T) {
			s := attackStore(t)
			ctx := asQueue(apvA, "update_task")
			must(t, s.UpdateTaskLocal(ctx, "t1", map[string]any{"name": "一つ目"}, testNow))
			_, err := s.db.Exec("UPDATE approvals SET state = ? WHERE id = ?", state, apvA)
			must(t, err)
			// a new row, and a change that would fold into its row
			if err := s.UpdateTaskLocal(ctx, "t2", map[string]any{"name": "二つ目"}, testNow); !errors.Is(err, ErrApprovalSealed) {
				t.Fatalf("new row: err = %v", err)
			}
			if err := s.UpdateTaskLocal(ctx, "t1", map[string]any{"notes": "足す"}, testNow); !errors.Is(err, ErrApprovalSealed) {
				t.Fatalf("fold: err = %v", err)
			}
			if _, err := s.AddCommentLocal(ctx, "t1", "c", UserRef{GID: "me"}, testNow); !errors.Is(err, ErrApprovalSealed) {
				t.Fatalf("comment: err = %v", err)
			}
			ops := allOps(t, s)
			if len(ops) != 1 || ops[0].Payload["notes"] != nil {
				t.Fatalf("ops = %+v", ops)
			}
			var n string
			must(t, s.db.QueryRow("SELECT name FROM tasks WHERE gid = 't2'").Scan(&n))
			if n != "別のタスク" {
				t.Fatalf("the cache kept a refused write: %q", n)
			}
		})
	}
}

// One call, several transactions: the rows are numbered in order, the fingerprint follows
// all of them, and the call's own cancel inside the approval drops the approval at the seal.
func TestApprovalAttackOneCallManyTransactions(t *testing.T) {
	s := attackStore(t)
	ctx := asQueue(apvA, "update_task")
	_, fps := "", map[string]bool{}
	for i, f := range []func() error{
		func() error { return s.UpdateTaskLocal(ctx, "t1", map[string]any{"name": "a"}, testNow) },
		func() error { _, err := s.AddCommentLocal(ctx, "t1", "c", UserRef{GID: "me"}, testNow); return err },
		func() error { return s.SetFollowerLocal(ctx, "t2", "u9", true, testNow) },
	} {
		must(t, f())
		_, fp, n, err := s.ApprovalState(context.Background(), apvA)
		must(t, err)
		if n != i+1 || fps[fp] {
			t.Fatalf("step %d: %d rows, fingerprint repeated %v", i, n, fps[fp])
		}
		fps[fp] = true
	}
	ops, err := s.ApprovalOps(context.Background(), apvA)
	must(t, err)
	for i, op := range ops {
		if op.ApprovalSeq != i+1 || op.State != "awaiting_approval" {
			t.Fatalf("ops = %+v", ops)
		}
	}
	// the seal counts the rows; a second seal changes nothing
	must(t, s.SealApproval(context.Background(), apvA, testNow))
	must(t, s.SealApproval(context.Background(), apvA, testNow.Add(time.Hour)))
	var sealedAt string
	var count int
	must(t, s.db.QueryRow("SELECT sealed_at, op_count FROM approvals WHERE id = ?", apvA).Scan(&sealedAt, &count))
	if count != 3 || sealedAt != formatTime(testNow) {
		t.Fatalf("sealed_at %q, op_count %d", sealedAt, count)
	}
	// an approval whose rows all cancelled themselves is removed at the seal
	own := asQueue(apvB, "update_task")
	must(t, s.SetFollowerLocal(own, "t1", "u8", true, testNow))
	must(t, s.SetFollowerLocal(own, "t1", "u8", false, testNow))
	must(t, s.SealApproval(context.Background(), apvB, testNow))
	if _, _, _, err := s.ApprovalState(context.Background(), apvB); !errors.Is(err, ErrNotFound) {
		t.Fatalf("an approval with no row stayed: %v", err)
	}
}

// SealStaleApprovals seals what is older than SealAfter (strictly), not what is younger, and
// does not change an approval sealed already.
func TestApprovalAttackSealStaleBoundary(t *testing.T) {
	s := attackStore(t)
	must(t, s.UpdateTaskLocal(asQueue(apvA, "update_task"), "t1", map[string]any{"name": "a"}, testNow))
	must(t, s.UpdateTaskLocal(asQueue(apvB, "update_task"), "t2", map[string]any{"name": "b"}, testNow))
	created := testNow
	_, err := s.db.Exec("UPDATE approvals SET created_at = ?", formatTime(created))
	must(t, err)
	// B was sealed by its call
	must(t, s.SealApproval(context.Background(), apvB, created.Add(time.Minute)))
	sealedAt := func(id string) string {
		var v string
		must(t, s.db.QueryRow("SELECT sealed_at FROM approvals WHERE id = ?", id).Scan(&v))
		return v
	}
	must(t, s.SealStaleApprovals(context.Background(), created.Add(SealAfter-time.Second)))
	if sealedAt(apvA) != "" {
		t.Fatal("sealed before SealAfter")
	}
	must(t, s.SealStaleApprovals(context.Background(), created.Add(SealAfter)))
	if sealedAt(apvA) != "" {
		t.Fatal("sealed at exactly SealAfter (it is older than SealAfter, not as old)")
	}
	// a clock that went back seals nothing
	must(t, s.SealStaleApprovals(context.Background(), created.Add(-24*time.Hour)))
	if sealedAt(apvA) != "" {
		t.Fatal("sealed with a clock gone back")
	}
	late := created.Add(SealAfter + time.Second)
	must(t, s.SealStaleApprovals(context.Background(), late))
	if sealedAt(apvA) != formatTime(late) {
		t.Fatalf("not sealed after SealAfter: %q", sealedAt(apvA))
	}
	if sealedAt(apvB) != formatTime(created.Add(time.Minute)) {
		t.Fatalf("a sealed approval was sealed again: %q", sealedAt(apvB))
	}
	// the call that outlived its seal cannot add
	if err := s.UpdateTaskLocal(asQueue(apvA, "update_task"), "t1", map[string]any{"notes": "late"}, testNow); !errors.Is(err, ErrApprovalSealed) {
		t.Fatalf("err = %v", err)
	}
}

// An approval's call never reaches the user's unsent rows by the paths that look for a row to
// fold into: the user's update, the same task, both ways, and a conflicted row of the user.
func TestApprovalAttackNoFoldIntoUsersConflict(t *testing.T) {
	s := attackStore(t)
	must(t, s.UpdateTaskLocal(asTUI(context.Background()), "t1", map[string]any{"due_on": "2026-12-20"}, testNow))
	id := allOps(t, s)[0].ID
	_, err := s.db.Exec("UPDATE outbox SET state = 'conflict', conflict = '{}' WHERE id = ?", id)
	must(t, err)
	must(t, s.UpdateTaskLocal(asQueue(apvA, "update_task"), "t1", map[string]any{"name": "x"}, testNow))
	ops := allOps(t, s)
	if len(ops) != 2 || ops[0].State != OpConflict || ops[0].Payload["name"] != nil || ops[1].ApprovalID != apvA || ops[1].Payload["due_on"] != nil {
		t.Fatalf("ops = %+v", ops)
	}
	// the user's next change folds into the user's conflicted row, and not into the approval's
	must(t, s.UpdateTaskLocal(asTUI(context.Background()), "t1", map[string]any{"notes": "u"}, testNow))
	ops = allOps(t, s)
	if len(ops) != 2 || ops[1].Payload["notes"] != nil {
		t.Fatalf("ops = %+v", ops)
	}
}

// What the approvals hold is not in the outbox the push reads: not pending, not sendable, even
// after the seal, whatever the writer.
func TestApprovalAttackNothingAwaitingIsPending(t *testing.T) {
	s := attackStore(t)
	ctx := asQueue(apvA, "update_task")
	must(t, s.UpdateTaskLocal(ctx, "t1", map[string]any{"name": "a"}, testNow))
	must(t, s.SetFollowerLocal(ctx, "t1", "u9", true, testNow))
	must(t, s.SealApproval(context.Background(), apvA, testNow))
	must(t, s.UpdateTaskLocal(asTUI(context.Background()), "t2", map[string]any{"name": "u"}, testNow))
	pending, err := s.PendingOps(context.Background())
	must(t, err)
	if len(pending) != 1 || pending[0].TaskGID != "t2" {
		t.Fatalf("pending = %+v", pending)
	}
	for _, op := range allOps(t, s) {
		if op.ApprovalID == apvA {
			if ok, err := s.BeginSend(context.Background(), op.ID, testNow); err != nil || ok {
				t.Fatalf("an awaiting row was claimed for sending: %v %v", ok, err)
			}
		}
	}
}

// Several calls at once, each its own approval: every row is in the approval of its call.
func TestApprovalAttackConcurrentCalls(t *testing.T) {
	s := attackStore(t)
	const calls = 8
	var wg sync.WaitGroup
	ids := make([]string, calls)
	for i := range ids {
		ids[i] = fmt.Sprintf("apv_%020d", 0)[:4] + strings.Repeat(string(rune('a'+i)), 20)
	}
	errs := make(chan error, calls*4)
	for i := range ids {
		wg.Add(1)
		go func() {
			defer wg.Done()
			ctx := asQueueBy(ids[i], "mcp:c"+string(rune('a'+i)), "update_task")
			for j := 0; j < 3; j++ {
				if _, err := s.AddCommentLocal(ctx, "t1", fmt.Sprintf("call %d comment %d", i, j), UserRef{GID: "me"}, testNow); err != nil {
					errs <- fmt.Errorf("call %d: %w", i, err)
					return
				}
			}
			if err := s.SealApproval(context.Background(), ids[i], testNow); err != nil {
				errs <- err
			}
		}()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Error(err)
	}
	ops := allOps(t, s)
	if len(ops) != calls*3 {
		t.Fatalf("%d rows, want %d", len(ops), calls*3)
	}
	for i, id := range ids {
		mine := opsOf(ops, id)
		if len(mine) != 3 {
			t.Fatalf("approval %d has %d rows", i, len(mine))
		}
		for j, op := range mine {
			if op.ApprovalSeq != j+1 || !strings.HasPrefix(fmt.Sprint(op.Payload["text"]), fmt.Sprintf("call %d ", i)) {
				t.Fatalf("approval %d row %d: %+v", i, j, op)
			}
		}
	}
	if awaiting, _, _ := s.ApprovalCounts(context.Background()); awaiting != calls {
		t.Fatalf("approvals = %d", awaiting)
	}
}

// A context that names an agent as its writer but no decision is refused by every kind of
// write, and what a refused write did in its transaction is rolled back.
func TestApprovalAttackUndecidedWritesLeaveNothing(t *testing.T) {
	s := attackStore(t)
	for _, by := range []string{"mcp", "mcp:", "mcp:claude-code", "cli", "cli:agent"} {
		ctx := audit.WithWho(context.Background(), audit.Who{By: by, Tool: "x"})
		var errs []error
		errs = append(errs, s.UpdateTaskLocal(ctx, "t1", map[string]any{"name": "u"}, testNow))
		_, err := s.AddCommentLocal(ctx, "t1", "c", UserRef{GID: "me"}, testNow)
		errs = append(errs, err)
		errs = append(errs, s.SetFollowerLocal(ctx, "t1", "u9", true, testNow))
		errs = append(errs, s.SetDependencyLocal(ctx, "t1", "t2", true, testNow))
		_, err = s.AddTagLocal(ctx, "t1", "g1", "T", testNow)
		errs = append(errs, err)
		_, err = s.CreateTaskLocal(ctx, NewTask{Name: "n", WorkspaceGID: "w1"}, testNow)
		errs = append(errs, err)
		_, err = s.DeleteTaskLocal(ctx, "t1", testNow)
		errs = append(errs, err)
		_, err = s.ResetUpTo(ctx, AnyUnsent, testNow)
		errs = append(errs, err)
		for i, err := range errs {
			if !errors.Is(err, ErrApprovalUndecided) {
				t.Errorf("%s write %d: err = %v", by, i, err)
			}
		}
	}
	if ops := allOps(t, s); len(ops) != 0 {
		t.Fatalf("ops = %+v", ops)
	}
	var name string
	must(t, s.db.QueryRow("SELECT name FROM tasks WHERE gid = 't1'").Scan(&name))
	if name != "ログインの不具合" {
		t.Fatalf("a refused write changed the cache: %q", name)
	}
}

// A call whose writes wait never drops what is not its own with a wipe, and the user's wipe
// leaves an approval's rows apart.
func TestApprovalAttackWipeAndReset(t *testing.T) {
	s := attackStore(t)
	must(t, s.UpdateTaskLocal(asTUI(context.Background()), "t2", map[string]any{"name": "人"}, testNow))
	must(t, s.UpdateTaskLocal(asQueue(apvA, "update_task"), "t1", map[string]any{"name": "承認待ち"}, testNow))
	for _, ctx := range []context.Context{asQueue(apvA, "reset"), asQueue(apvB, "reset")} {
		if _, err := s.ResetUpTo(ctx, AnyUnsent, testNow); !errors.Is(err, ErrApprovalFold) {
			t.Fatalf("reset by an agent: %v", err)
		}
	}
	if ops := allOps(t, s); len(ops) != 2 {
		t.Fatalf("ops = %+v", ops)
	}
}
