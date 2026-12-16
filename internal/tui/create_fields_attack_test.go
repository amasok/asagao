package tui

import (
	"context"
	"strings"
	"testing"

	"github.com/amasok/asagao/internal/asana"
	"github.com/amasok/asagao/internal/domain/task"
)

// The approval screen of a create (Issue #280, design.md 4.4) shows the type and the
// custom fields by name and value; a control character in a name or value is shown as its
// code and never reaches the terminal; a text equal to another field's gid stays a text.
func TestApprovalAttackCreateFieldsScreen(t *testing.T) {
	st := fixtureStore(t)
	ctx := context.Background()
	on := true
	if err := st.ReplaceProjectCustomFields(ctx, "p1", []asana.CustomFieldSetting{
		{GID: "s1", CustomField: asana.CustomField{GID: "cf1", Name: "優先度", ResourceSubtype: "enum",
			EnumOptions: []asana.EnumOption{{GID: "o1", Name: "高", Enabled: &on}}}},
		{GID: "s2", CustomField: asana.CustomField{GID: "cf2", Name: "メモ", ResourceSubtype: "text"}},
	}); err != nil {
		t.Fatal(err)
	}
	agentCall(t, st, tuiApvID, func(ctx context.Context) error {
		_, err := st.CreateTaskLocal(ctx, task.NewTask{ProjectGID: "p1", WorkspaceGID: "w1", Name: "作るもの",
			Subtype: task.SubtypeMilestone,
			Fields:  []task.FieldSet{{FieldGID: "cf1", Value: "o1"}, {FieldGID: "cf2", Value: "cf1\x1b[2J\u202e"}}}, testNow)
		return err
	})
	h := storeHarness(t, st, 120, 40)
	h.openApprovals()
	h.key("a")
	raw := h.m.render()
	s := h.screen()
	for _, want := range []string{"優先度", "高", "メモ"} {
		if !strings.Contains(s, want) {
			t.Errorf("the screen lacks %q:\n%s", want, s)
		}
	}
	if strings.Contains(raw, "\x1b[2J") || strings.Contains(raw, "\u202e") {
		t.Errorf("a control character of a value reaches the terminal")
	}
	// the text "cf1..." does not turn into the name of the field 優先度 on the メモ line
	for _, line := range strings.Split(s, "\n") {
		if strings.Contains(line, "メモ") && strings.Contains(line, "優先度") {
			t.Errorf("a text value reads as another field's name: %q", line)
		}
	}
}
