package app_test

import (
	"context"
	"errors"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/amasok/asagao/internal/app"
	"github.com/amasok/asagao/internal/approvalkey"
	"github.com/amasok/asagao/internal/domain/approval"
	"github.com/amasok/asagao/internal/store"
)

// A batch's groups (Issue #294 段 2): checked before anything is written, kept by the
// entries the writes made (the groups of a write folded into an earlier entry too), and
// given back by the read path.
func TestBatchGroupsKeptByEntry(t *testing.T) {
	e := newBatchEnv(t)
	ws := fiveWrites()
	ws[0].Group, ws[1].Group, ws[2].Group = "v1.0", "v1.0", "v1.0"
	ws[3].Group = "dates_1" // folds nothing: its own entry
	res, err := e.run(agent(true), app.BatchInput{Writes: ws, Reason: "v1.0"})
	if err != nil {
		t.Fatal(err)
	}
	if res.Writes[0].Group != "v1.0" || res.Writes[4].Group != "" {
		t.Errorf("answer groups = %q, %q", res.Writes[0].Group, res.Writes[4].Group)
	}
	d, err := e.uc.ApprovalReads(func() time.Time { return e.now }).Show(context.Background(), batchID)
	if err != nil {
		t.Fatal(err)
	}
	want := map[int][]string{1: {"v1.0"}, 2: {"v1.0"}, 3: {"v1.0"}, 4: {"dates_1"}, 5: nil}
	for _, op := range d.Ops {
		if !slices.Equal(op.Groups, want[op.Seq]) {
			t.Errorf("op %d groups = %q, want %q", op.Seq, op.Groups, want[op.Seq])
		}
	}
}

// A write folded into an earlier write's entry adds its group to that entry.
func TestBatchGroupsOfAFoldedWrite(t *testing.T) {
	e := newBatchEnv(t)
	ws := []app.BatchWrite{
		{Op: "update_task", Group: "a", Args: map[string]any{"gid": "t1", "due_on": "2026-12-24"}},
		{Op: "update_task", Group: "b", Args: map[string]any{"gid": "t1", "due_on": "2026-12-25"}},
	}
	res, err := e.run(agent(true), app.BatchInput{Writes: ws})
	if err != nil {
		t.Fatal(err)
	}
	if res.Writes[1].FoldedInto != 1 {
		t.Fatalf("writes = %+v", res.Writes)
	}
	d, err := e.uc.ApprovalReads(func() time.Time { return e.now }).Show(context.Background(), batchID)
	if err != nil {
		t.Fatal(err)
	}
	if len(d.Ops) != 1 || !slices.Equal(d.Ops[0].Groups, []string{"a", "b"}) {
		t.Errorf("ops = %+v", d.Ops)
	}
}

// What discarding takes with it is checked again when it is discarded: more than the person
// was shown (added after DiscardPreview) refuses it, discarding nothing (review M3).
func TestDiscardShownRefusesWhatWasNotShown(t *testing.T) {
	e := newBatchEnv(t)
	res, err := e.run(agent(true), app.BatchInput{Writes: fiveWrites(), Reason: "r"})
	if err != nil {
		t.Fatal(err)
	}
	if err := e.st.SealApproval(context.Background(), batchID, e.now); err != nil {
		t.Fatal(err)
	}
	apv := &app.Approvals{Store: e.st, Key: approvalkey.New(filepath.Join(t.TempDir(), "asagao", approvalkey.FileName)),
		Clock: func() time.Time { return e.now }}
	shown, err := apv.DiscardPreview(tuiUser(), []string{batchID})
	if err != nil || len(shown) != 0 {
		t.Fatalf("shown = %+v, %v", shown, err)
	}
	// meanwhile a comment goes on the task the batch makes
	if _, err := e.st.AddCommentLocal(tuiUser(), res.Writes[0].GID, "手元のコメント", store.UserRef{GID: "me"}, e.now); err != nil {
		t.Fatal(err)
	}
	before := e.outboxCount()
	if err := apv.DiscardShown(tuiUser(), []string{batchID}, shown); !errors.Is(err, approval.ErrOutsideChanged) {
		t.Fatalf("err = %v, want ErrOutsideChanged", err)
	}
	if e.outboxCount() != before {
		t.Fatal("something was discarded")
	}
	if rec, err := e.st.GetApprovalRecord(context.Background(), batchID); err != nil || rec.State != approval.StateAwaiting {
		t.Fatalf("record = %+v, %v", rec.State, err)
	}
	// shown again, it is discarded with what was named
	shown, err = apv.DiscardPreview(tuiUser(), []string{batchID})
	if err != nil || len(shown) != 1 {
		t.Fatalf("shown = %+v, %v", shown, err)
	}
	if err := apv.DiscardShown(tuiUser(), []string{batchID}, shown); err != nil {
		t.Fatal(err)
	}
	if rec, err := e.st.GetApprovalRecord(context.Background(), batchID); err != nil || rec.State != approval.StateDiscarded {
		t.Fatalf("record = %+v, %v", rec.State, err)
	}
}

// A group's name other than 1 to 64 of A-Z a-z 0-9 - _ . is refused, naming the write,
// and nothing is written.
func TestBatchGroupNameRefused(t *testing.T) {
	bad := []string{" ", "v 1", "組", "a\x1bb", "a‮b", "a/b", "a:b", strings.Repeat("g", 65), "a\nb"}
	for _, g := range bad {
		e := newBatchEnv(t)
		before := e.outboxCount()
		ws := fiveWrites()
		ws[2].Group = g
		_, err := e.run(agent(true), app.BatchInput{Writes: ws})
		if err == nil {
			t.Errorf("group %q was taken", g)
			continue
		}
		var be *app.BatchError
		if !errors.As(err, &be) || be.N != 3 {
			t.Errorf("group %q: err = %v, want the 3rd write's", g, err)
		}
		if e.outboxCount() != before {
			t.Errorf("group %q: something was written", g)
		}
	}
	e := newBatchEnv(t)
	ws := fiveWrites()
	ws[0].Group = strings.Repeat("g", 64)
	ws[1].Group = "A-z_0.9"
	if _, err := e.run(agent(true), app.BatchInput{Writes: ws}); err != nil {
		t.Errorf("valid groups: %v", err)
	}
}
