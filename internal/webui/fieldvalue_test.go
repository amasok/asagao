package webui

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"github.com/amasok/asagao/internal/app"
	"github.com/amasok/asagao/internal/domain/outbox"
	"github.com/amasok/asagao/internal/readmodel"
)

// Notes whose paragraphs are indented with wide spaces can be changed in the browser: the
// input has them as they are, and the screen marks them.
func TestIndentedNotesCanBeEdited(t *testing.T) {
	e := newWebEnv(t)
	e.start()
	const notes = "\u3000一段落目。\n\u3000二段落目。"
	e.queue(apvA, func(ctx context.Context) error {
		return e.st.UpdateTaskLocal(ctx, "t1", map[string]any{"notes": notes}, e.clock.Now())
	})
	b := e.browser()
	sc := e.screen(b, apvA)
	if len(sc.Edit) != 1 || len(sc.Edit[0].Fields) != 1 || sc.Edit[0].Fields[0].Hidden || sc.Edit[0].Fields[0].Value != notes {
		t.Fatalf("edit spec = %+v", sc.Edit)
	}
	req := previewRequest{Screen: sc.Screen, Changes: []app.WebChange{{Seq: 1, Field: "notes", Value: notes + "追加"}}}
	if code, _, body := e.editPreview(b, req); code != http.StatusOK {
		t.Errorf("preview = %d %s", code, body)
	}
}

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
