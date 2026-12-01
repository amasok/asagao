package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"testing"
)

// runHook runs `asagao hook allow-local-only` with args, the hook input in on its standard
// input, and returns what it wrote.
func runHook(t *testing.T, in string, args ...string) string {
	t.Helper()
	cmd := newTestRoot(unreachableAsana(t))
	var out bytes.Buffer
	cmd.SetIn(bytes.NewBufferString(in))
	cmd.SetOut(&out)
	cmd.SetErr(&out)
	cmd.SetArgs(append([]string{"hook", "allow-local-only"}, args...))
	if err := cmd.ExecuteContext(context.Background()); err != nil {
		t.Fatalf("hook: %v\n%s", err, out.String())
	}
	return out.String()
}

func hookInputJSON(t *testing.T, tool string, input map[string]any) string {
	t.Helper()
	b, err := json.Marshal(map[string]any{"hook_event_name": "PreToolUse", "tool_name": tool, "tool_input": input})
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

const deskGID = "desk:0123456789abcdef"

// The hook allows a call that works on the desk only, in Claude Code's PreToolUse form,
// and says nothing for any other (Claude Code then asks as usual).
func TestHookAllowLocalOnly(t *testing.T) {
	allowed := []struct {
		tool  string
		input map[string]any
	}{
		{"create_task", map[string]any{"name": "手順", "local_only": true}},
		{"create_task", map[string]any{"name": "子", "parent": deskGID}},
		{"update_task", map[string]any{"gid": deskGID, "completed": true}},
		{"delete_task", map[string]any{"gid": deskGID}},
		{"add_comment", map[string]any{"gid": deskGID, "text": "x"}},
		{"update_comment", map[string]any{"gid": deskGID, "text": "x"}},
		{"delete_comment", map[string]any{"gid": deskGID}},
		{"move_task", map[string]any{"gid": deskGID, "section": deskGID}},
		{"move_task", map[string]any{"gid": deskGID, "insert_after": deskGID}},
		{"set_parent", map[string]any{"gid": deskGID, "parent": deskGID}},
		{"set_parent", map[string]any{"gid": deskGID, "parent": ""}}, // made top-level, on the desk
		{"set_parent", map[string]any{"gid": deskGID}},
		{"create_section", map[string]any{"project": deskGID, "name": "x"}},
		{"rename_section", map[string]any{"project": deskGID, "section": "a", "name": "b"}},
		{"move_section", map[string]any{"project": deskGID, "section": "a", "before": "b"}},
		{"delete_section", map[string]any{"project": deskGID, "section": "a"}},
		{"update_project", map[string]any{"project": deskGID, "name": "x"}},
	}
	for _, tc := range allowed {
		out := runHook(t, hookInputJSON(t, "mcp__asana__"+tc.tool, tc.input))
		var got hookAllow
		if err := json.Unmarshal([]byte(out), &got); err != nil {
			t.Fatalf("%s %v: output %q: %v", tc.tool, tc.input, out, err)
		}
		h := got.HookSpecificOutput
		if h.HookEventName != "PreToolUse" || h.PermissionDecision != "allow" || h.PermissionDecisionReason == "" {
			t.Errorf("%s %v: %+v", tc.tool, tc.input, h)
		}
	}

	notAllowed := []struct {
		name  string
		tool  string
		input map[string]any
	}{
		{"an Asana task", "mcp__asana__update_task", map[string]any{"gid": "1209000000000001", "completed": true}},
		{"desk: in an Asana task's notes", "mcp__asana__update_task", map[string]any{"gid": "1209000000000001", "notes": deskGID + " を参照"}},
		{"create_task without local_only", "mcp__asana__create_task", map[string]any{"name": "x", "project": "新居"}},
		{"create_task local_only as a string", "mcp__asana__create_task", map[string]any{"name": "x", "local_only": "true"}},
		{"send_to_asana", "mcp__asana__send_to_asana", map[string]any{"gid": deskGID, "project": "X"}},
		{"copy_to_local", "mcp__asana__copy_to_local", map[string]any{"gid": "1209000000000001"}},
		{"delete_local_project", "mcp__asana__delete_local_project", map[string]any{"project": deskGID}},
		{"a local task into an Asana project", "mcp__asana__move_task", map[string]any{"gid": deskGID, "project": "新居"}},
		{"a local task into an Asana section", "mcp__asana__move_task", map[string]any{"gid": deskGID, "section": "1209"}},
		{"an Asana task under a local one", "mcp__asana__set_parent", map[string]any{"gid": "1209", "parent": deskGID}},
		{"a local task under an Asana task", "mcp__asana__set_parent", map[string]any{"gid": deskGID, "parent": "1209"}},
		{"an Asana task made top-level", "mcp__asana__set_parent", map[string]any{"gid": "1209", "parent": ""}},
		{"a local project by name", "mcp__asana__update_project", map[string]any{"project": "作業メモ", "name": "x"}},
		{"another server name", "mcp__asagao__update_task", map[string]any{"gid": deskGID}},
		{"a tool of another server", "mcp__other__update_task", map[string]any{"gid": deskGID}},
		{"not an MCP tool", "Bash", map[string]any{"command": "rm -rf " + deskGID}},
	}
	for _, tc := range notAllowed {
		if out := runHook(t, hookInputJSON(t, tc.tool, tc.input)); out != "" {
			t.Errorf("%s: the hook said %q, want nothing", tc.name, out)
		}
	}
	for _, in := range []string{"", "not json", `{"tool_name": "mcp__asana__update_task", "tool_input": "desk:0123"}`} {
		if out := runHook(t, in); out != "" {
			t.Errorf("input %q: the hook said %q", in, out)
		}
	}
}

// --server names the registration: only its tools are allowed.
func TestHookAllowLocalOnlyServer(t *testing.T) {
	in := hookInputJSON(t, "mcp__asagao__delete_task", map[string]any{"gid": deskGID})
	if out := runHook(t, in, "--server", "asagao"); out == "" {
		t.Errorf("--server asagao does not allow mcp__asagao__delete_task")
	}
	if out := runHook(t, hookInputJSON(t, "mcp__asana__delete_task", map[string]any{"gid": deskGID}), "--server", "asagao"); out != "" {
		t.Errorf("--server asagao allows mcp__asana__delete_task: %q", out)
	}
}
