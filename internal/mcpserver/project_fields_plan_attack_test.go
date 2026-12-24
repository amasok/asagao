package mcpserver

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/amasok/asagao/internal/wire"
)

// The 402 note joins the notes of failed status/overview fetches with "; ", once each, and
// is not shown when the project has fields.
func TestAttackFieldsPlanNoteChains(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
	}))
	t.Cleanup(srv.Close)
	st, ctx := seedProjects(t), context.Background()
	if err := st.ReplaceProjectCustomFields(ctx, "p1", nil); err != nil {
		t.Fatal(err)
	}
	if err := st.SetProjectCustomFieldsRefused(ctx, "p1", true); err != nil {
		t.Fatal(err)
	}
	s, _ := pinServer(t, st, srv, false)
	cs := connectEn(t, s)
	var out ProjectOutput
	call(t, cs, "get_project", map[string]any{"project": "p1"}, &out)
	parts := strings.SplitN(out.Note, "; ", 3)
	if len(parts) != 3 || !strings.HasPrefix(parts[0], "status updates from the local cache") ||
		!strings.HasPrefix(parts[1], "overview from the local cache") || !strings.HasPrefix(parts[2], "custom_fields is empty") {
		t.Fatalf("note = %q", out.Note)
	}
	if strings.HasPrefix(out.Note, "; ") || strings.Count(out.Note, "free plan") != 1 {
		t.Fatalf("note = %q", out.Note)
	}
}

// A GitHub-less offline project with only the 402 note: no leading "; ".
func TestAttackFieldsPlanNoteAlone(t *testing.T) {
	st, ctx := seedProjects(t), context.Background()
	if err := st.SetProjectCustomFieldsRefused(ctx, "p1", true); err != nil {
		t.Fatal(err)
	}
	cs := connectEn(t, &Server{app: wire.AgentUseCases(st)})
	var out ProjectOutput
	call(t, cs, "get_project", map[string]any{"project": "p1"}, &out)
	if strings.HasPrefix(out.Note, ";") || !strings.HasPrefix(out.Note, "custom_fields is empty") {
		t.Fatalf("note = %q", out.Note)
	}
}
