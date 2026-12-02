package cli

import (
	"strings"
	"testing"
)

// More refusals reachable from the CLI that must not show MCP's tool names (Issue #118).
func TestAttackCLIWordsMore(t *testing.T) {
	deskCLIEnv(t)
	out, _ := mustRun(t, "--json", "task", "create", "手順", "--local-only")
	g := decode[writeResult](t, out).TaskGID
	out, _ = mustRun(t, "--json", "project", "create", "下書き", "--local-only")
	lp := decode[projectWriteResult](t, out).ProjectGID

	mcpWords := []string{"send_to_asana", "copy_to_local", "local_only", "set_parent", "list_projects",
		"get_context", "my_tasks", "cannot", "pass the gid", "log in and sync"}
	for _, args := range [][]string{
		{"task", "send", "t1", "--project", "新居"},      // an Asana task given to send
		{"project", "send", "新居"},                      // an Asana project given to project send
		{"task", "copy-local", g},                      // a local task given to copy-local
		{"task", "copy-local", "t1", "--section", "x"}, // section without project
		{"task", "create", "x", "--project", lp},       // a local project without --local-only
		{"task", "send", g},                            // no destination
		{"task", "send", g, "--section", "s"},          // section without project
		{"task", "send", g, "--my-tasks"},              // no workspace synced (may succeed offline)
		{"task", "move", g, "--section", "s1"},         // an Asana section
	} {
		_, _, err := runCLISplit(t, args...)
		if err == nil {
			continue // not a refusal here; only refusals are checked
		}
		msg := cliMessage(err)
		for _, w := range mcpWords {
			if strings.Contains(msg, w) {
				t.Errorf("%v: %q says %q (MCP's words)", args, msg, w)
			}
		}
	}
}
