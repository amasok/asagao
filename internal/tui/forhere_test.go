package tui

import (
	"go/ast"
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/amasok/asagao/internal/asana/model"
)

// messages are what cmd brings, those of its batches one by one.
func messages(cmd tea.Cmd) []tea.Msg {
	if cmd == nil {
		return nil
	}
	switch msg := cmd().(type) {
	case nil:
		return nil
	case tea.BatchMsg:
		var out []tea.Msg
		for _, c := range msg {
			out = append(out, messages(c)...)
		}
		return out
	default:
		return []tea.Msg{msg}
	}
}

// The choices come after the user went elsewhere: no chooser opens there. Where it was
// asked, it does (Issue #386).
func TestLateChooserOpensNothing(t *testing.T) {
	t.Parallel()
	asks := map[string]func(*Model) tea.Cmd{
		"tags":         (*Model).openTagEditor,
		"followers":    (*Model).openFollowers,
		"parent":       (*Model).openParentPicker,
		"delete":       (*Model).confirmDeleteTask,
		"fields":       (*Model).editFields,
		"time":         (*Model).openTimeEntries,
		"tag manager":  (*Model).openTagManager,
		"tag filter":   (*Model).openTagPicker,
		"reset":        (*Model).startReset,
		"dependencies": func(m *Model) tea.Cmd { return m.dependencyTargets(*m.actionTask(), false, "") },
	}
	leave := map[string][]string{
		"stays":              nil,
		"another task":       {"j"},
		"the sidebar":        {"h"},
		"the space window":   {"space"},
		"a window of a verb": {"v"},
	}
	for name, ask := range asks {
		for where, keys := range leave {
			h := newHarnessWithExtras(t, 140, 40)
			late := messages(ask(h.m))
			if len(late) == 0 {
				t.Fatalf("%s reads nothing", name)
			}
			for _, k := range keys {
				if k == "space" {
					h.space()
				} else {
					h.key(k)
				}
			}
			for _, msg := range late {
				h.send(msg)
			}
			if opened := h.m.picker != nil; opened != (keys == nil) {
				t.Errorf("%s, %s: opened %v (%q)", name, where, opened, h.m.status)
			}
		}
	}
}

// Two asked one after the other: the last one opens, whichever comes first.
func TestOnlyTheLastChooserAskedOpens(t *testing.T) {
	t.Parallel()
	h := newHarnessWithExtras(t, 140, 40)
	first, last := messages(h.m.openTagEditor()), messages(h.m.openFollowers())
	h.send(first[0])
	if h.m.picker != nil {
		t.Fatal("the first one opened")
	}
	h.send(last[0])
	if p := h.m.picker; p == nil || p.kind != pickFollowers {
		t.Fatalf("the last one did not open: %+v", p)
	}
}

// The list read again under the user is not leaving: what was asked still opens, for its
// own task.
func TestChooserOpensAfterReload(t *testing.T) {
	t.Parallel()
	h := newHarnessWithExtras(t, 140, 40)
	asked := h.selected()
	late := messages(h.m.openTagEditor())
	h.dropFromList(asked)
	if h.selected() == asked {
		t.Fatal("the selection did not move")
	}
	h.send(late[0])
	if p := h.m.picker; p == nil || p.task.GID != asked {
		t.Fatalf("no chooser for %s: %+v", asked, p)
	}
}

// A chooser closed while a value of it was saved does not come back.
func TestClosedChooserStaysClosed(t *testing.T) {
	t.Parallel()
	for name, ask := range map[string]func(*Model) tea.Cmd{
		"tags": (*Model).openTagEditor, "followers": (*Model).openFollowers, "projects": (*Model).openProjects,
	} {
		h := newHarnessWithExtras(t, 140, 40)
		h.run(ask(h.m))
		if h.m.picker == nil {
			t.Fatalf("%s: no chooser", name)
		}
		_, cmd := h.m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
		saved := messages(cmd)
		h.key("esc")
		for _, msg := range saved {
			h.send(msg)
		}
		if h.m.picker != nil {
			t.Errorf("%s: the chooser came back", name)
		}
	}
}

// What was written is told, and what was fetched is kept, though the user left.
func TestLeftBehindIsNotLost(t *testing.T) {
	t.Parallel()
	h := newHarnessWithExtras(t, 140, 40)
	wrote := messages(h.m.forHere(func() tea.Msg { return writeDoneMsg{status: "written"} }))
	h.key("j")
	h.send(wrote[0])
	if h.m.status != "written" {
		t.Errorf("not told: %q", h.m.status)
	}
	read := messages(h.m.forHere(func() tea.Msg {
		return taskTemplatesMsg{project: "p1", list: []model.TaskTemplate{{GID: "tt1", Name: "x"}}, open: true}
	}))
	h.key("j")
	h.send(read[0])
	if h.m.picker != nil || len(h.m.tmpl.task["p1"].list) != 1 {
		t.Errorf("chooser %v, kept %v", h.m.picker != nil, h.m.tmpl.task["p1"])
	}
}

// readersForHere give messages that open a chooser without forHere, and why.
var readersForHere = map[string]string{
	"openDependencyTargets":     "dependencyTargets asks",
	"openDeskDependencyTargets": "dependencyTargets asks",
	"readDeskPreview":           "deskPreview and onSendEdited ask",
	"bulkTagsFor":               "bulkTags asks; else only for the chooser still open",
	"loadProjectFields":         "openProjectFields asks",
	"setProjectField":           "only for the chooser still open",
	"reopenFieldPicker":         "only for the chooser still open",
	"toggleFollower":            "only for the chooser still open",
	"toggleProject":             "only for the chooser still open",
	"loadMembers":               "openMembers asks; else only for the chooser still open",
	"toggleMember":              "only an error: opens nothing",
	"loadAssigneeFilter":        "openAssigneeFilterPicker asks",
	"fetchTaskTemplates":        "startTaskFromTemplate asks",
	"fetchProjectTemplates":     "startProjectFromTemplate asks",
	"reset":                     "asks again (startReset) when more changed meanwhile",
	"refreshBulkPicker":         "only for the chooser still open",
	"loadList":                  "only for the chooser still open (refreshBulkPicker)",
}

// Whatever reads the choices of a chooser asks with forHere.
func TestChoosersAreAskedForHere(t *testing.T) {
	t.Parallel()
	_, files := tuiFiles(t)
	fns := map[string]*ast.FuncDecl{}
	for _, f := range files {
		for _, d := range f.Decls {
			if fd, ok := d.(*ast.FuncDecl); ok && fd.Body != nil {
				fns[fd.Name.Name] = fd
			}
		}
	}
	// opens: n, or what it calls (not in a command), sets the chooser.
	var opens func(n ast.Node, seen map[string]bool) bool
	opens = func(n ast.Node, seen map[string]bool) bool {
		found := false
		ast.Inspect(n, func(n ast.Node) bool {
			switch n := n.(type) {
			case *ast.FuncLit:
				return false
			case *ast.AssignStmt:
				for i, l := range n.Lhs {
					if s, ok := l.(*ast.SelectorExpr); !ok || s.Sel.Name != "picker" {
						continue
					}
					if i < len(n.Rhs) {
						if id, ok := n.Rhs[i].(*ast.Ident); ok && id.Name == "nil" {
							continue
						}
					}
					found = true
				}
			case *ast.CallExpr:
				if name := calls(n); fns[name] != nil && !seen[name] && !strings.EqualFold(name, "update") {
					seen[name] = true
					found = found || opens(fns[name].Body, seen)
				}
			}
			return !found
		})
		return found
	}
	name := func(e ast.Expr) string {
		if id, ok := e.(*ast.Ident); ok && strings.HasSuffix(id.Name, "Msg") {
			return id.Name
		}
		return ""
	}
	openers := map[string]bool{}
	for fn, fd := range fns {
		if !strings.HasPrefix(fn, "update") {
			continue
		}
		ast.Inspect(fd.Body, func(n ast.Node) bool {
			switch n := n.(type) {
			case *ast.CaseClause:
				for _, e := range n.List {
					if msg := name(e); msg != "" && slices.ContainsFunc(n.Body, func(s ast.Stmt) bool { return opens(s, map[string]bool{}) }) {
						openers[msg] = true
					}
				}
			case *ast.TypeAssertExpr:
				if msg := name(n.Type); n.Type != nil && msg != "" && opens(fd.Body, map[string]bool{}) {
					openers[msg] = true
				}
			}
			return true
		})
	}
	if len(openers) < 30 {
		t.Fatalf("only %d messages open a chooser: %v", len(openers), openers)
	}
	used := map[string]bool{}
	for fn, fd := range fns {
		makes, asks := "", false
		ast.Inspect(fd.Body, func(n ast.Node) bool {
			switch n := n.(type) {
			case *ast.CompositeLit:
				if msg := name(n.Type); n.Type != nil && openers[msg] {
					makes = msg
				}
			case *ast.CallExpr:
				asks = asks || calls(n) == "forHere"
			}
			return true
		})
		if makes == "" || asks {
			continue
		}
		used[fn] = true
		if readersForHere[fn] == "" {
			t.Errorf("%s reads %s, which opens a chooser, without forHere (forhere.go): it would open wherever the user is by then", fn, makes)
		}
	}
	for fn := range readersForHere {
		if !used[fn] {
			t.Errorf("%s needs no reason any more: remove it from readersForHere", fn)
		}
	}
}
