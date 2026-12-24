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

// The sync tool, with one project Asana refuses: it succeeds, result.skipped has the
// project, and the note names it (in the server's language, with no control character).
func TestAttackSyncToolReportsSkippedProject(t *testing.T) {
	for _, lang := range []i18n.Lang{i18n.En, i18n.Ja} {
		st := seed(t)
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			q := r.URL.Query()
			switch {
			case r.URL.Path == "/users/me":
				fmt.Fprint(w, `{"data":{"gid":"me","name":"Me"}}`)
			case r.URL.Path == "/workspaces":
				fmt.Fprint(w, `{"data":[{"gid":"w1","name":"WS"}]}`)
			case r.URL.Path == "/projects":
				fmt.Fprint(w, `{"data":[{"gid":"q1","name":"Good","members":[{"gid":"me"}]},
					{"gid":"q2","name":"Bad\u001b[31m\nname","members":[{"gid":"me"}]}]}`)
			case r.URL.Path == "/events":
				w.WriteHeader(http.StatusPreconditionFailed)
				fmt.Fprintf(w, `{"errors":[{"message":"x"}],"sync":"T-%s"}`, q.Get("resource"))
			case r.URL.Path == "/projects/q2/sections" || (r.URL.Path == "/tasks" && q.Get("project") == "q2"):
				w.WriteHeader(http.StatusForbidden)
				fmt.Fprint(w, `{"errors":[{"message":"no"}]}`)
			default:
				fmt.Fprint(w, `{"data":[]}`)
			}
		}))
		cs := connect(t, &Server{app: wire.AgentUseCases(st), Lang: lang, Remote: remoteFor(func(context.Context) (*sync.Syncer, error) {
			api := asana.NewClient(srv.Client())
			api.BaseURL = srv.URL
			api.MaxRetries = 0
			return &sync.Syncer{API: api, Store: st, Cfg: sync.Config{CompletedDays: 14, AllProjects: true}}, nil
		}, nil)})
		var out SyncOutput
		res := call(t, cs, "sync", nil, &out)
		srv.Close()
		if res.IsError {
			t.Fatalf("%v: sync failed: %+v", lang, res.Content)
		}
		if len(out.Result.Skipped) != 1 || out.Result.Skipped[0].GID != "q2" || out.Result.Skipped[0].Reason != "forbidden" {
			t.Fatalf("%v: skipped %+v", lang, out.Result.Skipped)
		}
		if !strings.Contains(out.Note, "Bad[31m name") || strings.ContainsAny(out.Note, "\x1b\n") {
			t.Errorf("%v: note %q", lang, out.Note)
		}
		want := "Could not sync 1 project"
		if lang == i18n.Ja {
			want = "1 件のプロジェクトを同期できませんでした"
		}
		if !strings.Contains(out.Note, want) {
			t.Errorf("%v: note %q lacks %q", lang, out.Note, want)
		}
	}
}
