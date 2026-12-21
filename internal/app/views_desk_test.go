package app_test

import (
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/amasok/asagao/internal/app"
	"github.com/amasok/asagao/internal/domain/desk"
	"github.com/amasok/asagao/internal/readmodel"
)

// deskViewGID is a local project's gid of the form the store makes (Issue #284).
const deskViewGID = "desk:8f3a1c0e5b7d2a94"

// A local project's view (Issue #284 design.md 4 章): by gid or name, its where "local" or
// "asana" written (Issue #313), its columns read as the CLI gives them; what it cannot have is refused before
// anything is written.
func TestResolveViewDesk(t *testing.T) {
	e := newViewEnv(t)
	lp, err := e.uc.Desk(time.Now).CreateProject(e.ctx, desk.NewProject{Name: "調査メモ"})
	if err != nil {
		t.Fatal(err)
	}
	got, err := e.q.ResolveView(e.ctx, readmodel.SavedView{Project: "調査メモ", Name: "今週", Mode: "calendar",
		Status: "due_week", Where: " Local ", Columns: []string{" Due "}}, "")
	if err != nil {
		t.Fatal(err)
	}
	want := readmodel.SavedView{Project: lp, Name: "今週", Mode: "calendar", Status: "due_week", Where: "local", Columns: []string{"due"}}
	if fmt.Sprintf("%+v", got) != fmt.Sprintf("%+v", want) {
		t.Fatalf("got  %+v\nwant %+v", got, want)
	}
	// where asana: its references (Issue #313); all is both, written as none
	for in, want := range map[string]string{"ASANA": "asana", " all ": "", "": ""} {
		got, err := e.q.ResolveView(e.ctx, readmodel.SavedView{Project: lp, Name: "x", Where: in}, "")
		if err != nil || got.Where != want {
			t.Errorf("where %q: %+v, %v; want where %q", in, got, err, want)
		}
	}
	for name, tc := range map[string]struct {
		in      readmodel.SavedView
		groupBy string
		field   string
		has     string
	}{
		"tags":            {readmodel.SavedView{Project: lp, Name: "x", Tags: []string{"急ぎ"}}, "", "tags", "mode"},
		"tag_match":       {readmodel.SavedView{Project: lp, Name: "x", TagMatch: "all"}, "", "tag_match", ""},
		"fields":          {readmodel.SavedView{Project: lp, Name: "x", Fields: []string{"Priority=高"}}, "", "fields", ""},
		"assignees":       {readmodel.SavedView{Project: lp, Name: "x", Assignees: []string{"me"}}, "", "assignees", ""},
		"everyone":        {readmodel.SavedView{Project: lp, Name: "x", Assignees: []string{"any"}}, "", "assignees", ""},
		"group_by":        {readmodel.SavedView{Project: lp, Name: "x"}, "assignee", "group_by", ""},
		"group_by sect.":  {readmodel.SavedView{Project: lp, Name: "x"}, "section", "group_by", ""},
		"where github":    {readmodel.SavedView{Project: lp, Name: "x", Where: "github"}, "", "where", ""},
		"tags column":     {readmodel.SavedView{Project: lp, Name: "x", Columns: []string{"Tags"}}, "", "columns", ""},
		"field column":    {readmodel.SavedView{Project: lp, Name: "x", Columns: []string{"field:Priority"}}, "", "columns", ""},
		"assignee column": {readmodel.SavedView{Project: lp, Name: "x", Columns: []string{"due", "assignee"}}, "", "columns", ""},
		"not in store":    {readmodel.SavedView{Project: "desk:0000000000000000", Name: "x"}, "", "project", ""},
		"bad desk gid":    {readmodel.SavedView{Project: "desk:XYZ", Name: "x"}, "", "project", "16"},
	} {
		t.Run(name, func(t *testing.T) {
			_, err := e.q.ResolveView(e.ctx, tc.in, tc.groupBy)
			var ve *app.ViewError
			if !errors.As(err, &ve) || ve.Field != tc.field {
				t.Fatalf("err %v, want a ViewError of %q", err, tc.field)
			}
			if !strings.Contains(err.Error(), tc.has) {
				t.Errorf("%q does not say %q", err, tc.has)
			}
		})
	}
}

// A local project deleted, or sent to Asana, takes no new view; its views are still
// listed (missing; sent) and can be removed by its gid (design.md 5 章, 9 章 3・3b).
func TestDeskViewsGoneAndSent(t *testing.T) {
	e := newViewEnv(t)
	d := e.uc.Desk(time.Now)
	gone, err := d.CreateProject(e.ctx, desk.NewProject{Name: "消す"})
	if err != nil {
		t.Fatal(err)
	}
	sent, err := d.CreateProject(e.ctx, desk.NewProject{Name: "上げる"})
	if err != nil {
		t.Fatal(err)
	}
	kept, err := d.CreateProject(e.ctx, desk.NewProject{Name: "残す"})
	if err != nil {
		t.Fatal(err)
	}
	m := &memViews{vs: []readmodel.SavedView{
		{Project: gone, Name: "a"}, {Project: sent, Name: "b"}, {Project: kept, Name: "c"}, {Project: "1209", Name: "d"},
	}}
	views := app.Views{File: m}
	if _, err := d.DeleteProject(e.ctx, gone); err != nil {
		t.Fatal(err)
	}
	if err := e.st.DeskProjectSent(e.ctx, sent, "5555", deskBy, time.Now()); err != nil {
		t.Fatal(err)
	}
	for _, g := range []string{gone, sent} {
		_, err := e.q.ResolveView(e.ctx, readmodel.SavedView{Project: g, Name: "x"}, "")
		var ve *app.ViewError
		if !errors.As(err, &ve) || ve.Field != "project" {
			t.Errorf("%s: %v, want a project error", g, err)
		}
	}
	ls, err := e.q.ListViews(e.ctx, views, "")
	if err != nil {
		t.Fatal(err)
	}
	type row struct {
		name                    string
		missing, local, wasSent bool
	}
	var got []row
	for _, l := range ls {
		got = append(got, row{l.ProjectName, l.Missing, l.Local, l.Sent})
	}
	want := []row{{"", true, true, false}, {"", true, true, true}, {"残す", false, true, false}, {"新居", false, false, false}}
	if fmt.Sprint(got) != fmt.Sprint(want) {
		t.Fatalf("got  %v\nwant %v", got, want)
	}
	// no desk: listed, missing
	noDesk := e.q
	noDesk.Desk = nil
	ls, err = noDesk.ListViews(e.ctx, app.Views{File: &memViews{vs: []readmodel.SavedView{{Project: kept, Name: "c"}}}}, "")
	if err != nil || len(ls) != 1 || !ls[0].Missing || !ls[0].Local {
		t.Errorf("without the desk: %+v %v", ls, err)
	}
	if _, err := noDesk.ResolveView(e.ctx, readmodel.SavedView{Project: kept, Name: "x"}, ""); err == nil {
		t.Error("saved without the desk")
	}
	// removed by the gid, which ViewProject takes as it is
	pg, err := e.q.ViewProject(e.ctx, gone)
	if err != nil || pg != gone {
		t.Fatalf("ViewProject(%s): %q %v", gone, pg, err)
	}
	if err := views.Remove(pg, "a"); err != nil {
		t.Fatal(err)
	}
}

func TestViewProjectDesk(t *testing.T) {
	e := newViewEnv(t)
	lp, err := e.uc.Desk(time.Now).CreateProject(e.ctx, desk.NewProject{Name: "調査メモ"})
	if err != nil {
		t.Fatal(err)
	}
	for arg, want := range map[string]string{"調査メモ": lp, lp: lp, "新居": "1209", deskViewGID: deskViewGID} {
		if got, err := e.q.ViewProject(e.ctx, arg); err != nil || got != want {
			t.Errorf("%s: %q %v, want %q", arg, got, err, want)
		}
	}
	for _, arg := range []string{"desk:XYZ", "desk:", "desk:8F3A1C0E5B7D2A94"} {
		if _, err := e.q.ViewProject(e.ctx, arg); err == nil {
			t.Errorf("%s passed", arg)
		}
	}
}

// A local project has at most MaxViewsPerProject views, as an Asana project (design.md
// 9 章 7).
func TestDeskViewsLimit(t *testing.T) {
	m := &memViews{}
	vs := app.Views{File: m}
	for i := range app.MaxViewsPerProject {
		if err := vs.Save(readmodel.SavedView{Project: deskViewGID, Name: fmt.Sprint(i)}, false); err != nil {
			t.Fatal(err)
		}
	}
	if err := vs.Save(readmodel.SavedView{Project: deskViewGID, Name: "21"}, false); !errors.Is(err, app.ErrTooManyViews) {
		t.Fatalf("21st: %v", err)
	}
}

// A hand-written local project's view with what it cannot have makes the file an error:
// nothing is saved or removed (design.md 1.3).
func TestDeskViewFileRefused(t *testing.T) {
	m := &memViews{vs: []readmodel.SavedView{{Project: deskViewGID, Name: "a", Tags: []string{"1201"}}, {Project: "1209", Name: "b"}}}
	vs := app.Views{File: m}
	if _, err := vs.List(""); err == nil {
		t.Fatal("listed")
	}
	if err := vs.Save(readmodel.SavedView{Project: "1209", Name: "c"}, false); err == nil {
		t.Fatal("saved")
	}
	if err := vs.Remove("1209", "b"); err == nil {
		t.Fatal("removed")
	}
	if m.writes != 0 {
		t.Fatalf("%d writes", m.writes)
	}
}
