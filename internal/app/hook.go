package app

import (
	"strings"

	"github.com/amasok/asagao/internal/domain/gid"
)

// What `asagao hook allow-local-only` decides (design.md 3 章 "許可の設定"): Claude Code
// asks before every call of an MCP tool unless it is allowed by name, and a tool's name
// cannot tell a write to the desk from one to Asana. The hook allows the calls of the
// tools that have a LocalOnlyRule (the MCP server keeps them, by its tools' names) whose
// fixed arguments, by prefix, make them work on the desk only. A tool without a rule
// (send_to_asana, copy_to_local, delete_local_project, and any tool added later until it
// is given one) is never allowed, whatever its arguments: the user is asked as usual.
// Nothing else of the input is looked at (a "desk:" in a task's notes allows nothing).

// DefaultHookServer is the name the MCP server is registered under in the docs
// (`claude mcp add asana -- asagao mcp`).
const DefaultHookServer = "asana"

// LocalOnlyRule is what makes a call of one tool work on the desk only: Flag set to true,
// or every argument of Desk a desk gid and every argument of DeskOrAbsent left out (or
// empty) or a desk gid.
type LocalOnlyRule struct {
	Flag         string
	Desk         []string
	DeskOrAbsent []string
	// Always: every call works on the desk only (a tool that never reaches Asana).
	Always bool
}

// allows reports whether the call with input works on the desk only.
func (r LocalOnlyRule) allows(in map[string]any) bool {
	if r.Always {
		return true
	}
	if r.Flag != "" && in[r.Flag] == true {
		return true
	}
	if len(r.Desk) == 0 {
		return false
	}
	for _, k := range r.Desk {
		if !deskArg(in, k) {
			return false
		}
	}
	for _, k := range r.DeskOrAbsent {
		if !absentOrDesk(in, k) {
			return false
		}
	}
	return true
}

// AllowLocalOnlyCall reports whether the call of toolName (as Claude Code names it,
// "mcp__<server>__<tool>") with input works on the desk only by the tool's rule in rules,
// so that the hook may allow it without asking. server is the name the MCP server is
// registered under ("" is DefaultHookServer).
func AllowLocalOnlyCall(rules map[string]LocalOnlyRule, server, toolName string, input map[string]any) bool {
	if server == "" {
		server = DefaultHookServer
	}
	tool, ok := strings.CutPrefix(toolName, "mcp__"+server+"__")
	if !ok || input == nil {
		return false
	}
	rule, ok := rules[tool]
	return ok && rule.allows(input)
}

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
