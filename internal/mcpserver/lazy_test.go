package mcpserver

import (
	"context"
	"github.com/amasok/asagao/internal/wire"
	"net/http"
	"strings"
	"testing"

	"github.com/amasok/asagao/internal/asana"
	"github.com/amasok/asagao/internal/readmodel"
	"github.com/amasok/asagao/internal/sync"
	"github.com/amasok/asagao/internal/testsupport/fakeasana"
)

// #54: list_tasks on a project whose tasks are not cached fetches them first (online), or
// says they are missing (offline); search_tasks says how many projects it did not look in.

func lazyServer(t *testing.T) (*fakeasana.Server, func() []string) {
	srv := fakeasana.New(t)
	srv.NotFound()
	srv.Me("me", "Me")
	srv.EventsExpired("T1")
	srv.Data("/projects/p2/sections", `[{"gid":"s9","name":"Todo"}]`)
	srv.Data("/projects/p2/custom_field_settings", `[]`)
	srv.Data("/status_updates", `[]`)
	srv.Handle("/tasks", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("project") != "p2" {
			fakeasana.WriteError(w, http.StatusNotFound, "not here")
			return
		}
		fakeasana.WriteData(w, `[{"gid":"x1","name":"見積もり","assignee":{"gid":"u2"},"memberships":[{"project":{"gid":"p2"},"section":{"gid":"s9"}}]}]`)
	})
	return srv, srv.Paths
}

func TestListTasksFetchesUnfetchedProject(t *testing.T) {
	st := seedProjects(t)
	srv, requests := lazyServer(t)
	cs := connectEn(t, &Server{app: wire.AgentUseCases(st), Remote: remoteFor(func(context.Context) (*sync.Syncer, error) {
		api := asana.NewClient(srv.Client())
		api.BaseURL = srv.URL
		return &sync.Syncer{API: api, Store: st, Cfg: sync.Config{CompletedDays: 14, LazyProjects: true}}, nil
	}, nil)})
	var out TasksOutput
	call(t, cs, "list_tasks", map[string]any{"project": "仕事", "assignee": "any"}, &out)
	if out.Count != 1 || out.Tasks[0].GID != "x1" || out.Note != "" || out.Fetched == nil || out.Fetched.Tasks != 1 ||
		out.Fetched.Requests != int64(len(requests())) {
		t.Fatalf("list_tasks = %+v (requests %v)", out, requests())
	}
	if s, _ := st.ProjectTaskState(context.Background(), "p2"); s != readmodel.TasksAll {
		t.Fatalf("p2 state %q", s)
	}
	// Cached now: listed again without asking Asana.
	n := len(requests())
	out = TasksOutput{}
	call(t, cs, "list_tasks", map[string]any{"project": "仕事", "assignee": "any"}, &out)
	if len(requests()) != n || out.Count != 1 || out.Fetched != nil {
		t.Fatalf("second list_tasks asked Asana again: %v", requests()[n:])
	}
}

func TestListTasksUnfetchedProjectOffline(t *testing.T) {
	st := seedProjects(t)
	cs := connectEn(t, &Server{app: wire.AgentUseCases(st)}) // offline
	var out TasksOutput
	call(t, cs, "list_tasks", map[string]any{"project": "仕事", "assignee": "any"}, &out)
	if out.Count != 0 || !strings.Contains(out.Note, "not in the local cache") || !strings.Contains(out.Note, "next sync") {
		t.Fatalf("offline list_tasks = %+v", out)
	}
	// Recorded: the next sync fetches it.
	if s, _ := st.ProjectTaskState(context.Background(), "p2"); s != readmodel.TasksWanted {
		t.Fatalf("p2 state %q, want wanted", s)
	}
	var ps ProjectsOutput
	call(t, cs, "list_projects", nil, &ps)
	for _, p := range ps.Projects {
		if p.Unfetched != (p.GID == "p2") {
			t.Errorf("%s unfetched = %v", p.GID, p.Unfetched)
		}
	}
	var so SearchOutput
	call(t, cs, "search_tasks", map[string]any{"query": "ソファ"}, &so)
	if so.Count != 1 || !strings.Contains(so.Note, "1 of the user's projects are not cached") {
		t.Fatalf("search_tasks = %+v", so)
	}
	if err := st.SetProjectTaskState(context.Background(), "p2", readmodel.TasksAll); err != nil {
		t.Fatal(err)
	}
	so = SearchOutput{} // decoded afresh: an omitted note must not keep the old one
	call(t, cs, "search_tasks", map[string]any{"query": "ソファ"}, &so)
	if so.Note != "" {
		t.Fatalf("every project cached, note %q", so.Note)
	}
}
