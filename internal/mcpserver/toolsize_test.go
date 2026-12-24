package mcpserver

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/amasok/asagao/internal/wire"
)

// The limits of what the default server (core only, no approval, no prefix, no --out-dir)
// says (Issue #314, openspec/changes/archive/2026-12-21-mcp-tool-groups/design-text.md 2). A change that
// goes over one either shortens what it adds or raises the limit with the reason in its
// design.
const (
	budgetInstructions = 4500  // characters of the instructions
	budgetToolList     = 47000 // the listed tools' descriptions and input schemas together
)

// budgetTools are the limits of the largest tools (description and input schema).
// update_task's is 9 tenths of what it was when stage 2 began (7,923, with #313's
// add_local_projects and remove_local_projects), not design-text.md's first 6,500.
// search_tasks' is as close to its size (2,594) as the others', not the first 3,500.
var budgetTools = map[string]int{
	"list_tasks":   7000,
	"update_task":  7100,
	"search_tasks": 2700,
	"write_batch":  3000,
	"create_task":  2800,
}

// toolSize is one listed tool's size in characters: its description and its input schema
// as compact JSON (design-text.md 1).
type toolSize struct {
	name                string
	desc, schema, total int
}

// measureTools is the size of every tool cs lists, the largest first, and their total.
func measureTools(t *testing.T, cs *mcp.ClientSession) ([]toolSize, int) {
	t.Helper()
	res, err := cs.ListTools(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	var sizes []toolSize
	sum := 0
	for _, tool := range res.Tools {
		b, err := json.Marshal(tool.InputSchema)
		if err != nil {
			t.Fatal(err)
		}
		sz := toolSize{name: tool.Name, desc: utf8.RuneCountInString(tool.Description), schema: utf8.RuneCount(b)}
		sz.total = sz.desc + sz.schema
		sum += sz.total
		sizes = append(sizes, sz)
	}
	slices.SortFunc(sizes, func(a, b toolSize) int { return cmp.Compare(b.total, a.total) })
	return sizes, sum
}

// sizeTable is sizes as a table for the failure and -v.
func sizeTable(sizes []toolSize) string {
	var b strings.Builder
	fmt.Fprintf(&b, "%-32s %7s %7s %7s\n", "tool", "desc", "schema", "total")
	for _, s := range sizes {
		fmt.Fprintf(&b, "%-32s %7d %7d %7d\n", s.name, s.desc, s.schema, s.total)
	}
	return b.String()
}

// TestToolListBudget keeps the default server's instructions and tool list within the
// limits (design-text.md 5). go test ./internal/mcpserver -run TestToolListBudget -v
// shows the table, and the sizes of the Issue's setting (approval required,
// --tool-prefix asagao_) and of --tools all.
func TestToolListBudget(t *testing.T) {
	st := seed(t)
	cs := connectEn(t, &Server{app: wire.AgentUseCases(st), Tools: toolSet(t, "core")})
	ins := utf8.RuneCountInString(cs.InitializeResult().Instructions)
	sizes, sum := measureTools(t, cs)
	table := sizeTable(sizes)
	t.Logf("default (core): instructions %d, %d tools, descriptions+schemas %d\n%s", ins, len(sizes), sum, table)
	if ins > budgetInstructions {
		t.Errorf("the default instructions are %d characters, over %d", ins, budgetInstructions)
	}
	if sum > budgetToolList {
		t.Errorf("the default tool list is %d characters, over %d:\n%s", sum, budgetToolList, table)
	}
	for _, s := range sizes {
		if limit, ok := budgetTools[s.name]; ok && s.total > limit {
			t.Errorf("%s is %d characters, over %d:\n%s", s.name, s.total, limit, table)
		}
	}
	for name := range budgetTools {
		if !slices.ContainsFunc(sizes, func(s toolSize) bool { return s.name == name }) {
			t.Errorf("%s has a limit but is not listed by default", name)
		}
	}

	// for comparison only (no limits)
	p, err := ParseToolPrefix("asagao_")
	if err != nil {
		t.Fatal(err)
	}
	cs = connectEn(t, &Server{app: wire.AgentUseCases(st), Tools: toolSet(t, "core"), RequireApproval: true, ToolPrefix: p})
	sizes, sum = measureTools(t, cs)
	t.Logf("approval required, --tool-prefix asagao_: instructions %d, %d tools, descriptions+schemas %d",
		utf8.RuneCountInString(cs.InitializeResult().Instructions), len(sizes), sum)
	cs = connectEn(t, &Server{app: wire.AgentUseCases(st), Tools: toolSet(t, "all")})
	sizes, sum = measureTools(t, cs)
	t.Logf("--tools all: instructions %d, %d tools, descriptions+schemas %d",
		utf8.RuneCountInString(cs.InitializeResult().Instructions), len(sizes), sum)
}
