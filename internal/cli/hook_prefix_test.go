package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"strings"
	"testing"
)

// asagao hook allow-local-only --tool-prefix (Issue #258, design.md 4.2): the prefixed name
// of a call that works on the desk only is allowed; the name without the prefix is not.
func TestHookAllowLocalOnlyToolPrefix(t *testing.T) {
	local := map[string]any{"name": "手順", "local_only": true}
	out := runHook(t, hookInputJSON(t, "mcp__asana__asagao_create_task", local), "--tool-prefix", "asagao_")
	var got hookAllow
	if err := json.Unmarshal([]byte(out), &got); err != nil || got.HookSpecificOutput.PermissionDecision != "allow" {
		t.Fatalf("mcp__asana__asagao_create_task with --tool-prefix asagao_: %q (%v)", out, err)
	}
	for _, tc := range []struct {
		name, tool string
		args       []string
	}{
		{"the name without the prefix", "mcp__asana__create_task", []string{"--tool-prefix", "asagao_"}},
		{"a prefixed name, no --tool-prefix", "mcp__asana__asagao_create_task", nil},
		{"another prefix", "mcp__asana__asagao_create_task", []string{"--tool-prefix", "zz_"}},
		{"another server", "mcp__work__asagao_create_task", []string{"--tool-prefix", "asagao_"}},
		{"send_to_asana prefixed", "mcp__asana__asagao_send_to_asana", []string{"--tool-prefix", "asagao_"}},
	} {
		if out := runHook(t, hookInputJSON(t, tc.tool, local), tc.args...); out != "" {
			t.Errorf("%s: the hook said %q", tc.name, out)
		}
	}
	if out := runHook(t, hookInputJSON(t, "mcp__work__asagao_create_task", local), "--server", "work", "--tool-prefix", "asagao_"); out == "" {
		t.Error("--server work --tool-prefix asagao_ does not allow mcp__work__asagao_create_task")
	}
	if out := runHook(t, hookInputJSON(t, "mcp__asana__create_task", local), "--tool-prefix", ""); out == "" {
		t.Error(`--tool-prefix "" is no prefix`)
	}
}

// A wrong --tool-prefix prints nothing to stdout and fails (exit code 1 in main), with one
// line on stderr, whatever the input: the hook allows nothing.
func TestHookAllowLocalOnlyToolPrefixRefused(t *testing.T) {
	for _, v := range []string{"Asagao_", "asagao-", " ", "abcdefghij0123456", "un", "a\x1b"} {
		cmd := newTestRoot(unreachableAsana(t))
		var stdout, stderr bytes.Buffer
		cmd.SetIn(bytes.NewBufferString(hookInputJSON(t, "mcp__asana__"+v+"create_task", map[string]any{"local_only": true})))
		cmd.SetOut(&stdout)
		cmd.SetErr(&stderr)
		cmd.SetArgs([]string{"hook", "allow-local-only", "--tool-prefix", v})
		err := cmd.ExecuteContext(context.Background())
		if err == nil || !strings.Contains(err.Error(), "--tool-prefix") {
			t.Errorf("%q: %v", v, err)
		}
		if stdout.Len() != 0 {
			t.Errorf("%q: stdout %q", v, stdout.String())
		}
		// as main runs it: exit code 1, one line on stderr, nothing on stdout
		stdout.Reset()
		stderr.Reset()
		code := run(testWiring(), []string{"hook", "allow-local-only", "--tool-prefix", v}, &stdout, &stderr)
		if code != 1 || stdout.Len() != 0 || strings.Count(stderr.String(), "\n") != 1 || !strings.Contains(stderr.String(), "--tool-prefix") {
			t.Errorf("%q: exit %d, stdout %q, stderr %q", v, code, stdout.String(), stderr.String())
		}
	}
	if out, err := runCLI(t, "hook", "allow-local-only", "--help"); err != nil || !strings.Contains(out, "--tool-prefix") {
		t.Errorf("help: %v\n%s", err, out)
	}
}
