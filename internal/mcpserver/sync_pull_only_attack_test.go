package mcpserver

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/amasok/asagao/internal/asana"
	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/sync"
	"github.com/amasok/asagao/internal/wire"
)

// Nothing queued: pull_only (and a read-only server) says nothing of unsent changes.
func TestSyncPullOnlyNothingQueuedNoNote(t *testing.T) {
	for _, ro := range []bool{false, true} {
		st := seed(t)
		writes := 0
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.Method != http.MethodGet {
				writes++
			}
			if r.URL.Path == "/users/me" {
				fmt.Fprint(w, `{"data":{"gid":"me","name":"Me"}}`)
				return
			}
			fmt.Fprint(w, `{"data":[]}`)
		}))
		t.Cleanup(srv.Close)
		cs := connect(t, &Server{app: wire.AgentUseCases(st), ReadOnly: ro, Lang: i18n.En, Remote: remoteFor(func(context.Context) (*sync.Syncer, error) {
			api := asana.NewClient(srv.Client())
			api.BaseURL = srv.URL
			return &sync.Syncer{API: api, Store: st, Cfg: sync.Config{CompletedDays: 14}}, nil
		}, nil)})
		var out SyncOutput
		res := call(t, cs, "sync", map[string]any{"pull_only": true}, &out)
		if res.IsError {
			t.Fatalf("sync: %s", toolError(res))
		}
		if strings.Contains(out.Note, "pull only") || out.Result.Push.Remaining != 0 || writes != 0 {
			t.Errorf("read-only %v: note %q push %+v writes %d", ro, out.Note, out.Result.Push, writes)
		}
	}
}
