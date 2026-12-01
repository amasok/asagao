package app

import (
	"slices"
	"strings"

	"github.com/amasok/asagao/internal/domain/gid"
)

// What `asagao hook allow-local-only` decides (design.md 3 章 "許可の設定"): Claude Code
// asks before every call of an MCP tool unless it is allowed by name, and a tool's name
// cannot tell a write to the desk from one to Asana. The hook allows the calls of the
// tools listed here whose fixed arguments, by prefix, make them work on the desk only. A
// tool not listed (send_to_asana, copy_to_local, delete_local_project, and any tool added
// later until it is listed) is never allowed, whatever its arguments: the user is asked
// as usual. Nothing else of the input is looked at (a "desk:" in a task's notes allows
// nothing).

// DefaultHookServer is the name the MCP server is registered under in the docs
// (`claude mcp add asana -- asagao mcp`).
const DefaultHookServer = "asana"

// localOnlyRules are the tools the hook may allow, each with what makes a call local-only.
var localOnlyRules = map[string]func(in map[string]any) bool{
	"create_task": func(in map[string]any) bool {
		return in["local_only"] == true || deskArg(in, "parent")
	},
	"update_task":    deskGID,
	"delete_task":    deskGID,
	"add_comment":    deskGID,
	"update_comment": deskGID,
	"delete_comment": deskGID,
	"move_task": func(in map[string]any) bool {
		return deskArg(in, "gid") && absentOrDesk(in, "project") && absentOrDesk(in, "section")
	},
	"set_parent": func(in map[string]any) bool { // under a desk task, or top-level on the desk
		return deskArg(in, "gid") && absentOrDesk(in, "parent")
	},
	"create_section": deskProject,
	"rename_section": deskProject,
	"move_section":   deskProject,
	"delete_section": deskProject,
	"update_project": deskProject,
}

// LocalOnlyHookTools lists the tools the hook may allow, sorted.
func LocalOnlyHookTools() []string {
	out := make([]string, 0, len(localOnlyRules))
	for name := range localOnlyRules {
		out = append(out, name)
	}
	slices.Sort(out)
	return out
}

// AllowLocalOnlyCall reports whether the call of toolName (as Claude Code names it,
// "mcp__<server>__<tool>") with input works on the desk only, so that the hook may allow
// it without asking. server is the name the MCP server is registered under ("" is
// DefaultHookServer).
func AllowLocalOnlyCall(server, toolName string, input map[string]any) bool {
	if server == "" {
		server = DefaultHookServer
	}
	tool, ok := strings.CutPrefix(toolName, "mcp__"+server+"__")
	if !ok || input == nil {
		return false
	}
	rule, ok := localOnlyRules[tool]
	return ok && rule(input)
}

func deskGID(in map[string]any) bool     { return deskArg(in, "gid") }
func deskProject(in map[string]any) bool { return deskArg(in, "project") }

// deskArg reports whether argument key is a string that starts with the desk prefix.
func deskArg(in map[string]any, key string) bool {
	s, ok := in[key].(string)
	return ok && strings.HasPrefix(s, gid.DeskPrefix)
}

// absentOrDesk reports whether argument key is not given (or empty), or is a desk gid.
func absentOrDesk(in map[string]any, key string) bool {
	v, ok := in[key]
	if !ok || v == nil || v == "" {
		return true
	}
	return deskArg(in, key)
}
