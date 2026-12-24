package store

import (
	"context"
	"slices"
	"strings"
	"testing"

	"github.com/amasok/asagao/internal/asana"
)

// checkedColumns are the values of the columns a CHECK limits (every other text column of
// fillTable is "x").
var checkedColumns = map[string]string{
	"agent_chats.scope": "task", "agent_requests.scope": "task", "agent_requests.state": "answered",
}

// fillTable adds one row to table: "x" in its key and in every column that needs a value.
// The rows of all tables refer to one another so.
func fillTable(t *testing.T, s *Store, table string) {
	t.Helper()
	rows, err := s.db.Query(`SELECT name, type, "notnull" = 1 AND dflt_value IS NULL OR pk > 0 OR name IN ('project_gid', 'workspace_gid')
		FROM pragma_table_info(?)`, table)
	must(t, err)
	defer rows.Close()
	var cols, marks []string
	var args []any
	for rows.Next() {
		var name, typ string
		var need bool
		must(t, rows.Scan(&name, &typ, &need))
		if !need {
			continue
		}
		var v any = "x"
		if strings.EqualFold(typ, "INTEGER") {
			v = 987654
		} else if c, ok := checkedColumns[table+"."+name]; ok {
			v = c
		}
		cols, marks, args = append(cols, name), append(marks, "?"), append(args, v)
	}
	must(t, rows.Err())
	if _, err := s.db.Exec("INSERT INTO "+table+"("+strings.Join(cols, ", ")+") VALUES("+strings.Join(marks, ", ")+")", args...); err != nil {
		t.Fatalf("%s: %v", table, err)
	}
}

// Every table of the schema is in tables, with what a reset does with it (Issue #384): a
// new one cannot be forgotten.
func TestTablesListTheSchema(t *testing.T) {
	s := newTestStore(t)
	rows, err := s.db.Query(`SELECT name FROM sqlite_master WHERE type = 'table'
		AND name NOT LIKE 'sqlite\_%' ESCAPE '\' AND name NOT LIKE '%\_fts\_%' ESCAPE '\'`) // (SQLite's own, and the parts of a full-text index)
	must(t, err)
	defer rows.Close()
	var schema []string
	for rows.Next() {
		var n string
		must(t, rows.Scan(&n))
		schema = append(schema, n)
		if !slices.ContainsFunc(tables, func(e tableEntry) bool { return e.name == n }) {
			t.Errorf("table %s is not in tables (tables.go): say whose it is and whether a reset empties it", n)
		}
	}
	must(t, rows.Err())
	seen := map[string]bool{}
	for _, e := range tables {
		if !slices.Contains(schema, e.name) {
			t.Errorf("table %s is not in the schema", e.name)
		}
		if seen[e.name] {
			t.Errorf("table %s is listed twice", e.name)
		}
		seen[e.name] = true
		if e.owner == "" || e.reset == 0 {
			t.Errorf("table %s has no owner or no reset", e.name)
		}
		if (e.owner == ownerDesk || e.owner == ownerGitHub) && (e.reset != resetKeeps || e.project+e.workspace != "") {
			t.Errorf("table %s is not Asana's: Asana's reset and prunes leave it alone", e.name)
		}
		if (e.reset != resetEmpties || e.owner != ownerAsana) && e.why == "" {
			t.Errorf("table %s: say why", e.name)
		}
	}
}

// Asana's tables with the project or the workspace of a row say how the rows go with it.
func TestTablesPruneWithTheirProject(t *testing.T) {
	s := newTestStore(t)
	for _, e := range tables {
		if e.owner != ownerAsana || e.reset != resetEmpties {
			continue
		}
		for col, set := range map[string]string{"project_gid": e.project, "workspace_gid": e.workspace} {
			var n int
			must(t, s.db.QueryRow("SELECT count(*) FROM pragma_table_info(?) WHERE name = ?", e.name, col).Scan(&n))
			if n > 0 && set == "" && e.why == "" {
				t.Errorf("table %s has %s: prune it, or say why not", e.name, col)
			}
		}
	}
}

// A reset empties every table it says it does, and leaves the others alone (Issue #383: the
// last account's briefs, teams, favorites, custom types and fields stayed).
func TestResetEmptiesItsTables(t *testing.T) {
	s := newTestStore(t)
	ctx := context.Background()
	kept := map[string]int{}
	for _, e := range slices.Backward(tables) { // the parents first
		switch e.reset {
		case resetEmpties:
			fillTable(t, s, e.name)
		case resetKeeps:
			if e.name != "tasks_fts" && e.name != "stories_fts" {
				fillTable(t, s, e.name)
				kept[e.name] = rowCount(t, s, e.name)
			}
		}
	}
	_, err := s.Reset(ctx, true, testNow)
	must(t, err)
	for _, e := range tables {
		n := rowCount(t, s, e.name)
		if e.reset == resetEmpties && n != 0 {
			t.Errorf("%s has %d rows after a reset", e.name, n)
		}
		if want, ok := kept[e.name]; ok && n < want {
			t.Errorf("%s has %d rows after a reset, had %d", e.name, n, want)
		}
	}
}

// What was the last account's before the list: named one by one, whatever tables says.
func TestResetForgetsProjectTexts(t *testing.T) {
	s := newTestStore(t)
	gone := []string{"project_overviews", "teams", "project_favorites", "my_task_sections", "custom_types",
		"custom_type_status_options", "project_custom_types", "workspace_custom_fields"}
	for _, n := range gone {
		fillTable(t, s, n)
	}
	_, err := s.Reset(context.Background(), false, testNow)
	must(t, err)
	for _, n := range gone {
		if c := rowCount(t, s, n); c != 0 {
			t.Errorf("%s has %d rows after a reset", n, c)
		}
	}
}

// The rows of a project or a workspace gone in Asana go with it, in every table.
func TestPruneTakesEveryTable(t *testing.T) {
	s := newTestStore(t)
	ctx := context.Background()
	for _, n := range []string{"workspaces", "projects", "tasks", "project_custom_types", "project_overviews",
		"my_task_sections", "workspace_custom_fields", "notifications", "teams"} {
		fillTable(t, s, n)
	}
	must(t, s.PruneProjects(ctx, "x", nil))
	for _, n := range []string{"projects", "project_custom_types", "project_overviews"} {
		col := map[bool]string{true: "gid", false: "project_gid"}[n == "projects"]
		if c := rowCount(t, s, n+" WHERE "+col+" = 'x'"); c != 0 {
			t.Errorf("%s keeps %d rows of the project gone", n, c)
		}
	}
	if rowCount(t, s, "teams WHERE workspace_gid = 'x'") != 1 {
		t.Error("the workspace's teams went with a project")
	}
	must(t, s.PruneWorkspaces(ctx, []asana.Workspace{{GID: "w1"}}))
	for _, n := range []string{"my_task_sections", "workspace_custom_fields", "notifications", "teams"} {
		if c := rowCount(t, s, n+" WHERE workspace_gid = 'x'"); c != 0 {
			t.Errorf("%s keeps %d rows of the workspace gone", n, c)
		}
	}
	if rowCount(t, s, "projects WHERE workspace_gid = 'w1'") == 0 {
		t.Error("the projects of the workspace kept went")
	}
}
