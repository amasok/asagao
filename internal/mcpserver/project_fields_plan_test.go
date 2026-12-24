package mcpserver

import (
	"context"
	"strings"
	"testing"

	"github.com/amasok/asagao/internal/wire"
)

// Issue #238: get_project says why custom_fields is empty when Asana answered the fetch of
// the project's field settings with 402; without a 402 it says nothing of the plan.
func TestGetProjectFieldsPlanNote(t *testing.T) {
	for _, refused := range []bool{true, false} {
		st, ctx := seedProjects(t), context.Background()
		if err := st.ReplaceProjectCustomFields(ctx, "p1", nil); err != nil {
			t.Fatal(err)
		}
		if err := st.SetProjectCustomFieldsRefused(ctx, "p1", refused); err != nil {
			t.Fatal(err)
		}
		cs := connectEn(t, &Server{app: wire.AgentUseCases(st)})
		var out ProjectOutput
		call(t, cs, "get_project", map[string]any{"project": "p1", "include_available_fields": true}, &out)
		if len(out.CustomFields) != 0 {
			t.Fatalf("custom_fields = %+v", out.CustomFields)
		}
		if got := strings.Contains(out.Note, "free plan"); got != refused {
			t.Fatalf("refused %v: note %q", refused, out.Note)
		}
	}
}
