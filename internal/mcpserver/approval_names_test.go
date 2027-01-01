package mcpserver

import (
	"maps"
	"slices"
	"strings"
	"testing"

	"github.com/amasok/asagao/internal/termsafe"
)

// names of get_approval are the people and workspaces an entry names, not the project.
func TestGetApprovalNames(t *testing.T) {
	s, _, _ := approvalServer(t)
	cs := connectAsEn(t, s, "claude-code")
	var w struct {
		ApprovalID string `json:"approval_id"`
	}
	mustCall(t, cs, "create_task", map[string]any{"name": "new", "project": "p1", "assignee": "me"}, &w)
	var one struct {
		Approval struct {
			Ops []map[string]any `json:"ops"`
		} `json:"approval"`
	}
	mustCall(t, cs, "get_approval", map[string]any{"id": w.ApprovalID}, &one)
	if len(one.Approval.Ops) != 1 {
		t.Fatalf("ops = %v", one.Approval.Ops)
	}
	op := one.Approval.Ops[0]
	if p, _ := op["payload"].(map[string]any); p["project"] != "p1" {
		t.Fatalf("payload = %v", op["payload"])
	}
	names, _ := op["names"].(map[string]any)
	if _, ok := names["p1"]; ok || len(names) == 0 {
		t.Errorf("names = %v", names)
	}
	for _, k := range slices.Sorted(maps.Keys(op)) {
		if !slices.Contains([]string{"names", "op", "payload", "place", "seq", "target"}, k) {
			t.Errorf("%s in %v", k, op)
		}
	}
}

// An agent gets no control nor hidden characters a rich text has as references.
func TestMarkdownsControlReferences(t *testing.T) {
	const html = "<body>a&#27;[8m&#xe0041;&#x202e;b</body>"
	m := newMarkdowns()
	for name, md := range map[string]string{"text": m.text("f", html, ""), "brief": m.brief("f", html, ""), "ask": editableMarkdown(html, "")} {
		if !termsafe.Safe(md) || !strings.Contains(md, "b") {
			t.Errorf("%s: %q", name, md)
		}
	}
}
