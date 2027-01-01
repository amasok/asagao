package webui

import (
	"context"
	"maps"
	"strings"
	"testing"

	"github.com/amasok/asagao/internal/domain/outbox"
	"github.com/amasok/asagao/internal/readmodel"
)

func withValue(op outbox.Op, v any, display string) outbox.Op {
	op.Payload = maps.Clone(op.Payload)
	op.Payload["value"], op.Payload["display"] = v, display
	return op
}

// The preview of an edit says the values sent, in the lines of an entry changed, added and
// taken out alike.
func TestPreviewSaysTheValueSent(t *testing.T) {
	e := newWebEnv(t)
	e.start()
	number := outbox.Op{ApprovalSeq: 1, Kind: outbox.KindSetCustomField, TaskGID: "t1", Payload: map[string]any{"field": "77", "field_name": "割引率", "type": "number"}}
	option := outbox.Op{ApprovalSeq: 2, Kind: outbox.KindSetCustomField, TaskGID: "t1", Payload: map[string]any{"field": "78", "field_name": "状態", "type": "enum"}}
	github := outbox.Op{ApprovalSeq: 3, Kind: outbox.KindGitHubSetField, TaskGID: "gh:PVTI_1", Payload: map[string]any{"field": "F", "field_name": "Status", "type": "single_select"}}
	lines := e.srv.previewLines(context.Background(), readmodel.EditBatchResult{
		Before: []outbox.Op{withValue(number, 0.1, "0"), withValue(github, "f8", "Done")},
		After:  []outbox.Op{withValue(number, 0.49, "0"), withValue(option, "o2", "進行中")},
	})
	if len(lines) != 3 {
		t.Fatalf("lines = %q", lines)
	}
	for i, want := range [][]string{{"0.1 (≈ 0)", "0.49 (≈ 0)"}, {"進行中 (o2)"}, {"Done (f8)"}} {
		for _, w := range want {
			if !strings.Contains(lines[i], w) {
				t.Errorf("line %d = %q, want %q", i, lines[i], w)
			}
		}
	}
}

// A custom field of a create is said as the approval's screen says it, each its own.
func TestPreviewSaysTheFieldsOfACreate(t *testing.T) {
	e := newWebEnv(t)
	e.start()
	create := func(fields map[string]any) outbox.Op {
		return outbox.Op{ApprovalSeq: 1, Kind: outbox.KindCreateTask, TaskGID: "local:1", Payload: map[string]any{"name": "x", "resource_subtype": "milestone", "custom_fields": fields}}
	}
	lines := e.srv.previewLines(context.Background(), readmodel.EditBatchResult{
		Before: []outbox.Op{create(map[string]any{"71": "o1", "72": []any{"o5", "o6"}})},
		After:  []outbox.Op{create(map[string]any{"71": "o1", "72": []any{"o5"}, "73": 0.5})},
	})
	if len(lines) != 2 || !strings.Contains(lines[0], "o5, o6 → o5") || !strings.HasSuffix(lines[1], "→ 0.5") {
		t.Errorf("lines = %q", lines)
	}
}

// The start of an entry, in the dialog that confirms an approval, has the value sent.
func TestHeadsSayTheValueSent(t *testing.T) {
	e := newWebEnv(t)
	e.start()
	p := painter{lang: e.srv.lang}
	head := func(op outbox.Op) string {
		t.Helper()
		got := headsOf(p.lang, webScreen{Entries: []screenEntry{p.entry(readmodel.ApprovalEntry{Op: op})}})
		if len(got) != 1 {
			t.Fatalf("heads = %q", got)
		}
		return got[0]
	}
	number := outbox.Op{Kind: outbox.KindSetCustomField, TaskGID: "t1", Payload: map[string]any{"field": "77", "field_name": "割引率", "type": "number"}}
	if got := head(withValue(number, 0.49, "0")); got != "割引率: 0.49 (≈ 0)" {
		t.Errorf("number: %q", got)
	}
	github := outbox.Op{Kind: outbox.KindGitHubSetField, TaskGID: "gh:PVTI_1", Payload: map[string]any{"project": "gh:PVT_" + strings.Repeat("a", 60),
		"field": "F", "field_name": "Status", "item_name": strings.Repeat("長い題", 40), "type": "single_select"}}
	if got := head(withValue(github, "f8", "Done")); got != "Status: Done (f8)" {
		t.Errorf("GitHub: %q", got)
	}
	if got := head(withValue(github, nil, "")); got != "Status: "+tNone.In(p.lang) {
		t.Errorf("GitHub cleared: %q", got)
	}
}
