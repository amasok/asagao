package mcpserver

import (
	"context"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/amasok/asagao/internal/readmodel"
	"github.com/amasok/asagao/internal/wire"
)

func batchPlanArgs() map[string]any {
	return map[string]any{
		"reason": "Put the dates in line",
		"writes": []any{
			map[string]any{"op": "update_task", "group": "v1.0", "args": map[string]any{"gid": "t1", "due_on": "2026-12-24"}},
			map[string]any{"op": "add_comment", "group": "v1.0", "args": map[string]any{"gid": "t1", "text": "moved"}},
			map[string]any{"op": "update_task", "args": map[string]any{"gid": "t2", "name": "ソファ"}},
		},
	}
}

// write_batch is not offered with --read-only, and is with --pull-only (it only queues).
func TestWriteBatchListedByMode(t *testing.T) {
	ro := connectEn(t, &Server{app: wire.AgentUseCases(seed(t)), ReadOnly: true})
	if slices.Contains(listedTools(t, ro), "write_batch") {
		t.Error("write_batch listed with --read-only")
	}
	po := connectEn(t, &Server{app: wire.AgentUseCases(seed(t)), PullOnly: true})
	if !slices.Contains(listedTools(t, po), "write_batch") {
		t.Error("write_batch hidden with --pull-only")
	}
}

// --allow-write write_batch alone allows nothing it makes: each write is checked as its
// own tool, and the answer to one refused is as the tool's own.
func TestWriteBatchAllowNameAloneAllowsNothing(t *testing.T) {
	ctx := context.Background()
	s, st := allowServer(t, filepath.Join(t.TempDir(), "audit.log"), "write_batch")
	cs := connectEn(t, s)
	before, _, _, _ := st.OutboxCounts(ctx)
	for _, op := range []map[string]any{
		{"op": "update_task", "args": map[string]any{"gid": "t1", "due_on": "2026-12-24"}},
		{"op": "add_comment", "args": map[string]any{"gid": "t1", "text": "x"}},
		{"op": "create_task", "args": map[string]any{"name": "x", "project": "p1"}},
		{"op": "move_task", "args": map[string]any{"gid": "t1", "project": "p1", "section": "s2"}},
		{"op": "set_parent", "args": map[string]any{"gid": "t1", "parent": "t2"}},
	} {
		wantError(t, cs, "write_batch", map[string]any{"writes": []any{op}}, "not allowed")
	}
	if after, _, _, _ := st.OutboxCounts(ctx); after != before {
		t.Fatalf("outbox %d -> %d", before, after)
	}
	// dry_run refuses just the same (it is no way to learn what would be written)
	wantError(t, cs, "write_batch", map[string]any{"dry_run": true, "writes": []any{
		map[string]any{"op": "update_task", "args": map[string]any{"gid": "t1", "due_on": "2026-12-24"}}}}, "not allowed")
}

// create_task allowed whole still needs what update_task's arguments need for a type: the
// batch's create is refused as create_task is, and so nothing before it is written.
func TestWriteBatchCreateTaskAsItsOwnTool(t *testing.T) {
	ctx := context.Background()
	s, st := allowServer(t, filepath.Join(t.TempDir(), "audit.log"), "write_batch", "create_task", "update_task:due_on")
	cs := connectEn(t, s)
	before, _, _, _ := st.OutboxCounts(ctx)
	solo := wantError(t, cs, "create_task", map[string]any{"name": "m", "project": "p1", "resource_subtype": "milestone"}, "resource_subtype")
	in := wantError(t, cs, "write_batch", map[string]any{"writes": []any{
		map[string]any{"op": "update_task", "args": map[string]any{"gid": "t1", "due_on": "2026-12-24"}},
		map[string]any{"op": "create_task", "args": map[string]any{"name": "m", "project": "p1", "resource_subtype": "milestone"}},
	}}, "resource_subtype", "write 2")
	_ = solo
	_ = in
	if after, _, _, _ := st.OutboxCounts(ctx); after != before {
		t.Fatalf("outbox %d -> %d", before, after)
	}
}

// A reason over its bounds, or with a control character, is refused and nothing is
// written; one at the edge is kept.
func TestWriteBatchReasonBounds(t *testing.T) {
	s, st, _ := approvalServer(t)
	cs := connectAsEn(t, s, "claude-code")
	for _, why := range []string{strings.Repeat("a", 501), strings.Repeat("x\n", 20) + "x", "a\x1b[2Jb", "a\x00b", "a\rb", strings.Repeat("\U0001F600", 501)} {
		args := batchPlanArgs()
		args["reason"] = why
		wantError(t, cs, "write_batch", args)
	}
	if n, _, _ := st.ApprovalCounts(context.Background()); n != 0 {
		t.Fatalf("%d approvals after refused reasons", n)
	}
	for _, why := range []string{strings.Repeat("a", 500), strings.Repeat("x ", 19) + "x", "tab\tok\nnl"} {
		args := batchPlanArgs()
		args["reason"] = why
		var out WriteBatchOutput
		mustCall(t, cs, "write_batch", args, &out)
		if !out.AwaitingApproval || !out.ReasonKept {
			t.Errorf("%q: %+v", why, out)
		}
	}
}

// The approval write_batch makes, read back: reason, entries numbered by write, groups.
func TestWriteBatchApprovalReadBack(t *testing.T) {
	s, st, writes := approvalServer(t)
	cs := connectAsEn(t, s, "claude-code")
	var out WriteBatchOutput
	mustCall(t, cs, "write_batch", batchPlanArgs(), &out)
	if !out.AwaitingApproval || out.Sent || out.ApprovalID == "" || len(out.Writes) != 3 || !out.ReasonKept {
		t.Fatalf("out = %+v", out)
	}
	if out.Writes[0].Group != "v1.0" || out.Writes[2].Group != "" {
		t.Errorf("groups = %+v", out.Writes)
	}
	var show readmodel.ApprovalShow
	mustCall(t, cs, "get_approval", map[string]any{"id": out.ApprovalID}, &show)
	d := show.Approval
	if d.Rationale != "Put the dates in line" {
		t.Errorf("rationale = %q", d.Rationale)
	}
	var got []string
	for _, op := range d.Ops {
		got = append(got, strings.Join(append([]string{op.Op, string(rune('0' + op.InputN))}, op.Groups...), "|"))
	}
	if len(d.Ops) != 3 || d.Ops[0].InputN != 1 || d.Ops[1].InputN != 2 || d.Ops[2].InputN != 3 ||
		!slices.Equal(d.Ops[0].Groups, []string{"v1.0"}) || !slices.Equal(d.Ops[1].Groups, []string{"v1.0"}) || len(d.Ops[2].Groups) != 0 {
		t.Errorf("ops = %v", got)
	}
	if *writes != 0 {
		t.Errorf("Asana got %d writes", *writes)
	}
	// a group name that is not valid is refused, nothing more is queued
	n, _, _ := st.ApprovalCounts(context.Background())
	bad := batchPlanArgs()
	bad["writes"].([]any)[1].(map[string]any)["group"] = "v1.0\n[group sent]"
	wantError(t, cs, "write_batch", bad, "group")
	if n2, _, _ := st.ApprovalCounts(context.Background()); n2 != n {
		t.Errorf("approvals %d -> %d", n, n2)
	}
	// the list says how many entries it has
	var l readmodel.ApprovalList
	mustCall(t, cs, "list_approvals", map[string]any{}, &l)
	if len(l.Approvals) != 1 || l.Approvals[0].Ops != 3 || !l.Approvals[0].HasRationale {
		t.Errorf("list = %+v", l.Approvals)
	}
}
