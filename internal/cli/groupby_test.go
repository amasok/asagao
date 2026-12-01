package cli

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/amasok/asagao/internal/asana"
	"github.com/amasok/asagao/internal/config"
)

// groupByCLIEnv makes a private store (offline: no token) whose project 新居 (p1) has the
// sections 家具 and 手続き (empty), a single-choice 作業ステータス (未着手 red, 進行中 blue,
// 完了 disabled, 保留 disabled), a read-only single-choice 承認 and a text field メモ. The
// tasks: t1 未着手 (Me, 家具), t2 進行中 (Partner, 家具), t3 完了 (Me, 家具), t4 nothing
// (unassigned, 家具).
func groupByCLIEnv(t *testing.T) {
	t.Helper()
	t.Setenv("XDG_DATA_HOME", t.TempDir())
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("ASANA_TOKEN", "")
	t.Setenv("ASANA_CLIENT_ID", "")
	for _, d := range []string{config.DataDir(), config.ConfigDir()} {
		if err := os.MkdirAll(d, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(config.FilePath(), []byte("[auth]\ntoken_store = \"file\"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	st := createStoreAt(t, filepath.Join(config.DataDir(), "store.db"))
	ctx := context.Background()
	if err := st.ReplaceSections(ctx, "p1", []asana.Section{{GID: "s1", Name: "家具"}, {GID: "s2", Name: "手続き"}}); err != nil {
		t.Fatal(err)
	}
	off := false
	status := asana.CustomField{GID: "cf", Name: "作業ステータス", ResourceSubtype: "enum", EnumOptions: []asana.EnumOption{
		{GID: "a", Name: "未着手", Color: "red"}, {GID: "b", Name: "進行中", Color: "blue"},
		{GID: "c", Name: "完了", Color: "green", Enabled: &off}, {GID: "d", Name: "保留", Enabled: &off},
	}}
	approval := asana.CustomField{GID: "ro", Name: "承認", ResourceSubtype: "enum", IsValueReadOnly: true,
		EnumOptions: []asana.EnumOption{{GID: "y", Name: "済"}}}
	memo := asana.CustomField{GID: "tx", Name: "メモ", ResourceSubtype: "text"}
	if err := st.ReplaceProjectCustomFields(ctx, "p1", []asana.CustomFieldSetting{{CustomField: status}, {CustomField: approval}, {CustomField: memo}}); err != nil {
		t.Fatal(err)
	}
	ref := func(gid string) *asana.Ref { return &asana.Ref{GID: gid} }
	in := []asana.Membership{{Project: ref("p1"), Section: ref("s1")}}
	value := func(o string) []asana.CustomField {
		f := asana.CustomField{GID: "cf", Name: "作業ステータス", ResourceSubtype: "enum"}
		if o != "" {
			f.EnumValue = &asana.EnumOption{GID: o}
		}
		return []asana.CustomField{f}
	}
	if err := st.UpsertTasks(ctx, []asana.Task{
		{GID: "t1", Name: "ソファを買う", Assignee: ref("me"), Workspace: ref("w1"), Memberships: in, CustomFields: value("a")},
		{GID: "t2", Name: "転居届を出す", Assignee: ref("u2"), Workspace: ref("w1"), Memberships: in, CustomFields: value("b")},
		{GID: "t3", Name: "電気の契約", Assignee: ref("me"), Workspace: ref("w1"), Memberships: in, CustomFields: value("c")},
		{GID: "t4", Name: "ガスの契約", Workspace: ref("w1"), Memberships: in, CustomFields: value("")},
	}); err != nil {
		t.Fatal(err)
	}
	_ = st.Close()
}

var groupHeading = regexp.MustCompile(`(?m)^■ (.+) \((\d+)\)$`)

// headings lists the group headings of task list --group-by's text output as "name n".
func headings(out string) []string {
	var hs []string
	for _, m := range groupHeading.FindAllStringSubmatch(out, -1) {
		hs = append(hs, m[1]+" "+m[2])
	}
	return hs
}

// task list --group-by groups a project's tasks as the TUI does: a field by its options in
// Asana's order (a disabled option only while tasks have it), 未設定 last; the assignee by
// name, 未割り当て last; sections in order, empty ones too.
func TestTaskListGroupByText(t *testing.T) {
	groupByCLIEnv(t)
	for _, tc := range []struct {
		by   string
		want []string
	}{
		{"作業ステータス", []string{"未着手 1", "進行中 1", "完了 1", "未設定 1"}},
		{"作業すてーたす", nil}, // not the name
		{"cf", []string{"未着手 1", "進行中 1", "完了 1", "未設定 1"}},
		{"assignee", []string{"Me 2", "Partner 1", "未割り当て 1"}},
		{"Assignee", []string{"Me 2", "Partner 1", "未割り当て 1"}},
		{"section", []string{"家具 4", "手続き 0"}},
	} {
		out, err := runCLI(t, "task", "list", "--project", "新居", "--all", "--offline", "--group-by", tc.by)
		if tc.want == nil {
			if err == nil {
				t.Errorf("%s: should be refused\n%s", tc.by, out)
			}
			continue
		}
		if err != nil {
			t.Fatalf("%s: %v\n%s", tc.by, err, out)
		}
		if got := headings(out); !slices.Equal(got, tc.want) {
			t.Errorf("%s: headings %v, want %v\n%s", tc.by, got, tc.want, out)
		}
		if !strings.Contains(out, "4 件") {
			t.Errorf("%s: the total should be printed\n%s", tc.by, out)
		}
	}
	// the tasks are under their group
	out, _ := runCLI(t, "task", "list", "--project", "新居", "--all", "--offline", "--group-by", "作業ステータス")
	if i, j := strings.Index(out, "■ 進行中"), strings.Index(out, "転居届を出す"); i < 0 || j < i || j > strings.Index(out, "■ 完了") {
		t.Errorf("転居届を出す should be under 進行中\n%s", out)
	}
	// an empty section says so
	out, _ = runCLI(t, "task", "list", "--project", "新居", "--all", "--offline", "--group-by", "section")
	if !strings.Contains(out, "■ 手続き (0)\n  （なし）") {
		t.Errorf("an empty section should say it has none\n%s", out)
	}
}

// --json returns the groups: name, color, value, count and tasks, in order.
func TestTaskListGroupByJSON(t *testing.T) {
	groupByCLIEnv(t)
	stdout, _, err := runCLISplit(t, "--json", "task", "list", "--project", "新居", "--all", "--offline", "--group-by", "作業ステータス")
	if err != nil {
		t.Fatalf("%v\n%s", err, stdout)
	}
	var groups []struct {
		Name  string `json:"name"`
		Color string `json:"color"`
		Value string `json:"value"`
		Count int    `json:"count"`
		Tasks []struct {
			GID string `json:"gid"`
		} `json:"tasks"`
	}
	if err := json.Unmarshal([]byte(stdout), &groups); err != nil {
		t.Fatalf("not a JSON array of groups: %v\n%s", err, stdout)
	}
	type g struct{ name, color, value, tasks string }
	var got []g
	for _, gr := range groups {
		var gids []string
		for _, t := range gr.Tasks {
			gids = append(gids, t.GID)
		}
		if gr.Count != len(gr.Tasks) {
			t.Errorf("%s: count %d, %d tasks", gr.Name, gr.Count, len(gr.Tasks))
		}
		got = append(got, g{gr.Name, gr.Color, gr.Value, strings.Join(gids, ",")})
	}
	want := []g{{"未着手", "red", "a", "t1"}, {"進行中", "blue", "b", "t2"}, {"完了", "green", "c", "t3"}, {"未設定", "", "", "t4"}}
	if !slices.Equal(got, want) {
		t.Fatalf("groups %+v, want %+v", got, want)
	}
	// An empty group is an empty array, not null.
	stdout, _, err = runCLISplit(t, "--json", "task", "list", "--project", "新居", "--all", "--offline", "--group-by", "section")
	if err != nil || !strings.Contains(stdout, `"name": "手続き"`) || !strings.Contains(stdout, `"tasks": []`) {
		t.Fatalf("empty section: %v\n%s", err, stdout)
	}
}

// Without --group-by, the output is as before: the tasks, not groups.
func TestTaskListWithoutGroupByUnchanged(t *testing.T) {
	groupByCLIEnv(t)
	stdout, _, err := runCLISplit(t, "--json", "task", "list", "--project", "新居", "--all", "--offline")
	if err != nil {
		t.Fatal(err)
	}
	var tasks []struct {
		GID  string `json:"gid"`
		Name string `json:"name"`
	}
	if err := json.Unmarshal([]byte(stdout), &tasks); err != nil || len(tasks) != 4 || tasks[0].GID == "" {
		t.Fatalf("tasks %+v (%v)\n%s", tasks, err, stdout)
	}
	out, err := runCLI(t, "task", "list", "--project", "新居", "--all", "--offline")
	if err != nil || strings.Contains(out, "■") || !strings.Contains(out, "4 件") {
		t.Fatalf("%v\n%s", err, out)
	}
}

// A field that cannot group, or no project, is refused with what can be used.
func TestTaskListGroupByRefused(t *testing.T) {
	groupByCLIEnv(t)
	for _, tc := range []struct {
		args    []string
		want    []string
		notWant []string
	}{
		{[]string{"--project", "新居", "--group-by", "承認"}, []string{"--group-by", "read-only", `"作業ステータス"`, `"section"`, `"assignee"`}, nil},
		{[]string{"--project", "新居", "--group-by", "メモ"}, []string{"--group-by", "single-choice", `"作業ステータス"`}, []string{`"承認"`}},
		{[]string{"--project", "新居", "--group-by", "存在しない"}, []string{"--group-by", "存在しない", `"作業ステータス"`}, nil},
		{[]string{"--project", "", "--group-by", "assignee"}, []string{"--group-by", "--project"}, nil},
		{[]string{"--group-by", "assignee"}, []string{"--group-by", "--project"}, nil},
	} {
		out, err := runCLI(t, append([]string{"task", "list", "--offline"}, tc.args...)...)
		if err == nil {
			t.Errorf("%v: should be refused\n%s", tc.args, out)
			continue
		}
		for _, w := range tc.want {
			if !strings.Contains(err.Error(), w) {
				t.Errorf("%v: error %q should mention %s", tc.args, err, w)
			}
		}
		for _, w := range tc.notWant {
			if strings.Contains(err.Error(), w) {
				t.Errorf("%v: error %q should not offer %s", tc.args, err, w)
			}
		}
	}
}

// --limit with --group-by says on stderr when the groups lack some tasks.
func TestTaskListGroupByLimitNote(t *testing.T) {
	groupByCLIEnv(t)
	stdout, stderr, err := runCLISplit(t, "task", "list", "--project", "新居", "--all", "--offline", "--group-by", "assignee", "--limit", "3")
	if err != nil || !strings.Contains(stderr, "--limit の 3 件") || !strings.Contains(stdout, "3 件") {
		t.Fatalf("%v\nstdout:\n%s\nstderr:\n%s", err, stdout, stderr)
	}
	_, stderr, err = runCLISplit(t, "task", "list", "--project", "新居", "--all", "--offline", "--group-by", "assignee", "--limit", "4")
	if err != nil || strings.Contains(stderr, "--limit") {
		t.Fatalf("nothing was cut: %v\n%s", err, stderr)
	}
}
