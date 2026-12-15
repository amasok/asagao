package mcpserver

import (
	"context"
	"slices"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/amasok/asagao/internal/domain/gid"
	"github.com/amasok/asagao/internal/readmodel"
)

// redact (Issue #169): list_tasks, search_tasks and get_task name the people in their
// result by their role (readmodel.Redactor) when asked, out's file too.

// redactor is the Redactor of a call with redact (nil without it: nothing changes).
func (s *Server) redactor(ctx context.Context, redact bool) (*readmodel.Redactor, error) {
	if !redact {
		return nil, nil
	}
	me, err := s.query().SyncedMeGID(ctx) // "" before the first sync: nobody is 自分
	if err != nil {
		return nil, err
	}
	return &readmodel.Redactor{Me: me}, nil
}

func (s *Server) listTasks(ctx context.Context, _ *mcp.CallToolRequest, in ListTasksInput) (*mcp.CallToolResult, TasksOutput, error) {
	rd, err := s.redactor(ctx, in.Redact)
	if err != nil {
		return nil, TasksOutput{}, err
	}
	res, out, err := s.listTasksAsIs(ctx, in)
	rd.Tasks(out.Tasks)
	for _, g := range out.Groups { // the second level's tasks too (#241)
		g.EachTasks(rd.Tasks)
	}
	return res, out, err
}

func (s *Server) searchTasks(ctx context.Context, _ *mcp.CallToolRequest, in SearchInput) (*mcp.CallToolResult, SearchOutput, error) {
	rd, err := s.redactor(ctx, in.Redact)
	if err != nil {
		return nil, SearchOutput{}, err
	}
	res, out, err := s.searchTasksAsIs(ctx, in)
	rd.Tasks(out.Tasks)
	return res, out, err
}

func (s *Server) getTask(ctx context.Context, _ *mcp.CallToolRequest, in GetTaskInput) (*mcp.CallToolResult, GetTaskOutput, error) {
	rd, err := s.redactor(ctx, in.Redact)
	if err != nil {
		return nil, GetTaskOutput{}, err
	}
	res, out, err := s.getTaskAsIs(ctx, in)
	if rd != nil && out.Task != nil {
		rd.Detail(out.Task.TaskDetail)
	}
	if rd != nil {
		rd.Pulls(out.PullRequests)
		if out.Task != nil && out.Task.Place != gid.PlaceAsana { // its comments copied from Asana: their writer's name (Issue #183)
			text := map[string]string{}
			for _, st := range out.Task.TaskDetail.Stories { // redacted above
				text[st.GID] = st.Text
			}
			for i := range out.Comments {
				if t, ok := text[out.Comments[i].GID]; ok {
					out.Comments[i].Markdown = t
				}
			}
		}
		if out.Task == nil || out.Task.Place == gid.PlaceAsana { // a local-only task's comments are by front ends (tui, mcp:<name>)
			for i := range out.Comments {
				c := &out.Comments[i]
				switch {
				case c.Mine:
					c.Author = readmodel.RoleMe
				case c.Author != "":
					c.Author = readmodel.RoleWriter
				}
			}
		}
	}
	if in.IncludeActivity && err == nil {
		out.Activity, out.ActivityTotal = activity(out.Task) // after redaction: its people are roles
	}
	return res, out, err
}

// activity is the history of Asana task t other than comments (get_task's
// include_activity, Issue #239): the newest MaxActivity entries, newest first, and how
// many there are ([] and 0 when none). A local-only task or a GitHub item has no history:
// both are left out.
func activity(t *TaskOutput) ([]ActivityOutput, *int) {
	if t == nil || t.TaskDetail == nil || t.Place != gid.PlaceAsana || t.GitHub != nil {
		return nil, nil
	}
	all := []ActivityOutput{}
	for _, st := range t.TaskDetail.Stories {
		if st.Type == "comment" {
			continue
		}
		a := ActivityOutput{Type: st.ResourceSubtype, CreatedAt: st.CreatedAt, Text: st.Text}
		if a.Type == "" {
			a.Type = st.Type
		}
		if st.CreatedBy != nil {
			a.Author = st.CreatedBy.Name
		}
		all = append(all, a)
	}
	slices.Reverse(all) // the cache keeps them oldest first
	total := len(all)
	if total > MaxActivity {
		all = all[:MaxActivity]
	}
	return all, &total
}
