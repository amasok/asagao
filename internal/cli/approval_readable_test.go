package cli

import (
	"bytes"
	"strings"
	"testing"

	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/readmodel"
	"github.com/amasok/asagao/internal/termsafe"
)

// `approval show` prints a description once only when its rich and plain forms say the same.
func TestPrintApprovalDescriptionOnce(t *testing.T) {
	a := &app{lang: i18n.En}
	show := func(html string, edited any) string {
		d := readmodel.ApprovalDetail{Ops: []readmodel.ApprovalOpView{
			{Seq: 1, Op: "update_task", Fields: []readmodel.ApprovalFieldView{
				{Name: "html_notes", After: html, AgentAfter: edited}, {Name: "notes", Before: "old", After: "bed"}}},
			{Seq: 2, Op: "create_task", Items: map[string]any{"notes": "bed", "html_notes": html}},
			{Seq: 3, Op: "add_comment", Items: map[string]any{"story_gid": "local:1", "other": "kept"}},
			{Seq: 4, Op: "update_story", Items: map[string]any{"story_gid": "local:2"}},
		}}
		var b bytes.Buffer
		a.printApproval(termsafe.Writer(&b), d)
		if len(d.Ops[0].Fields) != 2 || len(d.Ops[1].Items) != 2 || len(d.Ops[2].Items) != 2 {
			t.Errorf("what was given was changed: %+v", d.Ops)
		}
		return b.String()
	}
	same := show("<body>bed</body>", nil)
	if strings.Contains(same, "html_notes") || !strings.Contains(same, "notes: old → bed") || !strings.Contains(same, "   notes: bed\n") {
		t.Errorf("the same:\n%s", same)
	}
	if strings.Contains(same, "local:1") || !strings.Contains(same, "other: kept") || !strings.Contains(same, "story_gid: local:2") {
		t.Errorf("the items:\n%s", same)
	}
	if s := show(`<body><a href="https://evil.example">bed</a></body>`, nil); strings.Count(s, "(https://evil.example)") != 2 {
		t.Errorf("a link only in the rich text:\n%s", s)
	}
	if s := show("<body>delete all</body>", nil); strings.Count(s, "delete all") != 2 || strings.Count(s, "html_notes") != 2 || !strings.Contains(s, "notes: old → bed") {
		t.Errorf("another text in the rich one:\n%s", s)
	}
	if s := show("<body>bed</body>", "<body>agent's</body>"); !strings.Contains(s, "agent's") {
		t.Errorf("the agent's value went:\n%s", s)
	}
}
