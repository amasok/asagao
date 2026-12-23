package mcpserver

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/amasok/asagao/internal/readmodel"
)

// Attacks on the lane of the approvals (Issue #303, openspec/changes/archive/2026-12-19-approval-name design.md 2.2・12 章).

func laneCount(t *testing.T, cs *mcp.ClientSession) (total int, byLane map[string]int) {
	t.Helper()
	var l readmodel.ApprovalList
	mustCall(t, cs, "list_approvals", map[string]any{}, &l)
	byLane = map[string]int{}
	for _, it := range l.Approvals {
		byLane[it.Lane]++
	}
	return len(l.Approvals), byLane
}

// lane: "" given by the call is no lane of its own: the server's applies (and none when the
// server has none).
func TestLaneAttackExplicitEmptyLaneIsServers(t *testing.T) {
	s, _, _ := approvalServer(t)
	s.Lane = "srv"
	cs := connectAsEn(t, s, "claude-code")
	var w WriteOutput
	mustCall(t, cs, "update_task", map[string]any{"gid": "t1", "due_on": "2026-12-24", "lane": ""}, &w)
	if !w.AwaitingApproval || w.Lane != "srv" {
		t.Fatalf("empty lane with a server lane: %+v", w)
	}
	var b WriteBatchOutput
	mustCall(t, cs, "write_batch", map[string]any{"lane": "", "writes": []any{
		map[string]any{"op": "update_task", "args": map[string]any{"gid": "t1", "name": "n"}}}}, &b)
	if b.Lane != "srv" {
		t.Fatalf("batch empty lane: %+v", b)
	}

	s2, _, _ := approvalServer(t)
	cs2 := connectAsEn(t, s2, "claude-code")
	mustCall(t, cs2, "update_task", map[string]any{"gid": "t1", "due_on": "2026-12-24", "lane": ""}, &w)
	if !w.AwaitingApproval || w.Lane != "" {
		t.Fatalf("empty lane, no server lane: %+v", w)
	}
}

// The bounds of the form: 64 is a lane, 65 is not; case is kept and compared exactly; a
// trailing newline, a NUL, a tab and non-ASCII digits are not lanes.
func TestLaneAttackFormBoundaries(t *testing.T) {
	s, _, writes := approvalServer(t)
	cs := connectAsEn(t, s, "claude-code")
	ok64 := "A" + strings.Repeat("b", 63)
	var w WriteOutput
	mustCall(t, cs, "update_task", map[string]any{"gid": "t1", "due_on": "2026-12-24", "lane": ok64}, &w)
	if w.Lane != ok64 {
		t.Fatalf("64 chars: %+v", w)
	}
	mustCall(t, cs, "update_task", map[string]any{"gid": "t1", "due_on": "2026-12-25", "lane": "0"}, &w)
	mustCall(t, cs, "update_task", map[string]any{"gid": "t1", "due_on": "2026-12-26", "lane": "a.b_c-d"}, &w)
	if w.Lane != "a.b_c-d" {
		t.Fatalf("inner symbols: %+v", w)
	}
	before, _ := laneCount(t, cs)
	for _, bad := range []string{
		ok64 + "x", "prj\n", "\nprj", "prj\x00", "\x00", "pr\tj", "prj ", "_x", ".x", "-x", "٣x", "prj/..", "p/q", "p\\q",
		"prj‮", "prj​", "ｐ", "pré", strings.Repeat("a", 1000),
	} {
		res := call(t, cs, "update_task", map[string]any{"gid": "t1", "due_on": "2026-12-27", "lane": bad}, nil)
		if !res.IsError {
			t.Errorf("%q: no error", bad)
		}
		if msg := toolError(res); strings.ContainsAny(msg, "\x1b‮​") {
			t.Errorf("%q: the error echoes a control character: %q", bad, msg)
		}
	}
	if after, _ := laneCount(t, cs); after != before {
		t.Fatalf("approvals %d -> %d", before, after)
	}
	if *writes != 0 {
		t.Fatalf("Asana got %d writes", *writes)
	}
}

// Prj and prj are two lanes, for the filter too.
func TestLaneAttackCaseSensitiveFilter(t *testing.T) {
	s, _, _ := approvalServer(t)
	cs := connectAsEn(t, s, "claude-code")
	var w WriteOutput
	mustCall(t, cs, "update_task", map[string]any{"gid": "t1", "due_on": "2026-12-24", "lane": "Prj"}, &w)
	mustCall(t, cs, "update_task", map[string]any{"gid": "t1", "due_on": "2026-12-25", "lane": "prj"}, &w)
	var l readmodel.ApprovalList
	for lane, want := range map[string]int{"Prj": 1, "prj": 1, "PRJ": 0, "pr": 0, "prj2": 0, "": 2} {
		mustCall(t, cs, "list_approvals", map[string]any{"lane": lane}, &l)
		if len(l.Approvals) != want {
			t.Errorf("filter %q: %d approvals, want %d", lane, len(l.Approvals), want)
		}
	}
	// a filter is not a pattern
	for _, pat := range []string{"%", "_", "pr%", "p_j", "*", "prj' OR '1'='1"} {
		res := call(t, cs, "list_approvals", map[string]any{"lane": pat}, &l)
		if !res.IsError && len(l.Approvals) != 0 {
			t.Errorf("filter %q matched %d", pat, len(l.Approvals))
		}
	}
}

// write_batch takes lane at its top and not in a write's args (one approval, one lane).
func TestLaneAttackBatchItemArgsLane(t *testing.T) {
	s, _, writes := approvalServer(t)
	cs := connectAsEn(t, s, "claude-code")
	before, _ := laneCount(t, cs)
	for _, item := range []map[string]any{
		{"op": "update_task", "args": map[string]any{"gid": "t1", "name": "n", "lane": "item"}},
		{"op": "add_comment", "args": map[string]any{"gid": "t1", "text": "x", "lane": "item"}},
		{"op": "update_task", "args": map[string]any{"gid": "t1", "name": "n", "Lane": "item"}},
	} {
		res := call(t, cs, "write_batch", map[string]any{"lane": "top", "writes": []any{item}}, nil)
		if !res.IsError {
			// then it must at least not have taken the item's lane
			_, by := laneCount(t, cs)
			if by["item"] != 0 {
				t.Errorf("%v: an item's lane was taken: %v", item, by)
			}
			t.Errorf("%v: a write's own lane was accepted without an error", item)
		}
	}
	if after, by := laneCount(t, cs); after != before || by["item"] != 0 {
		t.Fatalf("approvals %d -> %d (%v)", before, after, by)
	}
	if *writes != 0 {
		t.Fatalf("Asana got %d writes", *writes)
	}
}

// A bad lane of write_batch writes nothing, and one that is good is the whole batch's.
func TestLaneAttackBatchBadAndGood(t *testing.T) {
	for _, required := range []bool{true, false} {
		s, st, writes := approvalServer(t)
		s.RequireApproval = required
		cs := connectAsEn(t, s, "claude-code")
		for _, bad := range []string{"..", "a b", strings.Repeat("a", 65), "x\x1b"} {
			res := call(t, cs, "write_batch", map[string]any{"lane": bad, "writes": []any{
				map[string]any{"op": "update_task", "args": map[string]any{"gid": "t1", "name": "n"}}}}, nil)
			if !res.IsError {
				t.Errorf("required %v %q: no error", required, bad)
			}
		}
		aw, _, _ := st.ApprovalCounts(context.Background())
		p, c, f, _ := st.OutboxCounts(context.Background())
		if aw != 0 || p+c+f != 0 || *writes != 0 {
			t.Fatalf("required %v: awaiting %d, outbox %d/%d/%d, Asana %d", required, aw, p, c, f, *writes)
		}
	}
	s, _, _ := approvalServer(t)
	cs := connectAsEn(t, s, "claude-code")
	var b WriteBatchOutput
	mustCall(t, cs, "write_batch", map[string]any{"lane": "top", "writes": []any{
		map[string]any{"op": "update_task", "args": map[string]any{"gid": "t1", "name": "a"}},
		map[string]any{"op": "add_comment", "args": map[string]any{"gid": "t1", "text": "b"}}}}, &b)
	if b.Lane != "top" {
		t.Fatalf("%+v", b)
	}
	_, by := laneCount(t, cs)
	if by["top"] != 1 {
		t.Fatalf("lanes %v", by)
	}
}

// dry_run writes nothing: no approval, no lane left, and none in the answer.
func TestLaneAttackDryRunKeepsNoLane(t *testing.T) {
	s, _, writes := approvalServer(t)
	s.Lane = "srv"
	cs := connectAsEn(t, s, "claude-code")
	var w WriteOutput
	mustCall(t, cs, "add_comment", map[string]any{"gid": "t1", "text": "x", "lane": "call", "dry_run": true}, &w)
	if w.AwaitingApproval || w.Lane != "" {
		t.Fatalf("add_comment dry_run: %+v", w)
	}
	var b WriteBatchOutput
	mustCall(t, cs, "write_batch", map[string]any{"lane": "call", "dry_run": true, "writes": []any{
		map[string]any{"op": "update_task", "args": map[string]any{"gid": "t1", "name": "n"}}}}, &b)
	if b.AwaitingApproval || b.Lane != "" || b.ApprovalID != "" {
		t.Fatalf("write_batch dry_run: %+v", b)
	}
	if total, _ := laneCount(t, cs); total != 0 {
		t.Fatalf("%d approvals after dry runs", total)
	}
	if *writes != 0 {
		t.Fatalf("Asana got %d writes", *writes)
	}
}

// A lane in a key of another case or of another type is no lane: the schema refuses, and
// nothing is queued.
func TestLaneAttackWrongKeysAndTypes(t *testing.T) {
	s, _, _ := approvalServer(t)
	cs := connectAsEn(t, s, "claude-code")
	for _, extra := range []map[string]any{
		{"Lane": "x"}, {"LANE": "x"}, {"lane ": "x"}, {"lanes": "x"},
		{"lane": 5}, {"lane": true}, {"lane": []any{"x"}}, {"lane": map[string]any{"a": 1}},
	} {
		args := map[string]any{"gid": "t1", "due_on": "2026-12-24"}
		for k, v := range extra {
			args[k] = v
		}
		if res := call(t, cs, "update_task", args, nil); !res.IsError {
			t.Errorf("%v: no error", extra)
		}
	}
	if total, _ := laneCount(t, cs); total != 0 {
		t.Fatalf("%d approvals queued", total)
	}
}

// Calls at once, each with its own lane: every approval has the lane of its own call.
func TestLaneAttackConcurrentCalls(t *testing.T) {
	s, _, _ := approvalServer(t)
	s.Lane = "srv"
	cs := connectAsEn(t, s, "claude-code")
	const n = 12
	type got struct{ want, lane, id string }
	results := make([]got, n)
	var wg sync.WaitGroup
	for i := range n {
		wg.Add(1)
		go func() {
			defer wg.Done()
			want := fmt.Sprintf("lane-%d", i)
			args := map[string]any{"gid": "t1", "text": fmt.Sprintf("c%d", i), "lane": want}
			if i%4 == 3 {
				delete(args, "lane") // the server's
				want = "srv"
			}
			res, err := cs.CallTool(context.Background(), &mcp.CallToolParams{Name: "add_comment", Arguments: args})
			if err != nil || res.IsError {
				t.Errorf("call %d: %v %v", i, err, res)
				return
			}
			m, _ := res.StructuredContent.(map[string]any)
			results[i] = got{want: want, id: fmt.Sprint(m["approval_id"]), lane: fmt.Sprint(m["lane"])}
		}()
	}
	wg.Wait()
	var l readmodel.ApprovalList
	mustCall(t, cs, "list_approvals", map[string]any{}, &l)
	byID := map[string]string{}
	for _, it := range l.Approvals {
		byID[it.ID] = it.Lane
	}
	for i, r := range results {
		if r.lane != r.want || byID[r.id] != r.want {
			t.Errorf("call %d: answered %q, stored %q, want %q", i, r.lane, byID[r.id], r.want)
		}
	}
}

// Every tool that may queue an approval takes lane (maxLength 64), and no other does.
func TestLaneAttackSchemas(t *testing.T) {
	s, _, _ := approvalServer(t)
	cs := connectAsEn(t, s, "claude-code")
	tools, err := cs.ListTools(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, tool := range tools.Tools {
		sc, _ := tool.InputSchema.(map[string]any)
		props, _ := sc["properties"].(map[string]any)
		_, has := props["lane"]
		_, remote := remoteWriteTools[tool.Name]
		want := remote
		own := tool.Name == "list_approvals" || tool.Name == "open_in_tui" || tool.Name == "wait_for_activity"
		if own {
			want = true // its own: a filter, or the TUI to hand it to (Issue #303 2.0)
		}
		if has != want {
			t.Errorf("%s: has lane %v, want %v", tool.Name, has, want)
		}
		if has && !own {
			p, _ := props["lane"].(map[string]any)
			if p["type"] != "string" || p["maxLength"] != float64(64) {
				t.Errorf("%s: lane schema %v", tool.Name, p)
			}
			if req, _ := sc["required"].([]any); slicesContain(req, "lane") {
				t.Errorf("%s: lane is required", tool.Name)
			}
		}
	}
}

func slicesContain(xs []any, v string) bool {
	for _, x := range xs {
		if x == v {
			return true
		}
	}
	return false
}

// --allow-write: lane is no allowance of any tool, and lane alongside the allowed arguments
// goes through for the tools that take it.
func TestLaneAttackAllowWrite(t *testing.T) {
	for _, spec := range []string{"update_task:lane", "update_task:due_on,lane", "add_comment:lane", "create_task:lane", "write_batch:lane"} {
		if _, err := ParseAllowWrite([]string{spec}); err == nil {
			t.Errorf("%q was allowed", spec)
		}
	}
	s, _, _ := approvalServer(t)
	a, err := ParseAllowWrite([]string{"update_task:due_on", "add_comment"})
	if err != nil {
		t.Fatal(err)
	}
	s.AllowWrite = a
	cs := connectAsEn(t, s, "claude-code")
	var w WriteOutput
	mustCall(t, cs, "add_comment", map[string]any{"gid": "t1", "text": "x", "lane": "a"}, &w)
	if w.Lane != "a" {
		t.Fatalf("%+v", w)
	}
	// lane does not widen what update_task may change
	res := call(t, cs, "update_task", map[string]any{"gid": "t1", "name": "n", "lane": "a"}, nil)
	if !res.IsError {
		t.Fatal("update_task name was allowed through lane")
	}
	// nor does a tool that is not allowed become allowed
	if res := call(t, cs, "delete_task", map[string]any{"gid": "t1", "lane": "a"}, nil); !res.IsError {
		t.Fatal("delete_task allowed")
	}
}

// With approval required, a lane of a refused write is not kept either.
func TestLaneAttackRefusedWritesKeepNoLane(t *testing.T) {
	s, _, _ := approvalServer(t)
	s.ReadOnly = false
	a, err := ParseAllowWrite([]string{"update_task:due_on"})
	if err != nil {
		t.Fatal(err)
	}
	s.AllowWrite = a
	cs := connectAsEn(t, s, "claude-code")
	call(t, cs, "update_task", map[string]any{"gid": "t1", "name": "n", "lane": "x"}, nil)
	call(t, cs, "delete_task", map[string]any{"gid": "t1", "lane": "x"}, nil)
	if total, _ := laneCount(t, cs); total != 0 {
		t.Fatalf("%d approvals", total)
	}
}

// list_approvals: a lane filter of a bad form is an error (not "nothing found"), with and
// without all.
func TestLaneAttackListBadFilter(t *testing.T) {
	s, _, _ := approvalServer(t)
	cs := connectAsEn(t, s, "claude-code")
	for _, bad := range []string{".", "..", "-x", " a", "a\n", strings.Repeat("a", 65)} {
		for _, all := range []bool{false, true} {
			if res := call(t, cs, "list_approvals", map[string]any{"lane": bad, "all": all}, nil); !res.IsError {
				t.Errorf("%q all=%v: no error", bad, all)
			}
		}
	}
}
