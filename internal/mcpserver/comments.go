package mcpserver

import (
	"context"
	"regexp"
	"strings"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/amasok/asagao/internal/app"
	"github.com/amasok/asagao/internal/i18n"
)

func (s *Server) addComment(ctx context.Context, _ *mcp.CallToolRequest, in AddCommentInput) (*mcp.CallToolResult, WriteOutput, error) {
	if app.OnGitHub(in.GID) { // Issue #327
		out, err := s.addGitHubComment(ctx, in)
		return nil, out, err
	}
	out, err := s.commentWrite(ctx, "add_comment", app.CommentOp{Op: app.CommentOpAdd, GID: in.GID, MD: in.Text}, in.DryRun, in.Confirm)
	if err != nil || in.DryRun {
		return nil, out, err
	}
	if note := s.query().ThreadNote(ctx, s.Lang, in.GID); note != "" && !out.LocalOnly { // posted to Asana: say where the thread is
		out.Note = strings.TrimSpace(out.Note + " " + note)
	}
	return nil, out, nil
}

func (s *Server) updateComment(ctx context.Context, _ *mcp.CallToolRequest, in UpdateCommentInput) (*mcp.CallToolResult, WriteOutput, error) {
	out, err := s.commentWrite(ctx, "update_comment", app.CommentOp{Op: app.CommentOpEdit, GID: in.GID, MD: in.Text}, in.DryRun, in.Confirm)
	return nil, out, err
}

func (s *Server) deleteComment(ctx context.Context, _ *mcp.CallToolRequest, in DeleteCommentInput) (*mcp.CallToolResult, WriteOutput, error) {
	out, err := s.commentWrite(ctx, "delete_comment", app.CommentOp{Op: app.CommentOpDelete, GID: in.GID}, in.DryRun, in.Confirm)
	return nil, out, err
}

// commentWrite is a comment tool's (named tool) dry run, or its write (with confirm, or
// without one).
func (s *Server) commentWrite(ctx context.Context, tool string, op app.CommentOp, dryRun bool, confirm *string) (WriteOutput, error) {
	if dryRun && confirm != nil {
		return WriteOutput{}, errDryRunConfirm
	}
	if confirm != nil && strings.TrimSpace(*confirm) == "" {
		return WriteOutput{}, errConfirmEmpty
	}
	comments := s.usecases(ctx).Comments(s.Now)
	if dryRun {
		plan, err := comments.Plan(ctx, op)
		if err != nil {
			return WriteOutput{}, deskError(err)
		}
		return commentDryRunOutput(s.Lang, tool, plan), nil
	}
	r, err := comments.Write(ctx, op, confirm)
	if err != nil {
		return WriteOutput{}, deskError(err)
	}
	task := ""
	if op.Op == app.CommentOpAdd {
		task = op.GID
	}
	return s.written(ctx, r, task), nil
}

// commentDryRunOutput is what plan would write, with its token and what to do next.
func commentDryRunOutput(l i18n.Lang, tool string, plan app.CommentPlan) WriteOutput {
	out := WriteOutput{TaskGID: plan.TaskGID, LocalOnly: plan.LocalOnly, CommentDryRun: &plan, Confirm: plan.Confirm}
	if plan.Op == app.CommentOpDelete {
		out.Note = tNoteCommentDeleteDryRun.In(l)
	} else {
		out.Note = tNoteCommentWriteDryRun.F(l, tool)
	}
	if plan.UnsafeLinks() {
		out.Note += tNoteUnsafeLinks.In(l)
	}
	if plan.Op != app.CommentOpDelete && len(plan.Mentions) == 0 && bareMention.MatchString(plan.Text) {
		out.Note += tNoteBareMention.In(l) // "@name" mentions no one (#236)
	}
	return out
}

// bareMention is an "@name" at the start of the text or after a space (not an email
// address): it is plain text, not a mention.
var bareMention = regexp.MustCompile(`(^|\s)@[^\s@]+`)
