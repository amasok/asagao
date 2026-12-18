package store

import (
	"context"
	"slices"
	"strings"
	"testing"

	"github.com/amasok/asagao/internal/domain/approval"
)

// A batch's groups (Issue #294 段 2): kept per entry by FinishBatch, only valid names,
// nothing kept when one is not; the lists carry the reason's first line and how many
// entries were sent.

func groupsOf(t *testing.T, s *Store) approval.Edits {
	t.Helper()
	rec, err := s.GetApprovalRecord(context.Background(), testApprovalID)
	must(t, err)
	return rec.Edits
}

func TestFinishBatchKeepsGroupsPerEntry(t *testing.T) {
	s := approvalStore(t)
	ctx, _ := buildBatch(t, s) // entries 1 (create) and 2 (update)
	// write 1 -> entry 1; writes 2 and 3 fold into entry 2; write 4's entry is gone
	must(t, s.FinishBatch(ctx, testApprovalID, [][]int{{1}, {2}, {2}, {9}}, "z", "y", "x", "dropped"))
	e := groupsOf(t, s)
	if got := e.GroupsOf(1); !slices.Equal(got, []string{"z"}) {
		t.Errorf("entry 1 = %q", got)
	}
	if got := e.GroupsOf(2); !slices.Equal(got, []string{"x", "y"}) {
		t.Errorf("entry 2 = %q (sorted, both)", got)
	}
	if _, ok := e.Groups["9"]; ok {
		t.Errorf("a group for an entry that is gone: %v", e.Groups)
	}
	if e.Edited() {
		t.Errorf("groups alone make the approval edited: %+v", e)
	}
}

func TestFinishBatchGroupOnceAndNone(t *testing.T) {
	s := approvalStore(t)
	ctx, _ := buildBatch(t, s)
	must(t, s.FinishBatch(ctx, testApprovalID, [][]int{{1}, {2}, {2}}, "", "g", "g"))
	e := groupsOf(t, s)
	if got := e.GroupsOf(2); !slices.Equal(got, []string{"g"}) {
		t.Errorf("entry 2 = %q", got)
	}
	if e.Groups != nil && e.Groups["1"] != nil {
		t.Errorf("entry 1 has groups: %v", e.Groups)
	}
	// none given at all: no groups column content
	s2 := approvalStore(t)
	ctx2, _ := buildBatch(t, s2)
	must(t, s2.FinishBatch(ctx2, testApprovalID, [][]int{{1}, {2}}))
	if g := groupsOf(t, s2).Groups; len(g) != 0 {
		t.Errorf("groups = %v", g)
	}
}

// A name approval.ValidGroup refuses is never stored (the entry points check first; the
// column is right whatever calls it), and the batch is not finished by it.
func TestFinishBatchRefusesBadGroupName(t *testing.T) {
	for _, g := range []string{"a b", "a\x1b[2J", "組", strings.Repeat("g", 65), "a\n"} {
		s := approvalStore(t)
		ctx, _ := buildBatch(t, s)
		err := s.FinishBatch(ctx, testApprovalID, [][]int{{1}, {2}}, "ok", g)
		if err == nil {
			t.Errorf("%q taken", g)
			continue
		}
		if len(groupsOf(t, s).Groups) != 0 {
			t.Errorf("%q: something was kept: %v", g, groupsOf(t, s).Groups)
		}
		if _, building, _ := approvalRow(t, s, testApprovalID); building == approval.BuildDone {
			t.Errorf("%q: the batch was finished with a bad group", g)
		}
	}
}

// The list shows the first line of a reason (split at U+2028 too) and how many entries
// went; a reason that is long, or holds what changes how text reads, is not cut here (the
// screens make it visible).
func TestListApprovalsRationaleHeadAndSent(t *testing.T) {
	s := approvalStore(t)
	why := "first line second\nthird"
	ctx := asBatch(testApprovalID, why)
	must(t, s.UpdateTaskLocal(ctx, "t1", map[string]any{"due_on": "2026-12-24"}, testNow))
	must(t, s.UpdateTaskLocal(ctx, "t2", map[string]any{"name": "n"}, testNow))
	must(t, s.FinishBatch(ctx, testApprovalID, [][]int{{1}, {2}}))
	must(t, s.SealApproval(context.Background(), testApprovalID, testNow))
	items, err := s.ListApprovals(context.Background(), false)
	must(t, err)
	if len(items) != 1 || items[0].RationaleHead != "first line" || items[0].Ops != 2 || items[0].SentOps != 0 || !items[0].HasRationale {
		t.Fatalf("items = %+v", items)
	}
	// an entry sent
	if _, err := s.db.Exec("UPDATE outbox SET state = 'sent' WHERE approval_id = ? AND approval_seq = 1", testApprovalID); err != nil {
		t.Fatal(err)
	}
	items, err = s.ListApprovals(context.Background(), false)
	must(t, err)
	if len(items) != 1 || items[0].SentOps != 1 {
		t.Fatalf("sent = %+v", items)
	}
}

// Only a batch left failed to be built is listed as such: not one being built, taken back
// or built.
func TestListBuildFailedApprovalsOnlyFailed(t *testing.T) {
	s := approvalStore(t)
	none, err := s.ListBuildFailedApprovals(context.Background())
	must(t, err)
	if len(none) != 0 {
		t.Fatalf("none = %+v", none)
	}
	ctx, g := buildBatch(t, s) // being built
	if l, _ := s.ListBuildFailedApprovals(context.Background()); len(l) != 0 {
		t.Fatalf("being built is listed: %+v", l)
	}
	_, err = s.CreateTaskLocal(tuiCtx(), NewTask{Name: "手元", ParentGID: g}, testNow)
	must(t, err)
	_, err = s.AbandonApproval(ctx, testApprovalID)
	must(t, err)
	l, err := s.ListBuildFailedApprovals(context.Background())
	must(t, err)
	if len(l) != 1 || l[0].ID != testApprovalID || l[0].State != approval.StateBuildFailed {
		t.Fatalf("failed = %+v", l)
	}
	// its outside is named, in the order the TUI shows it
	out, err := s.ApprovalOutside(context.Background(), testApprovalID)
	must(t, err)
	if len(out) == 0 || out[0].Name != "手元" {
		t.Fatalf("outside = %+v", out)
	}
	// discarded: no longer listed as failed
	must(t, s.DiscardApproval(tuiCtx(), testApprovalID, testNow, false))
	if l, _ := s.ListBuildFailedApprovals(context.Background()); len(l) != 0 {
		t.Fatalf("after discard = %+v", l)
	}
}
