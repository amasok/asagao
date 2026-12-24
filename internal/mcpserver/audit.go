package mcpserver

import (
	"context"
	"encoding/json"
	"errors"
	"maps"
	"reflect"
	"strings"
	"sync"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/amasok/asagao/internal/app"
	"github.com/amasok/asagao/internal/audit"
	"github.com/amasok/asagao/internal/domain/approval"
	"github.com/amasok/asagao/internal/domain/desk"
	"github.com/amasok/asagao/internal/i18n"
)

// The record of the writes (Issue #190): every tool call says who calls (the client,
// mcp:<name>) and the tool, and is one call; a tool of remoteWriteTools, or resolve_outbox,
// that ends with an error having written nothing gets a refused line (design-record.md
// 2.3); what the record could not write is told in the call's note (design.md 5).

// remoteWriteTools are the tools that write to Asana or GitHub, with what kind of thing
// their target argument (auditTargetKeys) names ("" for none). A call of one that works
// on the local-only data alone (LocalOnlyHookRules), or is a dry run (dryRunTools) the
// server allows, is not refused.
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
	"write_batch": "", // Issue #294: one refused line for the batch (the error says which write)
}

// resolveOutboxTool sends a queued change again or drops it. It queues no approval, so it
// is not in remoteWriteTools (which give a tool its lane and its notes on approvals), but
// its refusals are recorded as theirs are (auditDone, #383).
const resolveOutboxTool = "resolve_outbox"

// dryRunTools are the tools of remoteWriteTools that have dry_run: only their dry run
// writes nothing. dry_run given to another tool is not a dry run, and does not keep its
// refused line out of the record (Issue #204).
var dryRunTools = map[string]bool{
	"update_task": true, "delete_task": true, "add_comment": true, "update_comment": true, "delete_comment": true,
	"send_to_asana": true, "send_comment_to_asana": true, "send_to_github": true,
	"delete_tag": true, "delete_section": true, "delete_time_entry": true, "delete_attachment": true,
	"write_batch": true,
}

// auditTargetKeys are the arguments that name a tool's target, the first given wins.
var auditTargetKeys = []string{"gid", "task", "comment", "section", "tag", "project", "entry"}

// auditCall is ctx for one call of tool: who calls, the call, and notes to collect what
// the record could not write.
//
// It also decides, at every call whatever the tool, whether the call's writes wait for
// the user's approval (Issue #246, design.md 3.1): the settings are read again each time,
// and what cannot be read makes them wait.
//
// lane is the lane an approval it queues takes (Issue #303: "" for none, checked already).
func (s *Server) auditCall(ctx context.Context, tool, lane string, notes *auditNotes) context.Context {
	by := s.actor(ctx)
	ctx = audit.WithWho(ctx, audit.Who{By: by, Tool: tool})
	ctx = audit.WithCall(ctx)
	ctx = app.DecideApproval(ctx, s.approvalRequired(), by, tool, lane)
	// the call's lane, on its local activity rows too, as on the approval it may queue
	// (Issue #315, design 4.1)
	ctx = desk.WithLane(ctx, lane)
	return audit.WithNotify(ctx, notes.add)
}

// approvalRequired reports whether the writes wait for approval: --require-approval, or
// [write] approval (read again; required when it cannot be read).
func (s *Server) approvalRequired() bool {
	if s.RequireApproval {
		return true
	}
	if s.App == nil {
		return false
	}
	required, err := s.App.ApprovalRequired()
	return required || err != nil
}

// endApproval seals the approval of the call of ctx, which ended (approval.go).
func (s *Server) endApproval(ctx context.Context) {
	// (the clock is read only for a call that waits: a write reads it once, #229)
	if _, queued := approval.QueueFrom(ctx); queued && s.App != nil {
		now := time.Now()
		if s.Now != nil {
			now = s.Now()
		}
		_ = s.App.EndApproval(ctx, now)
	}
}

// auditDone writes the refused line of a call of tool that failed (err, or a result that is
// an error) having written nothing, and returns the note to tell ("" for none).
func (s *Server) auditDone(ctx context.Context, tool string, req *mcp.CallToolRequest, res *mcp.CallToolResult, err error, notes *auditNotes) string {
	kind, remote := remoteWriteTools[tool]
	if remote || tool == resolveOutboxTool {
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
	if err == nil {
		err = resultError(res)
	}
	// a dry run of a tool that has one asks to write nothing; but a write the server does
	// not allow is always recorded, dry run or not, so that the attempt stays (Issue #204)
	notAllowed := errors.Is(err, app.ErrWriteNotAllowed)
	if dryRunTools[tool] && args["dry_run"] == true && !notAllowed {
		return // a dry run: nothing to Asana or GitHub
	}
	local := args
	if notAllowed && args["dry_run"] != nil {
		// whether it works on the local-only data alone, not whether it is a dry run (the
		// rules let a dry run through anywhere)
		local = maps.Clone(args)
		delete(local, "dry_run")
	}
	// by the internal name: tool is never the public one (no prefix, Issue #258)
	if app.AllowLocalOnlyCall(LocalOnlyHookRules, "", "", "mcp__"+app.DefaultHookServer+"__"+tool, local) {
		return // on the local-only data alone: nothing to Asana or GitHub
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
