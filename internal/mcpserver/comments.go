package mcpserver

import (
	"context"
	"strings"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/amasok/asagao/internal/app"
)

// The notes of a comment's dry run (Issue #191).
const (
	noteCommentDryRun = "dry run: nothing was written. Show the user the task, the text and each link's href, and wait for their answer; " +
		"if they agree, call %s again with the same arguments and this confirm"
	noteCommentDeleteDryRun = "dry run: nothing was deleted. Show the user the task and the comment, and wait for their answer; " +
		"if they agree, call delete_comment again with the same gid and this confirm"
	noteUnsafeLinks = " A link marked unsafe_scheme goes elsewhere than http, https or mailto (javascript:, say): tell the user."
)

func (s *Server) addComment(ctx context.Context, _ *mcp.CallToolRequest, in AddCommentInput) (*mcp.CallToolResult, WriteOutput, error) {
	out, err := s.commentWrite(ctx, "add_comment", app.CommentOp{Op: app.CommentOpAdd, GID: in.GID, MD: in.Text}, in.DryRun, in.Confirm)
	if err != nil || in.DryRun {
		return nil, out, err
	}
	if note := s.query().ThreadNote(ctx, in.GID); note != "" && !out.LocalOnly { // posted to Asana: say where the thread is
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
		return commentDryRunOutput(tool, plan), nil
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
func commentDryRunOutput(tool string, plan app.CommentPlan) WriteOutput {
	out := WriteOutput{TaskGID: plan.TaskGID, LocalOnly: plan.LocalOnly, CommentDryRun: &plan, Confirm: plan.Confirm}
	if plan.Op == app.CommentOpDelete {
		out.Note = noteCommentDeleteDryRun
	} else {
		out.Note = strings.Replace(noteCommentDryRun, "%s", tool, 1)
	}
	if plan.UnsafeLinks() {
		out.Note += noteUnsafeLinks
	}
	return out
}
