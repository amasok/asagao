package archtest

import (
	"errors"
	"fmt"
	"go/ast"
	"go/constant"
	"go/parser"
	"go/token"
	"go/types"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"
)

// Tests do not wait for a fixed time (ADR 0014, Issue #381). In every *_test.go, and in
// the packages the tests are written with, these are stopped (sleepsIn):
//
//   - time.Sleep, called or handed on
//   - a wait of a fixed time below shortWait: time.After, NewTimer, NewTicker, Tick and
//     AfterFunc. As the limit of something awaited a second and more is fine, and costs nothing
//   - a receive from time.After, Tick or NewTimer that waits for nothing else, however long
//
// In a function literal handed to synctest.Test the clock is not the real one: all is fine.
//
// What cannot be told is not stopped: a duration that is computed or an argument, a
// context.WithTimeout that is only waited out. ADR 0014 says not to.

// shortWait is what a limit is at least: below it, a wait is taken for a sleep.
const shortWait = time.Second

// sleepException is a function that may wait: nothing can tell it, or only the real clock
// shows what it checks (ADR 0014).
type sleepException struct {
	file, fn string
	// waits is how many there are in it.
	waits int
	why   string
}

// sleepExceptions are the waits that stay.
var sleepExceptions = []sleepException{
	{"internal/testsupport/poll/poll.go", "Until", 1, "the time between two looks, for what nothing can tell"},
	{"internal/tuictl/quit_attack_test.go", "drip", 1, "an answer that comes a little at a time must not put off a socket's deadline, which goes by the real clock"},
}

// sleepsLeft is the folder of the waits not put right yet, one file for each package, so
// that packages put right at the same time do not touch the same file: internal/cli's are in
// internal/cli.txt, a line "<how many> <file>" each. They only go down: remove the line of a
// file that has none left, and the package's file with its last line.
const sleepsLeft = "testdata/sleeps"

func TestNoSleepInTests(t *testing.T) {
	found, err := moduleSleeps(filepath.Join("..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	left, err := readSleepsLeft(os.DirFS(sleepsLeft))
	if err != nil {
		t.Fatal(err)
	}
	report(t, sleepProblems(found, left, sleepExceptions), "tests that wait for a fixed time (docs/design/adr/0014-no-sleep-in-tests.md; the waits left are in internal/archtest/"+sleepsLeft+"):")
}

// sleep is one wait: where it is, the function around it ("" outside of one) and what.
type sleep struct {
	file string
	line int
	fn   string
	what string
}

// sleepProblems compares the waits found with those left to put right (by file) and the
// exceptions: each must be exactly as many as said.
func sleepProblems(found []sleep, left map[string]int, exceptions []sleepException) []string {
	var out []string
	excepted := make([]int, len(exceptions))
	byFile := map[string][]sleep{}
	for _, s := range found {
		if i := slices.IndexFunc(exceptions, func(e sleepException) bool { return e.file == s.file && e.fn == s.fn }); i >= 0 {
			excepted[i]++
			continue
		}
		byFile[s.file] = append(byFile[s.file], s)
	}
	for i, e := range exceptions {
		if e.why == "" {
			out = append(out, fmt.Sprintf("sleepExceptions: %s %s has no why", e.file, e.fn))
		}
		if excepted[i] != e.waits {
			out = append(out, fmt.Sprintf("sleepExceptions: %s %s has %d waits, not %d", e.file, e.fn, excepted[i], e.waits))
		}
	}
	for _, file := range slices.Sorted(maps.Keys(byFile)) {
		if n := len(byFile[file]); n > left[file] {
			msg := fmt.Sprintf("%s: %d waits, %d were left. Do not wait for a fixed time:", file, n, left[file])
			for _, s := range byFile[file] {
				msg += fmt.Sprintf("\n\t\tline %d: %s", s.line, s.what)
			}
			out = append(out, msg)
		}
	}
	for _, file := range slices.Sorted(maps.Keys(left)) {
		switch n := len(byFile[file]); {
		case n == 0:
			out = append(out, fmt.Sprintf("%s: none left: remove its line from %s (and the file with its last line)", file, leftFile(file)))
		case n < left[file]:
			out = append(out, fmt.Sprintf("%s: %d left, not %d: lower the number in %s", file, n, left[file], leftFile(file)))
		}
	}
	return out
}

// leftFile is the file of sleepsLeft that has the line of a test file.
func leftFile(file string) string {
	return sleepsLeft + "/" + filepath.ToSlash(filepath.Dir(file)) + ".txt"
}

// readSleepsLeft reads the files of sleepsLeft: how many waits are left, by test file.
func readSleepsLeft(dir fs.FS) (map[string]int, error) {
	out := map[string]int{}
	err := fs.WalkDir(dir, ".", func(path string, d fs.DirEntry, err error) error {
		if errors.Is(err, fs.ErrNotExist) && path == "." {
			return nil // (nothing is left)
		}
		if err != nil || d.IsDir() {
			return err
		}
		pkg, ok := strings.CutSuffix(path, ".txt")
		if !ok {
			return fmt.Errorf("%s: not a .txt", path)
		}
		b, err := fs.ReadFile(dir, path)
		if err != nil {
			return err
		}
		if strings.TrimSpace(string(b)) == "" {
			return fmt.Errorf("%s: empty: remove it", path)
		}
		for line := range strings.Lines(string(b)) {
			f := strings.Fields(line)
			if len(f) != 2 {
				return fmt.Errorf("%s: not \"<how many> <file>\": %q", path, line)
			}
			n, err := strconv.Atoi(f[0])
			if err != nil || n <= 0 || strings.Contains(f[1], "/") {
				return fmt.Errorf("%s: not \"<how many> <file>\": %q", path, line)
			}
			file := pkg + "/" + f[1]
			if out[file] != 0 {
				return fmt.Errorf("%s: %s is there twice", path, f[1])
			}
			out[file] = n
		}
		return nil
	})
	return out, err
}

// moduleSleeps are the waits in the test files below root and in the packages the tests are
// written with. Every file is read, whatever its build tags.
func moduleSleeps(root string) ([]sleep, error) {
	fset := token.NewFileSet()
	dirs := map[string]map[string]*ast.File{}
	err := walkGo(root, func(path, dir, name string) error {
		f, err := parser.ParseFile(fset, path, nil, parser.SkipObjectResolution)
		if err != nil {
			return err
		}
		if dirs[dir] == nil {
			dirs[dir] = map[string]*ast.File{}
		}
		dirs[dir][name] = f
		return nil
	})
	if err != nil {
		return nil, err
	}
	std, err := clockPackages()
	if err != nil {
		return nil, err
	}
	var out []sleep
	for _, dir := range slices.Sorted(maps.Keys(dirs)) {
		support := dir == "internal/testguard" || dir == "internal/testsupport" || strings.HasPrefix(dir, "internal/testsupport/")
		out = append(out, sleepsIn(fset, dir, dirs[dir], std, func(name string) bool {
			return support || strings.HasSuffix(name, "_test.go")
		})...)
	}
	return out, nil
}

// clockSource is what the check knows of package time. The types of the test files are
// found with it and synctestSource alone (nothing is compiled): so a name is the clock's
// whatever the file calls the package, and a duration written with constants has its value.
const clockSource = `package time

type Duration int64

const (
	Nanosecond  Duration = 1
	Microsecond          = 1000 * Nanosecond
	Millisecond          = 1000 * Microsecond
	Second               = 1000 * Millisecond
	Minute               = 60 * Second
	Hour                 = 60 * Minute
)

type Time struct{}
type Timer struct{ C <-chan Time }
type Ticker struct{ C <-chan Time }

func Sleep(d Duration)
func After(d Duration) <-chan Time
func Tick(d Duration) <-chan Time
func NewTimer(d Duration) *Timer
func NewTicker(d Duration) *Ticker
func AfterFunc(d Duration, f func()) *Timer
`

const synctestSource = `package synctest

func Test(args ...any)
`

type clockImporter map[string]*types.Package

func (m clockImporter) Import(path string) (*types.Package, error) {
	if p := m[path]; p != nil {
		return p, nil
	}
	return nil, errors.New("not known here") // (what is of it has no type, and is left alone)
}

func clockPackages() (clockImporter, error) {
	out := clockImporter{}
	for path, src := range map[string]string{"time": clockSource, "testing/synctest": synctestSource} {
		fset := token.NewFileSet()
		f, err := parser.ParseFile(fset, path+".go", src, 0)
		if err != nil {
			return nil, err
		}
		if out[path], err = (&types.Config{IgnoreFuncBodies: true}).Check(path, fset, []*ast.File{f}, nil); err != nil {
			return nil, err
		}
	}
	return out, nil
}

// sleepsIn are the waits in the files of the folder dir that checked says to look at; the
// other files give the constants.
func sleepsIn(fset *token.FileSet, dir string, files map[string]*ast.File, std clockImporter, checked func(name string) bool) []sleep {
	info := &types.Info{Types: map[ast.Expr]types.TypeAndValue{}, Uses: map[*ast.Ident]types.Object{}}
	pkgs := map[string][]*ast.File{} // (p and p_test)
	for _, name := range slices.Sorted(maps.Keys(files)) {
		p := files[name].Name.Name
		pkgs[p] = append(pkgs[p], files[name])
	}
	checkedAs := map[string]*types.Package{}
	for p, fs := range pkgs {
		// Much is not known (the other packages) and some is there twice (files of other
		// systems): the errors say nothing.
		conf := types.Config{Importer: std, Error: func(error) {}}
		checkedAs[p], _ = conf.Check(p, fset, fs, info)
	}
	var out []sleep
	for _, name := range slices.Sorted(maps.Keys(files)) {
		if !checked(name) {
			continue
		}
		w := &sleepWalk{fset: fset, pkg: checkedAs[files[name].Name.Name], info: info, awaited: map[ast.Expr]bool{}}
		for _, d := range files[name].Decls {
			fn := ""
			if fd, ok := d.(*ast.FuncDecl); ok {
				fn = fd.Name.Name
			}
			ast.Inspect(d, func(n ast.Node) bool {
				what, into := w.look(n)
				if what != "" {
					out = append(out, sleep{file: dir + "/" + name, line: fset.Position(n.Pos()).Line, fn: fn, what: what})
				}
				return into
			})
		}
	}
	return out
}

// sleepWalk looks at the nodes of a file, from the outside in.
type sleepWalk struct {
	fset *token.FileSet
	pkg  *types.Package
	info *types.Info
	// awaited are the receives that a select awaits beside something else, and the calls
	// that were told of with the receive from them.
	awaited map[ast.Expr]bool
}

// know finds the types of e when the check of its package passed it over: go/types does not
// look at the value of a map literal whose key it does not know (a constant of another
// package).
func (w *sleepWalk) know(e ast.Expr) {
	if _, ok := w.info.Types[e]; !ok {
		_ = types.CheckExpr(w.fset, w.pkg, e.Pos(), e, w.info)
	}
}

// look says what n waits for ("": it does not), and whether to look into it.
func (w *sleepWalk) look(n ast.Node) (what string, into bool) {
	switch n := n.(type) {
	case *ast.SelectorExpr:
		if x, ok := n.X.(*ast.Ident); ok && w.info.Uses[x] == nil {
			w.know(n)
		}
	case *ast.RangeStmt:
		if call, ok := ast.Unparen(n.X).(*ast.CallExpr); ok {
			if name := w.of(call.Fun, "time"); name == "After" || name == "Tick" {
				w.awaited[call] = true
				return "waits for time." + name + " alone", true
			}
		}
	case *ast.SelectStmt:
		if len(n.Body.List) < 2 {
			return "", true
		}
		for _, c := range n.Body.List {
			switch s := c.(*ast.CommClause).Comm.(type) {
			case *ast.ExprStmt:
				w.awaited[ast.Unparen(s.X)] = true
			case *ast.AssignStmt:
				w.awaited[ast.Unparen(s.Rhs[0])] = true
			}
		}
	case *ast.UnaryExpr:
		if n.Op != token.ARROW || w.awaited[n] {
			return "", true
		}
		x := ast.Unparen(n.X)
		if sel, ok := x.(*ast.SelectorExpr); ok && sel.Sel.Name == "C" { // time.NewTimer(d).C
			x = ast.Unparen(sel.X)
		}
		if call, ok := x.(*ast.CallExpr); ok {
			if name := w.of(call.Fun, "time"); slices.Contains([]string{"After", "Tick", "NewTimer", "NewTicker"}, name) {
				w.awaited[call] = true
				return "waits for time." + name + " alone", true
			}
		}
	case *ast.CallExpr:
		if w.of(n.Fun, "testing/synctest") == "Test" {
			for _, a := range n.Args {
				if _, ok := ast.Unparen(a).(*ast.FuncLit); ok {
					return "", false
				}
			}
			return "", true
		}
		name := w.of(n.Fun, "time")
		if w.awaited[n] || len(n.Args) == 0 || !slices.Contains([]string{"After", "Tick", "NewTimer", "NewTicker", "AfterFunc"}, name) {
			return "", true
		}
		w.know(n.Args[0])
		if v := w.info.Types[n.Args[0]].Value; v != nil {
			if d, ok := constant.Int64Val(constant.ToInt(v)); ok && d > 0 && time.Duration(d) < shortWait {
				return fmt.Sprintf("time.%s of %s, below %s", name, time.Duration(d), shortWait), true
			}
		}
	case *ast.Ident:
		if o := w.info.Uses[n]; o != nil && o.Pkg() != nil && o.Pkg().Path() == "time" && o.Name() == "Sleep" {
			return "time.Sleep", true
		}
	}
	return "", true
}

// of is the name of the function of package path that e is, or "".
func (w *sleepWalk) of(e ast.Expr, path string) string {
	var id *ast.Ident
	switch e := ast.Unparen(e).(type) {
	case *ast.Ident: // (a dot import)
		id = e
	case *ast.SelectorExpr:
		id = e.Sel
	default:
		return ""
	}
	if w.info.Uses[id] == nil {
		w.know(ast.Unparen(e))
	}
	if f, ok := w.info.Uses[id].(*types.Func); ok && f.Pkg() != nil && f.Pkg().Path() == path {
		return f.Name()
	}
	return ""
}

func TestSleepsIn(t *testing.T) {
	files := map[string]string{
		"x_test.go": `package x

import (
	"testing"
	"testing/synctest"
	"time"
	tm "time"
	"example.com/other"
)

const tick = 10 * time.Millisecond

func sleeps(d time.Duration) {
	time.Sleep(d)
	tm.Sleep(1)
	nap := time.Sleep // line 16
	other.Do(func() { nap(1); time.Sleep(1) })
	other.Sleep(1)
}

func limits(done chan int, d time.Duration) {
	select {
	case <-done:
	case <-time.After(5 * time.Second):
	}
	select {
	case <-done:
	case <-time.After(d):
	}
	time.AfterFunc(time.Second, nil)
	time.NewTimer(0)
}

func short(done chan int) {
	select {
	case <-done:
	case <-time.After(tick): // line 37
	}
	select {
	case <-done:
	case _ = <-tm.NewTimer(other_ms * time.Millisecond).C: // line 41
	}
	time.AfterFunc(time.Duration(50)*time.Millisecond, nil)
	time.NewTicker(tick)
}

func alone(done chan int, d time.Duration) {
	<-time.After(d) // line 48
	select {
	case <-time.After(time.Hour): // line 50
	}
	<-(time.NewTimer(tick).C)
	select {
	case <-done:
		<-time.After(time.Minute) // line 55
	case <-time.After(d):
	}
}

func bubble(t *testing.T) {
	synctest.Test(t, func(t *testing.T) { time.Sleep(1); <-time.After(tick) })
	time.Sleep(2) // line 62
	synctest.Test(t, named)
}

func named(t *testing.T) { time.Sleep(1) } // line 66

func shadowed(time interface{ Sleep(int) }) { time.Sleep(1) }

var asValue = map[string]any{"sleep": time.Sleep}

// go/types passes over the values of keys it does not know
var unknownKeys = map[other.K]func(){
	other.K1: func() { tm.Sleep(1) }, // line 74
	other.K2: func() {
		select {
		case <-time.After(tick): // line 77
		case <-other.C:
		}
	},
	other.K3: func() { synctest.Test(nil, func(*testing.T) { time.Sleep(1) }) },
}

func unknownKey() {
	_ = map[string]struct{ f func() }{other.K1: {f: func() { time.Sleep(1) }}} // line 85
	for range time.Tick(time.Second) { // line 86
	}
}
`,
		"x.go": `package x

import "time"

const other_ms = 20

func fine() { time.Sleep(1) }
`,
		"x_ext_test.go": `package x_test

import . "time"

func dot() { Sleep(1); <-After(Hour) }
`,
		"x_linux_test.go": `package x

import "time"

func onOne() { time.Sleep(1) }
`,
		"x_darwin_test.go": `package x

import "time"

func onOne() { time.Sleep(1) }
`,
	}
	fset := token.NewFileSet()
	parsed := map[string]*ast.File{}
	for name, src := range files {
		f, err := parser.ParseFile(fset, name, src, parser.SkipObjectResolution)
		if err != nil {
			t.Fatal(err)
		}
		parsed[name] = f
	}
	std, err := clockPackages()
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, s := range sleepsIn(fset, "p", parsed, std, func(name string) bool { return strings.HasSuffix(name, "_test.go") }) {
		got = append(got, fmt.Sprintf("%s:%d %s: %s", s.file, s.line, s.fn, s.what))
	}
	want := []string{
		"p/x_darwin_test.go:5 onOne: time.Sleep",
		"p/x_ext_test.go:5 dot: time.Sleep",
		"p/x_ext_test.go:5 dot: waits for time.After alone",
		"p/x_linux_test.go:5 onOne: time.Sleep",
		"p/x_test.go:14 sleeps: time.Sleep",
		"p/x_test.go:15 sleeps: time.Sleep",
		"p/x_test.go:16 sleeps: time.Sleep",
		"p/x_test.go:17 sleeps: time.Sleep",
		"p/x_test.go:37 short: time.After of 10ms, below 1s",
		"p/x_test.go:41 short: time.NewTimer of 20ms, below 1s",
		"p/x_test.go:43 short: time.AfterFunc of 50ms, below 1s",
		"p/x_test.go:44 short: time.NewTicker of 10ms, below 1s",
		"p/x_test.go:48 alone: waits for time.After alone",
		"p/x_test.go:50 alone: waits for time.After alone",
		"p/x_test.go:52 alone: waits for time.NewTimer alone",
		"p/x_test.go:55 alone: waits for time.After alone",
		"p/x_test.go:62 bubble: time.Sleep",
		"p/x_test.go:66 named: time.Sleep",
		"p/x_test.go:70 : time.Sleep",
		"p/x_test.go:74 : time.Sleep",
		"p/x_test.go:77 : time.After of 10ms, below 1s",
		"p/x_test.go:85 unknownKey: time.Sleep",
		"p/x_test.go:86 unknownKey: waits for time.Tick alone",
	}
	if !slices.Equal(got, want) {
		t.Errorf("got\n\t%s\nwant\n\t%s", strings.Join(got, "\n\t"), strings.Join(want, "\n\t"))
	}
}

func TestSleepProblems(t *testing.T) {
	found := []sleep{
		{"p/a_test.go", 3, "f", "time.Sleep"}, {"p/a_test.go", 4, "g", "time.Sleep"},
		{"p/b_test.go", 5, "f", "time.Sleep"},
		{"q/poll.go", 6, "Until", "time.Sleep"},
	}
	exceptions := []sleepException{{"q/poll.go", "Until", 1, "why"}}
	for name, c := range map[string]struct {
		left       map[string]int
		exceptions []sleepException
		want       []string // what each problem begins with
	}{
		"as said":            {map[string]int{"p/a_test.go": 2, "p/b_test.go": 1}, exceptions, nil},
		"a new one":          {map[string]int{"p/a_test.go": 1, "p/b_test.go": 1}, exceptions, []string{"p/a_test.go: 2 waits, 1 were left"}},
		"a new file":         {map[string]int{"p/a_test.go": 2}, exceptions, []string{"p/b_test.go: 1 waits, 0 were left"}},
		"fewer":              {map[string]int{"p/a_test.go": 3, "p/b_test.go": 1}, exceptions, []string{"p/a_test.go: 2 left, not 3: lower the number in testdata/sleeps/p.txt"}},
		"none left":          {map[string]int{"p/a_test.go": 2, "p/b_test.go": 1, "p/c_test.go": 1}, exceptions, []string{"p/c_test.go: none left: remove its line"}},
		"an exception more":  {map[string]int{"p/a_test.go": 2, "p/b_test.go": 1}, []sleepException{{"q/poll.go", "Until", 0, "why"}}, []string{"sleepExceptions: q/poll.go Until has 1 waits, not 0"}},
		"another function's": {map[string]int{"p/a_test.go": 2, "p/b_test.go": 1}, []sleepException{{"q/poll.go", "Other", 1, "why"}}, []string{"sleepExceptions: q/poll.go Other has 0 waits, not 1", "q/poll.go: 1 waits, 0 were left"}},
		"no why":             {map[string]int{"p/a_test.go": 2, "p/b_test.go": 1}, []sleepException{{"q/poll.go", "Until", 1, ""}}, []string{"sleepExceptions: q/poll.go Until has no why"}},
	} {
		got := sleepProblems(found, c.left, c.exceptions)
		if len(got) != len(c.want) {
			t.Errorf("%s: %q, want %q", name, got, c.want)
			continue
		}
		for i := range got {
			if !strings.HasPrefix(got[i], c.want[i]) {
				t.Errorf("%s: %q, want %q", name, got[i], c.want[i])
			}
		}
	}
}

func TestReadSleepsLeft(t *testing.T) {
	dir := t.TempDir()
	put := func(name, text string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(filepath.Join(dir, name)), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	put("internal/auth.txt", "2 a_test.go\n1 b_test.go\n")
	put("internal/auth/tokenstore.txt", "3 a_test.go\n")
	got, err := readSleepsLeft(os.DirFS(dir))
	want := map[string]int{"internal/auth/a_test.go": 2, "internal/auth/b_test.go": 1, "internal/auth/tokenstore/a_test.go": 3}
	if err != nil || !maps.Equal(got, want) {
		t.Errorf("%v, %v", got, err)
	}
	for _, bad := range []string{"", "\n", "a_test.go\n", "0 a_test.go\n", "-1 a_test.go\n", "1 x/a_test.go\n", "1 a_test.go\n1 a_test.go\n"} {
		put("bad.txt", bad)
		if got, err := readSleepsLeft(os.DirFS(dir)); err == nil {
			t.Errorf("%q: read as %v", bad, got)
		}
	}
	if got, err := readSleepsLeft(os.DirFS(filepath.Join(dir, "none"))); err != nil || len(got) != 0 {
		t.Errorf("no folder: %v, %v", got, err)
	}
}
