package cli

import (
	"bytes"
	"slices"
	"strings"
	"testing"

	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/mcpserver"
)

// Issue #314 (design.md 2): asagao mcp lists the core tools only by default.
func TestMCPToolsDefaultCore(t *testing.T) {
	writeCLIEnv(t)
	t.Setenv("ASAGAO_LANG", "en")
	tools, stderr := runMCPStderr(t)
	if len(tools) != 27 || !slices.Contains(tools, "list_tasks") || slices.Contains(tools, "save_view") ||
		slices.Contains(tools, "list_tags") {
		t.Errorf("default tools (%d): %v", len(tools), tools)
	}
	if strings.Contains(stderr, "core group") {
		t.Errorf("stderr: %s", stderr)
	}
	tools, _ = runMCPStderr(t, "--tools", "core", "--tools", "view")
	if !slices.Contains(tools, "save_view") || !slices.Contains(tools, "list_views") || slices.Contains(tools, "list_tags") {
		t.Errorf("--tools core --tools view: %v", tools)
	}
	all, _ := runMCPStderr(t, "--tools", "all")
	if len(all) <= 27 || !slices.Contains(all, "save_view") || !slices.Contains(all, "resolve_outbox") {
		t.Errorf("--tools all: %v", all)
	}
	tools, stderr = runMCPStderr(t, "--tools", "tag,list_tasks")
	slices.Sort(tools)
	if !slices.Equal(tools, []string{"delete_tag", "list_tags", "list_tasks", "update_tag"}) {
		t.Errorf("--tools tag,list_tasks: %v", tools)
	}
	if strings.Count(stderr, "the core group is not listed") != 1 {
		t.Errorf("no line about core: %q", stderr)
	}
	// it names tools the server lacks, not list_tasks, which it lists
	if !strings.Contains(stderr, "has no update_task, add_comment and the like") {
		t.Errorf("the line about core: %q", stderr)
	}
	if _, stderr = runMCPStderr(t, "--tools", "time"); !strings.Contains(stderr, "has no list_tasks, update_task and the like") {
		t.Errorf("--tools time: %q", stderr)
	}
	// each core tool named by its own name is core
	tools, _ = runMCPStderr(t)
	if _, stderr = runMCPStderr(t, "--tools", strings.Join(tools, ",")); strings.Contains(stderr, "core group") {
		t.Errorf("every core tool named: %q", stderr)
	}
	// one or two core tools missing: only those are named; from three on, the group is
	slices.Sort(tools)
	for n, want := range map[int]string{
		1: "core group are listed, except " + tools[0] + "\n",
		2: "core group are listed, except " + tools[0] + ", " + tools[1] + "\n",
		3: "the core group is not listed (this server has no " + tools[0] + ", " + tools[1] + " and the like)",
	} {
		_, stderr = runMCPStderr(t, "--tools", strings.Join(tools[n:], ","))
		if !strings.Contains(stderr, want) || strings.Count(stderr, "core group") != 1 {
			t.Errorf("%d core tools missing: %q", n, stderr)
		}
	}
}

// A write tool --allow-write names is listed whatever its group, said in one line
// (design.md 3.2); the other tools of its group are not.
func TestMCPToolsAllowWriteAdds(t *testing.T) {
	writeCLIEnv(t)
	t.Setenv("ASAGAO_LANG", "en")
	tools, stderr := runMCPStderr(t, "--allow-write", "save_view")
	if !slices.Contains(tools, "save_view") || slices.Contains(tools, "list_views") || slices.Contains(tools, "delete_view") {
		t.Errorf("tools: %v", tools)
	}
	if !strings.Contains(stderr, "listed save_view, as --allow-write names it (group view)") {
		t.Errorf("stderr: %q", stderr)
	}
}

// Wrong values stop it with exit code 1 (design.md 2.2), the checks in their order (3.2).
func TestMCPToolsRefused(t *testing.T) {
	writeCLIEnv(t)
	t.Setenv("ASAGAO_LANG", "en")
	for _, tc := range []struct {
		args []string
		want string
	}{
		{[]string{"--tools", "core,tme"}, `--tools: unknown name "tme". Groups: core, project, local, template, time, tag, view, agent_chat, inbox, attachment, comment_edit, github, outbox, goal, watch; all lists every tool`},
		{[]string{"--tools", ""}, "--tools: write the name of a group"},
		{[]string{"--tools", "core,"}, "--tools: write the name of a group"},
		{[]string{"--tool-prefix", "asagao_", "--tools", "core,asagao_list_tags"}, "--tools takes the name without --tool-prefix: list_tags"},
		{[]string{"--tools", "get_project_brief"}, "get_project_brief was merged into get_project"},
		// --pull-only's check comes before --tools'
		{[]string{"--pull-only", "--allow-write", "duplicate_project", "--tools", "tme"}, "--pull-only"},
		{[]string{"--allow-write", "nope", "--tools", "tme"}, "--allow-write"},
	} {
		out, err := runCLI(t, append([]string{"mcp"}, tc.args...)...)
		if err == nil || !strings.Contains(i18n.Message(i18n.En, err), tc.want) {
			t.Errorf("%q: %v\n%s", tc.args, err, out)
		}
	}
}

// --tools beats [mcp] tools; [mcp] tools alone is used; neither is core; [mcp] tools = []
// is an error.
func TestMCPToolSetChoice(t *testing.T) {
	list := func(v ...string) *[]string { return &v }
	for _, tc := range []struct {
		flagSet bool
		flag    []string
		config  *[]string
		lists   []string
		hides   []string
		err     string
	}{
		{true, []string{"core,time"}, list("all"), []string{"list_tasks", "add_time_entry"}, []string{"save_view"}, ""},
		{false, nil, list("core", "view"), []string{"list_tasks", "save_view"}, []string{"list_tags"}, ""},
		{false, nil, nil, []string{"list_tasks"}, []string{"save_view", "add_time_entry"}, ""},
		{false, nil, list(), nil, nil, "[mcp] tools is empty"},
		{false, nil, list("tme"), nil, nil, `[mcp] tools: unknown name "tme"`},
		{true, []string{"all"}, list(), []string{"save_view"}, nil, ""}, // the flag: the setting is not read
	} {
		a := &app{lang: i18n.En}
		a.cfg.MCP.Tools = tc.config
		var stderr bytes.Buffer
		set, err := a.mcpToolSet(tc.flagSet, tc.flag, nil, mcpserver.ToolPrefix{}, &stderr)
		if tc.err != "" {
			if err == nil || !strings.Contains(i18n.Message(i18n.En, err), tc.err) {
				t.Errorf("%+v: %v", tc, err)
			}
			continue
		}
		if err != nil {
			t.Fatalf("%+v: %v", tc, err)
		}
		for _, n := range tc.lists {
			if !set.Lists(n) {
				t.Errorf("%+v does not list %s", tc, n)
			}
		}
		for _, n := range tc.hides {
			if set.Lists(n) {
				t.Errorf("%+v lists %s", tc, n)
			}
		}
	}
}
