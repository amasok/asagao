package tui

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/amasok/asagao/internal/app"
	"github.com/amasok/asagao/internal/asana/model"
	"github.com/amasok/asagao/internal/readmodel"
)

// A project that was surely not made: the name typed is back in the input, under why it
// was not made, so that it is not typed again (Issue #442).
func TestNewProjectNameBackAfterFailure(t *testing.T) {
	t.Parallel()
	for _, local := range []bool{false, true} {
		h := newHarness(t, 140, 40)
		h.send(projectDoneMsg{err: errors.New("locked"), typed: "新しい計画", local: local, notMade: true})
		p := h.m.prompt
		if p.mode != promptNewProject || p.input.Value() != "新しい計画" {
			t.Fatalf("local %v: input %v %q; want the name back in the new project's input", local, p.mode, p.input.Value())
		}
		if screen := h.m.View().Content; !strings.Contains(screen, "locked") || !strings.Contains(screen, "新しい計画") {
			t.Errorf("local %v: the screen does not say why, with the name:\n%s", local, screen)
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

// One that may have been made (Asana did not answer, ...) opens no input: enter there
// would ask for a second one. The name is told with the error, as nothing else has it;
// and so it is when something else is open by the time it fails.
func TestNewProjectNameOnlyToldWhenItMayBeMade(t *testing.T) {
	t.Parallel()
	said := func(h *harness) {
		t.Helper()
		if h.m.prompt.mode != promptNone {
			t.Fatalf("the input opened: %v %q", h.m.prompt.mode, h.m.prompt.input.Value())
		}
		if s := h.m.status; !strings.Contains(s, "新しい計画") || !strings.Contains(s, "locked") || !h.m.leftSaid {
			t.Errorf("status %q, told as left: %v", s, h.m.leftSaid)
		}
	}
	h := newHarness(t, 140, 40)
	h.send(projectDoneMsg{err: errors.New("locked"), typed: "新しい計画"})
	said(h)

	h = newHarness(t, 140, 40)
	open := &picker{title: "x", items: []pickerItem{{label: "y"}}}
	h.m.picker = open
	h.send(projectDoneMsg{err: errors.New("locked"), typed: "新しい計画", notMade: true})
	if h.m.picker != open {
		t.Fatalf("the chooser open was replaced: %v", h.m.picker)
	}
	said(h)
}

// What tells that a project was surely not made: Asana's own refusal as it came, and what
// was never asked for. Not an error that only wraps a refusal (it may be of another
// request), nor a 5xx.
func TestProjectNotMade(t *testing.T) {
	t.Parallel()
	refused, down := &model.Error{Status: 403}, &model.Error{Status: 503}
	for name, c := range map[string]struct {
		typed string
		err   error
		want  bool
	}{
		"refused":           {"計画", refused, true},
		"refused, placed":   {"計画", &readmodel.PlaceError{Err: refused}, true},
		"down, placed":      {"計画", &readmodel.PlaceError{Err: down}, false},
		"name too long":     {strings.Repeat("長", 5000), errors.New("too long"), true},
		"server error":      {"計画", down, false},
		"wraps a refusal":   {"計画", errors.Join(errors.New("not known whether it was made"), refused), false},
		"connection lost":   {"計画", errors.New("EOF"), false},
		"no error":          {"計画", nil, false},
		"typed nil pointer": {"計画", (*model.Error)(nil), false},
	} {
		if got := app.ProjectNotMade(c.typed, c.err); got != c.want {
			t.Errorf("%s: ProjectNotMade = %v, want %v", name, got, c.want)
		}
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
		t.Fatalf("a name of %d characters was taken: no refusal to try with", len([]rune(name)))
	}
	if p := h.m.prompt; p.mode != promptNewProject || p.input.Value() != name || p.notice == "" {
		t.Errorf("input %v with %d characters, notice %q; want the name typed back, under why", p.mode, len([]rune(p.input.Value())), p.notice)
	}
}
