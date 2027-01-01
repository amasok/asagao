package tui

import (
	"testing"

	"github.com/amasok/asagao/internal/domain/outbox"
	"github.com/amasok/asagao/internal/readmodel"
)

// The change of a field on the approval's screen says the value sent, not only the text
// the field shows for it.
func TestApprovalFieldShowsTheValueSent(t *testing.T) {
	op := outbox.Op{Kind: outbox.KindSetCustomField, TaskGID: "t1", Payload: map[string]any{"field": "77", "field_name": "割引率", "type": "number", "value": 0.49, "display": "0"}}
	e := readmodel.ApprovalEntry{Op: op, Before: map[string]any{"value": 0.1, "display": "10%"}}
	got := (&Model{}).fieldChanges(&approvalView{}, e)
	if len(got) != 1 || got[0].before != "0.1 (10%)" || got[0].after != "0.49 (≈ 0)" {
		t.Errorf("number: %+v", got)
	}
	e.Op.Payload = map[string]any{"field": "78", "field_name": "担当", "type": "people", "value": []any{"u2"}, "display": "佐藤"}
	e.Before = map[string]any{"value": []any{"u1"}, "display": "佐藤"}
	got = (&Model{}).fieldChanges(&approvalView{people: map[string]string{"u1": "佐藤", "u2": "佐藤"}}, e)
	if len(got) != 1 || got[0].before != "佐藤 (u1)" || got[0].after != "佐藤 (u2)" {
		t.Errorf("people: %+v", got)
	}
}
