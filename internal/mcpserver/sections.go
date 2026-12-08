package mcpserver

import (
	"context"
	"strings"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/amasok/asagao/internal/app"
	"github.com/amasok/asagao/internal/domain/tag"
	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/readmodel"
)

// Tools that change sections and tags themselves (#33). A feature Asana refused with a
// 402 (the workspace's plan lacks it) is not offered.

type CreateSectionInput struct {
	Project string `json:"project" jsonschema:"project gid or name"`
	Name    string `json:"name" jsonschema:"name of the new section"`
	Before  string `json:"before,omitempty" jsonschema:"put it just before this section (gid or exact name); omit both before and after to put it last"`
	After   string `json:"after,omitempty" jsonschema:"put it just after this section (gid or exact name)"`
}

type DeleteSectionInput struct {
	Project string `json:"project" jsonschema:"project gid or name"`
	Section string `json:"section" jsonschema:"section gid or exact name; it must hold no tasks"`
	DryRun  bool   `json:"dry_run,omitempty" jsonschema:"only tell what would be deleted; change nothing"`
}

// DeleteSectionOutput is delete_section's output; with dry_run, the section that would be
// deleted (nothing was).
type DeleteSectionOutput struct {
	WriteOutput
	DryRun  bool                 `json:"dry_run,omitempty"`
	Section *readmodel.SectionOf `json:"section,omitempty"`
}

type MoveSectionInput struct {
	Project string `json:"project" jsonschema:"project gid or name"`
	Section string `json:"section" jsonschema:"section gid or exact name"`
	Before  string `json:"before,omitempty" jsonschema:"move it just before this section (set before or after)"`
	After   string `json:"after,omitempty" jsonschema:"move it just after this section (set before or after)"`
}

type UpdateTagInput struct {
	Tag   string  `json:"tag" jsonschema:"tag gid or exact name"`
	Name  string  `json:"name,omitempty" jsonschema:"new name (omit to keep it)"`
	Color *string `json:"color,omitempty" jsonschema:"new color: none, or one of dark-pink dark-green dark-blue dark-red dark-teal dark-brown dark-orange dark-purple dark-warm-gray light-pink light-green light-blue light-red light-teal light-yellow light-orange light-purple light-warm-gray; the names Asana now answers (red, blue, ...) are taken too and sent as the first of these with that name (omit to keep it)"`
}

type DeleteTagInput struct {
	Tag    string `json:"tag" jsonschema:"tag gid or exact name"`
	DryRun bool   `json:"dry_run,omitempty" jsonschema:"only tell what would be deleted; change nothing"`
}

// DeleteTagOutput is delete_tag's output; with dry_run, the tag that would be deleted with
// how many tasks carry it (nothing was).
type DeleteTagOutput struct {
	WriteOutput
	DryRun bool                `json:"dry_run,omitempty"`
	Tag    *readmodel.TagCount `json:"tag,omitempty"`
}

func (s *Server) addSectionTagTools(ctx context.Context, srv *mcp.Server, write func(destructive bool) *mcp.ToolAnnotations) {
	if s.App.Sections(s.Now).Available(ctx) {
		addTool(s, srv, &mcp.Tool{Name: "create_section", Annotations: write(false),
			Description: "Create a section (a list/column) in a project. Works offline: tasks can be moved to it right away " +
				"with move_task (use the returned section_gid)."}, s.createSection)
		addTool(s, srv, &mcp.Tool{Name: "move_section", Annotations: write(false),
			Description: "Reorder the sections of a project: move a section just before or just after another one."}, s.moveSection)
		addTool(s, srv, &mcp.Tool{Name: "delete_section", Annotations: write(true),
			Description: "Delete an empty section of a project (move its tasks elsewhere first). " +
				"It cannot be undone in Asana: call it with dry_run first to see the section that would be deleted, " +
				"and ask the user before deleting."}, s.deleteSection)
	}
	if s.App.Tags(s.Now).Available(ctx) {
		addTool(s, srv, &mcp.Tool{Name: "update_tag", Annotations: write(true),
			Description: "Rename a tag and/or change its color (it changes on every task that has it)."}, s.updateTag)
		addTool(s, srv, &mcp.Tool{Name: "delete_tag", Annotations: write(true),
			Description: "Delete a tag: it is removed from every task. It cannot be undone in Asana: " +
				"call it with dry_run first, tell the user how many tasks have it and ask before deleting."}, s.deleteTag)
	}
}

func (s *Server) createSection(ctx context.Context, _ *mcp.CallToolRequest, in CreateSectionInput) (*mcp.CallToolResult, WriteOutput, error) {
	sections := s.usecases(ctx).Sections(s.Now)
	r, err := sections.Create(ctx, in.Project, in.Name, app.SectionPlace{Before: in.Before, After: in.After})
	if err != nil {
		return nil, WriteOutput{}, err
	}
	if r.LocalOnly() {
		out := s.localOnlyOutput("")
		out.SectionGID = r.GID()
		return nil, out, nil
	}
	return nil, s.pushTarget(ctx, app.PushTarget{SectionGID: r.GID()}), nil
}

func (s *Server) moveSection(ctx context.Context, _ *mcp.CallToolRequest, in MoveSectionInput) (*mcp.CallToolResult, WriteOutput, error) {
	sections := s.usecases(ctx).Sections(s.Now)
	r, err := sections.Reorder(ctx, in.Project, in.Section, app.SectionPlace{Before: in.Before, After: in.After})
	if err != nil {
		return nil, WriteOutput{}, err
	}
	return nil, s.written(ctx, r, ""), nil
}

func (s *Server) deleteSection(ctx context.Context, _ *mcp.CallToolRequest, in DeleteSectionInput) (*mcp.CallToolResult, DeleteSectionOutput, error) {
	sections := s.usecases(ctx).Sections(s.Now)
	if in.DryRun {
		sec, err := sections.PlanDelete(ctx, in.Project, in.Section)
		if err != nil {
			return nil, DeleteSectionOutput{}, err
		}
		out := WriteOutput{Note: tNoteDeleteSectionDryRun.In(s.Lang)}
		if app.LocalOnly(sec.GID) {
			out.LocalOnly, out.Note = true, tNoteDeleteDeskSectionDryRun.In(s.Lang)
		}
		return nil, DeleteSectionOutput{WriteOutput: out, DryRun: true, Section: &sec}, nil
	}
	r, err := sections.Delete(ctx, in.Project, in.Section)
	if err != nil {
		return nil, DeleteSectionOutput{}, err
	}
	return nil, DeleteSectionOutput{WriteOutput: s.written(ctx, r, "")}, nil
}

func (s *Server) updateTag(ctx context.Context, _ *mcp.CallToolRequest, in UpdateTagInput) (*mcp.CallToolResult, WriteOutput, error) {
	tags := s.App.Tags(s.Now)
	t, err := tags.Resolve(ctx, in.Tag)
	if err != nil {
		return nil, WriteOutput{}, err
	}
	changes := map[string]any{}
	if strings.TrimSpace(in.Name) != "" {
		changes["name"] = in.Name
	}
	if in.Color != nil {
		c, err := tag.NormalizeColor(*in.Color)
		if err != nil {
			return nil, WriteOutput{}, err
		}
		changes["color"] = c
	}
	if len(changes) == 0 {
		return nil, WriteOutput{}, i18n.Errorf(tSectionNameColor)
	}
	if err := tags.UpdateHere(ctx, t.GID, changes); err != nil {
		return nil, WriteOutput{}, err
	}
	return nil, s.push(ctx, ""), nil
}

func (s *Server) deleteTag(ctx context.Context, _ *mcp.CallToolRequest, in DeleteTagInput) (*mcp.CallToolResult, DeleteTagOutput, error) {
	tags := s.App.Tags(s.Now)
	if in.DryRun {
		tc, err := tags.PlanDelete(ctx, in.Tag)
		if err != nil {
			return nil, DeleteTagOutput{}, err
		}
		return nil, DeleteTagOutput{WriteOutput: WriteOutput{Note: tNoteDeleteTagDryRun.N(s.Lang, tc.Total, tc.Total, tc.Open)},
			DryRun: true, Tag: &tc}, nil
	}
	if err := tags.Delete(ctx, in.Tag); err != nil {
		return nil, DeleteTagOutput{}, err
	}
	return nil, DeleteTagOutput{WriteOutput: s.push(ctx, "")}, nil
}

type MySectionsOutput struct {
	Sections []readmodel.SectionView `json:"sections"`
	Note     string                  `json:"note,omitempty"`
}

func (s *Server) listMySections(ctx context.Context, _ *mcp.CallToolRequest, _ struct{}) (*mcp.CallToolResult, MySectionsOutput, error) {
	secs, err := s.App.Sections(s.Now).MySections(ctx, "")
	if err != nil {
		return nil, MySectionsOutput{}, err
	}
	out := MySectionsOutput{Sections: secs}
	if len(secs) == 0 {
		out.Note = tNoteMySectionsUnknown.In(s.Lang)
	}
	return nil, out, nil
}
