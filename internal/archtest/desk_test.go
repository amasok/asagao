package archtest

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// The local-only (desk) tables of Issue #99 are kept apart from the cache so that nothing
// that clears the cache reaches them (design.md 5 章 "消えないこと"; store-lifecycle,
// "手元の表に触ってよい場所"). These checks keep their names where they belong:
//
//   - SQL that names a desk table is written only in the store's desk*.go files and in the
//     migrations (schema.go), and in deskSQLCallers: the places that later stages add to
//     re-point and return what was sent to Asana. In the rest of internal/store and in
//     internal/sync, any string with "desk_" is taken for one, so that a name built from
//     parts ("desk_" + name) is caught too. Elsewhere only a string with one of their names,
//     or with "desk_" and a word of SQL, is: there other strings with "desk_" are not SQL
//     (the kinds of a CLI dry run's changes to the desk, desk_create_task, design.md 6 章).
//   - A REPLACE or a DROP of a desk table is written only in the migrations: a REPLACE
//     deletes the row it replaces, and the tables have no foreign key actions to keep the
//     children right.
//   - internal/sync does not call the store's desk functions (Desk*): a sync never writes
//     the desk; what it must do to it (re-pointing a sent task) happens inside the store.
//
// Tests are not checked: they may write any SQL to set up or break a store. A table name
// built from parts outside the store escapes the string check; the store's tests run every
// path that clears the cache against a desk (desk_keep_test.go) for that.

// deskSQLFiles says whether a file of the module (its path from the module's root) may
// hold SQL that names a desk table.
func deskSQLFiles(file string) bool {
	dir, name := path.Split(file)
	if dir != "internal/store/" {
		return slices.Contains(deskSQLCallers, file)
	}
	return name == "schema.go" || strings.HasPrefix(name, "desk")
}

// deskSQLCallers are the other files that may name a desk table: the store's re-pointing
// of what was sent and its returning of it (added with them, design.md 5 章).
var deskSQLCallers = []string{}

var deskReplaceOrDrop = regexp.MustCompile(`(?i)\b(replace|drop)\b`)

// deskTableNames are the desk tables without their "desk_" (a table added to the desk in
// schema.go is added here; TestDeskTableNamesMatchSchema checks that the two agree).
var deskTableNames = []string{"projects", "sections", "tasks", "comments", "activity", "meta", "anchors", "field_values", "task_deps", "links"}

// deskTable matches the name of a desk table; sqlWord a word of SQL, which makes any other
// string with "desk_" taken for SQL on one.
var (
	deskTable = regexp.MustCompile(`(?i)\bdesk_(` + strings.Join(deskTableNames, "|") + `)\b`)
	sqlWord   = regexp.MustCompile(`(?i)\b(select|insert|update|delete|from|into|table|join|where|replace|drop|alter|index)\b`)
)

// namesDeskTable says whether string s is (or holds) SQL on a desk table, for the files
// outside the store and the sync: there a string with "desk_" that is not SQL (a dry run's
// kind of change, desk_create_task) is left alone.
func namesDeskTable(s string) bool {
	return deskTable.MatchString(s) || (strings.Contains(strings.ToLower(s), "desk_") && sqlWord.MatchString(s))
}

// strictDeskFile says whether every string with "desk_" in file is taken for a desk
// table's name: in internal/store (but the files that may name them) and internal/sync,
// where a table name built from parts ("desk_" + name) must be caught too.
func strictDeskFile(file string) bool {
	return strings.HasPrefix(file, "internal/store/") || strings.HasPrefix(file, "internal/sync/")
}

// deskSQL returns "file:line: ..." for each string literal of f that names a desk table
// where it may not (file is f's path from the module's root).
func deskSQL(fset *token.FileSet, f *ast.File, file string) []string {
	var out []string
	strict := strictDeskFile(file) && !deskSQLFiles(file)
	ast.Inspect(f, func(n ast.Node) bool {
		lit, ok := n.(*ast.BasicLit)
		if !ok || lit.Kind != token.STRING {
			return true
		}
		s, err := strconv.Unquote(lit.Value)
		if err != nil {
			return true
		}
		if strict {
			if !strings.Contains(strings.ToLower(s), "desk_") {
				return true
			}
		} else if !namesDeskTable(s) {
			return true
		}
		pos := fset.Position(lit.Pos())
		where := fmt.Sprintf("%s:%d", file, pos.Line)
		if !deskSQLFiles(file) {
			out = append(out, where+": names a desk table ("+firstLine(s)+")")
		} else if path.Base(file) != "schema.go" && deskReplaceOrDrop.MatchString(s) {
			out = append(out, where+": REPLACE or DROP of a desk table outside the migrations ("+firstLine(s)+")")
		}
		return true
	})
	return out
}

func firstLine(s string) string {
	s = strings.TrimSpace(s)
	if i := strings.IndexByte(s, '\n'); i >= 0 {
		s = s[:i] + " …"
	}
	return s
}

// deskCalls returns "file:line: .DeskX" for each use of a name starting with "Desk" as a
// selector in f (a method or function of the store, or a port of one).
func deskCalls(fset *token.FileSet, f *ast.File, file string) []string {
	var out []string
	ast.Inspect(f, func(n ast.Node) bool {
		sel, ok := n.(*ast.SelectorExpr)
		if !ok || !strings.HasPrefix(sel.Sel.Name, "Desk") {
			return true
		}
		pos := fset.Position(sel.Sel.Pos())
		out = append(out, fmt.Sprintf("%s:%d: .%s", file, pos.Line, sel.Sel.Name))
		return true
	})
	return out
}

func TestDeskTablesStayInTheStore(t *testing.T) {
	g := loadModule(t)
	fset := token.NewFileSet()
	var sql, calls []string
	for _, p := range g.packages() {
		for _, name := range g.pkgs[p].files {
			file := p + "/" + name
			f, err := parser.ParseFile(fset, filepath.Join(g.pkgs[p].dir, name), nil, parser.SkipObjectResolution)
			if err != nil {
				t.Fatal(err)
			}
			sql = append(sql, deskSQL(fset, f, file)...)
			if p == "internal/sync" {
				calls = append(calls, deskCalls(fset, f, file)...)
			}
		}
	}
	t.Run("sql", func(t *testing.T) {
		report(t, sql, "SQL on the desk tables outside internal/store/desk*.go and schema.go (store-lifecycle, 手元の表に触ってよい場所):")
	})
	t.Run("sync", func(t *testing.T) {
		report(t, calls, "internal/sync calls the store's desk functions (a sync never writes the desk; do it inside the store):")
	})
	for _, f := range deskSQLCallers {
		if _, ok := g.pkgs[path.Dir(f)]; !ok {
			t.Errorf("deskSQLCallers lists %s, whose package does not exist", f)
		}
	}
}

// The checks find what they are for, and leave the rest alone.
func TestDeskChecksFindThem(t *testing.T) {
	src := `package store

func f() {
	tx.Exec("DELETE FROM desk_tasks")
	tx.Exec(` + "`" + `INSERT OR REPLACE INTO desk_projects(gid) VALUES(?)` + "`" + `)
	tx.Exec("DROP TABLE desk_meta")
	tx.Exec("DELETE FROM tasks") // the cache: not looked at
	_ = "desk:" + id               // a gid's prefix: not a table
	s.DeskCreateTask(ctx, nt)
	_ = s.Desktop                   // starts with Desk: reported too (rename it)
	s.CreateTaskLocal(ctx, nt)
	_ = "desk_" + action; _ = "desk_create_task" // a dry run's kinds: not SQL
	tx.Exec("SELECT * FROM desk_" + name)
}
`
	fset := token.NewFileSet()
	f, err := parser.ParseFile(fset, "x.go", src, parser.SkipObjectResolution)
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		file string
		want []string
	}{
		{"internal/store/write.go", []string{
			"internal/store/write.go:4: names a desk table (DELETE FROM desk_tasks)",
			"internal/store/write.go:5: names a desk table (INSERT OR REPLACE INTO desk_projects(gid) VALUES(?))",
			"internal/store/write.go:6: names a desk table (DROP TABLE desk_meta)",
			"internal/store/write.go:12: names a desk table (desk_)",
			"internal/store/write.go:12: names a desk table (desk_create_task)",
			"internal/store/write.go:13: names a desk table (SELECT * FROM desk_)",
		}},
		{"internal/sync/push.go", []string{
			"internal/sync/push.go:4: names a desk table (DELETE FROM desk_tasks)",
			"internal/sync/push.go:5: names a desk table (INSERT OR REPLACE INTO desk_projects(gid) VALUES(?))",
			"internal/sync/push.go:6: names a desk table (DROP TABLE desk_meta)",
			"internal/sync/push.go:12: names a desk table (desk_)",
			"internal/sync/push.go:12: names a desk table (desk_create_task)",
			"internal/sync/push.go:13: names a desk table (SELECT * FROM desk_)",
		}},
		{"internal/store/desk_tasks.go", []string{
			"internal/store/desk_tasks.go:5: REPLACE or DROP of a desk table outside the migrations (INSERT OR REPLACE INTO desk_projects(gid) VALUES(?))",
			"internal/store/desk_tasks.go:6: REPLACE or DROP of a desk table outside the migrations (DROP TABLE desk_meta)",
		}},
		{"internal/cli/dryrun.go", []string{ // the SQL, not the kinds of line 12
			"internal/cli/dryrun.go:4: names a desk table (DELETE FROM desk_tasks)",
			"internal/cli/dryrun.go:5: names a desk table (INSERT OR REPLACE INTO desk_projects(gid) VALUES(?))",
			"internal/cli/dryrun.go:6: names a desk table (DROP TABLE desk_meta)",
			"internal/cli/dryrun.go:13: names a desk table (SELECT * FROM desk_)",
		}},
		{"internal/store/schema.go", nil},
		{"internal/store/sub/desk.go", []string{
			"internal/store/sub/desk.go:4: names a desk table (DELETE FROM desk_tasks)",
			"internal/store/sub/desk.go:5: names a desk table (INSERT OR REPLACE INTO desk_projects(gid) VALUES(?))",
			"internal/store/sub/desk.go:6: names a desk table (DROP TABLE desk_meta)",
			"internal/store/sub/desk.go:12: names a desk table (desk_)",
			"internal/store/sub/desk.go:12: names a desk table (desk_create_task)",
			"internal/store/sub/desk.go:13: names a desk table (SELECT * FROM desk_)",
		}},
	} {
		if got := deskSQL(fset, f, tc.file); !slices.Equal(got, tc.want) {
			t.Errorf("%s:\ngot  %q\nwant %q", tc.file, got, tc.want)
		}
	}
	if got, want := deskCalls(fset, f, "internal/sync/x.go"), []string{"internal/sync/x.go:9: .DeskCreateTask", "internal/sync/x.go:10: .Desktop"}; !slices.Equal(got, want) {
		t.Errorf("calls %q, want %q", got, want)
	}
}

// deskTableNames lists exactly the desk tables schema.go creates: a table added there and
// not here would escape the check of names.
func TestDeskTableNamesMatchSchema(t *testing.T) {
	g := loadModule(t)
	pkg, ok := g.pkgs["internal/store"]
	if !ok {
		t.Fatal("internal/store not found")
	}
	src, err := os.ReadFile(filepath.Join(pkg.dir, "schema.go"))
	if err != nil {
		t.Fatal(err)
	}
	var made []string
	for _, m := range regexp.MustCompile(`(?i)CREATE TABLE (?:IF NOT EXISTS )?desk_(\w+)`).FindAllStringSubmatch(string(src), -1) {
		made = append(made, m[1])
	}
	slices.Sort(made)
	listed := slices.Sorted(slices.Values(deskTableNames))
	if !slices.Equal(made, listed) {
		t.Errorf("schema.go creates desk_%v, deskTableNames lists %v", made, listed)
	}
}
