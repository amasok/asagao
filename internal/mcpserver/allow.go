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

// `asagao mcp --allow-write` (Issue #188, openspec/changes/archive/2026-12-08-write-allow/design.md): the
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
	"save_view": true, "rename_view": true, "delete_view": true, // views.toml (Issue #242)
	"apply_agent_chat_proposals": true,                               // the desk, from a saved conversation's proposals (Issue #262)
	"take_agent_request":         true, "answer_agent_request": true, // a conversation on this computer (Issue #361)
	// Issue #294: allowed by its own name only (not by the five tools it makes, nor all of
	// them); each of its writes is checked as that tool (batchAllow)
	"write_batch": true,
}

// pullOnlyHidden are the write tools `asagao mcp --pull-only` hides (Issue #272, design.md
// 3.2): they write Asana at once, not through the outbox, so the app layer refuses them
// (readmodel.ErrPullOnly). They are not listed and are refused by name, writing nothing.
var pullOnlyHidden = map[string]bool{
	"create_task_from_template": true, "create_project_from_template": true, "duplicate_project": true,
}

// approvalHidden are the write tools a server whose writes waited for approval when it
// started does not list (Issue #314, design.md 4): with approvals required they are
// refused whatever their arguments (resolve_outbox: app.RefuseWhenApproving; the others
// write Asana at once, approval.ErrDirect). They are refused by name, writing nothing.
var approvalHidden = map[string]bool{
	"resolve_outbox": true, "create_task_from_template": true, "create_project_from_template": true,
	"duplicate_project": true,
}

// refuseApprovalHidden is the answer to a call of a tool approvalHidden hides, by name
// (design.md 4): the refusal the tool itself gives with approvals required, without
// calling it, and its refused line as then. When the writes no longer wait for approval,
// it adds that restarting the server lists the tool. nil: the call goes on.
func (s *Server) refuseApprovalHidden(ctx context.Context, call *mcp.CallToolRequest) *mcp.CallToolResult {
	// a tool not registered (the plan's) stays unknown to the SDK, as before
	if !s.approvalNoted || call.Params == nil || !approvalHidden[call.Params.Name] || !slices.Contains(s.registered, call.Params.Name) {
		return nil
	}
	tool := call.Params.Name
	err := app.ErrApprovalDirect
	if tool == "resolve_outbox" {
		err = app.ErrApprovalRequired
	}
	notes := &auditNotes{}
	ctx = s.auditCall(ctx, tool, s.Lane, notes)
	text := localize(s.Lang, err).Error()
	if !s.approvalRequired() {
		text += " " + tNoteApprovalNoLonger.In(s.Lang)
	}
	if _, remote := remoteWriteTools[tool]; !remote {
		// resolve_outbox: auditDone writes no line for it (as its --pull-only refusal)
		s.refused(ctx, tool, "", call, err, nil)
	}
	if note := s.auditDone(ctx, tool, call, nil, err, notes); note != "" {
		text += "\n" + note
	}
	return &mcp.CallToolResult{IsError: true, Content: []mcp.Content{&mcp.TextContent{Text: text}}}
}

var tNoteApprovalNoLonger = i18n.New("(承認必須でなくなったので、サーバーを起動し直すと出ます)",
	"(Writes no longer require approval: restarting the server lists this tool.)")

// PullOnlyError is a call of a tool --pull-only hides (pullOnlyHidden): nothing was
// written. It is readmodel.ErrPullOnly (RefusalCode: pull_only).
type PullOnlyError struct{ Tool string }

func (e *PullOnlyError) Error() string { return e.Localize(i18n.Default()) }

// Localize is the error in l.
func (e *PullOnlyError) Localize(l i18n.Lang) string { return tErrPullOnlyHidden.F(l, e.Tool) }

func (e *PullOnlyError) Unwrap() error { return readmodel.ErrPullOnly }

// PullOnlyDropError is resolve_outbox's discard or keep_remote on a --pull-only server:
// they would drop a queued change (maybe the user's) unsent, so the user decides them.
// Nothing was changed. It is readmodel.ErrPullOnly (RefusalCode: pull_only).
type PullOnlyDropError struct{ Action app.ResolveAction }

func (e *PullOnlyDropError) Error() string { return e.Localize(i18n.Default()) }

// Localize writes the error in l.
func (e *PullOnlyDropError) Localize(l i18n.Lang) string { return tErrPullOnlyDrop.F(l, e.Action) }

func (e *PullOnlyDropError) Unwrap() error { return readmodel.ErrPullOnly }

// CheckPullOnlyAllow refuses --allow-write values that name a tool --pull-only hides
// (values as given): allowed, it still could not be used (design.md 3.1).
func CheckPullOnlyAllow(values []string) error {
	for _, raw := range values {
		tool, _, _ := strings.Cut(strings.TrimSpace(raw), ":")
		if tool = strings.TrimSpace(tool); pullOnlyHidden[tool] {
			return i18n.Errorf(tErrAllowPullOnlyHidden, raw, tool)
		}
	}
	return nil
}

// refusePullOnly is the answer to a call of a tool --pull-only hides, by name (design.md
// 3.2): nothing is written, and its refused line has reason.code pull_only. nil: the call
// goes on.
func (s *Server) refusePullOnly(ctx context.Context, call *mcp.CallToolRequest) *mcp.CallToolResult {
	if !s.PullOnly || s.ReadOnly || call.Params == nil || !pullOnlyHidden[call.Params.Name] {
		return nil
	}
	tool := call.Params.Name
	err := &PullOnlyError{Tool: tool}
	notes := &auditNotes{}
	ctx = s.auditCall(ctx, tool, s.Lane, notes)
	text := err.Localize(s.Lang)
	if note := s.auditDone(ctx, tool, call, nil, err, notes); note != "" {
		text += "\n" + note
	}
	return &mcp.CallToolResult{IsError: true, Content: []mcp.Content{&mcp.TextContent{Text: text}}}
}

// updateTaskAlways are the arguments of update_task any allowance of it brings: they
// name the task or say how to write, not what changes (lane, Issue #303: the approval's
// label, which addTool takes).
var updateTaskAlways = []string{"gid", "dry_run", "confirm", laneArg}

// updateTaskLocalOnly are the arguments of update_task written on this computer only
// (Issue #313, design.md 3.2): never sent, so any allowance of update_task brings them too,
// and --allow-write does not name them.
var updateTaskLocalOnly = []string{"add_local_projects", "remove_local_projects"}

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
		if slices.Contains(updateTaskLocalOnly, arg) {
			return nil, i18n.Errorf(tErrAllowLocalOnly, raw)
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
	return slices.DeleteFunc(updateTaskArgs(), func(a string) bool {
		return slices.Contains(updateTaskAlways, a) || slices.Contains(updateTaskLocalOnly, a)
	})
}

// readTools are the tools the read-only server registers, sync aside: only to say why
// --allow-write does not take one (a test keeps it right).
var readTools = map[string]bool{
	"list_tasks": true, "search_tasks": true, "get_task": true, "get_local_thread": true, "get_attachment": true,
	"list_projects": true, "list_users": true, "get_project": true,
	"list_my_sections": true, "list_tags": true, "sync_status": true, "get_pull_request_reviews": true, "list_pull_request_links": true,
	"list_inbox": true, "list_goals": true, "get_goal": true, "list_portfolios": true, "get_portfolio": true,
	"list_saved_searches": true, "run_saved_search": true, "get_context": true, "list_time_entries": true,
	"list_task_templates": true, "list_project_templates": true, "list_approvals": true, "get_approval": true,
	"list_views": true, "list_agent_chats": true, "get_agent_chat": true, "list_local_activity": true,
	"list_task_changes": true, "wait_for_activity": true,
	"open_in_tui": true, // tells the TUI a place to open; writes no data (Issue #297)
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
		if a.args[arg] != nil {
			parts = append(parts, a.argSummary(l, arg))
		}
	}
	return strings.Join(parts, tAllowArgSep.In(l))
}

// argSummary is update_task's argument arg as allowed, with its fields; none: not allowed.
func (a *WriteAllow) argSummary(l i18n.Lang, arg string) string {
	f := a.args[arg]
	if f == nil {
		return tAllowNone.In(l)
	}
	if f.any || len(f.fields) == 0 {
		return arg
	}
	names := make([]string, len(f.fields))
	for i, n := range f.fields {
		names[i] = strconv.Quote(termsafe.String(n))
	}
	return arg + ": " + strings.Join(names, tAllowFieldSep.In(l))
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
// written. It is app.ErrWriteNotAllowed (RefusalCode: not_allowed). Args set: update_task's
// arguments not allowed (4.2). Arg set: a field of that argument not allowed (4.3).
type WriteNotAllowedError struct {
	Tool  string
	Allow *WriteAllow
	Args  []string
	// Arg is custom_fields or append_custom_fields; Field and FieldID the field resolved
	// (its name comes from Asana or GitHub: made safe when written).
	Arg, Field, FieldID string
}

func (e *WriteNotAllowedError) Error() string { return e.Localize(i18n.Default()) }

// Localize writes the refusal in l.
func (e *WriteNotAllowedError) Localize(l i18n.Lang) string {
	switch {
	case e.Arg != "":
		return tErrFieldNotAllowed.F(l, e.Tool, strconv.Quote(termsafe.String(e.Field)), termsafe.String(e.FieldID),
			e.Allow.argSummary(l, e.Arg))
	case len(e.Args) > 0:
		allowed, need := e.Allow.argsSummary(l), ""
		if e.Tool != "update_task" { // (send_to_asana's include_links)
			allowed = e.Allow.Summary(l)
		}
		if e.Tool == "send_to_asana" { // what would allow it is no argument of its own
			need = tErrLinksNeed.In(l)
		}
		return tErrArgsNotAllowed.N(l, len(e.Args), e.Tool, strings.Join(e.Args, tAllowListSep.In(l)), allowed) + need
	}
	return tErrWriteNotAllowed.F(l, e.Tool, e.Allow.Summary(l))
}

func (e *WriteNotAllowedError) Unwrap() error { return app.ErrWriteNotAllowed }

// checkUpdateArgs refuses a call of update_task with an argument a does not allow
// (design.md 3.2), naming all of them. It looks at the decoded input (a key in another
// case, or null, decodes as Go's JSON does), not the raw arguments: every argument that is
// not its zero value counts. gid, dry_run and confirm come with any allowance of
// update_task, append_separator with append_custom_fields.
func (a *WriteAllow) checkUpdateArgs(in UpdateTaskInput) error {
	if a == nil || a.tools["update_task"] {
		return nil
	}
	v := reflect.ValueOf(in)
	t := v.Type()
	var refused []string
	for i := range t.NumField() {
		name, _, _ := strings.Cut(t.Field(i).Tag.Get("json"), ",")
		if name == "" || name == "-" || v.Field(i).IsZero() || slices.Contains(updateTaskAlways, name) ||
			slices.Contains(updateTaskLocalOnly, name) {
			continue
		}
		if a.args[name] != nil || name == "append_separator" && a.args["append_custom_fields"] != nil {
			continue
		}
		refused = append(refused, name)
	}
	if len(refused) > 0 {
		return &WriteNotAllowedError{Tool: "update_task", Allow: a, Args: refused}
	}
	return nil
}

// checkFields refuses a field of arg (custom_fields or append_custom_fields) that a does
// not allow (design.md 3.3): fields are the fields as resolved (their gid and name), so a
// gid, a part of a name or another case cannot name another field. github: the fields are
// a GitHub item's, allowed by the names with "gh:" only. The first not allowed is the
// error.
func (a *WriteAllow) checkFields(arg string, github bool, fields []allowField) error {
	if a == nil || a.tools["update_task"] {
		return nil
	}
	for _, f := range fields {
		if !a.allowsField(arg, github, f) {
			return &WriteNotAllowedError{Tool: "update_task", Allow: a, Arg: arg, Field: f.Name, FieldID: f.GID}
		}
	}
	return nil
}

// allowField is a field as resolved: its gid (a GitHub field's node id) and name.
type allowField struct{ GID, Name string }

// allowsField reports whether a allows arg to write f (a's update_task not allowed whole).
func (a *WriteAllow) allowsField(arg string, github bool, f allowField) bool {
	fa := a.args[arg]
	if fa == nil {
		return false
	}
	if fa.any {
		return true
	}
	for _, n := range fa.fields {
		gh, isGH := cutGH(n)
		if isGH != github {
			continue
		}
		if !isGH {
			gh = strings.TrimSpace(n)
		}
		if f.GID != "" && f.GID == gh || strings.EqualFold(strings.TrimSpace(f.Name), gh) {
			return true
		}
	}
	return false
}

// githubAllow is what app.GitHubFields.Allow checks a GitHub item's field with (nil: a
// allows every field).
func (a *WriteAllow) githubAllow() func(fieldID, fieldName string) error {
	if a == nil || a.tools["update_task"] {
		return nil
	}
	return func(fieldID, fieldName string) error {
		return a.checkFields("custom_fields", true, []allowField{{GID: fieldID, Name: fieldName}})
	}
}

// fieldValuesAllowed checks the fields resolved for custom_fields (set) and
// append_custom_fields (adds) of an Asana or local-only task.
func (a *WriteAllow) fieldValuesAllowed(set, adds []app.FieldValue) error {
	view := func(fs []app.FieldValue) []allowField {
		out := make([]allowField, len(fs))
		for i, f := range fs {
			out[i] = allowField{GID: f.Field.GID, Name: f.Field.Name}
		}
		return out
	}
	if err := a.checkFields("custom_fields", false, view(set)); err != nil {
		return err
	}
	return a.checkFields("append_custom_fields", false, view(adds))
}

// createAllowed checks the type and custom fields a create_task call resolved (Issue #280,
// design.md 1.4): allowing create_task does not allow more than update_task's same
// arguments. A type needs resource_subtype allowed (a custom type, custom_type too); each
// field needs to be one custom_fields allows. A nil a allows every write.
func (a *WriteAllow) createAllowed(kind app.CreateKind, fields []app.FieldValue) error {
	if a == nil || a.tools["update_task"] {
		return nil
	}
	if kind.Subtype != "" {
		var refused []string
		for _, arg := range []string{"resource_subtype", "custom_type"} {
			if arg == "custom_type" && kind.CustomType == "" {
				continue
			}
			if a.args[arg] == nil {
				refused = append(refused, arg)
			}
		}
		if len(refused) > 0 {
			return &WriteNotAllowedError{Tool: "create_task", Allow: a, Args: refused}
		}
	}
	for _, f := range fields {
		if !a.allowsField("custom_fields", false, allowField{GID: f.Field.GID, Name: f.Field.Name}) {
			return &WriteNotAllowedError{Tool: "create_task", Allow: a, Arg: "custom_fields", Field: f.Field.Name, FieldID: f.Field.GID}
		}
	}
	return nil
}

// checkIncludeLinks refuses send_to_asana's include_links unless a allows putting an
// existing Asana task in another project: move_task, or update_task's add_projects (or
// all of update_task). The Asana tasks a local project lists by reference are put in the
// new Asana project, which allowing send_to_asana alone does not allow (as batchAllow
// checks each write as its own tool). A nil a allows it.
func (a *WriteAllow) checkIncludeLinks(includeLinks bool) error {
	if a == nil || !includeLinks || a.AllowsTool("move_task") || a.tools["update_task"] || a.args["add_projects"] != nil {
		return nil
	}
	return &WriteNotAllowedError{Tool: "send_to_asana", Allow: a, Args: []string{"include_links"}}
}

// onThisServer is the sentence update_task's description ends with when a narrows it to
// some arguments (design.md 3.5); none otherwise.
func (a *WriteAllow) onThisServer() string {
	if a == nil || a.tools["update_task"] || len(a.args) == 0 {
		return ""
	}
	return " On this server only: " + a.argsSummary(i18n.En) + ". Other arguments are refused."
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
	ctx = s.auditCall(ctx, tool, s.Lane, notes)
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
