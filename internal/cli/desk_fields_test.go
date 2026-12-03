package cli

import (
	"context"
	"strings"
	"testing"

	"github.com/amasok/asagao/internal/asana/model"
)

// Issue #151 段 3 through the CLI: task field on a local-only task placed in Asana project
// 新居 (p1) sets its local value of p1's field; --add-option is refused; --clear clears a
// field that left the project too.
func TestDeskFieldsCLI(t *testing.T) {
	path := deskCLIEnv(t)
	ctx := context.Background()
	on := true
	st, _ := openStore(t, ctx, path)
	settings := []model.CustomFieldSetting{
		{CustomField: model.CustomField{GID: "cf1", Name: "優先度", ResourceSubtype: "enum",
			EnumOptions: []model.EnumOption{{GID: "o1", Name: "高", Enabled: &on}, {GID: "o2", Name: "中", Enabled: &on}}}},
		{CustomField: model.CustomField{GID: "cf2", Name: "見積", ResourceSubtype: "number"}},
	}
	if err := st.ReplaceProjectCustomFields(ctx, "p1", settings); err != nil {
		t.Fatal(err)
	}
	st.Close()

	out, _ := mustRun(t, "--json", "task", "create", "棚を測る", "--local-only", "--project", "新居")
	g := decode[writeResult](t, out).TaskGID
	out, _ = mustRun(t, "--json", "task", "field", g, "優先度", "高")
	if r := decode[writeResult](t, out); !r.LocalOnly || r.Sent {
		t.Errorf("field: %+v", r)
	}
	text, _ := mustRun(t, "task", "field", g, "見積", "3")
	if !strings.Contains(text, "「見積」を「3」にしました") || !strings.Contains(text, "Asana には送りません") {
		t.Errorf("said %q", text)
	}
	if _, _, err := runCLISplit(t, "task", "field", g, "優先度", "最優先", "--add-option"); err == nil ||
		!strings.Contains(cliMessage(err), "選択肢は足せません") {
		t.Errorf("--add-option: %v", err)
	}
	shown, _ := mustRun(t, "task", "show", g)
	if !strings.Contains(shown, "高") || !strings.Contains(shown, "3") {
		t.Errorf("show: %s", shown)
	}

	// 見積 leaves 新居: shown apart, cleared by --clear.
	st, _ = openStore(t, ctx, path)
	if err := st.ReplaceProjectCustomFields(ctx, "p1", settings[:1]); err != nil {
		t.Fatal(err)
	}
	if ops, _ := st.ListOps(ctx); len(ops) != 0 {
		t.Errorf("outbox: %+v", ops)
	}
	st.Close()
	shown, _ = mustRun(t, "task", "show", g)
	if !strings.Contains(shown, "使えなくなったフィールド") {
		t.Errorf("detached not shown: %s", shown)
	}
	if _, _, err := runCLISplit(t, "task", "field", g, "見積", "5"); err == nil {
		t.Error("a detached field took a value")
	}
	mustRun(t, "task", "field", g, "見積", "--clear")
	if shown, _ = mustRun(t, "task", "show", g); strings.Contains(shown, "使えなくなったフィールド") {
		t.Errorf("not cleared: %s", shown)
	}
}
