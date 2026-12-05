package mcpserver

import (
	"context"
	"encoding/json"
	"errors"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/amasok/asagao/internal/privfile"
)

// maxOutLimit is the most tasks list_tasks writes to out's file (#163): it does not go
// through the conversation, so more than maxLimit.
const maxOutLimit = 5000

// outLimit is list_tasks' limit with out: maxOutLimit when it is not given.
func outLimit(n int) int {
	if n <= 0 || n > maxOutLimit {
		return maxOutLimit
	}
	return n
}

var errNoOutDir = errors.New("out is not available: the user has to start the server with asagao mcp --out-dir <folder> (a folder only for these files)")

// checkOut refuses out before anything is read: no folder to write in, or a name the
// folder does not take (the name comes from the agent; it is not echoed back).
func (s *Server) checkOut(name string) error {
	if s.OutDir == nil {
		return errNoOutDir
	}
	return privfile.ValidName(name)
}

// writeOut writes v as JSON to out's file and returns its path.
func (s *Server) writeOut(name string, v any) (string, error) {
	b, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return "", err
	}
	return s.OutDir.Write(name, append(b, '\n'))
}

// listTasksTool is list_tasks: with out, the result goes to the file, and only its count,
// path and note to the conversation.
func (s *Server) listTasksTool(ctx context.Context, req *mcp.CallToolRequest, in ListTasksInput) (*mcp.CallToolResult, TasksOutput, error) {
	if in.Out == "" {
		return s.listTasks(ctx, req, in)
	}
	if err := s.checkOut(in.Out); err != nil {
		return nil, TasksOutput{}, err
	}
	res, out, err := s.listTasks(ctx, req, in)
	if err != nil || (res != nil && res.IsError) {
		return res, out, err
	}
	path, err := s.writeOut(in.Out, out)
	if err != nil {
		return nil, TasksOutput{}, err
	}
	return nil, TasksOutput{Count: out.Count, Note: out.Note, Path: path}, nil
}

// getTaskTool is get_task: with out, the task goes to the file, and only its path to the
// conversation.
func (s *Server) getTaskTool(ctx context.Context, req *mcp.CallToolRequest, in GetTaskInput) (*mcp.CallToolResult, GetTaskOutput, error) {
	if in.Out == "" {
		return s.getTask(ctx, req, in)
	}
	if err := s.checkOut(in.Out); err != nil {
		return nil, GetTaskOutput{}, err
	}
	res, out, err := s.getTask(ctx, req, in)
	if err != nil || (res != nil && res.IsError) {
		return res, out, err
	}
	path, err := s.writeOut(in.Out, out)
	if err != nil {
		return nil, GetTaskOutput{}, err
	}
	return nil, GetTaskOutput{Path: path, Count: 1, Note: out.Note}, nil
}
