package mcpserver

import (
	"context"
	"fmt"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/amasok/asagao/internal/app"
)

// list_task_changes (Issue #279, design-asana.md 6 章): what a sync found changed in my
// Asana tasks and the Asana writes dropped, by seq, for an agent that watches them (as
// `asagao task changes --json`). Read only (also with --read-only); gids, times and the
// names of fields only. Not in LocalOnlyHookRules: it tells of Asana tasks.

type ListTaskChangesInput struct {
	// pointers: after 0 is not the same as none, and a limit of 0 is refused as the CLI
	// refuses it.
	After *int64 `json:"after,omitempty" jsonschema:"read the rows after this seq: next_after of the last call (0: from the oldest kept). Leave it out on the first call"`
	Limit *int   `json:"limit,omitempty" jsonschema:"at most this many rows (1 to 500, default 100)"`
	// Projects narrows the rows (Issue #292, design 6 章).
	Projects []string `json:"projects,omitempty" jsonschema:"only the rows of these projects (names or gids; at most 10): their tasks and subtasks. With after, next_after goes past the rows left out (a call may return fewer than limit and has_more)"`
}

// addTaskChangesTool registers list_task_changes.
func (s *Server) addTaskChangesTool(srv *mcp.Server) {
	addTool(s, srv, &mcp.Tool{Name: "list_task_changes", Annotations: &mcp.ToolAnnotations{ReadOnlyHint: true, IdempotentHint: true},
		Description: fmt.Sprintf("List the changes the syncs found to my Asana tasks, newest first: each item has its seq, at (when it was recorded here, "+
			"not Asana's modified_at), op and task_gid. op is task_added (a task of mine came in; project_gids), task_changed (changed: the names of "+
			"what changed, e.g. due, completed, assignee, projects, tags, custom_fields; other: only Asana's modified_at, e.g. a comment), "+
			"task_removed (gone from Asana or not shown to me) or write_dropped (a write to Asana was dropped: write_kind, and discard_id, "+
			"its id in asagao outbox discarded). No names nor texts: read a task with get_task. Changes are recorded by any sync (the user's TUI, "+
			"asagao sync, the sync tool). Pass next_after as after on the next call to read on: every row comes once, none missed. Start without after "+
			"(the newest rows and the next_after to go on from). has_more: call again with next_after. gap: rows after your after were dropped "+
			"before you read them: read again the tasks you watch. At most %d rows a call.", app.AsanaChangesMaxLimit)}, s.listTaskChanges)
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
