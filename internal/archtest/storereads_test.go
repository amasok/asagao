package archtest

import (
	"fmt"
	"go/ast"
	"go/token"
	"maps"
	"slices"
	"strings"
	"testing"
)

// The error of a read of the store is not dropped (Issue #384): "there is no such row" and
// "it could not be read" are not the same. Where no row is fine, the read is scanIfAny. In
// internal/store's own code, a call of storeReads whose error is given to _, is not taken,
// or is only compared with nil by an if of its own (if err := …; err == nil, or err != nil
// with a body that does not name err) is stopped. Tests are not checked.

// storeReads are the functions and methods that read one row, by name.
var storeReads = []string{"Scan", "scanIfAny", "SyncState", "anchorName", "deskProjectRow",
	"taskName", "taskLabel", "targetName", "taskCacheStr", "taskWorkspace", "valueDisplay"}

// droppedReadsAllowed are the functions that may, with why.
var droppedReadsAllowed = map[string]string{
	"auditTarget":           "the name in a line of the record: the record never stops a write",
	"discardUnrecordedCopy": "a file it cannot tell is unused is kept",
}

// readCall is the name of the read e calls ("" when it is none).
func readCall(e ast.Expr) string {
	c, ok := ast.Unparen(e).(*ast.CallExpr)
	if !ok {
		return ""
	}
	name := ""
	switch f := c.Fun.(type) {
	case *ast.Ident:
		name = f.Name
	case *ast.SelectorExpr:
		name = f.Sel.Name
	}
	if !slices.Contains(storeReads, name) {
		return ""
	}
	return name
}

// names reports whether n names the variable v.
func names(n ast.Node, v string) bool {
	found := false
	ast.Inspect(n, func(n ast.Node) bool {
		if id, ok := n.(*ast.Ident); ok && id.Name == v {
			found = true
		}
		return true
	})
	return found
}

// comparesNil reports whether cond asks, anywhere, for something to be nil (op ==), or
// not to be (op !=).
func comparesNil(cond ast.Expr, op token.Token) bool {
	found := false
	ast.Inspect(cond, func(n ast.Node) bool {
		if b, ok := n.(*ast.BinaryExpr); ok && b.Op == op {
			if id, ok := b.Y.(*ast.Ident); ok && id.Name == "nil" {
				found = true
			}
		}
		return true
	})
	return found
}

// droppedReads are the reads of f whose error is dropped: "file:line: function: read".
func droppedReads(fset *token.FileSet, f *ast.File) (out []string, fns []string) {
	for _, d := range f.Decls {
		add := func(n ast.Node, read string) {
			p := fset.Position(n.Pos())
			out = append(out, fmt.Sprintf("%s:%d: %s: the error of %s is dropped", p.Filename, p.Line, declName(d), read))
			fns = append(fns, declName(d))
		}
		ast.Inspect(d, func(n ast.Node) bool {
			switch n := n.(type) {
			case *ast.ExprStmt:
				if r := readCall(n.X); r != "" {
					add(n, r)
				}
			case *ast.AssignStmt:
				if len(n.Rhs) != 1 {
					return true
				}
				if id, ok := n.Lhs[len(n.Lhs)-1].(*ast.Ident); ok && id.Name == "_" {
					if r := readCall(n.Rhs[0]); r != "" {
						add(n, r)
					}
				}
			case *ast.IfStmt:
				a, ok := n.Init.(*ast.AssignStmt)
				if !ok || len(a.Rhs) != 1 {
					return true
				}
				r, err := readCall(a.Rhs[0]), ""
				switch v := a.Lhs[len(a.Lhs)-1].(type) {
				case *ast.Ident:
					err = v.Name
				case *ast.SelectorExpr: // (a field: x.err)
					err = v.Sel.Name
				}
				if r != "" && (n.Else == nil && comparesNil(n.Cond, token.EQL) ||
					comparesNil(n.Cond, token.NEQ) && !names(n.Body, err)) {
					add(n, r)
				}
			}
			return true
		})
	}
	return out, fns
}

func TestStoreReadErrorsAreKept(t *testing.T) {
	fset, files := storeFiles(t)
	var bad []string
	used := map[string]bool{}
	for _, name := range slices.Sorted(maps.Keys(files)) {
		found, fns := droppedReads(fset, files[name])
		for i, fn := range fns {
			if droppedReadsAllowed[fn] != "" {
				used[fn] = true
				continue
			}
			bad = append(bad, found[i])
		}
	}
	for fn := range droppedReadsAllowed {
		if !used[fn] {
			bad = append(bad, "droppedReadsAllowed: "+fn+" drops none: remove the line")
		}
	}
	report(t, bad, "reads of the store whose error is dropped (scanIfAny where no row is fine):")
}

func TestDroppedReads(t *testing.T) {
	fset, f := parseSrc(t, `package store

func bad() {
	_ = tx.QueryRowContext(ctx, "q").Scan(&v)
	_ = scanIfAny(row, &v)
	v, _ := s.SyncState(ctx, k)
	row.Scan(&v)
	if err := row.Scan(&v); err == nil && v != "" {
		use(v)
	}
	if err := row.Scan(&v); err != nil || v == "" { // line 11
		return nil
	}
}

func fine() error {
	err := row.Scan(&v)
	if err := row.Scan(&v); err != nil || v == "" {
		return err
	}
	if err := scanIfAny(row, &v); err != nil {
		return err
	}
	if err := row.Scan(&v); err == nil {
		use(v)
	} else if !errors.Is(err, ErrNotFound) {
		return err
	}
	_ = other(v)
	return row.Scan(&v)
}
`)
	got, _ := droppedReads(fset, f)
	var at []string
	for _, g := range got {
		at = append(at, strings.Split(g, ":")[1])
	}
	if want := []string{"4", "5", "6", "7", "8", "11"}; !slices.Equal(at, want) {
		t.Errorf("%q, want lines %q", got, want)
	}
}
