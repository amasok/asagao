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

// sync with pull_only (Issue #272) sends none of the queued changes, pulls, and says in
// note how many it left; without it, the same server sends them.
func TestSyncPullOnlyLeavesQueued(t *testing.T) {
	for _, tc := range []struct {
		name     string
		readOnly bool
		args     map[string]any
		sends    bool
	}{
		{"pull_only", false, map[string]any{"pull_only": true}, false},
		{"read-only", true, map[string]any{}, false},
		{"default", false, map[string]any{}, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			st := seed(t)
			ctx := context.Background()
			if err := st.UpdateTaskLocal(ctx, "t1", map[string]any{"completed": true}, testNow); err != nil {
				t.Fatal(err)
			}
			var writes, gets int
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Method != http.MethodGet {
					writes++
					fmt.Fprint(w, `{"data":{"gid":"t1","completed":true}}`)
					return
				}
				gets++
				switch r.URL.Path {
				case "/users/me":
					fmt.Fprint(w, `{"data":{"gid":"me","name":"Me"}}`)
				default:
					fmt.Fprint(w, `{"data":[]}`)
				}
			}))
			t.Cleanup(srv.Close)
			cs := connect(t, &Server{app: wire.AgentUseCases(st), ReadOnly: tc.readOnly, Lang: i18n.En, Remote: remoteFor(func(context.Context) (*sync.Syncer, error) {
				api := asana.NewClient(srv.Client())
				api.BaseURL = srv.URL
				return &sync.Syncer{API: api, Store: st, Cfg: sync.Config{CompletedDays: 14}}, nil
			}, nil)})
			var out SyncOutput
			res := call(t, cs, "sync", tc.args, &out)
			if res.IsError {
				t.Fatalf("sync: %s", toolError(res))
			}
			if gets == 0 {
				t.Error("sync should pull from Asana")
			}
			if tc.sends {
				// (the fake's answer may not settle it: what counts is that it was tried)
				if p := out.Result.Push; p.Sent+p.Failed+p.Conflicts != 1 || p.Remaining != 0 || strings.Contains(out.Note, "pull only") {
					t.Errorf("a plain sync should send: push=%+v note=%q", out.Result.Push, out.Note)
				}
				return
			}
			if writes != 0 {
				t.Errorf("a pull-only sync sent %d write(s) to Asana", writes)
			}
			if out.Result.Push.Remaining != 1 || out.Status.Pending != 1 {
				t.Errorf("the change should stay queued: push=%+v status=%+v", out.Result.Push, out.Status)
			}
			if !strings.Contains(out.Note, "pull only: 1 queued change(s) were not sent") {
				t.Errorf("note = %q", out.Note)
			}
		})
	}
}

// The sync tool says what pull_only does, and that it does nothing on a read-only server.
func TestSyncDescribesPullOnly(t *testing.T) {
	for _, ro := range []bool{false, true} {
		cs := connect(t, &Server{app: wire.AgentUseCases(seed(t)), ReadOnly: ro})
		tools, err := cs.ListTools(context.Background(), nil)
		if err != nil {
			t.Fatal(err)
		}
		want := "pull_only=true only pulls"
		if ro {
			want = "pull_only has no effect"
		}
		found := false
		for _, tool := range tools.Tools {
			if tool.Name == "sync" {
				found = true
				if !strings.Contains(tool.Description, want) {
					t.Errorf("read-only %v: description %q lacks %q", ro, tool.Description, want)
				}
			}
		}
		if !found {
			t.Fatal("no sync tool")
		}
	}
}
