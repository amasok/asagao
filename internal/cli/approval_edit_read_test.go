package cli

import (
	"bytes"
	"strings"
	"testing"

	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/readmodel"
	"github.com/amasok/asagao/internal/termsafe"
)

// Issue #294 段 3 (design-edit.md 5 章): `approval show` says a person changed the approval,
// gives the agent's value of each field changed as (AI: …), and names what was taken out;
// the agent's values go through the same one-line escaping as the rest.
func TestPrintApprovalEdited(t *testing.T) {
	a := &app{lang: i18n.En}
	d := readmodel.ApprovalDetail{
		EditedBy: &readmodel.ApprovalEdited{By: "tui", At: "2026-12-18T09:00:00Z",
			Excluded: []readmodel.ApprovalExcludedView{{Seq: 2, Op: "set_parent", Target: readmodel.ApprovalTarget{GID: "t2", Name: "転居届"}}}},
		Ops: []readmodel.ApprovalOpView{{Seq: 1, Op: "update_task", Target: readmodel.ApprovalTarget{GID: "t1"},
			Fields:     []readmodel.ApprovalFieldView{{Name: "due_on", Before: "2026-12-20", After: "2026-12-26", AgentAfter: "2026-12-24\x1b[2J"}},
			AgentAfter: map[string]any{"text": "AI の文\nfake line"}}},
	}
	var b bytes.Buffer
	a.printApproval(termsafe.Writer(&b), d) // (as root.go writes every command's output)
	out := b.String()
	for _, want := range []string{"Changed by a person (tui,", "due_on: 2026-12-20 → 2026-12-26 (AI: 2026-12-24", "(AI) text: AI の文",
		"Taken out: [2] set_parent 転居届 (t2)"} {
		if !strings.Contains(out, want) {
			t.Errorf("lacks %q:\n%s", want, out)
		}
	}
	if strings.Contains(out, "\x1b") || strings.Contains(out, "\nfake line") {
		t.Errorf("an agent's value escaped its line:\n%q", out)
	}
	// nothing said of a person when no one changed it
	b.Reset()
	d.EditedBy = nil
	a.printApproval(&b, d)
	if strings.Contains(b.String(), "Changed by a person") || strings.Contains(b.String(), "Taken out") {
		t.Errorf("unchanged:\n%s", b.String())
	}
}
