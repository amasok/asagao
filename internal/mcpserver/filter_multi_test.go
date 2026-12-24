package mcpserver

import (
	"context"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/google/jsonschema-go/jsonschema"

	"github.com/amasok/asagao/internal/asana"
	"github.com/amasok/asagao/internal/readmodel"
	"github.com/amasok/asagao/internal/wire"
)

// multiFilterServer is seed's store with tasks of two tags, a custom field and three
// people (Issue #240):
//
//	m1 急ぎ          優先度=高  me
//	m2 急ぎ 確認待ち  優先度=中  u2 (田中)
//	m3 確認待ち       優先度=低  u3 (佐藤)
func multiFilterServer(t *testing.T) *Server {
	t.Helper()
	st := seed(t)
	ctx := context.Background()
	if err := st.UpsertUsers(ctx, []asana.User{{GID: "u2", Name: "田中"}, {GID: "u3", Name: "佐藤"}}); err != nil {
		t.Fatal(err)
	}
	prio := asana.CustomField{GID: "cf", Name: "優先度", ResourceSubtype: "enum", EnumOptions: []asana.EnumOption{
		{GID: "hi", Name: "高"}, {GID: "mid", Name: "中"}, {GID: "lo", Name: "低"}}}
	if err := st.ReplaceProjectCustomFields(ctx, "p1", []asana.CustomFieldSetting{{CustomField: prio}}); err != nil {
		t.Fatal(err)
	}
	ref := func(gid string) *asana.Ref { return &asana.Ref{GID: gid} }
	in := []asana.Membership{{Project: ref("p1"), Section: ref("s1")}}
	urgent, waiting := asana.Ref{GID: "g1", Name: "急ぎ"}, asana.Ref{GID: "g2", Name: "確認待ち"}
	names := map[string]string{"hi": "高", "mid": "中", "lo": "低"}
	value := func(o string) []asana.CustomField {
		d := names[o]
		return []asana.CustomField{{GID: "cf", Name: "優先度", ResourceSubtype: "enum", EnumValue: &asana.EnumOption{GID: o, Name: d}, DisplayValue: &d}}
	}
	if err := st.UpsertTasks(ctx, []asana.Task{
		{GID: "m1", Name: "急ぎの高", Assignee: ref("me"), Workspace: ref("w1"), Memberships: in, Tags: []asana.Ref{urgent}, CustomFields: value("hi")},
		{GID: "m2", Name: "両方の中", Assignee: ref("u2"), Workspace: ref("w1"), Memberships: in, Tags: []asana.Ref{urgent, waiting}, CustomFields: value("mid")},
		{GID: "m3", Name: "確認待ちの低", Assignee: ref("u3"), Workspace: ref("w1"), Memberships: in, Tags: []asana.Ref{waiting}, CustomFields: value("lo")},
	}); err != nil {
		t.Fatal(err)
	}
	return &Server{app: wire.AgentUseCases(st), Now: func() time.Time { return testNow }}
}

// The list arguments of list_tasks and search_tasks, alone and with the single ones.
func TestFilterListArguments(t *testing.T) {
	cs := connectEn(t, multiFilterServer(t))
	all := []string{"m1", "m2", "m3"}
	for _, tc := range []struct {
		name string
		args map[string]any
		want []string // of m1..m3
	}{
		{"tags: any", map[string]any{"assignee": "any", "tags": []string{"急ぎ", "確認待ち"}}, all},
		{"tags: all", map[string]any{"assignee": "any", "tags": []string{"急ぎ", "確認待ち"}, "tag_match": "all"}, []string{"m2"}},
		{"tag and tags together", map[string]any{"assignee": "any", "tag": "急ぎ", "tags": []string{"確認待ち"}, "tag_match": "all"}, []string{"m2"}},
		{"fields: one field's values any", map[string]any{"assignee": "any", "fields": []string{"優先度=高", "優先度=低"}}, []string{"m1", "m3"}},
		{"field and fields together", map[string]any{"assignee": "any", "field": "優先度=中", "fields": []string{"優先度=低"}}, []string{"m2", "m3"}},
		{"assignees: any of them", map[string]any{"assignees": []string{"me", "佐藤"}}, []string{"m1", "m3"}},
		{"assignee and assignees together", map[string]any{"assignee": "田中", "assignees": []string{"u3"}}, []string{"m2", "m3"}},
		{"assignees of empties: the default (me)", map[string]any{"assignees": []string{""}}, []string{"m1"}},
		{"assignees cancel list_tasks' default", map[string]any{"assignees": []string{"田中"}}, []string{"m2"}},
		{"different kinds: AND", map[string]any{"assignees": []string{"me", "田中"}, "tags": []string{"確認待ち"}}, []string{"m2"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var out TasksOutput
			if res := call(t, cs, "list_tasks", tc.args, &out); res.IsError {
				t.Fatalf("list_tasks: %s", toolError(res))
			}
			if got := mOnly(gids(out.Tasks)); !slices.Equal(got, tc.want) {
				t.Errorf("list_tasks: got %v, want %v", got, tc.want)
			}
		})
	}
	// search_tasks takes them too (its default assignee is everyone)
	var out TasksOutput
	if res := call(t, cs, "search_tasks", map[string]any{"query": "の", "tags": []string{"急ぎ", "確認待ち"}, "tag_match": "all"}, &out); res.IsError {
		t.Fatalf("search_tasks: %s", toolError(res))
	}
	if got := mOnly(gids(out.Tasks)); !slices.Equal(got, []string{"m2"}) {
		t.Errorf("search_tasks: got %v", got)
	}
}

func mOnly(gs []string) []string {
	var out []string
	for _, g := range gs {
		if strings.HasPrefix(g, "m") {
			out = append(out, g)
		}
	}
	slices.Sort(out)
	return out
}

// The lists' mistakes and sizes are errors naming the single key; too many values are
// refused before the cache is read.
func TestFilterListArgumentMistakes(t *testing.T) {
	cs := connectEn(t, multiFilterServer(t))
	many := func(n int, v func(int) string) []string {
		out := make([]string, n)
		for i := range out {
			out[i] = v(i)
		}
		return out
	}
	for _, tc := range []struct {
		name string
		args map[string]any
		want []string
	}{
		{"a second tag unknown", map[string]any{"tags": []string{"急ぎ", "desing"}}, []string{"tag", "desing"}},
		{"a bad tag_match", map[string]any{"tags": []string{"急ぎ"}, "tag_match": "both"}, []string{"tag_match"}},
		{"any with another", map[string]any{"assignee": "any", "assignees": []string{"田中"}}, []string{"assignee"}},
		{"a field without a name", map[string]any{"fields": []string{"優先度=高", "=中"}}, []string{"field"}},
		{"21 tags", map[string]any{"tags": many(readmodel.MaxFilterValues+1, func(i int) string { return "t" + strings.Repeat("x", i) })}, []string{"tag", "20"}},
		{"101 repeated tags", map[string]any{"tags": many(readmodel.MaxFilterInput+1, func(int) string { return "急ぎ" })}, []string{"tag"}},
		{"101 tags before an unknown project", map[string]any{"project": "ないプロジェクト", "tags": many(readmodel.MaxFilterInput+1, func(int) string { return "急ぎ" })}, []string{"tag"}},
		{"101 empty assignees", map[string]any{"assignees": many(readmodel.MaxFilterInput+1, func(int) string { return "" })}, []string{"assignee"}},
		{"a value over 1KB", map[string]any{"fields": []string{"優先度=" + strings.Repeat("a", readmodel.MaxFilterValueLen)}}, []string{"field"}},
	} {
		for _, tool := range []string{"list_tasks", "search_tasks"} {
			args := map[string]any{}
			if tool == "search_tasks" {
				args["query"] = "の"
			}
			for k, v := range tc.args {
				args[k] = v
			}
			msg := toolError(call(t, cs, tool, args, nil))
			if msg == "" {
				t.Errorf("%s %s: no error", tool, tc.name)
				continue
			}
			for _, w := range tc.want {
				if !strings.Contains(msg, w) {
					t.Errorf("%s %s: %q lacks %q", tool, tc.name, msg, w)
				}
			}
		}
	}
}

// The tools' schemas have the list arguments (an agent learns of them from tools/list).
func TestFilterListArgumentsInSchema(t *testing.T) {
	for _, s := range []*jsonschema.Schema{inputSchemaWith[ListTasksInput](nil), inputSchemaWith[SearchInput](nil)} {
		for _, k := range []string{"tags", "tag_match", "fields", "assignees"} {
			p, ok := s.Properties[k]
			if !ok || p.Description == "" {
				t.Errorf("no %s in the schema", k)
			}
		}
	}
}
