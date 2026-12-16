package cli

import (
	"context"
	"strings"
	"testing"

	"github.com/amasok/asagao/internal/asana"
)

// addCreateFields gives p1 a multi_enum タグ (A, B, C) and a text メモ besides 優先度.
func addCreateFields(t *testing.T, path string) {
	t.Helper()
	st, err := openStore(t, context.Background(), path)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	on := true
	err = st.ReplaceProjectCustomFields(context.Background(), "p1", []asana.CustomFieldSetting{
		{GID: "s1", CustomField: asana.CustomField{GID: "cf1", Name: "優先度", ResourceSubtype: "enum",
			EnumOptions: []asana.EnumOption{{GID: "o1", Name: "高", Enabled: &on}, {GID: "o2", Name: "中", Enabled: &on}}}},
		{GID: "s2", CustomField: asana.CustomField{GID: "cf2", Name: "タグ", ResourceSubtype: "multi_enum",
			EnumOptions: []asana.EnumOption{{GID: "oa", Name: "A", Enabled: &on}, {GID: "ob", Name: "B", Enabled: &on}, {GID: "oc", Name: "C", Enabled: &on}}}},
		{GID: "s3", CustomField: asana.CustomField{GID: "cf3", Name: "メモ", ResourceSubtype: "text"}},
	})
	if err != nil {
		t.Fatal(err)
	}
}

// task create --field タグ=A,B sets both options (not split into two flags), the type and
// the other fields go in the same create, and --dry-run writes nothing.
func TestAttackTaskCreateFieldMultiEnum(t *testing.T) {
	path := writeCLIEnv(t)
	addCreateFields(t, path)
	out, err := runCLI(t, "task", "create", "新作", "--project", "p1", "--type", "milestone", "--due", "2026-12-25",
		"--field", "タグ=A,B", "--field", "優先度=高", "--field", "メモ=a=b,c")
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	ops := cliOps(t, path)
	if len(ops) != 1 {
		t.Fatalf("want one create, got %v", opKinds(ops))
	}
	p := ops[0].Payload
	cf, _ := p["custom_fields"].(map[string]any)
	if p["resource_subtype"] != "milestone" || cf["cf1"] != "o1" || cf["cf3"] != "a=b,c" {
		t.Fatalf("payload %v", p)
	}
	if tags, _ := cf["cf2"].([]any); len(tags) != 2 || tags[0] != "oa" || tags[1] != "ob" {
		t.Fatalf("multi_enum = %v", cf["cf2"])
	}
}

func TestAttackTaskCreateFieldRefusals(t *testing.T) {
	path := writeCLIEnv(t)
	addCreateFields(t, path)
	for _, args := range [][]string{
		{"--field", "タグ=A,Z"},                                                   // an unknown option
		{"--field", "タグ=A", "--field", "タグ=B"},                                  // the same name twice
		{"--field", "タグ=A", "--field", "cf2=B"},                                 // the same field by gid and name
		{"--field", "優先度"},                                                      // no value
		{"--field", "優先度="},                                                     // empty
		{"--field", "無い=x"},                                                     // no such field
		{"--type", "milestone", "--start", "2026-12-01", "--due", "2026-12-25"}, // milestone + start
		{"--type", "nonsense"},
		{"--field", "メモ=" + strings.Repeat("x", 1025)},
		{"--field", "優先度=高", "--parent", "t1"},
	} {
		out, err := runCLI(t, append([]string{"task", "create", "x", "--project", "p1"}, args...)...)
		if err == nil {
			t.Errorf("%v: no error\n%s", args, out)
		}
	}
	if ops := cliOps(t, path); len(ops) != 0 {
		t.Fatalf("a refused create queued %v", opKinds(ops))
	}
}

func TestAttackTaskCreateFieldDryRun(t *testing.T) {
	path, requests, run := dryRunEnv(t)
	addCreateFields(t, path)
	before := storeState(t, path)
	out, errOut, err := run("--json", "task", "create", "新作", "--project", "p1", "--type", "milestone",
		"--field", "タグ=A,B", "--dry-run")
	if err != nil {
		t.Fatalf("%v\n%s%s", err, out, errOut)
	}
	if !strings.Contains(out, `"resource_subtype"`) || !strings.Contains(out, "oa") || !strings.Contains(out, "ob") {
		t.Fatalf("the plan lacks the type or fields: %s", out)
	}
	if strings.Contains(out, "local:") {
		t.Fatalf("a local gid of the copy: %s", out)
	}
	if after := storeState(t, path); after != before {
		t.Fatalf("dry-run changed the store:\n%s\n%s", before, after)
	}
	if requests.Load() != 0 {
		t.Fatal("dry-run reached Asana")
	}
	// a bad one fails the same in dry-run
	if _, _, err := run("task", "create", "x", "--project", "p1", "--field", "タグ=Z", "--dry-run"); err == nil {
		t.Fatal("dry-run accepted an unknown option")
	}
}
