package mcpserver

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/amasok/asagao/internal/wire"
)

// Every tool is added through addTool, so that it has no output schema (Issue #239) and
// its errors are written in the server's language.
func TestToolsAreAddedThroughAddTool(t *testing.T) {
	files, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range files {
		if strings.HasSuffix(f, "_test.go") || f == "schema.go" {
			continue
		}
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(string(b), "mcp.AddTool(") {
			t.Errorf("%s: calls mcp.AddTool; use addTool", f)
		}
	}
}

// tools/list describes no tool's output (Issue #239: the output schemas were 157KB of its
// 227KB), and a tool's result is still JSON, in structuredContent and its text.
func TestToolsListHasNoOutputSchema(t *testing.T) {
	cs := connect(t, &Server{app: wire.AgentUseCases(seed(t)), ContextDir: t.TempDir()})
	res, err := cs.ListTools(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, tool := range res.Tools {
		if tool.OutputSchema != nil {
			t.Errorf("%s has an output schema", tool.Name)
		}
	}
	b, _ := json.Marshal(res)
	if strings.Contains(string(b), "outputSchema") {
		t.Errorf("tools/list has outputSchema")
	}
	if len(b) > 120_000 {
		t.Errorf("tools/list is %d bytes", len(b))
	}

	r := call(t, cs, "list_tags", nil, nil)
	if r.IsError || r.StructuredContent == nil || len(r.Content) == 0 {
		t.Fatalf("list_tags: %+v", r)
	}
	if _, ok := r.StructuredContent.(map[string]any); !ok {
		t.Errorf("structuredContent %T", r.StructuredContent)
	}
}
