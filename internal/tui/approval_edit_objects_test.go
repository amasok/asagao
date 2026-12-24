package tui

import (
	"context"
	"slices"
	"strings"
	"testing"

	"github.com/amasok/asagao/internal/asana"
	"github.com/amasok/asagao/internal/domain/task"
	"github.com/amasok/asagao/internal/store"
)

// Stage 4b of Issue #294 in the TUI (design-fields.md 5.1 章): the fields of a tag's
// change chosen from a list; and two lows of 4a: a person's value is named (not its gid),
// and + adds a custom field to a task created.

// low 5: the assignee of a change is shown by the person's name, not by the gid.
func TestApprovalEditNamesThePerson(t *testing.T) {
	st := fixtureStore(t)
	if err := st.UpsertProjects(context.Background(), "w1", []asana.Project{{GID: "p1", Name: "新居プロジェクト",
		Members: []asana.Ref{{GID: "me"}, {GID: "u2", Name: "Partner"}}}}, "me"); err != nil {
		t.Fatal(err)
	}
	agentCall(t, st, editApvID, func(ctx context.Context) error {
		return st.UpdateTaskLocal(ctx, "t1", map[string]any{"assignee": "u2"}, testNow)
	})
	h := storeHarness(t, st, 140, 50)
	h.openApprovals()
	h.key("e")
	h.tableOn("assignee")
	if s := h.screen(); strings.Contains(s, "u2") {
		t.Errorf("a gid is shown:\n%s", s)
	}
	line := ""
	for _, l := range strings.Split(h.screen(), "\n") {
		if line == "" && strings.Contains(l, tApvAssignee.In(h.m.lang)) {
			line = l
		}
	}
	if !strings.Contains(line, "Partner") {
		t.Errorf("the assignee is not named: %q\n%s", line, h.screen())
	}
}

// 4b: a tag's color is chosen from Asana's colors, and sent so.
func TestApprovalEditTagColorChosen(t *testing.T) {
	st := fixtureStore(t)
	if err := st.UpsertTags(context.Background(), []asana.Tag{{GID: "g7", Name: "急ぎ", Workspace: &asana.Ref{GID: "w1"}}}); err != nil {
		t.Fatal(err)
	}
	agentCall(t, st, editApvID, func(ctx context.Context) error {
		return st.UpdateTagLocal(ctx, "g7", map[string]any{"name": "とても急ぎ"}, testNow)
	})
	h := storeHarness(t, st, 140, 50)
	h.openApprovals()
	h.key("e", "G", "enter")
	pickTo(t, h, fieldLabel(h.m.lang, "color"))
	h.key("enter") // the color added: its list opens
	e := h.m.apv.screen.edit
	if e.pick == nil || e.pick.field != "color" {
		t.Fatalf("pick = %+v", e.pick)
	}
	pickTo(t, h, "dark-blue")
	h.key("enter")
	if p := entryPayload(t, st, 1); p["color"] != "dark-blue" || p["name"] != "とても急ぎ" {
		t.Fatalf("payload = %+v", p)
	}
}

// low 6: + on a task created adds one of its project's custom fields, then its value.
func TestApprovalEditAddCreateCustomField(t *testing.T) {
	st := fixtureStore(t)
	ctx := context.Background()
	if err := st.UpsertProjects(ctx, "w1", []asana.Project{{GID: "p1", Name: "新居プロジェクト", Members: []asana.Ref{{GID: "me"}}}}, "me"); err != nil {
		t.Fatal(err)
	}
	f := asana.CustomFieldSetting{CustomField: asana.CustomField{GID: "cf1", Name: "優先度", ResourceSubtype: "enum", Type: "enum",
		EnumOptions: []asana.EnumOption{{GID: "o1", Name: "高"}, {GID: "o2", Name: "低"}}}}
	if err := st.ReplaceProjectCustomFields(ctx, "p1", []asana.CustomFieldSetting{f}); err != nil {
		t.Fatal(err)
	}
	agentCall(t, st, editApvID, func(ctx context.Context) error {
		_, err := st.CreateTaskLocal(ctx, store.NewTask{Name: "新しい", WorkspaceGID: "w1", ProjectGID: "p1",
			Fields: []task.FieldSet{}}, testNow)
		return err
	})
	h := storeHarness(t, st, 140, 50)
	h.openApprovals()
	h.key("e", "G", "enter")
	pickTo(t, h, tApvPlusCustomField.In(h.m.lang))
	h.key("enter")
	pickTo(t, h, "優先度")
	h.key("enter")
	e := h.m.apv.screen.edit
	if e.pick == nil || e.pick.field != "custom_fields.cf1" {
		t.Fatalf("pick = %+v", e.pick)
	}
	pickTo(t, h, "低")
	h.key("enter")
	if !strings.Contains(h.screen(), "優先度") {
		t.Errorf("the field is not named:\n%s", h.screen())
	}
	cf, _ := entryPayload(t, st, 1)["custom_fields"].(map[string]any)
	if cf["cf1"] != "o2" {
		t.Fatalf("custom_fields = %+v", cf)
	}
	if e := h.m.apv.screen.edit; e != nil && slices.Contains(e.fields, "custom_fields.cf1") {
		t.Errorf("draft still open: %+v", e)
	}
}
