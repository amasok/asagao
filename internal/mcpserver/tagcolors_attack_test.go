package mcpserver

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/amasok/asagao/internal/asana"
	"github.com/amasok/asagao/internal/wire"
)

// The tag colors (Issue #268) are for the TUI only: no MCP tool's output, and no tool's
// schema, holds tag_colors / TagColors, though the tasks read have colored tags.
func TestTagColorsNotInMCP(t *testing.T) {
	st := seed(t)
	ctx := context.Background()
	if err := st.UpsertTags(ctx, []asana.Tag{{GID: "g1", Name: "急ぎ", Color: "dark-red", Workspace: &asana.Ref{GID: "w1"}}}); err != nil {
		t.Fatal(err)
	}
	if err := st.UpsertTasks(ctx, []asana.Task{{GID: "t1", Name: "ソファを買う", Workspace: &asana.Ref{GID: "w1"},
		Memberships: []asana.Membership{{Project: &asana.Ref{GID: "p1"}, Section: &asana.Ref{GID: "s1"}}},
		Tags:        []asana.Ref{{GID: "g1", Name: "急ぎ"}}}}); err != nil {
		t.Fatal(err)
	}
	cs := connect(t, &Server{app: wire.AgentUseCases(st)})
	for name, args := range map[string]map[string]any{
		"list_tasks":   {"project": "p1", "tag": "急ぎ"},
		"get_task":     {"gid": "t1"},
		"search_tasks": {"query": "ソファ"},
	} {
		res := call(t, cs, name, args, nil)
		if res.IsError {
			t.Fatalf("%s: %s", name, toolError(res))
		}
		b, _ := json.Marshal(res)
		s := strings.ToLower(string(b))
		if !strings.Contains(s, "急ぎ") {
			t.Fatalf("%s: the tag is not in the output: %s", name, b)
		}
		if strings.Contains(s, "tag_colors") || strings.Contains(s, "tagcolors") || strings.Contains(s, "dark-red") {
			t.Errorf("%s: tag colors in the output: %s", name, b)
		}
	}
	tools, err := cs.ListTools(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, tool := range tools.Tools {
		b, _ := json.Marshal(tool)
		if s := strings.ToLower(string(b)); strings.Contains(s, "tag_colors") || strings.Contains(s, "tagcolors") {
			t.Errorf("%s: tag colors in the schema", tool.Name)
		}
	}
}
