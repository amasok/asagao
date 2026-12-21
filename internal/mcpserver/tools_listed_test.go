package mcpserver

import (
	"context"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/amasok/asagao/internal/config"
	"github.com/amasok/asagao/internal/wire"
)

// toolSet is ParseToolSet of values, which must take them.
func toolSet(t *testing.T, values ...string) *ToolSet {
	t.Helper()
	set, err := ParseToolSet(values)
	if err != nil {
		t.Fatal(err)
	}
	return set
}

// listedNames are the tools the server lists, sorted.
func listedNames(t *testing.T, cs *mcp.ClientSession) []string {
	t.Helper()
	return slices.Sorted(maps.Keys(toolNames(t, cs)))
}

// Issue #314 (design.md 2.1): core lists the 27 core tools only; core,time adds time's.
func TestToolsCoreListed(t *testing.T) {
	var core []string
	for n, g := range toolGroups {
		if g == "core" {
			core = append(core, n)
		}
	}
	slices.Sort(core)
	cs := connectEn(t, &Server{App: wire.UseCases(seed(t)), Tools: toolSet(t, "core")})
	if got := listedNames(t, cs); !slices.Equal(got, core) {
		t.Errorf("core lists %v, want %v", got, core)
	}
	cs = connectEn(t, &Server{App: wire.UseCases(seed(t)), Tools: toolSet(t, "core,time")})
	got := toolNames(t, cs)
	if !got["list_time_entries"] || !got["add_time_entry"] || !got["list_tasks"] || got["save_view"] || got["list_tags"] {
		t.Errorf("core,time lists %v", listedNames(t, cs))
	}
}

// A tool not listed, called by name, is refused (tool_not_listed) and does nothing: its
// group is named and the agent is told to ask the user. A write to Asana is recorded as
// refused; the prefixed name is refused the same way.
func TestToolNotListedRefused(t *testing.T) {
	path := filepath.Join(t.TempDir(), "audit.log")
	s := auditServer(t, path)
	views := filepath.Join(t.TempDir(), "views.toml")
	s.Views = config.ViewFile{Path: views}
	s.Tools = toolSet(t, "core")
	cs := connectAsEn(t, s, "claude-code")
	wantError(t, cs, "save_view", map[string]any{"project": "1001", "name": "x"},
		`save_view is not on this server: its group "view" is not enabled. Nothing was done.`,
		`ask the user to add "view" to asagao mcp --tools`, "do not change the settings yourself")
	if _, err := os.Stat(views); !os.IsNotExist(err) {
		t.Fatalf("views.toml was written: %v", err)
	}
	if ls := auditLines(t, path); len(ls) != 0 { // views.toml is not Asana: no line
		t.Fatalf("lines = %v", ls)
	}
	wantError(t, cs, "update_comment", map[string]any{"gid": "c1", "text": "x"}, `its group "comment_edit" is not enabled`)
	ls := auditLines(t, path)
	if len(ls) != 1 {
		t.Fatalf("lines = %v", ls)
	}
	if r, _ := ls[0]["reason"].(map[string]any); ls[0]["event"] != "refused" || ls[0]["tool"] != "update_comment" ||
		r["code"] != "tool_not_listed" || ls[0]["by"] != "mcp:claude-code" {
		t.Fatalf("line = %v", ls[0])
	}

	// with --tool-prefix, by its public name
	s2 := auditServer(t, filepath.Join(t.TempDir(), "audit.log"))
	s2.Tools = toolSet(t, "core")
	s2.ToolPrefix, _ = ParseToolPrefix("asagao_")
	cs2 := connectAsEn(t, s2, "claude-code")
	wantError(t, cs2, "asagao_create_section", map[string]any{"project": "1001", "name": "x"},
		`asagao_create_section is not on this server: its group "project"`)
}

// The tools left out otherwise keep their answers (design.md 3.2): --read-only's write
// tools are unknown to the SDK, --pull-only's and --allow-write's refusals come first.
func TestToolNotListedAfterOtherRefusals(t *testing.T) {
	ctx := context.Background()
	cs := connectEn(t, &Server{App: wire.UseCases(seed(t)), ReadOnly: true, Tools: toolSet(t, "core")})
	res, err := cs.CallTool(ctx, &mcp.CallToolParams{Name: "save_view", Arguments: map[string]any{"project": "1001", "name": "x"}})
	if err == nil && (res == nil || !res.IsError || strings.Contains(toolError(res), "not on this server")) {
		t.Fatalf("read-only save_view: %+v", res)
	}

	cs = connectEn(t, &Server{App: wire.UseCases(seed(t)), PullOnly: true, Tools: toolSet(t, "core")})
	wantError(t, cs, "duplicate_project", map[string]any{"project": "1001", "name": "x"}, "--pull-only")

	allow, err := ParseAllowWrite([]string{"add_comment"})
	if err != nil {
		t.Fatal(err)
	}
	cs = connectEn(t, &Server{App: wire.UseCases(seed(t)), AllowWrite: allow, Tools: toolSet(t, "core")})
	wantError(t, cs, "save_view", map[string]any{"project": "1001", "name": "x"}, "save_view is not allowed on this server")
}

// Issue #314 (design.md 4): a server whose writes wait for approval does not list the
// four tools refused whatever their arguments, even with all; a call of one gets the
// refusal it gave before, without the tool, and nothing is written to Asana.
func TestApprovalHiddenTools(t *testing.T) {
	s, _, writes := approvalServer(t)
	s.Tools = toolSet(t, "all")
	cs := connectAsEn(t, s, "claude-code")
	got := toolNames(t, cs)
	for n := range approvalHidden {
		if got[n] {
			t.Errorf("%s is listed", n)
		}
	}
	if !got["create_project"] || !got["update_project"] || !got["duplicate_task"] {
		t.Errorf("tools = %v", listedNames(t, cs))
	}
	wantError(t, cs, "resolve_outbox", map[string]any{"id": 1, "action": "retry"}, "agents cannot work on the outbox")
	wantError(t, cs, "duplicate_project", map[string]any{"project": "1001", "name": "x"}, "this write cannot wait for approval")
	wantError(t, cs, "create_task_from_template", map[string]any{"template": "x", "name": "x"}, "this write cannot wait for approval")
	if *writes != 0 {
		t.Fatalf("Asana got %d writes", *writes)
	}

	// without approvals they are listed
	cs = connectEn(t, &Server{App: wire.UseCases(seed(t)), Tools: toolSet(t, "all")})
	got = toolNames(t, cs)
	for n := range approvalHidden {
		if !got[n] {
			t.Errorf("%s is not listed without approvals", n)
		}
	}
}

// write_batch's writes are not refused by their group (design.md 3.3): set_parent (project)
// works inside it on a core server.
func TestWriteBatchNotRefusedByGroup(t *testing.T) {
	s := auditServer(t, filepath.Join(t.TempDir(), "audit.log"))
	s.Tools = toolSet(t, "core")
	cs := connectAsEn(t, s, "claude-code")
	res := call(t, cs, "write_batch", map[string]any{"writes": []any{
		map[string]any{"tool": "set_parent", "args": map[string]any{"gid": "1002", "parent": "1001"}},
	}}, nil)
	if msg := toolError(res); strings.Contains(msg, "not on this server") || strings.Contains(msg, "not enabled") {
		t.Fatalf("write_batch: %s", msg)
	}
}
