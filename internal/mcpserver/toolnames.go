package mcpserver

import (
	"context"
	"fmt"
	"regexp"
	"slices"
	"strings"

	"github.com/modelcontextprotocol/go-sdk/jsonrpc"
	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/amasok/asagao/internal/i18n"
)

// ToolPrefix is `asagao mcp --tool-prefix` (Issue #258): what the names of the tools and
// prompts start with, as the client sees them (the public names). Inside, everything
// (--allow-write, the record of the writes, the approvals) keeps the names without it
// (the internal names). The zero value adds nothing.
type ToolPrefix struct{ p string }

// toolPrefixForm is the form of a prefix (design.md 1).
var toolPrefixForm = regexp.MustCompile(`^[a-z0-9_]{1,16}$`)

// toolNameList and promptNameList are every tool and prompt the server may register in
// any mode (read-only, plans, --allow-write, --out-dir included), by their internal names.
// They are kept by hand; TestToolNameListIsRegistered matches them with what New
// registers, so a tool added without its name here fails it.
var (
	toolNameList = []string{
		"add_comment", "add_local_comment", "add_time_entry", "copy_to_local", "create_project",
		"create_project_from_template", "create_section", "create_status_update", "create_task",
		"create_task_from_template", "delete_attachment", "delete_comment", "delete_local_project",
		"delete_section", "delete_tag", "delete_task", "delete_time_entry", "delete_view",
		"duplicate_project", "duplicate_task", "get_approval", "get_attachment", "get_context", "get_goal",
		"get_local_thread", "get_portfolio", "get_project", "get_project_brief", "get_pull_request_reviews",
		"get_task", "link_pull_request", "list_approvals", "list_goals", "list_inbox", "list_my_sections",
		"list_portfolios", "list_project_templates", "list_projects", "list_saved_searches", "list_tags",
		"list_task_templates", "list_tasks", "list_time_entries", "list_users", "list_views",
		"mark_notifications", "move_section", "move_task", "rename_section", "resolve_outbox",
		"run_saved_search", "save_view", "search_tasks", "send_comment_to_asana", "send_to_asana",
		"send_to_github", "set_parent", "sync", "sync_status", "unlink_pull_request", "update_comment",
		"update_project", "update_project_brief", "update_project_custom_fields", "update_tag",
		"update_task", "update_time_entry", "upload_attachment",
	}
	promptNameList = []string{"ask_task", "standup", "triage_overdue", "weekly_review"}
)

// ParseToolPrefix checks the value of --tool-prefix (design.md 1): "" is no prefix; else
// a-z, 0-9 and _, at most 16 characters, and not one that would make a name of the list
// another name of it (un + link_pull_request = unlink_pull_request). asagao mcp and
// asagao hook allow-local-only both check it here, before anything starts.
func ParseToolPrefix(s string) (ToolPrefix, error) {
	if s == "" {
		return ToolPrefix{}, nil
	}
	if !toolPrefixForm.MatchString(s) {
		return ToolPrefix{}, i18n.Errorf(tErrToolPrefixForm, s)
	}
	names := slices.Concat(toolNameList, promptNameList)
	for _, name := range names {
		if other := s + name; slices.Contains(names, other) {
			return ToolPrefix{}, i18n.Errorf(tErrToolPrefixCollides, s, name, other)
		}
	}
	return ToolPrefix{p: s}, nil
}

// String is the prefix ("" for none).
func (p ToolPrefix) String() string { return p.p }

// Public is the name the client sees for the internal name.
func (p ToolPrefix) Public(name string) string { return p.p + name }

// Internal is the internal name of a public one; false when it does not start with the
// prefix. Without a prefix, every name is its own.
func (p ToolPrefix) Internal(name string) (string, bool) {
	return strings.CutPrefix(name, p.p)
}

// InternalTool is the internal name of a public tool name: false when there is no prefix,
// the name does not start with it, or what follows is no tool. asagao mcp uses it to say
// that --allow-write takes the internal names (design.md 1).
func (p ToolPrefix) InternalTool(name string) (string, bool) {
	if p.p == "" {
		return "", false
	}
	name, ok := p.Internal(name)
	return name, ok && slices.Contains(toolNameList, name)
}

// publicNames is the outermost receiving middleware (design.md 2): the client sees and
// calls the tools and prompts by their public names, and everything after it sees the
// internal ones. New adds it only with a prefix.
func (s *Server) publicNames(next mcp.MethodHandler) mcp.MethodHandler {
	p := s.ToolPrefix
	return func(ctx context.Context, method string, req mcp.Request) (mcp.Result, error) {
		switch r := req.(type) {
		case *mcp.CallToolRequest:
			if r.Params == nil {
				break
			}
			name, ok := p.Internal(r.Params.Name)
			if !ok || !s.callable(name) {
				// as the SDK says it, with the name the client gave
				return nil, &jsonrpc.Error{Code: jsonrpc.CodeInvalidParams, Message: fmt.Sprintf("unknown tool %q", r.Params.Name)}
			}
			r.Params.Name = name
		case *mcp.GetPromptRequest:
			if r.Params == nil {
				break
			}
			name, ok := p.Internal(r.Params.Name)
			if !ok || !slices.Contains(s.registeredPrompts, name) {
				return nil, &jsonrpc.Error{Code: jsonrpc.CodeInvalidParams, Message: fmt.Sprintf("unknown prompt %q", r.Params.Name)}
			}
			r.Params.Name = name
		}
		res, err := next(ctx, method, req)
		if err != nil {
			// the result may be a typed nil (a list with a wrong cursor, say)
			return res, err
		}
		switch r := res.(type) {
		case *mcp.ListToolsResult:
			tools := make([]*mcp.Tool, len(r.Tools))
			for i, t := range r.Tools {
				// a copy: the SDK gives the tools as registered, which must not change
				c := *t
				c.Name = p.Public(t.Name)
				tools[i] = &c
			}
			r.Tools = tools
		case *mcp.ListPromptsResult:
			prompts := make([]*mcp.Prompt, len(r.Prompts))
			for i, pr := range r.Prompts {
				c := *pr
				c.Name = p.Public(pr.Name)
				prompts[i] = &c
			}
			r.Prompts = prompts
		}
		return res, err
	}
}

// callable: a call of the tool goes on to the server. A tool New registered, and a write
// tool --allow-write hides: refuseNotAllowed refuses it by name and records the refusal,
// as without a prefix.
func (s *Server) callable(name string) bool {
	if slices.Contains(s.registered, name) {
		return true
	}
	return s.AllowWrite != nil && writeTools[name] && !s.AllowWrite.AllowsTool(name)
}
