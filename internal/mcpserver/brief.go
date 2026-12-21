package mcpserver

import (
	"context"
	"errors"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/amasok/asagao/internal/app"
	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/richtext"
)

// A project's brief (#60): get_project's brief reads it as editable Markdown (Issue #314:
// get_project_brief was merged into it), whose tables and embeds are asana-html blocks to
// keep as they are; update_project_brief creates, replaces or deletes it through the outbox.

func (s *Server) addBriefWriteTools(srv *mcp.Server, write func(destructive bool) *mcp.ToolAnnotations) {
	addTool(s, srv, &mcp.Tool{Name: "update_project_brief", Annotations: write(true),
		Description: "Create or change a project's brief (title and/or the whole Markdown body, as get_project's brief gives it), " +
			"or delete it (delete: true; ask the user first, it cannot be undone once sent). Queued, sent now if Asana is " +
			"reachable; a brief changed in Asana meanwhile becomes a conflict (sync_status.outbox, resolve_outbox)."}, s.updateBrief)
}

func (s *Server) briefs() *app.Briefs {
	return s.App.Briefs(s.Now)
}

// briefOutput is get_project's brief from the project's overview (Issue #314): its state
// always (none when it has no brief, empty when it was not fetched yet), and the title
// and body when it has one.
func briefOutput(state string, pending bool, title, htmlText, text string, has bool) *BriefOutput {
	if state == "" {
		state = "empty"
	}
	b := &BriefOutput{State: state, Pending: pending}
	if has {
		b.Title, b.Markdown = title, briefMarkdown(htmlText, text)
	}
	return b
}

// briefMarkdown is a brief's body as editable Markdown (asana-html blocks kept).
func briefMarkdown(htmlText, text string) string {
	if htmlText != "" {
		return richtext.BriefToEditableMarkdown(htmlText, nil)
	}
	return editableMarkdown("", text)
}

type UpdateBriefInput struct {
	Project  string  `json:"project" jsonschema:"project gid or name"`
	Title    *string `json:"title,omitempty" jsonschema:"the brief's title"`
	Markdown *string `json:"markdown,omitempty" jsonschema:"the whole body in Markdown (replaces it); keep the asana-html blocks of get_project's brief"`
	Delete   bool    `json:"delete,omitempty" jsonschema:"true deletes the brief (ask the user first)"`
}

func (s *Server) updateBrief(ctx context.Context, _ *mcp.CallToolRequest, in UpdateBriefInput) (*mcp.CallToolResult, ProjectWriteOutput, error) {
	briefs := s.briefs()
	if in.Delete {
		if in.Title != nil || in.Markdown != nil {
			return nil, ProjectWriteOutput{}, i18n.Errorf(tErrBriefDeleteWith)
		}
		gid, err := briefs.Delete(ctx, in.Project)
		if err != nil {
			return nil, ProjectWriteOutput{}, err
		}
		w := s.push(ctx, "")
		return nil, ProjectWriteOutput{ProjectGID: gid, Sent: &w.Sent, Note: w.Note}, nil
	}
	if in.Title == nil && in.Markdown == nil {
		return nil, ProjectWriteOutput{}, i18n.Errorf(tErrBriefNothing)
	}
	gid, changed, err := briefs.Save(ctx, in.Project, app.BriefInput{Title: in.Title, Markdown: in.Markdown})
	if err != nil {
		var fe *app.FieldError
		if errors.As(err, &fe) {
			err = errors.New("markdown: " + fe.Err.Error())
		}
		return nil, ProjectWriteOutput{}, err
	}
	if !changed {
		return nil, ProjectWriteOutput{ProjectGID: gid, Note: tNoteNoChange.In(s.Lang)}, nil
	}
	w := s.push(ctx, "")
	return nil, ProjectWriteOutput{ProjectGID: gid, Sent: &w.Sent, Note: w.Note}, nil
}
