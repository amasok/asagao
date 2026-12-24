package mcpserver

import (
	"context"
	"os"
	"strings"
	"testing"

	"github.com/amasok/asagao/internal/readmodel"
	"github.com/amasok/asagao/internal/wire"
	"github.com/amasok/asagao/internal/xdg"
)

// Issue #246 段 3 (受け入れ条件 6・7): list_approvals and get_approval read what an agent's
// write queued, also on a --read-only server, without the key; no tool approves.
func TestApprovalReadToolsAlsoReadOnly(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	r := newAttackRig(t, true, false)
	cs := connectAsEn(t, r.srv, "claude-code")
	var w WriteOutput
	mustCall(t, cs, "update_task", map[string]any{"gid": "t1", "due_on": "2026-12-24"}, &w)
	if !w.AwaitingApproval || w.ApprovalID == "" {
		t.Fatalf("write = %+v", w)
	}

	ro := connectAsEn(t, &Server{app: wire.AgentUseCases(r.st), ReadOnly: true}, "reader")
	tools, err := ro.ListTools(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	found := 0
	for _, tool := range tools.Tools {
		n := strings.ToLower(tool.Name)
		if strings.Contains(n, "approve") || strings.Contains(n, "reject") || strings.Contains(n, "discard") {
			t.Errorf("tool %s on the read-only server", tool.Name)
		}
		if tool.Name == "list_approvals" || tool.Name == "get_approval" {
			found++
			if tool.Annotations == nil || !tool.Annotations.ReadOnlyHint || !strings.Contains(tool.Description, "signature_checked is always false") {
				t.Errorf("%s: %+v %q", tool.Name, tool.Annotations, tool.Description)
			}
		}
	}
	if found != 2 {
		t.Fatalf("the read-only server lacks the approvals' tools (%d)", found)
	}

	var list readmodel.ApprovalList
	mustCall(t, ro, "list_approvals", map[string]any{}, &list)
	if list.SchemaVersion != 1 || list.ReadAt == "" || len(list.Approvals) != 1 {
		t.Fatalf("list = %+v", list)
	}
	it := list.Approvals[0]
	if it.Tool != "asagao" || it.ID != w.ApprovalID || it.State != "awaiting_approval" || len(it.Fingerprint) != 64 ||
		!strings.HasPrefix(it.Fingerprint, w.Fingerprint) || it.CreatedBy != "mcp:claude-code" || it.WebPath != "/a/"+w.ApprovalID {
		t.Fatalf("item = %+v", it)
	}
	var show readmodel.ApprovalShow
	mustCall(t, ro, "get_approval", map[string]any{"id": w.ApprovalID}, &show)
	d := show.Approval
	if d.ID != w.ApprovalID || len(d.Ops) != 1 || d.Ops[0].Op != "update_task" || d.Ops[0].Target.GID != "t1" ||
		len(d.Ops[0].Fields) != 1 || d.Ops[0].Fields[0].Name != "due_on" || d.Ops[0].Fields[0].Before != "2026-11-20" ||
		d.Ops[0].Fields[0].After != "2026-12-24" || d.Recorded != nil || d.Result != nil || d.WebPath != "/a/"+w.ApprovalID {
		t.Fatalf("approval = %+v", d)
	}
	wantError(t, ro, "get_approval", map[string]any{"id": "apv_zzzzzzzzzzzzzzzzzzzz"}, "approval not found")
	wantError(t, ro, "get_approval", map[string]any{"id": "../t1"}, "approval not found")
	// reading never makes nor opens the key
	if _, err := os.Lstat(xdg.ApprovalKeyFile()); !os.IsNotExist(err) {
		t.Errorf("the key file is there after reading: %v", err)
	}
}
