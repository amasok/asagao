package mcpserver

import (
	"context"
	"database/sql"
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/amasok/asagao/internal/app"
	"github.com/amasok/asagao/internal/domain/desk"
	"github.com/amasok/asagao/internal/wire"
)

// Attacks on the projects argument of list_local_activity and list_task_changes (Issue #292
// stage 2, design 6 章, 10 章).

func projectsStore(t *testing.T) (*Server, string) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "store.db")
	st := openNewStore(t, path)
	g, err := st.DeskCreateProject(context.Background(), desk.NewProject{Name: "SECRET-PROJECT"}, desk.ByTUI, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	for _, q := range []string{
		`INSERT INTO desk_activity(at, by, action, target_gid, project_gid, name, project_gids) VALUES('2026-12-15T00:00:00Z', 'tui', 'update_task', 'desk:t', 'x', 'SECRET-NAME', '["x"]')`,
		`INSERT INTO asana_changes(at, op, task_gid, project_gids) VALUES('2026-12-16T09:05:01Z', 'task_changed', '1', '["x"]')`,
		`INSERT INTO asana_changes(at, op, task_gid, project_gids, local_project_gids) VALUES('2026-12-16T09:05:02Z', 'task_changed', '2', '["x"]', '["` + g + `"]')`,
		`INSERT INTO asana_changes(at, op, task_gid, project_gids) VALUES('2026-12-16T09:05:03Z', 'task_changed', '3', '["x"]')`,
	} {
		if _, err := db.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	return &Server{app: wire.AgentUseCases(st), ReadOnly: true}, g
}

func TestAttackProjectsArgument(t *testing.T) {
	s, g := projectsStore(t)
	cs := connectEn(t, s)
	eleven := make([]string, 11)
	for i := range eleven {
		eleven[i] = g
	}
	ten := eleven[:10]
	for _, tool := range []string{"list_local_activity", "list_task_changes"} {
		for name, projects := range map[string]any{
			"eleven":       eleven,
			"257 bytes":    []string{strings.Repeat("a", 257)},
			"ESC":          []string{"a\x1b[31mb"},
			"OSC":          []string{"\x1b]0;x\x07"},
			"newline":      []string{"a\nb"},
			"NUL":          []string{"a\x00"},
			"empty":        []string{""},
			"bad UTF-8":    []string{"\xff\xfe"},
			"gh gid":       []string{"gh:PVT_abc"},
			"missing desk": []string{"desk:ffffffffffffffff"},
			"sql":          []string{"x' OR '1'='1"},
			"sql2":         []string{"1; DROP TABLE desk_activity"},
			"percent":      []string{"%"},
			"not found":    []string{"nope"},
			"good and bad": []string{g, "nope"},
			"string":       "desk:a",
			"number":       []int{1},
			"null element": []any{nil},
			"object":       map[string]any{"a": 1},
			"nested":       [][]string{{g}},
		} {
			res := call(t, cs, tool, map[string]any{"projects": projects}, nil)
			if !res.IsError {
				t.Errorf("%s %s: no error (%v)", tool, name, res.StructuredContent)
				continue
			}
			if msg := toolError(res); strings.ContainsAny(msg, "\x1b\x07\x00") {
				t.Errorf("%s %s: control characters in the error %q", tool, name, msg)
			}
		}
		// the edges taken: 10 of one gid, empty list, null
		edges := map[string]any{"empty list": []string{}, "null": nil, "ten": ten}
		for name, projects := range edges {
			if res := call(t, cs, tool, map[string]any{"projects": projects}, nil); res.IsError {
				t.Errorf("%s %s: %s", tool, name, toolError(res))
			}
		}
	}
}

// Narrowed by a project nothing is in: no item, next_after past the rows, no name anywhere;
// the schema says projects is an array of strings.
func TestAttackProjectsNarrowsAndNoLeak(t *testing.T) {
	s, g := projectsStore(t)
	cs := connectEn(t, s)
	var p app.LocalActivityPage
	mustCall(t, cs, "list_local_activity", map[string]any{"after": 0, "projects": []string{g}}, &p)
	// (only the project's own creation, the row of another project is past: next_after 2)
	if len(p.Items) != 1 || p.Items[0].Op != "create_project" || p.NextAfter != 2 {
		t.Errorf("local: %+v, want create_project only, next_after 2", p)
	}
	// a local project keeps the changes of the tasks it lists by reference (Issue #319)
	var c app.AsanaChangesPage
	mustCall(t, cs, "list_task_changes", map[string]any{"after": 0, "projects": []string{g}}, &c)
	if len(c.Items) != 1 || c.Items[0].TaskGID != "2" || len(c.Items[0].LocalProjectGIDs) != 1 ||
		c.Items[0].LocalProjectGIDs[0] != g || c.NextAfter != 3 {
		t.Errorf("changes: %+v, want the listed task's only, next_after 3", c)
	}
	// and the hook still asks for it, narrowed to a local project or not (Asana's tasks)
	for _, in := range []map[string]any{{}, {"projects": []any{g}}} {
		if AllowLocalOnlyCall("asagao", ToolPrefix{}, "mcp__asagao__list_task_changes", in) {
			t.Errorf("the hook allows list_task_changes with %v", in)
		}
	}
	for _, tool := range []string{"list_local_activity", "list_task_changes"} {
		res := call(t, cs, tool, map[string]any{"projects": []string{"SECRET-PROJECT"}}, nil)
		b, _ := json.Marshal(res)
		if strings.Contains(string(b), "SECRET") {
			t.Errorf("%s: a name in %s", tool, b)
		}
	}
	// the tool's schema takes an array of strings, at most what the description says
	tools, err := cs.ListTools(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, tl := range tools.Tools {
		if tl.Name != "list_local_activity" && tl.Name != "list_task_changes" {
			continue
		}
		b, _ := json.Marshal(tl.InputSchema)
		if !strings.Contains(string(b), `"projects":{`) {
			t.Errorf("%s: no projects in the schema %s", tl.Name, b)
		}
	}
}
