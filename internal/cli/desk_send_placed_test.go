package cli

import (
	"context"
	"strings"
	"testing"

	"github.com/amasok/asagao/internal/asana/model"
)

// Issue #151 段 4 through the CLI: task send of a placed task with no destination; the
// dry run tells the subtasks' values kept, and with --with-subtask-fields the project the
// subtask is put in.
func TestSendPlacedThroughCLI(t *testing.T) {
	path := deskCLIEnv(t)
	ctx := context.Background()
	st, _ := openStore(t, ctx, path)
	on := true
	if err := st.ReplaceProjectCustomFields(ctx, "p1", []model.CustomFieldSetting{
		{CustomField: model.CustomField{GID: "cf1", Name: "優先度", ResourceSubtype: "enum",
			EnumOptions: []model.EnumOption{{GID: "o1", Name: "高", Enabled: &on}, {GID: "o2", Name: "低", Enabled: &on}}}},
	}); err != nil {
		t.Fatal(err)
	}
	st.Close()
	out, _ := mustRun(t, "--json", "task", "create", "棚", "--local-only", "--project", "新居")
	g := decode[writeResult](t, out).TaskGID
	mustRun(t, "task", "field", g, "優先度", "高")
	out, _ = mustRun(t, "--json", "task", "create", "測る", "--local-only", "--parent", g)
	sub := decode[writeResult](t, out).TaskGID
	mustRun(t, "task", "field", sub, "優先度", "低")

	text, _ := mustRun(t, "task", "send", g, "--dry-run")
	for _, want := range []string{"置いたところ", "「測る」の 優先度: 低（サブタスクの値）", "サブタスク 1 件のローカルの値は送らず、メモに残します（--with-subtask-fields で送る）"} {
		if !strings.Contains(text, want) {
			t.Errorf("dry run lacks %q:\n%s", want, text)
		}
	}
	text, _ = mustRun(t, "task", "send", g, "--dry-run", "--with-subtask-fields")
	if !strings.Contains(text, "サブタスク「測る」をプロジェクト「") || strings.Contains(text, "サブタスクの値") {
		t.Errorf("dry run with subtask fields:\n%s", text)
	}
	st, _ = openStore(t, ctx, path)
	defer st.Close()
	if ops, _ := st.ListOps(ctx); len(ops) != 0 {
		t.Errorf("the dry runs queued: %+v", ops)
	}
}
