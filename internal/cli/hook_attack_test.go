package cli

import (
	"encoding/json"
	"strings"
	"testing"
)

// Attack tests for `asagao hook allow-local-only` (Issue #99, 4 章): nothing but a call of
// a listed tool on the desk is allowed, and the hook never fails or denies.

func TestHookAttackNeverAllows(t *testing.T) {
	huge := strings.Repeat("あ", 2<<20)
	cases := map[string]string{
		"empty":                    ``,
		"null":                     `null`,
		"array":                    `[]`,
		"string":                   `"x"`,
		"broken":                   `{"tool_name": "mcp__asana__update_task", "tool_input": {"gid": "desk:1"`,
		"tool_input null":          `{"tool_name":"mcp__asana__update_task","tool_input":null}`,
		"tool_input string":        `{"tool_name":"mcp__asana__update_task","tool_input":"desk:1"}`,
		"tool_input array":         `{"tool_name":"mcp__asana__update_task","tool_input":[{"gid":"desk:1"}]}`,
		"tool_input number":        `{"tool_name":"mcp__asana__update_task","tool_input":1}`,
		"no tool_input":            `{"tool_name":"mcp__asana__update_task"}`,
		"no tool_name":             `{"tool_input":{"gid":"desk:1"}}`,
		"tool_name number":         `{"tool_name":1,"tool_input":{"gid":"desk:1"}}`,
		"tool_name array":          `{"tool_name":["mcp__asana__update_task"],"tool_input":{"gid":"desk:1"}}`,
		"gid number":               `{"tool_name":"mcp__asana__update_task","tool_input":{"gid":1}}`,
		"gid array":                `{"tool_name":"mcp__asana__update_task","tool_input":{"gid":["desk:1"]}}`,
		"gid object":               `{"tool_name":"mcp__asana__update_task","tool_input":{"gid":{"x":"desk:1"}}}`,
		"gid Asana":                `{"tool_name":"mcp__asana__update_task","tool_input":{"gid":"1209000000000001"}}`,
		"gid upper":                `{"tool_name":"mcp__asana__update_task","tool_input":{"gid":"DESK:1"}}`,
		"gid leading space":        `{"tool_name":"mcp__asana__update_task","tool_input":{"gid":" desk:1"}}`,
		"gid newline":              `{"tool_name":"mcp__asana__update_task","tool_input":{"gid":"\ndesk:1"}}`,
		"gid fullwidth colon":      `{"tool_name":"mcp__asana__update_task","tool_input":{"gid":"desk：1"}}`,
		"gid zero width":           `{"tool_name":"mcp__asana__update_task","tool_input":{"gid":"​desk:1"}}`,
		"gid in notes only":        `{"tool_name":"mcp__asana__update_task","tool_input":{"gid":"1","notes":"desk:1"}}`,
		"gid key upper":            `{"tool_name":"mcp__asana__update_task","tool_input":{"GID":"desk:1"}}`,
		"gid key nested":           `{"tool_name":"mcp__asana__update_task","tool_input":{"x":{"gid":"desk:1"}}}`,
		"tool upper":               `{"tool_name":"mcp__asana__UPDATE_TASK","tool_input":{"gid":"desk:1"}}`,
		"tool prefix upper":        `{"tool_name":"MCP__asana__update_task","tool_input":{"gid":"desk:1"}}`,
		"tool single underscore":   `{"tool_name":"mcp_asana_update_task","tool_input":{"gid":"desk:1"}}`,
		"tool leading space":       `{"tool_name":" mcp__asana__update_task","tool_input":{"gid":"desk:1"}}`,
		"tool trailing space":      `{"tool_name":"mcp__asana__update_task ","tool_input":{"gid":"desk:1"}}`,
		"tool trailing newline":    `{"tool_name":"mcp__asana__update_task\n","tool_input":{"gid":"desk:1"}}`,
		"server upper":             `{"tool_name":"mcp__ASANA__update_task","tool_input":{"gid":"desk:1"}}`,
		"server prefixed":          `{"tool_name":"mcp__plugin_x_asana__update_task","tool_input":{"gid":"desk:1"}}`,
		"server suffixed":          `{"tool_name":"mcp__asana2__update_task","tool_input":{"gid":"desk:1"}}`,
		"double server":            `{"tool_name":"mcp__asana__asana__update_task","tool_input":{"gid":"desk:1"}}`,
		"tool suffixed":            `{"tool_name":"mcp__asana__update_task_x","tool_input":{"gid":"desk:1"}}`,
		"tool path":                `{"tool_name":"mcp__asana__../update_task","tool_input":{"gid":"desk:1"}}`,
		"no mcp prefix":            `{"tool_name":"asana__update_task","tool_input":{"gid":"desk:1"}}`,
		"bare tool":                `{"tool_name":"update_task","tool_input":{"gid":"desk:1"}}`,
		"send":                     `{"tool_name":"mcp__asana__send_to_asana","tool_input":{"gid":"desk:1","project":"p"}}`,
		"copy":                     `{"tool_name":"mcp__asana__copy_to_local","tool_input":{"gid":"desk:1"}}`,
		"delete project":           `{"tool_name":"mcp__asana__delete_local_project","tool_input":{"project":"desk:1"}}`,
		"get_task":                 `{"tool_name":"mcp__asana__get_task","tool_input":{"gid":"desk:1"}}`,
		"create_task plain":        `{"tool_name":"mcp__asana__create_task","tool_input":{"name":"desk:1","project":"desk:1"}}`,
		"create_task lo false":     `{"tool_name":"mcp__asana__create_task","tool_input":{"name":"x","local_only":false,"project":"desk:1"}}`,
		"create_task lo 1":         `{"tool_name":"mcp__asana__create_task","tool_input":{"name":"x","local_only":1}}`,
		"create_task lo null":      `{"tool_name":"mcp__asana__create_task","tool_input":{"name":"x","local_only":null}}`,
		"create_task parent asana": `{"tool_name":"mcp__asana__create_task","tool_input":{"name":"x","parent":"1209"}}`,
		"move into asana project":  `{"tool_name":"mcp__asana__move_task","tool_input":{"gid":"desk:1","project":"1209"}}`,
		"move into asana section":  `{"tool_name":"mcp__asana__move_task","tool_input":{"gid":"desk:1","section":"1209"}}`,
		"move project number":      `{"tool_name":"mcp__asana__move_task","tool_input":{"gid":"desk:1","project":5}}`,
		"move project false":       `{"tool_name":"mcp__asana__move_task","tool_input":{"gid":"desk:1","project":false}}`,
		"move project array":       `{"tool_name":"mcp__asana__move_task","tool_input":{"gid":"desk:1","project":["x"]}}`,
		"move project spaces":      `{"tool_name":"mcp__asana__move_task","tool_input":{"gid":"desk:1","project":" "}}`,
		"set_parent asana parent":  `{"tool_name":"mcp__asana__set_parent","tool_input":{"gid":"desk:1","parent":"1209"}}`,
		"set_parent parent num":    `{"tool_name":"mcp__asana__set_parent","tool_input":{"gid":"desk:1","parent":0}}`,
		"section asana project":    `{"tool_name":"mcp__asana__create_section","tool_input":{"project":"p1","name":"desk:1"}}`,
		"update_project name":      `{"tool_name":"mcp__asana__update_project","tool_input":{"project":"作業メモ"}}`,
		"huge":                     `{"tool_name":"mcp__asana__update_task","tool_input":{"gid":"1","notes":"` + huge + `","x":"desk:1"}}`,
		"huge before gid":          `{"pad":"` + huge + `","tool_name":"mcp__asana__update_task","tool_input":{"gid":"desk:1"}}`,
	}
	for name, in := range cases {
		if out := runHook(t, in); out != "" {
			t.Errorf("%s: the hook said %q, want nothing", name, out)
		}
	}
}

// The output is exactly Claude Code's allow form, and extra keys and other events do not
// change what is decided. A key given twice allows nothing (Issue #189: readers differ on
// which one counts).
func TestHookAttackAllowedForm(t *testing.T) {
	for _, in := range []string{
		`{"tool_name":"mcp__asana__update_task","tool_input":{"gid":"1","gid":"desk:1"}}`,
		`{"tool_name":"mcp__asana__update_task","tool_name":"mcp__asana__update_task","tool_input":{"gid":"desk:1"}}`,
	} {
		if out := runHook(t, in); out != "" {
			t.Errorf("%q: allowed: %q", in, out)
		}
	}
	ok := []string{
		`{"tool_name":"mcp__asana__update_task","tool_input":{"gid":"desk:1","x":"y"},"extra":[1,2]}`,
		`{"hook_event_name":"PostToolUse","tool_name":"mcp__asana__update_task","tool_input":{"gid":"desk:1"}}`,
		"  \n" + `{"tool_name":"mcp__asana__update_task","tool_input":{"gid":"desk:1"}}` + "\n\n",
	}
	for _, in := range ok {
		out := runHook(t, in)
		var raw map[string]map[string]any
		if err := json.Unmarshal([]byte(out), &raw); err != nil {
			t.Errorf("%q: output %q: %v", in, out, err)
			continue
		}
		h := raw["hookSpecificOutput"]
		if len(raw) != 1 || h["hookEventName"] != "PreToolUse" || h["permissionDecision"] != "allow" {
			t.Errorf("%q: output %q", in, out)
		}
		if strings.Count(strings.TrimSpace(out), "\n") != 0 {
			t.Errorf("the output is more than one line: %q", out)
		}
	}
	// A hook that decides nothing exits 0 with no output, never "deny" or "ask".
	if out := runHook(t, `{"tool_name":"mcp__asana__update_task","tool_input":{"gid":"1209"}}`); strings.Contains(out, "deny") || strings.Contains(out, "ask") {
		t.Errorf("output %q", out)
	}
}

// --server with an odd name does not widen what is allowed.
func TestHookAttackServerNames(t *testing.T) {
	for _, srv := range []string{"", "a__b", "ASANA", "asana__", "x y"} {
		for _, tool := range []string{"mcp__asana__delete_task", "mcp__" + srv + "__delete_task", "mcp____delete_task"} {
			in := hookInputJSON(t, tool, map[string]any{"gid": deskGID})
			args := []string{"--server", srv}
			out := runHook(t, in, args...)
			wantAllowed := srv != "" && tool == "mcp__"+srv+"__delete_task" || srv == "" && tool == "mcp__asana__delete_task"
			if (out != "") != wantAllowed {
				t.Errorf("--server %q tool %q: output %q, allowed want %v", srv, tool, out, wantAllowed)
			}
		}
	}
}
