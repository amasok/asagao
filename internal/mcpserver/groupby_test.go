package mcpserver

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/amasok/asagao/internal/asana"
	"github.com/amasok/asagao/internal/store"
	"github.com/amasok/asagao/internal/wire"
)

// seedGroupBy gives seed's project p1 a single-choice 作業ステータス (未着手 red, 進行中
// blue, 完了 disabled), a read-only single-choice 承認 and a text field メモ. t1 is 未着手,
// t2 完了 (a disabled option), t3 has no value and no assignee.
func seedGroupBy(t *testing.T) *store.Store {
	t.Helper()
	st := seed(t)
	ctx := context.Background()
	off := false
	status := asana.CustomField{GID: "cf", Name: "作業ステータス", ResourceSubtype: "enum", EnumOptions: []asana.EnumOption{
		{GID: "a", Name: "未着手", Color: "red"}, {GID: "b", Name: "進行中", Color: "blue"},
		{GID: "c", Name: "完了", Color: "green", Enabled: &off},
	}}
	approval := asana.CustomField{GID: "ro", Name: "承認", ResourceSubtype: "enum", IsValueReadOnly: true,
		EnumOptions: []asana.EnumOption{{GID: "y", Name: "済"}}}
	memo := asana.CustomField{GID: "tx", Name: "メモ", ResourceSubtype: "text"}
	if err := st.ReplaceProjectCustomFields(ctx, "p1", []asana.CustomFieldSetting{{CustomField: status}, {CustomField: approval}, {CustomField: memo}}); err != nil {
		t.Fatal(err)
	}
	ref := func(gid string) *asana.Ref { return &asana.Ref{GID: gid, Name: map[string]string{"me": "Me"}[gid]} }
	in := func(sec string) []asana.Membership {
		return []asana.Membership{{Project: ref("p1"), Section: ref(sec)}}
	}
	value := func(o string) []asana.CustomField {
		f := asana.CustomField{GID: "cf", Name: "作業ステータス", ResourceSubtype: "enum"}
		if o != "" {
			f.EnumValue = &asana.EnumOption{GID: o}
		}
		return []asana.CustomField{f}
	}
	if err := st.UpsertTasks(ctx, []asana.Task{
		{GID: "t1", Name: "ソファを買う", DueOn: "2026-11-20", Assignee: ref("me"), Workspace: ref("w1"), Memberships: in("s1"), CustomFields: value("a")},
		{GID: "t2", Name: "転居届を出す", DueOn: "2026-11-10", Assignee: ref("me"), Workspace: ref("w1"), Memberships: in("s2"), CustomFields: value("c")},
		{GID: "t3", Name: "電気の契約", Workspace: ref("w1"), Memberships: in("s2"), CustomFields: value("")},
	}); err != nil {
		t.Fatal(err)
	}
	return st
}

type groupsOut struct {
	Tasks  []store.TaskSummary `json:"tasks"`
	Count  int                 `json:"count"`
	Groups []struct {
		Name  string              `json:"name"`
		Color string              `json:"color"`
		Value string              `json:"value"`
		Count int                 `json:"count"`
		Tasks []store.TaskSummary `json:"tasks"`
	} `json:"groups"`
}

// summary is each group as "name(color)=task gids".
func (o groupsOut) summary() []string {
	var out []string
	for _, g := range o.Groups {
		var gids []string
		for _, t := range g.Tasks {
			gids = append(gids, t.GID)
		}
		slices.Sort(gids)
		if len(gids) != g.Count {
			gids = append(gids, "count mismatch")
		}
		s := g.Name
		if g.Color != "" {
			s += "(" + g.Color + ")"
		}
		out = append(out, s+"="+strings.Join(gids, ","))
	}
	return out
}

// list_tasks with group_by returns the project's tasks in groups, as the TUI groups them.
func TestListTasksGroupBy(t *testing.T) {
	cs := connect(t, &Server{app: wire.AgentUseCases(seedGroupBy(t))})
	for _, tc := range []struct {
		by   string
		want []string
	}{
		{"作業ステータス", []string{"未着手(red)=t1", "進行中(blue)=", "完了(green)=t2", "未設定=t3"}},
		{"cf", []string{"未着手(red)=t1", "進行中(blue)=", "完了(green)=t2", "未設定=t3"}},
		{"assignee", []string{"Me=t1,t2", "未割り当て=t3"}},
		{"section", []string{"家具=t1", "手続き=t2,t3"}},
	} {
		var out groupsOut
		res := call(t, cs, "list_tasks", map[string]any{"project": "新居", "completion": "all", "group_by": tc.by}, &out)
		if msg := toolError(res); msg != "" {
			t.Fatalf("%s: %s", tc.by, msg)
		}
		if got := out.summary(); !slices.Equal(got, tc.want) {
			t.Errorf("%s: groups %v, want %v", tc.by, got, tc.want)
		}
		if out.Count != 3 || out.Tasks != nil {
			t.Errorf("%s: count %d, tasks %v (the tasks are in groups)", tc.by, out.Count, names(out.Tasks))
		}
	}
}

// Without group_by, list_tasks answers as before (tasks, no groups).
func TestListTasksWithoutGroupByUnchanged(t *testing.T) {
	cs := connectEn(t, &Server{app: wire.AgentUseCases(seedGroupBy(t))})
	res, err := cs.CallTool(context.Background(), &mcp.CallToolParams{Name: "list_tasks", Arguments: map[string]any{"project": "新居"}})
	if err != nil || res.IsError {
		t.Fatalf("%v %v", err, toolError(res))
	}
	b, _ := json.Marshal(res.StructuredContent)
	if strings.Contains(string(b), `"groups"`) || !strings.Contains(string(b), `"tasks":[`) {
		t.Fatalf("output changed: %s", b)
	}
}

// group_by without a project, or with a field that cannot group, is an error that says
// what can be used.
func TestListTasksGroupByRefused(t *testing.T) {
	cs := connectEn(t, &Server{app: wire.AgentUseCases(seedGroupBy(t))})
	for _, tc := range []struct {
		args    map[string]any
		want    []string
		notWant []string
	}{
		{map[string]any{"group_by": "assignee"}, []string{"group_by", "project"}, nil},
		{map[string]any{"project": "新居", "group_by": "承認"}, []string{"group_by", "read-only", `"作業ステータス"`, `"section"`, `"assignee"`}, nil},
		{map[string]any{"project": "新居", "group_by": "メモ"}, []string{"single-choice", `"作業ステータス"`}, []string{`"承認"`}},
		{map[string]any{"project": "新居", "group_by": "存在しない"}, []string{"存在しない", `"作業ステータス"`}, nil},
	} {
		res := call(t, cs, "list_tasks", tc.args, nil)
		msg := toolError(res)
		if msg == "" {
			t.Errorf("%v: should be refused", tc.args)
			continue
		}
		for _, w := range tc.want {
			if !strings.Contains(msg, w) {
				t.Errorf("%v: error %q should mention %s", tc.args, msg, w)
			}
		}
		for _, w := range tc.notWant {
			if strings.Contains(msg, w) {
				t.Errorf("%v: error %q should not offer %s", tc.args, msg, w)
			}
		}
	}
}

// When the limit cuts the tasks, the note says the groups are partial; without a limit,
// group_by groups more than the default 100.
func TestListTasksGroupByLimit(t *testing.T) {
	cs := connectEn(t, &Server{app: wire.AgentUseCases(seedGroupBy(t))})
	var out groupsOut
	res := call(t, cs, "list_tasks", map[string]any{"project": "新居", "completion": "all", "group_by": "section", "limit": 2}, &out)
	if msg := toolError(res); msg != "" {
		t.Fatal(msg)
	}
	var note struct {
		Note string `json:"note"`
	}
	b, _ := json.Marshal(res.StructuredContent)
	_ = json.Unmarshal(b, &note)
	total := 0
	for _, g := range out.Groups {
		total += g.Count
	}
	if out.Count != 2 || total != 2 || !strings.Contains(note.Note, "partial") {
		t.Fatalf("count %d, grouped %d, note %q", out.Count, total, note.Note)
	}
	// exactly the limit: nothing was cut
	res = call(t, cs, "list_tasks", map[string]any{"project": "新居", "completion": "all", "group_by": "section", "limit": 3}, &out)
	b, _ = json.Marshal(res.StructuredContent)
	note.Note = ""
	_ = json.Unmarshal(b, &note)
	if out.Count != 3 || strings.Contains(note.Note, "partial") {
		t.Fatalf("count %d, note %q", out.Count, note.Note)
	}
}

func TestListTasksGroupByBeyondDefaultLimit(t *testing.T) {
	st := seedGroupBy(t)
	var many []asana.Task
	for i := range 120 {
		many = append(many, asana.Task{GID: fmt.Sprintf("m%03d", i), Name: "x", Workspace: &asana.Ref{GID: "w1"},
			Memberships: []asana.Membership{{Project: &asana.Ref{GID: "p1"}, Section: &asana.Ref{GID: "s2"}}}})
	}
	if err := st.UpsertTasks(context.Background(), many); err != nil {
		t.Fatal(err)
	}
	cs := connectEn(t, &Server{app: wire.AgentUseCases(st)})
	var out groupsOut
	res := call(t, cs, "list_tasks", map[string]any{"project": "新居", "completion": "all", "group_by": "section"}, &out)
	if msg := toolError(res); msg != "" || out.Count != 123 {
		t.Fatalf("%s: count %d, want all 123", msg, out.Count)
	}
}
