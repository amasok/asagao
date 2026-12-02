package mcpserver

import (
	"context"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

func (s *Server) addComment(ctx context.Context, _ *mcp.CallToolRequest, in AddCommentInput) (*mcp.CallToolResult, WriteOutput, error) {
	comments := s.usecases(ctx).Comments(s.Now)
	r, err := comments.Add(ctx, in.GID, in.Text)
	if err != nil {
		return nil, WriteOutput{}, deskError(err)
	}
	return nil, s.written(ctx, r, in.GID), nil
}

func (s *Server) updateComment(ctx context.Context, _ *mcp.CallToolRequest, in UpdateCommentInput) (*mcp.CallToolResult, WriteOutput, error) {
	comments := s.usecases(ctx).Comments(s.Now)
	r, err := comments.Edit(ctx, in.GID, in.Text)
	if err != nil {
		return nil, WriteOutput{}, deskError(err)
	}
	return nil, s.written(ctx, r, ""), nil
}

func (s *Server) deleteComment(ctx context.Context, _ *mcp.CallToolRequest, in DeleteInput) (*mcp.CallToolResult, WriteOutput, error) {
	comments := s.usecases(ctx).Comments(s.Now)
	r, err := comments.Delete(ctx, in.GID)
	if err != nil {
		return nil, WriteOutput{}, deskError(err)
	}
	return nil, s.written(ctx, r, ""), nil
}
