package mcpserver

import (
	"context"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/amasok/asagao/internal/app"
)

// list_task_changes (Issue #279, design-asana.md 6 章): what a sync found changed in my
// Asana tasks (and in anyone's listed in a local project by reference, Issue #319) and the
// Asana writes dropped, by seq, for an agent that watches them (as `asagao task changes
// --json`). Read only (also with --read-only); gids, times and the names of fields only. Not in LocalOnlyHookRules: it tells of Asana tasks.

type ListTaskChangesInput struct {
	// pointers: after 0 is not the same as none, and a limit of 0 is refused as the CLI
	// refuses it.
	After *int64 `json:"after,omitempty" jsonschema:"read the rows after this seq: next_after of the last call (0: from the oldest kept). Leave it out on the first call"`
	Limit *int   `json:"limit,omitempty" jsonschema:"at most this many rows (1 to 500, default 100)"`
	// Projects narrows the rows (Issue #292, design 6 章).
	Projects []string `json:"projects,omitempty" jsonschema:"only the rows with one of these (names or gids; at most 10) in project_gids or local_project_gids; next_after goes past those left out (has_more may come with few rows)"`
}

// addTaskChangesTool registers list_task_changes.
func (s *Server) addTaskChangesTool(srv *mcp.Server) {
	addTool(s, srv, &mcp.Tool{Name: "list_task_changes", Annotations: &mcp.ToolAnnotations{ReadOnlyHint: true, IdempotentHint: true},
		Description: "List the changes the syncs found to my Asana tasks, and to anyone's listed in a local project by reference (their subtasks too), newest first: " +
			"each item has seq, at (when it was recorded here, not Asana's modified_at), op, task_gid, project_gids and local_project_gids " +
			"(the local projects listing it; always there on a task not mine). op is task_added (a task of mine came in), task_changed (changed: " +
			"what changed, e.g. due, completed, assignee, projects, tags, custom_fields; other: only Asana's modified_at, e.g. a comment), " +
			"task_removed (gone from Asana or not shown to me) or write_dropped (a write to Asana was dropped: write_kind, and discard_id, " +
			"its id in asagao outbox discarded). No names nor texts: read a task with get_task. Any sync records them. " +
			"Start without after, then pass next_after as after: every row comes once. has_more: call again. gap: rows after your after were dropped " +
			"unread: read again the tasks you watch."}, s.listTaskChanges)
}

func (s *Server) listTaskChanges(ctx context.Context, _ *mcp.CallToolRequest, in ListTaskChangesInput) (*mcp.CallToolResult, app.AsanaChangesPage, error) {
	q := app.AsanaChangesInput{After: in.After, Limit: app.AsanaChangesDefaultLimit}
	if in.Limit != nil {
		q.Limit = *in.Limit
	}
	if err := q.Check(); err != nil {
		return nil, app.AsanaChangesPage{}, err
	}
	query := s.query()
	ps, err := query.ResolveActivityProjects(ctx, in.Projects)
	if err != nil {
		return nil, app.AsanaChangesPage{}, err
	}
	q.Projects = ps
	page, err := query.AsanaChanges(ctx, q)
	if err != nil {
		return nil, app.AsanaChangesPage{}, err
	}
	return nil, page, nil
}
