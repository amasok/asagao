package mcpserver

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/amasok/asagao/internal/wire"
)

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

func readMCPDoc(t *testing.T) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("..", "..", "docs", "mcp.md"))
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// Every tool the server registers is in the tables of docs/mcp.md (agent-support: MCP の
// 文書とサーバーをずらさない): those a read-only server shows, and those only a writing
// one does. The plans are not known in the seeded store, so the tools a plan hides
// (goals, portfolios, time tracking, sections, tags) are registered and checked too.
func TestDocsListEveryTool(t *testing.T) {
	tools := map[string]bool{}
	for _, readOnly := range []bool{false, true} {
		cs := connect(t, &Server{App: wire.UseCases(seed(t)), ReadOnly: readOnly, ContextDir: t.TempDir()})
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
	table := docSection(readMCPDoc(t), "ツール")
	if table == "" {
		t.Fatal("docs/mcp.md has no section ## ツール")
	}
	for name := range tools {
		if !strings.Contains(table, "`"+name+"`") {
			t.Errorf("docs/mcp.md's tables (## ツール) lack the tool %s", name)
		}
	}
}

// docs/mcp.md has the instructions the server gives, all of them, as they are.
func TestDocsHaveInstructions(t *testing.T) {
	cs := connect(t, &Server{App: wire.UseCases(seed(t))})
	ins := cs.InitializeResult().Instructions
	if ins != instructions || ins == "" {
		t.Fatalf("the server gives other instructions than the constant: %q", ins)
	}
	section := docSection(readMCPDoc(t), "instructions")
	if !strings.Contains(section, "```text\n"+instructions+"\n```") {
		t.Error("docs/mcp.md's ## instructions does not have the server's instructions as they are (copy them from internal/mcpserver/server.go)")
	}
}
