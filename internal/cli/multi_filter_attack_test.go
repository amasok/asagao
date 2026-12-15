package cli

import (
	"strings"
	"testing"

	"github.com/amasok/asagao/internal/config"
	"github.com/amasok/asagao/internal/readmodel"
)

func flagValues(flag string, vs ...string) []string {
	var out []string
	for _, v := range vs {
		out = append(out, flag, v)
	}
	return out
}

func distinctFlag(flag, prefix string, n int) []string {
	var vs []string
	for i := 0; i < n; i++ {
		vs = append(vs, prefix+strings.Repeat("x", i+1))
	}
	return flagValues(flag, vs...)
}

// Too many or too long values are refused by the size check, before the names are looked
// up (a tag that does not exist would be another error), and the error names the flag in
// the singular, in task list, task search and searches save alike.
func TestRepeatedFlagsSizeBeforeNamesAttack(t *testing.T) {
	multiFilterCLIEnv(t)
	long := strings.Repeat("a", readmodel.MaxFilterValueLen+1)
	threeByte := strings.Repeat("あ", 342) // 1026 bytes
	n := readmodel.MaxFilterInput + 1
	for _, tc := range []struct {
		name string
		args []string
		flag string
		not  string // the error must not be this (a name's error)
	}{
		{"101 unknown tags", flagValues("--tag", append([]string{}, strings.Split(strings.Repeat("nope,", n), ",")[:n]...)...), "--tag", "はありません"},
		{"101 empty tags", flagValues("--tag", make([]string, n)...), "--tag", ""},
		{"101 same tags", flagValues("--tag", strings.Split(strings.Repeat("急ぎ,", n), ",")[:n]...), "--tag", ""},
		{"101 empty fields", flagValues("--field", make([]string, n)...), "--field", ""},
		{"101 empty assignees", flagValues("--assignee", make([]string, n)...), "--assignee", ""},
		{"101 me", flagValues("--assignee", strings.Split(strings.Repeat("me,", n), ",")[:n]...), "--assignee", ""},
		{"a tag over 1KB", []string{"--tag", long}, "--tag", "はありません"},
		{"a tag of 1026 bytes", []string{"--tag", threeByte}, "--tag", "はありません"},
		{"a field over 1KB", []string{"--field", long}, "--field", ""},
		{"an assignee over 1KB", []string{"--assignee", long}, "--assignee", ""},
		{"21 distinct tags", distinctFlag("--tag", "t", 21), "--tag", ""},
		{"21 distinct assignees", distinctFlag("--assignee", "u", 21), "--assignee", ""},
		{"21 distinct fields", distinctFlag("--field", "f", 21), "--field", ""},
		{"a tag-match over 1KB", []string{"--tag-match", long}, "--tag-match", ""},
	} {
		for _, cmd := range [][]string{
			{"task", "list", "--offline"},
			{"task", "search", "x"},
			{"searches", "save", "s"},
		} {
			args := append(append([]string{}, cmd...), tc.args...)
			out, err := runCLI(t, args...)
			if err == nil {
				t.Errorf("%s %v: no error\n%.200s", tc.name, cmd, out)
				continue
			}
			msg := err.Error()
			// (searches save names the key after the merge, "tag:", when 20 are exceeded)
			if want := strings.TrimPrefix(tc.flag, "--"); !strings.Contains(msg, tc.flag) && !(cmd[0] == "searches" && strings.Contains(msg, want+":")) {
				t.Errorf("%s %v: %q does not name %s", tc.name, cmd, msg, tc.flag)
			}
			if tc.not != "" && strings.Contains(msg, tc.not) {
				t.Errorf("%s %v: the names were looked up first: %q", tc.name, cmd, msg)
			}
			if len(msg) > 4096 {
				t.Errorf("%s %v: the error is %d bytes long", tc.name, cmd, len(msg))
			}
		}
	}
	if ss, err := (config.SearchFile{}).LoadSearches(); err != nil || len(ss) != 0 {
		t.Errorf("a refused save wrote %v (%v)", ss, err)
	}
}

// The edges: 100 empties or repeats are fine (and merge), 20 distinct is fine, and what is
// left is the same as the single value.
func TestRepeatedFlagsEdgesAttack(t *testing.T) {
	multiFilterCLIEnv(t)
	all := []string{"急ぎの高", "両方の中", "確認待ちの低", "印なし"}
	for _, tc := range []struct {
		name string
		args []string
		want []string
	}{
		{"100 empty tags", []string{"--assignee", "any", "--tag", ""}, all},
		{"100 same tags", append([]string{"--assignee", "any"}, flagValues("--tag", strings.Split(strings.Repeat("急ぎ,", 100), ",")[:100]...)...), []string{"急ぎの高", "両方の中"}},
		{"100 empty assignees: everyone", flagValues("--assignee", make([]string, 100)...), all},
		{"100 empties and one person", append(flagValues("--assignee", make([]string, 99)...), "--assignee", "田中"), []string{"両方の中"}},
		{"a tag-match with no tag", []string{"--assignee", "any", "--tag-match", "all"}, all},
		{"a field by gid and by name are two fields", []string{"--assignee", "any", "--field", "cf=高", "--field", "優先度=中"}, nil},
		{"an empty tag is no condition", []string{"--assignee", "any", "--tag", "", "--tag", ""}, all},
	} {
		if got := listed(t, tc.args...); strings.Join(got, ",") != strings.Join(tc.want, ",") {
			t.Errorf("%s: got %v, want %v", tc.name, got, tc.want)
		}
	}
}

// The local-only tasks and GitHub's items have no tag and no assignee: --where local with
// a repeated flag lists none, as one value did; --assignee "" repeated still lists all.
func TestRepeatedFlagsWhereLocalAttack(t *testing.T) {
	multiFilterCLIEnv(t)
	for _, args := range [][]string{
		{"--where", "local", "--tag", "急ぎ", "--tag", "確認待ち"},
		{"--where", "local", "--assignee", "me", "--assignee", "田中"},
		{"--where", "local", "--assignee", "", "--assignee", "田中"},
	} {
		out, err := runCLI(t, append([]string{"task", "list", "--offline"}, args...)...)
		if err != nil {
			t.Errorf("%v: %v", args, err)
			continue
		}
		for _, n := range []string{"急ぎの高", "両方の中", "確認待ちの低", "印なし"} {
			if strings.Contains(out, n) {
				t.Errorf("%v: an Asana task in --where local: %s", args, n)
			}
		}
	}
	if _, err := runCLI(t, "task", "list", "--offline", "--where", "local", "--assignee", "any", "--assignee", ""); err != nil {
		t.Errorf("any and empty: %v", err)
	}
}

// searches save of values that are written once in effect: the single keys, whatever the
// order and the repeats, and tag_match only with two tags.
func TestSearchesSaveNormalizedAttack(t *testing.T) {
	multiFilterCLIEnv(t)
	save := func(name string, args ...string) {
		t.Helper()
		if out, err := runCLI(t, append([]string{"searches", "save", name}, args...)...); err != nil {
			t.Fatalf("%s: %v\n%s", name, err, out)
		}
	}
	save("同じ", "--tag", "急ぎ", "--tag", "", "--tag", "急ぎ", "--tag-match", "all", "--assignee", "me", "--assignee", "me")
	save("全員", "--assignee", "", "--assignee", "")
	save("全員と田中", "--assignee", "", "--assignee", "田中", "--assignee", "田中")
	save("項目の大小", "--field", "優先度=高", "--field", "優先度=高")
	save("全部any", "--tag", "急ぎ", "--tag", "確認待ち", "--tag-match", "any")
	got, err := config.SearchFile{}.LoadSearches()
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]readmodel.SavedSearch{
		"同じ":    {Name: "同じ", Tag: "急ぎ", Assignee: "me"},
		"全員":    {Name: "全員", Assignee: "any"},
		"全員と田中": {Name: "全員と田中", Assignee: "田中"},
		"項目の大小": {Name: "項目の大小", Field: "優先度=高"},
		"全部any": {Name: "全部any", Tags: []string{"急ぎ", "確認待ち"}},
	}
	for _, g := range got {
		w, ok := want[g.Name]
		if !ok {
			t.Errorf("unexpected %+v", g)
			continue
		}
		if strings.Join(g.AllTags(), "|") != strings.Join(w.AllTags(), "|") || g.Tag != w.Tag || g.Assignee != w.Assignee ||
			g.Field != w.Field || g.TagMatch != w.TagMatch || len(g.Tags) != len(w.Tags) || len(g.Assignees) != 0 || len(g.Fields) != 0 {
			t.Errorf("%s: got %+v, want %+v", g.Name, g, w)
		}
	}
	if len(got) != len(want) {
		t.Errorf("saved %d: %+v", len(got), got)
	}
}
