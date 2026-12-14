package cli

import (
	"context"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/spf13/cobra"

	"github.com/amasok/asagao/internal/asana"
	"github.com/amasok/asagao/internal/config"
	"github.com/amasok/asagao/internal/readmodel"
)

// multiFilterCLIEnv is a private data and config folder with tasks of two tags, a
// custom field of two items and three people (Issue #240):
//
//	m1 急ぎ          優先度=高  me
//	m2 急ぎ 確認待ち  優先度=中  u2 (田中)
//	m3 確認待ち       優先度=低  u3 (佐藤)
//	m4 (no tag)      (none)    me
func multiFilterCLIEnv(t *testing.T) {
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
	if err := st.SetMeGID(ctx, "me"); err != nil {
		t.Fatal(err)
	}
	if err := st.UpsertUsers(ctx, []asana.User{{GID: "me", Name: "Me"}, {GID: "u2", Name: "田中"}, {GID: "u3", Name: "佐藤"}}); err != nil {
		t.Fatal(err)
	}
	prio := asana.CustomField{GID: "cf", Name: "優先度", ResourceSubtype: "enum", EnumOptions: []asana.EnumOption{
		{GID: "hi", Name: "高"}, {GID: "mid", Name: "中"}, {GID: "lo", Name: "低"}}}
	if err := st.ReplaceProjectCustomFields(ctx, "p1", []asana.CustomFieldSetting{{CustomField: prio}}); err != nil {
		t.Fatal(err)
	}
	ref := func(gid, name string) *asana.Ref { return &asana.Ref{GID: gid, Name: name} }
	in := []asana.Membership{{Project: ref("p1", ""), Section: ref("s1", "")}}
	urgent, waiting := asana.Ref{GID: "g1", Name: "急ぎ"}, asana.Ref{GID: "g2", Name: "確認待ち"}
	value := func(o string) []asana.CustomField {
		f := asana.CustomField{GID: "cf", Name: "優先度", ResourceSubtype: "enum"}
		if o != "" {
			d := map[string]string{"hi": "高", "mid": "中", "lo": "低"}[o]
			f.EnumValue, f.DisplayValue = &asana.EnumOption{GID: o, Name: d}, &d
		}
		return []asana.CustomField{f}
	}
	if err := st.UpsertTasks(ctx, []asana.Task{
		{GID: "m1", Name: "急ぎの高", Assignee: ref("me", "Me"), Workspace: ref("w1", ""), Memberships: in, Tags: []asana.Ref{urgent}, CustomFields: value("hi")},
		{GID: "m2", Name: "両方の中", Assignee: ref("u2", "田中"), Workspace: ref("w1", ""), Memberships: in, Tags: []asana.Ref{urgent, waiting}, CustomFields: value("mid")},
		{GID: "m3", Name: "確認待ちの低", Assignee: ref("u3", "佐藤"), Workspace: ref("w1", ""), Memberships: in, Tags: []asana.Ref{waiting}, CustomFields: value("lo")},
		{GID: "m4", Name: "印なし", Assignee: ref("me", "Me"), Workspace: ref("w1", ""), Memberships: in, CustomFields: value("")},
	}); err != nil {
		t.Fatal(err)
	}
	_ = st.Close()
}

// listed runs task list (everyone's, offline) with args and says which of the tasks
// m1..m4 it shows, by name.
func listed(t *testing.T, args ...string) []string {
	t.Helper()
	all := append([]string{"task", "list", "--offline"}, args...)
	out, err := runCLI(t, all...)
	if err != nil {
		t.Fatalf("%v: %v\n%s", all, err, out)
	}
	var got []string
	for _, n := range []string{"急ぎの高", "両方の中", "確認待ちの低", "印なし"} {
		if strings.Contains(out, n) {
			got = append(got, n)
		}
	}
	return got
}

// --tag, --field and --assignee can be repeated: one kind's values are ORed, different
// kinds ANDed, and --tag-match all ANDs the tags (Issue #240).
func TestTaskListRepeatedFilters(t *testing.T) {
	multiFilterCLIEnv(t)
	for _, tc := range []struct {
		name string
		args []string
		want []string
	}{
		{"one tag as before", []string{"--assignee", "any", "--tag", "急ぎ"}, []string{"急ぎの高", "両方の中"}},
		{"tags: any of them", []string{"--assignee", "any", "--tag", "急ぎ", "--tag", "確認待ち"}, []string{"急ぎの高", "両方の中", "確認待ちの低"}},
		{"tags: all of them", []string{"--assignee", "any", "--tag", "急ぎ", "--tag", "確認待ち", "--tag-match", "all"}, []string{"両方の中"}},
		{"tag-match all with one tag", []string{"--assignee", "any", "--tag", "確認待ち", "--tag-match", "all"}, []string{"両方の中", "確認待ちの低"}},
		{"one field's values: any of them", []string{"--assignee", "any", "--field", "優先度=高", "--field", "優先度=低"}, []string{"急ぎの高", "確認待ちの低"}},
		{"a field and a tag: both", []string{"--assignee", "any", "--field", "優先度=高", "--field", "優先度=中", "--tag", "確認待ち"}, []string{"両方の中"}},
		{"assignees: any of them", []string{"--assignee", "me", "--assignee", "佐藤"}, []string{"急ぎの高", "確認待ちの低", "印なし"}},
		{"an empty assignee is dropped", []string{"--assignee", "", "--assignee", "田中"}, []string{"両方の中"}},
		{"only empty assignees: everyone", []string{"--assignee", "", "--assignee", ""}, []string{"急ぎの高", "両方の中", "確認待ちの低", "印なし"}},
		{"the default assignee: me", nil, []string{"急ぎの高", "印なし"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := listed(t, tc.args...); !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("got %v, want %v", got, tc.want)
			}
		})
	}
}

// The mistakes in a repeated flag are errors naming the flag.
func TestTaskListRepeatedFilterMistakes(t *testing.T) {
	multiFilterCLIEnv(t)
	many := []string{"task", "list", "--offline"}
	for i := 0; i < readmodel.MaxFilterValues+1; i++ {
		many = append(many, "--tag", "t"+strings.Repeat("x", i))
	}
	for _, tc := range []struct {
		args []string
		want []string
	}{
		{[]string{"task", "list", "--offline", "--tag", "急ぎ", "--tag", "desing"}, []string{"--tag", "desing"}},
		{[]string{"task", "list", "--offline", "--tag", "急ぎ", "--tag-match", "both"}, []string{"--tag-match"}},
		{[]string{"task", "list", "--offline", "--assignee", "any", "--assignee", "田中"}, []string{"--assignee"}},
		{[]string{"task", "list", "--offline", "--field", "優先度=高", "--field", "=中"}, []string{"--field"}},
		{many, []string{"--tag", "20"}},
	} {
		out, err := runCLI(t, tc.args...)
		if err == nil {
			t.Errorf("%v: should be refused\n%s", tc.args, out)
			continue
		}
		for _, w := range tc.want {
			if !strings.Contains(err.Error(), w) {
				t.Errorf("%v: error %q should mention %s", tc.args, err, w)
			}
		}
	}
}

// searches save writes one value in the single key and two or more in the list key,
// tag_match only with two tags or more and "all" (Issue #240).
func TestSearchesSaveRepeatedFilters(t *testing.T) {
	multiFilterCLIEnv(t)
	must := func(args ...string) string {
		t.Helper()
		out, err := runCLI(t, args...)
		if err != nil {
			t.Fatalf("%v: %v\n%s", args, err, out)
		}
		return out
	}
	must("searches", "save", "一つ", "--tag", "急ぎ", "--tag", "急ぎ", "--tag-match", "all", "--field", "優先度=高", "--assignee", "me")
	must("searches", "save", "二つ", "--tag", "急ぎ", "--tag", "確認待ち", "--tag-match", "all",
		"--field", "優先度=高", "--field", "優先度=中", "--assignee", "me", "--assignee", "", "--assignee", "田中")
	must("searches", "save", "既定の一致", "--tag", "急ぎ", "--tag", "確認待ち", "--tag-match", "any", "--assignee", "")
	got, err := config.SearchFile{}.LoadSearches()
	if err != nil {
		t.Fatal(err)
	}
	want := []readmodel.SavedSearch{
		{Name: "一つ", Tag: "急ぎ", Field: "優先度=高", Assignee: "me"},
		{Name: "二つ", Tags: []string{"急ぎ", "確認待ち"}, TagMatch: "all", Fields: []string{"優先度=高", "優先度=中"}, Assignees: []string{"me", "田中"}},
		{Name: "既定の一致", Tags: []string{"急ぎ", "確認待ち"}, Assignee: "any"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("saved:\n got  %+v\n want %+v", got, want)
	}
	b, err := os.ReadFile(config.SearchesFilePath())
	if err != nil || !strings.Contains(string(b), `tag = '急ぎ'`) || !strings.Contains(string(b), `tags = [`) {
		t.Fatalf("the file: %v\n%s", err, b)
	}
	if out := must("searches", "run", "二つ"); !strings.Contains(out, "両方の中") || strings.Contains(out, "急ぎの高") {
		t.Fatalf("run 二つ:\n%s", out)
	}
	if out := must("searches", "list"); !strings.Contains(out, "tag=急ぎ tag=確認待ち tag_match=all") {
		t.Fatalf("list:\n%s", out)
	}
	twentyOne := []string{"searches", "save", "21個"}
	for i := 0; i <= readmodel.MaxFilterValues; i++ {
		twentyOne = append(twentyOne, "--tag", "t"+strings.Repeat("x", i))
	}
	for _, tc := range []struct {
		args []string
		want string
	}{
		{[]string{"searches", "save", "悪い一致", "--tag", "急ぎ", "--tag-match", "both"}, "--tag-match:"},
		{append([]string{"searches", "save", "多すぎ"}, repeatFlag("--tag", "急ぎ", readmodel.MaxFilterInput+1)...), "--tag:"},
		{append([]string{"searches", "save", "空ばかり"}, repeatFlag("--assignee", "", readmodel.MaxFilterInput+1)...), "--assignee:"},
		{twentyOne, "--tag:"},
		{[]string{"searches", "save", "全員と田中", "--assignee", "any", "--assignee", "田中"}, "--assignee:"},
	} {
		if out, err := runCLI(t, tc.args...); err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%v: should be refused with %s: %v\n%s", tc.args[:3], tc.want, err, out)
		}
	}
}

func repeatFlag(flag, v string, n int) []string {
	var out []string
	for range n {
		out = append(out, flag, v)
	}
	return out
}

// How the repeated flags map onto the spec (the rest: TestListFlagsSpec).
func TestListFlagsSpecRepeated(t *testing.T) {
	open := false
	for _, tc := range []struct {
		name string
		args []string
		want readmodel.FilterSpec
	}{
		{"repeated", []string{"--tag", "A", "--tag", "B", "--tag-match", "all", "--field", "x=1", "--field", "y", "--assignee", "me", "--assignee", "田中"},
			readmodel.FilterSpec{Tags: []string{"A", "B"}, TagMatch: "all", Fields: []string{"x=1", "y"}, Assignees: []string{"me", "田中"}, DefaultAssignee: "me", DefaultCompleted: &open}},
		{"an empty assignee with another", []string{"--assignee", "", "--assignee", "田中"},
			readmodel.FilterSpec{Assignees: []string{"", "田中"}, DefaultAssignee: "me", DefaultCompleted: &open}},
		{"empty assignees only", []string{"--assignee", "", "--assignee", ""},
			readmodel.FilterSpec{Assignees: []string{"any"}, DefaultAssignee: "me", DefaultCompleted: &open}},
		{"a comma does not split", []string{"--tag", "a, b", "--field", "多=a, b"},
			readmodel.FilterSpec{Tags: []string{"a, b"}, Fields: []string{"多=a, b"}, DefaultAssignee: "me", DefaultCompleted: &open}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var f listFlags
			cmd := &cobra.Command{Use: "x"}
			f.register(cmd, "me")
			if err := cmd.ParseFlags(tc.args); err != nil {
				t.Fatal(err)
			}
			if got := f.spec(cmd, "me", &open); !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("got  %+v\nwant %+v", got, tc.want)
			}
		})
	}
}
