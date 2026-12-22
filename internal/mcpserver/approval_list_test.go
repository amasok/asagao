package mcpserver

import (
	"encoding/json"
	"strings"
	"testing"
)

// list_approvals says what each approval changes, also what is empty (null) and what is not
// known (absent), within its output schema (Issue #338, openspec agent-info design.md 3).
func TestListApprovalsChanges(t *testing.T) {
	s, _, writes := approvalServer(t)
	cs := connectAsEn(t, s, "claude-code")
	mustCall(t, cs, "update_task", map[string]any{"gid": "t1", "due_on": "2026-12-24", "notes": strings.Repeat("長", 81)}, nil)
	mustCall(t, cs, "add_comment", map[string]any{"gid": "t1", "text": "a\nb"}, nil)
	var l struct {
		Approvals []struct {
			Summary    string          `json:"summary"`
			TargetGIDs []string        `json:"target_gids"`
			Changes    json.RawMessage `json:"changes"`
		} `json:"approvals"`
	}
	mustCall(t, cs, "list_approvals", map[string]any{}, &l)
	if len(l.Approvals) != 2 || *writes != 0 {
		t.Fatalf("listed %+v", l)
	}
	all := ""
	for _, a := range l.Approvals {
		if len(a.TargetGIDs) != 1 || a.TargetGIDs[0] != "t1" {
			t.Errorf("targets = %q", a.TargetGIDs)
		}
		all += a.Summary + "\n" + string(a.Changes) + "\n"
	}
	for _, want := range []string{"due_on, notes: ", "add_comment: ", `"after":"2026-12-24"`, `"after":"` + strings.Repeat("長", 80) + `"`, `"cut":["after"]`,
		`"before":null`, `"after":"a b"`} {
		if !strings.Contains(all, want) {
			t.Errorf("lacks %s:\n%s", want, all)
		}
	}
}
