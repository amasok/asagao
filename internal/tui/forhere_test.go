package tui

import (
	"go/ast"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/amasok/asagao/internal/asana/model"
	"github.com/amasok/asagao/internal/readmodel"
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
	if !h.titled(tExtraFollowersTitle) {
		t.Fatalf("the last one did not open: %+v", h.m.picker)
	}
}

// Two choosers whose items say what they do are two places, though neither has a kind: what
// was asked on the first does not open over the second.
func TestChooserWithoutKindIsAPlace(t *testing.T) {
	t.Parallel()
	for name, leave := range map[string]func(m *Model){
		"stays":           func(*Model) {},
		"another chooser": func(m *Model) { m.openTagActions(readmodel.TagCount{GID: "g2", Name: "手続き系"}) },
	} {
		h := newHarnessWithExtras(t, 140, 40)
		h.m.openTagActions(readmodel.TagCount{GID: "g1", Name: "買い物"})
		late := messages(h.m.openTagEditor())
		h.m.settleHere()
		leave(h.m)
		for _, msg := range late {
			h.send(msg)
		}
		if opened := h.titled(tTagsTitle); opened != (name == "stays") {
			t.Errorf("%s: opened %v", name, opened)
		}
	}
}

// The time entries read from Asana make their chooser again in its place: it is the same
// one to the user, with its cursor and the words typed, and what was asked on it still
// opens. Those of another task neither take its place nor count as it.
func TestChooserMadeAgainIsTheSamePlace(t *testing.T) {
	t.Parallel()
	entries := readmodel.TimeEntries{Entries: []readmodel.TimeEntryView{{GID: "te1", EnteredOn: "2026-11-10", Duration: "30m"}}, Total: "30m"}
	for _, of := range []string{"t1", "t2"} {
		h := newHarnessWithExtras(t, 140, 40)
		h.run(h.m.loadTimeEntries(h.detailOf("t1").TaskSummary, false))
		h.key("/", "3", "enter")
		first := h.m.picker
		if first == nil || first.search.query != "3" {
			t.Fatalf("no time entries: %+v (%s)", first, h.m.status)
		}
		late := messages(h.m.openTagEditor())
		h.m.settleHere()
		h.send(timeEntriesMsg{task: h.detailOf(of).TaskSummary, entries: entries, fetched: true})
		if again := h.m.picker != first; again != (of == "t1") {
			t.Fatalf("the entries of %s: made again %v", of, again)
		}
		if of == "t1" && (h.m.picker.search.query != "3" || h.m.picker.cursor != 1 || len(h.m.picker.items) != 2) {
			t.Errorf("not as it was: %+v", h.m.picker)
		}
		for _, msg := range late {
			h.send(msg)
		}
		if !h.titled(tTagsTitle) {
			t.Errorf("the entries of %s: what was asked on the chooser did not open", of)
		}
	}
	// another task's entries are another place
	h := newHarnessWithExtras(t, 140, 40)
	h.m.showTimeEntries(h.detailOf("t1").TaskSummary, entries)
	late := messages(h.m.openTagEditor())
	h.m.settleHere()
	h.m.showTimeEntries(h.detailOf("t2").TaskSummary, entries)
	other := h.m.picker
	for _, msg := range late {
		h.send(msg)
	}
	if h.m.picker != other {
		t.Error("what was asked on the entries of one task opened over another's")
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
	if !h.m.picker.sameChooser(tagsOf(readmodel.TaskSummary{GID: asked})) {
		t.Fatalf("no chooser for %s: %+v", asked, h.m.picker)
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

// A chooser read again after a value of it was saved does not take the place of another of
// its sort, opened meanwhile.
func TestSavedChooserLeavesAnotherOpen(t *testing.T) {
	t.Parallel()
	h := newHarnessWithExtras(t, 140, 40)
	one, two := readmodel.TaskSummary{GID: "t1", Name: "x"}, readmodel.TaskSummary{GID: "t2", Name: "y"}
	field := func(gid string) readmodel.CustomFieldView {
		return readmodel.CustomFieldView{GID: gid, Name: gid, Type: readmodel.CFMultiEnum, Options: []readmodel.EnumOptionView{{GID: "a", Name: "A"}}}
	}
	attached := []readmodel.ProjectFieldView{{GID: "f1", Name: "優先度"}}
	for _, c := range []struct {
		name  string
		open  func()
		saved tea.Msg
		again bool
	}{
		{"the same field", func() { h.m.showFieldPicker(one, field("f1")) }, fieldPickerMsg{task: one, field: field("f1")}, true},
		{"another field", func() { h.m.showFieldPicker(one, field("f2")) }, fieldPickerMsg{task: one, field: field("f1")}, false},
		{"the field of another task", func() { h.m.showFieldPicker(two, field("f1")) }, fieldPickerMsg{task: one, field: field("f1")}, false},
		{"the same project", func() { h.m.showProjectFields(projectFieldsMsg{project: "p1", fields: attached}) },
			projectFieldSetMsg{reload: projectFieldsMsg{project: "p1", fields: attached}}, true},
		{"another project", func() { h.m.showProjectFields(projectFieldsMsg{project: "p2", fields: attached}) },
			projectFieldSetMsg{reload: projectFieldsMsg{project: "p1", fields: attached}}, false},
	} {
		c.open()
		open := h.m.picker
		h.send(c.saved)
		if again := h.m.picker != open; again != c.again {
			t.Errorf("%s: made again %v", c.name, again)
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

// 直してから送る writes the comment, then asks: a user who left is told that it was written.
func TestCommentWrittenBeforeAskingIsTold(t *testing.T) {
	t.Parallel()
	for _, left := range []bool{false, true} {
		h := deskHarness(t, fixtureStore(t), 160, 40)
		h.selectTaskNamed("ソファを買う")
		path := filepath.Join(t.TempDir(), "c.md")
		if err := os.WriteFile(path, []byte("大事な文\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		late := messages(h.m.applyAnchorEdit(anchorEditDoneMsg{gid: "t1", send: true, path: path}))
		if left {
			h.key("h")
		}
		for _, msg := range late {
			h.send(msg)
		}
		if asked := h.m.picker != nil; asked == left {
			t.Errorf("left %v: asked %v", left, asked)
		}
		if left && !strings.HasPrefix(h.m.status, "ローカルに書きました") {
			t.Errorf("not told: %q", h.m.status)
		}
		if n := len(h.threadCommentsOf("t1")); n != 1 {
			t.Errorf("left %v: %d comments", left, n)
		}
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
	"loadTimeEntries":           "the cached ones are asked for; those fetched only for the chooser still open",
}

// Whatever reads the choices of a chooser asks with forHere.
func TestChoosersAreAskedForHere(t *testing.T) {
	t.Parallel()
	set, files := tuiFiles(t)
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
	walkFuncs(files, func(fn string, in []ast.Node, n ast.Node) {
		lit, ok := n.(*ast.CompositeLit)
		if !ok || lit.Type == nil || !openers[name(lit.Type)] ||
			slices.ContainsFunc(in, func(n ast.Node) bool { return calls(n) == "forHere" }) {
			return
		}
		used[fn] = true
		if readersForHere[fn] == "" {
			t.Errorf("%s: %s reads %s, which opens a chooser, without forHere (forhere.go): it would open wherever the user is by then", set.Position(n.Pos()), fn, name(lit.Type))
		}
	})
	for fn := range readersForHere {
		if !used[fn] {
			t.Errorf("%s needs no reason any more: remove it from readersForHere", fn)
		}
	}
}
