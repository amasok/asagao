package mcpserver

import (
	"context"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/amasok/asagao/internal/asana"
	"github.com/amasok/asagao/internal/config"
	"github.com/amasok/asagao/internal/readmodel"
	"github.com/amasok/asagao/internal/sync"
	"github.com/amasok/asagao/internal/testsupport/fakeasana"
	"github.com/amasok/asagao/internal/wire"
)

// Issue #270: list_tasks with a view whose where has no Asana does not fetch the project
// (its tasks are not cached, the fake Asana sees no request, the state is not recorded as
// wanted); a view with Asana does.
func TestViewWhereLocalDoesNotFetchAsana(t *testing.T) {
	st := seedProjects(t)
	if err := st.UpsertProjects(context.Background(), "w1", []asana.Project{{GID: "2002", Name: "趣味", Members: []asana.Ref{{GID: "me"}}}}, "me"); err != nil {
		t.Fatal(err)
	}
	srv := fakeasana.New(t)
	srv.NotFound()
	srv.Me("me", "Me")
	srv.EventsExpired("T1")
	srv.Data("/projects/2002/sections", `[{"gid":"s9","name":"Todo"}]`)
	srv.Data("/projects/2002/custom_field_settings", `[]`)
	srv.Data("/status_updates", `[]`)
	srv.Handle("/tasks", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("project") != "2002" {
			fakeasana.WriteError(w, http.StatusNotFound, "not here")
			return
		}
		fakeasana.WriteData(w, `[{"gid":"x1","name":"見積もり","assignee":{"gid":"u2"},"memberships":[{"project":{"gid":"2002"},"section":{"gid":"s9"}}]}]`)
	})
	requests := srv.Paths
	path := filepath.Join(t.TempDir(), "views.toml")
	s := &Server{app: wire.AgentUseCases(st), Views: config.ViewFile{Path: path},
		BackupDir: filepath.Join(filepath.Dir(path), "backups"),
		Remote: remoteFor(func(context.Context) (*sync.Syncer, error) {
			api := asana.NewClient(srv.Client())
			api.BaseURL = srv.URL
			return &sync.Syncer{API: api, Store: st, Cfg: sync.Config{CompletedDays: 14, LazyProjects: true}}, nil
		}, nil)}
	cs := connectEn(t, s)
	mustCall(t, cs, "save_view", map[string]any{"project": "趣味", "name": "手元", "where": "Local"}, nil)
	mustCall(t, cs, "save_view", map[string]any{"project": "趣味", "name": "手元別", "where": "local", "group_by": "assignee"}, nil)
	mustCall(t, cs, "save_view", map[string]any{"project": "趣味", "name": "Asana", "where": "asana"}, nil)
	n := len(requests())
	for _, v := range []string{"手元", "手元別"} {
		var out TasksOutput
		mustCall(t, cs, "list_tasks", map[string]any{"project": "趣味", "view": v}, &out)
		if out.Count != 0 || out.Note != "" || out.Fetched != nil {
			t.Errorf("view %s: %+v", v, out)
		}
		if got := requests()[n:]; len(got) != 0 {
			t.Fatalf("view %s asked Asana: %v", v, got)
		}
	}
	if s, _ := st.ProjectTaskState(context.Background(), "2002"); s == readmodel.TasksAll {
		t.Fatalf("2002 state %q: fetched", s)
	}
	var out TasksOutput
	mustCall(t, cs, "list_tasks", map[string]any{"project": "趣味", "view": "Asana", "limit": 50}, &out)
	if out.Count != 1 || out.Fetched == nil {
		t.Fatalf("asana view (control): %+v", out)
	}
}

// group_by in a view follows the view's where: grouped, an all view holds the local-only
// task too, an asana view does not.
func TestViewWhereGroupedAll(t *testing.T) {
	s, _ := viewsServer(t)
	cs := connectEn(t, s)
	mustCall(t, cs, "create_task", map[string]any{"name": "手元のメモ", "local_only": true, "project": "新居"}, nil)
	for _, g := range []string{"assignee"} {
		mustCall(t, cs, "save_view", map[string]any{"project": "新居", "name": "all-" + g, "group_by": g}, nil)
		mustCall(t, cs, "save_view", map[string]any{"project": "新居", "name": "asana-" + g, "group_by": g, "where": "asana"}, nil)
	}
	for _, g := range []string{"assignee"} {
		var out TasksOutput
		mustCall(t, cs, "list_tasks", map[string]any{"project": "新居", "view": "all-" + g}, &out)
		var names []string
		for _, grp := range out.Groups {
			names = append(names, taskNames(grp.Tasks)...)
		}
		if out.Count != 4 || !slices.Contains(names, "手元のメモ") || len(names) != 4 {
			t.Errorf("all-%s: count %d names %q out %+v", g, out.Count, names, out)
		}
		mustCall(t, cs, "list_tasks", map[string]any{"project": "新居", "view": "asana-" + g}, &out)
		names = nil
		for _, grp := range out.Groups {
			names = append(names, taskNames(grp.Tasks)...)
		}
		if out.Count != 3 || slices.Contains(names, "手元のメモ") {
			t.Errorf("asana-%s: count %d names %q", g, out.Count, names)
		}
	}
}

// A views.toml from before where is read; one with a where asagao does not take is an
// error in list_views and list_tasks; save_view cuts and cleans what it echoes.
func TestViewWhereOldFileAndHostile(t *testing.T) {
	s, path := viewsServer(t)
	cs := connectEn(t, s)
	old := "[[view]]\nproject = \"1001\"\nname = \"old\"\n"
	if err := os.WriteFile(path, []byte(old), 0o600); err != nil {
		t.Fatal(err)
	}
	var tasks TasksOutput
	mustCall(t, cs, "list_tasks", map[string]any{"project": "新居", "view": "old"}, &tasks)
	if tasks.Count != 3 {
		t.Fatalf("old file: %+v", tasks)
	}
	var list ListViewsOutput
	mustCall(t, cs, "list_views", map[string]any{}, &list)
	if len(list.Views) != 1 || list.Views[0].Where != "" {
		t.Fatalf("list_views: %+v", list)
	}
	for _, w := range []string{"github", "Local", "both"} {
		bad := old + "\n[[view]]\nproject = \"1001\"\nname = \"bad\"\nwhere = \"" + w + "\"\n"
		if err := os.WriteFile(path, []byte(bad), 0o600); err != nil {
			t.Fatal(err)
		}
		wantError(t, cs, "list_views", map[string]any{}, "where")
		wantError(t, cs, "list_tasks", map[string]any{"project": "新居", "view": "old"}, "where")
	}
	for _, in := range []string{"x" + strings.Repeat("あ", 5000), "\x1b[31mred\x07", "GitHub", "local,asana"} {
		msg := wantError(t, cs, "save_view", map[string]any{"project": "新居", "name": "bad", "where": in}, "where")
		if len(msg) > 1000 || strings.ContainsAny(msg, "\x1b\x07") {
			t.Errorf("error echoes the where: %d bytes %q", len(msg), msg)
		}
	}
	// Whitespace-only is none.
	var saved SaveViewOutput
	if err := os.WriteFile(path, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	mustCall(t, cs, "save_view", map[string]any{"project": "新居", "name": "blank", "where": "  \t"}, &saved)
	if saved.View.Where != "" {
		t.Errorf("blank where kept as %q", saved.View.Where)
	}
}
