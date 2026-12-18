package app_test

import (
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/amasok/asagao/internal/app"
	"github.com/amasok/asagao/internal/asana/model"
	"github.com/amasok/asagao/internal/domain/capability"
	"github.com/amasok/asagao/internal/domain/desk"
	"github.com/amasok/asagao/internal/domain/gid"
	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/readmodel"
)

// Attack tests for Issue #108 (places) and #109 (app.Online).

func TestWhereBoundaries(t *testing.T) {
	for _, tc := range []struct {
		in   string
		def  app.Where
		want app.Where
		ok   bool
	}{
		{"", app.WhereAsana, app.WhereAsana, true},
		{"", app.WhereAll, app.WhereAll, true},
		{"", app.Where{}, app.Where{}, true},
		{"   ", app.WhereLocal, app.WhereLocal, true},
		{"\t\n", app.WhereAll, app.WhereAll, true},
		{" ASANA ", app.WhereAll, app.WhereAsana, true},
		{"Local", app.WhereAll, app.WhereLocal, true},
		{"aLL\n", app.WhereAsana, app.WhereAll, true},
		{"both", app.WhereAsana, app.Where{}, false},
		{"asana,local", app.WhereAsana, app.Where{}, false},
		{"desk", app.WhereAsana, app.Where{}, false},
		{"as ana", app.WhereAsana, app.Where{}, false},
		{"all all", app.WhereAsana, app.Where{}, false},
		{"ａｌｌ", app.WhereAsana, app.Where{}, false},
	} {
		got, err := app.ParseWhere(tc.in, tc.def)
		if (err == nil) != tc.ok || got != tc.want {
			t.Errorf("ParseWhere(%q, %q) = %q, %v; want %q ok=%v", tc.in, tc.def, got, err, tc.want, tc.ok)
		}
		if err != nil {
			// the word of the error names every place (github too, Issue #105)
			var fe *app.FieldError
			if !errors.As(err, &fe) || fe.Field != "where" || !strings.Contains(err.Error(), "asana, local, github, all のどれかです: "+`"`+tc.in+`"`) {
				t.Errorf("ParseWhere(%q) error = %v", tc.in, err)
			}
		}
	}
	// the names round-trip, and a set with no name prints as the zero value does
	for _, n := range []string{"asana", "local", "all"} {
		w, err := app.ParseWhere(n, app.Where{})
		if err != nil || w.String() != n {
			t.Errorf("%s round-trips to %q (%v)", n, w.String(), err)
		}
	}
	for _, w := range []app.Where{{}, app.WhereOf(gid.PlaceUnknown), app.WhereOf(gid.PlaceUnknown, gid.PlaceDesk)} {
		if w.String() != "" {
			t.Errorf("%v has the name %q", w, w.String())
		}
	}
	if app.ListWhere != app.WhereAsana || app.SearchWhere != app.WhereAll {
		t.Errorf("the defaults moved: list %q, search %q", app.ListWhere, app.SearchWhere)
	}
}

func TestWhereSetOperations(t *testing.T) {
	if !app.WhereOf().IsZero() || !(app.Where{}).IsZero() {
		t.Error("no place is the zero value")
	}
	if app.WhereOf(gid.PlaceAsana, gid.PlaceDesk) != app.WhereWritable || app.WhereOf(gid.PlaceDesk, gid.PlaceAsana, gid.PlaceDesk) != app.WhereWritable ||
		app.WhereOf(gid.PlaceGitHub, gid.PlaceDesk, gid.PlaceAsana) != app.WhereAll {
		t.Error("the order and repeats of the places do not matter")
	}
	// a place that is not one (negative, or past the set's room) joins nothing and is never had
	for _, bad := range []gid.Place{-1, 8, 64, 1000, -1000} {
		if w := app.WhereOf(bad); !w.IsZero() {
			t.Errorf("WhereOf(%d) = %+v, want none", bad, w)
		}
		if app.WhereAll.Has(bad) {
			t.Errorf("WhereAll.Has(%d)", bad)
		}
		if w := app.WhereOf(gid.PlaceDesk, bad); w != app.WhereLocal {
			t.Errorf("WhereOf(desk, %d) = %+v, want local", bad, w)
		}
	}
	if !app.WhereAll.Has(gid.PlaceAsana) || !app.WhereAll.Has(gid.PlaceDesk) || app.WhereAll.Has(gid.PlaceUnknown) {
		t.Error("WhereAll has Asana and the desk only")
	}
	if app.WhereAsana.Has(gid.PlaceDesk) || app.WhereLocal.Has(gid.PlaceAsana) {
		t.Error("asana and local are apart")
	}
	if app.WhereOf(gid.PlaceUnknown).IsZero() {
		t.Error("a set of the unknown place is not the default")
	}
}

func TestListTasksWhereBoundaries(t *testing.T) {
	e := newDeskEnv(t)
	p := e.project("手元")
	l1 := e.task(desk.NewTask{ProjectGID: p, Name: "担当なし 1"})
	q := e.uc.Query()
	gids := func(w app.Where, f readmodel.TaskFilter) string {
		t.Helper()
		ts, err := q.ListTasksWhere(e.ctx, app.TaskList{Filter: f, Where: w})
		e.must(err)
		var out []string
		for _, x := range ts {
			out = append(out, x.GID)
		}
		return strings.Join(out, ",")
	}
	any := readmodel.TaskFilter{AssigneeGIDs: []string{"me"}}
	// the zero value is the list's default: Asana's tasks only
	if got := gids(app.Where{}, any); got != "a1,a2,a3" {
		t.Errorf("zero where = %q, want Asana's", got)
	}
	// a set with a place nobody knows reads nothing, and does not fall back to the default
	if got := gids(app.WhereOf(gid.PlaceUnknown), readmodel.TaskFilter{Query: "担当"}); got != "" {
		t.Errorf("unknown place = %q, want nothing", got)
	}
	// ... but a local-only filter still reads the desk
	if got := gids(app.WhereOf(gid.PlaceUnknown), readmodel.TaskFilter{ProjectGID: p}); got != l1 {
		t.Errorf("unknown place with a local project = %q, want the desk's", got)
	}
	// each of the project, the section and the parent forces the desk, over every where
	sec, err := gidOf(e.sections().Create(e.ctx, p, "段", app.SectionPlace{}))
	e.must(err)
	for _, w := range []app.Where{app.WhereAsana, app.WhereAll, app.WhereLocal, {}} {
		for name, f := range map[string]readmodel.TaskFilter{
			"project": {ProjectGID: p}, "section": {SectionGID: sec}, "parent": {ParentGID: l1},
		} {
			// compare whole gids: a random desk gid may contain "a1" or "t1"
			got := gids(w, f)
			for _, g := range strings.Split(got, ",") {
				if g != "" && !strings.HasPrefix(g, "desk:") {
					t.Errorf("%s filter, where %q: %q reads Asana", name, w, got)
				}
			}
		}
	}
	// no desk port: nothing of the desk, no panic, whatever the where
	bare := app.Query{QueryStore: q.QueryStore}
	for _, w := range []app.Where{app.WhereAll, app.WhereLocal, {}} {
		ts, err := bare.ListTasksWhere(e.ctx, app.TaskList{Filter: any, Where: w})
		if err != nil {
			t.Fatal(err)
		}
		for _, x := range ts {
			if x.Place.IsDesk() {
				t.Errorf("a query with no desk returned %s", x.GID)
			}
		}
	}
	if ts, _ := bare.ListTasksWhere(e.ctx, app.TaskList{Filter: any, Where: app.WhereLocal}); len(ts) != 0 {
		t.Errorf("local with no desk = %d tasks", len(ts))
	}
}

func TestResolveProjectWhereBoundaries(t *testing.T) {
	e := newDeskEnv(t)
	p := e.project("手元")
	q := e.uc.Query()
	// a desk: gid is taken as it is, whatever the where (even one that names nothing)
	for _, w := range []app.Where{{}, app.WhereAsana, app.WhereLocal, app.WhereAll, app.WhereOf(gid.PlaceUnknown)} {
		if g, err := q.ResolveProjectWhere(e.ctx, p, w); err != nil || g != p {
			t.Errorf("where %+v: %q, %v", w, g, err)
		}
		// a gid that is not in the desk is still taken as it is
		if g, err := q.ResolveProjectWhere(e.ctx, "desk:ffffffffffffffff", w); err != nil || g != "desk:ffffffffffffffff" {
			t.Errorf("an unknown desk gid, where %+v: %q, %v", w, g, err)
		}
	}
	// by name: the zero where and a set of the unknown place look in Asana only
	for _, w := range []app.Where{{}, app.WhereAsana, app.WhereOf(gid.PlaceUnknown)} {
		if _, err := q.ResolveProjectWhere(e.ctx, "手元", w); !errors.Is(err, readmodel.ErrNotFound) {
			t.Errorf("a local name, where %+v: %v", w, err)
		}
		if g, err := q.ResolveProjectWhere(e.ctx, "新居", w); err != nil || g != "p1" {
			t.Errorf("an Asana name, where %+v: %q, %v", w, g, err)
		}
	}
	// local looks in the desk only; all, in Asana first
	if _, err := q.ResolveProjectWhere(e.ctx, "新居", app.WhereLocal); err == nil {
		t.Error("an Asana name resolved among the local-only projects")
	}
	if g, err := q.ResolveProjectWhere(e.ctx, "手元", app.WhereAll); err != nil || g != p {
		t.Errorf("all, a local name: %q, %v", g, err)
	}
	if g, err := q.ResolveProjectWhere(e.ctx, "p1", app.WhereAll); err != nil || g != "p1" {
		t.Errorf("all, an Asana gid: %q, %v", g, err)
	}
	// no desk port
	bare := app.Query{QueryStore: q.QueryStore}
	if _, err := bare.ResolveProjectWhere(e.ctx, "手元", app.WhereLocal); err == nil {
		t.Errorf("local with no desk: %v", err)
	}
	if _, err := bare.ResolveProjectWhere(e.ctx, "手元", app.WhereAll); !errors.Is(err, readmodel.ErrNotFound) {
		t.Errorf("all with no desk, a local name: %v", err)
	}
}

// What a local-only task or project does not have, said as before: the names the MCP tools
// use, in the order the fields are listed, all at once, with the desk's own list of what it
// has. An Asana task has them all.
func TestRefuseUnsupportedWords(t *testing.T) {
	e := newDeskEnv(t)
	dg := "desk:0123456789abcdef"
	str := func(s string) *string { return &s }
	yes := true
	all := app.UpdateTaskInput{Assignee: str("u2"), Subtype: str("milestone"), Approval: str("approved"), CustomType: str("x"), CustomTypeStatus: str("x"), Liked: &yes}
	rel := app.RelationsInput{
		AddTags: []string{"a"}, AddFollowers: []string{"u"}, AddProjects: []string{"p"}, AddDependencies: []string{"t"}, AddDependents: []string{"t"},
	}
	err := e.tasks().RefuseUnsupported(dg, all, rel, true)
	want := "task " + dg + ": tags, followers, liked, projects, custom_type, custom_type_status, approval_status, dependencies, dependents, custom_fields" +
		" cannot be set on a local-only task (supported: name, notes, completed, due_on, start_on, resource_subtype, assignee); send_to_asana it first"
	if err == nil || err.Error() != want || !errors.Is(err, app.ErrDeskUnsupported) {
		t.Errorf("task:\n got %v\nwant %s", err, want)
	}
	// each removal counts as its field; "me" and "" assignees are not counted
	if err := e.tasks().RefuseUnsupported(dg, app.UpdateTaskInput{Assignee: str("me")}, app.RelationsInput{}, false); err != nil {
		t.Errorf("assignee me: %v", err)
	}
	if err := e.tasks().RefuseUnsupported(dg, app.UpdateTaskInput{Assignee: str("")}, app.RelationsInput{}, false); err != nil {
		t.Errorf("assignee empty: %v", err)
	}
	// a local-only task's assignee is its own (Issue #296): a person is refused when it is
	// read (desk.ErrAssignee), not as a field the desk lacks
	if err := e.tasks().RefuseUnsupported(dg, app.UpdateTaskInput{Assignee: str("u2")}, app.RelationsInput{}, false); err != nil {
		t.Errorf("assignee u2 on the desk: %v", err)
	}
	for _, rel := range []app.RelationsInput{
		{RemoveTags: []string{"a"}}, {RemoveFollowers: []string{"a"}}, {RemoveProjects: []string{"a"}}, {RemoveDependencies: []string{"a"}}, {RemoveDependents: []string{"a"}},
	} {
		if err := e.tasks().RefuseUnsupported(dg, app.UpdateTaskInput{}, rel, false); err == nil {
			t.Errorf("a removal %+v passed", rel)
		}
	}
	// the fields it has are never refused
	if err := e.tasks().RefuseUnsupported(dg, app.UpdateTaskInput{Name: str("n"), Notes: str("n"), Due: str("2026-12-01"), Start: str(""), Completed: &yes}, app.RelationsInput{}, false); err != nil {
		t.Errorf("fields it has: %v", err)
	}
	// Asana's gids, a local: gid and a gid of a prefix nobody knows have every field
	for _, g := range []string{"t1", "local:abc", "123456", "", "github:1", "DESK:abc", " desk:abc"} {
		if err := e.tasks().RefuseUnsupported(g, all, rel, true); err != nil && gid.PlaceOf(g) != gid.PlaceDesk {
			t.Errorf("%q: %v", g, err)
		}
	}

	pe := e.projects().RefuseUnsupported(dg, app.UpdateProjectInput{Owner: str("me"), StartOn: str("x"), DueOn: str("")}, true)
	pwant := "project " + dg + ": owner, start_on, due_on, members cannot be set on a local-only project (supported: name, notes, color, archived); send_to_asana it first"
	if pe == nil || pe.Error() != pwant {
		t.Errorf("project:\n got %v\nwant %s", pe, pwant)
	}
	if err := e.projects().RefuseUnsupported(dg, app.UpdateProjectInput{Name: str("n"), Notes: str("n"), Color: str("c"), Archived: &yes}, false); err != nil {
		t.Errorf("project fields it has: %v", err)
	}
	if err := e.projects().RefuseUnsupported("p1", app.UpdateProjectInput{Owner: str("me")}, true); err != nil {
		t.Errorf("an Asana project: %v", err)
	}
}

func TestCapabilityTables(t *testing.T) {
	// a place nobody knows has nothing, and refuses nothing it is asked about by the use cases
	un := capability.Of(gid.PlaceUnknown)
	if len(un.Fields(capability.Task)) != 0 || len(un.Fields(capability.Project)) != 0 || un.Can(capability.OpSend) || un.Has(capability.Task, capability.FieldName) {
		t.Errorf("unknown place: %+v", un)
	}
	as, dk := capability.Of(gid.PlaceAsana), capability.Of(gid.PlaceDesk)
	// the desk's fields are the desk's own list, in its order, and Asana has them all too
	if !slices.Equal(dk.Fields(capability.Task), desk.TaskFields) || !slices.Equal(dk.Fields(capability.Project), desk.ProjectFields) {
		t.Errorf("desk fields %v / %v", dk.Fields(capability.Task), dk.Fields(capability.Project))
	}
	for _, k := range []capability.Kind{capability.Task, capability.Project} {
		for _, f := range dk.Fields(k) {
			if !as.Has(k, f) {
				t.Errorf("the desk has %s of %v that Asana lacks", f, k)
			}
		}
	}
	// Fields returns a copy
	f := dk.Fields(capability.Task)
	f[0] = "zzz"
	if dk.Fields(capability.Task)[0] != "name" || desk.TaskFields[0] != "name" {
		t.Error("Fields returned the table's own slice")
	}
	f = as.Fields(capability.Task)
	f[0] = "zzz"
	if as.Fields(capability.Task)[0] != "name" {
		t.Error("Fields returned Asana's own slice")
	}
	// Unsupported keeps the given order, repeats and unknown names
	got := dk.Unsupported(capability.Task, "tags", "name", "bogus", "followers", "tags")
	if !slices.Equal(got, []string{"tags", "bogus", "followers", "tags"}) {
		t.Errorf("Unsupported = %v", got)
	}
	if as.Unsupported(capability.Task, "name") != nil {
		t.Error("Unsupported of nothing is nil")
	}
	// operations
	for op, want := range map[capability.Op][2]bool{ // {asana, desk}
		capability.OpSend: {true, false}, capability.OpFetch: {true, false}, capability.OpGroupBy: {true, false},
		capability.OpRestore: {false, true}, capability.OpEditKeepsFile: {false, true}, capability.OpAnyComment: {false, true},
	} {
		if as.Can(op) != want[0] || dk.Can(op) != want[1] || un.Can(op) {
			t.Errorf("op %d: asana %v desk %v unknown %v", op, as.Can(op), dk.Can(op), un.Can(op))
		}
	}
	// by gid: an unknown prefix is the Asana backend's (refused there), so it can send
	for g, local := range map[string]bool{"": false, "t1": false, "local:x": false, "desk:x": true, "desk:": true, "DESK:x": false, "github:1": false, " desk:x": false} {
		if app.LocalOnly(g) != local || app.Can(g, capability.OpSend) == local {
			t.Errorf("%q: LocalOnly %v, want %v", g, app.LocalOnly(g), local)
		}
	}
}

// Every write that can stay on this computer says where it went and whether it needs a push,
// by the gid it was given: the desk's stays (and says so), Asana's is queued (and is not
// local-only), and the gids it names are the ones written. A refused write has no result.
func TestWriteResultsByPlace(t *testing.T) {
	e := newDeskEnv(t)
	p := e.project("手元")
	d1 := e.task(desk.NewTask{ProjectGID: p, Name: "手元 1"})
	d2 := e.task(desk.NewTask{ProjectGID: p, Name: "手元 2"})
	str := func(s string) *string { return &s }
	yes := true

	stays := func(label string, r app.WriteResult, err error, want ...string) {
		t.Helper()
		e.must(err)
		if r.Place != gid.PlaceDesk || r.NeedsPush || !r.LocalOnly() {
			t.Errorf("%s on the desk = %+v", label, r)
		}
		for _, g := range want {
			if !slices.Contains(r.GIDs, g) {
				t.Errorf("%s: GIDs %v lack %s", label, r.GIDs, g)
			}
		}
	}
	queued := func(label string, r app.WriteResult, err error, want ...string) {
		t.Helper()
		e.must(err)
		if r.Place != gid.PlaceAsana || !r.NeedsPush || r.LocalOnly() {
			t.Errorf("%s on Asana = %+v", label, r)
		}
		for _, g := range want {
			if !slices.Contains(r.GIDs, g) {
				t.Errorf("%s: GIDs %v lack %s", label, r.GIDs, g)
			}
		}
	}

	r, err := e.tasks().UpdateHere(e.ctx, d1, app.TaskUpdate{Completed: &yes})
	stays("UpdateHere", r, err, d1)
	r, err = e.tasks().UpdateHere(e.ctx, "t1", app.TaskUpdate{Completed: &yes})
	queued("UpdateHere", r, err, "t1")

	r, err = e.comments().Add(e.ctx, d1, "メモ")
	stays("Comments.Add", r, err)
	dc := r.GID()
	if dc == "" || !gid.IsDesk(dc) {
		t.Errorf("a comment on the desk has the gid %q", dc)
	}
	r, err = e.comments().Edit(e.ctx, dc, "直した")
	stays("Comments.Edit", r, err)
	r, err = e.comments().Delete(e.ctx, dc)
	stays("Comments.Delete", r, err)
	r, err = e.comments().Add(e.ctx, "t1", "メモ")
	queued("Comments.Add", r, err)
	ac := r.GID()
	if ac == "" || gid.IsDesk(ac) {
		t.Errorf("a comment on Asana has the gid %q", ac)
	}
	r, err = e.comments().Edit(e.ctx, ac, "直した")
	queued("Comments.Edit", r, err)
	r, err = e.comments().Delete(e.ctx, ac)
	queued("Comments.Delete", r, err)

	// sections: by project (or section) gid
	r, err = e.sections().Create(e.ctx, p, "段", app.SectionPlace{})
	stays("Sections.Create", r, err)
	ds := r.GID()
	r, err = e.sections().RenameHere(e.ctx, ds, "段2")
	stays("RenameHere", r, err)
	r, err = e.sections().Rename(e.ctx, p, ds, "段3")
	stays("Rename", r, err)
	r, err = e.sections().Reorder(e.ctx, p, ds, app.SectionPlace{Before: desk.FirstSectionName(i18n.Ja)})
	stays("Reorder", r, err)
	r, err = e.sections().MoveAt(e.ctx, d1, p, ds, model.Position{})
	stays("MoveAt", r, err, d1)
	r, err = e.sections().MoveAt(e.ctx, d1, p, desk.FirstSectionName(i18n.Ja), model.Position{})
	stays("MoveAt back", r, err, d1)
	r, err = e.sections().Delete(e.ctx, p, ds)
	stays("Sections.Delete", r, err)
	r, err = e.sections().Create(e.ctx, "p1", "倉庫", app.SectionPlace{})
	queued("Sections.Create", r, err)
	as := r.GID()
	r, err = e.sections().RenameHere(e.ctx, as, "倉庫2")
	queued("RenameHere", r, err)
	r, err = e.sections().Rename(e.ctx, "p1", "s1", "家具2")
	queued("Rename", r, err)
	r, err = e.sections().Reorder(e.ctx, "p1", "s2", app.SectionPlace{Before: "s1"})
	queued("Reorder", r, err)
	r, err = e.sections().MoveAt(e.ctx, "t1", "p1", "s2", model.Position{})
	queued("MoveAt", r, err, "t1")
	r, err = e.sections().Delete(e.ctx, "p1", as)
	queued("Sections.Delete", r, err)

	// parent, delete
	r, err = e.taskOps().SetParent(e.ctx, d2, d1, model.Position{})
	stays("SetParent", r, err, d2)
	r, err = e.taskOps().SetParent(e.ctx, d2, "", model.Position{})
	stays("SetParent top", r, err, d2)
	r, err = e.taskOps().SetParent(e.ctx, "a2", "t1", model.Position{})
	queued("SetParent", r, err, "a2")
	_, r, err = e.taskOps().Delete(e.ctx, d2)
	stays("Delete", r, err, d2)
	_, r, err = e.taskOps().Delete(e.ctx, "a3")
	queued("Delete", r, err, "a3")

	// project edits
	r, err = e.projects().UpdateHere(e.ctx, p, app.ProjectUpdate{Notes: str("説明")})
	stays("Projects.UpdateHere", r, err, p)
	r, err = e.projects().UpdateHere(e.ctx, "p1", app.ProjectUpdate{Notes: str("説明")})
	queued("Projects.UpdateHere", r, err, "p1")
	r, _, err = e.projects().Update(e.ctx, p, app.UpdateProjectInput{Color: str("dark-pink")})
	stays("Projects.Update", r, err, p)

	// a refused write has no result
	for _, f := range []func() (app.WriteResult, error){
		func() (app.WriteResult, error) { return e.comments().Add(e.ctx, d1, "") },
		func() (app.WriteResult, error) { return e.comments().Edit(e.ctx, "desk:ffffffffffffffff", "x") },
		func() (app.WriteResult, error) { return e.sections().Delete(e.ctx, p, "desk:ffffffffffffffff") },
		func() (app.WriteResult, error) { return e.taskOps().SetParent(e.ctx, d1, d1, model.Position{}) },
		func() (app.WriteResult, error) {
			return e.tasks().UpdateHere(e.ctx, "desk:ffffffffffffffff", app.TaskUpdate{Completed: &yes})
		},
		func() (app.WriteResult, error) {
			return e.projects().UpdateHere(e.ctx, "desk:ffffffffffffffff", app.ProjectUpdate{Notes: str("x")})
		},
	} {
		if r, err := f(); err == nil || len(r.GIDs) != 0 || r.NeedsPush {
			t.Errorf("a refused write = %+v, %v", r, err)
		}
	}
}

// --- app.Online (#109) ---

type countingWriter struct {
	onlineFake
}

func TestOnlineLocalProjectsNeverReachTheWriter(t *testing.T) {
	e := newDeskEnv(t)
	w := &countingWriter{}
	w.err = errors.New("Asana must not be asked")
	o := e.uc.Online(e.clock, w)
	// a local-only project, even with a failing writer (or none), is made and archived on this computer
	for _, wr := range []app.OnlineWriter{w, nil} {
		o := e.uc.Online(e.clock, wr)
		r, p, err := o.NewProject(e.ctx, "手元 "+strings.Repeat("x", 3), "team-ignored", true)
		if err != nil || p == nil || p.GID != r.GID() || !gid.IsDesk(p.GID) || r.Place != gid.PlaceDesk || r.NeedsPush {
			t.Fatalf("NewProject(local) = %+v %+v %v", r, p, err)
		}
		if ps, err := e.uc.Query().ProjectsWithDesk(e.ctx, false, ""); err != nil || !slices.ContainsFunc(ps, func(x readmodel.ProjectView) bool { return x.GID == p.GID }) {
			t.Errorf("the project is not in the desk: %v", err)
		}
		for _, archived := range []bool{true, false, true} {
			if r, err := o.ArchiveProject(e.ctx, p.GID, archived); err != nil || r.Place != gid.PlaceDesk || r.NeedsPush || r.GID() != p.GID {
				t.Errorf("ArchiveProject(%v) = %+v %v", archived, r, err)
			}
		}
		// members of a local project: refused as local-only, not as "offline", and nothing is asked
		err = o.ChangeMembers(e.ctx, p.GID, []string{"u1"}, nil)
		var du *app.DeskUnsupportedError
		if !errors.As(err, &du) || du.What != "project" || len(du.Fields) != 1 || du.Fields[0] != "members" {
			t.Errorf("ChangeMembers(local) = %v", err)
		}
		if err := o.ChangeMembers(e.ctx, p.GID, nil, []string{"u1"}); !errors.Is(err, app.ErrDeskUnsupported) {
			t.Errorf("ChangeMembers(local, remove) = %v", err)
		}
	}
	// an empty name is refused by the desk's own check
	if _, _, err := o.NewProject(e.ctx, "", "", true); err == nil {
		t.Error("a local project with no name was made")
	}
	if _, _, err := o.NewProject(e.ctx, strings.Repeat("名", desk.MaxNameLen+1), "", true); err == nil {
		t.Error("a local project over the name limit was made")
	}
	// archiving one that is not there is an error, not Asana's
	if _, err := o.ArchiveProject(e.ctx, "desk:ffffffffffffffff", true); err == nil {
		t.Error("archived a local project that is not there")
	}
	if len(w.calls) != 0 {
		t.Errorf("the writer was asked for a local-only project: %q", w.calls)
	}
	e.noOutbox()
}

func TestOnlineAsanaWritesNeedTheWriter(t *testing.T) {
	e := newDeskEnv(t)
	o := e.uc.Online(e.clock, nil)
	var offline error
	if _, _, err := o.NewProject(e.ctx, "a", "", false); err == nil {
		t.Fatal("no error without a writer")
	} else {
		offline = err
	}
	if offline.Error() != "Asana に接続できません" {
		t.Errorf("the offline error is %q", offline)
	}
	for name, err := range map[string]error{
		"archive": func() error { _, err := o.ArchiveProject(e.ctx, "p1", true); return err }(),
		"members": o.ChangeMembers(e.ctx, "p1", []string{"u"}, nil),
		"task":    func() error { _, err := o.TaskFromTemplate(e.ctx, model.TaskTemplate{GID: "x"}, ""); return err }(),
		"project": func() error {
			_, err := o.ProjectFromTemplate(e.ctx, model.ProjectTemplate{GID: "x"}, readmodel.ProjectInput{})
			return err
		}(),
		"copy": func() error { _, err := o.CopyProject(e.ctx, "p1", "z", ""); return err }(),
	} {
		if err == nil || err.Error() != offline.Error() {
			t.Errorf("%s without a writer: %v", name, err)
		}
	}
	// an unknown prefix is an Asana gid to the writer (it refuses it itself)
	w := &onlineFake{}
	o = e.uc.Online(e.clock, w)
	if _, err := o.ArchiveProject(e.ctx, "github:1", true); err != nil || len(w.calls) != 1 {
		t.Errorf("archive of an unknown prefix: %v %q", err, w.calls)
	}
	// and a writer's error comes back as it is, with no result
	w.err = errors.New("boom")
	if r, err := o.ArchiveProject(e.ctx, "p1", true); err == nil || err.Error() != "boom" || len(r.GIDs) != 0 || r.NeedsPush {
		t.Errorf("a failing archive = %+v %v", r, err)
	}
	if r, p, err := o.NewProject(e.ctx, "a", "", false); err == nil || p != nil && p.GID == "" && r.GID() != "" {
		t.Errorf("a failing NewProject = %+v %+v %v", r, p, err)
	}
	if err := o.ChangeMembers(e.ctx, "p1", nil, nil); err == nil || err.Error() != "boom" {
		t.Errorf("a failing ChangeMembers: %v", err)
	}
	// the members of a gid with no project is passed on (Asana says what is wrong)
	if err := e.uc.Online(e.clock, &onlineFake{}).ChangeMembers(e.ctx, "", nil, nil); err != nil {
		t.Errorf("ChangeMembers with an empty gid is for Asana to refuse: %v", err)
	}
}

// A nil *sync.Syncer handed over as the writer (a typed nil, as an entry point with no
// syncer may do) is offline, not a panic.
func TestOnlineTypedNilWriterIsOffline(t *testing.T) {
	e := newDeskEnv(t)
	var w *onlineFake // a nil pointer in a non-nil interface
	o := e.uc.Online(e.clock, w)
	if _, _, err := o.NewProject(e.ctx, "a", "", false); err == nil || err.Error() != "Asana に接続できません" {
		t.Errorf("NewProject with a typed nil writer: %v", err)
	}
	if _, err := o.ArchiveProject(e.ctx, "p1", true); err == nil {
		t.Error("ArchiveProject with a typed nil writer")
	}
	if _, err := o.CopyProject(e.ctx, "p1", "z", ""); err == nil {
		t.Error("CopyProject with a typed nil writer")
	}
	if _, _, err := o.NewProject(e.ctx, "手元", "", true); err != nil {
		t.Errorf("a local project needs no writer: %v", err)
	}
}
