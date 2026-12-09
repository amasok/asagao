package cli

import (
	"context"
	"strings"
	"testing"

	"github.com/amasok/asagao/internal/i18n"
)

// Issue #231: a stale 402 flag on a project that does have fields must not produce the
// plan reason (project fields, --json, group-by).
func TestAttackStaleRefusedFlagWithFields(t *testing.T) {
	path := fieldsCLIEnv(t)
	ctx := context.Background()
	st, err := openStore(t, ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	if err := st.SetProjectCustomFieldsRefused(ctx, "p1", true); err != nil {
		t.Fatal(err)
	}
	_ = st.Close()

	out, err := runCLI(t, "project", "fields", "新居")
	if err != nil || strings.Contains(out, "無料プラン") || !strings.Contains(out, "優先度") {
		t.Fatalf("fields: %v\n%s", err, out)
	}
	out, err = runCLI(t, "task", "list", "--project", "新居", "--group-by", "優先度")
	if err != nil || strings.Contains(out, "無料プラン") {
		t.Fatalf("group-by existing field: %v\n%s", err, out)
	}
	// an unknown field of a project with fields keeps the usual reason, not the plan's
	_, err = runCLI(t, "task", "list", "--project", "新居", "--group-by", "存在しない")
	if err == nil || strings.Contains(err.Error(), "無料プラン") {
		t.Fatalf("unknown field: %v", err)
	}
}

// The English wording: names the free plan and the alternatives, no --all hint with --all.
func TestAttackPlanRefusedEnglish(t *testing.T) {
	fieldsPlanEnv(t, true)
	withLang(t, i18n.En)
	out, err := runCLI(t, "project", "fields", "新居", "--all")
	if err != nil || !strings.Contains(out, "A free plan cannot read the project's custom field settings") || strings.Contains(out, "--all") {
		t.Fatalf("fields: %v\n%s", err, out)
	}
	_, err = runCLI(t, "task", "list", "--project", "新居", "--group-by", "優先度")
	if err == nil || !strings.Contains(err.Error(), "free plan") || !strings.Contains(err.Error(), `"section"`) || !strings.Contains(err.Error(), `"assignee"`) {
		t.Fatalf("group-by: %v", err)
	}
}
