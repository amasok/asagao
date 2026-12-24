package archtest

import (
	"go/ast"
	"go/parser"
	"go/token"
	"path/filepath"
	"slices"
	"strconv"
	"testing"
)

// A command asagao runs is not handed its token (internal/childenv): each function (or
// variable) that makes an exec.Cmd sets its Env, and not to os.Environ() as it is. Those
// that hand on the whole environment are listed, with why.

// wholeEnv are the functions whose command gets asagao's own environment.
var wholeEnv = map[string]string{
	"internal/webctl/webctl_unix.go Spawn": "asagao itself, which logs in with ASANA_TOKEN",
	"internal/cli/tui.go viewImages":       "asagao itself",
	"internal/cli/tui.go runEditor":        "the user's own editor, as when they start it: asagao may be run from it",
	"internal/cli/brief.go editBriefBody":  "the user's own editor, as when they start it: asagao may be run from it",
}

func TestCommandsDoNotGetTheToken(t *testing.T) {
	g := loadModule(t)
	var found []string
	for _, p := range g.packages() {
		switch l, _ := layerOf(p); {
		case l == layerTest, l == layerTestSupport, p == "scripts/realcheck":
			continue
		}
		for _, name := range g.pkgs[p].files {
			fns, err := withoutEnv(filepath.Join(g.pkgs[p].dir, name), nil)
			if err != nil {
				t.Fatal(err)
			}
			for _, fn := range fns {
				found = append(found, p+"/"+name+" "+fn)
			}
		}
	}
	var news, stale []string
	for _, f := range found {
		if wholeEnv[f] == "" {
			news = append(news, f)
		}
	}
	for f := range wholeEnv {
		if !slices.Contains(found, f) {
			stale = append(stale, f)
		}
	}
	report(t, news, "commands run with asagao's whole environment, ASANA_TOKEN too (set cmd.Env from childenv.Environ() in the function that makes the command):")
	report(t, stale, "wholeEnv lines that no longer happen (delete them):")
}

// withoutEnv are the functions and variables of the Go file at path (or src, when not nil)
// that make a command and do not set its Env, or set it to os.Environ() itself or with
// more appended.
func withoutEnv(path string, src any) ([]string, error) {
	f, err := parser.ParseFile(token.NewFileSet(), path, src, parser.SkipObjectResolution)
	if err != nil {
		return nil, err
	}
	pkgs := map[string]string{} // the name in the file: the path
	for _, imp := range f.Imports {
		p, _ := strconv.Unquote(imp.Path.Value)
		name := filepath.Base(p)
		if imp.Name != nil {
			name = imp.Name.Name
		}
		pkgs[name] = p
	}
	is := func(e ast.Expr, pkg string, names ...string) bool {
		s, ok := e.(*ast.SelectorExpr)
		if !ok {
			return false
		}
		x, ok := s.X.(*ast.Ident)
		return ok && pkgs[x.Name] == pkg && slices.Contains(names, s.Sel.Name)
	}
	var whole func(e ast.Expr) bool
	whole = func(e ast.Expr) bool {
		if id, ok := e.(*ast.Ident); ok && id.Name == "nil" { // (exec then hands on its own)
			return true
		}
		c, ok := e.(*ast.CallExpr)
		if !ok {
			return false
		}
		if id, ok := c.Fun.(*ast.Ident); ok && id.Name == "append" && len(c.Args) > 0 {
			return whole(c.Args[0])
		}
		s, ok := c.Fun.(*ast.SelectorExpr) // os.Environ, or the command's own cmd.Environ
		if !ok || s.Sel.Name != "Environ" {
			return false
		}
		x, ok := s.X.(*ast.Ident)
		return !ok || x.Name != "childenv"
	}
	var out []string
	check := func(name string, n ast.Node) {
		made, set, bad := 0, 0, false
		ast.Inspect(n, func(n ast.Node) bool {
			switch n := n.(type) {
			case *ast.SelectorExpr:
				if is(n, "os/exec", "Command", "CommandContext") || is(n, "os", "StartProcess") || is(n, "syscall", "ForkExec", "StartProcess", "Exec") {
					made++
				}
			case *ast.CompositeLit:
				if is(n.Type, "os/exec", "Cmd") {
					made++
				}
			case *ast.AssignStmt:
				for i, l := range n.Lhs {
					if s, ok := l.(*ast.SelectorExpr); ok && s.Sel.Name == "Env" && len(n.Rhs) == len(n.Lhs) {
						set++
						bad = bad || whole(n.Rhs[i])
					}
				}
			}
			return true
		})
		if made > set || made > 0 && bad {
			out = append(out, name)
		}
	}
	for _, d := range f.Decls {
		switch d := d.(type) {
		case *ast.FuncDecl:
			check(d.Name.Name, d)
		case *ast.GenDecl:
			for _, s := range d.Specs {
				if v, ok := s.(*ast.ValueSpec); ok {
					check(v.Names[0].Name, v)
				}
			}
		}
	}
	return out, nil
}

func TestWithoutEnvFindsIt(t *testing.T) {
	const head = "package p\nimport (\n\"os\"\n\"os/exec\"\nrun \"os/exec\"\n)\n"
	for _, tc := range []struct {
		src  string
		want []string
	}{
		{"func f() { exec.Command(\"a\").Run() }", []string{"f"}},
		{"func f() { c := run.CommandContext(nil, \"a\"); c.Run() }", []string{"f"}},
		{"var start = func() error { return exec.Command(\"a\").Start() }", []string{"start"}},
		{"var mk = exec.Command", []string{"mk"}},
		{"func f() { c := &exec.Cmd{Path: \"a\"}; c.Run() }", []string{"f"}},
		{"func f() { c := exec.Command(\"a\"); c.Env = os.Environ() }", []string{"f"}},
		{"func f() { c := exec.Command(\"a\"); c.Env = append(os.Environ(), \"A=1\") }", []string{"f"}},
		{"func f() { c := exec.Command(\"a\"); c.Env = nil }", []string{"f"}},
		{"func f() { c := exec.Command(\"a\"); c.Env = append(c.Environ(), \"A=1\") }", []string{"f"}},
		{"func f() { c := exec.Command(\"a\"); c.Env = env(); exec.Command(\"b\").Run() }", []string{"f"}},
		{"func f() { c := exec.Command(\"a\"); c.Env = childenv.Environ() }", nil},
		{"func f() { c := exec.Command(\"a\"); c.Env = drop(os.Environ()) }", nil},
		{"func f() { exec.LookPath(\"a\") }", nil},
	} {
		got, err := withoutEnv("x.go", head+tc.src)
		if err != nil {
			t.Fatal(err)
		}
		if !slices.Equal(got, tc.want) {
			t.Errorf("%s: %v, want %v", tc.src, got, tc.want)
		}
	}
}
