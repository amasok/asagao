package mcpserver

import (
	"context"
	"reflect"
	"slices"
	"sort"
	"strconv"
	"strings"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/amasok/asagao/internal/app"
	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/readmodel"
	"github.com/amasok/asagao/internal/termsafe"
)

// `asagao mcp --allow-write` (Issue #188, openspec/changes/write-allow/design.md): the
// server lets an agent write only what the user allowed when it started. The tools left
// out are not listed (New removes them) and refused by name (receive); update_task can be
// narrowed to some of its arguments and, for custom_fields / append_custom_fields, to some
// fields.

// writeTools are the tools that write (Asana, GitHub, the outbox, the local-only data).
// A tool here that --allow-write does not allow is not listed and is refused by name.
// Every write tool MUST also be hidden by --read-only (registered under !ReadOnly): the
// test that keeps this list right compares the tools registered without --read-only with
// those registered with it, so a write tool --read-only shows would slip past it.
var writeTools = map[string]bool{
	"create_task": true, "update_task": true, "move_task": true, "delete_task": true, "set_parent": true,
	"duplicate_task": true, "rename_section": true, "create_section": true, "move_section": true,
	"delete_section": true, "update_tag": true, "delete_tag": true, "update_project_custom_fields": true,
	"add_time_entry": true, "update_time_entry": true, "delete_time_entry": true,
	"upload_attachment": true, "delete_attachment": true, "create_status_update": true,
	"create_project": true, "update_project": true, "update_project_brief": true, "duplicate_project": true,
	"create_task_from_template": true, "create_project_from_template": true, "resolve_outbox": true,
	"add_comment": true, "update_comment": true, "delete_comment": true,
	"send_to_asana": true, "copy_to_local": true, "delete_local_project": true,
	"add_local_comment": true, "send_comment_to_asana": true, "send_to_github": true,
	"link_pull_request": true, "unlink_pull_request": true, "mark_notifications": true,
}

// updateTaskAlways are the arguments of update_task any allowance of it brings: they
// name the task or say how to write, not what changes.
var updateTaskAlways = []string{"gid", "dry_run", "confirm"}

// fieldArgs are the arguments of update_task that take fields after "=".
var fieldArgs = []string{"custom_fields", "append_custom_fields"}

// updateTaskArgs are the arguments of update_task (the json names of UpdateTaskInput, in
// its order), so that one added later is known without being listed again.
func updateTaskArgs() []string {
	t := reflect.TypeFor[UpdateTaskInput]()
	out := make([]string, 0, t.NumField())
	for i := range t.NumField() {
		name, _, _ := strings.Cut(t.Field(i).Tag.Get("json"), ",")
		if name != "" && name != "-" {
			out = append(out, name)
		}
	}
	return out
}

// WriteAllow is what `--allow-write` allows: whole tools, and update_task's arguments
// (with their fields). nil allows every write (no --allow-write).
type WriteAllow struct {
	tools map[string]bool // allowed whole
	// args are update_task's arguments allowed (when update_task is not allowed whole)
	args map[string]*fieldAllow
}

// fieldAllow is one argument of update_task allowed: any field, or those named.
type fieldAllow struct {
	any    bool
	fields []string // as written (trimmed), "gh:" names GitHub items' fields
}

// ParseAllowWrite reads the values of --allow-write (design.md 2): <tool>,
// update_task:<argument> or update_task:<argument>=<field>,<field>. Every value is checked
// before the server starts; the first wrong one is the error (none: nil, every write).
func ParseAllowWrite(values []string) (*WriteAllow, error) {
	if len(values) == 0 {
		return nil, nil
	}
	a := &WriteAllow{tools: map[string]bool{}, args: map[string]*fieldAllow{}}
	sepFrom, missingFrom := "", ""
	for _, raw := range values {
		v := strings.TrimSpace(raw)
		if v == "" {
			return nil, i18n.Errorf(tErrAllowEmpty, raw)
		}
		tool, rest, hasArg := strings.Cut(v, ":")
		tool = strings.TrimSpace(tool)
		if err := checkAllowTool(raw, tool); err != nil {
			return nil, err
		}
		if !hasArg {
			a.tools[tool] = true
			continue
		}
		if tool != "update_task" {
			return nil, i18n.Errorf(tErrAllowArgsUpdateOnly, raw, tool, tool)
		}
		arg, fields, hasFields := strings.Cut(rest, "=")
		arg = strings.TrimSpace(arg)
		if arg == "" {
			return nil, i18n.Errorf(tErrAllowEmptyArg, raw)
		}
		if slices.Contains(updateTaskAlways, arg) {
			return nil, i18n.Errorf(tErrAllowAlways, raw)
		}
		if !slices.Contains(updateTaskArgs(), arg) {
			return nil, i18n.Errorf(tErrAllowUnknownArg, raw, arg, strings.Join(allowableArgs(), ", "))
		}
		f := a.args[arg]
		if f == nil {
			f = &fieldAllow{}
			a.args[arg] = f
		}
		switch arg {
		case "append_separator":
			sepFrom = raw
		case "add_missing_options":
			missingFrom = raw
		}
		if !hasFields {
			f.any = true
			continue
		}
		if !slices.Contains(fieldArgs, arg) {
			return nil, i18n.Errorf(tErrAllowNoFields, raw)
		}
		if strings.TrimSpace(fields) == "" {
			return nil, i18n.Errorf(tErrAllowEmptyFields, raw)
		}
		for _, name := range strings.Split(fields, ",") {
			name = strings.TrimSpace(name)
			gh, isGH := cutGH(name)
			if isGH {
				if arg != "custom_fields" {
					return nil, i18n.Errorf(tErrAllowGitHubOnly, raw)
				}
				name = "gh:" + gh
			}
			if name == "" || isGH && gh == "" {
				return nil, i18n.Errorf(tErrAllowEmptyField, raw)
			}
			if !slices.Contains(f.fields, name) {
				f.fields = append(f.fields, name)
			}
		}
	}
	if !a.tools["update_task"] {
		if sepFrom != "" && a.args["append_custom_fields"] == nil {
			return nil, i18n.Errorf(tErrAllowSeparatorAlone, sepFrom)
		}
		if missingFrom != "" && a.args["custom_fields"] == nil {
			return nil, i18n.Errorf(tErrAllowMissingAlone, missingFrom)
		}
	}
	return a, nil
}

// cutGH is name without a "gh:" before it (any case), and whether it had one.
func cutGH(name string) (string, bool) {
	if len(name) >= 3 && strings.EqualFold(name[:3], "gh:") {
		return strings.TrimSpace(name[3:]), true
	}
	return name, false
}

// checkAllowTool refuses a tool that is not a write tool (raw is the value as given).
func checkAllowTool(raw, tool string) error {
	switch {
	case tool == "":
		return i18n.Errorf(tErrAllowEmpty, raw)
	case writeTools[tool]:
		return nil
	case tool == "sync":
		return i18n.Errorf(tErrAllowSync, raw)
	case readTools[tool]:
		return i18n.Errorf(tErrAllowRead, raw)
	}
	names := slices.Sorted(func(yield func(string) bool) {
		for n := range writeTools {
			if !yield(n) {
				return
			}
		}
	})
	return i18n.Errorf(tErrAllowNotWrite, raw, strings.Join(names, ", "), len(names))
}

// allowableArgs are the arguments of update_task --allow-write may name.
func allowableArgs() []string {
	return slices.DeleteFunc(updateTaskArgs(), func(a string) bool { return slices.Contains(updateTaskAlways, a) })
}

// readTools are the tools the read-only server registers, sync aside: only to say why
// --allow-write does not take one (a test keeps it right).
var readTools = map[string]bool{
	"list_tasks": true, "search_tasks": true, "get_task": true, "get_local_thread": true, "get_attachment": true,
	"list_projects": true, "list_users": true, "get_project": true, "get_project_brief": true,
	"list_my_sections": true, "list_tags": true, "sync_status": true, "get_pull_request_reviews": true,
	"list_inbox": true, "list_goals": true, "get_goal": true, "list_portfolios": true, "get_portfolio": true,
	"list_saved_searches": true, "run_saved_search": true, "get_context": true, "list_time_entries": true,
	"list_task_templates": true, "list_project_templates": true,
}

// AllowsTool reports whether a allows a call of the write tool name at all (update_task:
// some of its arguments are enough). A nil a allows every write.
func (a *WriteAllow) AllowsTool(name string) bool {
	if a == nil {
		return true
	}
	return a.tools[name] || name == "update_task" && len(a.args) > 0
}

// refusedTools are the tools of writeTools a does not allow, sorted.
func (a *WriteAllow) refusedTools() []string {
	var out []string
	for n := range writeTools {
		if !a.AllowsTool(n) {
			out = append(out, n)
		}
	}
	sort.Strings(out)
	return out
}

// Summary is what a allows in one line, in l (instructions, errors): the tools, and
// update_task's arguments with their fields (quoted, made safe for a terminal).
func (a *WriteAllow) Summary(l i18n.Lang) string {
	if a == nil {
		return ""
	}
	var tools []string
	for n := range a.tools {
		tools = append(tools, n)
	}
	if !a.tools["update_task"] && len(a.args) > 0 {
		tools = append(tools, "update_task")
	}
	sort.Strings(tools)
	for i, n := range tools {
		if n == "update_task" && !a.tools[n] {
			tools[i] = n + " (" + a.argsSummary(l) + ")"
		}
	}
	return strings.Join(tools, tAllowListSep.In(l))
}

// argsSummary is update_task's arguments allowed, in UpdateTaskInput's order.
func (a *WriteAllow) argsSummary(l i18n.Lang) string {
	var parts []string
	for _, arg := range updateTaskArgs() {
		f := a.args[arg]
		if f == nil {
			continue
		}
		if f.any || len(f.fields) == 0 {
			parts = append(parts, arg)
			continue
		}
		names := make([]string, len(f.fields))
		for i, n := range f.fields {
			names[i] = strconv.Quote(termsafe.String(n))
		}
		parts = append(parts, arg+": "+strings.Join(names, tAllowFieldSep.In(l)))
	}
	return strings.Join(parts, tAllowArgSep.In(l))
}

// fieldNames are the fields a names (with "gh:" for GitHub items' fields), each once, in
// the order given.
func (a *WriteAllow) fieldNames() []string {
	if a == nil {
		return nil
	}
	var out []string
	for _, arg := range fieldArgs {
		if f := a.args[arg]; f != nil {
			for _, n := range f.fields {
				if !slices.Contains(out, n) {
					out = append(out, n)
				}
			}
		}
	}
	return out
}

// UnknownAllowedFields are the fields --allow-write names that no field of the cache has as
// its gid or name (ignoring case and spaces around): likely a mistake, said when the
// server starts (design.md 2.4). The cache may lack a field the user meant, so it is only
// a warning.
func (s *Server) UnknownAllowedFields(ctx context.Context) ([]string, error) {
	names := s.AllowWrite.fieldNames()
	if len(names) == 0 {
		return nil, nil
	}
	asana, github, err := s.query().KnownFields(ctx)
	if err != nil {
		return nil, err
	}
	known := func(list []readmodel.FieldName, name string) bool {
		name = strings.TrimSpace(name)
		return slices.ContainsFunc(list, func(f readmodel.FieldName) bool {
			return f.GID == name || strings.EqualFold(strings.TrimSpace(f.Name), name)
		})
	}
	var out []string
	for _, n := range names {
		if gh, isGH := cutGH(n); isGH && !known(github, gh) || !isGH && !known(asana, n) {
			out = append(out, n)
		}
	}
	return out, nil
}

// WriteNotAllowedError is a write --allow-write does not allow (design.md 4): nothing was
// written. It is app.ErrWriteNotAllowed (RefusalCode: not_allowed).
type WriteNotAllowedError struct {
	Tool  string
	Allow *WriteAllow
}

func (e *WriteNotAllowedError) Error() string { return e.Localize(i18n.Default()) }

// Localize writes the refusal in l.
func (e *WriteNotAllowedError) Localize(l i18n.Lang) string {
	return tErrWriteNotAllowed.F(l, e.Tool, e.Allow.Summary(l))
}

func (e *WriteNotAllowedError) Unwrap() error { return app.ErrWriteNotAllowed }

// checkUpdateArgs refuses a call of update_task with an argument a does not allow
// (design.md 3.2). Until its arguments and fields are checked (write-allow stage 2), an
// update_task narrowed to some arguments is refused whole: closed, not open.
func (a *WriteAllow) checkUpdateArgs(_ UpdateTaskInput) error {
	if a == nil || a.tools["update_task"] {
		return nil
	}
	return &WriteNotAllowedError{Tool: "update_task", Allow: a}
}

// refuseNotAllowed is the answer to a call of a write tool --allow-write does not allow
// (design.md 3.1, 4.1), before the SDK would say it does not know the tool: nothing is
// written, and a write to Asana or GitHub gets its refused line (design.md 10). nil: the
// call goes on.
func (s *Server) refuseNotAllowed(ctx context.Context, call *mcp.CallToolRequest) *mcp.CallToolResult {
	if s.AllowWrite == nil || call.Params == nil {
		return nil
	}
	tool := call.Params.Name
	if !writeTools[tool] || s.AllowWrite.AllowsTool(tool) {
		return nil
	}
	err := &WriteNotAllowedError{Tool: tool, Allow: s.AllowWrite}
	notes := &auditNotes{}
	ctx = s.auditCall(ctx, tool, notes)
	text := err.Localize(s.Lang)
	if note := s.auditDone(ctx, tool, call, nil, err, notes); note != "" {
		text += "\n" + note
	}
	return &mcp.CallToolResult{IsError: true, Content: []mcp.Content{&mcp.TextContent{Text: text}}}
}

// allowInstructions is the paragraph the instructions end with on a server started with
// --allow-write (design.md 3.5), in English as the instructions are.
func (a *WriteAllow) allowInstructions() string {
	if a == nil {
		return ""
	}
	return "\n- This server allows only these writes (set when it was started; tools cannot change them):\n  " +
		a.Summary(i18n.En) + ". Other writes are refused."
}
