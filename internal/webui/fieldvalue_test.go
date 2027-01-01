package webui

import (
	"strings"
	"testing"

	"github.com/amasok/asagao/internal/domain/outbox"
	"github.com/amasok/asagao/internal/readmodel"
)

// The change of a field on the web's approval screen says the value sent, as the TUI's.
func TestScreenFieldShowsTheValueSent(t *testing.T) {
	p := painter{names: map[string]string{"o1": "進行中", "o2": "進行中"}}
	op := outbox.Op{Kind: outbox.KindSetCustomField, TaskGID: "t1", Payload: map[string]any{"field": "77", "field_name": "割引率", "type": "number", "value": 0.49, "display": "0"}}
	e := p.entry(readmodel.ApprovalEntry{Op: op, Before: map[string]any{"value": 0.1, "display": "10%"}})
	if len(e.Fields) != 1 || e.Fields[0].Before != "0.1 (10%)" || e.Fields[0].After != "0.49 (≈ 0)" || !strings.Contains(e.What, "0.49") {
		t.Errorf("number: %+v", e)
	}
	op.Payload = map[string]any{"field": "78", "field_name": "状態", "type": "enum", "value": "o2", "display": "進行中"}
	e = p.entry(readmodel.ApprovalEntry{Op: op, Before: map[string]any{"value": "o1", "display": "進行中"}})
	if len(e.Fields) != 1 || e.Fields[0].Before != "進行中 (o1)" || e.Fields[0].After != "進行中 (o2)" {
		t.Errorf("option: %+v", e)
	}
	op = outbox.Op{Kind: outbox.KindGitHubSetField, TaskGID: "t1", Payload: map[string]any{"field": "F", "field_name": "Status", "type": "single_select", "value": "f9", "display": "Done"}}
	if e = p.entry(readmodel.ApprovalEntry{Op: op}); !strings.Contains(e.What, "Done (f9)") {
		t.Errorf("GitHub: %+v", e)
	}
}
