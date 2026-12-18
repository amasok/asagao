package store

import (
	"context"
	"errors"
	"testing"

	"github.com/amasok/asagao/internal/audit"
	"github.com/amasok/asagao/internal/domain/approval"
	"github.com/amasok/asagao/internal/readmodel"
)

// Attack tests of stage 5 (Issue #294, design-web-edit.md 2 章): ApplyApprovalEdits is
// all or nothing, a DryRun keeps nothing, and asagao web's context changes an approval
// only with the mark of a checked passkey.

func webCtxOf() context.Context {
	return audit.WithWho(context.Background(), audit.Who{By: audit.ByWeb, Tool: audit.ToolApprove})
}

func verifiedCtx() context.Context { return approval.WithWebVerified(webCtxOf()) }

func batchOf(t *testing.T, s *Store, edits ...readmodel.EditRequest) readmodel.EditBatch {
	t.Helper()
	return readmodel.EditBatch{ID: testApprovalID, Fingerprint: shownNow(t, s), Edits: edits, At: testNow}
}

func assigneeEdit(seq int, v any) readmodel.EditRequest {
	return readmodel.EditRequest{Seq: seq, Set: map[string]any{"assignee": v}}
}

// 1: one refused edit of several keeps none of them (payloads, cache, edits, fingerprint).
func TestAttackApplyEditsOneRefusedKeepsNone(t *testing.T) {
	s := fieldsStore(t)
	fieldBatch(t, s)
	before, fp := dump(t, s), shownNow(t, s)
	for name, b := range map[string]readmodel.EditBatch{
		"second edit refused": batchOf(t, s, assigneeEdit(1, "u3"), readmodel.EditRequest{Seq: 2, Set: map[string]any{"tag": "gx"}}),
		"unknown entry":       batchOf(t, s, assigneeEdit(1, "u3"), assigneeEdit(99, "u3")),
		"wrong type":          batchOf(t, s, assigneeEdit(1, "u3"), assigneeEdit(1, 5)),
		"row refused after edit": func() readmodel.EditBatch {
			b := batchOf(t, s, assigneeEdit(1, "u3"))
			b.Rows = []readmodel.AddRow{{Kind: "add_follower", Target: "t1", Fields: map[string]any{"user": "uw"}}} // other workspace's
			return b
		}(),
		"exclude of nothing after edit": func() readmodel.EditBatch {
			b := batchOf(t, s, assigneeEdit(1, "u3"))
			b.Exclude, b.Range = []int{99}, []int{99}
			return b
		}(),
		"range mismatch after edit": func() readmodel.EditBatch {
			b := batchOf(t, s, assigneeEdit(1, "u3"))
			b.Exclude, b.Range = []int{2}, []int{2, 3}
			return b
		}(),
	} {
		res, err := s.ApplyApprovalEdits(verifiedCtx(), b)
		if err == nil && !res.Changed {
			t.Errorf("%s: taken", name)
		}
		if got := dump(t, s); got != before {
			t.Errorf("%s: kept something:\n%s", name, diffDump(before, got))
		}
		if shownNow(t, s) != fp {
			t.Errorf("%s: fingerprint changed", name)
		}
	}
}

// 1: the Exclude's range of the person (what goes) not being what goes: Changed, nothing
// kept, After empty.
func TestAttackApplyEditsRangeMismatchIsChanged(t *testing.T) {
	s := fieldsStore(t)
	fieldBatch(t, s)
	before := dump(t, s)
	for _, rng := range [][]int{nil, {3}, {2, 3}, {1, 2}} {
		b := batchOf(t, s)
		b.Exclude, b.Range = []int{2}, rng
		res, err := s.ApplyApprovalEdits(verifiedCtx(), b)
		if err != nil || !res.Changed || res.After != nil {
			t.Errorf("range %v: res=%+v err=%v", rng, res, err)
		}
		if got := dump(t, s); got != before {
			t.Errorf("range %v kept something:\n%s", rng, diffDump(before, got))
		}
	}
	// the right range is kept
	b := batchOf(t, s)
	b.Exclude, b.Range = []int{2}, []int{2}
	if res, err := s.ApplyApprovalEdits(verifiedCtx(), b); err != nil || res.Changed {
		t.Fatalf("right range: %+v %v", res, err)
	}
	if got := dump(t, s); got == before {
		t.Error("the right range kept nothing")
	}
}

// 1: a DryRun that succeeds keeps nothing, says what would go and needs no Range; also
// from asagao web's context without the mark. A stale fingerprint is Changed.
func TestAttackApplyEditsDryRunKeepsNothing(t *testing.T) {
	s := fieldsStore(t)
	fieldBatch(t, s)
	before, fp := dump(t, s), shownNow(t, s)
	for name, ctx := range map[string]context.Context{"verified": verifiedCtx(), "unmarked web": webCtxOf(), "tui": tuiCtx()} {
		b := batchOf(t, s, assigneeEdit(1, "u3"))
		b.Rows = []readmodel.AddRow{{Kind: "add_follower", Target: "t1", Fields: map[string]any{"user": "u1"}}}
		b.Exclude = []int{2}
		b.DryRun = true
		res, err := s.ApplyApprovalEdits(ctx, b)
		if err != nil || res.Changed {
			t.Fatalf("%s: %+v %v", name, res, err)
		}
		if len(res.Before) != 3 || len(res.After) != 3 || len(res.Range.All) != 1 {
			t.Errorf("%s: before %d after %d range %v", name, len(res.Before), len(res.After), res.Range.All)
		}
		if got := dump(t, s); got != before {
			t.Errorf("%s: a dry run kept something:\n%s", name, diffDump(before, got))
		}
		if shownNow(t, s) != fp {
			t.Errorf("%s: fingerprint changed", name)
		}
	}
	b := batchOf(t, s, assigneeEdit(1, "u3"))
	b.Fingerprint, b.DryRun = "0000000000000000000000000000000000000000000000000000000000000000", true
	if res, err := s.ApplyApprovalEdits(webCtxOf(), b); err != nil || !res.Changed {
		t.Errorf("stale dry run: %+v %v", res, err)
	}
}

// 1: edits, a row and a taking out applied together are all kept, once.
func TestAttackApplyEditsAllTogether(t *testing.T) {
	s := fieldsStore(t)
	fieldBatch(t, s)
	b := batchOf(t, s, assigneeEdit(1, "u3"))
	b.Rows = []readmodel.AddRow{{Kind: "add_follower", Target: "t1", Fields: map[string]any{"user": "u1"}}}
	b.Exclude, b.Range = []int{2}, []int{2}
	res, err := s.ApplyApprovalEdits(verifiedCtx(), b)
	if err != nil || res.Changed {
		t.Fatalf("%+v %v", res, err)
	}
	if op := entryOf(t, s, 1); op.Payload["assignee"] != "u3" {
		t.Errorf("payload = %v", op.Payload)
	}
	rec, _ := s.GetApprovalRecord(context.Background(), testApprovalID)
	if len(rec.Ops) != 3 || rec.EditedBy != string(approval.ByWeb) {
		t.Errorf("ops = %d, edited by %q", len(rec.Ops), rec.EditedBy)
	}
}

// 2: without the mark every change of an approval from asagao web is refused (a batch
// that is not a DryRun too), and with it, another write and a restore are.
func TestAttackWebWithoutMarkRefused(t *testing.T) {
	s := fieldsStore(t)
	fieldBatch(t, s)
	before := dump(t, s)
	fp := shownNow(t, s)
	web := webCtxOf()
	row := []readmodel.AddRow{{Kind: "add_follower", Target: "t1", Fields: map[string]any{"user": "u1"}}}
	check := func(name string, err error) {
		t.Helper()
		if !errors.Is(err, approval.ErrNotEditor) {
			t.Errorf("%s = %v", name, err)
		}
	}
	_, err := s.EditApprovalEntry(web, readmodel.EditRequest{ID: testApprovalID, Fingerprint: fp, Seq: 1, Set: map[string]any{"assignee": "u3"}, At: testNow})
	check("edit", err)
	_, err = s.ExcludeApprovalEntries(web, readmodel.ExcludeRequest{ID: testApprovalID, Fingerprint: fp, Seqs: []int{2}, Range: []int{2}, At: testNow})
	check("exclude", err)
	_, err = s.AddApprovalRows(web, readmodel.AddRowsRequest{ID: testApprovalID, Fingerprint: fp, Rows: row, At: testNow})
	check("rows", err)
	_, err = s.ApplyApprovalEdits(web, readmodel.EditBatch{ID: testApprovalID, Fingerprint: fp, Edits: []readmodel.EditRequest{assigneeEdit(1, "u3")}, At: testNow})
	check("batch", err)
	if got := dump(t, s); got != before {
		t.Fatalf("something kept:\n%s", diffDump(before, got))
	}
	// an agent, even with the mark, and a decided or internal context
	agent := approval.WithWebVerified(audit.WithWho(context.Background(), audit.Who{By: "mcp:x"}))
	_, err = s.ApplyApprovalEdits(agent, readmodel.EditBatch{ID: testApprovalID, Fingerprint: fp, Edits: []readmodel.EditRequest{assigneeEdit(1, "u3")}, At: testNow})
	check("agent with the mark", err)
	dec := approval.WithDecision(verifiedCtx(), approval.Queue("x", "mcp:x", "t"))
	_, err = s.ApplyApprovalEdits(dec, readmodel.EditBatch{ID: testApprovalID, Fingerprint: fp, Edits: []readmodel.EditRequest{assigneeEdit(1, "u3")}, At: testNow})
	check("mark with a decision", err)
	_, err = s.ApplyApprovalEdits(audit.Internal(verifiedCtx()), readmodel.EditBatch{ID: testApprovalID, Fingerprint: fp, Edits: []readmodel.EditRequest{assigneeEdit(1, "u3")}, At: testNow})
	check("mark with internal", err)
	_, err = s.ApplyApprovalEdits(approval.Managing(verifiedCtx()), readmodel.EditBatch{ID: testApprovalID, Fingerprint: fp, Edits: []readmodel.EditRequest{assigneeEdit(1, "u3")}, At: testNow})
	check("mark with managing", err)
	// the dry run of a context with a decision / internal is refused as well
	_, err = s.ApplyApprovalEdits(dec, readmodel.EditBatch{ID: testApprovalID, Fingerprint: fp, Edits: []readmodel.EditRequest{assigneeEdit(1, "u3")}, DryRun: true, At: testNow})
	check("dry run with a decision", err)
	_, err = s.ApplyApprovalEdits(audit.Internal(webCtxOf()), readmodel.EditBatch{ID: testApprovalID, Fingerprint: fp, Edits: []readmodel.EditRequest{assigneeEdit(1, "u3")}, DryRun: true, At: testNow})
	check("dry run with internal", err)
	agentDry := audit.WithWho(context.Background(), audit.Who{By: "mcp:x"})
	_, err = s.ApplyApprovalEdits(agentDry, readmodel.EditBatch{ID: testApprovalID, Fingerprint: fp, Edits: []readmodel.EditRequest{assigneeEdit(1, "u3")}, DryRun: true, At: testNow})
	check("dry run of an agent", err)
	if got := dump(t, s); got != before {
		t.Fatalf("something kept:\n%s", diffDump(before, got))
	}
}

// 2: with the mark, no other write of asagao web's goes through, and a restore is refused.
func TestAttackWebMarkIsNotAWriteKey(t *testing.T) {
	s := fieldsStore(t)
	fieldBatch(t, s)
	// take entry 2 out as the web (verified), then try to put it back
	b := batchOf(t, s)
	b.Exclude, b.Range = []int{2}, []int{2}
	if res, err := s.ApplyApprovalEdits(verifiedCtx(), b); err != nil || res.Changed {
		t.Fatalf("%+v %v", res, err)
	}
	before := dump(t, s)
	_, err := s.RestoreApprovalEntries(verifiedCtx(), readmodel.RestoreRequest{ID: testApprovalID, Fingerprint: shownNow(t, s), Step: 1, At: testNow})
	if !errors.Is(err, approval.ErrNotEditor) {
		t.Errorf("restore = %v", err)
	}
	if err := s.UpdateTaskLocal(verifiedCtx(), "t1", map[string]any{"name": "x"}, testNow); !errors.Is(err, approval.ErrWebWrite) {
		t.Errorf("update = %v", err)
	}
	if _, err := s.AddTagLocal(verifiedCtx(), "t1", "g2", "", testNow); !errors.Is(err, approval.ErrWebWrite) {
		t.Errorf("add tag = %v", err)
	}
	if got := dump(t, s); got != before {
		t.Errorf("something kept:\n%s", diffDump(before, got))
	}
}
