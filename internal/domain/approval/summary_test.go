package approval

import (
	"slices"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/amasok/asagao/internal/domain/outbox"
	"github.com/amasok/asagao/internal/i18n"
)

// The summary says the fields first (Issue #338, openspec agent-info design.md 4 章).
func TestSummaryOf(t *testing.T) {
	more := tSummaryOthers.F(i18n.Default(), "", 2)
	long := strings.Repeat("長", 80)
	for _, c := range []struct {
		name   string
		others int
		fields []string
		want   string
	}{
		{"ログイン", 0, []string{"作業ステータス", "PR"}, "作業ステータス, PR: ログイン"},
		{"v1.0", 2, []string{"create_task", "set_parent", "set_parent"}, "create_task, set_parent: v1.0" + more},
		{"x", 0, []string{"a", "", "b", "a"}, "a, b: x"},
		{"", 0, []string{"create_task"}, "create_task"},
		{"", 2, []string{"create_task"}, "create_task" + more},
		{"x", 0, nil, "x"},
		{"名前\x1b[31m\nつづき", 0, []string{"P\nR\x1b"}, "P R: 名前[31m つづき"},
		{long, 0, []string{"PR"}, "PR: " + strings.Repeat("長", 55) + "…"},
		{long, 2, []string{"PR"}, "PR: " + strings.Repeat("長", 55-utf8.RuneCountInString(more)) + "…" + more},
		{strings.Repeat("長", 56), 0, []string{"PR"}, "PR: " + strings.Repeat("長", 56)}, // 60
		// one name: 20 characters; all of them: 36
		{"x", 0, []string{strings.Repeat("a", 20)}, strings.Repeat("a", 20) + ": x"},
		{"x", 0, []string{strings.Repeat("a", 21)}, strings.Repeat("a", 19) + "…: x"},
		{"x", 0, []string{strings.Repeat("a", 20), strings.Repeat("b", 14)}, strings.Repeat("a", 20) + ", " + strings.Repeat("b", 14) + ": x"},
		{"x", 0, []string{strings.Repeat("a", 20), strings.Repeat("b", 15)}, strings.Repeat("a", 20) + ", " + strings.Repeat("b", 13) + "…: x"},
	} {
		got := SummaryOf(c.name, c.others, c.fields)
		if got != c.want {
			t.Errorf("SummaryOf(%q, %d, %q) = %q, want %q", c.name, c.others, c.fields, got, c.want)
		}
		if n := utf8.RuneCountInString(got); n > SummaryLen {
			t.Errorf("%q: %d characters", got, n)
		}
	}
	fields := []string{strings.Repeat("a", 30), strings.Repeat("b", 30)}
	if got := SummaryOf(long, 12345, fields); utf8.RuneCountInString(got) != SummaryLen || !strings.HasSuffix(got, tSummaryOthers.F(i18n.Default(), "", 12345)) {
		t.Errorf("summary = %q", got)
	}
}

func TestSummaryWords(t *testing.T) {
	for _, c := range []struct {
		op   outbox.Op
		want []string
	}{
		{outbox.Op{Kind: outbox.KindSetCustomField, Payload: map[string]any{"field": "71", "field_name": "PR"}}, []string{"PR"}},
		{outbox.Op{Kind: outbox.KindSetCustomField, Payload: map[string]any{"field": "71"}}, []string{"71"}},
		{outbox.Op{Kind: outbox.KindSetCustomField}, []string{"set_custom_field"}},
		{outbox.Op{Kind: outbox.KindGitHubSetField, Payload: map[string]any{"field": "F", "field_name": "Status"}}, []string{"Status"}},
		{outbox.Op{Kind: outbox.KindUpdateTask, Payload: map[string]any{"notes": "a", "html_notes": "a", "due_on": ""}}, []string{"due_on", "notes"}},
		{outbox.Op{Kind: outbox.KindUpdateTask, Payload: map[string]any{"html_notes": "a"}}, []string{"html_notes"}},
		{outbox.Op{Kind: outbox.KindUpdateProject, Payload: map[string]any{"owner": "me", "color": "red"}}, []string{"color", "owner"}},
		{outbox.Op{Kind: outbox.KindCreateTask, Payload: map[string]any{"name": "x"}}, []string{"create_task"}},
		{outbox.Op{Kind: "from_a_newer_version"}, []string{"from_a_newer_version"}},
	} {
		if got := SummaryWords(c.op); !slices.Equal(got, c.want) {
			t.Errorf("%s %v = %q, want %q", c.op.Kind, c.op.Payload, got, c.want)
		}
	}
}
