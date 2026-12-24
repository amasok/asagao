package mcpserver

import (
	"context"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/amasok/asagao/internal/app"
	"github.com/amasok/asagao/internal/domain/rich"
	"github.com/amasok/asagao/internal/privfile"
	"github.com/amasok/asagao/internal/readmodel"
)

func (s *Server) deleteAttachment(ctx context.Context, _ *mcp.CallToolRequest, in DeleteAttachmentInput) (*mcp.CallToolResult, DeleteAttachmentOutput, error) {
	copies := s.usecases(ctx).Copies("", s.Now)
	if in.DryRun {
		a, task, err := copies.PlanDetach(ctx, in.GID)
		if err != nil {
			return nil, DeleteAttachmentOutput{}, err
		}
		a.LocalPath = "" // where it was downloaded is not the agent's
		return nil, DeleteAttachmentOutput{WriteOutput: WriteOutput{TaskGID: task, Note: tNoteDeleteAttachmentDryRun.In(s.Lang)},
			DryRun: true, Attachment: &a}, nil
	}
	if err := copies.Detach(ctx, in.GID); err != nil {
		return nil, DeleteAttachmentOutput{}, err
	}
	return nil, DeleteAttachmentOutput{WriteOutput: s.push(ctx, "")}, nil
}

// maxImageBytes keeps images returned to the model reasonably small.
const maxImageBytes = 4 << 20

func (s *Server) getAttachment(ctx context.Context, _ *mcp.CallToolRequest, in GetAttachmentInput) (*mcp.CallToolResult, AttachmentOutput, error) {
	var src app.AttachmentSource
	src, err := s.asana(ctx)
	if err != nil {
		d := s.remote().Downloaded("") // offline: cached files only
		if d == nil {
			return nil, AttachmentOutput{}, err
		}
		src = d
	}
	path, err := src.DownloadAttachment(ctx, in.TaskGID, in.GID)
	if err != nil {
		return nil, AttachmentOutput{}, err
	}
	out := AttachmentOutput{LocalPath: path}
	if a, err := s.query().GetAttachment(ctx, in.GID); err == nil {
		out.Name, out.IsImage = a.Name, a.IsImage
	} else if errors.Is(err, readmodel.ErrNotFound) {
		// not recorded: its task in Asana is not in the cache (e.g. an image copied from
		// another task); the cached file is named "<gid>-name"
		out.Name = strings.TrimPrefix(filepath.Base(path), in.GID+"-")
		out.IsImage = rich.IsImageName(out.Name)
	} else {
		return nil, AttachmentOutput{}, err
	}
	if !out.IsImage {
		return nil, out, nil
	}
	data, fi, err := privfile.ReadLimited(path, privfile.FollowLink, maxImageBytes, nil)
	tooLarge := errors.Is(err, privfile.ErrTooLarge)
	if tooLarge { // only its start, for what it is
		data, err = readHead(path)
	}
	if err != nil {
		return nil, out, err
	}
	mime := http.DetectContentType(data)
	if !strings.HasPrefix(mime, "image/") || tooLarge {
		out.Note = tNoteNotInline.F(s.Lang, mime, fi.Size())
		return nil, out, nil
	}
	res := &mcp.CallToolResult{Content: []mcp.Content{
		&mcp.ImageContent{Data: data, MIMEType: mime},
		&mcp.TextContent{Text: out.Name + " (" + path + ")"},
	}}
	return res, out, nil
}

// readHead reads as much of the start of the file path as http.DetectContentType looks at.
func readHead(path string) ([]byte, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return io.ReadAll(io.LimitReader(f, 512))
}

func (s *Server) uploadAttachment(ctx context.Context, _ *mcp.CallToolRequest, in UploadAttachmentInput) (*mcp.CallToolResult, WriteOutput, error) {
	// The file checked is the file copied: Open keeps it open (#114).
	f, err := s.Upload.Open(in.Path)
	if err != nil {
		return nil, WriteOutput{}, err
	}
	defer f.Close()
	copies := s.usecases(ctx).Copies(s.CacheDir, s.Now)
	if _, err := copies.AttachFile(ctx, in.TaskGID, f); err != nil {
		return nil, WriteOutput{}, err
	}
	return nil, s.push(ctx, in.TaskGID), nil
}
