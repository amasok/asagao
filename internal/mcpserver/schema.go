package mcpserver

import (
	"context"
	"encoding/json"
	"reflect"

	"github.com/google/jsonschema-go/jsonschema"
	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/amasok/asagao/internal/domain/approval"
	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/termsafe"
)

// inputSchemaWith is the input schema the SDK makes from In, with the descriptions of the
// properties in descs replaced: for a tool whose arguments share a type with another's
// but not their meaning (search_tasks' defaults, #236). A name In does not have panics.
func inputSchemaWith[In any](descs map[string]string) *jsonschema.Schema {
	sc, err := jsonschema.For[In](&jsonschema.ForOptions{})
	if err != nil {
		panic("mcpserver: input schema: " + err.Error())
	}
	for name, d := range descs {
		p, ok := sc.Properties[name]
		if !ok {
			panic("mcpserver: input schema has no property " + name)
		}
		p.Description = d
	}
	return sc
}

// addTool is mcp.AddTool without an output schema (Issue #239): the result is still
// written as JSON (structuredContent and its text), but tools/list does not describe it.
// The schemas were most of tools/list (157KB of 227KB) and said nothing an agent reads;
// the descriptions and docs/mcp.md say what comes back. Every tool is added through here
// (TestToolsAreAddedThroughAddTool). The error a handler returns is written in s.Lang (the
// SDK shows err.Error(), #184).
//
// spec is what the tool is (specOf, toolspec.go): t's name and annotations are its. One
// that does not say what it writes, or a write on a --read-only server, is a mistake of
// the program: it panics, as the server starts.
func addTool[In, Out any](s *Server, srv *mcp.Server, spec toolSpec, t *mcp.Tool, h mcp.ToolHandlerFor[In, Out]) {
	if err := spec.check(); err != nil {
		panic(err)
	}
	name := spec.Name
	if t.Name != "" || t.Annotations != nil {
		panic("mcpserver: tool " + name + ": its name and annotations come from its spec")
	}
	if s.ReadOnly && spec.Kind.writes() {
		panic("mcpserver: tool " + name + " writes, and the server is read-only")
	}
	t.Name, t.Annotations = name, spec.annotations(s.OutDir != nil)
	s.registered = append(s.registered, name)
	s.outTypes = append(s.outTypes, reflect.TypeFor[Out]())
	laned := spec.Kind == kindRemoteWrite
	if laned && s.approvalNoted {
		t.Description += approvalToolNote // Issue #246
	}
	if laned && s.PullOnly {
		t.Description += pullOnlyToolNote.In(i18n.En) // Issue #272: "sent at once" above does not hold here
	}
	if laned {
		t.InputSchema = withLane[In](t.InputSchema) // Issue #303
	}
	t.OutputSchema = nil
	// Out is given to the SDK as any, so that it makes no schema of it (mcp.AddTool).
	mcp.AddTool(srv, t, func(ctx context.Context, req *mcp.CallToolRequest, in In) (*mcp.CallToolResult, any, error) {
		// The record of the writes (audit.go): who calls, one call, and its note. The lane
		// of a tool that may queue an approval (Issue #303): the call's, else the server's;
		// one not well formed writes nothing, whether approval is required or not.
		notes := &auditNotes{}
		lane, laneErr := s.Lane, error(nil)
		if laned {
			lane, laneErr = s.callLane(req)
		}
		ctx = s.auditCall(ctx, name, lane, notes)
		var res *mcp.CallToolResult
		var out Out
		var err error
		if laneErr != nil {
			err = laneErr
		} else {
			res, out, err = h(ctx, req, in)
		}
		// The call ended: its writes awaiting approval are said, and their approval sealed
		// (Issue #246).
		if err == nil {
			s.markAwaiting(ctx, &out)
		} else {
			err = s.awaitingErr(ctx, err) // what it queued before it failed is said too
		}
		s.endApproval(ctx)
		note := s.auditDone(ctx, name, req, res, err, notes)
		err = localize(s.Lang, err)
		cleanNote(&out)
		if note != "" {
			// a TextContent of its own on success: the tools/call middleware leaves it as
			// it is, so it names the tools by their public names here (Issue #258)
			note = s.ToolPrefix.Text(note)
			res, out, err = withAuditNote(res, out, err, note)
		}
		return res, out, err
	})
}

// laneArg is the argument lane of the tools that may queue an approval (Issue #303,
// design.md 2.2): not a field of their inputs, so that the read tools sharing a type
// never show it; addTool adds it to their schemas and reads it from the call.
const laneArg = "lane"

// laneDesc is short: it is on every write tool (the instructions say more).
const laneDesc = "optional: the lane label of the approval this call may queue (overrides the server's)"

// withLane is the input schema of In (sc, or the one the SDK makes) with the argument lane.
func withLane[In any](sc any) *jsonschema.Schema {
	var s *jsonschema.Schema
	switch v := sc.(type) {
	case nil:
		var err error
		if s, err = jsonschema.For[In](&jsonschema.ForOptions{}); err != nil {
			panic("mcpserver: input schema: " + err.Error())
		}
	case *jsonschema.Schema:
		s = v
	default:
		panic("mcpserver: input schema of a write tool is not a *jsonschema.Schema")
	}
	if _, ok := s.Properties[laneArg]; ok {
		panic("mcpserver: input already has " + laneArg)
	}
	if s.Properties == nil {
		s.Properties = map[string]*jsonschema.Schema{}
	}
	n := 64
	s.Properties[laneArg] = &jsonschema.Schema{Type: "string", MaxLength: &n, Description: laneDesc}
	return s
}

// callLane is the lane of the call req: its argument lane when given (not ""), else the
// server's (--lane). approval.ErrBadLane when the argument is not a lane.
func (s *Server) callLane(req *mcp.CallToolRequest) (string, error) {
	if req == nil || req.Params == nil || len(req.Params.Arguments) == 0 {
		return s.Lane, nil
	}
	var args struct {
		Lane *string `json:"lane"`
	}
	// The SDK checked the arguments against the schema already; should they not be read here,
	// the call must not go on under another lane than the one it may have given.
	if err := json.Unmarshal(req.Params.Arguments, &args); err != nil {
		return "", approval.ErrBadLane
	}
	if args.Lane == nil || *args.Lane == "" {
		return s.Lane, nil
	}
	if !approval.ValidLane(*args.Lane) {
		return "", approval.ErrBadLane
	}
	return *args.Lane, nil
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
