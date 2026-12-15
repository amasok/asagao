package mcpserver

import (
	"context"
	"errors"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/amasok/asagao/internal/app"
	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/readmodel"
)

// Tools for the time tracking entries of tasks (#6). Asana offers them on paid plans only:
// once it refused them with a 402 the tools are not offered.

type TimeEntriesInput struct {
	Task string `json:"task" jsonschema:"the task's gid (same as gid in get_task)"`
}

type TimeEntriesOutput struct {
	readmodel.TimeEntries
	Note string `json:"note,omitempty"`
}

type AddTimeEntryInput struct {
	Task     string `json:"task" jsonschema:"the task's gid (same as gid in get_task)"`
	Duration string `json:"duration" jsonschema:"time worked: minutes (90) or 1h30m / 1.5h / 1:30; at most 24h"`
	Date     string `json:"date,omitempty" jsonschema:"day it was worked: YYYY-MM-DD, today, yesterday or -Nd (default today)"`
}

type UpdateTimeEntryInput struct {
	GID      string `json:"gid" jsonschema:"time entry gid (from list_time_entries)"`
	Duration string `json:"duration,omitempty" jsonschema:"new time worked (omit to keep it)"`
	Date     string `json:"date,omitempty" jsonschema:"new day (omit to keep it)"`
}

type DeleteTimeEntryInput struct {
	GID    string `json:"gid" jsonschema:"time entry gid (from list_time_entries)"`
	DryRun bool   `json:"dry_run,omitempty" jsonschema:"only tell what would be deleted; change nothing"`
}

// DeleteTimeEntryOutput is delete_time_entry's output; with dry_run, the entry that would
// be deleted (nothing was).
type DeleteTimeEntryOutput struct {
	WriteOutput
	DryRun    bool                     `json:"dry_run,omitempty"`
	TimeEntry *readmodel.TimeEntryView `json:"time_entry,omitempty"`
}

func (s *Server) timeTracking() *app.TimeTracking {
	return s.App.TimeTracking(s.Now)
}

// addTimeTrackingTools adds the tools that read time tracking (New adds them where a
// workspace's plan offers it, as it does addTimeTrackingWriteTools).
func (s *Server) addTimeTrackingTools(srv *mcp.Server) {
	addTool(s, srv, &mcp.Tool{Name: "list_time_entries", Annotations: &mcp.ToolAnnotations{ReadOnlyHint: true, OpenWorldHint: ptr(true)},
		Description: "List the time worked on a task (Asana time tracking entries: day, duration, who) and the total. " +
			"Read from Asana when it is reachable, else from the local cache."}, s.listTimeEntries)
}

func (s *Server) addTimeTrackingWriteTools(srv *mcp.Server, write func(destructive bool) *mcp.ToolAnnotations) {
	addTool(s, srv, &mcp.Tool{Name: "add_time_entry", Annotations: write(false),
		Description: "Record time worked on a task (an Asana time tracking entry) as me, for a day (default today)."}, s.addTimeEntry)
	addTool(s, srv, &mcp.Tool{Name: "update_time_entry", Annotations: write(true),
		Description: "Change the duration and/or the day of a time tracking entry (gid from list_time_entries)."}, s.updateTimeEntry)
	addTool(s, srv, &mcp.Tool{Name: "delete_time_entry", Annotations: write(true),
		Description: "Delete a time tracking entry (gid from list_time_entries). It cannot be undone once sent: " +
			"call it with dry_run first to see the entry that would be deleted, and ask the user before deleting."}, s.deleteTimeEntry)
}

func (s *Server) listTimeEntries(ctx context.Context, _ *mcp.CallToolRequest, in TimeEntriesInput) (*mcp.CallToolResult, TimeEntriesOutput, error) {
	var out TimeEntriesOutput
	var fetchErr error
	if syncer, err := s.asana(ctx); err != nil {
		fetchErr = err
		out.Note = tNoteFromCacheOffline.F(s.Lang, i18n.Message(s.Lang, err))
	} else {
		fctx, cancel := context.WithTimeout(ctx, 15*time.Second)
		err := syncer.FetchTimeEntries(fctx, in.Task)
		cancel()
		if app.IsPlanUnavailable(err) {
			return nil, out, err
		}
		if err != nil {
			fetchErr = err
			out.Note = tNoteFromCache.F(s.Lang, i18n.Message(s.Lang, err))
		}
	}
	es, err := s.timeTracking().List(ctx, in.Task)
	if err != nil {
		return nil, out, err
	}
	if fetchErr != nil && len(es.Entries) == 0 { // not read from Asana: a gid not in the cache is an error (#236)
		if _, err := s.query().GetTask(ctx, in.Task); errors.Is(err, readmodel.ErrNotFound) {
			return nil, out, i18n.Errorf(tErrTaskNotFetched, err, fetchErr)
		} else if err != nil {
			return nil, out, err
		}
	}
	out.TimeEntries = es
	return nil, out, nil
}

func (s *Server) addTimeEntry(ctx context.Context, _ *mcp.CallToolRequest, in AddTimeEntryInput) (*mcp.CallToolResult, WriteOutput, error) {
	g, err := s.timeTracking().Add(ctx, in.Task, in.Duration, in.Date)
	if err != nil {
		return nil, WriteOutput{}, err
	}
	return nil, s.pushTarget(ctx, app.PushTarget{TaskGIDs: []string{in.Task}, TimeEntryGID: g}), nil
}

func (s *Server) updateTimeEntry(ctx context.Context, _ *mcp.CallToolRequest, in UpdateTimeEntryInput) (*mcp.CallToolResult, WriteOutput, error) {
	if in.Duration == "" && in.Date == "" {
		return nil, WriteOutput{}, i18n.Errorf(tTimeDurationDate)
	}
	if err := s.timeTracking().Edit(ctx, in.GID, in.Duration, in.Date); err != nil {
		return nil, WriteOutput{}, err
	}
	return nil, s.push(ctx, ""), nil
}

func (s *Server) deleteTimeEntry(ctx context.Context, _ *mcp.CallToolRequest, in DeleteTimeEntryInput) (*mcp.CallToolResult, DeleteTimeEntryOutput, error) {
	if in.DryRun {
		e, err := s.timeTracking().PlanDelete(ctx, in.GID)
		if err != nil {
			return nil, DeleteTimeEntryOutput{}, err
		}
		return nil, DeleteTimeEntryOutput{WriteOutput: WriteOutput{TaskGID: e.TaskGID, Note: tNoteDeleteTimeEntryDryRun.In(s.Lang)},
			DryRun: true, TimeEntry: &e}, nil
	}
	if err := s.timeTracking().Delete(ctx, in.GID); err != nil {
		return nil, DeleteTimeEntryOutput{}, err
	}
	return nil, DeleteTimeEntryOutput{WriteOutput: s.push(ctx, "")}, nil
}
