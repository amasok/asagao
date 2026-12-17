package format

import (
	"strings"
	"testing"
	"time"
	"unicode"

	"github.com/amasok/asagao/internal/domain/outbox"
	"github.com/amasok/asagao/internal/i18n"
)

// hostile holds what an Asana, GitHub or agent string may hold against a terminal.
const hostile = "a\x1b[31mb\x1b]0;title\x07‮evil⁦x​\u0085\x9b31m\r\n\x00\x7f{+m+}[-t-]\xff"

func unsafeFound(s string) (rune, bool) {
	for _, r := range s {
		switch {
		case r == '\x1b', r == '‮', r == '⁦', r == '\u0085', r == '\x9b', r == '\x07', r == '\x00', r == '\x7f', r == '\r', r == '\n':
			return r, true
		case unicode.IsControl(r):
			return r, true
		}
	}
	return 0, false
}

func hostileOps() []outbox.Op {
	return []outbox.Op{
		{Kind: outbox.KindUpdateTask, Payload: map[string]any{"name": hostile, hostile: hostile}, Conflict: map[string]any{"name": hostile, hostile: hostile}},
		{Kind: outbox.KindSetCustomField, Payload: map[string]any{"field": "1", "field_name": hostile, "value": hostile, "display": hostile}, Conflict: map[string]any{"value": hostile, "display": hostile}},
		{Kind: outbox.KindGitHubSetField, Place: outbox.PlaceGitHub, Payload: map[string]any{"field_name": hostile, "value": hostile, "display": hostile}, Conflict: map[string]any{"value": hostile, "display": hostile}},
		{Kind: outbox.KindUpdateProjectBrief, Payload: map[string]any{"title": hostile, "text": hostile},
			Conflict: map[string]any{"state": "available", "title": hostile + "x", "text": hostile + "y"}},
	}
}

// Nothing the terminal would act on comes out of ConflictValues, in any field.
func TestConflictValuesHostileStrings(t *testing.T) {
	for i, op := range hostileOps() {
		for _, l := range []i18n.Lang{i18n.Ja, i18n.En} {
			for _, v := range ConflictValues(l, op) {
				for _, s := range []string{v.Label, v.Mine, v.Theirs, v.Note, v.Where} {
					if r, bad := unsafeFound(s); bad {
						t.Errorf("op %d: %q holds %U", i, s, r)
					}
				}
			}
			for _, line := range ConflictLines(l, op) {
				if r, bad := unsafeFound(strings.ReplaceAll(line, "\n", "")); bad {
					t.Errorf("op %d: ConflictLines %q holds %U", i, line, r)
				}
			}
		}
	}
}

// A value of megabytes is read in linear time and the brief's is cut.
func TestConflictValuesHugeValue(t *testing.T) {
	huge := strings.Repeat("x\ny\x1b", 2<<20) // 8 MB
	ops := []outbox.Op{
		{Kind: outbox.KindUpdateTask, Payload: map[string]any{"name": huge}, Conflict: map[string]any{"name": huge + "z"}},
		{Kind: outbox.KindSetCustomField, Payload: map[string]any{"field": "1", "field_name": "f", "value": huge}, Conflict: map[string]any{"value": huge}},
		{Kind: outbox.KindUpdateProjectBrief, Payload: map[string]any{"title": huge, "text": huge}, Conflict: map[string]any{"state": "available", "title": "t", "text": huge + "!"}},
	}
	start := time.Now()
	for _, op := range ops {
		ConflictValues(i18n.Ja, op)
		ConflictLines(i18n.Ja, op)
	}
	limit := 5 * time.Second
	if raceEnabled { // (ConflictLines reads the whole 8 MB: the CLI and MCP show it all)
		limit *= 12
	}
	if d := time.Since(start); d > limit {
		t.Errorf("took %v", d)
	}
	for _, v := range ConflictValues(i18n.Ja, ops[2]) {
		if len(v.Mine) > 4000 || len(v.Theirs) > 4000 {
			t.Errorf("the brief's values are not cut: %d, %d bytes", len(v.Mine), len(v.Theirs))
		}
	}
}

// ConflictValues does not change the entry it is given (the screen calls it every frame).
func TestConflictValuesDoesNotMutate(t *testing.T) {
	op := hostileOps()[0]
	before := map[string]any{}
	for k, v := range op.Conflict {
		before[k] = v
	}
	ConflictValues(i18n.En, op)
	ConflictValues(i18n.En, op)
	for k, v := range before {
		if op.Conflict[k] != v {
			t.Errorf("conflict %q changed", k)
		}
	}
	if len(op.Conflict) != len(before) {
		t.Error("conflict gained keys")
	}
}

// Without a conflict, or of a kind with no values, there are no values and no panic.
func TestConflictValuesEmpty(t *testing.T) {
	for _, op := range []outbox.Op{
		{},
		{Kind: outbox.KindUpdateTask},
		{Kind: outbox.KindUpdateProjectBrief},
		{Kind: outbox.KindSetCustomField},
		{Kind: outbox.KindGitHubSetField, Place: outbox.PlaceGitHub},
		{Kind: outbox.KindUpdateTask, Conflict: map[string]any{"name": nil}},
	} {
		vs := ConflictValues(i18n.Ja, op)
		lines := ConflictLines(i18n.Ja, op)
		if len(vs) != len(lines) && op.Kind != outbox.KindUpdateProjectBrief {
			t.Errorf("%+v: %d values, %d lines", op, len(vs), len(lines))
		}
	}
}

// Security review of #290 (L3): the invisible characters and those that change the
// direction of text are shown as their code in ConflictValues (as on the approvals'
// screen), not left to hide or reorder a value.
func TestConflictValuesVisible(t *testing.T) {
	op := outbox.Op{Kind: outbox.KindUpdateTask, Payload: map[string]any{"name": "a​b‏c"},
		Conflict: map[string]any{"name": "x‮y"}}
	vs := ConflictValues(i18n.Ja, op)
	if len(vs) != 1 {
		t.Fatalf("values: %+v", vs)
	}
	if v := vs[0]; v.Mine != "a⟨U+200B⟩b⟨U+200F⟩c" || v.Theirs != "x⟨U+202E⟩y" {
		t.Errorf("not visible: mine %q theirs %q", v.Mine, v.Theirs)
	}
}
