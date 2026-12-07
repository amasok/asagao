package format

import (
	"strings"
	"testing"

	"github.com/amasok/asagao/internal/domain/outbox"
	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/readmodel"
)

// Issue #187 (design 3.4): a value with newlines is shown on one line, with ⏎.

func TestFieldValueShownNewlines(t *testing.T) {
	for in, want := range map[string]string{
		"A":         "A",
		"A\nB":      "A ⏎ B",
		"A\r\nB\nC": "A ⏎ B ⏎ C",
		"A\rB":      "A ⏎ B",
		"\n":        " ⏎ ",
	} {
		if got := FieldValueShown(i18n.Ja, in, 0); got != want {
			t.Errorf("FieldValueShown(%q) = %q; want %q", in, got, want)
		}
	}
	if got := FieldValueShown(i18n.Ja, "AB\nCD", 5); got != "AB ⏎ …" {
		t.Errorf("cut = %q", got)
	}
	if got := FieldValueShown(i18n.Ja, "", 0); got != tEmpty.In(i18n.Ja) {
		t.Errorf("empty = %q", got)
	}
}

// A change dropped because Asana's value changed names that value: on one line.
func TestDiscardLineBeforeChangedOnOneLine(t *testing.T) {
	d := readmodel.Discard{Kind: outbox.KindSetCustomField, TaskName: "T", Summary: "PR に追記",
		BeforeChanged: true, Reason: "Asana の値: A\nB"}
	if got := DiscardLine(i18n.Ja, d); strings.ContainsAny(got, "\r\n") || !strings.Contains(got, "A ⏎ B") {
		t.Fatalf("DiscardLine = %q", got)
	}
}

func TestDescribeSetFieldOnOneLine(t *testing.T) {
	op := outbox.Op{Kind: outbox.KindSetCustomField, TaskGID: "t1", Payload: map[string]any{"field": "cf", "field_name": "PR",
		"type": "text", "value": "A\nB", "display": "A\nB", "append": []any{"B"}, "append_seps": []any{"\n"}}}
	if got := DescribeOp(i18n.Ja, op); !strings.Contains(got, "A ⏎ B") || strings.Contains(got, "\n") {
		t.Fatalf("DescribeOp = %q", got)
	}
	op.State = outbox.StateConflict
	op.Conflict = map[string]any{"value": "X\nY", "display": "X\nY"}
	for _, line := range ConflictLines(i18n.Ja, op) {
		if strings.Contains(line, "\n") || !strings.Contains(line, "X ⏎ Y") || !strings.Contains(line, "A ⏎ B") {
			t.Fatalf("ConflictLines = %q", line)
		}
	}
}
