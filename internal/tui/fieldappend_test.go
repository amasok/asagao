package tui

import (
	"context"
	"strings"
	"testing"

	"github.com/amasok/asagao/internal/asana"
	"github.com/amasok/asagao/internal/store"
)

// Issue #165 (design 6 章): + on a text field of the detail appends to it, showing the
// value now and after; a saved change says before → after.

func appendHarness(t *testing.T) *harness {
	t.Helper()
	h := newHarness(t, 140, 30)
	on := true
	if err := storeOf(h.m).ReplaceProjectCustomFields(context.Background(), "p1", []asana.CustomFieldSetting{
		{CustomField: asana.CustomField{GID: "cf", Name: "優先度", ResourceSubtype: store.CFEnum,
			EnumOptions: []asana.EnumOption{{GID: "a", Name: "高", Enabled: &on}, {GID: "b", Name: "低", Enabled: &on}}}},
		{CustomField: asana.CustomField{GID: "cp", Name: "PR", ResourceSubtype: store.CFText}},
	}); err != nil {
		t.Fatal(err)
	}
	return h
}

// selectDetailField puts the cursor of the detail shown on custom field name.
func (h *harness) selectDetailField(name string) {
	h.t.Helper()
	d := h.m.detail.task
	h.m.renderDetail(160)
	for i, it := range h.m.detail.items {
		if it.kind == itemCustomField && d.CustomFields[it.sub].Name == name {
			h.m.detail.cursor = i
			return
		}
	}
	h.t.Fatalf("no %s in the detail", name)
}

func TestAppendToTextFieldFromDetail(t *testing.T) {
	h := appendHarness(t)
	h.openPlacedDetail("t1", itemCustomField, "PR")
	h.key("+")
	if h.m.prompt.mode != promptFieldAppend {
		t.Fatalf("+ on PR: mode %v, status %q", h.m.prompt.mode, h.m.status)
	}
	h.typeText("https://example.com/pull/1")
	if s := norm(h.screen()); !strings.Contains(s, "今: （空）") || !strings.Contains(s, "後: https://example.com/pull/1") ||
		!strings.Contains(s, "enter 追記") {
		t.Fatalf("the prompt:\n%s", h.screen())
	}
	h.key("enter")
	if v := h.fieldValue("t1", "cp"); v != "https://example.com/pull/1" {
		t.Fatalf("PR = %v (%s)", v, h.m.status)
	}
	if h.m.status != "「PR」: （空） → https://example.com/pull/1" {
		t.Fatalf("status = %q", h.m.status)
	}
	ops := h.ops()
	if len(ops) != 1 || ops[0].Kind != store.OpSetCustomField || ops[0].Payload["append"] == nil {
		t.Fatalf("ops = %+v", ops)
	}

	// Again: the value now, and after with the separator; a text already there changes nothing.
	h.selectDetailField("PR")
	h.key("+")
	h.typeText("https://example.com/pull/1")
	if s := norm(h.screen()); !strings.Contains(s, "後: https://example.com/pull/1（変わりません）") {
		t.Fatalf("already there:\n%s", h.screen())
	}
	h.key("esc")
	h.key("+")
	h.typeText("https://example.com/pull/2")
	if s := norm(h.screen()); !strings.Contains(s, "今: https://example.com/pull/1") ||
		!strings.Contains(s, "後: https://example.com/pull/1 https://example.com/pull/2") {
		t.Fatalf("the prompt:\n%s", h.screen())
	}
	h.key("enter")
	if v := h.fieldValue("t1", "cp"); v != "https://example.com/pull/1 https://example.com/pull/2" {
		t.Fatalf("PR = %v (%s)", v, h.m.status)
	}
	// Each side is cut to 40 characters.
	want := "「PR」: https://example.com/pull/1 → " + "https://example.com/pull/1 https://examp…" // 40 and …
	if h.m.status != want {
		t.Fatalf("status = %q, want %q", h.m.status, want)
	}
}

func TestAppendRefusedOutsideTextFields(t *testing.T) {
	h := appendHarness(t)
	h.openPlacedDetail("t1", itemCustomField, "優先度")
	h.key("+")
	if h.m.prompt.mode != promptNone || h.m.status != "追記できるのはテキストの項目だけです" {
		t.Fatalf("+ on an enum: mode %v, status %q", h.m.prompt.mode, h.m.status)
	}
	// An invisible character typed in is refused, not saved.
	h.selectDetailField("PR")
	h.key("+")
	h.m.prompt.input.SetValue("a" + string(rune(0x200b)) + "b") // (a zero-width space)
	if s := norm(h.screen()); strings.Contains(s, "後: a") {
		t.Fatalf("an invisible character was taken:\n%s", h.screen())
	}
	h.key("enter")
	if v := h.fieldValue("t1", "cp"); v != nil {
		t.Fatalf("PR = %v", v)
	}
	if len(h.ops()) != 0 {
		t.Fatalf("ops = %+v", h.ops())
	}
}

// With the list focused beside the detail, + is still the list's (open every group).
func TestPlusInListIsNotAppend(t *testing.T) {
	h := appendHarness(t)
	h.m.focus = paneList
	h.key("+")
	if h.m.prompt.mode != promptNone {
		t.Fatalf("+ in the list opened %v", h.m.prompt.mode)
	}
}

// A saved set says before → after too.
func TestSetFieldSaysBeforeAndAfter(t *testing.T) {
	h := appendHarness(t)
	h.openPlacedDetail("t1", itemCustomField, "優先度")
	h.key("enter")
	h.pickLabel("高")
	if h.m.status != "「優先度」: （空） → 高" {
		t.Fatalf("status = %q", h.m.status)
	}
}
