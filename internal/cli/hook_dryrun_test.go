package cli

import (
	"strings"
	"testing"
)

// Issue #189 (design.md 9 章の 4): the hook allows the dry runs of update_task and the 3
// comment tools (dry_run the JSON boolean true, no confirm) wherever they work, and
// nothing that a reader could take differently.
func TestHookAllowsDryRuns(t *testing.T) {
	in := func(tool, args string) string {
		return `{"tool_name":"mcp__asana__` + tool + `","tool_input":` + args + `}`
	}
	allowed := []string{
		in("update_task", `{"gid":"1","dry_run":true,"custom_fields":{"優先度":"高"}}`),
		in("update_task", `{"gid":"1","dry_run":true,"append_custom_fields":{"PR":"x"},"append_separator":"newline"}`),
		in("add_comment", `{"gid":"1","text":"x","dry_run":true}`),
		in("update_comment", `{"gid":"1","text":"x","dry_run":true}`),
		in("delete_comment", `{"gid":"1","dry_run":true}`),
		in("delete_comment", `{"gid":"desk:1","dry_run":true}`),
	}
	refused := []string{
		in("add_comment", `{"gid":"1","text":"x"}`),
		in("add_comment", `{"gid":"1","text":"x","dry_run":"true"}`),
		in("add_comment", `{"gid":"1","text":"x","dry_run":1}`),
		in("add_comment", `{"gid":"1","text":"x","dry_run":false}`),
		in("add_comment", `{"gid":"1","text":"x","dry_run":[true]}`),
		in("add_comment", `{"gid":"1","text":"x","dry_run":true,"confirm":"0123456789abcdef0123"}`),
		in("add_comment", `{"gid":"1","text":"x","dry_run":true,"confirm":""}`),
		in("add_comment", `{"gid":"1","text":"x","dry_run":true,"confirm":null}`),
		in("add_comment", `{"gid":"1","text":"x","dry_run":true,"Confirm":"0123456789abcdef0123"}`),
		in("add_comment", `{"gid":"1","text":"x","dry_run":true,"CONFIRM":"x"}`),
		in("add_comment", `{"gid":"1","text":"x","dry_run":true,"Dry_Run":false}`),
		in("add_comment", `{"gid":"1","text":"x","Dry_run":true}`),
		in("add_comment", `{"gid":"1","text":"x","dry_run":true,"dry_run":false}`),
		in("add_comment", `{"gid":"1","text":"x","dry_run":false,"dry_run":true}`),
		in("update_task", `{"gid":"1","dry_run":true,"confirm":"0123456789abcdef0123","custom_fields":{"優先度":"高"}}`),
		in("update_task", `{"gid":"1","dry_run":true,"custom_fields":{"優先度":"高","優先度":"低"}}`),
		in("update_comment", `{"gid":"1","text":"x","dry_run":true,"confirm":"t"}`),
		in("delete_comment", `{"gid":"1","dry_run":true,"confirm":"t"}`),
		// other tools, even with dry_run
		in("send_to_asana", `{"gid":"desk:1","dry_run":true}`),
		in("send_comment_to_asana", `{"gid":"desk:1","dry_run":true}`),
		in("send_to_github", `{"gid":"desk:1","dry_run":true}`),
		in("delete_task", `{"gid":"1","dry_run":true}`),
		in("create_task", `{"name":"x","dry_run":true}`),
		in("copy_to_local", `{"gid":"1","dry_run":true}`),
		in("delete_local_project", `{"project":"desk:1","dry_run":true}`),
		// another server, and the duplicated tool
		`{"tool_name":"mcp__other__add_comment","tool_input":{"gid":"1","text":"x","dry_run":true}}`,
		`{"tool_name":"mcp__asana__add_comment","tool_input":{"gid":"1","text":"x","dry_run":true},"tool_input":{"gid":"1","text":"x"}}`,
		`{"tool_name":"mcp__asana__add_comment","tool_input":{"gid":"1","text":"x","dry_run":true}} {"x":1}`,
	}
	for _, s := range allowed {
		if out := runHook(t, s); !strings.Contains(out, `"allow"`) {
			t.Errorf("not allowed: %s", s)
		}
	}
	for _, s := range refused {
		if out := runHook(t, s); out != "" {
			t.Errorf("allowed: %s", s)
		}
	}
}
