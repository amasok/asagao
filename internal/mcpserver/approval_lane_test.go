package mcpserver

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/amasok/asagao/internal/domain/approval"
	"github.com/amasok/asagao/internal/readmodel"
)

// The lane of the approvals (Issue #303, openspec/changes/archive/2026-12-19-approval-name design.md 2.2・4 章).

func TestApprovalLaneFromServerAndCall(t *testing.T) {
	s, _, writes := approvalServer(t)
	s.Lane = "prj-a"
	cs := connectAsEn(t, s, "claude-code")
	var w WriteOutput
	mustCall(t, cs, "update_task", map[string]any{"gid": "t1", "due_on": "2026-12-24"}, &w)
	if !w.AwaitingApproval || w.Lane != "prj-a" {
		t.Fatalf("server's lane: %+v", w)
	}
	mustCall(t, cs, "add_comment", map[string]any{"gid": "t1", "text": "確認しました", "lane": "prj-b"}, &w)
	if !w.AwaitingApproval || w.Lane != "prj-b" {
		t.Fatalf("call's lane: %+v", w)
	}
	var b WriteBatchOutput
	mustCall(t, cs, "write_batch", map[string]any{"lane": "prj-c", "writes": []any{
		map[string]any{"op": "update_task", "args": map[string]any{"gid": "t1", "name": "新しい名前"}}}}, &b)
	if !b.AwaitingApproval || b.Lane != "prj-c" {
		t.Fatalf("batch's lane: %+v", b)
	}
	var l readmodel.ApprovalList
	mustCall(t, cs, "list_approvals", map[string]any{}, &l)
	lanes := map[string]int{}
	for _, it := range l.Approvals {
		lanes[it.Lane]++
	}
	if len(l.Approvals) != 3 || lanes["prj-a"] != 1 || lanes["prj-b"] != 1 || lanes["prj-c"] != 1 {
		t.Fatalf("listed %+v", l.Approvals)
	}
	mustCall(t, cs, "list_approvals", map[string]any{"lane": "prj-b"}, &l)
	if len(l.Approvals) != 1 || l.Approvals[0].Lane != "prj-b" {
		t.Fatalf("filtered %+v", l.Approvals)
	}
	var one readmodel.ApprovalShow
	mustCall(t, cs, "get_approval", map[string]any{"id": l.Approvals[0].ID}, &one)
	if one.Approval.Lane != "prj-b" {
		t.Fatalf("get_approval lane %q", one.Approval.Lane)
	}
	wantError(t, cs, "list_approvals", map[string]any{"lane": ".."}, "lane")
	if *writes != 0 {
		t.Fatalf("Asana got %d writes", *writes)
	}
}

// A lane not well formed writes nothing, whether approval is required or not (design.md 2.2).
func TestApprovalBadLaneWritesNothing(t *testing.T) {
	for _, required := range []bool{true, false} {
		s, st, writes := approvalServer(t)
		s.RequireApproval = required
		cs := connectAsEn(t, s, "claude-code")
		for _, bad := range []string{"..", ".", "-x", "a b", " prj", "\x1b[31m", "ｐｒｊ", strings.Repeat("a", 65)} {
			res := call(t, cs, "update_task", map[string]any{"gid": "t1", "due_on": "2026-12-24", "lane": bad}, nil)
			if !res.IsError {
				t.Fatalf("required %v, %q: no error", required, bad)
			}
		}
		aw, _, _ := st.ApprovalCounts(context.Background())
		p, c, f, _ := st.OutboxCounts(context.Background())
		if aw != 0 || p+c+f != 0 || *writes != 0 {
			t.Fatalf("required %v: awaiting %d, outbox %d/%d/%d, Asana %d", required, aw, p, c, f, *writes)
		}
	}
}

// Not waiting for approval, the lane is kept nowhere and not in the answer (design.md 12 章 3).
func TestApprovalLaneOffKeptNowhere(t *testing.T) {
	s, st, _ := approvalServer(t)
	s.RequireApproval = false
	s.PullOnly = true // (queued for the user's sync: the fake Asana answers no read back)
	s.Lane = "prj-a"
	cs := connectAsEn(t, s, "claude-code")
	var w WriteOutput
	mustCall(t, cs, "update_task", map[string]any{"gid": "t1", "due_on": "2026-12-24", "lane": "prj-b"}, &w)
	if w.AwaitingApproval || w.Lane != "" {
		t.Fatalf("answer %+v", w)
	}
	if items, _ := st.ListApprovals(context.Background(), true); len(items) != 0 {
		t.Fatalf("approvals %+v", items)
	}
}

// --allow-write update_task:due_on lets an update_task with a lane through; update_task:lane
// is refused as an argument any allowance brings (design.md 2.2).
func TestApprovalLaneAndAllowWrite(t *testing.T) {
	if _, err := ParseAllowWrite([]string{"update_task:lane"}); err == nil {
		t.Fatal("update_task:lane allowed")
	}
	s, _, _ := approvalServer(t)
	a, err := ParseAllowWrite([]string{"update_task:due_on"})
	if err != nil {
		t.Fatal(err)
	}
	s.AllowWrite = a
	cs := connectAsEn(t, s, "claude-code")
	var w WriteOutput
	mustCall(t, cs, "update_task", map[string]any{"gid": "t1", "due_on": "2026-12-24", "lane": "prj-a"}, &w)
	if !w.AwaitingApproval || w.Lane != "prj-a" {
		t.Fatalf("answer %+v", w)
	}
}

// Arguments that cannot be read are refused, not taken as the server's lane.
func TestCallLaneUnreadable(t *testing.T) {
	s := &Server{Lane: "prj-a"}
	for _, tc := range []struct {
		args, want string
		bad        bool
	}{
		{"", "prj-a", false}, {`{}`, "prj-a", false}, {`{"lane":""}`, "prj-a", false}, {`{"lane":"prj-b"}`, "prj-b", false},
		{`{"lane":5}`, "", true}, {`{"lane":"prj-b"`, "", true}, {`["prj-b"]`, "", true}, {`{"lane":".."}`, "", true},
	} {
		req := &mcp.CallToolRequest{Params: &mcp.CallToolParamsRaw{Arguments: json.RawMessage(tc.args)}}
		lane, err := s.callLane(req)
		if lane != tc.want || errors.Is(err, approval.ErrBadLane) != tc.bad || (err != nil) != tc.bad {
			t.Errorf("%q: lane %q, %v", tc.args, lane, err)
		}
	}
}

// The read tools do not take lane (only the tools that may queue an approval do).
func TestApprovalLaneOnlyOnWriteTools(t *testing.T) {
	s, _, _ := approvalServer(t)
	cs := connectAsEn(t, s, "claude-code")
	res := call(t, cs, "get_task", map[string]any{"gid": "t1", "lane": "prj-a"}, nil)
	if !res.IsError {
		t.Fatal("get_task took lane")
	}
}
