package mcpserver

import (
	"context"
	"reflect"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/termsafe"
)

// addTool is mcp.AddTool without an output schema (Issue #239): the result is still
// written as JSON (structuredContent and its text), but tools/list does not describe it.
// The schemas were most of tools/list (157KB of 227KB) and said nothing an agent reads;
// the descriptions and docs/mcp.md say what comes back. Every tool is added through here
// (TestToolsAreAddedThroughAddTool). The error a handler returns is written in s.Lang (the
// SDK shows err.Error(), #184).
func addTool[In, Out any](s *Server, srv *mcp.Server, t *mcp.Tool, h mcp.ToolHandlerFor[In, Out]) {
	name := t.Name
	s.registered = append(s.registered, name)
	t.OutputSchema = nil
	// Out is given to the SDK as any, so that it makes no schema of it (mcp.AddTool).
	mcp.AddTool(srv, t, func(ctx context.Context, req *mcp.CallToolRequest, in In) (*mcp.CallToolResult, any, error) {
		// The record of the writes (audit.go): who calls, one call, and its note.
		notes := &auditNotes{}
		ctx = s.auditCall(ctx, name, notes)
		res, out, err := h(ctx, req, in)
		note := s.auditDone(ctx, name, req, res, err, notes)
		err = localize(s.Lang, err)
		cleanNote(&out)
		if note != "" {
			res, out, err = withAuditNote(res, out, err, note)
		}
		return res, out, err
	})
}

// cleanNote drops the terminal control characters from the Note of *out, a struct or a
// pointer to one: a note can say an error with text from outside (i18n.Message(err)), and
// JSON leaves DEL, the C1 controls and bidi characters as they are (Issue #201).
func cleanNote[Out any](out *Out) {
	v := reflect.ValueOf(out).Elem()
	if v.Kind() == reflect.Pointer && !v.IsNil() {
		v = v.Elem()
	}
	if v.Kind() != reflect.Struct {
		return
	}
	if f := v.FieldByName("Note"); f.IsValid() && f.CanSet() && f.Kind() == reflect.String {
		f.SetString(termsafe.String(f.String()))
	}
}

// localize writes err in l when it can (i18n.Message); the error stays underneath, so
// errors.Is and errors.As still see it. The text has no terminal control characters: an
// error can carry what the agent passed (a gid, a path) or what a service said (Issue #201).
func localize(l i18n.Lang, err error) error {
	if err == nil {
		return nil
	}
	msg := i18n.Message(l, err)
	safe := termsafe.String(msg)
	if _, ok := err.(i18n.Localizer); !ok && safe == msg {
		return err
	}
	return &localizedError{msg: safe, err: err}
}

type localizedError struct {
	msg string
	err error
}

func (e *localizedError) Error() string { return e.msg }
func (e *localizedError) Unwrap() error { return e.err }
