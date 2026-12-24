package tui

import (
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"reflect"
	"strings"
	"testing"
)

// sources are the files of the package without its tests, by name.
func sources(t *testing.T) map[string]*ast.File {
	t.Helper()
	pkgs, err := parser.ParseDir(token.NewFileSet(), ".", func(f fs.FileInfo) bool { return !strings.HasSuffix(f.Name(), "_test.go") }, 0)
	if err != nil {
		t.Fatal(err)
	}
	return pkgs["tui"].Files
}

// isTeaMsg reports whether e is written tea.Msg.
func isTeaMsg(e ast.Expr) bool {
	s, ok := e.(*ast.SelectorExpr)
	if !ok {
		return false
	}
	x, ok := s.X.(*ast.Ident)
	return ok && x.Name == "tea" && s.Sel.Name == "Msg"
}

// takers are the functions that take each message type by looking at it: those given a
// tea.Msg that say whether they took it, and the two Updates.
func takers(t *testing.T) map[string][]string {
	t.Helper()
	out := map[string][]string{}
	take := func(fn string, e ast.Expr) {
		if id, ok := e.(*ast.Ident); ok && strings.HasSuffix(id.Name, "Msg") {
			out[id.Name] = append(out[id.Name], fn)
		}
	}
	for _, f := range sources(t) {
		for _, d := range f.Decls {
			fn, ok := d.(*ast.FuncDecl)
			if !ok || fn.Recv == nil {
				continue
			}
			ps, rs := fn.Type.Params.List, fn.Type.Results
			if len(ps) != 1 || !isTeaMsg(ps[0].Type) || rs == nil {
				continue
			}
			last, ok := rs.List[len(rs.List)-1].Type.(*ast.Ident)
			if fn.Name.Name != "Update" && (!ok || last.Name != "bool") {
				continue
			}
			ast.Inspect(fn.Body, func(n ast.Node) bool {
				switch n := n.(type) {
				case *ast.FuncLit:
					return false
				case *ast.CaseClause:
					for _, e := range n.List {
						take(fn.Name.Name, e)
					}
				case *ast.TypeAssertExpr:
					take(fn.Name.Name, n.Type)
				}
				return true
			})
		}
	}
	delete(out, "ownMsg") // (handle)
	return out
}

// Every message is taken, and in one place: one taken nowhere is dropped without a word,
// and of two places the later one never sees it. Those of allMsgs are by their handle (the
// compiler looks); those of outerMsgs are looked for, once, before it.
func TestMessagesAreTakenOnce(t *testing.T) {
	t.Parallel()
	got := takers(t)
	for _, m := range outerMsgs {
		name := reflect.TypeOf(m).Name()
		if _, ok := m.(ownMsg); ok {
			t.Errorf("%s has a handle: put it in allMsgs", name)
		}
		if by := got[name]; len(by) != 1 && name != "quietMsg" { // (work.run and markHere take that one: it never comes to an Update)
			t.Errorf("%s is taken by %v, want one place", name, by)
		}
		delete(got, name)
	}
	if len(got) > 0 {
		t.Errorf("taken before their handle: %v", got)
	}
}

// What a command gives is called …Msg: the tests find the messages by their names.
func TestMessagesAreNamedSo(t *testing.T) {
	t.Parallel()
	for file, f := range sources(t) {
		ast.Inspect(f, func(n ast.Node) bool {
			var typ *ast.FuncType
			var body *ast.BlockStmt
			switch n := n.(type) {
			case *ast.FuncDecl:
				typ, body = n.Type, n.Body
			case *ast.FuncLit:
				typ, body = n.Type, n.Body
			}
			if typ == nil || body == nil || typ.Results == nil || !isTeaMsg(typ.Results.List[0].Type) {
				return true
			}
			ast.Inspect(body, func(n ast.Node) bool {
				if _, ok := n.(*ast.FuncLit); ok {
					return false // (looked at by itself)
				}
				r, ok := n.(*ast.ReturnStmt)
				if !ok || len(r.Results) == 0 {
					return true
				}
				e := r.Results[0]
				if u, ok := e.(*ast.UnaryExpr); ok {
					e = u.X
				}
				if lit, ok := e.(*ast.CompositeLit); ok {
					if id, ok := lit.Type.(*ast.Ident); ok && !strings.HasSuffix(id.Name, "Msg") {
						t.Errorf("%s: a command gives a %s: call it …Msg", file, id.Name)
					}
				}
				return true
			})
			return true
		})
	}
}
