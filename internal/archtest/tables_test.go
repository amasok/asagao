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
	"testing"
)

// GitHub's tables (Issue #104, design 5 章) are kept apart like the desk's: SQL naming
// gh_* or item_links is written only in the migrations (schema.go) and in the store's
// gh*.go (gh_*) and links*.go (item_links). So the Asana sync never touches them, and
// Asana's reset (reset.go) cannot delete them. Tests are not checked.

// githubTables are GitHub's tables, by the prefix of the store files that may name them.
var githubTables = map[string][]string{
	"gh":    {"gh_state", "gh_pulls"},
	"links": {"item_links"},
}

// namedGitHubTable returns the GitHub table s names and the prefix of the files that may,
// or "".
func namedGitHubTable(s string) (table, prefix string) {
	for p, ts := range githubTables {
		for _, t := range ts {
			if regexp.MustCompile(`(?i)\b` + t + `\b`).MatchString(s) {
				return t, p
			}
		}
	}
	return "", ""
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
		table, prefix := namedGitHubTable(s)
		if table == "" {
			return true
		}
		if dir == "internal/store/" && (name == "schema.go" || len(name) > len(prefix) && name[:len(prefix)] == prefix) {
			return true
		}
		out = append(out, fmt.Sprintf("%s:%d: names %s (%s)", file, fset.Position(lit.Pos()).Line, table, firstLine(s)))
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
}
`
	fset := token.NewFileSet()
	f, err := parser.ParseFile(fset, "x.go", src, parser.SkipObjectResolution)
	if err != nil {
		t.Fatal(err)
	}
	for file, want := range map[string][]string{
		"internal/store/reset.go": {"internal/store/reset.go:4: names gh_pulls (DELETE FROM gh_pulls)",
			"internal/store/reset.go:5: names item_links (DELETE FROM item_links WHERE origin = 'text')"},
		"internal/sync/pull.go": {"internal/sync/pull.go:4: names gh_pulls (DELETE FROM gh_pulls)",
			"internal/sync/pull.go:5: names item_links (DELETE FROM item_links WHERE origin = 'text')"},
		"internal/store/gh.go":     {"internal/store/gh.go:5: names item_links (DELETE FROM item_links WHERE origin = 'text')"},
		"internal/store/links.go":  {"internal/store/links.go:4: names gh_pulls (DELETE FROM gh_pulls)"},
		"internal/store/schema.go": nil,
	} {
		if got := githubSQL(fset, f, file); !slices.Equal(got, want) {
			t.Errorf("%s:\ngot  %q\nwant %q", file, got, want)
		}
	}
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
