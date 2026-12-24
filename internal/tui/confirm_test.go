package tui

import (
	"context"
	"go/ast"
	"go/token"
	"maps"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/amasok/asagao/internal/asana"
	"github.com/amasok/asagao/internal/i18n"
)

// A question is made by newConfirm alone: written by hand, it may lack the mark that keeps
// a key pressed too early from answering it (Issue #386).
func TestConfirmsAreMadeByNewConfirm(t *testing.T) {
	t.Parallel()
	// Where やめる may be said: newConfirm, and the footers (there it is what a key does).
	cancels := map[string]bool{"newConfirm": true, "pickerFooter": true, "approvalFooter": true, "bulkAskFooter": true, "unsentFooter": true, "waitAskFooter": true}
	// What may set the mark, or say something above the choices, by hand.
	byHand := map[string]string{
		"newConfirm":         "makes them",
		"openCommentActions": "a comment that may only be deleted: why it is not rewritten is read first",
		"showBulkDelete":     "says the body of its newConfirm again when the marks change",
		"askNamed":           "puts the first line of a newConfirm's body in its title",
		"deleteKey":          "adds the name to the question of confirmDeleteItem",
	}
	set, files := tuiFiles(t)
	unused := maps.Clone(byHand)
	made := 0
	walkFuncs(files, func(_ string, _ []ast.Node, n ast.Node) {
		if calls(n) == "newConfirm" {
			made++
		}
	})
	if made < 20 {
		t.Fatalf("only %d questions found: does newConfirm have another name?", made)
	}
	at := func(n ast.Node) token.Position { return set.Position(n.Pos()) }
	hand := func(fn string, n ast.Node, field string) {
		if byHand[fn] == "" {
			t.Errorf("%s: %s sets a chooser's %s by hand: ask with newConfirm", at(n), fn, field)
		}
		delete(unused, fn)
	}
	asked := []string{"confirm", "body", "rows", "warn"}
	walkFuncs(files, func(fn string, _ []ast.Node, n ast.Node) {
		switch n := n.(type) {
		case *ast.Ident:
			if n.Name != "tPickCancel" {
				return
			}
			if !cancels[fn] {
				t.Errorf("%s: %s offers やめる by hand: ask with newConfirm", at(n), fn)
			}
		case *ast.CompositeLit:
			if !isNamed(n.Type, "picker") {
				return
			}
			for _, e := range n.Elts {
				kv, ok := e.(*ast.KeyValueExpr)
				if !ok {
					continue
				}
				key := kv.Key.(*ast.Ident).Name
				if slices.Contains(asked, key) {
					hand(fn, kv, key)
				}
			}
		case *ast.AssignStmt:
			for _, l := range n.Lhs {
				s, ok := l.(*ast.SelectorExpr)
				if !ok || s.Sel.Name != "confirm" && s.Sel.Name != "body" || !ofPicker(s.X) {
					continue
				}
				hand(fn, l, s.Sel.Name)
			}
		}
	})
	for fn := range unused {
		t.Errorf("%s sets nothing by hand any more: remove it from the list", fn)
	}
}

// What deletes, or takes off for good, is called from the answer of a newConfirm only: an
// item that did it at once would be one enter away (Issue #386).
func TestDeletesAreAskedFirst(t *testing.T) {
	t.Parallel()
	doing := []string{"deleteTask", "runBulkDelete", "deleteSection", "deleteTag", "deleteBrief", "deleteView", "deleteTime",
		"deleteComment", "deleteAttachment", "clearDetached", "archive", "reset",
		"deskDelete", "deskRestore", "deskUndo", "deskGitHubSend", "unlink", "deleteAnchorItem", "deleteAnchored", "sendComment"}
	unused := map[string]bool{}
	for _, d := range doing {
		unused[d] = true
	}
	set, files := tuiFiles(t)
	walkFuncs(files, func(fn string, in []ast.Node, n ast.Node) {
		c, ok := n.(*ast.CallExpr)
		if !ok {
			return
		}
		name := calls(n)
		removes := name == "setProjectField" && !isNamed(c.Args[len(c.Args)-1], "true")
		if s, method := c.Fun.(*ast.SelectorExpr); !removes && (!method || !isNamed(s.X, "m") || !slices.Contains(doing, name)) {
			return
		}
		delete(unused, name)
		if !slices.ContainsFunc(in, func(up ast.Node) bool { return calls(up) == "newConfirm" }) {
			t.Errorf("%s: %s calls %s without asking: do it in an answer of newConfirm", set.Position(n.Pos()), fn, name)
		}
	})
	for name := range unused {
		t.Errorf("nothing calls %s any more: remove it from the list", name)
	}
}

// What sends local-only data, or copies or moves an Asana task to the desk, is called only
// where a question is made of the items that do it, and no other chooser is: those items
// are put together before newConfirm is given them.
func TestSendsAreAskedFirst(t *testing.T) {
	t.Parallel()
	doing := map[string]bool{"deskSend": true, "deskSendProject": true, "deskCopy": true}
	set, files := tuiFiles(t)
	asks, byHand, called := map[string]bool{}, map[string]bool{}, map[string]map[string]token.Position{}
	walkFuncs(files, func(fn string, _ []ast.Node, n ast.Node) {
		if l, ok := n.(*ast.CompositeLit); ok && isNamed(l.Type, "picker") {
			byHand[fn] = true
		}
		name := calls(n)
		if name == "newConfirm" {
			asks[fn] = true
		}
		if doing[name] {
			if called[name] == nil {
				called[name] = map[string]token.Position{}
			}
			called[name][fn] = set.Position(n.Pos())
		}
	})
	for name := range doing {
		if len(called[name]) == 0 {
			t.Errorf("nothing calls %s any more: remove it from the list", name)
		}
		for fn, at := range called[name] {
			if !asks[fn] || byHand[fn] {
				t.Errorf("%s: %s calls %s without asking: do it in an answer of newConfirm", at, fn, name)
			}
		}
	}
}

// isNamed reports whether t is the type name.
func isNamed(t ast.Expr, name string) bool {
	id, ok := t.(*ast.Ident)
	return ok && id.Name == name
}

// ofPicker reports whether x is a chooser as the code names them: p, pk, q, m.picker.
func ofPicker(x ast.Expr) bool {
	switch x := x.(type) {
	case *ast.Ident:
		return slices.Contains([]string{"p", "pk", "q"}, x.Name)
	case *ast.SelectorExpr:
		return x.Sel.Name == "picker"
	}
	return false
}

// A section named やめる (or Cancel) does not make the chooser of a section a question:
// enter chooses at once, and the footer offers to search (Issue #383).
func TestItemNamedCancelIsNoConfirmation(t *testing.T) {
	t.Parallel()
	for _, l := range []i18n.Lang{i18n.Ja, i18n.En} {
		st := fixtureStore(t)
		if err := st.ReplaceSections(context.Background(), "p1", []asana.Section{{GID: "s1", Name: "家具"}, {GID: "s2", Name: tPickCancel.In(l)}}); err != nil {
			t.Fatal(err)
		}
		h := projectHarness(t, st, nil)
		h.m.lang = l
		h.m.openSectionPicker()
		p := h.m.picker
		if !h.titled(tMoveSectionTitle) || !slices.ContainsFunc(p.items, func(it pickerItem) bool { return it.label == tPickCancel.In(l) }) {
			t.Fatalf("%v: no chooser with the section: %+v", l, p)
		}
		h.m.confirmAt = h.m.deps.Now()
		if h.m.confirming() != nil || h.m.tooSoon("enter") {
			t.Errorf("%v: the chooser of a section is a question", l)
		}
		if f := h.m.pickerFooter(); !slices.ContainsFunc(f, func(k [2]string) bool { return k[0] == "/" }) {
			t.Errorf("%v: its footer is a question's: %q", l, f)
		}
	}
}

// Every question drops the keys that answer it for a moment after it opened, and then
// takes them; its first answer does nothing.
func TestConfirmsDropEarlyKeys(t *testing.T) {
	t.Parallel()
	for _, c := range confirmsAsked() {
		h := newHarness(t, 140, 40)
		now := testNow
		h.m.deps.Now = func() time.Time { return now }
		before := h.m.confirming()
		c.open(h.m)
		h.m.noteConfirm(before)
		p := h.m.picker
		for _, key := range confirmKeys {
			if !h.m.tooSoon(key) {
				t.Errorf("%s: %s answers it at once", c.name, key)
			}
		}
		now = now.Add(confirmSettle)
		if h.m.tooSoon("enter") {
			t.Errorf("%s: enter is dropped for good", c.name)
		}
		if strings.HasPrefix(c.name, "what to do") { // (leads to the question)
			continue
		}
		if no := p.items[0]; p.cursor != 0 || no.label != tPickCancel.In(h.m.lang) || no.value != "" || no.hint != "" || len(p.items) < 2 {
			t.Errorf("%s: the cursor is not on やめる: %d of %+v", c.name, p.cursor, p.items)
		}
	}
}
