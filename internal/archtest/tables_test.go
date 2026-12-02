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

// GitHub's tables (Issue #104, design 5 章) are kept apart like the desk's: SQL naming
// gh_* or item_links is written only in the migrations (schema.go) and in the store's
// gh*.go (gh_*) and links*.go (item_links); a query naming both may be in either. So the
// Asana sync never touches them, and Asana's reset (reset.go) cannot delete them. Tests
// are not checked.

// githubTables are GitHub's tables, by the prefix of the store files that may name them.
var githubTables = map[string][]string{
	"gh":    {"gh_state", "gh_pulls", "gh_projects", "gh_project_items"},
	"links": {"item_links"},
}

type namedTable struct{ table, prefix string }

// namedGitHubTables returns the GitHub tables s names, each with the prefix of the files
// that may, in the order of their names.
func namedGitHubTables(s string) []namedTable {
	var out []namedTable
	for p, ts := range githubTables {
		for _, t := range ts {
			if regexp.MustCompile(`(?i)\b` + t + `\b`).MatchString(s) {
				out = append(out, namedTable{t, p})
			}
		}
	}
	slices.SortFunc(out, func(a, b namedTable) int { return strings.Compare(a.table, b.table) })
	return out
}

// githubSQL returns "file:line: ..." for each string literal of f naming a GitHub table
// where it may not (file is f's path from the module's root).
func githubSQL(fset *token.FileSet, f *ast.File, file string) []string {
	var out []string
	dir, name := path.Split(file)
	ast.Inspect(f, func(n ast.Node) bool {
		lit, ok := n.(*ast.BasicLit)
		if !ok || lit.Kind != token.STRING {
			return true
		}
		s, err := strconv.Unquote(lit.Value)
		if err != nil {
			return true
		}
		named := namedGitHubTables(s)
		if len(named) == 0 {
			return true
		}
		if dir == "internal/store/" {
			if name == "schema.go" {
				return true
			}
			// A query joining the two kinds (a pull request and its links) may be in the
			// files of either.
			for _, n := range named {
				if strings.HasPrefix(name, n.prefix) {
					return true
				}
			}
		}
		out = append(out, fmt.Sprintf("%s:%d: names %s (%s)", file, fset.Position(lit.Pos()).Line, named[0].table, firstLine(s)))
		return true
	})
	return out
}

func TestGitHubTablesStayInTheirFiles(t *testing.T) {
	g := loadModule(t)
	fset := token.NewFileSet()
	var found []string
	for _, p := range g.packages() {
		for _, name := range g.pkgs[p].files {
			f, err := parser.ParseFile(fset, filepath.Join(g.pkgs[p].dir, name), nil, parser.SkipObjectResolution)
			if err != nil {
				t.Fatal(err)
			}
			found = append(found, githubSQL(fset, f, p+"/"+name)...)
		}
	}
	report(t, found, "SQL on GitHub's tables outside internal/store/gh*.go, links*.go and schema.go (#104, design 5 章):")
}

func TestGitHubTableChecksFindThem(t *testing.T) {
	src := `package store

func f() {
	tx.Exec("DELETE FROM gh_pulls")
	tx.Exec("DELETE FROM item_links WHERE origin = 'text'")
	tx.Exec("DELETE FROM tasks")
	_ = "gh:" + id
	tx.Exec("SELECT 1 FROM gh_pulls JOIN item_links")
}
`
	fset := token.NewFileSet()
	f, err := parser.ParseFile(fset, "x.go", src, parser.SkipObjectResolution)
	if err != nil {
		t.Fatal(err)
	}
	for file, want := range map[string][]string{
		"internal/store/reset.go": {"internal/store/reset.go:4: names gh_pulls (DELETE FROM gh_pulls)",
			"internal/store/reset.go:5: names item_links (DELETE FROM item_links WHERE origin = 'text')",
			"internal/store/reset.go:8: names gh_pulls (SELECT 1 FROM gh_pulls JOIN item_links)"},
		"internal/sync/pull.go": {"internal/sync/pull.go:4: names gh_pulls (DELETE FROM gh_pulls)",
			"internal/sync/pull.go:5: names item_links (DELETE FROM item_links WHERE origin = 'text')",
			"internal/sync/pull.go:8: names gh_pulls (SELECT 1 FROM gh_pulls JOIN item_links)"},
		"internal/store/gh.go":     {"internal/store/gh.go:5: names item_links (DELETE FROM item_links WHERE origin = 'text')"},
		"internal/store/links.go":  {"internal/store/links.go:4: names gh_pulls (DELETE FROM gh_pulls)"},
		"internal/store/schema.go": nil,
	} {
		if got := githubSQL(fset, f, file); !slices.Equal(got, want) {
			t.Errorf("%s:\ngot  %q\nwant %q", file, got, want)
		}
	}
}

// GitHub's provider (internal/ghsync) touches no Asana table: it imports no store (the
// layers), and its store port has only the methods of GitHub's cache.
func TestGitHubProviderStaysOnGitHub(t *testing.T) {
	g := loadModule(t)
	p, ok := g.pkgs["internal/ghsync"]
	if !ok {
		t.Fatal("internal/ghsync is not in the module")
	}
	fset := token.NewFileSet()
	var methods, bad []string
	for _, name := range p.files {
		f, err := parser.ParseFile(fset, filepath.Join(p.dir, name), nil, parser.SkipObjectResolution)
		if err != nil {
			t.Fatal(err)
		}
		for _, imp := range f.Imports {
			if s, _ := strconv.Unquote(imp.Path.Value); strings.HasSuffix(s, "/internal/store") || strings.HasSuffix(s, "/internal/sync") {
				bad = append(bad, name+": imports "+s)
			}
		}
		ast.Inspect(f, func(n ast.Node) bool {
			ts, ok := n.(*ast.TypeSpec)
			if !ok || ts.Name.Name != "Store" {
				return true
			}
			it, ok := ts.Type.(*ast.InterfaceType)
			if !ok {
				return true
			}
			for _, m := range it.Methods.List {
				for _, id := range m.Names {
					methods = append(methods, id.Name)
					if !strings.Contains(id.Name, "GitHub") {
						bad = append(bad, name+": Store."+id.Name+" is not a method of GitHub's cache")
					}
				}
				if len(m.Names) == 0 {
					bad = append(bad, name+": Store embeds another interface")
				}
			}
			return false
		})
	}
	if len(methods) == 0 {
		t.Fatal("no Store port found in internal/ghsync")
	}
	report(t, bad, "internal/ghsync reaches beyond GitHub's cache (#104, design 5 章):")
}

// githubTables lists exactly the GitHub tables schema.go creates.
func TestGitHubTableNamesMatchSchema(t *testing.T) {
	g := loadModule(t)
	src, err := os.ReadFile(filepath.Join(g.pkgs["internal/store"].dir, "schema.go"))
	if err != nil {
		t.Fatal(err)
	}
	var made, listed []string
	for _, m := range regexp.MustCompile(`(?i)CREATE TABLE (?:IF NOT EXISTS )?((?:gh_|item_)\w+)`).FindAllStringSubmatch(string(src), -1) {
		made = append(made, m[1])
	}
	for _, ts := range githubTables {
		listed = append(listed, ts...)
	}
	slices.Sort(made)
	slices.Sort(listed)
	if !slices.Equal(made, listed) {
		t.Errorf("schema.go creates %v, githubTables lists %v", made, listed)
	}
}
