package mcpserver

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/google/jsonschema-go/jsonschema"

	"github.com/amasok/asagao/internal/readmodel"
)

// Every tool is added through addTool, so that its output schema describes a gid.Place as
// the boolean "local_only" flag it is written as (Issue #107).
func TestToolsAreAddedWithSchemaOptions(t *testing.T) {
	files, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range files {
		if strings.HasSuffix(f, "_test.go") || f == "schema.go" {
			continue
		}
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(string(b), "mcp.AddTool(") {
			t.Errorf("%s: calls mcp.AddTool; use addTool", f)
		}
	}
}

// The schema of a view's "local_only" is a boolean, as when the views had a bool, and it
// is not required (left out for Asana's things).
func TestLocalOnlySchemaIsBoolean(t *testing.T) {
	type out struct {
		Task    readmodel.TaskDetail  `json:"task"`
		Project readmodel.ProjectView `json:"project"`
	}
	s, err := jsonschema.For[out](schemaOptions)
	if err != nil {
		t.Fatal(err)
	}
	b, _ := json.Marshal(s)
	for _, p := range []string{"task", "project"} {
		v := s.Properties[p]
		if prop := v.Properties["local_only"]; prop == nil || prop.Type != "boolean" {
			t.Errorf("%s.local_only: %s", p, b)
		}
		if slices.Contains(v.Required, "local_only") {
			t.Errorf("%s.local_only is required: %s", p, b)
		}
	}
}
