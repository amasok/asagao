package mcpserver

import (
	"context"
	"fmt"
	"strings"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/amasok/asagao/internal/app"
	idgid "github.com/amasok/asagao/internal/domain/gid"
	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/readmodel"
)

func (s *Server) listProjects(ctx context.Context, _ *mcp.CallToolRequest, in ListProjectsInput) (*mcp.CallToolResult, ProjectsOutput, error) {
	ps, err := s.query().ProjectsWithDesk(ctx, !in.All, in.Team) // the local-only ones last
	return nil, ProjectsOutput{Projects: ps}, err
}

func (s *Server) renameSection(ctx context.Context, _ *mcp.CallToolRequest, in RenameSectionInput) (*mcp.CallToolResult, WriteOutput, error) {
	sections := s.usecases(ctx).Sections(s.Now)
	r, err := sections.Rename(ctx, in.Project, in.Section, in.Name)
	if err != nil {
		return nil, WriteOutput{}, err
	}
	return nil, s.written(ctx, r, ""), nil
}

type ProjectInput struct {
	Project string `json:"project" jsonschema:"project gid or name"`
	// IncludeAvailableFields also lists the workspace's custom fields the project does not have.
	IncludeAvailableFields bool `json:"include_available_fields,omitempty" jsonschema:"also list the workspace's custom fields that can be added to the project (available_custom_fields)"`
}

type ProjectOutput struct {
	Project readmodel.ProjectView `json:"project"`
	// The overview: the description as Markdown (what update_project accepts back), the
	// owner, dates, color, progress and brief.
	Markdown string                `json:"markdown"`
	Owner    *readmodel.UserRef    `json:"owner,omitempty"`
	StartOn  string                `json:"start_on,omitempty"`
	DueOn    string                `json:"due_on,omitempty"`
	Color    string                `json:"color,omitempty"`
	Counts   *readmodel.TaskCounts `json:"task_counts,omitempty"`
	Brief    *BriefOutput          `json:"brief,omitempty"`
	// Pending: changes to the fields above are queued and not sent yet.
	Pending  bool                `json:"pending,omitempty"`
	Members  []readmodel.UserRef `json:"members"`
	Statuses []StatusOutput      `json:"status_updates"`
	// CustomFields are the project's custom fields; AvailableCustomFields the workspace's
	// others (include_available_fields), which update_project_custom_fields can add.
	CustomFields          []readmodel.ProjectFieldView `json:"custom_fields"`
	AvailableCustomFields []readmodel.ProjectFieldView `json:"available_custom_fields,omitempty"`
	answerNote
}

// BriefOutput is a project's brief (update_project_brief changes it). State is none,
// available, unavailable (Asana does not give it) or empty (not fetched yet); Pending: a
// change to it is queued and not sent yet (Issue #314: get_project_brief's, merged here).
type BriefOutput struct {
	State    string `json:"state"`
	Title    string `json:"title,omitempty"`
	Markdown string `json:"markdown,omitempty"`
	Pending  bool   `json:"pending,omitempty"`
}

type StatusOutput struct {
	GID       string `json:"gid"`
	Status    string `json:"status"`
	Title     string `json:"title"`
	Author    string `json:"author"`
	CreatedAt string `json:"created_at"`
	Markdown  string `json:"markdown"`
	Pending   bool   `json:"pending"`
}

func (s *Server) getProject(ctx context.Context, _ *mcp.CallToolRequest, in ProjectInput) (*mcp.CallToolResult, ProjectOutput, error) {
	var out ProjectOutput
	gid, place, err := s.query().ResolveProjectAny(ctx, in.Project)
	if err != nil {
		return nil, out, err
	}
	switch place {
	case idgid.PlaceDesk:
		return s.getDeskProject(ctx, gid)
	case idgid.PlaceGitHub: // from GitHub's cache only: Asana is never asked about it
		p, err := s.query().GitHubProject(ctx, gid)
		if err != nil {
			return nil, out, err
		}
		out.Project, out.Members, out.Statuses, out.CustomFields = p, []readmodel.UserRef{}, []StatusOutput{}, []readmodel.ProjectFieldView{}
		out.Note = tNoteGitHubProject.In(s.Lang)
		return nil, out, nil
	}
	if syncer, err := s.asana(ctx); err == nil {
		if err := syncer.FetchStatusUpdates(ctx, gid); err != nil {
			out.Note = tNoteStatusFromCache.F(s.Lang, i18n.Message(s.Lang, err))
		}
		if err := syncer.FetchProjectOverview(ctx, gid); err != nil {
			out.Note = strings.TrimPrefix(out.Note+"; ", "; ") + tNoteOverviewFromCache.F(s.Lang, i18n.Message(s.Lang, err))
		}
	}
	o, err := s.query().ProjectOverview(ctx, gid)
	if err != nil {
		return nil, out, err
	}
	md := newMarkdowns()
	out.Markdown = md.text("markdown", o.HTMLNotes, o.Notes)
	out.Owner, out.StartOn, out.DueOn, out.Color, out.Counts, out.Pending = o.Owner, o.StartOn, o.DueOn, o.Color, o.Counts, o.Pending
	if o.Brief != nil {
		out.Brief = briefOutput(o.BriefState, o.BriefPending, o.Brief.Title, md.brief("brief.markdown", o.Brief.HTMLText, o.Brief.Text))
	} else {
		out.Brief = briefOutput(o.BriefState, o.BriefPending, "", "")
	}
	projects, err := s.query().ListProjects(ctx, false)
	if err != nil {
		return nil, out, err
	}
	for _, p := range projects {
		if p.GID == gid {
			out.Project = p
		}
	}
	if out.Members, err = s.query().ProjectMembers(ctx, gid); err != nil {
		return nil, out, err
	}
	fields, err := s.query().ProjectFields(ctx, gid)
	if err != nil {
		return nil, out, err
	}
	out.CustomFields = []readmodel.ProjectFieldView{}
	for _, f := range fields {
		if f.Attached {
			out.CustomFields = append(out.CustomFields, f)
		} else if in.IncludeAvailableFields {
			out.AvailableCustomFields = append(out.AvailableCustomFields, f)
		}
	}
	if len(out.CustomFields) == 0 { // say why: not that the project has none (Issue #238)
		refused, err := s.query().ProjectCustomFieldsRefused(ctx, gid)
		if err != nil {
			return nil, out, err
		}
		if refused {
			out.Note = strings.TrimPrefix(out.Note+"; ", "; ") + tNoteFieldsPlan.In(s.Lang)
		}
	}
	updates, err := s.query().StatusUpdates(ctx, gid)
	if err != nil {
		return nil, out, err
	}
	out.Statuses = []StatusOutput{}
	for _, u := range updates {
		out.Statuses = append(out.Statuses, StatusOutput{GID: u.GID, Status: u.StatusType, Title: u.Title, Author: u.Author,
			CreatedAt: u.CreatedAt, Markdown: md.text("status update "+u.GID, u.HTMLText, u.Text), Pending: u.Pending})
	}
	out.Note = md.note(s.Lang, out.Note)
	return nil, out, nil
}

type CreateStatusInput struct {
	Project string `json:"project" jsonschema:"project gid or name"`
	Status  string `json:"status" jsonschema:"on_track, at_risk, off_track, on_hold or complete"`
	Title   string `json:"title,omitempty" jsonschema:"short title"`
	Text    string `json:"text" jsonschema:"the update in Markdown"`
}

func (s *Server) createStatus(ctx context.Context, _ *mcp.CallToolRequest, in CreateStatusInput) (*mcp.CallToolResult, WriteOutput, error) {
	statuses := s.usecases(ctx).Status(s.Now)
	if _, err := statuses.Create(ctx, app.StatusInput{Project: in.Project, Status: in.Status, Title: in.Title, Text: in.Text}); err != nil {
		return nil, WriteOutput{}, err
	}
	out := s.push(ctx, "")
	return nil, out, nil
}

type CreateProjectInput struct {
	Name string `json:"name" jsonschema:"project name"`
	Team string `json:"team,omitempty" jsonschema:"team gid or name (needed when I am in more than one team)"`
	// LocalOnly creates a local-only (desk:) project (Issue #99).
	LocalOnly bool `json:"local_only,omitempty" jsonschema:"create a local-only project, kept on this computer and never sent to Asana (works offline; no team)"`
}

type ProjectWriteOutput struct {
	ProjectGID string `json:"project_gid"`
	// Sent is set when fields were changed: true when the change reached Asana, false when
	// it is queued locally.
	Sent *bool `json:"sent,omitempty"`
	// LocalOnly is set for a local-only (desk:) project: kept on this computer only.
	LocalOnly bool `json:"local_only,omitempty"`
	answerNote
	answerApproval
}

func (o *ProjectWriteOutput) setSent(sent bool) { o.Sent = &sent }

// localProjectOutput is the output of a write to local-only project g.
func (s *Server) localProjectOutput(g string) ProjectWriteOutput {
	return ProjectWriteOutput{ProjectGID: g, Sent: ptr(false), LocalOnly: true, Note: tNoteLocalOnly.In(s.Lang)}
}

func (s *Server) createProject(ctx context.Context, _ *mcp.CallToolRequest, in CreateProjectInput) (*mcp.CallToolResult, ProjectWriteOutput, error) {
	if in.LocalOnly {
		if in.Team != "" {
			return nil, ProjectWriteOutput{}, i18n.Errorf(tErrLocalProjectTeam)
		}
		r, _, err := s.usecases(ctx).Online(s.Now, nil).NewProject(ctx, in.Name, "", true)
		if err != nil {
			return nil, ProjectWriteOutput{}, err
		}
		return nil, s.localProjectOutput(r.GID()), nil
	}
	syncer, err := s.asana(ctx)
	if err != nil {
		return nil, ProjectWriteOutput{}, i18n.Errorf(tCannotConnect, tCannotCreate.In(s.Lang), err)
	}
	team, err := s.query().TeamForNewProject(ctx, in.Team)
	if err != nil {
		return nil, ProjectWriteOutput{}, fmt.Errorf("team: %w", err)
	}
	_, p, err := s.usecases(ctx).Online(s.Now, syncer).NewProject(ctx, in.Name, team.GID, false)
	if err != nil {
		return nil, ProjectWriteOutput{}, err
	}
	return nil, ProjectWriteOutput{ProjectGID: p.GID}, nil
}

type UpdateProjectInput struct {
	Project       string   `json:"project" jsonschema:"project gid or name"`
	Name          *string  `json:"name,omitempty" jsonschema:"new name (local-only projects only)"`
	Notes         *string  `json:"notes,omitempty" jsonschema:"new description in Markdown (replaces it)"`
	Owner         *string  `json:"owner,omitempty" jsonschema:"\"me\", a user name or gid; \"\" removes the owner"`
	StartOn       *string  `json:"start_on,omitempty" jsonschema:"start date YYYY-MM-DD (needs a due date), \"\" to clear"`
	DueOn         *string  `json:"due_on,omitempty" jsonschema:"due date YYYY-MM-DD, \"\" to clear"`
	Color         *string  `json:"color,omitempty" jsonschema:"dark-pink, dark-green, dark-blue, dark-red, dark-teal, dark-brown, dark-orange, dark-purple, dark-warm-gray, light-... (the same colors), or none; the names Asana now answers (red, blue, ...) are taken too and sent as the first of these with that name"`
	Archived      *bool    `json:"archived,omitempty" jsonschema:"true to archive, false to unarchive"`
	AddMembers    []string `json:"add_members,omitempty" jsonschema:"\"me\", user names or gids to add"`
	RemoveMembers []string `json:"remove_members,omitempty" jsonschema:"\"me\", user names or gids to remove"`
}

// updateProject checks all of its input before changing anything in Asana.
func (s *Server) updateProject(ctx context.Context, _ *mcp.CallToolRequest, in UpdateProjectInput) (*mcp.CallToolResult, ProjectWriteOutput, error) {
	gid, local, err := s.query().ResolveProjectSide(ctx, in.Project)
	if err != nil {
		return nil, ProjectWriteOutput{}, err
	}
	if local {
		return s.updateDeskProject(ctx, gid, in)
	}
	if in.Name != nil {
		return nil, ProjectWriteOutput{}, i18n.Errorf(tErrProjectName)
	}
	add, err := s.query().ResolveUsers(ctx, in.AddMembers)
	if err != nil {
		return nil, ProjectWriteOutput{}, fmt.Errorf("add_members: %w", err)
	}
	remove, err := s.query().ResolveUsers(ctx, in.RemoveMembers)
	if err != nil {
		return nil, ProjectWriteOutput{}, fmt.Errorf("remove_members: %w", err)
	}
	projects := s.usecases(ctx).Projects(s.Now)
	fields, err := projects.ResolveUpdate(ctx, app.UpdateProjectInput{Notes: in.Notes, Owner: in.Owner, StartOn: in.StartOn, DueOn: in.DueOn, Color: in.Color})
	if err != nil {
		return nil, ProjectWriteOutput{}, err
	}
	members := len(add)+len(remove) > 0
	if !members && in.Archived == nil && fields.Count() == 0 {
		return nil, ProjectWriteOutput{}, i18n.Errorf(tErrProjectNothing)
	}
	if fields.Count() > 0 {
		// Queued first (it works offline), then sent with the other changes.
		if _, err := projects.UpdateHere(ctx, gid, fields); err != nil {
			return nil, ProjectWriteOutput{}, err
		}
		if !members && in.Archived == nil {
			w := s.push(ctx, "")
			return nil, ProjectWriteOutput{ProjectGID: gid, Sent: &w.Sent, Note: w.Note}, nil
		}
	}
	syncer, err := s.asana(ctx)
	if err != nil {
		if fields.Count() > 0 {
			return nil, ProjectWriteOutput{}, i18n.Errorf(tErrProjectFieldsSaved, err)
		}
		return nil, ProjectWriteOutput{}, i18n.Errorf(tCannotConnect, tCannotChange.In(s.Lang), err)
	}
	online := s.usecases(ctx).Online(s.Now, syncer)
	type step struct {
		name i18n.Text // written in the language of whoever shows the error
		run  func() error
	}
	var steps []step
	if members {
		steps = append(steps, step{tStepMembers, func() error { return online.ChangeMembers(ctx, gid, add, remove) }})
	}
	if in.Archived != nil {
		archive := step{tStepArchive, func() error { _, err := online.ArchiveProject(ctx, gid, *in.Archived); return err }}
		if *in.Archived {
			steps = append(steps, archive) // change members before archiving
		} else {
			archive.name = tStepUnarchive
			steps = append([]step{archive}, steps...) // and after unarchiving
		}
	}
	if fields.Count() > 0 {
		steps = append([]step{{tStepFields, func() error { return nil }}}, steps...)
	}
	for i, st := range steps {
		if err := st.run(); err != nil {
			if i > 0 {
				return nil, ProjectWriteOutput{}, i18n.Errorf(tErrProjectStepFailed, steps[0].name, st.name, err)
			}
			return nil, ProjectWriteOutput{}, err
		}
	}
	out := ProjectWriteOutput{ProjectGID: gid}
	if fields.Count() > 0 {
		w := s.push(ctx, "")
		out.Sent, out.Note = &w.Sent, w.Note
	}
	return nil, out, nil
}
