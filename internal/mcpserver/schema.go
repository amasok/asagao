package mcpserver

import (
	"reflect"

	"github.com/google/jsonschema-go/jsonschema"
	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/amasok/asagao/internal/domain/gid"
)

// schemaOptions are how the output schemas of the tools are made from their Go types.
// The SDK makes them with no options, and would describe a gid.Place (an int) as an
// integer; it is written as the "local_only" flag the views have always had, a boolean
// (Issue #107), so its schema says so, as when the views had a bool.
var schemaOptions = &jsonschema.ForOptions{TypeSchemas: map[reflect.Type]*jsonschema.Schema{
	reflect.TypeFor[gid.Place](): {Type: "boolean"},
}}

// addTool is mcp.AddTool with the output schema made with schemaOptions (when the tool
// does not give its own). Every tool is added through here (TestToolsAreAddedWithSchemaOptions).
func addTool[In, Out any](srv *mcp.Server, t *mcp.Tool, h mcp.ToolHandlerFor[In, Out]) {
	if t.OutputSchema == nil && reflect.TypeFor[Out]() != reflect.TypeFor[any]() {
		s, err := jsonschema.For[Out](schemaOptions)
		if err != nil {
			panic("mcpserver: output schema of " + t.Name + ": " + err.Error()) // as mcp.AddTool does
		}
		t.OutputSchema = s
	}
	mcp.AddTool(srv, t, h)
}
