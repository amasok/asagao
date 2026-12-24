package mcpserver

import (
	"context"
	"maps"
	"slices"
	"strings"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/readmodel"
)

// The groups of the tools (Issue #314, openspec/changes/archive/2026-12-21-mcp-tool-groups/design.md 1, 2):
// every tool is in exactly one group, and `asagao mcp` lists only the groups (and tools)
// --tools or [mcp] tools names; core alone by default. A tool not listed is refused by
// name (refuseNotListed).

// groupOrder are the groups, in the order they are said in (errors, the help, docs/mcp.md).
// Which tool is in which: toolSpec.Group (toolspec.go).
var groupOrder = []string{"core", "project", "local", "template", "time", "tag", "view", "agent_chat", "inbox",
	"attachment", "comment_edit", "github", "outbox", "goal", "watch"}

// allTools is the value of --tools that lists every group.
const allTools = "all"

// retiredTools are the tools that were removed, with what to use instead (design.md 3.4):
// --tools refuses their names, and a call of one is answered with the text.
var retiredTools = map[string]i18n.Text{
	"get_project_brief": tRetiredGetProjectBrief,
}

// isRetired reports whether tool is a removed tool's name.
func isRetired(tool string) bool {
	_, ok := retiredTools[tool]
	return ok
}

// ToolGroup is the group of the tool by its internal name ("" for none).
func ToolGroup(tool string) string { return toolGroups[tool] }

// ToolSet is the tools `asagao mcp` lists (--tools or [mcp] tools, Issue #314). A nil
// *ToolSet lists every tool.
type ToolSet struct {
	groups map[string]bool // named (all: every group)
	tools  map[string]bool // listed
}

// ParseToolSet reads the values of --tools (design.md 2.1, 2.2): group names, tools'
// internal names and all, each value possibly several joined by ",". Empty, unknown or
// removed names are errors.
func ParseToolSet(values []string) (*ToolSet, error) { return parseToolSet("--tools", values) }

// ParseToolSetConfig is ParseToolSet for [mcp] tools of config.toml: an empty list is an
// error (a server with no tools cannot be used).
func ParseToolSetConfig(values []string) (*ToolSet, error) {
	if len(values) == 0 {
		return nil, i18n.Errorf(tErrToolsConfigEmpty)
	}
	return parseToolSet("[mcp] tools", values)
}

func parseToolSet(from string, values []string) (*ToolSet, error) {
	if len(values) == 0 {
		return nil, i18n.Errorf(tErrToolsEmpty, from)
	}
	t := &ToolSet{groups: map[string]bool{}, tools: map[string]bool{}}
	for _, raw := range values {
		for _, v := range strings.Split(raw, ",") {
			v = strings.TrimSpace(v)
			switch {
			case v == "":
				return nil, i18n.Errorf(tErrToolsEmpty, from)
			case v == allTools:
				for _, g := range groupOrder {
					t.groups[g] = true
				}
			case slices.Contains(groupOrder, v):
				t.groups[v] = true
			case toolGroups[v] != "":
				t.tools[v] = true
			case isRetired(v):
				return nil, i18n.Errorf(tErrToolsRetired, v)
			default:
				return nil, i18n.Errorf(tErrToolsUnknown, from, v, strings.Join(groupOrder, ", "))
			}
		}
	}
	for tool, g := range toolGroups {
		if t.groups[g] {
			t.tools[tool] = true
		}
	}
	return t, nil
}

// Lists reports whether t lists the tool (its internal name). A nil t lists every tool.
func (t *ToolSet) Lists(tool string) bool {
	return t == nil || t.tools[tool]
}

// listsGroup reports whether t lists any tool of the group g (a tool named alone, or
// added by --allow-write, counts): the instructions then say g's paragraph. A nil t lists
// every group.
func (t *ToolSet) listsGroup(g string) bool {
	if t == nil || t.groups[g] {
		return true
	}
	for tool := range t.tools {
		if toolGroups[tool] == g {
			return true
		}
	}
	return false
}

// MissingCore are the core tools t does not list, those most missed (list_tasks,
// update_task) first, then sorted; none when it lists them all, by the group's name, all,
// each one's or --allow-write.
func (t *ToolSet) MissingCore() []string {
	first := []string{"list_tasks", "update_task"}
	var out, rest []string
	for _, n := range first {
		if !t.Lists(n) {
			out = append(out, n)
		}
	}
	for n, g := range toolGroups {
		if g == "core" && !t.Lists(n) && !slices.Contains(first, n) {
			rest = append(rest, n)
		}
	}
	slices.Sort(rest)
	return append(out, rest...)
}

// AddAllowed lists the write tools a allows by name (--allow-write) whatever their group
// (design.md 3.2), and returns those it added, sorted. A nil a (every write) adds none.
func (t *ToolSet) AddAllowed(a *WriteAllow) []string {
	if t == nil || a == nil {
		return nil
	}
	var added []string
	for _, n := range slices.Sorted(maps.Keys(writeTools)) {
		if a.AllowsTool(n) && !t.tools[n] {
			t.tools[n] = true
			added = append(added, n)
		}
	}
	return added
}

// ToolNotListedError is a call of a tool the server registered but does not list (its
// group is not enabled, design.md 3.1): nothing was done. It is readmodel.ErrToolNotListed
// (RefusalCode: tool_not_listed).
type ToolNotListedError struct{ Tool, Group string }

func (e *ToolNotListedError) Error() string { return e.Localize(i18n.Default()) }

// Localize is the error in l.
func (e *ToolNotListedError) Localize(l i18n.Lang) string {
	return tErrToolNotListed.F(l, e.Tool, e.Group)
}

func (e *ToolNotListedError) Unwrap() error { return readmodel.ErrToolNotListed }

// RetiredToolError is a call of a tool that was removed (retiredTools).
type RetiredToolError struct{ Tool string }

func (e *RetiredToolError) Error() string { return e.Localize(i18n.Default()) }

// Localize is the error in l.
func (e *RetiredToolError) Localize(l i18n.Lang) string { return retiredTools[e.Tool].In(l) }

// refuseNotListed is the answer to a call of a tool the server registered but does not
// list (design.md 3.1), or of a removed one: nothing is done, and a write to Asana or
// GitHub gets its refused line (reason.code tool_not_listed). It comes after the other
// refusals (design.md 3.2). nil: the call goes on.
func (s *Server) refuseNotListed(ctx context.Context, call *mcp.CallToolRequest) *mcp.CallToolResult {
	if call.Params == nil {
		return nil
	}
	tool := call.Params.Name
	if isRetired(tool) {
		err := &RetiredToolError{Tool: tool}
		return &mcp.CallToolResult{IsError: true, Content: []mcp.Content{&mcp.TextContent{Text: err.Localize(s.Lang)}}}
	}
	if s.Tools.Lists(tool) || !slices.Contains(s.registered, tool) {
		return nil
	}
	err := &ToolNotListedError{Tool: tool, Group: toolGroups[tool]}
	notes := &auditNotes{}
	ctx = s.auditCall(ctx, tool, s.Lane, notes)
	text := err.Localize(s.Lang)
	if note := s.auditDone(ctx, tool, call, nil, err, notes); note != "" {
		text += "\n" + note
	}
	return &mcp.CallToolResult{IsError: true, Content: []mcp.Content{&mcp.TextContent{Text: text}}}
}

var (
	tErrToolsEmpty       = i18n.New("%s に組の名前を書いてください", "%s: write the name of a group")
	tErrToolsConfigEmpty = i18n.New("[mcp] tools が空です。組の名前を書いてください (全部なら [\"all\"])", "[mcp] tools is empty: write the name of a group ([\"all\"] for every tool)")
	tErrToolsUnknown     = i18n.New("%s の %q を知りません。組: %s。all で全部", "%s: unknown name %q. Groups: %s; all lists every tool")
	tErrToolsRetired     = i18n.New("%s は get_project にまとめました (brief)", "%s was merged into get_project (brief)")
	tErrToolNotListed    = i18n.New(
		"%[1]s はこのサーバーにありません (組 %[2]q を出していません)。何もしていません。必要なら、asagao mcp --tools (か config.toml の [mcp] tools) に %[2]q を足してサーバーを起動し直すよう、利用者に頼んでください。設定を自分で変えないでください。",
		"%[1]s is not on this server: its group %[2]q is not enabled. Nothing was done. If the user needs it, ask the user to add %[2]q to asagao mcp --tools (or [mcp] tools in config.toml) and restart the server; do not change the settings yourself.")
	tRetiredGetProjectBrief = i18n.New(
		"get_project_brief は get_project にまとめました。get_project の brief (brief.state・brief.title・brief.markdown) を読んでください。",
		"get_project_brief was merged into get_project: read its brief (brief.state, brief.title, brief.markdown).")
)
