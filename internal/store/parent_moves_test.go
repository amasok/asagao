package store

import (
	"context"
	"errors"
	"slices"
	"testing"

	asana "github.com/amasok/asagao/internal/asana/model"
	"github.com/amasok/asagao/internal/audit"
	"github.com/amasok/asagao/internal/domain/approval"
	"github.com/amasok/asagao/internal/readmodel"
)

// #341. t1 has the subtasks t1a and t1b, and t1a has t1c; t2 and t3 are at the top.
func newMovesStore(t *testing.T) *Store {
	t.Helper()
	s := newTestStore(t)
	must(t, s.UpsertTasks(context.Background(), []asana.Task{
		{GID: "t1b", Name: "色を決める", Parent: &asana.Ref{GID: "t1"}},
		{GID: "t1c", Name: "巻き尺を探す", Parent: &asana.Ref{GID: "t1a"}},
	}))
	return s
}

func movesOut(t *testing.T, s *Store, gid string) []string {
	t.Helper()
	out, err := s.UnsentMovesOut(context.Background(), 0, gid)
	must(t, err)
	return taskNames(out.Out)
}

func taskNames(tasks []readmodel.TaskName) (names []string) {
	for _, t := range tasks {
		names = append(names, t.Name)
	}
	return names
}

// #345. The cache has t1c under t1a, whose parent it lacks, or t1a itself: whether t1c is
// in the tree of another task is Asana's to say, unless the move goes into that tree.
func TestUnsentMovesOutOfAnUnknownPlace(t *testing.T) {
	ctx := context.Background()
	s := newMovesStore(t)
	must(t, s.UpsertTasks(ctx, []asana.Task{
		{GID: "deep", Name: "深い", Parent: &asana.Ref{GID: "mid"}},
		{GID: "mid", Name: "途中", Parent: &asana.Ref{GID: "lacks"}},
	}))
	unsure := func(gid string) []string {
		t.Helper()
		m, err := s.UnsentMovesOut(ctx, 0, gid)
		must(t, err)
		if len(m.Out) != 0 {
			t.Errorf("out of %s for sure: %v", gid, m.Out)
		}
		return taskNames(m.Unsure)
	}
	id := moveTo(t, s, "deep", "t2")
	if got := unsure("t1"); !slices.Equal(got, []string{"深い"}) {
		t.Errorf("unsure = %q", got)
	}
	if got := unsure("t2"); got != nil { // into its tree: to be deleted with it
		t.Errorf("unsure of t2 = %q", got)
	}
	deleteIt(t, s, "t1")
	del := id + 1
	must(t, s.DiscardOp(ctx, id))
	m, err := s.UnsentMovesOut(ctx, del, "t1")
	must(t, err)
	if len(m.Unsure) != 0 || !slices.Equal(taskNames(m.Back), []string{"深い"}) {
		t.Errorf("moves = %+v, want the subtask back", m)
	}
	if got := movesBack(t, s, del*10); got != nil {
		t.Errorf("another delete has %q", got)
	}
	// Asana says it is in the tree
	ds, err := s.WithdrawDelete(ctx, del, "深い")
	must(t, err)
	if len(ds) != 1 || !ds[0].Withdrawn() || movesBack(t, s, del) != nil {
		t.Errorf("withdrawn = %+v", ds)
	}
	wantDeleteWithdrawn(t, s, "t1")
}

func movesBack(t *testing.T, s *Store, id int64) []string {
	t.Helper()
	m, err := s.UnsentMovesOut(context.Background(), id, "t1")
	must(t, err)
	return taskNames(m.Back)
}

// The delete of an approval is held once; approved again, it is not asked about.
func TestWithdrawDeleteOfAnApproval(t *testing.T) {
	ctx := context.Background()
	const id = "apv_abcdefghijklmnopqrst"
	s := newMovesStore(t)
	must(t, s.UpsertTasks(ctx, []asana.Task{{GID: "deep", Name: "深い", Parent: &asana.Ref{GID: "lacks"}}}))
	move := moveTo(t, s, "deep", "")
	agent := approval.WithDecision(audit.WithWho(ctx, audit.Who{By: "mcp:x", Tool: "t"}), approval.Queue(id, "mcp:x", "t"))
	_, err := s.DeleteTaskLocal(agent, "t1", now)
	must(t, err)
	must(t, s.SealApproval(ctx, id, now))
	before, err := s.GetApprovalRecord(ctx, id)
	must(t, err)
	must(t, s.DiscardOp(ctx, move))
	rec, err := s.GetApprovalRecord(ctx, id)
	must(t, err)
	if rec.State != approval.StateAwaiting || rec.Fingerprint != before.Fingerprint {
		t.Fatalf("approval = %s, its fingerprint kept: %v", rec.State, rec.Fingerprint == before.Fingerprint)
	}
	ops, err := s.ApprovalOps(ctx, id)
	must(t, err)
	if got := movesBack(t, s, ops[0].ID); !slices.Equal(got, []string{"深い"}) {
		t.Fatalf("back = %q", got)
	}
	ds, err := s.WithdrawDelete(ctx, ops[0].ID, "深い")
	must(t, err)
	if rec, err = s.GetApprovalRecord(ctx, id); err != nil || rec.State != approval.StateHeld || rec.Reason == "" || len(rec.Ops) != 1 || len(ds) != 0 {
		t.Errorf("approval = %s %q, %d entries, discards %v, %v", rec.State, rec.Reason, len(rec.Ops), ds, err)
	}
	if got := movesBack(t, s, ops[0].ID); got != nil {
		t.Errorf("back = %q after it was told", got)
	}
}

func moveTo(t *testing.T, s *Store, gid, parent string) int64 {
	t.Helper()
	ctx := context.Background()
	must(t, s.SetParentLocal(ctx, gid, parent, Position{}, now))
	ops, err := s.ListOps(ctx)
	must(t, err)
	for _, op := range slices.Backward(ops) {
		if op.Kind == OpSetParent && op.TaskGID == gid {
			return op.ID
		}
	}
	return 0
}

func deleteIt(t *testing.T, s *Store, gid string) {
	t.Helper()
	_, err := s.DeleteTaskLocal(context.Background(), gid, now)
	must(t, err)
}

// wantDeleteWithdrawn checks that the delete of gid was dropped, and told with its reason.
func wantDeleteWithdrawn(t *testing.T, s *Store, gid string) {
	t.Helper()
	if got := opKindsOf(t, s); slices.Contains(got, "delete_task "+gid) {
		t.Errorf("the delete of %s is still queued: %v", gid, got)
	}
	ds, err := s.PendingDiscards(context.Background())
	must(t, err)
	for _, d := range ds {
		if d.Kind == OpDeleteTask && d.TaskGID == gid && d.Withdrawn() {
			return
		}
	}
	t.Errorf("the withdrawn delete of %s is not told: %+v", gid, ds)
}

func TestUnsentMovesOut(t *testing.T) {
	failed := errors.New("refused")
	for _, c := range []struct {
		name string
		do   func(t *testing.T, s *Store)
		want []string
	}{
		{"none", func(*testing.T, *Store) {}, nil},
		{"to the top", func(t *testing.T, s *Store) { moveTo(t, s, "t1a", "") }, []string{"サイズを測る"}},
		{"to another task", func(t *testing.T, s *Store) { moveTo(t, s, "t1a", "t2") }, []string{"サイズを測る"}},
		{"from a deep place", func(t *testing.T, s *Store) { moveTo(t, s, "t1c", "t2") }, []string{"巻き尺を探す"}},
		{"within the tree", func(t *testing.T, s *Store) { moveTo(t, s, "t1c", "t1b") }, nil},
		{"into the tree", func(t *testing.T, s *Store) { moveTo(t, s, "t2", "t1a") }, nil},
		{"under one moved out", func(t *testing.T, s *Store) {
			moveTo(t, s, "t1b", "")
			moveTo(t, s, "t1c", "t1b")
		}, []string{"色を決める", "巻き尺を探す"}},
		{"its parent moved out and sent", func(t *testing.T, s *Store) {
			id := moveTo(t, s, "t1a", "")
			moveTo(t, s, "t1c", "t2")
			must(t, s.CompleteOp(context.Background(), id))
		}, nil},
		{"failed, and Asana's parent pulled", func(t *testing.T, s *Store) {
			ctx := context.Background()
			must(t, s.MarkOpFailed(ctx, moveTo(t, s, "t1a", ""), failed))
			must(t, s.UpsertTasks(ctx, []asana.Task{{GID: "t1a", Name: "サイズを測る", Parent: &asana.Ref{GID: "t1"}}}))
		}, []string{"サイズを測る"}},
		{"failed, then moved again and sent", func(t *testing.T, s *Store) {
			ctx := context.Background()
			must(t, s.MarkOpFailed(ctx, moveTo(t, s, "t1a", "t2"), failed))
			must(t, s.CompleteOp(ctx, moveTo(t, s, "t1a", "t3")))
		}, nil},
		{"failed, then moved again, the first discarded", func(t *testing.T, s *Store) {
			ctx := context.Background()
			first := moveTo(t, s, "t1a", "t2")
			must(t, s.MarkOpFailed(ctx, first, failed))
			moveTo(t, s, "t1a", "t3")
			must(t, s.DiscardOp(ctx, first))
			if got := cacheStr(t, s, "SELECT parent_gid FROM tasks WHERE gid = 't1a'"); got != "t3" {
				t.Errorf("shown under %q, want t3 (the change left)", got)
			}
		}, []string{"サイズを測る"}},
		{"an agent's move out, then one back into the tree that failed", func(t *testing.T, s *Store) {
			ctx := context.Background()
			const id = "apv_abcdefghijklmnopqrst"
			agent := approval.WithDecision(audit.WithWho(ctx, audit.Who{By: "mcp:x", Tool: "t"}), approval.Queue(id, "mcp:x", "t"))
			must(t, s.SetParentLocal(agent, "t1a", "", Position{}, now))
			must(t, s.SealApproval(ctx, id, now))
			must(t, s.MarkOpFailed(ctx, moveTo(t, s, "t1a", "t1b"), failed))
		}, []string{"サイズを測る"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			s := newMovesStore(t)
			c.do(t, s)
			got := movesOut(t, s, "t1")
			slices.Sort(got)
			slices.Sort(c.want)
			if !slices.Equal(got, c.want) {
				t.Errorf("moves out = %q, want %q", got, c.want)
			}
		})
	}
}

// The parent in the entry is the local gid of a task made offline and created since.
func TestUnsentMovesOutOfAParentMadeOffline(t *testing.T) {
	s := newMovesStore(t)
	ctx := context.Background()
	np, err := s.CreateTaskLocal(ctx, NewTask{Name: "新しい親", ProjectGID: "p1"}, now)
	must(t, err)
	first := moveTo(t, s, "t2", np)
	must(t, s.CompleteCreate(ctx, first-1, np, "t9", nil))
	must(t, s.CompleteOp(ctx, first))
	must(t, s.UpsertTasks(ctx, []asana.Task{{GID: "t2", Name: "転居届を出す", Parent: &asana.Ref{GID: "t9"}}}))
	id := moveTo(t, s, "t2", "t3")
	if got := movesOut(t, s, "t9"); !slices.Equal(got, []string{"転居届を出す"}) {
		t.Fatalf("moves out = %q", got)
	}
	must(t, s.DiscardOp(ctx, id))
	if got := cacheStr(t, s, "SELECT parent_gid FROM tasks WHERE gid = 't2'"); got != "t9" {
		t.Errorf("back under %q, want t9", got)
	}
}

// Discarding the move puts the subtask back under the task to delete: the delete goes.
func TestDiscardedMoveOutWithdrawsTheDelete(t *testing.T) {
	s := newMovesStore(t)
	ctx := context.Background()
	id := moveTo(t, s, "t1c", "t2")
	deleteIt(t, s, "t1")
	deleteIt(t, s, "t3")
	must(t, s.MarkOpFailed(ctx, id, errors.New("refused")))
	must(t, s.DiscardOp(ctx, id))
	wantDeleteWithdrawn(t, s, "t1")
	if got := opKindsOf(t, s); !slices.Equal(got, []string{"delete_task t3"}) {
		t.Errorf("queue = %v, want the delete of t3 alone", got)
	}
	if got := listed(t, s, TaskFilter{ParentGID: "t1a"}); !slices.Equal(got, []string{"t1c"}) {
		t.Errorf("subtasks of t1a = %v", got)
	}
}

// Editing an agent's move out so that it goes into the tree to delete is refused: the
// delete would stop waiting, and take the subtask with it.
func TestApprovedMoveNotEditedIntoADeletedTree(t *testing.T) {
	s := newMovesStore(t)
	ctx := asBatch(testApprovalID, "理由")
	must(t, s.SetParentLocal(ctx, "t1a", "t2", Position{}, now))
	must(t, s.FinishBatch(ctx, testApprovalID, [][]int{{1}}))
	sealed(t, s, testApprovalID)
	deleteIt(t, s, "t1")
	for _, parent := range []string{"t1", "t1b"} {
		if _, err := editSet(s, 1, map[string]any{"parent": parent}); err == nil {
			t.Errorf("moved under %s, which is to be deleted", parent)
		}
	}
	if got := movesOut(t, s, "t1"); len(got) != 1 {
		t.Errorf("moves out = %q", got)
	}
	if _, err := editSet(s, 1, map[string]any{"parent": "t3"}); err != nil {
		t.Errorf("another parent: %v", err)
	}
}

// A move within the tree, discarded, does not touch the delete.
func TestDiscardedMoveWithinKeepsTheDelete(t *testing.T) {
	s := newMovesStore(t)
	id := moveTo(t, s, "t1c", "t1b")
	deleteIt(t, s, "t1")
	must(t, s.DiscardOp(context.Background(), id))
	if got := opKindsOf(t, s); !slices.Equal(got, []string{"delete_task t1"}) {
		t.Errorf("queue = %v", got)
	}
}

// The new parent goes away: discarded unsent, or gone in Asana (itself, or the task above
// it).
func TestNewParentGoneWithdrawsTheDelete(t *testing.T) {
	ctx := context.Background()
	t.Run("create discarded", func(t *testing.T) {
		s := newMovesStore(t)
		np, err := s.CreateTaskLocal(ctx, NewTask{Name: "新しい親", ProjectGID: "p1"}, now)
		must(t, err)
		id := moveTo(t, s, "t1a", np)
		deleteIt(t, s, "t1")
		must(t, s.DiscardOp(ctx, id-1))
		wantDeleteWithdrawn(t, s, "t1")
	})
	for _, gone := range []string{"t2", "t3"} { // t2 is under t3
		t.Run(gone+" gone", func(t *testing.T) {
			s := newMovesStore(t)
			must(t, s.UpsertTasks(ctx, []asana.Task{{GID: "t2", Name: "転居届を出す", Parent: &asana.Ref{GID: "t3"}}}))
			moveTo(t, s, "t1a", "t2")
			deleteIt(t, s, "t1")
			ds, err := s.DiscardDeletedTask(ctx, gone, "gone", now)
			must(t, err)
			// the move is told and recorded as dropped too, as any change is
			moved := func(d Discard) bool {
				return d.Kind == OpSetParent && d.TaskGID == "t1a" && d.Reason == "gone"
			}
			recorded, err := s.PendingDiscards(ctx)
			must(t, err)
			if !slices.ContainsFunc(ds, moved) || !slices.ContainsFunc(recorded, moved) {
				t.Errorf("dropped %+v, recorded %+v; want the move of t1a", ds, recorded)
			}
			wantDeleteWithdrawn(t, s, "t1")
			if got := cacheStr(t, s, "SELECT parent_gid FROM tasks WHERE gid = 't1a'"); got != "t1" {
				t.Errorf("t1a is under %q, want t1", got)
			}
		})
	}
	t.Run("the subtask gone", func(t *testing.T) {
		s := newMovesStore(t)
		moveTo(t, s, "t1a", "t2")
		deleteIt(t, s, "t1")
		_, err := s.DiscardDeletedTask(ctx, "t1a", "gone", now)
		must(t, err)
		if got := opKindsOf(t, s); !slices.Equal(got, []string{"delete_task t1"}) || len(movesOut(t, s, "t1")) != 0 {
			t.Errorf("queue = %v, want the delete, free to go", got)
		}
	})
}

// A delete of an approval is not dropped but held, with the reason; an agent's move thrown
// away withdraws the user's delete.
func TestDiscardedMoveOutAndApprovals(t *testing.T) {
	ctx := context.Background()
	const id = "apv_abcdefghijklmnopqrst"
	agent := approval.WithDecision(audit.WithWho(ctx, audit.Who{By: "mcp:x", Tool: "t"}), approval.Queue(id, "mcp:x", "t"))
	t.Run("the delete", func(t *testing.T) {
		s := newMovesStore(t)
		move := moveTo(t, s, "t1a", "")
		_, err := s.DeleteTaskLocal(agent, "t1", now)
		must(t, err)
		must(t, s.SealApproval(ctx, id, now))
		must(t, s.DiscardOp(ctx, move))
		rec, err := s.GetApprovalRecord(ctx, id)
		must(t, err)
		if rec.State != approval.StateHeld || rec.Reason == "" || len(rec.Ops) != 1 {
			t.Errorf("approval = %s %q, %d entries", rec.State, rec.Reason, len(rec.Ops))
		}
	})
	t.Run("why the delete waits is in the list", func(t *testing.T) {
		s := newMovesStore(t)
		_, err := s.DeleteTaskLocal(agent, "t1", now)
		must(t, err)
		must(t, s.SealApproval(ctx, id, now))
		_, err = s.db.Exec("UPDATE approvals SET state = 'sending'")
		must(t, err)
		_, err = s.db.Exec("UPDATE outbox SET state = 'pending'")
		must(t, err)
		ops, err := s.ApprovalOps(ctx, id)
		must(t, err)
		must(t, s.HoldOp(ctx, ops[0].ID, "waits"))
		items, err := s.ListApprovals(ctx, false)
		must(t, err)
		if len(items) != 1 || items[0].Reason != "waits" {
			t.Errorf("list = %+v", items)
		}
	})
	t.Run("the move", func(t *testing.T) {
		s := newMovesStore(t)
		must(t, s.SetParentLocal(agent, "t1a", "", Position{}, now))
		must(t, s.SealApproval(ctx, id, now))
		deleteIt(t, s, "t1")
		if got := movesOut(t, s, "t1"); len(got) != 1 {
			t.Errorf("moves out = %q", got)
		}
		must(t, s.DiscardApproval(ctx, id, now, false))
		wantDeleteWithdrawn(t, s, "t1")
	})
}
