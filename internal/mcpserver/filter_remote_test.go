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
	"github.com/amasok/asagao/internal/wire"
)

// With remote, a tag or custom field the cache lacks may come with the tasks Asana finds
// (a project not synced): the filter takes them, and only when nothing is found is the
// unknown name an error (#237).
func TestSearchTasksRemoteNamesFromAsana(t *testing.T) {
	st := seed(t)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.Method + " " + r.URL.Path {
		case "GET /workspaces/w1/tasks/search":
			fmt.Fprint(w, `{"data":[{"gid":"t9"}]}`)
		case "GET /tasks/t9":
			fmt.Fprint(w, `{"data":{"gid":"t9","name":"古い見積もり","workspace":{"gid":"w1"},
				"tags":[{"gid":"g7","name":"外のタグ"}],
				"custom_fields":[{"gid":"cf7","name":"外の項目","resource_subtype":"text","text_value":"あり","display_value":"あり"}]}}`)
		default:
			w.WriteHeader(http.StatusNotFound)
			fmt.Fprintf(w, `{"errors":[{"message":"not in the fake: %s %s"}]}`, r.Method, r.URL.Path)
		}
	}))
	t.Cleanup(srv.Close)
	s := &Server{app: wire.AgentUseCases(st), ReadOnly: true, Remote: remoteFor(func(context.Context) (*sync.Syncer, error) {
		api := asana.NewClient(srv.Client())
		api.BaseURL, api.MaxRetries = srv.URL, 0
		return &sync.Syncer{API: api, Store: st, PullOnly: true}, nil
	}, nil)}
	cs := connectEn(t, s)
	for _, args := range []map[string]any{
		{"query": "見積もり", "remote": true, "field": "外の項目=あり"},
		{"query": "見積もり", "remote": true, "tag": "外のタグ"},
	} {
		var out SearchOutput
		res := call(t, cs, "search_tasks", args, &out)
		if res.IsError || out.Count != 1 || out.Tasks[0].GID != "t9" {
			t.Errorf("%v: %s %+v", args, toolError(res), out)
		}
	}
	// nothing found, and the name is still unknown: the error, as without remote
	res := call(t, cs, "search_tasks", map[string]any{"query": "見積もり", "remote": true, "field": "ない項目"}, nil)
	if msg := toolError(res); !strings.Contains(msg, "ない項目") {
		t.Errorf("unknown field with remote: %q", msg)
	}
	// without remote the name is checked first
	res = call(t, cs, "search_tasks", map[string]any{"query": "見積もり", "tag": "ないタグ"}, nil)
	if msg := toolError(res); !strings.Contains(msg, "ないタグ") {
		t.Errorf("unknown tag: %q", msg)
	}
}
