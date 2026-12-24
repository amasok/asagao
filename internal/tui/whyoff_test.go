package tui

import (
	"context"
	"go/ast"
	"slices"
	"testing"
	"time"

	"github.com/amasok/asagao/internal/app"
	"github.com/amasok/asagao/internal/domain/desk"
	"github.com/amasok/asagao/internal/store"
)

// offered reports whether a key runs action id now.
func (h *harness) offered(id string) bool {
	return slices.ContainsFunc(h.m.available(), func(a action) bool { return a.id == id })
}

// What a key and a row of a window are told apart in (offer.row), and no more.
func TestKeysAndRowsDifferOnlyHere(t *testing.T) {
	t.Parallel()
	check := func(t *testing.T, h *harness, id string, key bool, row string) {
		t.Helper()
		if got := h.offered(id); got != key {
			t.Errorf("%s: a key runs it %v, want %v", id, got, key)
		}
		if got := h.m.gate(id); got != row {
			t.Errorf("%s: a row says %q, want %q", id, got, row)
		}
	}
	t.Run("one task", func(t *testing.T) {
		h := newHarness(t, 140, 40)
		check(t, h, "comment", true, "")
		check(t, h, "complete", true, "")
		check(t, h, "no_such_action", false, tMoreOff.In(h.m.lang))
	})
	t.Run("marked", func(t *testing.T) { // a key takes the one under the cursor
		h := newHarness(t, 140, 40)
		h.key("V")
		check(t, h, "comment", true, tOneByOne.In(h.m.lang))
		check(t, h, "complete", true, "")
	})
	t.Run("on a heading", func(t *testing.T) { // (what the heading takes: noTask)
		h := emptyProject(t, false)
		if !h.m.onHeading() {
			t.Fatal("not on a heading")
		}
		check(t, h, "complete", true, tMoreOff.In(h.m.lang))
	})
	t.Run("in the sidebar", func(t *testing.T) { // a row is about the task, a key about the pane
		h := newHarness(t, 140, 40)
		h.key("h")
		id := ""
		for _, a := range h.m.actions() {
			if a.ctx&ctxSidebar == 0 && h.m.gate(a.id) == "" {
				id = a.id
				break
			}
		}
		if id == "" {
			t.Fatal("no action of the list alone")
		}
		check(t, h, id, false, "")
	})
	t.Run("the inbox", func(t *testing.T) {
		h, _ := inboxHarness(t, store.InboxState{Status: store.InboxOK})
		h.key("h", "j", "l")
		if !h.m.inboxListed() {
			t.Fatal("not the inbox")
		}
		if why := h.m.gate("add_task"); h.offered("add_task") || why != "" {
			t.Errorf("add_task: a key %v, a row %q", h.offered("add_task"), why)
		}
	})
	t.Run("being sent", func(t *testing.T) { // a key says so when it runs
		st, ctx := fixtureStore(t), context.Background()
		ai := newDeskWriter(t, st, "mcp:claude-code", testNow.Add(-5*time.Minute))
		g := ai.task(desk.NewTask{Name: "計測", ProjectGID: "p1", SectionGID: "s1"})
		if _, err := ai.d.Send(ctx, app.DeskSendInput{GID: g}, nil); err != nil {
			t.Fatal(err)
		}
		h := deskHarness(t, st, 160, 40)
		h.openScopeOf("p1")
		h.m.selectInList(g)
		tk := h.m.actionTask()
		if tk == nil || tk.SendingTo == "" {
			t.Fatalf("not being sent: %+v", tk)
		}
		check(t, h, "complete", true, deskSendingRefusal(h.m.lang, tk))
	})
}

// Why an action is off is decided in whyOff alone: a condition of its own elsewhere would
// make the keys and the windows disagree (Issue #386).
func TestWhyOffIsTheOnlyPlace(t *testing.T) {
	t.Parallel()
	set, files := tuiFiles(t)
	who := map[string][]string{ // (the …HiddenKey functions say why a key does nothing)
		"deskHides":      {"whyOff", "deskHiddenKey"},
		"githubHides":    {"whyOff", "githubHiddenKey"},
		"linkHides":      {"whyOff", "linkHiddenKey"},
		"inboxHides":     {"whyOff", "inboxHiddenKey"},
		"deskSendingWhy": {"whyOff", "deskSendingRefuses"},
		"noTask":         {"whyOff"},
		"ready":          {"whyOff", "movedKey"}, // (which of two old keys to tell of)
		"whyOff":         {"available", "gate"},
	}
	seen := map[string]bool{}
	walkFuncs(files, func(fn string, _ []ast.Node, n ast.Node) {
		name := calls(n)
		allowed, ok := who[name]
		if !ok {
			return
		}
		seen[name+" "+fn] = true
		if !slices.Contains(allowed, fn) {
			t.Errorf("%s: %s asks %s: ask available or gate (whyoff.go)", set.Position(n.Pos()), fn, name)
		}
	})
	for name, fns := range who {
		for _, fn := range fns {
			if !seen[name+" "+fn] {
				t.Errorf("%s does not ask %s any more", fn, name)
			}
		}
	}
}
