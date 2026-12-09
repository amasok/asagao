package cli

import (
	"context"
	"strings"
	"testing"
)

// fieldsPlanEnv is fieldsCLIEnv whose project 新居 (p1) shows no custom fields; refused
// says Asana answered the fetch of its field settings with 402 (Issue #231).
func fieldsPlanEnv(t *testing.T, refused bool) {
	t.Helper()
	path := fieldsCLIEnv(t)
	ctx := context.Background()
	st, err := openStore(t, ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	if err := st.ReplaceProjectCustomFields(ctx, "p1", nil); err != nil {
		t.Fatal(err)
	}
	if err := st.SetProjectCustomFieldsRefused(ctx, "p1", refused); err != nil {
		t.Fatal(err)
	}
}

// Issue #231: after a 402, project fields says that the plan cannot read the fields, with
// or without --all, and does not suggest --all.
func TestProjectFieldsPlanRefused(t *testing.T) {
	fieldsPlanEnv(t, true)
	for _, args := range [][]string{{"project", "fields", "新居"}, {"project", "fields", "新居", "--all"}} {
		out, err := runCLI(t, args...)
		if err != nil {
			t.Fatalf("%v: %v\n%s", args, err, out)
		}
		if !strings.Contains(out, "無料プラン") || strings.Contains(out, "--all") {
			t.Fatalf("%v: should name the plan, not --all:\n%s", args, out)
		}
	}
}

// --json prints [] (not null) when the project shows no fields.
func TestProjectFieldsJSONEmpty(t *testing.T) {
	for _, refused := range []bool{true, false} {
		fieldsPlanEnv(t, refused)
		for _, args := range [][]string{{"project", "fields", "新居", "--json"}, {"project", "fields", "新居", "--all", "--json"}} {
			out, err := runCLI(t, args...)
			if err != nil || strings.TrimSpace(out) != "[]" {
				t.Fatalf("refused %v %v: %v\n%q", refused, args, err, out)
			}
		}
	}
}

// Without a 402, --all does not suggest --all; without it, the hint stays.
func TestProjectFieldsNoneHint(t *testing.T) {
	fieldsPlanEnv(t, false)
	out, err := runCLI(t, "project", "fields", "新居")
	if err != nil || !strings.Contains(out, "--all") || strings.Contains(out, "無料プラン") {
		t.Fatalf("without --all: %v\n%s", err, out)
	}
	out, err = runCLI(t, "project", "fields", "新居", "--all")
	if err != nil || strings.Contains(out, "--all") || !strings.Contains(out, "カスタムフィールドはありません") {
		t.Fatalf("with --all: %v\n%s", err, out)
	}
}

// task list --group-by <field> after a 402 names the plan, not "not a single-choice field".
func TestGroupByPlanRefused(t *testing.T) {
	fieldsPlanEnv(t, true)
	out, err := runCLI(t, "task", "list", "--project", "新居", "--group-by", "優先度")
	if err == nil || !strings.Contains(err.Error(), "無料プラン") || strings.Contains(err.Error(), "single-choice") {
		t.Fatalf("err = %v\n%s", err, out)
	}
	// section and assignee still work
	if out, err := runCLI(t, "task", "list", "--project", "新居", "--group-by", "section"); err != nil {
		t.Fatalf("section: %v\n%s", err, out)
	}
}

// Without a 402, an unknown field keeps the usual reason.
func TestGroupByNoFieldsNotRefused(t *testing.T) {
	fieldsPlanEnv(t, false)
	_, err := runCLI(t, "task", "list", "--project", "新居", "--group-by", "優先度")
	if err == nil || strings.Contains(err.Error(), "無料プラン") {
		t.Fatalf("err = %v", err)
	}
}
