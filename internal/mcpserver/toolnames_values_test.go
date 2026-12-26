package mcpserver

import (
	"encoding/json"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/amasok/asagao/internal/app"
	"github.com/amasok/asagao/internal/i18n"
)

// write_batch's op values are spelled as tools, but are no tools to call: with
// --tool-prefix, what write_batch says names them as it takes them (Issue #437).

// opWord is a word that ends in an op of a batch: the op, with a prefix or without.
var opWord = regexp.MustCompile(`[a-z0-9_]*(?:` + strings.Join(app.BatchOps, "|") + `)\b`)

// opsNamed are the words of s that name an op, each once, sorted.
func opsNamed(s string) []string {
	return slices.Compact(slices.Sorted(slices.Values(opWord.FindAllString(s, -1))))
}

// takesOps gives each of ops, as it is written, to a dry run of write_batch.
func takesOps(t *testing.T, cs *mcp.ClientSession, prefix, what string, ops []string) {
	t.Helper()
	if !slices.Equal(ops, slices.Sorted(slices.Values(app.BatchOps))) {
		t.Errorf("%s names %v, want %v", what, ops, app.BatchOps)
	}
	args := map[string]map[string]any{
		app.BatchCreateTask: {"name": "x", "project": "p1"},
		app.BatchUpdateTask: {"gid": "t1", "name": "x"},
		app.BatchMoveTask:   {"gid": "t1", "project": "p1", "section": "s2"},
		app.BatchSetParent:  {"gid": "t1", "parent": "t2"},
		app.BatchAddComment: {"gid": "t1", "text": "x"},
	}
	for _, op := range ops {
		// the arguments of the op it means, so that only the op can be refused
		a := args[strings.TrimPrefix(op, prefix)]
		res := call(t, cs, prefix+"write_batch", map[string]any{"dry_run": true, "writes": []any{map[string]any{"op": op, "args": a}}}, nil)
		if res.IsError {
			t.Errorf("%s: op %s is refused: %s", what, op, toolError(res))
		}
	}
}

func TestToolPrefixBatchOps(t *testing.T) {
	// "asagao_" as in the issue; "get_" starts names of tools; "" is as without the option
	for _, prefix := range []string{"asagao_", "get_", ""} {
		for _, lang := range []i18n.Lang{i18n.En, i18n.Ja} {
			t.Run(fmt.Sprintf("%q %v", prefix, lang), func(t *testing.T) {
				s := prefixedServer(t, prefix)
				s.Lang = lang
				cs := connect(t, s)

				var tool *mcp.Tool
				for tl, err := range cs.Tools(t.Context(), nil) {
					if err != nil {
						t.Fatal(err)
					}
					if tl.Name == prefix+"write_batch" {
						tool = tl
					}
				}
				if tool == nil {
					t.Fatal("no write_batch")
				}
				schema, err := json.Marshal(tool.InputSchema)
				if err != nil {
					t.Fatal(err)
				}
				takesOps(t, cs, prefix, "the description", opsNamed(tool.Description))
				takesOps(t, cs, prefix, "the schema", opsNamed(string(schema)))
				// the tools it names are still named as they are called
				for _, want := range []string{prefix + "get_approval", "Allowing " + prefix + "write_batch"} {
					if !strings.Contains(tool.Description, want) {
						t.Errorf("the description is without %q: %s", want, tool.Description)
					}
				}

				res := call(t, cs, prefix+"write_batch", map[string]any{"dry_run": true, "writes": []any{map[string]any{"op": "x", "args": map[string]any{}}}}, nil)
				if !res.IsError {
					t.Fatal("op x is taken")
				}
				takesOps(t, cs, prefix, "the error", opsNamed(toolError(res)))

				// the values taken are only those without the prefix
				if prefix != "" {
					res := call(t, cs, prefix+"write_batch", map[string]any{"dry_run": true, "writes": []any{
						map[string]any{"op": prefix + "add_comment", "args": map[string]any{"gid": "t1", "text": "x"}}}}, nil)
					if !res.IsError {
						t.Errorf("op %sadd_comment is taken", prefix)
					}
				}
			})
		}
	}
}

// The tools --allow-write allows are named as they are called, those spelled as an op too;
// the op refused is the value given (Issue #458).
func TestToolPrefixBatchNamesAllowed(t *testing.T) {
	for _, prefix := range []string{"asagao_", "get_", ""} {
		for _, lang := range []i18n.Lang{i18n.En, i18n.Ja} {
			s := prefixedServer(t, prefix)
			s.Lang, s.AllowWrite = lang, mustAllow(t, "write_batch", "create_task", "delete_task", "add_comment", "update_task:name")
			cs := connect(t, s)
			for _, c := range []struct {
				op   string
				args map[string]any
			}{
				{"move_task", map[string]any{"gid": "t1", "project": "p1", "section": "s2"}},
				{"create_task", map[string]any{"name": "x", "project": "p1", "resource_subtype": "milestone"}},
			} {
				res := call(t, cs, prefix+"write_batch", map[string]any{"dry_run": true, "writes": []any{map[string]any{"op": c.op, "args": c.args}}}, nil)
				got := toolError(res)
				if !res.IsError {
					t.Fatalf("%q: %s is allowed", prefix, c.op)
				}
				var want []string
				for _, tool := range []string{"add_comment", "create_task", "delete_task", "update_task (name)", "write_batch"} {
					want = append(want, prefix+tool)
				}
				if list := strings.Join(want, tAllowListSep.In(lang)); !strings.Contains(got, list) {
					t.Errorf("%q %v: %q does not name %q", prefix, lang, got, list)
				}
				if !strings.Contains(got, "("+c.op+")") || prefix != "" && strings.Contains(got, "("+prefix+c.op+")") {
					t.Errorf("%q %v: %q names the op as another", prefix, lang, got)
				}
			}
		}
	}
}

// An op that is another tool's name is said as it was given everywhere (Issue #458).
func TestToolPrefixBatchOpAsGiven(t *testing.T) {
	for _, prefix := range []string{"asagao_", "get_", ""} {
		for _, lang := range []i18n.Lang{i18n.En, i18n.Ja} {
			s := prefixedServer(t, prefix)
			s.Lang = lang
			cs := connect(t, s)
			for _, dry := range []bool{true, false} {
				res := call(t, cs, prefix+"write_batch", map[string]any{"dry_run": dry, "writes": []any{map[string]any{"op": "delete_task", "args": map[string]any{"gid": "t1"}}}}, nil)
				got := toolError(res)
				if !res.IsError || strings.Count(got, "delete_task") != 2 {
					t.Fatalf("%q: %q", prefix, got)
				}
				if prefix != "" && strings.Contains(got, prefix+"delete_task") {
					t.Errorf("%q %v: another op than the one given: %q", prefix, lang, got)
				}
			}
		}
	}
}

// Only write_batch keeps the ops: another tool's text names them as tools.
func TestToolPrefixTextOf(t *testing.T) {
	zz := toolPrefix(t, "zz_")
	const in = "create_task, get_task and write_batch"
	for tool, want := range map[string]string{
		"write_batch": "create_task, zz_get_task and zz_write_batch",
		"get_context": "zz_create_task, zz_get_task and zz_write_batch",
	} {
		if got := zz.textOf(tool)(in); got != want {
			t.Errorf("%s: %q, want %q", tool, got, want)
		}
		if got := (ToolPrefix{}).textOf(tool)(in); got != in {
			t.Errorf("%s without a prefix: %q", tool, got)
		}
	}
	for tool, values := range toolValues {
		if !slices.Contains(toolNameList, tool) {
			t.Errorf("toolValues has %s, which is no tool", tool)
		}
		for _, v := range values {
			if !textWords[v] {
				t.Errorf("toolValues[%s] has %s, which Text does not change", tool, v)
			}
		}
	}
}
