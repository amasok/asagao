package app_test

import (
	"strings"
	"testing"

	"github.com/amasok/asagao/internal/app"
	"github.com/amasok/asagao/internal/domain/desk"
	"github.com/amasok/asagao/internal/domain/outbox"
	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/readmodel"
)

// What an approval's screens say of a create that sends a local-only task (Issue #296,
// design-tui.md 7.6).
func TestApprovalLocalItems(t *testing.T) {
	long := strings.Repeat("長", 90)
	ops := []outbox.Op{
		{Kind: outbox.KindCreateTask, TaskGID: "local:a", ApprovalSeq: 1, Payload: map[string]any{"name": "API を直す"}},
		{Kind: outbox.KindCreateTask, TaskGID: "local:b", ApprovalSeq: 2, Payload: map[string]any{"name": "テストを\x1b[31m足す\n" + long}},
		{Kind: outbox.KindAddDependency, TaskGID: "local:a", ApprovalSeq: 3, Payload: map[string]any{"dependency": "local:b", "dependency_name": "古い名前"}},
		{Kind: outbox.KindAddDependency, TaskGID: "local:a", ApprovalSeq: 4, Payload: map[string]any{"dependency": "999", "dependency_name": "Asana の前提"}},
		{Kind: outbox.KindCreateTask, TaskGID: "local:c", ApprovalSeq: 5},
	}
	src := map[string]readmodel.DeskSendSource{
		"local:a": {GID: "desk:a", Assignee: desk.AssigneeMe, AssigneeBy: "mcp:claude-code", Deps: 2},
		"local:b": {GID: "desk:b", Assignee: desk.AssigneeAgent, AssigneeBy: "tui"},
		"local:c": {GID: "desk:c"},
	}
	v := app.ApprovalLocalOf(ops, 0, src)
	if v == nil || v.Assignee != desk.AssigneeMe || v.DependenciesKept != 1 || len(v.DependenciesSent) != 2 {
		// (2 on the desk: local:b goes with it, the other stays; "999" is Asana's)
		t.Fatalf("a: %+v", v)
	}
	if d := v.DependenciesSent[0]; d.Seq != 2 || strings.ContainsAny(d.Name, "\x1b\n") || !strings.HasPrefix(d.Name, "テストを") ||
		len([]rune(d.Name)) != 81 || !strings.HasSuffix(d.Name, "…") {
		t.Errorf("a prerequisite created here: %+v", d)
	}
	if d := v.DependenciesSent[1]; d.Seq != 0 || d.Name != "Asana の前提" {
		t.Errorf("a prerequisite in Asana: %+v", d)
	}
	lines := func(v *readmodel.ApprovalLocalView) string {
		var out []string
		for _, it := range app.ApprovalLocalItems(i18n.Ja, v) {
			out = append(out, it.Name+": "+it.Value)
		}
		return strings.Join(out, "\n")
	}
	got := lines(v)
	for _, want := range []string{"担当: @自分←AI (Asana には送りません)", "前提: → [2] テストを", "前提: → Asana の前提", "前提 (上げずに残す): 1"} {
		if !strings.Contains(got, want) {
			t.Errorf("lacks %q:\n%s", want, got)
		}
	}
	if got := lines(app.ApprovalLocalOf(ops, 1, src)); got != "担当: @AI (Asana には送りません)" {
		t.Errorf("b: %q", got)
	}
	// nothing to say, another kind of entry, a placeholder no local task is sent as
	for _, i := range []int{4, 2, 9} {
		if v := app.ApprovalLocalOf(ops, i, src); v != nil {
			t.Errorf("entry %d: %+v", i, v)
		}
	}
	if v := app.ApprovalLocalOf(ops, 0, nil); v != nil {
		t.Errorf("no sources: %+v", v)
	}
	if got := app.ApprovalLocalItems(i18n.Ja, nil); got != nil {
		t.Errorf("nil: %+v", got)
	}
}
