package store

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"

	"github.com/amasok/asagao/internal/domain/approval"
	"github.com/amasok/asagao/internal/domain/desk"
	"github.com/amasok/asagao/internal/readmodel"
)

// Cancelling the send of a local-only task takes back to the desk what was made under it
// (Issue #480), as Asana's refusal does (desk_return_tree_test.go).

// cancelScene is a task on its way with everything a person may put under it.
func cancelScene(t *testing.T) (*Store, Op) {
	t.Helper()
	ctx := context.Background()
	s := refusedStore(t)
	create := sendingTask(t, s, "親")
	child := under(t, s, ctx, create.TaskGID, NewTask{Name: "子"})
	under(t, s, ctx, child, NewTask{Name: "孫"})
	_, err := s.AddCommentLocal(ctx, child, "子へ", UserRef{GID: "me"}, testNow)
	must(t, err)
	_, err = s.AddCommentLocal(ctx, create.TaskGID, "親へ", UserRef{GID: "me"}, testNow)
	must(t, err)
	_, err = s.AddTagLocal(ctx, child, "g1", "", testNow)
	must(t, err)
	moveTo(t, s, "t1a", create.TaskGID)
	return s, create
}

func cancel(s *Store, op Op) ([]Discard, error) {
	ds, changed, err := s.CancelOp(tuiCtx(), op.ID, &op)
	if changed {
		return ds, errors.New("changed")
	}
	return ds, err
}

func TestCancelledSendBringsBackItsTree(t *testing.T) {
	s, create := cancelScene(t)
	ds, err := cancel(s, create)
	must(t, err)
	p, c, g := deskNamed(t, s, "親"), deskNamed(t, s, "子"), deskNamed(t, s, "孫")
	if c.ParentGID != p.GID || g.ParentGID != c.GID || c.CreatedBy != desk.BySystem {
		t.Errorf("parent %+v, child %+v, grandchild %+v", p, c, g)
	}
	for text, task := range map[string]string{"子へ": c.GID, "親へ": p.GID} {
		if got := cacheStr(t, s, "SELECT task_gid FROM desk_comments WHERE text_md = ?", text); got != task {
			t.Errorf("comment %q is on %q, want %q", text, got, task)
		}
	}
	if got := cacheStr(t, s, "SELECT parent_gid FROM tasks WHERE gid = 't1a'"); got != "t1" {
		t.Errorf("the moved task is under %q", got)
	}
	wantKept(t, ds, "急ぎ")
	creates, moves := 0, 0
	for _, d := range ds {
		switch {
		case d.Reason == readmodel.DiscardReasonCancelled:
			creates++
		case d.Kind == OpSetParent && d.Withdrawn():
			moves++
		}
		if strings.Contains(d.Reason, "受け付け") {
			t.Errorf("it says Asana refused it: %q", d.Reason)
		}
	}
	if creates != 3 || moves != 1 || len(ds) != 5 {
		t.Errorf("recorded %+v", ds)
	}
	recorded, err := s.PendingDiscards(context.Background())
	must(t, err)
	if len(recorded) != len(ds) {
		t.Errorf("%d to announce, %d returned", len(recorded), len(ds))
	}
	if n := cacheStr(t, s, "SELECT count(*) FROM desk_activity WHERE action = ?", string(desk.ActionReturn)); n != "3" {
		t.Errorf("%s rows of the activity", n)
	}
	wantNothingLocal(t, s)
}

// The preview says what cancelling does, and does nothing.
func TestPreviewCancelDoesNothing(t *testing.T) {
	ctx := tuiCtx()
	s, create := cancelScene(t)
	before, ops := dumpRows(t, s), allOps(t, s)
	got, err := s.PreviewCancel(ctx, ops)
	must(t, err)
	if after := dumpRows(t, s); after != before {
		t.Fatalf("the preview left a change:\n--- before\n%s\n--- after\n%s", before, after)
	}
	ds, err := cancel(s, create)
	must(t, err)
	if len(got) != len(ops) || len(got[0].Discards) != len(ds) {
		t.Fatalf("preview = %+v, done %+v", got, ds)
	}
	for i, d := range got[0].Discards {
		if d.Kind != ds[i].Kind || d.TaskGID != ds[i].TaskGID || d.Reason != ds[i].Reason {
			t.Errorf("preview %d = %+v, done %+v", i, d, ds[i])
		}
	}
	for i, p := range got[1:] { // all the others go with the first
		if !p.Gone || p.Err != nil {
			t.Errorf("preview of %s = %+v", ops[i+1].Kind, p)
		}
	}
}

// One refused does not keep the rest from being told.
func TestPreviewCancelTellsARefusalApart(t *testing.T) {
	ctx := tuiCtx()
	s := refusedStore(t)
	create := sendingTask(t, s, "親")
	under(t, s, asQueue(apvA, "create_task"), create.TaskGID, NewTask{Name: "AI の子"})
	sealed(t, s, apvA)
	other := sendingTask(t, s, "別の親")
	got, err := s.PreviewCancel(ctx, []Op{create, other})
	must(t, err)
	if got[0].Err == nil || len(got[0].Discards) != 0 || got[1].Err != nil || len(got[1].Discards) != 1 {
		t.Errorf("preview = %+v", got)
	}
	before := dumpRows(t, s)
	if _, err := cancel(s, create); err == nil { // (an entry of an approval is in the tree)
		t.Error("it was cancelled")
	}
	if dumpRows(t, s) != before {
		t.Error("the refused cancel left a change")
	}
}

// A create that was made for Asana is dropped as before.
func TestCancelledCreateNotOfTheDesk(t *testing.T) {
	ctx := context.Background()
	s := refusedStore(t)
	p := under(t, s, ctx, "t2", NewTask{Name: "ふつうの親"})
	under(t, s, ctx, p, NewTask{Name: "その子"})
	ds, err := cancel(s, allOps(t, s)[0])
	must(t, err)
	if len(ds) != 0 || cacheStr(t, s, "SELECT count(*) FROM desk_tasks") != "0" {
		t.Errorf("recorded %+v", ds)
	}
	wantNothingLocal(t, s)
}

// Cancelled after a request that may have reached Asana: the parent alone is marked.
func TestCancelledSendMarksOnlyTheParent(t *testing.T) {
	s := refusedStore(t)
	create := sendingTask(t, s, "親")
	under(t, s, context.Background(), create.TaskGID, NewTask{Name: "子"})
	execT(t, s, "UPDATE outbox SET attempts = 1, sent_at = ?, verify = 1 WHERE id = ?", formatTime(testNow), create.ID)
	must(t, s.DiscardOp(tuiCtx(), create.ID))
	if p, c := deskNamed(t, s, "親"), deskNamed(t, s, "子"); p.MaybeInAsanaSince == "" || c.MaybeInAsanaSince != "" {
		t.Errorf("maybe in Asana: parent %q, child %q", p.MaybeInAsanaSince, c.MaybeInAsanaSince)
	}
}

func TestAttackCancelledSendFailsAtEveryWrite(t *testing.T) {
	failsAtEveryWrite(t, cancelScene, func(s *Store, create Op) error {
		_, err := cancel(s, create)
		return err
	})
}

func TestAttackCancelledSendWithConcurrentWrites(t *testing.T) {
	endsAmidWrites(t, func(s *Store, create Op) { must(t, s.DiscardOp(tuiCtx(), create.ID)) })
}

// Two processes cancel it at once: one does, the other finds it gone.
func TestAttackCancelledSendTwiceAtOnce(t *testing.T) {
	s, create := cancelScene(t)
	stores := []*Store{s, secondStore(t, s)}
	changed, errs := make([]bool, 2), make([]error, 2)
	var wg sync.WaitGroup
	for i, st := range stores {
		wg.Go(func() { _, changed[i], errs[i] = st.CancelOp(tuiCtx(), create.ID, &create) })
	}
	wg.Wait()
	if errs[0] != nil || errs[1] != nil || changed[0] == changed[1] {
		t.Errorf("changed %v, %v", changed, errs)
	}
	deskNamed(t, s, "子")
	deskNamed(t, s, "孫")
	after := dumpRows(t, s)
	if _, again, err := s.CancelOp(tuiCtx(), create.ID, &create); !again || err != nil || dumpRows(t, s) != after {
		t.Errorf("the third time: changed %v, %v", again, err)
	}
}

// approvalScene is a local-only task sent by an agent's approval apvA, with a subtask of its
// own, and what others put under it.
func approvalScene(t *testing.T) (*Store, Op) {
	t.Helper()
	ctx := context.Background()
	s := refusedStore(t)
	parent, err := s.DeskCreateTask(ctx, desk.NewTask{Name: "親"}, desk.ByTUI, testNow)
	must(t, err)
	agent := asQueue(apvA, "send_task_to_asana")
	_, err = s.DeskSendTask(agent, sendInput(parent), "mcp:x", testNow)
	must(t, err)
	create := allOps(t, s)[0]
	under(t, s, agent, create.TaskGID, NewTask{Name: "承認の子"})
	sealed(t, s, apvA)
	child := under(t, s, ctx, create.TaskGID, NewTask{Name: "人の子"})
	_, err = s.AddCommentLocal(ctx, child, "人のコメント", UserRef{GID: "me"}, testNow)
	must(t, err)
	_, err = s.AddTagLocal(ctx, child, "g1", "", testNow)
	must(t, err)
	return s, create
}

// Discarding an approval drops its own changes; what others made under the task it was
// sending goes back to the desk with it.
func TestDiscardedApprovalReturnsWhatIsNotItsOwn(t *testing.T) {
	s, _ := approvalScene(t)
	before := dumpRows(t, s)
	outside, err := s.ApprovalOutside(tuiCtx(), apvA)
	must(t, err)
	if dumpRows(t, s) != before {
		t.Error("the preview left a change")
	}
	fates := map[string]readmodel.Fate{}
	for _, o := range outside {
		fates[o.Op] = o.Fate
	}
	if len(outside) != 4 || // (the subtask is named as an entry and as a task)
		fates["create_task"] != readmodel.FateReturned || fates["add_comment"] != readmodel.FateReturned || fates["add_tag"] != readmodel.FateNotKept {
		t.Errorf("outside = %+v", outside)
	}
	must(t, s.DiscardApproval(tuiCtx(), apvA, testNow, false))
	p, c := deskNamed(t, s, "親"), deskNamed(t, s, "人の子")
	if c.ParentGID != p.GID || cacheStr(t, s, "SELECT task_gid FROM desk_comments WHERE text_md = '人のコメント'") != c.GID {
		t.Errorf("the person's subtask = %+v", c)
	}
	if n := cacheStr(t, s, "SELECT count(*) FROM desk_tasks WHERE name = '承認の子'"); n != "0" {
		t.Error("the subtask the user turned down came back")
	}
	if st := cacheStr(t, s, "SELECT state FROM approvals WHERE id = ?", apvA); st != string(approval.StateDiscarded) {
		t.Errorf("the approval is %q", st)
	}
	wantNothingLocal(t, s)
}

// What a subtask was made with that the desk cannot hold is counted before it is taken off.
func TestApprovalOutsideCountsWhatIsTakenOff(t *testing.T) {
	s, create := approvalScene(t)
	under(t, s, context.Background(), create.TaskGID, NewTask{Name: "人に頼んだ子", AssigneeGID: "u1", Subtype: "approval"})
	outside, err := s.ApprovalOutside(tuiCtx(), apvA)
	must(t, err)
	off, tagged := 0, 0
	for _, o := range outside {
		if o.Name == "人に頼んだ子" {
			if off += o.Off; o.Fate != readmodel.FateReturned {
				t.Errorf("%+v", o)
			}
		} else {
			tagged += o.Off // (its tag is an entry, told itself)
		}
	}
	if off != 2 || tagged != 0 {
		t.Errorf("taken off: %d of the one, %d of the other: %+v", off, tagged, outside)
	}
}

// What is under a subtask the approval itself makes goes with that one, and is named before.
func TestDiscardedApprovalDropsWhatIsUnderItsOwn(t *testing.T) {
	s, _ := approvalScene(t)
	own := cacheStr(t, s, "SELECT gid FROM tasks WHERE name = '承認の子'")
	under(t, s, context.Background(), own, NewTask{Name: "人の孫"})
	outside, err := s.ApprovalOutside(tuiCtx(), apvA)
	must(t, err)
	told := false
	for _, o := range outside {
		told = told || o.Name == "人の孫" && o.Fate == readmodel.FateGone
	}
	if !told {
		t.Errorf("it is not told that it goes: %+v", outside)
	}
	must(t, s.DiscardApproval(tuiCtx(), apvA, testNow, false))
	if n := cacheStr(t, s, "SELECT count(*) FROM desk_tasks WHERE name = '人の孫'"); n != "0" {
		t.Error("it came back")
	}
	deskNamed(t, s, "人の子")
	wantNothingLocal(t, s)
}

func TestAttackDiscardedApprovalFailsAtEveryWrite(t *testing.T) {
	failsAtEveryWrite(t, approvalScene, func(s *Store, _ Op) error {
		return s.DiscardApproval(tuiCtx(), apvA, testNow, false)
	})
}

// Another approval's subtask under it goes back too, and that approval, empty now, ends.
func TestDiscardedApprovalReturnsAnothersSubtask(t *testing.T) {
	s, create := approvalScene(t)
	under(t, s, asQueue(apvB, "create_task"), create.TaskGID, NewTask{Name: "別の承認の子"})
	sealed(t, s, apvB)
	must(t, s.DiscardApproval(tuiCtx(), apvA, testNow, false))
	if c := deskNamed(t, s, "別の承認の子"); c.CreatedBy != "mcp:x" {
		t.Errorf("made by %q", c.CreatedBy)
	}
	if n := cacheStr(t, s, "SELECT count(*) FROM approvals WHERE id = ?", apvB); n != "0" {
		t.Error("the emptied approval is still there")
	}
	wantNothingLocal(t, s)
}
