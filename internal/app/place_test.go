package app

import (
	"errors"
	"testing"

	"github.com/amasok/asagao/internal/domain/capability"
	"github.com/amasok/asagao/internal/domain/gid"
)

func TestRouteSendsEverythingButTheDeskToAsana(t *testing.T) {
	for g, want := range map[string]gid.Place{
		"desk:1": gid.PlaceDesk, "123": gid.PlaceAsana, "local:abc": gid.PlaceAsana,
		"gh:PR_1":  gid.PlaceGitHub,                    // read only: refused with ErrReadOnlyPlace (#104)
		"gh:new:1": gid.PlaceAsana, "": gid.PlaceAsana, // refused by the outbox's allow list (#107)
	} {
		if got := route(g); got != want {
			t.Errorf("route(%q) = %v, want %v", g, got, want)
		}
	}
	if !CapabilitiesOf("desk:1").Can(capability.OpRestore) || CapabilitiesOf("1").Can(capability.OpRestore) {
		t.Error("CapabilitiesOf must follow route")
	}
}

func TestWroteSaysWhetherToPush(t *testing.T) {
	r := wroteTo("desk:1", "desk:1", "")
	if r.NeedsPush || !r.LocalOnly() || r.Place != gid.PlaceDesk || r.GID() != "desk:1" || len(r.GIDs) != 1 {
		t.Errorf("desk write: %+v", r)
	}
	r = wroteTo("123")
	if !r.NeedsPush || r.LocalOnly() || r.Place != gid.PlaceAsana || r.GID() != "" {
		t.Errorf("Asana write: %+v", r)
	}
}

func TestRefuseUnsupportedTask(t *testing.T) {
	tasks := &Tasks{}
	me, other := "me", "someone"
	if err := tasks.RefuseUnsupported("desk:1", UpdateTaskInput{Assignee: &me}, RelationsInput{}, false); err != nil {
		t.Errorf("assignee me on the desk is no error: %v", err)
	}
	err := tasks.RefuseUnsupported("desk:1", UpdateTaskInput{Assignee: &other}, RelationsInput{AddTags: []string{"x"}, RemoveDependents: []string{"y"}}, true)
	var de *DeskUnsupportedError
	if !errors.As(err, &de) || !errors.Is(err, ErrDeskUnsupported) {
		t.Fatalf("want DeskUnsupportedError, got %v", err)
	}
	// (a local-only task has an assignee of its own, Issue #296: a person is refused when it is read)
	want := "task desk:1: tags, custom_fields cannot be set on a local-only task (supported: name, notes, completed, due_on, start_on, resource_subtype, assignee, dependencies, dependents); send_to_asana it first"
	if err.Error() != want {
		t.Errorf("got  %q\nwant %q", err.Error(), want)
	}
	if err := tasks.RefuseUnsupported("123", UpdateTaskInput{Assignee: &other}, RelationsInput{AddTags: []string{"x"}}, true); err != nil {
		t.Errorf("Asana has every field: %v", err)
	}
}

func TestRefuseUnsupportedProject(t *testing.T) {
	p := &Projects{}
	d := "2026-01-01"
	err := p.RefuseUnsupported("desk:p", UpdateProjectInput{DueOn: &d}, true)
	want := "project desk:p: due_on, members cannot be set on a local-only project (supported: name, notes, color, archived); send_to_asana it first"
	if err == nil || err.Error() != want {
		t.Errorf("got %v, want %q", err, want)
	}
	if err := p.RefuseUnsupported("123", UpdateProjectInput{DueOn: &d}, true); err != nil {
		t.Errorf("Asana: %v", err)
	}
}

func TestWhereIsASetOfPlaces(t *testing.T) {
	if !WhereAll.Has(gid.PlaceAsana) || !WhereAll.Has(gid.PlaceDesk) || !WhereAll.Has(gid.PlaceGitHub) || WhereAll.Has(gid.PlaceUnknown) {
		t.Error("all is Asana, the desk and GitHub")
	}
	if WhereWritable.Has(gid.PlaceGitHub) || !WhereWritable.Has(gid.PlaceAsana) || !WhereWritable.Has(gid.PlaceDesk) {
		t.Error("the writable places are Asana and the desk")
	}
	if WhereLocal.Has(gid.PlaceAsana) || !WhereLocal.Has(gid.PlaceDesk) || !WhereAsana.Has(gid.PlaceAsana) || WhereAsana.Has(gid.PlaceDesk) {
		t.Error("local / asana")
	}
	if WhereOf(gid.PlaceDesk, gid.PlaceAsana) != WhereWritable || WhereOf(gid.PlaceGitHub, gid.PlaceDesk, gid.PlaceAsana) != WhereAll ||
		!(Where{}).IsZero() || WhereAll.IsZero() {
		t.Error("the same places are the same set")
	}
	if WhereOf(gid.Place(-1), gid.Place(9)).Has(gid.Place(9)) || !WhereOf(gid.Place(-1), gid.Place(9)).IsZero() {
		t.Error("a place out of range is no member")
	}
	for w, s := range map[Where]string{WhereAsana: "asana", WhereLocal: "local", WhereAll: "all", {}: "", WhereOf(gid.PlaceUnknown): ""} {
		if w.String() != s {
			t.Errorf("%v.String() = %q, want %q", w, w.String(), s)
		}
	}
}

func TestLocalOnlyAndCanFollowTheCapabilities(t *testing.T) {
	if !LocalOnly("desk:1") || LocalOnly("123") || LocalOnly("") || LocalOnly("local:x") {
		t.Error("only what the desk takes stays on this computer")
	}
	if !Can("desk:1", capability.OpEditKeepsFile) || Can("123", capability.OpEditKeepsFile) || !Can("123", capability.OpFetch) || Can("desk:1", capability.OpFetch) {
		t.Error("Can must follow route and the table")
	}
}
