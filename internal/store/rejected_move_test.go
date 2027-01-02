package store

import (
	"context"
	"slices"
	"testing"

	"github.com/amasok/asagao/internal/domain/desk"
	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/readmodel"
)

// sendingTask is a task of the desk queued to be created in Asana, and its create.
func sendingTask(t *testing.T, s *Store, name string) Op {
	t.Helper()
	ctx := context.Background()
	task, err := s.DeskCreateTask(ctx, desk.NewTask{Name: name}, desk.ByTUI, testNow)
	must(t, err)
	_, err = s.DeskSendTask(ctx, sendInput(task), desk.ByTUI, testNow)
	must(t, err)
	ops, err := s.ListOps(ctx)
	must(t, err)
	for _, op := range slices.Backward(ops) {
		if op.Kind == OpCreateTask {
			return op
		}
	}
	t.Fatal("no create queued")
	return Op{}
}

// A task moved under one of the desk on its way to Asana, which Asana refuses: the move goes
// back, and is told and recorded, as is the delete it takes back.
func TestRejectedSendTellsTheMovesUnderIt(t *testing.T) {
	ctx := context.Background()
	s := newMovesStore(t)
	create := sendingTask(t, s, "手元の親")
	moveTo(t, s, "t2", create.TaskGID)
	moveTo(t, s, "t1a", create.TaskGID)
	deleteIt(t, s, "t1")

	ds, handled, err := s.DiscardRejectedSend(ctx, create.ID, "400", testNow)
	must(t, err)
	if !handled || len(ds) != 4 || ds[0].Kind != OpCreateTask || ds[0].Reason != readmodel.DiscardReasonRejected {
		t.Fatalf("handled %v, dropped %+v", handled, ds)
	}
	recorded, err := s.PendingDiscards(ctx)
	must(t, err)
	for _, gid := range []string{"t2", "t1a"} {
		moved := func(d Discard) bool {
			return d.Kind == OpSetParent && d.TaskGID == gid && d.Withdrawn() && d.Reason == readmodel.DiscardReasonParentNotMade(i18n.Default(), "手元の親")
		}
		if !slices.ContainsFunc(ds, moved) || !slices.ContainsFunc(recorded, moved) {
			t.Errorf("dropped %+v, recorded %+v; want the move of %s", ds, recorded, gid)
		}
	}
	wantDeleteWithdrawn(t, s, "t1")
	if got := opKindsOf(t, s); len(got) != 0 {
		t.Errorf("queue = %v", got)
	}
	if got := cacheStr(t, s, "SELECT parent_gid FROM tasks WHERE gid = 't1a'"); got != "t1" {
		t.Errorf("t1a is under %q, want t1", got)
	}
}

// The user who drops the send is told of the move undone with it, and that they cancelled
// it, not that Asana refused it (Issue #480).
func TestDiscardedSendTellsTheMoves(t *testing.T) {
	ctx := context.Background()
	s := newMovesStore(t)
	create := sendingTask(t, s, "手元の親")
	moveTo(t, s, "t2", create.TaskGID)
	must(t, s.DiscardOp(ctx, create.ID))
	ds, err := s.PendingDiscards(ctx)
	if err != nil || len(ds) != 2 || ds[0].Reason != readmodel.DiscardReasonCancelled ||
		ds[1].TaskGID != "t2" || ds[1].Reason != readmodel.DiscardReasonParentCancelled(i18n.Default(), "手元の親") {
		t.Errorf("recorded %+v, %v", ds, err)
	}
	if got := opKindsOf(t, s); len(got) != 0 {
		t.Errorf("queue = %v", got)
	}
}
