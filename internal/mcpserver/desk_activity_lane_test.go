package mcpserver

import (
	"testing"

	"github.com/amasok/asagao/internal/app"
)

// Issue #315 in MCP (openspec/changes/archive/2026-12-22-activity-lane design.md 10 章の 2): a call's local
// activity row carries the call's lane: the tool's argument lane, else the server's; a tool
// that takes none, always the server's. list_local_activity returns it.
func TestLocalActivityLaneOfTheCall(t *testing.T) {
	s, _, _ := approvalServer(t)
	s.RequireApproval = false
	s.Lane = "prj-b"
	cs := connectAsEn(t, s, "claude-code")
	var w WriteOutput
	mustCall(t, cs, "add_local_comment", map[string]any{"gid": "t1", "text": "メモ"}, &w)
	mustCall(t, cs, "create_task", map[string]any{"name": "手元", "local_only": true, "lane": "prj-c"}, &w)
	mustCall(t, cs, "create_task", map[string]any{"name": "手元 2", "local_only": true}, &w)

	var p app.LocalActivityPage
	mustCall(t, cs, "list_local_activity", map[string]any{}, &p)
	var got []string // (newest first; the default project made on the way has the call's lane too)
	for _, it := range p.Items {
		if it.By != "mcp:claude-code" {
			t.Fatalf("item = %+v", it)
		}
		if it.Op == "add_comment" || it.Op == "create_task" {
			got = append(got, it.Lane)
		}
	}
	if len(got) != 3 || got[0] != "prj-b" || got[1] != "prj-c" || got[2] != "prj-b" {
		t.Fatalf("lanes = %q (items %+v)", got, p.Items)
	}

	// a server without a lane: none
	s2, _, _ := approvalServer(t)
	s2.RequireApproval = false
	cs2 := connectAsEn(t, s2, "claude-code")
	mustCall(t, cs2, "add_local_comment", map[string]any{"gid": "t1", "text": "メモ"}, &w)
	mustCall(t, cs2, "list_local_activity", map[string]any{"limit": 1}, &p)
	if len(p.Items) != 1 || p.Items[0].Lane != "" {
		t.Fatalf("items = %+v", p.Items)
	}
}
