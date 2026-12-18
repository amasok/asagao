package mcpserver

import (
	"context"
	"fmt"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/amasok/asagao/internal/app"
)

// list_local_activity (Issue #267, design 4 章): what was done to the local-only data, by
// seq, for an agent that watches it (as `asagao local activity --json`). Read only (also
// with --read-only); no name nor text, only gids, when, who and what.

type ListLocalActivityInput struct {
	// After and Limit are pointers: after 0 is not the same as none (design 2.2), and a
	// limit of 0 is refused as the CLI refuses it.
	After *int64  `json:"after,omitempty" jsonschema:"read the rows after this seq: next_after of the last call (0: from the oldest kept). Leave it out on the first call"`
	Since *string `json:"since,omitempty" jsonschema:"the first call only: the rows written after this time (RFC 3339), not with after"`
	Limit *int    `json:"limit,omitempty" jsonschema:"at most this many rows (1 to 500, default 100)"`
	// Projects narrows the rows (Issue #292, design 6 章).
	Projects []string `json:"projects,omitempty" jsonschema:"only the rows of these projects (names or gids, Asana's or local-only; at most 10): their tasks and subtasks. With after, next_after goes past the rows left out (a call may return fewer than limit and has_more)"`
}

// addActivityTool registers list_local_activity.
func (s *Server) addActivityTool(srv *mcp.Server) {
	addTool(s, srv, &mcp.Tool{Name: "list_local_activity", Annotations: &mcp.ToolAnnotations{ReadOnlyHint: true, IdempotentHint: true},
		Description: fmt.Sprintf("List the changes to the local-only data (kept on this computer only), newest first: each item has its seq, at, "+
			"by (who wrote: tui is the user in the TUI; mcp:<name> is the name an MCP client gave, not a proof), op and the gid it is about "+
			"(task_gid, section_gid or project_gid). No names nor texts: read a thread with get_local_thread, a local task with get_task. "+
			"Pass next_after as after on the next call to read on: every row comes once, none missed. Start without after nor since "+
			"(the newest rows and the next_after to go on from); since is for the first call only. has_more: call again with next_after "+
			"(items[0] is then not the newest row of all). gap: rows after your after were dropped before you read them (only the newest %d are kept): "+
			"read again the tasks you watch. Each item has project_gids (the projects of its task, a subtask's too); projects narrows to them. "+
			"An approval's outcome is a row too: op approval_sent (sent; with sent_to, the Asana gid a local task went to), approval_rejected (discarded), "+
			"approval_failed or approval_held (not sent yet: the user may approve it again), with approval_id and kind.", app.LocalActivityMaxLimit)}, s.listLocalActivity)
}

func (s *Server) listLocalActivity(ctx context.Context, _ *mcp.CallToolRequest, in ListLocalActivityInput) (*mcp.CallToolResult, app.LocalActivityPage, error) {
	q := app.LocalActivityInput{After: in.After, Limit: app.LocalActivityDefaultLimit}
	if in.Limit != nil {
		q.Limit = *in.Limit
	}
	if in.Since != nil {
		t, err := app.ParseLocalActivitySince(*in.Since)
		if err != nil {
			return nil, app.LocalActivityPage{}, err
		}
		q.Since = &t
	}
	if err := q.Check(); err != nil {
		return nil, app.LocalActivityPage{}, err
	}
	query := s.query()
	ps, err := query.ResolveActivityProjects(ctx, in.Projects)
	if err != nil {
		return nil, app.LocalActivityPage{}, err
	}
	q.Projects = ps
	page, err := query.LocalActivity(ctx, q)
	if err != nil {
		return nil, app.LocalActivityPage{}, err
	}
	return nil, page, nil
}
