package webui

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/amasok/asagao/internal/asana"
	"github.com/amasok/asagao/internal/asana/model"
	"github.com/amasok/asagao/internal/domain/task"
)

// The approval screen of a create shows its type and custom fields by name and value, with
// no terminal control characters from a field's name, an option's name, a custom value or
// the task's name (Issue #280, design.md 4.4).
func TestWebAttackCreateFieldsScreenControlChars(t *testing.T) {
	e := newWebEnv(t)
	ctx := context.Background()
	on := true
	if err := e.st.UpsertProjects(ctx, "w1", []asana.Project{{GID: "p1", Name: "P"}}, "me"); err != nil {
		t.Fatal(err)
	}
	if err := e.st.ReplaceProjectCustomFields(ctx, "p1", []asana.CustomFieldSetting{
		{GID: "s1", CustomField: asana.CustomField{GID: "cf1", Name: "優先\x1b[2J度", ResourceSubtype: "enum",
			EnumOptions: []asana.EnumOption{{GID: "o1", Name: "高\x07", Enabled: &on}}}},
		{GID: "s2", CustomField: asana.CustomField{GID: "cf2", Name: "メモ", ResourceSubtype: "text"}},
	}); err != nil {
		t.Fatal(err)
	}
	if err := e.st.ReplaceProjectCustomTypes(ctx, "p1", []model.CustomType{{GID: "ct1", Name: "バグ"}}); err != nil {
		t.Fatal(err)
	}
	e.queue(apvA, func(ctx context.Context) error {
		_, err := e.st.CreateTaskLocal(ctx, task.NewTask{ProjectGID: "p1", WorkspaceGID: "w1", Name: "作る\x1b]0;x\x07",
			Subtype: task.SubtypeMilestone,
			Fields:  []task.FieldSet{{FieldGID: "cf1", Value: "o1"}, {FieldGID: "cf2", Value: "cf1\x1b[31m\u009b"}}}, e.clock.Now())
		return err
	})
	e.start()
	b := e.browser()
	sc := e.screen(b, apvA)
	raw, _ := json.Marshal(sc.Content)
	s := string(raw)
	for _, bad := range []string{`\u001b`, `\u0007`, `\u009b`} {
		if strings.Contains(s, bad) {
			t.Fatalf("a control character reaches the screen (%s): %s", bad, s)
		}
	}
	for _, want := range []string{"優先", "高", "メモ"} {
		if !strings.Contains(s, want) {
			t.Errorf("the screen lacks %q: %s", want, s)
		}
	}
	// the type is shown
	if !strings.Contains(s, "マイルストーン") && !strings.Contains(strings.ToLower(s), "milestone") {
		t.Errorf("the type is not shown: %s", s)
	}
}
