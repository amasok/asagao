package mcpserver

import (
	"context"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/amasok/asagao/internal/wire"
)

// mcpDocs are the documents of the MCP server: where the tool tables are (the section
// under the heading tools, the tables whose first column is headed toolColumn) and where
// the instructions are (the section under the heading instructions). The Japanese page is
// the original, and docs/en/mcp.md its English version (docs-english, design.md 5 章).
var mcpDocs = []struct {
	path, tools, toolColumn, instructions string
}{
	{path: "docs/mcp.md", tools: "ツール", toolColumn: "ツール", instructions: "instructions"},
	{path: "docs/en/mcp.md", tools: "Tools", toolColumn: "Tool", instructions: "instructions"},
}

// docSection is the part of doc under the heading "## "+title, up to the next "## "
// heading ("" when there is no such heading).
func docSection(doc, title string) string {
	_, rest, ok := strings.Cut(doc, "\n## "+title+"\n")
	if !ok {
		return ""
	}
	if i := strings.Index(rest, "\n## "); i >= 0 {
		rest = rest[:i]
	}
	return rest
}

func readDoc(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("..", "..", filepath.FromSlash(path)))
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// serverTools are the names of the tools the server registers, read-only or not. The
// plans are not known in the seeded store, so the tools a plan hides (goals, portfolios,
// time tracking, sections, tags) are registered too.
func serverTools(t *testing.T) map[string]bool {
	t.Helper()
	tools := map[string]bool{}
	all, err := ParseToolSet([]string{"all"}) // every group (Issue #314)
	if err != nil {
		t.Fatal(err)
	}
	for _, readOnly := range []bool{false, true} {
		cs := connect(t, &Server{app: wire.AgentUseCases(seed(t)), ReadOnly: readOnly, ContextDir: t.TempDir(), Tools: all})
		res, err := cs.ListTools(context.Background(), nil)
		if err != nil {
			t.Fatal(err)
		}
		for _, tool := range res.Tools {
			tools[tool.Name] = true
		}
	}
	// The ones hidden by a plan or by read-only must be among them, or the check is weaker
	// than it says.
	for _, name := range []string{"list_goals", "list_portfolios", "add_time_entry", "create_section", "update_tag",
		"send_to_asana", "copy_to_local", "delete_local_project"} {
		if !tools[name] {
			t.Fatalf("the server does not register %s here: the check would miss the tools a plan hides", name)
		}
	}
	return tools
}

var codeSpan = regexp.MustCompile("`([^`]+)`")

// toolTableNames are the names in the first column of the tables in doc headed column
// ("| ツール | 内容 |"): `list_goals` / `get_goal` gives both.
func toolTableNames(doc, column string) []string {
	var names []string
	in := false
	for _, line := range strings.Split(doc, "\n") {
		if !strings.HasPrefix(line, "|") {
			in = false
			continue
		}
		cells := strings.Split(line, "|")
		first := strings.TrimSpace(cells[1])
		if !in {
			in = first == column
			continue
		}
		for _, m := range codeSpan.FindAllStringSubmatch(first, -1) {
			names = append(names, m[1])
		}
	}
	return names
}

// Every tool the server registers is in the tables of the documents (agent-support: MCP
// の文書とサーバーをずらさない): those a read-only server shows, and those only a writing
// one does. And every name in those tables is a tool of the server.
func TestDocsListEveryTool(t *testing.T) {
	tools := serverTools(t)
	for _, d := range mcpDocs {
		doc := readDoc(t, d.path)
		table := docSection(doc, d.tools)
		if table == "" {
			t.Fatalf("%s has no section ## %s", d.path, d.tools)
		}
		for name := range tools {
			if !strings.Contains(table, "`"+name+"`") {
				t.Errorf("%s's tables (## %s) lack the tool %s", d.path, d.tools, name)
			}
		}
		names := toolTableNames(doc, d.toolColumn)
		if len(names) < len(tools) {
			t.Errorf("%s: only %d names in the tables headed %q, fewer than the %d tools", d.path, len(names), d.toolColumn, len(tools))
		}
		for _, name := range names {
			if !tools[name] {
				t.Errorf("%s names the tool %s in a table, but the server has no such tool", d.path, name)
			}
		}
	}
}

// The check of the names in the tables finds a name the server does not have.
func TestDocsToolTableNames(t *testing.T) {
	doc := "## ツール\n\n| ツール | 内容 |\n|---|---|\n| `list_goals` / `get_goal` | x |\n| `nope_tool` | y |\n\n| 引数 | 型 |\n|---|---|\n| `dry_run` | bool |\n"
	got := toolTableNames(doc, "ツール")
	if strings.Join(got, ",") != "list_goals,get_goal,nope_tool" {
		t.Fatalf("toolTableNames = %v", got)
	}
}

// docGroups are the groups of the table in the section of doc headed title: the rows whose
// first cell is a group's name, with the tools (code spans) of their second cell.
func docGroups(doc, title string) map[string][]string {
	out := map[string][]string{}
	for _, line := range strings.Split(docSection(doc, title), "\n") {
		cells := strings.Split(line, "|")
		if !strings.HasPrefix(line, "|") || len(cells) < 4 {
			continue
		}
		g := strings.TrimSpace(cells[1])
		if !slices.Contains(groupOrder, g) {
			continue
		}
		var tools []string
		for _, m := range codeSpan.FindAllStringSubmatch(cells[2], -1) {
			tools = append(tools, m[1])
		}
		out[g] = append(out[g], tools...)
	}
	return out
}

// Issue #314 (design.md 5): the table of the groups in the documents is toolGroups, group
// by group, in groupOrder's order.
func TestDocsToolGroups(t *testing.T) {
	want := map[string][]string{}
	for tool, g := range toolGroups {
		want[g] = append(want[g], tool)
	}
	for _, d := range []struct{ path, title string }{
		{"docs/mcp.md", "道具の組（`--tools`）"},
		{"docs/en/mcp.md", "Tool groups (`--tools`)"},
	} {
		doc := readDoc(t, d.path)
		got := docGroups(doc, d.title)
		if len(got) == 0 {
			t.Fatalf("%s has no table of the groups under ## %s", d.path, d.title)
		}
		for _, g := range groupOrder {
			if !slices.Equal(slices.Sorted(slices.Values(got[g])), slices.Sorted(slices.Values(want[g]))) {
				t.Errorf("%s: group %s lists %v, want %v", d.path, g, got[g], want[g])
			}
		}
		var order []string
		for _, line := range strings.Split(docSection(doc, d.title), "\n") {
			if cells := strings.Split(line, "|"); strings.HasPrefix(line, "|") && len(cells) > 2 && slices.Contains(groupOrder, strings.TrimSpace(cells[1])) {
				order = append(order, strings.TrimSpace(cells[1]))
			}
		}
		if !slices.Equal(order, groupOrder) {
			t.Errorf("%s: the groups are in the order %v, want %v", d.path, order, groupOrder)
		}
	}
}

// The documents have the instructions the server gives, all of them, as they are.
func TestDocsHaveInstructions(t *testing.T) {
	cs := connect(t, &Server{app: wire.AgentUseCases(seed(t))})
	ins := cs.InitializeResult().Instructions
	if ins != instructions || ins == "" {
		t.Fatalf("the server gives other instructions than the constant: %q", ins)
	}
	for _, d := range mcpDocs {
		section := docSection(readDoc(t, d.path), d.instructions)
		// the default server's (core only, Issue #314) in full
		if !strings.Contains(section, "```text\n"+baseInstructions+"\n```") {
			t.Errorf("%s's ## %s does not have the default server's instructions as they are (copy baseParts from internal/mcpserver/instructions.go)", d.path, d.instructions)
		}
		// each group's paragraph, under a heading naming the group
		for _, g := range groupOrder {
			p, ok := groupInstructions[g]
			if !ok {
				continue
			}
			heading := "### `" + g + "`"
			at := strings.Index(section, heading)
			if at < 0 {
				t.Errorf("%s's ## %s has no heading %s for the group's paragraph", d.path, d.instructions, heading)
				continue
			}
			rest := section[at+len(heading):]
			if next := strings.Index(rest, "\n### "); next >= 0 {
				rest = rest[:next]
			}
			if !strings.Contains(rest, "```text\n"+strings.TrimPrefix(p, "\n")+"\n```") {
				t.Errorf("%s's %s does not have the group's paragraph as it is (groupInstructions in internal/mcpserver/instructions.go)", d.path, heading)
			}
		}
		// and those of --pull-only, all of them (Issue #272, design.md 3.4)
		if !strings.Contains(section, "```text\n"+pullOnlyInstructions(baseInstructions)+"\n```") {
			t.Errorf("%s's ## %s does not have the --pull-only server's instructions as they are", d.path, d.instructions)
		}
	}
}
