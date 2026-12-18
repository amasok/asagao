package outbox

import "testing"

// The helpers a person's changing of an approval's entries uses (Issue #294 段 4a):
// Field, FieldStr, DropFields, OwnPayload and NewEntry.

func TestFieldReadsOnlyTheStructsFields(t *testing.T) {
	op := Op{Kind: KindSetCustomField, Payload: map[string]any{"field": "cf1", "value": nil, "stale": "x", "display": 3.0}}
	if v, ok := Field(op, "value"); !ok || v != nil {
		t.Errorf("value = %v %v (a field cleared)", v, ok)
	}
	if _, ok := Field(op, "stale"); ok {
		t.Error("a key the struct lacks read")
	}
	if _, ok := Field(op, "display"); ok {
		t.Error("a value of another type read")
	}
	if FieldStr(op, "field") != "cf1" || FieldStr(op, "nothing") != "" {
		t.Errorf("FieldStr = %q", FieldStr(op, "field"))
	}
}

func TestDropFields(t *testing.T) {
	stored := map[string]any{"due_on": "2026-12-24", "name": "x"}
	op := Op{Kind: KindUpdateTask, Payload: stored}
	if err := DropFields(&op, "due_on"); err != nil {
		t.Fatal(err)
	}
	if _, ok := op.Payload["due_on"]; ok || op.Payload["name"] != "x" {
		t.Errorf("payload = %v", op.Payload)
	}
	if _, ok := stored["due_on"]; !ok {
		t.Error("the map it was given changed")
	}
	if err := DropFields(&op, "name", "no_such"); err == nil {
		t.Error("a key the struct lacks taken")
	}
	if op.Payload["name"] != "x" {
		t.Error("taken out though refused")
	}
}

func TestOwnPayloadAndNewEntry(t *testing.T) {
	a := Op{Kind: KindUpdateTask, Payload: map[string]any{"name": "x"}}
	b := a
	OwnPayload(&b)
	if err := MergeFields(&b, map[string]any{"name": "y"}); err != nil {
		t.Fatal(err)
	}
	if a.Payload["name"] != "x" {
		t.Error("the entry it was copied from changed")
	}
	if _, err := NewEntry(KindAddTag, "t1", map[string]any{"tag": "g1"}); err != nil {
		t.Error(err)
	}
	if _, err := NewEntry(KindAddTag, "t1", map[string]any{"tag": 1}); err == nil {
		t.Error("a value of another type taken")
	}
}
