package tui

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"maps"
	"reflect"
	"slices"
	"strings"
	"testing"
)

// A command (func() tea.Msg) runs in a goroutine of its own, while Update changes the
// Model: what it needs is taken before it is returned (Issue #384).

// commandMayRead are the fields of the Model a command may read, and why each is safe.
var commandMayRead = map[string]string{
	"ctx":  "set in New, before any command runs",
	"deps": "set in New, before any command runs",
	"lang": "set in New, before any command runs",
}

// commandReads finds what the commands of files read of a *Model that may change, as
// "position: function reads name". A method of the Model that a command calls is followed:
// it runs in the command's goroutine too. So is a variable that leads into the Model
// (v := &m.askView, w := m.act): what it points to changes. And a function made before the
// command, which it calls (read := func() …).
//
// It reads the syntax alone, one function at a time, and does not see: a pointer into the
// Model that came as a parameter or through two variables, a slice of the Model whose items
// change in place, the methods of other types.
func commandReads(set *token.FileSet, files []*ast.File) []string {
	methods := map[string]*ast.FuncDecl{}
	for _, f := range files {
		for _, d := range f.Decls {
			if fd, ok := d.(*ast.FuncDecl); ok && fd.Body != nil && fd.Recv != nil && isModel(fd.Recv.List[0].Type) {
				methods[fd.Name.Name] = fd
			}
		}
	}
	found := map[string]bool{}
	say := func(n ast.Node, format string, args ...any) {
		found[fmt.Sprintf("%s: ", set.Position(n.Pos()))+fmt.Sprintf(format, args...)] = true
	}
	followed := map[string]bool{}
	var follow func(name string)
	// look checks body, which runs in a command; vars are the names of the Model in it, and
	// parts those that lead into it.
	var look func(fn string, body ast.Node, vars, parts map[string]bool, made map[string]ast.Expr)
	look = func(fn string, body ast.Node, vars, parts map[string]bool, made map[string]ast.Expr) {
		done := map[*ast.Ident]bool{}
		ast.Inspect(body, func(n ast.Node) bool {
			switch n := n.(type) {
			case *ast.KeyValueExpr: // (the name of a field, not a variable)
				if k, ok := n.Key.(*ast.Ident); ok {
					done[k] = true
				}
			case *ast.SelectorExpr:
				done[n.Sel] = true
				x, ok := n.X.(*ast.Ident)
				if !ok || !vars[x.Name] {
					return true
				}
				done[x] = true
				if methods[n.Sel.Name] != nil {
					follow(n.Sel.Name)
				} else if commandMayRead[n.Sel.Name] == "" {
					say(n, "%s reads %s.%s", fn, x.Name, n.Sel.Name)
				}
			case *ast.Ident:
				switch {
				case done[n]:
				case vars[n.Name]:
					say(n, "%s hands on the Model (%s)", fn, n.Name)
				case parts[n.Name]:
					say(n, "%s reads %s, a part of the Model", fn, n.Name)
				case made[n.Name] != nil:
					rest := maps.Clone(made) // (one that calls itself is looked at once)
					delete(rest, n.Name)
					look(fn, made[n.Name], vars, parts, rest)
				}
			}
			return true
		})
	}
	follow = func(name string) {
		if followed[name] {
			return
		}
		followed[name] = true
		vars := map[string]bool{}
		addModels(vars, methods[name].Recv)
		look(name, methods[name].Body, vars, nil, nil)
	}
	for _, f := range files {
		for _, d := range f.Decls {
			fd, ok := d.(*ast.FuncDecl)
			if !ok || fd.Body == nil {
				continue
			}
			vars, parts, made := map[string]bool{}, map[string]bool{}, map[string]ast.Expr{}
			addModels(vars, fd.Recv)
			addModels(vars, fd.Type.Params)
			ast.Inspect(fd.Body, func(n ast.Node) bool {
				switch n := n.(type) {
				case *ast.FuncLit:
					addModels(vars, n.Type.Params)
				case *ast.AssignStmt:
					for i, l := range n.Lhs {
						id, ok := l.(*ast.Ident)
						if !ok || len(n.Lhs) != len(n.Rhs) {
							continue
						}
						if intoModel(n.Rhs[i], vars) {
							parts[id.Name] = true
						}
						switch r := n.Rhs[i].(type) {
						case *ast.FuncLit:
							made[id.Name] = r
						case *ast.SelectorExpr: // (read := m.read)
							if x, ok := r.X.(*ast.Ident); ok && vars[x.Name] && methods[r.Sel.Name] != nil {
								made[id.Name] = r
							}
						}
					}
				}
				return true
			})
			if isCommand(fd.Type) { // (a method used as a command: tea.Cmd(m.read))
				look(fd.Name.Name, fd.Body, vars, parts, made)
				continue
			}
			ast.Inspect(fd.Body, func(n ast.Node) bool {
				if l, ok := n.(*ast.FuncLit); ok && isCommand(l.Type) {
					look(fd.Name.Name, l.Body, vars, parts, made)
					return false
				}
				return true
			})
		}
	}
	return slices.Sorted(maps.Keys(found))
}

// isModel reports whether t is *Model.
func isModel(t ast.Expr) bool {
	s, ok := t.(*ast.StarExpr)
	if !ok {
		return false
	}
	id, ok := s.X.(*ast.Ident)
	return ok && id.Name == "Model"
}

// addModels adds to vars the names in list whose type is *Model.
func addModels(vars map[string]bool, list *ast.FieldList) {
	if list == nil {
		return
	}
	for _, f := range list.List {
		if isModel(f.Type) {
			for _, n := range f.Names {
				vars[n.Name] = true
			}
		}
	}
}

// intoModel reports whether e leads into a Model of vars: the address of a field, or a
// field that is a map or points to a struct of this package (what the store gave is read
// again, never changed in place).
func intoModel(e ast.Expr, vars map[string]bool) bool {
	addr := false
	if u, ok := e.(*ast.UnaryExpr); ok && u.Op == token.AND {
		e, addr = u.X, true
	}
	var path []string
	for {
		s, ok := e.(*ast.SelectorExpr)
		if !ok {
			break
		}
		path, e = append(path, s.Sel.Name), s.X
	}
	if x, ok := e.(*ast.Ident); !ok || !vars[x.Name] || len(path) == 0 {
		return false
	}
	model := reflect.TypeFor[Model]()
	t := model
	for _, name := range slices.Backward(path) {
		if t.Kind() == reflect.Pointer {
			t = t.Elem()
		}
		if t.Kind() != reflect.Struct {
			return false
		}
		f, ok := t.FieldByName(name)
		if !ok { // (a method)
			return false
		}
		if t == model && commandMayRead[name] != "" {
			return false
		}
		t = f.Type
	}
	return addr || t.Kind() == reflect.Map ||
		t.Kind() == reflect.Pointer && t.Elem().Kind() == reflect.Struct && t.Elem().PkgPath() == model.PkgPath()
}

// isCommand reports whether a function of type t runs as a command: what it returns is a
// tea.Msg alone (tea.Cmd, and what tea.Tick and tea.ExecProcess call back).
func isCommand(t *ast.FuncType) bool {
	if t.Results == nil || len(t.Results.List) != 1 {
		return false
	}
	s, ok := t.Results.List[0].Type.(*ast.SelectorExpr)
	if !ok || s.Sel.Name != "Msg" {
		return false
	}
	x, ok := s.X.(*ast.Ident)
	return ok && x.Name == "tea"
}

func TestCommandsReadNothingThatChanges(t *testing.T) {
	t.Parallel()
	for _, r := range commandReads(tuiFiles(t)) {
		t.Errorf("%s: a command runs beside Update, which changes the Model: take it before the command", r)
	}
	for name := range commandMayRead {
		if _, ok := reflect.TypeFor[Model]().FieldByName(name); !ok {
			t.Errorf("%s may be read, but Model has it no more", name)
		}
	}
}

// What a command may read is written nowhere but in New.
func TestWhatCommandsReadIsSetInNew(t *testing.T) {
	t.Parallel()
	set, files := tuiFiles(t)
	walkFuncs(files, func(fn string, _ []ast.Node, n ast.Node) {
		a, ok := n.(*ast.AssignStmt)
		if !ok || fn == "New" {
			return
		}
		for _, l := range a.Lhs {
			for {
				s, ok := l.(*ast.SelectorExpr)
				if !ok {
					break
				}
				if x, ok := s.X.(*ast.Ident); ok && x.Name == "m" && commandMayRead[s.Sel.Name] != "" {
					t.Errorf("%s: %s sets m.%s, which commands read", set.Position(a.Pos()), fn, s.Sel.Name)
				}
				l = s.X
			}
		}
	})
}

// What the test above is to find, and what it is to let through.
func TestCommandReadsFinds(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct{ code, want string }{
		"a field":      {`func (m *Model) f() tea.Cmd { return func() tea.Msg { return m.status } }`, "f reads m.status"},
		"deeper":       {`func (m *Model) f() tea.Cmd { return func() tea.Msg { return m.detail.task.GID } }`, "f reads m.detail"},
		"in a branch":  {`func (m *Model) f() tea.Cmd { return func() tea.Msg { if x { go func() { use(m.act) }() }; return nil } }`, "f reads m.act"},
		"another name": {`func f(mm *Model) tea.Cmd { return func() tea.Msg { return mm.status } }`, "f reads mm.status"},
		"a row's act":  {`func f() any { return func(m *Model) tea.Cmd { return func() tea.Msg { return m.status } } }`, "f reads m.status"},
		"called back":  {`func (m *Model) f() tea.Cmd { return tick(func(t time.Time) tea.Msg { return m.status }) }`, "f reads m.status"},
		"through a method": {`func (m *Model) f() tea.Cmd { return func() tea.Msg { return m.g() } }
func (m *Model) g() any { return m.h() }
func (m *Model) h() any { return m.status }`, "h reads m.status"},
		"a method as a command":  {`func (m *Model) f() tea.Msg { return m.status }`, "f reads m.status"},
		"handed on":              {`func (m *Model) f() tea.Cmd { return func() tea.Msg { return g(m) } }`, "f hands on the Model (m)"},
		"an address":             {`func (m *Model) f() tea.Cmd { l, v := m.lang, &m.askView; return func() tea.Msg { return g(l, v.draft) } }`, "f reads v, a part of the Model"},
		"a pointer":              {`func (m *Model) f() tea.Cmd { w := m.act; return func() tea.Msg { return w.seq } }`, "f reads w, a part of the Model"},
		"a map":                  {`func (m *Model) f() tea.Cmd { x := m.inboxMarks; return func() tea.Msg { return len(x) } }`, "f reads x, a part of the Model"},
		"a function made before": {`func (m *Model) f() tea.Cmd { g := func() string { return m.status }; return func() tea.Msg { return g() } }`, "f reads m.status"},
		"a method kept": {`func (m *Model) f() tea.Cmd { g := m.h; return func() tea.Msg { return g() } }
func (m *Model) h() any { return m.status }`, "h reads m.status"},

		"called before":        {`func (m *Model) f() tea.Cmd { g := func() string { return m.status }; s := g(); return func() tea.Msg { return s } }`, ""},
		"what does not change": {`func (m *Model) f() tea.Cmd { return func() tea.Msg { return g(m.ctx, m.lang, m.deps.App) } }`, ""},
		"taken before":         {`func (m *Model) f() tea.Cmd { s, n := m.status, m.act.seq; return func() tea.Msg { return g(s, n) } }`, ""},
		"no command":           {`func (m *Model) f() any { return func() string { return m.status } }`, ""},
	} {
		set := token.NewFileSet()
		f, err := parser.ParseFile(set, "x.go", "package tui\n"+c.code, 0)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		got := commandReads(set, []*ast.File{f})
		if c.want == "" && len(got) > 0 || c.want != "" && (len(got) != 1 || !strings.HasSuffix(got[0], ": "+c.want)) {
			t.Errorf("%s: found %q, want %q", name, got, c.want)
		}
	}
}
