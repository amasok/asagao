package app_test

import (
	"testing"

	"github.com/amasok/asagao/internal/app"
	"github.com/amasok/asagao/internal/domain/outbox"
)

// The change of a field is said by the value that is sent, whatever text goes with it.
func TestApprovalFieldPair(t *testing.T) {
	names := map[string]string{"o1": "進行中", "o2": "進行中", "u1": "佐藤", "u2": "佐藤"}
	set := outbox.KindSetCustomField
	for _, c := range []struct {
		name, typ, display string
		kind               outbox.Kind
		value              any
		want               string
	}{
		{"rounded", "number", "0", set, 0.49, "0.49 (≈ 0)"},
		{"as it is", "number", "0.49", set, 0.49, "0.49"},
		{"trailing zeros", "number", "3.00", set, 3.0, "3"},
		{"a percentage", "number", "10%", set, 0.1, "0.1 (10%)"},
		{"large", "number", "", set, 12345678901.0, "12345678901"},
		{"emptied", "number", "", set, nil, ""},
		{"one option", "enum", "進行中", set, "o1", "進行中 (o1)"},
		{"another of its name", "enum", "進行中", set, "o2", "進行中 (o2)"},
		{"not cached", "enum", "済み", set, "o9", "済み (o9)"},
		{"another name than the cache's", "enum", "済み", set, "o1", "進行中 (o1) (済み)"},
		{"options", "multi_enum", "進行中, 済み", set, []any{"o1", "o9"}, "進行中 (o1), o9 (進行中, 済み)"},
		{"people", "people", "佐藤, 佐藤", set, []any{"u1", "u2"}, "佐藤 (u1), 佐藤 (u2)"},
		{"people of Go", "people", "佐藤", set, []string{"u2"}, "佐藤 (u2)"},
		{"text that is a gid", "text", "o1", set, "o1", "o1"},
		{"text", "text", "別の文", set, "文", "文 (別の文)"},
		{"date", "date", "2026-12-20", set, "2026-12-20", "2026-12-20"},
		{"GitHub option", "single_select", "Done", outbox.KindGitHubSetField, "f9", "Done (f9)"},
		{"GitHub number", "number", "0.5", outbox.KindGitHubSetField, 0.5, "0.5"},
	} {
		vals := map[string]any{"type": c.typ, "value": c.value, "display": c.display}
		was, now, ok := app.ApprovalFieldPair(outbox.Op{Kind: c.kind, Payload: vals}, vals, names)
		if !ok || now != c.want || was != c.want {
			t.Errorf("%s: %q -> %q, %v; want %q", c.name, was, now, ok, c.want)
		}
	}
	if _, _, ok := app.ApprovalFieldPair(outbox.Op{Kind: outbox.KindUpdateTask}, nil, nil); ok {
		t.Error("another kind has a field's value")
	}
}

// What describes the entry says the value too, and the entry itself stays as it is.
func TestApprovalShownOp(t *testing.T) {
	op := outbox.Op{Kind: outbox.KindGitHubSetField, Payload: map[string]any{"type": "single_select", "value": "f9", "display": "Done"}}
	if got := app.ApprovalShownOp(op, nil).Payload["display"]; got != "Done (f9)" {
		t.Errorf("display = %v", got)
	}
	if op.Payload["display"] != "Done" {
		t.Errorf("the entry was changed: %v", op.Payload)
	}
}
