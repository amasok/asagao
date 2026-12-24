package mcpserver

import (
	"os"
	"strings"
	"testing"

	"github.com/amasok/asagao/internal/readmodel"
	"github.com/amasok/asagao/internal/wire"
	"github.com/amasok/asagao/internal/xdg"
)

// Issue #246 段 3 (attack): the read tools on a --read-only server cannot write, approve or
// echo a hostile ID; the texts they return carry no control or bidi character.
func TestApprovalReadToolsAttack(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	r := newAttackRig(t, true, false)
	cs := connectAsEn(t, r.srv, "claude-code")
	var w WriteOutput
	mustCall(t, cs, "add_comment", map[string]any{"gid": "t1", "text": "hi\x1b[2J‮\nforged\tcol"}, &w)
	if !w.AwaitingApproval {
		t.Fatalf("write = %+v", w)
	}

	ro := connectAsEn(t, &Server{app: wire.AgentUseCases(r.st), ReadOnly: true}, "reader")
	tools, err := ro.ListTools(t.Context(), nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, tool := range tools.Tools {
		if tool.Annotations == nil || !tool.Annotations.ReadOnlyHint {
			switch tool.Name {
			case "update_task", "add_comment", "create_task", "resolve_outbox":
				t.Errorf("tool %s is registered on a read-only server", tool.Name)
			}
		}
		if strings.Contains(tool.Name, "approve") || strings.Contains(tool.Name, "discard") {
			t.Errorf("tool %s on a read-only server", tool.Name)
		}
	}
	if awaiting, _, _ := r.st.ApprovalCounts(t.Context()); awaiting != 1 {
		t.Errorf("awaiting = %d after the read-only server was called", awaiting)
	}
	for _, id := range []string{"", "apv_", w.ApprovalID + "\n", w.ApprovalID + "#0", w.ApprovalID + "#-1", "APV_" + strings.ToUpper(w.ApprovalID[4:]),
		strings.Repeat("x", 100000), "x\x1b[31m"} {
		res := call(t, ro, "get_approval", map[string]any{"id": id}, nil)
		if !res.IsError || strings.ContainsRune(toolError(res), 0x1b) || len(toolError(res)) > 2000 {
			t.Errorf("get_approval %.20q: error=%v %.100q", id, res.IsError, toolError(res))
		}
	}
	var show readmodel.ApprovalShow
	mustCall(t, ro, "get_approval", map[string]any{"id": w.ApprovalID}, &show)
	if len(show.Approval.Ops) != 1 {
		t.Fatalf("show = %+v", show)
	}
	for _, s := range []string{show.Approval.Summary, show.Approval.Ops[0].Body.Text} {
		if strings.ContainsAny(s, "\x1b‮") {
			t.Errorf("a control character in %q", s)
		}
	}
	if len(*r.writes) != 0 {
		t.Errorf("Asana got %v", *r.writes)
	}
	if _, err := os.Lstat(xdg.ApprovalKeyFile()); !os.IsNotExist(err) {
		t.Errorf("the key file is there: %v", err)
	}
	// the list with all, an extra argument and a bad one
	var list readmodel.ApprovalList
	mustCall(t, ro, "list_approvals", map[string]any{"all": true}, &list)
	if len(list.Approvals) != 1 {
		t.Errorf("list = %+v", list)
	}
}
