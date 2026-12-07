package mcpserver

import (
	"context"
	"encoding/json"
	"reflect"
	"strings"
	"sync"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/amasok/asagao/internal/app"
	"github.com/amasok/asagao/internal/audit"
	"github.com/amasok/asagao/internal/i18n"
)

// The record of the writes (Issue #190): every tool call says who calls (the client,
// mcp:<name>) and the tool, and is one call; a tool of remoteWriteTools that ends with an
// error having written nothing gets a refused line (design-record.md 2.3); what the record
// could not write is told in the call's note (design.md 5).

// remoteWriteTools are the tools that write to Asana or GitHub, with what kind of thing
// their target argument (auditTargetKeys) names ("" for none). A call of one that works
// on the local-only data alone (LocalOnlyHookRules), or is a dry run, is not refused.
var remoteWriteTools = map[string]string{
	"create_task": "", "update_task": "task", "delete_task": "task", "duplicate_task": "task",
	"move_task": "task", "set_parent": "task", "upload_attachment": "task", "delete_attachment": "attachment",
	"add_comment": "task", "update_comment": "comment", "delete_comment": "comment",
	"add_time_entry": "task", "update_time_entry": "time_entry", "delete_time_entry": "time_entry",
	"create_section": "project", "rename_section": "section", "move_section": "section", "delete_section": "section",
	"update_tag": "tag", "delete_tag": "tag", "mark_notifications": "",
	"create_project": "", "update_project": "project", "update_project_brief": "project",
	"update_project_custom_fields": "project", "create_status_update": "project", "duplicate_project": "project",
	"create_task_from_template": "project", "create_project_from_template": "",
	"send_to_asana": "task", "send_comment_to_asana": "comment", "send_to_github": "task",
}

// auditTargetKeys are the arguments that name a tool's target, the first given wins.
var auditTargetKeys = []string{"gid", "task", "comment", "section", "tag", "project", "entry"}

// auditCall is ctx for one call of tool: who calls, the call, and notes to collect what
// the record could not write.
func (s *Server) auditCall(ctx context.Context, tool string, notes *auditNotes) context.Context {
	ctx = audit.WithWho(ctx, audit.Who{By: s.actor(ctx), Tool: tool})
	ctx = audit.WithCall(ctx)
	return audit.WithNotify(ctx, notes.add)
}

// auditDone writes the refused line of a call of tool that failed (err, or a result that is
// an error) having written nothing, and returns the note to tell ("" for none).
func (s *Server) auditDone(ctx context.Context, tool string, req *mcp.CallToolRequest, res *mcp.CallToolResult, err error, notes *auditNotes) string {
	kind, remote := remoteWriteTools[tool]
	if remote {
		if s.auditStartErr != nil && s.auditStartTold.CompareAndSwap(false, true) {
			notes.add(s.auditStartErr) // said once, at the first write (design.md 5)
		}
		if failed := err != nil || (res != nil && res.IsError); failed && audit.CallLines(ctx) == 0 {
			s.refused(ctx, tool, kind, req, err, res)
		}
	}
	return notes.text(s.Lang)
}

// refused writes the refused line of a call of tool (its target kind) that failed.
func (s *Server) refused(ctx context.Context, tool, kind string, req *mcp.CallToolRequest, err error, res *mcp.CallToolResult) {
	var args map[string]any
	if req != nil && req.Params != nil && len(req.Params.Arguments) > 0 {
		_ = json.Unmarshal(req.Params.Arguments, &args)
	}
	if args["dry_run"] == true || app.AllowLocalOnlyCall(LocalOnlyHookRules, "", "mcp__"+app.DefaultHookServer+"__"+tool, args) {
		return // a dry run (of any tool), or on the local-only data alone: nothing to Asana or GitHub
	}
	if err == nil {
		err = resultError(res)
	}
	r := audit.Record{Event: audit.EventRefused, Place: "asana", Reason: audit.ReasonOf(app.RefusalCode(err), err)}
	target := ""
	for _, k := range auditTargetKeys {
		if v, ok := args[k].(string); ok && v != "" {
			target = v
			break
		}
	}
	if kind != "" && target != "" {
		r.Target = &audit.Target{Kind: kind, GID: target} // as given, not resolved
	}
	if tool == "send_to_github" || strings.HasPrefix(target, "gh:") {
		r.Place = "github"
	}
	_ = s.Audit.Write(ctx, r) // told through ctx
}

// resultError is the text of an error result as an error.
func resultError(res *mcp.CallToolResult) error {
	if res == nil {
		return nil
	}
	var b strings.Builder
	for _, c := range res.Content {
		if t, ok := c.(*mcp.TextContent); ok {
			b.WriteString(t.Text)
		}
	}
	return plainError(b.String())
}

type plainError string

func (e plainError) Error() string { return string(e) }

// auditNotes collects what the record could not do during one call.
type auditNotes struct {
	mu   sync.Mutex
	errs []error
}

func (n *auditNotes) add(err error) {
	if err == nil {
		return
	}
	n.mu.Lock()
	defer n.mu.Unlock()
	n.errs = append(n.errs, err)
}

// text is the first note in l ("" for none): the check when the server started and the
// writes of the call say the same in other words.
func (n *auditNotes) text(l i18n.Lang) string {
	n.mu.Lock()
	defer n.mu.Unlock()
	if len(n.errs) == 0 {
		return ""
	}
	return i18n.Message(l, n.errs[0])
}

// withAuditNote adds note to a tool's answer: to its error, else to its output's note
// (a string field Note), else as a text of its own after the output's JSON.
func withAuditNote[Out any](res *mcp.CallToolResult, out Out, err error, note string) (*mcp.CallToolResult, Out, error) {
	if err != nil {
		return res, out, &localizedError{msg: err.Error() + "\n" + note, err: err}
	}
	if res != nil && res.IsError {
		res.Content = append(res.Content, &mcp.TextContent{Text: note})
		return res, out, nil
	}
	v := reflect.ValueOf(&out).Elem()
	if v.Kind() == reflect.Pointer && !v.IsNil() {
		v = v.Elem()
	}
	if v.Kind() == reflect.Struct {
		if f := v.FieldByName("Note"); f.IsValid() && f.CanSet() && f.Kind() == reflect.String {
			f.SetString(addNote(f.String(), note))
			return res, out, nil
		}
	}
	if res == nil {
		res = &mcp.CallToolResult{}
	}
	if res.Content == nil {
		b, jerr := json.Marshal(out)
		if jerr == nil {
			res.Content = []mcp.Content{&mcp.TextContent{Text: string(b)}}
		}
	}
	res.Content = append(res.Content, &mcp.TextContent{Text: note})
	return res, out, nil
}
