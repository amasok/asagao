package mcpserver

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/amasok/asagao/internal/app"
	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/readmodel"
)

// The projects' named views (views.toml, Issue #242 design.md 5 章): listed, saved, renamed
// and deleted here, as the CLI's `asagao views` does. They are a file on this computer only:
// neither Asana nor the outbox is written, so the writes do not wait for approval; they
// are recorded (audit), and hidden by --read-only like every write.

type ListViewsInput struct {
	Project string `json:"project,omitempty" jsonschema:"only this project's views (gid, a local project's desk:…, or name; a gid the cache or the desk no longer has too)"`
}

type ListViewsOutput struct {
	Views []app.ViewListing `json:"views"`
}

type SaveViewInput struct {
	Project   string   `json:"project" jsonschema:"the Asana project or local project (gid, desk:… or name; partial match allowed; a name both have is the Asana project's: give desk:… for the local one). A local project's view takes mode, status and columns \"due\" or \"none\" only"`
	Name      string   `json:"name" jsonschema:"the view's name (its tab), at most 40 characters, unique in the project"`
	Mode      string   `json:"mode,omitempty" jsonschema:"how the TUI shows it: \"list\" (default), \"board\", \"timeline\" or \"calendar\""`
	Status    string   `json:"status,omitempty" jsonschema:"which tasks: \"open\" (default), \"due_week\" (open, due within 7 days), \"overdue\", \"completed\" or \"all\""`
	Tags      []string `json:"tags,omitempty" jsonschema:"tags (names or gids): tasks with any of them, or all with tag_match \"all\"; saved as gids. Not for a local project"`
	TagMatch  string   `json:"tag_match,omitempty" jsonschema:"with several tags: \"any\" (default) or \"all\". Not for a local project"`
	Fields    []string `json:"fields,omitempty" jsonschema:"custom field filters, as list_tasks' fields (\"Priority=High\", or \"Priority\" for any value); saved by the field's gid. Not for a local project"`
	Assignees []string `json:"assignees,omitempty" jsonschema:"assignees (each \"me\", a user gid or name); none: everyone. Not for a local project"`
	GroupBy   string   `json:"group_by,omitempty" jsonschema:"as list_tasks' group_by (\"assignee\", a single-choice field, or two joined by \",\"); none: by section. Not for a local project"`
	Where     string   `json:"where,omitempty" jsonschema:"whose tasks: \"all\" (default: Asana's and the local-only ones), \"local\" (the local-only ones) or \"asana\". A local project's view always shows its local tasks: none or \"local\" (not written)"`
	Columns   []string `json:"columns,omitempty" jsonschema:"the columns the TUI's cards and list rows show, in order: \"assignee\", \"due\", \"tags\", \"field:<name or gid>\"; [\"none\"] for none; absent: the project's choice. Saved by the field's gid. A local project: [\"due\"] or [\"none\"] only"`
	Overwrite bool     `json:"overwrite,omitempty" jsonschema:"replace the project's view of the same name (in its place); without it a taken name is an error"`
}

type SaveViewOutput struct {
	View        readmodel.SavedView `json:"view"`
	Overwritten bool                `json:"overwritten,omitempty"`
}

type RenameViewInput struct {
	Project string `json:"project" jsonschema:"the project (gid, a local project's desk:…, or name; a gid the cache or the desk no longer has too)"`
	Name    string `json:"name" jsonschema:"the view's name now, exactly as list_views shows it"`
	NewName string `json:"new_name" jsonschema:"its new name, at most 40 characters, unique in the project"`
}

type RenameViewOutput struct {
	View readmodel.SavedView `json:"view"`
}

type DeleteViewInput struct {
	Project string `json:"project" jsonschema:"the project (gid, a local project's desk:…, or name; a gid the cache or the desk no longer has too)"`
	Name    string `json:"name" jsonschema:"the view's name, exactly as list_views shows it"`
}

type DeleteViewOutput struct {
	Deleted readmodel.SavedView `json:"deleted"`
}

func (s *Server) views() app.Views { return app.Views{File: s.Views} }

// writeViews is views() for the call of ctx that saves or deletes a view: what it
// overwrites or deletes is kept in BackupDir first, as the client of the call (Issue #255).
func (s *Server) writeViews(ctx context.Context) app.Views {
	v := s.views()
	v.Keep = s.usecases(ctx).Desk(s.Now).KeepView
	return v
}

func (s *Server) addViewTools(srv *mcp.Server) {
	addTool(s, srv, &mcp.Tool{Name: "list_views", Annotations: &mcp.ToolAnnotations{ReadOnlyHint: true, IdempotentHint: true},
		Description: "List the projects' named views (the TUI's tabs, kept in views.toml): project, project_name (empty and missing: true when the cache lacks the project), local (a local project's view; missing: deleted, with sent: sent to Asana), " +
			"number (its place among the project's views), name, and what it sets (mode, status, tags, tag_match, fields, assignees, group_by, where, columns; left out: the default). " +
			"list_tasks with project and view lists the tasks a view shows."}, s.listViews)
	if s.ReadOnly {
		return
	}
	addTool(s, srv, &mcp.Tool{Name: "save_view", Annotations: &mcp.ToolAnnotations{DestructiveHint: ptr(true), IdempotentHint: true, OpenWorldHint: ptr(false)},
		Description: "Save a named view of an Asana project or a local project (a tab of the TUI, in views.toml on this computer; not in Asana): the mode, status, tags, custom fields, assignees, grouping and where (Asana's tasks, the local-only ones, or both: the default), and the columns the TUI shows (absent: the project's choice). " +
			"Names of tags, fields, people and field columns are checked against the cache and saved as gids. At most 20 views per project. A local project's view takes mode, status and columns due or none only. " +
			"overwrite: true replaces the view of the same name. It changes no task, and is not sent anywhere."}, s.saveView)
	addTool(s, srv, &mcp.Tool{Name: "rename_view", Annotations: &mcp.ToolAnnotations{DestructiveHint: ptr(false), OpenWorldHint: ptr(false)},
		Description: "Rename a project's named view (views.toml on this computer), keeping its number and what it sets. A taken name is an error. It changes no task."}, s.renameView)
	addTool(s, srv, &mcp.Tool{Name: "delete_view", Annotations: &mcp.ToolAnnotations{DestructiveHint: ptr(true), OpenWorldHint: ptr(false)},
		Description: "Delete a project's named view (views.toml on this computer). It changes no task."}, s.deleteView)
}

func (s *Server) listViews(ctx context.Context, _ *mcp.CallToolRequest, in ListViewsInput) (*mcp.CallToolResult, ListViewsOutput, error) {
	project := ""
	if in.Project != "" {
		var err error
		if project, err = s.query().ViewProject(ctx, in.Project); err != nil {
			return nil, ListViewsOutput{}, fmt.Errorf("project: %w", err)
		}
	}
	vs, err := s.query().ListViews(ctx, s.views(), project)
	if err != nil {
		return nil, ListViewsOutput{}, err
	}
	return nil, ListViewsOutput{Views: vs}, nil
}

func (s *Server) saveView(ctx context.Context, _ *mcp.CallToolRequest, in SaveViewInput) (*mcp.CallToolResult, SaveViewOutput, error) {
	if in.Project == "" {
		return nil, SaveViewOutput{}, i18n.Errorf(tErrViewProject)
	}
	// ResolveView checks the name, the values and their sizes before it reads the cache;
	// the file is opened only after that (Views.Save).
	v, err := s.query().ResolveView(ctx, readmodel.SavedView{
		Project: in.Project, Name: in.Name, Mode: in.Mode, Status: in.Status,
		Tags: in.Tags, TagMatch: in.TagMatch, Fields: in.Fields, Assignees: in.Assignees, Where: in.Where,
		Columns: in.Columns,
	}, in.GroupBy)
	if err != nil {
		return nil, SaveViewOutput{}, err
	}
	c, err := s.writeViews(ctx).SaveChange(v, in.Overwrite)
	if err != nil {
		if errors.Is(err, app.ErrViewExists) {
			return nil, SaveViewOutput{}, i18n.Errorf(tErrViewOverwrite, err)
		}
		return nil, SaveViewOutput{}, err
	}
	_ = s.Audit.Write(ctx, c.Record()) // told through ctx
	return nil, SaveViewOutput{View: v, Overwritten: c.Before != nil}, nil
}

func (s *Server) renameView(ctx context.Context, _ *mcp.CallToolRequest, in RenameViewInput) (*mcp.CallToolResult, RenameViewOutput, error) {
	if in.Project == "" {
		return nil, RenameViewOutput{}, i18n.Errorf(tErrViewProject)
	}
	if in.Name == "" {
		return nil, RenameViewOutput{}, i18n.Errorf(tErrNameRequired)
	}
	project, err := s.query().ViewProject(ctx, in.Project)
	if err != nil {
		return nil, RenameViewOutput{}, fmt.Errorf("project: %w", err)
	}
	c, err := s.views().RenameChange(project, in.Name, in.NewName)
	if err != nil {
		return nil, RenameViewOutput{}, err
	}
	_ = s.Audit.Write(ctx, c.Record()) // told through ctx
	return nil, RenameViewOutput{View: *c.After}, nil
}

func (s *Server) deleteView(ctx context.Context, _ *mcp.CallToolRequest, in DeleteViewInput) (*mcp.CallToolResult, DeleteViewOutput, error) {
	if in.Project == "" {
		return nil, DeleteViewOutput{}, i18n.Errorf(tErrViewProject)
	}
	if in.Name == "" {
		return nil, DeleteViewOutput{}, i18n.Errorf(tErrNameRequired)
	}
	project, err := s.query().ViewProject(ctx, in.Project)
	if err != nil {
		return nil, DeleteViewOutput{}, fmt.Errorf("project: %w", err)
	}
	c, err := s.writeViews(ctx).RemoveChange(project, in.Name)
	if err != nil {
		return nil, DeleteViewOutput{}, err
	}
	// The record of the writes (app.ViewChange.Record): by, tool and call are the call's
	// (addTool's auditCall); what the record could not write is told in the note.
	_ = s.Audit.Write(ctx, c.Record())
	return nil, DeleteViewOutput{Deleted: *c.Before}, nil
}

// viewInput puts the conditions of the view in.View names into in (design.md 5 章): the
// view's project, status, tags, fields, assignees and grouping; it returns whose tasks the
// view reads (app.ViewWhere, Issue #270). The conditions given with it, include_subtasks
// and a where are errors (which would win is not clear); limit, type, out and redact are
// kept.
func (s *Server) viewInput(ctx context.Context, in *ListTasksInput) (app.Where, error) {
	f := in.TaskFilterInput
	var with []string
	for _, c := range []struct {
		name string
		set  bool
	}{
		{"assignee", f.Assignee != ""}, {"assignees", len(f.Assignees) > 0}, {"section", f.Section != ""},
		{"completion", f.Completion != ""}, {"due_before", f.DueBefore != ""}, {"due_after", f.DueAfter != ""},
		{"overdue", f.Overdue}, {"tag", f.Tag != ""}, {"tags", len(f.Tags) > 0}, {"tag_match", f.TagMatch != ""},
		{"field", f.Field != ""}, {"fields", len(f.Fields) > 0}, {"modified_within_days", f.ModifiedWithinDays != 0},
		{"group_by", in.GroupBy != ""},
	} {
		if c.set {
			with = append(with, c.name)
		}
	}
	if len(with) > 0 {
		return app.Where{}, i18n.Errorf(tErrViewWith, strings.Join(with, ", "))
	}
	if in.IncludeSubtasks {
		return app.Where{}, i18n.Errorf(tErrViewSubtasks)
	}
	if in.Where != "" {
		return app.Where{}, i18n.Errorf(tErrViewWhere)
	}
	if in.Project == "" {
		return app.Where{}, i18n.Errorf(tErrViewProject)
	}
	spec, where, groupBy, err := s.query().ViewSpec(ctx, s.views(), in.Project, in.View, s.Now())
	if err != nil {
		return app.Where{}, err
	}
	in.Project, in.Tags, in.TagMatch, in.Fields = spec.Project, spec.Tags, spec.TagMatch, spec.Fields
	in.Assignees = spec.Assignees
	if len(in.Assignees) == 0 {
		in.Assignee = "any" // everyone's, as a project's list is
	}
	in.Completion, in.DueBefore, in.Overdue = spec.Completion, spec.DueBefore, spec.Overdue
	in.GroupBy = groupBy
	return where, nil
}
