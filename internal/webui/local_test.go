package webui

import (
	"strings"
	"testing"

	"github.com/amasok/asagao/internal/domain/outbox"
	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/readmodel"
)

// A create that sends a local-only task shows its own assignee (not sent) and its
// prerequisites (Issue #296, design-tui.md 7.6), made visible on one line.
func TestWebCreateShowsLocalAssigneeAndDeps(t *testing.T) {
	p := painter{lang: i18n.Ja, local: map[string]*readmodel.ApprovalLocalView{
		"local:a": {Assignee: "agent", DependenciesSent: []readmodel.ApprovalLocalDep{{Seq: 2, Name: "テストを‮足す"}}, DependenciesKept: 1},
	}}
	e := p.entry(readmodel.ApprovalEntry{Op: outbox.Op{Kind: outbox.KindCreateTask, TaskGID: "local:a", Payload: map[string]any{"name": "API を直す"}}})
	var got []string
	for _, it := range e.Items {
		got = append(got, it.Key+": "+it.Value)
		for _, r := range it.Key + it.Value {
			if r >= 0x202a && r <= 0x202e {
				t.Errorf("bidi left in %q", it.Value)
			}
		}
	}
	s := strings.Join(got, "\n")
	for _, want := range []string{"担当: @AI (Asana には送りません)", "前提: → [2] テストを", "前提 (上げずに残す): 1"} {
		if !strings.Contains(s, want) {
			t.Errorf("lacks %q:\n%s", want, s)
		}
	}
	// another create says nothing of it
	e = p.entry(readmodel.ApprovalEntry{Op: outbox.Op{Kind: outbox.KindCreateTask, TaskGID: "local:b", Payload: map[string]any{"name": "x"}}})
	for _, it := range e.Items {
		if strings.Contains(it.Key, "担当") || strings.Contains(it.Key, "前提") {
			t.Errorf("not a local task's: %+v", it)
		}
	}
}
