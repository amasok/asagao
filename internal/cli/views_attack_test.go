package cli

import (
	"context"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/amasok/asagao/internal/asana"
	"github.com/amasok/asagao/internal/config"
)

// viewsAttackEnv is viewsCLIEnv plus due dates, a task without one and a single-choice
// field 優先度 (gid 7001) on the project.
func viewsAttackEnv(t *testing.T) {
	t.Helper()
	viewsCLIEnv(t)
	ctx := context.Background()
	st, err := openStore(t, ctx, filepath.Join(config.DataDir(), "store.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	if err := st.ReplaceProjectCustomFields(ctx, "1001", []asana.CustomFieldSetting{{CustomField: asana.CustomField{
		GID: "7001", Name: "優先度", ResourceSubtype: "enum",
		EnumOptions: []asana.EnumOption{{GID: "8001", Name: "高"}, {GID: "8002", Name: "低"}}}}}); err != nil {
		t.Fatal(err)
	}
	in := []asana.Membership{{Project: &asana.Ref{GID: "1001"}, Section: &asana.Ref{GID: "11"}}}
	me := &asana.Ref{GID: "1", Name: "Me"}
	if err := st.UpsertTasks(ctx, []asana.Task{
		{GID: "105", Name: "期限なし", Assignee: me, Memberships: in},
		{GID: "106", Name: "遅れている", Assignee: me, Memberships: in, DueOn: "2020-01-01",
			CustomFields: []asana.CustomField{{GID: "7001", Name: "優先度", ResourceSubtype: "enum", EnumValue: &asana.EnumOption{GID: "8001"}}}},
	}); err != nil {
		t.Fatal(err)
	}
}

func vrun(t *testing.T, args ...string) string {
	t.Helper()
	out, err := runCLI(t, args...)
	if err != nil {
		t.Fatalf("%v: %v\n%s", args, err, out)
	}
	return out
}

func TestViewsCLIStatuses(t *testing.T) {
	viewsAttackEnv(t)
	for status, tc := range map[string]struct{ has, not []string }{
		"open":      {[]string{"ソファを買う", "電気の契約", "期限なし"}, []string{"済んだこと"}},
		"overdue":   {[]string{"遅れている"}, []string{"ソファを買う", "期限なし", "済んだこと"}},
		"due_week":  {[]string{"遅れている"}, []string{"期限なし", "済んだこと"}},
		"completed": {[]string{"済んだこと"}, []string{"ソファを買う", "遅れている"}},
		"all":       {[]string{"済んだこと", "遅れている", "期限なし"}, nil},
	} {
		vrun(t, "views", "save", status, "--project", "新居", "--status", status)
		out := vrun(t, "task", "list", "--project", "新居", "--view", status)
		for _, w := range tc.has {
			if !strings.Contains(out, w) {
				t.Errorf("%s lacks %s:\n%s", status, w, out)
			}
		}
		for _, w := range tc.not {
			if strings.Contains(out, w) {
				t.Errorf("%s has %s:\n%s", status, w, out)
			}
		}
	}
}

func TestViewsCLILimitAndGroupField(t *testing.T) {
	viewsAttackEnv(t)
	vrun(t, "views", "save", "all", "--project", "新居", "--status", "all")
	js, _, err := runCLISplit(t, "task", "list", "--project", "新居", "--view", "all", "--limit", "2", "--json")
	if err != nil || strings.Count(js, `"resource_subtype"`) != 2 {
		t.Fatalf("--limit 2: %v\n%s", err, js)
	}
	vrun(t, "views", "save", "優先", "--project", "新居", "--group-by", "優先度")
	b, _ := os.ReadFile(config.ViewsFilePath())
	if !strings.Contains(string(b), "field:7001") {
		t.Fatalf("stored:\n%s", b)
	}
	out := vrun(t, "task", "list", "--project", "新居", "--view", "優先")
	if !strings.Contains(out, "高") || !strings.Contains(out, "遅れている") {
		t.Fatalf("grouped by the field:\n%s", out)
	}
	// Once the field is gone from the project, the view is an error.
	ctx := context.Background()
	st, err := openStore(t, ctx, filepath.Join(config.DataDir(), "store.db"))
	if err != nil {
		t.Fatal(err)
	}
	if err := st.ReplaceProjectCustomFields(ctx, "1001", nil); err != nil {
		t.Fatal(err)
	}
	_ = st.Close()
	if out, err := runCLI(t, "task", "list", "--project", "新居", "--view", "優先"); err == nil {
		t.Fatalf("the field is gone, but the view lists:\n%s", out)
	}
}

func TestViewsCLIGoneTagAndFilterFlags(t *testing.T) {
	viewsAttackEnv(t)
	if err := os.MkdirAll(filepath.Dir(config.ViewsFilePath()), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(config.ViewsFilePath(), []byte("[[view]]\nproject = \"1001\"\nname = \"v\"\ntags = [\"999999\"]\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if out, err := runCLI(t, "task", "list", "--project", "新居", "--view", "v"); err == nil {
		t.Fatalf("a gone tag lists:\n%s", out)
	}
	if err := os.WriteFile(config.ViewsFilePath(), []byte("[[view]]\nproject = \"1001\"\nname = \"v\"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{
		{"--assignee", "me"}, {"--tag-match", "all"}, {"--completed"}, {"--overdue"}, {"--due-before", "2030-01-01"},
		{"--due-after", "2020-01-01"}, {"--section", "家具"}, {"--modified-within", "3"}, {"--field", "優先度"},
	} {
		out, err := runCLI(t, append([]string{"task", "list", "--project", "新居", "--view", "v"}, args...)...)
		if err == nil || !strings.Contains(err.Error(), args[0]) {
			t.Errorf("%v: %v\n%s", args, err, out)
		}
	}
	// A view alone still lists.
	vrun(t, "task", "list", "--project", "新居", "--view", "v")
}

func TestViewsCLISaveRefusals(t *testing.T) {
	viewsAttackEnv(t)
	manyTags := make([]string, 300)
	for i := range manyTags {
		manyTags[i] = "--tag=t" + strconv.Itoa(i)
	}
	cases := [][]string{
		{"views", "save", "a\x1b]0;pwn\x07b", "--project", "新居"},
		{"views", "save", "a\x00b", "--project", "新居"},
		{"views", "save", "a\u009b31mb", "--project", "新居"},
		{"views", "save", strings.Repeat("あ", 41), "--project", "新居"},
		{"views", "save", " x", "--project", "新居"},
		{"views", "save", "x", "--project", "新居", "--tag", "a\x1b[2Jb"},
		{"views", "save", "x", "--project", "新居", "--field", "a\x1b[2Jb"},
		{"views", "save", "x", "--project", "新居", "--assignee", "a\x1b[2Jb"},
		{"views", "save", "x", "--project", "新居", "--group-by", "a\x1b[2Jb"},
		{"views", "save", "x", "--project", "新居", "--mode", "a\x1b[2Jb"},
		{"views", "save", "x", "--project", "新居", "--status", "a\x1b[2Jb"},
		{"views", "save", "x", "--project", "a\x1b[2Jb"},
		{"views", "save", "x", "--project", "desk:home"},
		{"views", "save", "x", "--project", "7777"},
		{"views", "save", "x", "--project", "新居", "--group-by", "assignee,assignee"},
		{"views", "save", "x", "--project", "新居", "--field", strings.Repeat("f", 20000)},
		{"views", "save", "x"},
		append([]string{"views", "save", "x", "--project", "新居"}, manyTags...),
	}
	for _, args := range cases {
		out, err := runCLI(t, args...)
		if err == nil {
			t.Errorf("saved %.100v", args)
			continue
		}
		if strings.ContainsAny(err.Error()+out, "\x1b\x07\x00") || strings.Contains(err.Error()+out, "\u009b") {
			t.Errorf("%.60v: control characters shown: %q", args, err.Error()+out)
		}
	}
	if _, err := os.Stat(config.ViewsFilePath()); !os.IsNotExist(err) {
		b, _ := os.ReadFile(config.ViewsFilePath())
		t.Fatalf("a refused view wrote the file: %v\n%.300s", err, b)
	}
	// 20 views a project at most.
	for i := range 20 {
		vrun(t, "views", "save", "v"+strconv.Itoa(i), "--project", "新居")
	}
	if out, err := runCLI(t, "views", "save", "one-more", "--project", "新居"); err == nil {
		t.Fatalf("21st view saved:\n%s", out)
	}
}

// Every command refuses a bad file without a control character and leaves it as it is,
// including rm and a save that could overwrite.
func TestViewsCLIBadFileAllCommands(t *testing.T) {
	viewsAttackEnv(t)
	for _, body := range []string{
		"[[view]]\nproject = \"1001\"\nname = \"v\"\nmode = \"\x1b[2J\"\n",
		"[[view]]\nproject = \"1001\"\nname = \"v\"\ntags = [\"\x1b[2J\"]\n",
		"[[view]]\nproject = \"1001\"\nname = \"a\x1b]0;x\x07\"\n",
		"[[view]]\nproject = \"\x1b[2J\"\nname = \"v\"\n",
		"[[view]]\nproject = \"1001\"\nname = \"v\"\ngroup_by = \"\x1b[2J\"\n",
		"[[view]]\nproject = \"1001\"\nname = \"v\"\n[[view]]\nproject = \"1001\"\nname = \"v\"\n",
		"junk \x1b[2J",
	} {
		if err := os.MkdirAll(filepath.Dir(config.ViewsFilePath()), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(config.ViewsFilePath(), []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
		for _, args := range [][]string{
			{"views", "list"}, {"views", "list", "--project", "1001"}, {"views", "rm", "v", "--project", "1001"},
			{"views", "save", "v", "--project", "新居", "--force"}, {"task", "list", "--project", "新居", "--view", "v"},
		} {
			var out, errOut strings.Builder
			if code := runApp(&app{wiring: testWiring(), baseURL: unreachableAsana(t)}, args, &out, &errOut); code == 0 {
				t.Errorf("%v read %q", args, body)
			}
			if s := out.String() + errOut.String(); strings.ContainsAny(s, "\x1b\x07\x00") || strings.Contains(s, "\u009b") {
				t.Errorf("%v: control characters shown: %q", args, s)
			}
		}
		if after, _ := os.ReadFile(config.ViewsFilePath()); string(after) != body {
			t.Errorf("the file was rewritten:\n%q\n%q", body, after)
		}
	}
}

func TestViewsCLIRmEdges(t *testing.T) {
	viewsAttackEnv(t)
	for _, args := range [][]string{
		{"views", "rm", "v"}, {"views", "rm", "v", "--project", "9999"}, {"views", "rm", "v", "--project", "desk:home"},
		{"views", "list", "--project", "desk:home"},
	} {
		if out, err := runCLI(t, args...); err == nil && !strings.Contains(args[1], "list") {
			t.Errorf("%v: no error\n%s", args, out)
		} else if err == nil {
			t.Errorf("%v: no error\n%s", args, out)
		}
	}
	// A project that is not in the cache but is a gid lists as empty, not as an error.
	if out := vrun(t, "views", "list", "--project", "9999"); strings.Contains(out, "9999") && strings.Contains(out, "missing") {
		t.Errorf("empty project listed: %s", out)
	}
}
