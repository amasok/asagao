package mcpserver

import (
	"context"
	"reflect"

	"github.com/google/jsonschema-go/jsonschema"
	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/amasok/asagao/internal/domain/gid"
	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/readmodel"
	"github.com/amasok/asagao/internal/termsafe"
)

// schemaOptions are how the output schemas of the tools are made from their Go types.
// The SDK makes them with no options, and would describe a gid.Place (an int) as an
// integer; it is written as the "local_only" flag the views have always had, a boolean
// (Issue #107), so its schema says so, as when the views had a bool.
var schemaOptions = &jsonschema.ForOptions{TypeSchemas: map[reflect.Type]*jsonschema.Schema{
	reflect.TypeFor[gid.Place](): {Type: "boolean"},
	// A warning of a sync or a push is written as its text (readmodel.Warning.MarshalJSON).
	reflect.TypeFor[readmodel.Warning](): {Type: "string"},
}}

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

// addTool is mcp.AddTool with the output schema made with schemaOptions (when the tool
// does not give its own). Every tool is added through here (TestToolsAreAddedWithSchemaOptions).
// The error a handler returns is written in s.Lang (the SDK shows err.Error(), #184).
func addTool[In, Out any](s *Server, srv *mcp.Server, t *mcp.Tool, h mcp.ToolHandlerFor[In, Out]) {
	if t.OutputSchema == nil && reflect.TypeFor[Out]() != reflect.TypeFor[any]() {
		sc, err := jsonschema.For[Out](schemaOptions)
		if err != nil {
			panic("mcpserver: output schema of " + t.Name + ": " + err.Error()) // as mcp.AddTool does
		}
		t.OutputSchema = sc
	}
	name := t.Name
	s.registered = append(s.registered, name)
	if _, remote := remoteWriteTools[name]; remote && s.approvalNoted {
		t.Description += approvalToolNote // Issue #246
	}
	mcp.AddTool(srv, t, func(ctx context.Context, req *mcp.CallToolRequest, in In) (*mcp.CallToolResult, Out, error) {
		// The record of the writes (audit.go): who calls, one call, and its note.
		notes := &auditNotes{}
		ctx = s.auditCall(ctx, name, notes)
		res, out, err := h(ctx, req, in)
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
			return withAuditNote(res, out, err, note)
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
