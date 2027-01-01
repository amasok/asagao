package cli

import (
	"bytes"
	"strings"
	"testing"

	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/readmodel"
	"github.com/amasok/asagao/internal/termsafe"
)

// The list and the head of one name what changes as the screens do.
func TestPrintApprovalSummary(t *testing.T) {
	a := &app{lang: i18n.Ja}
	it := readmodel.ApprovalItem{ID: "apv_x", Summary: "notes, due_on: トップページ"}
	var list, show bytes.Buffer
	if err := a.printApprovalList(&list, []readmodel.ApprovalListItem{{ApprovalItem: it}}); err != nil {
		t.Fatal(err)
	}
	a.printApproval(&show, readmodel.ApprovalDetail{ApprovalItem: it})
	for _, s := range []string{list.String(), show.String()} {
		if !strings.Contains(s, "説明, 期日: トップページ") || strings.Contains(s, "notes") {
			t.Errorf("printed:\n%s", s)
		}
	}
}

// The text names the places an entry goes to, which the JSON leaves out (PlaceNames).
func TestPrintApprovalPlaceNames(t *testing.T) {
	a := &app{lang: i18n.En}
	var b bytes.Buffer
	a.printApproval(termsafe.Writer(&b), readmodel.ApprovalDetail{Ops: []readmodel.ApprovalOpView{
		{Seq: 1, Op: "create_task", Items: map[string]any{"project": "12", "workspace": "34", "section": "56"},
			Names: map[string]string{"34": "WS"}, PlaceNames: map[string]string{"12": "Home", "34": "no"}}}})
	for _, want := range []string{"project: Home (12)\n", "workspace: WS (34)\n", "section: 56\n"} {
		if !strings.Contains(b.String(), want) {
			t.Errorf("lacks %q:\n%s", want, b.String())
		}
	}
}

// askMarkdown and briefMarkdown hand on no control characters a rich text has as references.
func TestMarkdownControlReferences(t *testing.T) {
	const html = "<body>a&#27;[8m&#xe0041;b</body>"
	for name, md := range map[string]string{"ask": askMarkdown(html, ""), "brief": briefMarkdown(html, "")} {
		if !termsafe.Safe(md) || !strings.Contains(md, "b") {
			t.Errorf("%s: %q", name, md)
		}
	}
}

// A text is printed as it is sent: where its links go, whom it mentions, and the HTML itself
// when that says more.
func TestPrintApprovalBodyAsSent(t *testing.T) {
	a := &app{lang: i18n.En}
	for html, want := range map[string]string{
		`<body><a href="https://evil.example">tax</a> <a data-asana-gid="1"/></body>`: "text: [tax](https://evil.example) [@1](asana:user:1)\n",
		`<body>delete all</body>`:                     "text: delete all\n",
		`<body>x<code><a data-asana-gid='5'/></code>`: "html_text: <body>x<code><a data-asana-gid='5'/></code>\n",
		"": "text: harmless\n",
	} {
		var b bytes.Buffer
		a.printApproval(termsafe.Writer(&b), readmodel.ApprovalDetail{Ops: []readmodel.ApprovalOpView{
			{Seq: 1, Op: "add_comment", Body: &readmodel.ApprovalBody{Text: "harmless", HTMLText: html}}}})
		if !strings.Contains(b.String(), want) {
			t.Errorf("%q lacks %q:\n%s", html, want, b.String())
		}
	}
}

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
