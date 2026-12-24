package mcpserver

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/amasok/asagao/internal/asana"
	"github.com/amasok/asagao/internal/sync"
	"github.com/amasok/asagao/internal/ui/format"
	"github.com/amasok/asagao/internal/wire"
)

// #285: a milestone change taken out of a push (Asana has a start date) is counted in the
// note as withdrawn, not as deleted in Asana; a deletion in the same call still is.
func TestAttackMCPNoteCountsWithdrawnApart(t *testing.T) {
	st := seed(t)
	st.SetDescribeChange(format.DescribeChangeNow)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/users/me":
			fmt.Fprint(w, `{"data":{"gid":"me","name":"Me"}}`)
		case r.URL.Path == "/tasks/t1" && r.Method == http.MethodGet:
			fmt.Fprint(w, `{"data":{"gid":"t1","name":"ソファを買う","due_on":"2026-11-20","start_on":"2026-11-10","resource_subtype":"default_task","modified_at":"2026-11-13T00:00:00Z","workspace":{"gid":"w1"}}}`)
		default:
			w.WriteHeader(http.StatusNotFound)
			fmt.Fprint(w, `{"errors":[{"message":"task not found"}]}`)
		}
	}))
	t.Cleanup(srv.Close)
	remote := remoteFor(func(context.Context) (*sync.Syncer, error) {
		api := asana.NewClient(srv.Client())
		api.BaseURL = srv.URL
		api.MaxRetries = 0
		return &sync.Syncer{API: api, Store: st, Cfg: sync.Config{CompletedDays: 14}}, nil
	}, nil)
	cs := connectEn(t, &Server{app: wire.AgentUseCases(st), Remote: remote, Lang: 0})
	var w WriteOutput
	call(t, cs, "update_task", map[string]any{"gid": "t1", "resource_subtype": "milestone"}, &w)
	if len(w.Discarded) != 1 || !w.Discarded[0].Withdrawn() || w.Discarded[0].Reason == "" {
		t.Fatalf("output = %+v", w)
	}
	if !strings.Contains(w.Note, "withdrawn") || strings.Contains(w.Note, "deleted in Asana") {
		t.Errorf("note = %q", w.Note)
	}
	// a deletion alone is still counted as a deletion
	var d WriteOutput
	call(t, cs, "update_task", map[string]any{"gid": "t2", "completed": true}, &d)
	if len(d.Discarded) != 1 || d.Discarded[0].Withdrawn() || !strings.Contains(d.Note, "deleted in Asana") || strings.Contains(d.Note, "withdrawn") {
		t.Errorf("deleted: %+v", d)
	}
}
