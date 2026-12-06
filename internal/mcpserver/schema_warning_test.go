package mcpserver

import (
	"encoding/json"
	"testing"

	"github.com/google/jsonschema-go/jsonschema"

	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/readmodel"
)

var tSchemaWarning = i18n.New("警告 %s", "warning %s")

// The sync's output with warnings (written as strings) passes its own output schema, as
// the SDK checks it: a warning is not an object (Issue #184).
func TestSyncOutputWithWarningsFitsItsSchema(t *testing.T) {
	s, err := jsonschema.For[SyncOutput](schemaOptions)
	if err != nil {
		t.Fatal(err)
	}
	rs, err := s.Resolve(nil)
	if err != nil {
		t.Fatal(err)
	}
	w := readmodel.NewWarning(tSchemaWarning, "x")
	out := SyncOutput{Result: readmodel.SyncResult{Providers: []readmodel.PlaceSyncResult{{
		Place: "github", Warnings: []readmodel.Warning{w},
		Push: &readmodel.PushResult{Warnings: []readmodel.Warning{w}},
	}}}}
	b, err := json.Marshal(out)
	if err != nil {
		t.Fatal(err)
	}
	var v any
	if err := json.Unmarshal(b, &v); err != nil {
		t.Fatal(err)
	}
	if err := rs.Validate(v); err != nil {
		t.Errorf("%v\n%s", err, b)
	}
}
