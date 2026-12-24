package mcpserver

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/amasok/asagao/internal/asana"
	"github.com/amasok/asagao/internal/wire"
)

func rawControl(s string) bool {
	for _, r := range s {
		if r == 0x1b || r == 0x07 || r == 0 || r == '\r' || (r < 0x20 && r != '\n' && r != '\t') {
			return true
		}
	}
	return false
}

// Control characters in field, option, assignee and section names never reach the output
// or the error (as JSON the escapes are \u001b, never a raw byte).
func TestListTasksGroupByControlChars(t *testing.T) {
	st := seedGroupBy(t)
	ctx := context.Background()
	evil := "\x1b]0;pwn\x07\x1b[31m"
	ref := func(gid string) *asana.Ref { return &asana.Ref{GID: gid} }
	if err := st.ReplaceSections(ctx, "p1", []asana.Section{{GID: "s1", Name: "家具" + evil}, {GID: "s2", Name: "手続き"}}); err != nil {
		t.Fatal(err)
	}
	f := asana.CustomField{GID: "cf", Name: "作業" + evil, ResourceSubtype: "enum", EnumOptions: []asana.EnumOption{{GID: "a", Name: "未着手" + evil}}}
	ro := asana.CustomField{GID: "ro", Name: "承認" + evil, ResourceSubtype: "enum", IsValueReadOnly: true, EnumOptions: []asana.EnumOption{{GID: "y", Name: "済"}}}
	if err := st.ReplaceProjectCustomFields(ctx, "p1", []asana.CustomFieldSetting{{CustomField: f}, {CustomField: ro}}); err != nil {
		t.Fatal(err)
	}
	if err := st.UpsertUsers(ctx, []asana.User{{GID: "u2", Name: "Partner" + evil}}); err != nil {
		t.Fatal(err)
	}
	if err := st.UpsertTasks(ctx, []asana.Task{{GID: "t9", Name: "謎", Workspace: ref("w1"), Assignee: ref("u2"),
		Memberships:  []asana.Membership{{Project: ref("p1"), Section: ref("s1")}},
		CustomFields: []asana.CustomField{{GID: "cf", Name: "作業", ResourceSubtype: "enum", EnumValue: &asana.EnumOption{GID: "zz", Name: "不明" + evil}}}}}); err != nil {
		t.Fatal(err)
	}
	cs := connect(t, &Server{app: wire.AgentUseCases(st)})
	for _, by := range []string{"section", "assignee", "cf", "承認", "ない\x1b[2J"} {
		res, err := cs.CallTool(ctx, &mcp.CallToolParams{Name: "list_tasks", Arguments: map[string]any{"project": "新居", "completion": "all", "group_by": by}})
		if err != nil {
			if rawControl(err.Error()) {
				t.Errorf("%q: raw control in error %q", by, err)
			}
			continue
		}
		b, _ := json.Marshal(res)
		if rawControl(string(b)) || rawControl(toolError(res)) {
			t.Errorf("%q: raw control in %q", by, b)
		}
		for _, c := range res.Content {
			if tc, ok := c.(*mcp.TextContent); ok && rawControl(tc.Text) {
				t.Errorf("%q: raw control in text %q", by, tc.Text)
			}
		}
	}
}

// With group_by, tasks is null in the structured output yet the server's output schema
// accepts it (the call is not an error) and each group's tasks is an array; with an empty
// result, groups does not make the call fail.
func TestListTasksGroupByNullTasksAccepted(t *testing.T) {
	cs := connect(t, &Server{app: wire.AgentUseCases(seedGroupBy(t))})
	for _, args := range []map[string]any{
		{"project": "新居", "completion": "all", "group_by": "section"},
		{"project": "新居", "completion": "completed", "group_by": "assignee"}, // none completed
		{"project": "新居", "completion": "all", "group_by": "作業ステータス", "limit": 1},
	} {
		res, err := cs.CallTool(context.Background(), &mcp.CallToolParams{Name: "list_tasks", Arguments: args})
		if err != nil || res.IsError {
			t.Fatalf("%v: %v %s", args, err, toolError(res))
		}
		b, _ := json.Marshal(res.StructuredContent)
		var out struct {
			Count  int
			Tasks  json.RawMessage
			Groups []struct {
				Count int
				Tasks json.RawMessage
			}
		}
		if err := json.Unmarshal(b, &out); err != nil {
			t.Fatal(err)
		}
		n := 0
		for _, g := range out.Groups {
			if string(g.Tasks) == "null" || g.Tasks == nil {
				t.Errorf("%v: group tasks null: %s", args, b)
			}
			n += g.Count
		}
		if n != out.Count {
			t.Errorf("%v: count %d, groups hold %d: %s", args, out.Count, n, b)
		}
		if args["limit"] == 1 && out.Count != 1 {
			t.Errorf("limit 1: count %d", out.Count)
		}
	}
}

// Blank / odd group_by values: whitespace is refused with the choices; the keyword wins
// over a field of the same name; group_by "" is the old shape.
func TestListTasksGroupByOddValues(t *testing.T) {
	st := seedGroupBy(t)
	ctx := context.Background()
	f := asana.CustomField{GID: "sx", Name: "Assignee", ResourceSubtype: "enum", EnumOptions: []asana.EnumOption{{GID: "x", Name: "高"}}}
	if err := st.ReplaceProjectCustomFields(ctx, "p1", []asana.CustomFieldSetting{{CustomField: f}}); err != nil {
		t.Fatal(err)
	}
	cs := connect(t, &Server{app: wire.AgentUseCases(st)})
	for _, blank := range []string{" ", "\t\n"} {
		res := call(t, cs, "list_tasks", map[string]any{"project": "新居", "group_by": blank}, nil)
		if msg := toolError(res); msg == "" || !strings.Contains(msg, `"section"`) {
			t.Errorf("blank %q: %q", blank, msg)
		}
	}
	var out groupsOut
	res := call(t, cs, "list_tasks", map[string]any{"project": "新居", "completion": "all", "group_by": " ASSIGNEE "}, &out)
	if toolError(res) != "" || len(out.Groups) == 0 || out.Groups[0].Name != "Me" {
		t.Errorf("keyword should win: %s %+v", toolError(res), out.summary())
	}
	var plain groupsOut
	call(t, cs, "list_tasks", map[string]any{"project": "新居", "completion": "all", "group_by": ""}, &plain)
	if len(plain.Groups) != 0 || len(plain.Tasks) != 3 {
		t.Errorf("empty group_by should be the old shape: %+v", plain)
	}
}

// The grouping the TUI remembers is not used as a default.
func TestListTasksGroupByIgnoresStoredTUIGrouping(t *testing.T) {
	st := seedGroupBy(t)
	if err := st.SetSyncState(context.Background(), "ui:group_by:p1", "assignee"); err != nil {
		t.Fatal(err)
	}
	cs := connect(t, &Server{app: wire.AgentUseCases(st)})
	var out groupsOut
	call(t, cs, "list_tasks", map[string]any{"project": "新居", "completion": "all"}, &out)
	if len(out.Groups) != 0 || len(out.Tasks) != 3 {
		t.Errorf("remembered grouping leaked: %+v", out)
	}
}
