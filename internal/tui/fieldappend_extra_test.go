package tui

import (
	"context"
	"strings"
	"testing"

	"github.com/amasok/asagao/internal/asana"
	"github.com/amasok/asagao/internal/store"
)

// Issue #165: tester's extra cases for the TUI's append and before → after status.

// After a toggle is saved and a queued one follows, the status's before is the value the
// first toggle left, not the one the chooser was opened with.
func TestFieldExtraQueuedToggleStatusBefore(t *testing.T) {
	h := newHarness(t, 140, 30)
	st, ctx := storeOf(h.m), context.Background()
	if err := st.ReplaceProjectCustomFields(ctx, "p1", []asana.CustomFieldSetting{{CustomField: asana.CustomField{
		GID: "cf", Name: "ラベル", ResourceSubtype: store.CFMultiEnum,
		EnumOptions: []asana.EnumOption{{GID: "a", Name: "A"}, {GID: "b", Name: "B"}}}}}); err != nil {
		t.Fatal(err)
	}
	d, _ := st.GetTask(ctx, "t1")
	h.m.showFieldPicker(d.TaskSummary, d.CustomFields[0])
	p := h.m.picker
	first := h.m.toggleFieldOption(p, p.items[0])  // A on: being saved
	second := h.m.toggleFieldOption(p, p.items[1]) // B on: queued with A
	if second != nil {
		t.Fatal("second was not queued")
	}
	h.run(first)
	if !strings.HasPrefix(h.m.status, "「ラベル」: A → ") || !strings.Contains(h.m.status, "A, B") {
		t.Fatalf("status of the queued save = %q (want the before to be A)", h.m.status)
	}
}

// A value from Asana with a terminal escape is not sent raw to the screen in the status.
func TestFieldExtraStatusHasNoRawEscape(t *testing.T) {
	h := appendHarness(t)
	ctx := context.Background()
	evil := "\x1b[2Jevil\x07"
	if err := storeOf(h.m).UpsertTasks(ctx, []asana.Task{{GID: "t1", Name: "ソファを買う", Workspace: &asana.Ref{GID: "w1"},
		Assignee:     &asana.Ref{GID: "me", Name: "Me"},
		Memberships:  []asana.Membership{{Project: &asana.Ref{GID: "p1"}, Section: &asana.Ref{GID: "s1"}}},
		CustomFields: []asana.CustomField{{GID: "cp", Name: "PR", ResourceSubtype: store.CFText, TextValue: &evil, DisplayValue: &evil}}}}); err != nil {
		t.Fatal(err)
	}
	h.openPlacedDetail("t1", itemCustomField, "PR")
	h.appendTo("PR")
	h.typeText("x")
	if raw := h.m.render(); strings.Contains(raw, "\x1b[2Jevil") || strings.Contains(raw, "\x07") {
		t.Fatalf("the prompt shows a raw escape")
	}
	h.key("enter")
	if raw := h.m.render(); strings.Contains(raw, "\x1b[2J") || strings.Contains(raw, "\x07") {
		t.Fatalf("the status shows a raw escape: %q", h.m.status)
	}
}

// 1 KiB-long value + append is refused in the prompt and on save; nothing is queued.
func TestFieldExtraAppendOverLimit(t *testing.T) {
	h := appendHarness(t)
	ctx := context.Background()
	long := strings.Repeat("a", 1020)
	if err := storeOf(h.m).UpsertTasks(ctx, []asana.Task{{GID: "t1", Name: "ソファを買う", Workspace: &asana.Ref{GID: "w1"},
		Assignee:     &asana.Ref{GID: "me", Name: "Me"},
		Memberships:  []asana.Membership{{Project: &asana.Ref{GID: "p1"}, Section: &asana.Ref{GID: "s1"}}},
		CustomFields: []asana.CustomField{{GID: "cp", Name: "PR", ResourceSubtype: store.CFText, TextValue: &long, DisplayValue: &long}}}}); err != nil {
		t.Fatal(err)
	}
	h.openPlacedDetail("t1", itemCustomField, "PR")
	h.appendTo("PR")
	h.typeText("bbbbb")
	h.key("enter")
	if n := len(h.ops()); n != 0 {
		t.Fatalf("%d queued: %s", n, h.m.status)
	}
}
