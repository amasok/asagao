package archtest

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"maps"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// Every write of the store goes through Store.tx (Store.exec for one statement), which
// refuses asagao web's, looks at the store's version and sums up an approval (Issue #384).
// So in internal/store's own code the database itself (a field or a variable named db) is
// only read: QueryContext and QueryRowContext (of no statement that writes), a transaction
// begun with ReadOnly, or handed to a function as an argument. All else is a use that
// storeWriteExceptions must list, with why. Tests are not checked. Not seen: a statement
// that writes given to QueryContext or QueryRowContext in a variable, or by a function the
// database was handed to.

// storeWriteException is a function that may use the database in another way.
type storeWriteException struct {
	file, fn, use string
	why           string
}

var storeWriteExceptions = []storeWriteException{
	{"store.go", "Store", "*sql.DB", "the database itself"},
	{"store.go", "beginWrite", "db.BeginTx", "the one place a write transaction begins"},
	{"store.go", "tx", "beginWrite", "the way in"},
	{"desk_asana_rev.go", "bumpAsanaRevAs", "beginWrite", "a revision, raised whoever writes: not refused to asagao web, and sums up no approval; the version is looked at"},
	{"store.go", "migrateWithin", "db.Conn", "migrates, before the store is used"},
	{"store.go", "migrator", "BeginTx", "what migrate is given"},
	{"store.go", "migrate", "db.BeginTx", "migrates: the version is what it changes"},
	{"copy.go", "CopyTo", "db.ExecContext", "VACUUM INTO writes another file, and cannot run in a transaction"},
	{"migrate_backup.go", "copyForMigration", "db.ExecContext", "VACUUM INTO writes another file, and cannot run in a transaction"},
}

// storeUse is a use of the database that is not a read.
type storeUse struct {
	file, fn, use string
	line          int
}

var writingSQL = regexp.MustCompile(`(?i)\b(INSERT\s+(OR\s+\w+\s+)?INTO|REPLACE\s+INTO|UPDATE\s+(OR\s+\w+\s+)?["\w]+\s+SET|DELETE\s+FROM|CREATE|DROP|ALTER|VACUUM)\b`)

// storeFiles parses internal/store's own files, by name.
func storeFiles(t *testing.T) (*token.FileSet, map[string]*ast.File) {
	t.Helper()
	paths, err := filepath.Glob(filepath.Join("..", "store", "*.go"))
	if err != nil {
		t.Fatal(err)
	}
	fset, files := token.NewFileSet(), map[string]*ast.File{}
	for _, p := range paths {
		if strings.HasSuffix(p, "_test.go") {
			continue
		}
		f, err := parser.ParseFile(fset, p, nil, parser.SkipObjectResolution)
		if err != nil {
			t.Fatal(err)
		}
		files[filepath.Base(p)] = f
	}
	if len(files) == 0 {
		t.Fatal("internal/store has no files")
	}
	return fset, files
}

// isDB reports whether e is the database: x.db, or a variable db.
func isDB(e ast.Expr) bool {
	switch e := ast.Unparen(e).(type) {
	case *ast.SelectorExpr:
		return e.Sel.Name == "db"
	case *ast.Ident:
		return e.Name == "db"
	}
	return false
}

// isSel reports whether e is pkg.name.
func isSel(e ast.Expr, pkg, name string) bool {
	s, ok := ast.Unparen(e).(*ast.SelectorExpr)
	if !ok || s.Sel.Name != name {
		return false
	}
	x, ok := s.X.(*ast.Ident)
	return ok && x.Name == pkg
}

// readOnlyTx reports whether e is &sql.TxOptions{ReadOnly: true}.
func readOnlyTx(e ast.Expr) bool {
	u, ok := e.(*ast.UnaryExpr)
	if !ok {
		return false
	}
	c, ok := u.X.(*ast.CompositeLit)
	if !ok || !isSel(c.Type, "sql", "TxOptions") {
		return false
	}
	return slices.ContainsFunc(c.Elts, func(e ast.Expr) bool {
		kv, ok := e.(*ast.KeyValueExpr)
		if !ok {
			return false
		}
		k, _ := kv.Key.(*ast.Ident)
		v, _ := kv.Value.(*ast.Ident)
		return k != nil && k.Name == "ReadOnly" && v != nil && v.Name == "true"
	})
}

// writesSQL reports whether a string written in args is a statement that writes.
func writesSQL(args []ast.Expr) bool {
	found := false
	for _, a := range args {
		ast.Inspect(a, func(n ast.Node) bool {
			if l, ok := n.(*ast.BasicLit); ok && l.Kind == token.STRING {
				if s, err := strconv.Unquote(l.Value); err == nil && writingSQL.MatchString(s) {
					found = true
				}
			}
			return true
		})
	}
	return found
}

// declName is the name of what d declares: a function's, else the first type's ("" none).
func declName(d ast.Decl) string {
	switch d := d.(type) {
	case *ast.FuncDecl:
		return d.Name.Name
	case *ast.GenDecl:
		for _, s := range d.Specs {
			if ts, ok := s.(*ast.TypeSpec); ok {
				return ts.Name.Name
			}
		}
	}
	return ""
}

// storeUses are the uses of the database in f that are not reads.
func storeUses(fset *token.FileSet, file string, f *ast.File) []storeUse {
	var out []storeUse
	for _, d := range f.Decls {
		add := func(n ast.Node, use string) {
			out = append(out, storeUse{file, declName(d), use, fset.Position(n.Pos()).Line})
		}
		fine := map[ast.Node]bool{} // the databases read, and handed on
		ast.Inspect(d, func(n ast.Node) bool {
			switch n := n.(type) {
			case *ast.CallExpr:
				for _, a := range n.Args {
					if isDB(a) {
						fine[ast.Unparen(a)] = true
					}
				}
				sel, ok := n.Fun.(*ast.SelectorExpr)
				if !ok || !isDB(sel.X) {
					return true
				}
				switch m := sel.Sel.Name; {
				case m == "Close",
					(m == "QueryContext" || m == "QueryRowContext") && !writesSQL(n.Args),
					m == "BeginTx" && len(n.Args) == 2 && readOnlyTx(n.Args[1]):
					fine[sel] = true
				}
			case *ast.SelectorExpr:
				if n.Sel.Name == "beginWrite" {
					add(n, "beginWrite")
				}
				if isSel(n, "sql", "DB") {
					add(n, "*sql.DB")
				}
				if isDB(n.X) {
					if !fine[n] {
						add(n, "db."+n.Sel.Name)
					}
					fine[ast.Unparen(n.X)] = true
				} else if isDB(n) && !fine[n] {
					add(n, "db kept")
				}
			case *ast.InterfaceType: // (what could be given the database, to write)
				for _, m := range n.Methods.List {
					for _, name := range m.Names {
						if strings.HasPrefix(name.Name, "Exec") || strings.HasPrefix(name.Name, "Begin") || strings.HasPrefix(name.Name, "Prepare") {
							add(m, name.Name)
						}
					}
				}
			}
			return true
		})
	}
	return out
}

func storeWriteProblems(found []storeUse, exceptions []storeWriteException) []string {
	var out []string
	used := make([]bool, len(exceptions))
	for _, u := range found {
		i := slices.IndexFunc(exceptions, func(e storeWriteException) bool {
			return e.file == u.file && e.fn == u.fn && e.use == u.use
		})
		if i < 0 {
			out = append(out, fmt.Sprintf("internal/store/%s:%d: %s: %s: write with s.exec or s.tx", u.file, u.line, u.fn, u.use))
			continue
		}
		used[i] = true
	}
	for i, e := range exceptions {
		if !used[i] {
			out = append(out, fmt.Sprintf("storeWriteExceptions: %s %s has no %s: remove the line", e.file, e.fn, e.use))
		}
		if e.why == "" {
			out = append(out, fmt.Sprintf("storeWriteExceptions: %s %s has no why", e.file, e.fn))
		}
	}
	return out
}

func TestStoreWritesGoThroughTx(t *testing.T) {
	fset, files := storeFiles(t)
	var found []storeUse
	for _, name := range slices.Sorted(maps.Keys(files)) {
		found = append(found, storeUses(fset, name, files[name])...)
	}
	report(t, storeWriteProblems(found, storeWriteExceptions), "the store's database written outside of Store.tx:")
}

func TestStoreUses(t *testing.T) {
	fset, f := parseSrc(t, `package store

type Other struct{ d *sql.DB }

type writer interface {
	QueryContext()
	ExecContext()
}

func reads(s *Store) {
	s.db.QueryRowContext(ctx, "SELECT updated FROM t").Scan(&n)
	s.db.QueryContext(ctx, q)
	s.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	taskName(ctx, s.db, g)
	tx.ExecContext(ctx, "DELETE FROM t")
	s.db.Close()
}

func writes(s *Store) {
	s.db.ExecContext(ctx, "x")
	s.db.Exec("x")
	s.db.BeginTx(ctx, nil)
	s.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: false})
	s.db.QueryRowContext(ctx, "UPDATE t SET a = 1 RETURNING a")
	s.db.Prepare("x")
	exec := s.db.ExecContext
	d := s.db
	s.beginWrite(ctx)
	db.ExecContext(ctx, "x")
}
`)
	var got []string
	for _, u := range storeUses(fset, "x.go", f) {
		got = append(got, fmt.Sprintf("%d %s %s", u.line, u.fn, u.use))
	}
	want := []string{"3 Other *sql.DB", "7 writer ExecContext",
		"20 writes db.ExecContext", "21 writes db.Exec", "22 writes db.BeginTx", "23 writes db.BeginTx",
		"24 writes db.QueryRowContext", "25 writes db.Prepare", "26 writes db.ExecContext", "27 writes db kept",
		"28 writes beginWrite", "29 writes db.ExecContext"}
	if !slices.Equal(got, want) {
		t.Errorf("got\n\t%s\nwant\n\t%s", strings.Join(got, "\n\t"), strings.Join(want, "\n\t"))
	}
	uses := []storeUse{{"x.go", "a", "db.Exec", 1}, {"x.go", "b", "db.Exec", 2}}
	if got := storeWriteProblems(uses, []storeWriteException{{"x.go", "a", "db.Exec", "why"}, {"x.go", "c", "db.Exec", ""}}); len(got) != 3 {
		t.Errorf("problems: %q", got)
	}
}

// A write begun while the same call holds the write lock waits for it until it fails as
// busy: nothing given a transaction (a *sql.Tx, a *deskWrite) calls what begins a write.

// isStar reports whether e is *name (or *pkg.name).
func isStar(e ast.Expr, pkg, name string) bool {
	s, ok := e.(*ast.StarExpr)
	if !ok {
		return false
	}
	if pkg != "" {
		return isSel(s.X, pkg, name)
	}
	id, ok := s.X.(*ast.Ident)
	return ok && id.Name == name
}

func holdsTx(lists ...*ast.FieldList) bool {
	for _, l := range lists {
		if l != nil && slices.ContainsFunc(l.List, func(f *ast.Field) bool {
			return isStar(f.Type, "sql", "Tx") || isStar(f.Type, "", "deskWrite")
		}) {
			return true
		}
	}
	return false
}

// nestedWrites are the calls, made with a transaction in hand, of a function or a method of
// *Store that begins a write, itself or by what it calls. The methods of *Store are found by
// the receiver and the parameters of that type.
func nestedWrites(fset *token.FileSet, files map[string]*ast.File) []string {
	type call struct {
		name string
		pos  token.Pos
		held bool
	}
	calls := map[string][]call{} // by function ("Store.x" for a method of *Store)
	for _, name := range slices.Sorted(maps.Keys(files)) {
		for _, d := range files[name].Decls {
			fd, ok := d.(*ast.FuncDecl)
			if !ok || fd.Body == nil {
				continue
			}
			fn, stores := fd.Name.Name, map[string]bool{}
			for _, l := range []*ast.FieldList{fd.Recv, fd.Type.Params} {
				if l == nil {
					continue
				}
				for _, f := range l.List {
					if isStar(f.Type, "", "Store") {
						if l == fd.Recv {
							fn = "Store." + fn
						}
						for _, id := range f.Names {
							stores[id.Name] = true
						}
					}
				}
			}
			if fd.Recv != nil && !strings.HasPrefix(fn, "Store.") {
				fn = fset.Position(fd.Pos()).String() + " " + fn // (another type's: nothing calls it by name)
			}
			var walk func(n ast.Node, held bool)
			walk = func(n ast.Node, held bool) {
				ast.Inspect(n, func(n ast.Node) bool {
					switch n := n.(type) {
					case *ast.FuncLit:
						walk(n.Body, held || holdsTx(n.Type.Params))
						return false
					case *ast.CallExpr:
						switch f := n.Fun.(type) {
						case *ast.Ident:
							calls[fn] = append(calls[fn], call{f.Name, n.Pos(), held})
						case *ast.SelectorExpr:
							if x, ok := f.X.(*ast.Ident); ok && stores[x.Name] {
								calls[fn] = append(calls[fn], call{"Store." + f.Sel.Name, n.Pos(), held})
							}
						}
					}
					return true
				})
			}
			walk(fd.Body, holdsTx(fd.Recv, fd.Type.Params))
		}
	}
	writes := map[string]bool{"Store.beginWrite": true}
	for more := true; more; {
		more = false
		for fn, cs := range calls {
			if !writes[fn] && slices.ContainsFunc(cs, func(c call) bool { return writes[c.name] }) {
				writes[fn], more = true, true
			}
		}
	}
	var out []string
	for _, fn := range slices.Sorted(maps.Keys(calls)) {
		for _, c := range calls[fn] {
			if c.held && writes[c.name] {
				out = append(out, fmt.Sprintf("%s: %s, holding a transaction, calls %s, which begins another", fset.Position(c.pos), fn, c.name))
			}
		}
	}
	return out
}

func TestStoreTxDoesNotNest(t *testing.T) {
	fset, files := storeFiles(t)
	report(t, nestedWrites(fset, files), "write transactions begun within another (they wait for its lock):")
}

func TestNestedWrites(t *testing.T) {
	fset, f := parseSrc(t, `package store

func (s *Store) tx(ctx C, fn func(*sql.Tx) error) error { s.beginWrite(ctx); return fn(nil) }
func (s *Store) exec(ctx C) { s.tx(ctx, func(tx *sql.Tx) error { return nil }) }
func (s *Store) Set(ctx C) { s.exec(ctx) }
func (s *Store) Get(ctx C) {}
func by(st *Store) { st.Set(nil) }

func (s *Store) fine(ctx C) {
	s.Set(ctx)
	s.tx(ctx, func(tx *sql.Tx) error { s.Get(ctx); other.Set(ctx); return nil })
}

func (s *Store) closure(ctx C) {
	s.tx(ctx, func(tx *sql.Tx) error {
		s.Set(ctx) // line 16
		return each(func() { by(s) }) // line 17
	})
}

func (s *Store) given(ctx C, tx *sql.Tx) { s.Set(ctx) } // line 21
func (w *deskWrite) desk(s *Store) { s.exec(nil) } // line 22
`)
	got := nestedWrites(fset, map[string]*ast.File{"x.go": f})
	var at []string
	for _, g := range got {
		at = append(at, strings.Split(g, ":")[1])
	}
	slices.Sort(at)
	if want := []string{"16", "17", "21", "22"}; !slices.Equal(at, want) {
		t.Errorf("%q, want lines %q", got, want)
	}
}
