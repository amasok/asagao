package approval

import (
	"reflect"
	"slices"
	"testing"

	"github.com/amasok/asagao/internal/domain/outbox"
)

func eq(a, b any) bool { return reflect.DeepEqual(a, b) }

// Touch records the agent's value the first time a field changes, forgets it when the
// field is back at it, and tells added from removed (Issue #294 design-fields.md 6 章).
func TestEntryEditTouch(t *testing.T) {
	var e EntryEdit
	e.Touch("due_on", "2026-12-24", true, "2026-12-26", true, eq)
	e.Touch("due_on", "2026-12-26", true, "2026-12-28", true, eq) // the agent's stays
	if e.AgentAfter["due_on"] != "2026-12-24" || len(e.Removed) != 0 || len(e.Added) != 0 {
		t.Fatalf("changed = %+v", e)
	}
	e.Touch("due_on", "2026-12-28", true, nil, false, eq)
	if !slices.Equal(e.Removed, []string{"due_on"}) || e.AgentAfter["due_on"] != "2026-12-24" {
		t.Fatalf("removed = %+v", e)
	}
	e.Touch("due_on", nil, false, "2026-12-24", true, eq) // put back at the agent's value
	if !e.Empty() {
		t.Fatalf("back = %+v", e)
	}
	e.Touch("assignee", nil, false, "u1", true, eq)
	if !slices.Equal(e.Added, []string{"assignee"}) || e.AgentAfter != nil {
		t.Fatalf("added = %+v", e)
	}
	e.Touch("assignee", "u1", true, nil, false, eq) // an added field removed: nothing left
	if !e.Empty() {
		t.Fatalf("added, removed = %+v", e)
	}
}

// A kind has the fields that may be added to it, and those CheckEdit lets be written,
// whatever an entry holds; a custom field only a create has.
func TestHasField(t *testing.T) {
	for _, k := range outbox.AllKinds() {
		for _, f := range AddableFields(outbox.Op{Kind: k}) {
			if !HasField(k, f) {
				t.Errorf("%s: %s may be added, but it has none", k, f)
			}
		}
		for _, f := range []string{"", "zzz", "gid", "marker", "html_notes", "html_text", "custom_fields", "field", CustomFieldPrefix} {
			if HasField(k, f) {
				t.Errorf("%s has %q", k, f)
			}
		}
		if got := HasField(k, CustomFieldPrefix+"cf1"); got != (k == outbox.KindCreateTask) {
			t.Errorf("%s has a custom field: %v", k, got)
		}
	}
	if !HasField(outbox.KindAddTag, "tag") || !HasField(outbox.KindSetCustomField, "value") || HasField(outbox.KindAddTag, "user") {
		t.Error("the fields of add_tag and set_custom_field")
	}
}

// CheckEdit takes the fields of a kind and refuses others; a field that must stay cannot
// be removed.
func TestCheckEditFields(t *testing.T) {
	upd := outbox.Op{Kind: outbox.KindUpdateTask, Payload: map[string]any{"due_on": "2026-12-24"}}
	if err := CheckEdit(upd, map[string]any{"assignee": "u1"}); err != nil {
		t.Errorf("assignee on update: %v", err)
	}
	if err := CheckEdit(upd, map[string]any{"gid": "x"}); err == nil {
		t.Error("gid taken")
	}
	tag := outbox.Op{Kind: outbox.KindAddTag, Payload: map[string]any{"tag": "g1"}}
	if err := CheckEdit(tag, nil, "tag"); err == nil {
		t.Error("a tag entry's tag removed")
	}
	if err := CheckEdit(tag, map[string]any{"due_on": "2026-12-24"}); err == nil {
		t.Error("due_on on add_tag taken")
	}
}
