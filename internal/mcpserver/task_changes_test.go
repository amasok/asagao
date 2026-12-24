package mcpserver

import (
	"context"
	"database/sql"
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"

	"github.com/amasok/asagao/internal/app"
	"github.com/amasok/asagao/internal/wire"
)

// list_task_changes (Issue #279, design-asana.md 6 章, 10 章 10).

// taskChangesStore is a read-only server over a store with three rows of asana_changes:
// a task_added in no project, a task_changed, a write_dropped.
func taskChangesStore(t *testing.T) *Server {
	t.Helper()
	path := filepath.Join(t.TempDir(), "store.db")
	st := openNewStore(t, path)
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	for _, q := range []string{
		`INSERT INTO asana_changes(at, op, task_gid, project_gids, modified_at) VALUES('2026-12-16T09:05:01Z', 'task_added', '1209876543299', '[]', '2026-12-16T09:04:00Z')`,
		`INSERT INTO asana_changes(at, op, task_gid, project_gids, changed, modified_at) VALUES('2026-12-16T09:05:01Z', 'task_changed', '1209876543210', '["1208000000000001"]', '["due","completed"]', '2026-12-16T09:03:12.456Z')`,
		`INSERT INTO asana_changes(at, op, task_gid, write_kind, discard_id) VALUES('2026-12-16T09:10:00Z', 'write_dropped', '1209876543210', 'update_task', 42)`,
	} {
		if _, err := db.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	return &Server{app: wire.AgentUseCases(st), ReadOnly: true}
}

// 10: the read-only server has list_task_changes, and it returns what `task changes
// --json` prints (Query.AsanaChanges as it is); a task_added in no project has
// "project_gids": [] (3.1 章), a write_dropped none.
func TestListTaskChangesReadOnly(t *testing.T) {
	s := taskChangesStore(t)
	cs := connectEn(t, s)
	tools, err := cs.ListTools(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, tool := range tools.Tools {
		if tool.Name == "list_task_changes" {
			found = true
			if tool.Annotations == nil || !tool.Annotations.ReadOnlyHint || !tool.Annotations.IdempotentHint {
				t.Errorf("annotations = %+v", tool.Annotations)
			}
		}
	}
	if !found {
		t.Fatal("--read-only does not list list_task_changes")
	}
	if !readTools["list_task_changes"] {
		t.Error("list_task_changes is not in readTools")
	}

	after := int64(0)
	for _, tc := range []struct {
		args map[string]any
		in   app.AsanaChangesInput
	}{
		{map[string]any{}, app.AsanaChangesInput{Limit: app.AsanaChangesDefaultLimit}},
		{map[string]any{"after": 0, "limit": 2}, app.AsanaChangesInput{After: &after, Limit: 2}},
	} {
		res := call(t, cs, "list_task_changes", tc.args, nil)
		if res.IsError {
			t.Fatalf("%v: %s", tc.args, toolError(res))
		}
		got, _ := json.Marshal(res.StructuredContent)
		page, err := s.query().AsanaChanges(context.Background(), tc.in)
		if err != nil {
			t.Fatal(err)
		}
		want, _ := json.Marshal(page)
		var g, w any
		_ = json.Unmarshal(got, &g)
		_ = json.Unmarshal(want, &w)
		if gs, ws := mustJSON(t, g), mustJSON(t, w); gs != ws {
			t.Errorf("%v: MCP %s, CLI %s", tc.args, gs, ws)
		}
	}

	var raw struct {
		Items     []map[string]any `json:"items"`
		NextAfter int64            `json:"next_after"`
	}
	mustCall(t, cs, "list_task_changes", map[string]any{}, &raw)
	if len(raw.Items) != 3 || raw.NextAfter != 3 {
		t.Fatalf("items %+v next_after %d", raw.Items, raw.NextAfter)
	}
	if p, ok := raw.Items[2]["project_gids"]; !ok || mustJSON(t, p) != "[]" {
		t.Errorf("task_added project_gids = %v (%v)", p, ok)
	}
	if _, ok := raw.Items[0]["project_gids"]; ok {
		t.Errorf("write_dropped has project_gids: %v", raw.Items[0])
	}

	for _, args := range []map[string]any{{"limit": 0}, {"limit": 501}, {"after": -1}} {
		if res := call(t, cs, "list_task_changes", args, nil); !res.IsError {
			t.Errorf("%v: no error", args)
		}
	}
}

// 10: asagao hook allow-local-only does not allow list_task_changes (it tells of Asana
// tasks), whatever its arguments, with or without --tool-prefix.
func TestHookRefusesListTaskChanges(t *testing.T) {
	if _, ok := LocalOnlyHookRules["list_task_changes"]; ok {
		t.Fatal("list_task_changes is in LocalOnlyHookRules")
	}
	p, err := ParseToolPrefix("asagao_")
	if err != nil {
		t.Fatal(err)
	}
	for _, in := range []map[string]any{{}, {"after": 0}, {"after": 17, "limit": 500}} {
		if AllowLocalOnlyCall("", ToolPrefix{}, "mcp__asana__list_task_changes", in) {
			t.Errorf("%v allowed", in)
		}
		if AllowLocalOnlyCall("", p, "mcp__asana__asagao_list_task_changes", in) {
			t.Errorf("%v allowed with the prefix", in)
		}
	}
	if !strings.Contains(instructions, "list_task_changes") {
		t.Error("the instructions do not name list_task_changes")
	}
}
