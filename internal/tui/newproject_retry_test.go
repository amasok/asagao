package tui

import (
	"context"
	"errors"
	"strings"
	"testing"
)

// A project that could not be made: the name typed is back in the input, with the error
// said, so that it is not typed again (Issue #442).
func TestNewProjectNameBackAfterFailure(t *testing.T) {
	t.Parallel()
	for _, local := range []bool{false, true} {
		h := newHarness(t, 140, 40)
		h.send(projectDoneMsg{err: errors.New("locked"), typed: "新しい計画", local: local})
		p := h.m.prompt
		if p.mode != promptNewProject || p.input.Value() != "新しい計画" || !strings.Contains(h.m.status, "locked") {
			t.Fatalf("local %v: input %v %q, status %q; want the name back in the new project's input", local, p.mode, p.input.Value(), h.m.status)
		}
		wantHint := tPromptProjectHint
		if local {
			wantHint = tDeskProjectName
		}
		if p.hint != wantHint.In(h.m.lang) {
			t.Errorf("local %v: the input is %q, not the one it was typed in", local, p.hint)
		}
	}
	// other failures of a project (archiving, ...) open nothing
	h := newHarness(t, 140, 40)
	h.send(projectDoneMsg{err: errors.New("locked")})
	if h.m.prompt.mode != promptNone || !strings.Contains(h.m.status, "locked") {
		t.Errorf("without a name: input %v, status %q", h.m.prompt.mode, h.m.status)
	}
}

// When something else is open by the time it fails, the input does not take its place:
// the name is told with the error, as nothing else has it.
func TestNewProjectNameToldWhenSomethingIsOpen(t *testing.T) {
	t.Parallel()
	h := newHarness(t, 140, 40)
	open := &picker{title: "x", items: []pickerItem{{label: "y"}}}
	h.m.picker = open
	h.send(projectDoneMsg{err: errors.New("locked"), typed: "新しい計画"})
	if h.m.picker != open || h.m.prompt.mode != promptNone {
		t.Fatalf("the chooser open was replaced: picker %v, input %v", h.m.picker, h.m.prompt.mode)
	}
	if s := h.m.status; !strings.Contains(s, "新しい計画") || !strings.Contains(s, "locked") || !h.m.leftSaid {
		t.Errorf("status %q, told as left: %v", s, h.m.leftSaid)
	}
}

// Through the keys: a local project whose name the desk refuses comes back to be changed.
func TestNewLocalProjectRefusedNameComesBack(t *testing.T) {
	t.Parallel()
	st := fixtureStore(t)
	h := deskHarness(t, st, 160, 40)
	name := strings.Repeat("長", 2000) // (longer than a project's name may be)
	h.byName("new_project")
	h.key("enter")
	h.typeText(name)
	h.key("enter")
	if ps, _ := h.m.deps.App.Query().DeskProjects(context.Background()); len(ps) != 0 {
		t.Skipf("a name of %d characters was taken: no refusal to try with", len([]rune(name)))
	}
	if p := h.m.prompt; p.mode != promptNewProject || p.input.Value() != name || h.m.status == "" {
		t.Errorf("input %v with %d characters, status %q; want the name typed back", p.mode, len([]rune(p.input.Value())), h.m.status)
	}
}
