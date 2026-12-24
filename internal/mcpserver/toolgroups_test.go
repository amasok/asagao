package mcpserver

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/privfile"
	"github.com/amasok/asagao/internal/wire"
)

// Issue #314 (design.md 1.2): every tool New may register is in a group, and the table
// is well formed.
func TestToolGroupsCoverEveryTool(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "out")
	if err := os.Mkdir(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	out, err := privfile.OpenDir(dir, nil)
	if err != nil {
		t.Fatal(err)
	}
	all, err := ParseToolSet([]string{"all"})
	if err != nil {
		t.Fatal(err)
	}
	registered := map[string]bool{}
	for _, s := range []*Server{{Tools: all}, {ReadOnly: true, Tools: all}, {OutDir: out, Tools: all}} {
		s.app = wire.AgentUseCases(seed(t))
		s.ContextDir = t.TempDir()
		s.New(context.Background())
		for _, n := range s.registered {
			registered[n] = true
		}
	}
	for n := range registered {
		if toolGroups[n] == "" {
			t.Errorf("%s is registered but has no group: write its spec in toolSpecs (toolspec.go)", n)
		}
	}
	for n := range toolGroups {
		if !registered[n] {
			t.Errorf("%s is in toolGroups but never registered", n)
		}
	}
}

func TestToolGroupsTable(t *testing.T) {
	core := 0
	for tool, g := range toolGroups {
		if !slices.Contains(groupOrder, g) {
			t.Errorf("%s: group %q is not in groupOrder", tool, g)
		}
		if g == "core" {
			core++
		}
	}
	// the default list grows only when a change decides it (design.md 1.2)
	if core != 27 {
		t.Errorf("core has %d tools, want 27", core)
	}
	for _, g := range groupOrder {
		if toolGroups[g] != "" || isRetired(g) {
			t.Errorf("group %q is also a tool's name", g)
		}
	}
	if slices.Contains(groupOrder, allTools) || toolGroups[allTools] != "" {
		t.Errorf("%q is a group or a tool", allTools)
	}
	for n := range retiredTools {
		if toolGroups[n] != "" {
			t.Errorf("retired %s is still in toolGroups", n)
		}
	}
}

// ParseToolSet (design.md 2.1, 2.2): groups, tools and all, repeated or joined by ",",
// spaces around dropped; an empty, unknown or removed name is an error.
func TestParseToolSet(t *testing.T) {
	for _, tc := range []struct {
		values      []string
		lists, hide []string
		core        bool
	}{
		{[]string{"core"}, []string{"list_tasks", "write_batch", "get_project"}, []string{"save_view", "list_time_entries", "set_parent"}, true},
		{[]string{"core,time"}, []string{"list_tasks", "list_time_entries", "add_time_entry"}, []string{"save_view"}, true},
		{[]string{" core ", " view"}, []string{"save_view", "list_my_sections"}, []string{"list_tags"}, true},
		{[]string{"time", "save_view"}, []string{"add_time_entry", "save_view"}, []string{"list_tasks", "list_views"}, false},
		{[]string{"all"}, slices.Collect(func(yield func(string) bool) {
			for n := range toolGroups {
				if !yield(n) {
					return
				}
			}
		}), nil, true},
	} {
		set, err := ParseToolSet(tc.values)
		if err != nil {
			t.Fatalf("%q: %v", tc.values, err)
		}
		for _, n := range tc.lists {
			if !set.Lists(n) {
				t.Errorf("%q does not list %s", tc.values, n)
			}
		}
		for _, n := range tc.hide {
			if set.Lists(n) {
				t.Errorf("%q lists %s", tc.values, n)
			}
		}
		if missing := set.MissingCore(); (len(missing) == 0) != tc.core {
			t.Errorf("%q: MissingCore %v", tc.values, missing)
		}
	}
	for _, tc := range []struct {
		values []string
		want   string
	}{
		{nil, "write the name of a group"},
		{[]string{""}, "write the name of a group"},
		{[]string{"core,"}, "write the name of a group"},
		{[]string{"core,tme"}, `unknown name "tme". Groups: core, project, local, template, time, tag, view, agent_chat, inbox, attachment, comment_edit, github, outbox, goal, watch; all lists every tool`},
		{[]string{"Core"}, `"Core"`},
		{[]string{"get_project_brief"}, "get_project_brief was merged into get_project"},
	} {
		if _, err := ParseToolSet(tc.values); err == nil || !strings.Contains(i18n.Message(i18n.En, err), tc.want) {
			t.Errorf("%q: %v, want %q", tc.values, err, tc.want)
		}
	}
	if _, err := ParseToolSetConfig([]string{}); err == nil || !strings.Contains(i18n.Message(i18n.En, err), "[mcp] tools is empty") {
		t.Errorf("[mcp] tools = []: %v", err)
	}
	if _, err := ParseToolSetConfig([]string{"tme"}); err == nil || !strings.Contains(i18n.Message(i18n.En, err), "[mcp] tools: unknown name") {
		t.Errorf("[mcp] tools = [tme]: %v", err)
	}
	// Japanese, as design.md 2.2 writes it
	if _, err := ParseToolSet([]string{"core,tme"}); err == nil ||
		!strings.Contains(i18n.Message(i18n.Ja, err), `--tools の "tme" を知りません。組: core, project,`) {
		t.Errorf("ja: %v", err)
	}
	var nilSet *ToolSet // nil lists every tool (Server{} in the tests)
	if !nilSet.Lists("save_view") || len(nilSet.MissingCore()) != 0 {
		t.Error("a nil ToolSet does not list everything")
	}
}

// AddAllowed (design.md 3.2): the write tools --allow-write names are listed whatever
// their group; update_task's arguments add update_task only; reads are not added.
func TestToolSetAddAllowed(t *testing.T) {
	set, _ := ParseToolSet([]string{"core"})
	allow, err := ParseAllowWrite([]string{"save_view", "update_task:due_on", "set_parent", "add_comment"})
	if err != nil {
		t.Fatal(err)
	}
	if got := set.AddAllowed(allow); !slices.Equal(got, []string{"save_view", "set_parent"}) {
		t.Errorf("added %v", got)
	}
	if !set.Lists("save_view") || !set.Lists("set_parent") || set.Lists("list_views") || set.Lists("delete_view") {
		t.Error("AddAllowed listed the wrong tools")
	}
	if got := set.AddAllowed(nil); got != nil {
		t.Errorf("nil allow added %v", got)
	}
}
