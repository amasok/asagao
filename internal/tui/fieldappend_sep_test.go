package tui

import (
	"strings"
	"testing"

	"github.com/amasok/asagao/internal/domain/outbox"
)

// Issue #187 (design 3.1, 3.4, 6 章): tab in the append prompt switches the separator
// between a space and a newline, and a newline is shown as ⏎ on one line.

// The hint of what is added goes when tab comes round to replacing, which shows it in an
// empty field.
func TestReplacingAnEmptyFieldHasItsOwnHint(t *testing.T) {
	h := appendHarness(t)
	h.openPlacedDetail("t1", itemCustomField, "PR")
	h.appendTo("PR")
	added, own := tAppendPlaceholder.In(h.m.lang), tFieldHintText.In(h.m.lang)
	if got := h.m.prompt.input.Placeholder; got != added {
		t.Fatalf("adding: the hint %q", got)
	}
	h.key("tab", "tab")
	if got := h.m.prompt.input.Placeholder; h.m.addingText() != nil || got != own {
		t.Errorf("replacing: the hint %q, want %q", got, own)
	}
	h.key("tab")
	if got := h.m.prompt.input.Placeholder; got != added {
		t.Errorf("adding again: the hint %q", got)
	}
}

func TestAppendPromptTabSwitchesSeparator(t *testing.T) {
	h := appendHarness(t)
	h.openPlacedDetail("t1", itemCustomField, "PR")
	h.appendTo("PR")
	h.typeText("https://example.com/pull/1")
	h.key("enter")

	h.selectDetailField("PR")
	h.appendTo("PR")
	if s := norm(h.screen()); !strings.Contains(s, "tab 入れ方: 後ろに足す (空白)") {
		t.Fatalf("the prompt opens with a space:\n%s", h.screen())
	}
	h.typeText("https://example.com/pull/2")
	h.key("tab")
	if s := norm(h.screen()); !strings.Contains(s, "tab 入れ方: 後ろに足す (改行)") ||
		!strings.Contains(s, "後: https://example.com/pull/1 ⏎ https://example.com/pull/2") {
		t.Fatalf("after tab:\n%s", h.screen())
	}
	if h.m.prompt.input.Value() != "https://example.com/pull/2" {
		t.Fatalf("tab changed the text: %q", h.m.prompt.input.Value())
	}
	h.key("tab") // (replaces it: what is typed stays)
	if s := norm(h.screen()); !strings.Contains(s, "tab 入れ方: 置き換える") || h.m.prompt.input.Value() != "https://example.com/pull/2" {
		t.Fatalf("tab to replacing:\n%s", h.screen())
	}
	h.key("tab")
	if s := norm(h.screen()); !strings.Contains(s, "tab 入れ方: 後ろに足す (空白)") ||
		!strings.Contains(s, "後: https://example.com/pull/1 https://example.com/pull/2") {
		t.Fatalf("tab again:\n%s", h.screen())
	}
	h.key("tab")
	h.key("enter")
	if v := h.fieldValue("t1", "cp"); v != "https://example.com/pull/1\nhttps://example.com/pull/2" {
		t.Fatalf("PR = %q (%s)", v, h.m.status)
	}
	if strings.Contains(h.m.status, "\n") || !strings.Contains(h.m.status, " ⏎ ") {
		t.Fatalf("status = %q", h.m.status)
	}
	// The detail shows the value on one line, and the prompt opens with a space again.
	h.selectDetailField("PR")
	if s := norm(h.screen()); !strings.Contains(s, "https://example.com/pull/1 ⏎ https://example.com/pull/2") {
		t.Fatalf("the detail:\n%s", h.screen())
	}
	h.appendTo("PR")
	if s := norm(h.screen()); !strings.Contains(s, "今: https://example.com/pull/1 ⏎ https://example.com/pull/2") || h.m.prompt.text.sep != outbox.AppendSepSpace {
		t.Fatalf("reopened:\n%s", h.screen())
	}
	// After a newline, the same text with a space changes nothing.
	h.typeText("https://example.com/pull/2")
	if s := norm(h.screen()); !strings.Contains(s, "（変わりません）") {
		t.Fatalf("already there:\n%s", h.screen())
	}
	h.key("esc", "q")

	// enter does not open the one-line prompt on it: its line breaks would become spaces.
	h.selectDetailField("PR")
	h.key("enter")
	if h.m.prompt.mode != promptNone || !strings.Contains(h.m.status, "改行を含むため") {
		t.Fatalf("enter on a multi-line value: mode %v, status %q", h.m.prompt.mode, h.m.status)
	}
	if n := len(h.ops()); n != 1 {
		t.Fatalf("%d ops", n)
	}
}
