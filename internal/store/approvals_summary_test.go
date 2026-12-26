package store

import (
	"context"
	"slices"
	"testing"

	"github.com/amasok/asagao/internal/domain/approval"
	"github.com/amasok/asagao/internal/readmodel"
)

// summaryOf is what the list of the approvals says of testApprovalID.
func summaryOf(t *testing.T, s *Store) string {
	t.Helper()
	return cacheStr(t, s, "SELECT summary FROM approvals WHERE id = '"+testApprovalID+"'")
}

// makerApproval queues what queue makes as an approval of its own (apvA).
func makerApproval(t *testing.T, s *Store, queue func(ctx context.Context) string) string {
	t.Helper()
	ctx := asBatch(apvA, "理由")
	g := queue(ctx)
	must(t, s.FinishBatch(ctx, apvA, nil))
	sealed(t, s, apvA)
	return g
}

// newTask makes a task in p1.
func newTask(t *testing.T, s *Store) func(ctx context.Context) string {
	return func(ctx context.Context) string {
		g, err := s.CreateTaskLocal(ctx, NewTask{Name: "新しい", WorkspaceGID: "w1", ProjectGID: "p1"}, testNow)
		must(t, err)
		return g
	}
}

// A task deleted in Asana takes what was queued for it out of the approvals too.
func TestSummaryAfterDeletedInAsana(t *testing.T) {
	s := madeStore(t)
	ctx := asBatch(testApprovalID, "理由")
	commentFirst(t, s, ctx)
	want := summaryOf(t, s)
	must(t, s.UpdateTaskLocal(ctx, "t7", map[string]any{"due_on": "2026-12-24"}, testNow))
	must(t, s.FinishBatch(ctx, testApprovalID, nil))
	sealed(t, s, testApprovalID)
	setApproval(t, s, approval.StateHeld)
	_, err := s.DiscardDeletedTask(push(), "t7", "gone", testNow)
	must(t, err)
	if got := summaryOf(t, s); got != want {
		t.Errorf("says %q, want %q", got, want)
	}
}

// dropMaker throws makerApproval's away.
func dropMaker(t *testing.T, s *Store) {
	t.Helper()
	must(t, s.DiscardApproval(tuiCtx(), apvA, testNow, false))
}

// setApproval puts testApprovalID in state.
func setApproval(t *testing.T, s *Store, state approval.State) {
	t.Helper()
	execAll(t, s, []string{"UPDATE approvals SET state = '" + string(state) + "' WHERE id = '" + testApprovalID + "'"})
}

// Throwing away the approval that makes what another's entries need drops those too: the
// other says what it holds now, held and failed as while it awaits (Issue #458).
func TestSummaryFollowsWhatIsDropped(t *testing.T) {
	for _, c := range []struct {
		name  string
		queue func(t *testing.T, s *Store, ctx context.Context)
	}{
		{"a value of an option", func(t *testing.T, s *Store, ctx context.Context) {
			opt := makerApproval(t, s, func(ctx context.Context) string { return newOption(t, s, ctx, "cf1") })
			setFields(t, s, ctx, "t1", readmodel.FieldWrite{FieldGID: "cf1", Value: opt})
		}},
		{"a move to a section", func(t *testing.T, s *Store, ctx context.Context) {
			section := makerApproval(t, s, func(ctx context.Context) string { return newSection(t, s, ctx, "新", "") })
			must(t, s.MoveTaskLocal(ctx, "t7", "p1", section, testNow))
		}},
		{"a parent", func(t *testing.T, s *Store, ctx context.Context) {
			must(t, s.SetParentLocal(ctx, "t1", makerApproval(t, s, newTask(t, s)), Position{}, testNow))
		}},
		{"a comment on a task", func(t *testing.T, s *Store, ctx context.Context) {
			_, err := s.AddCommentLocal(ctx, makerApproval(t, s, newTask(t, s)), "x", UserRef{GID: "me"}, testNow)
			must(t, err)
		}},
	} {
		for _, state := range []approval.State{approval.StateAwaiting, approval.StateHeld, approval.StateFailed} {
			t.Run(c.name+"/"+string(state), func(t *testing.T) {
				s := madeStore(t)
				ctx := asBatch(testApprovalID, "理由")
				commentFirst(t, s, ctx)
				want := summaryOf(t, s) // (of the comment alone)
				c.queue(t, s, ctx)
				must(t, s.FinishBatch(ctx, testApprovalID, nil))
				sealed(t, s, testApprovalID)
				if summaryOf(t, s) == want {
					t.Fatalf("the entry to be dropped is not in %q", want)
				}
				setApproval(t, s, state)
				dropMaker(t, s)
				if got := summaryOf(t, s); got != want {
					t.Errorf("says %q, want %q", got, want)
				}
				if got := cacheStr(t, s, "SELECT fingerprint FROM approvals WHERE id = '"+testApprovalID+"'"); got != shownNow(t, s) {
					t.Error("the fingerprint is not of what is left")
				}
			})
		}
	}
}

// One thrown away still says what it held, though undoing its entries one by one changes the
// others, and one whose entries are all gone what it held last.
func TestSummaryKeptAtTheEnd(t *testing.T) {
	for _, state := range []approval.State{approval.StateAwaiting, approval.StateHeld, approval.StateFailed} {
		s := madeStore(t)
		ctx := asBatch(testApprovalID, "理由")
		commentFirst(t, s, ctx)
		opt := newOption(t, s, ctx, "cf1")
		setFields(t, s, ctx, "t1", readmodel.FieldWrite{FieldGID: "cf1", Value: opt})
		_, err := s.CreateTaskLocal(ctx, NewTask{Name: "新しい", WorkspaceGID: "w1", ProjectGID: "p1",
			SectionGID: newSection(t, s, ctx, "新", "")}, testNow)
		must(t, err)
		must(t, s.FinishBatch(ctx, testApprovalID, nil))
		sealed(t, s, testApprovalID)
		setApproval(t, s, state)
		want := summaryOf(t, s)
		discard(t, s)
		if got := summaryOf(t, s); got != want {
			t.Errorf("%s, thrown away: says %q, want %q", state, got, want)
		}

		s = madeStore(t)
		ctx = asBatch(testApprovalID, "理由")
		section := makerApproval(t, s, func(ctx context.Context) string { return newSection(t, s, ctx, "新", "") })
		must(t, s.MoveTaskLocal(ctx, "t7", "p1", section, testNow))
		must(t, s.FinishBatch(ctx, testApprovalID, nil))
		sealed(t, s, testApprovalID)
		setApproval(t, s, state)
		want = summaryOf(t, s)
		dropMaker(t, s)
		if slices.ContainsFunc(allOps(t, s), func(o Op) bool { return o.ApprovalID != "" }) {
			t.Fatal("the move is left")
		}
		if got := summaryOf(t, s); got != want || got == "" {
			t.Errorf("%s, nothing left: says %q, want %q", state, got, want)
		}
	}
}
