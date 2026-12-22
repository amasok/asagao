package app_test

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/amasok/asagao/internal/app"
	model "github.com/amasok/asagao/internal/asana/model"
	"github.com/amasok/asagao/internal/domain/desk"
	"github.com/amasok/asagao/internal/readmodel"
	"github.com/amasok/asagao/internal/store"
	"github.com/amasok/asagao/internal/wire"
)

// memViews is a views.toml in memory; writes counts the saves.
type memViews struct {
	vs     []readmodel.SavedView
	writes int
}

func (m *memViews) LoadViews() ([]readmodel.SavedView, error) { return slices.Clone(m.vs), nil }

func (m *memViews) UpdateViews(change func([]readmodel.SavedView) ([]readmodel.SavedView, error)) error {
	vs, err := change(slices.Clone(m.vs))
	if err != nil {
		return err
	}
	m.vs, m.writes = vs, m.writes+1
	return nil
}

func TestValidateView(t *testing.T) {
	ok := readmodel.SavedView{Project: "1209", Name: "急ぎ"}
	for name, tc := range map[string]struct {
		v     readmodel.SavedView
		field string
	}{
		"empty name":       {readmodel.SavedView{Project: "1"}, "name"},
		"leading space":    {readmodel.SavedView{Project: "1", Name: " x"}, "name"},
		"trailing space":   {readmodel.SavedView{Project: "1", Name: "x "}, "name"},
		"escape":           {readmodel.SavedView{Project: "1", Name: "a\x1b[31m"}, "name"},
		"newline":          {readmodel.SavedView{Project: "1", Name: "a\nb"}, "name"},
		"tab":              {readmodel.SavedView{Project: "1", Name: "a\tb"}, "name"},
		"41 characters":    {readmodel.SavedView{Project: "1", Name: strings.Repeat("あ", 41)}, "name"},
		"project name":     {readmodel.SavedView{Project: "新居", Name: "x"}, "project"},
		"desk project":     {readmodel.SavedView{Project: "desk:1", Name: "x"}, "project"},
		"desk 15 digits":   {readmodel.SavedView{Project: "desk:8f3a1c0e5b7d2a9", Name: "x"}, "project"},
		"desk 17 digits":   {readmodel.SavedView{Project: "desk:8f3a1c0e5b7d2a940", Name: "x"}, "project"},
		"desk upper case":  {readmodel.SavedView{Project: "desk:8F3A1C0E5B7D2A94", Name: "x"}, "project"},
		"desk alone":       {readmodel.SavedView{Project: "desk:", Name: "x"}, "project"},
		"desk path":        {readmodel.SavedView{Project: "desk:../x", Name: "x"}, "project"},
		"desk control":     {readmodel.SavedView{Project: "desk:8f3a1c0e5b7d2a9\x1b", Name: "x"}, "project"},
		"desk tags":        {readmodel.SavedView{Project: deskViewGID, Name: "x", Tags: []string{"1201"}}, "tags"},
		"desk tag_match":   {readmodel.SavedView{Project: deskViewGID, Name: "x", TagMatch: "any"}, "tag_match"},
		"desk assignees":   {readmodel.SavedView{Project: deskViewGID, Name: "x", Assignees: []string{"any"}}, "assignees"},
		"desk fields":      {readmodel.SavedView{Project: deskViewGID, Name: "x", Fields: []string{"1203"}}, "fields"},
		"desk group_by":    {readmodel.SavedView{Project: deskViewGID, Name: "x", GroupBy: "assignee"}, "group_by"},
		"desk where all":   {readmodel.SavedView{Project: deskViewGID, Name: "x", Where: "all"}, "where"},
		"desk where gh":    {readmodel.SavedView{Project: deskViewGID, Name: "x", Where: "github"}, "where"},
		"desk tags column": {readmodel.SavedView{Project: deskViewGID, Name: "x", Columns: []string{"tags"}}, "columns"},
		"desk field col":   {readmodel.SavedView{Project: deskViewGID, Name: "x", Columns: []string{"due", "field:1"}}, "columns"},
		"no project":       {readmodel.SavedView{Name: "x"}, "project"},
		"mode":             {readmodel.SavedView{Project: "1", Name: "x", Mode: "gantt"}, "mode"},
		"status":           {readmodel.SavedView{Project: "1", Name: "x", Status: "late"}, "status"},
		"tag_match":        {readmodel.SavedView{Project: "1", Name: "x", TagMatch: "both"}, "tag_match"},
		"tag control":      {readmodel.SavedView{Project: "1", Name: "x", Tags: []string{"a\x07"}}, "tags"},
		"21 tags":          {readmodel.SavedView{Project: "1", Name: "x", Tags: many("t", 21)}, "tags"},
		"long field value": {readmodel.SavedView{Project: "1", Name: "x", Fields: []string{"1=" + strings.Repeat("x", 1100)}}, "fields"},
		"assignee none":    {readmodel.SavedView{Project: "1", Name: "x", Assignees: []string{"none"}}, "assignees"},
		"group_by name":    {readmodel.SavedView{Project: "1", Name: "x", GroupBy: "優先度"}, "group_by"},
		"over 16KB": {readmodel.SavedView{Project: "1", Name: "x",
			Fields: slices.Repeat([]string{"1=" + strings.Repeat("x", 1000)}, 17)}, ""},
	} {
		t.Run(name, func(t *testing.T) {
			err := app.ValidateView(tc.v)
			var ve *app.ViewError
			if !errors.As(err, &ve) || ve.Field != tc.field {
				t.Fatalf("err %v, want a ViewError of %q", err, tc.field)
			}
			if strings.ContainsAny(err.Error(), "\x1b\x07") {
				t.Errorf("control characters in %q", err)
			}
		})
	}
	for _, v := range []readmodel.SavedView{
		ok,
		{Project: "1", Name: strings.Repeat("あ", 40)},
		{Project: "1", Name: "x", Mode: "calendar", Status: "due_week", Tags: many("t", 20), TagMatch: "all",
			Fields: []string{"1203=高", "1204"}, Assignees: []string{"me", "1300"}, GroupBy: "assignee,field:1203"},
		{Project: "1", Name: "名前で書いた", Tags: []string{"急ぎ"}, Fields: []string{"優先度=高"}, Assignees: []string{"田中"}},
		{Project: deskViewGID, Name: "今週", Mode: "calendar", Status: "due_week", Columns: []string{"due"}},
		{Project: deskViewGID, Name: "x", Where: "local", Columns: []string{"none"}},
	} {
		if err := app.ValidateView(v); err != nil {
			t.Errorf("%+v: %v", v, err)
		}
	}
}

func many(prefix string, n int) []string {
	out := make([]string, n)
	for i := range out {
		out[i] = fmt.Sprint(prefix, i)
	}
	return out
}

func TestCheckStoredGroupBy(t *testing.T) {
	for _, ok := range []string{"", "assignee", "field:1203", "section,assignee", "assignee,section",
		"assignee,field:1203", "field:1,field:2"} {
		if err := app.CheckStoredGroupBy(ok); err != nil {
			t.Errorf("%q: %v", ok, err)
		}
	}
	for _, bad := range []string{"section", "assignee,field:1,section", "assignee,assignee", "field:1,field:1",
		"担当者", "優先度", "field:", "field:abc", "ghfield:1", ",assignee", "assignee,", " assignee", "Assignee"} {
		if err := app.CheckStoredGroupBy(bad); err == nil {
			t.Errorf("%q passed", bad)
		}
	}
}

func TestViewsSave(t *testing.T) {
	m := &memViews{}
	vs := app.Views{File: m}
	// the defaults are not kept
	if err := vs.Save(readmodel.SavedView{Project: "1", Name: "a", Mode: "list", Status: "open", TagMatch: "any",
		Tags: []string{"t", "t", ""}}, false); err != nil {
		t.Fatal(err)
	}
	if got := m.vs[0]; got.Mode != "" || got.Status != "" || got.TagMatch != "" || !slices.Equal(got.Tags, []string{"t"}) {
		t.Fatalf("saved %+v", got)
	}
	// the same name in the same project: an error without overwrite, in place with it
	if err := vs.Save(readmodel.SavedView{Project: "1", Name: "b"}, false); err != nil {
		t.Fatal(err)
	}
	if err := vs.Save(readmodel.SavedView{Project: "1", Name: "a", Mode: "board"}, false); !errors.Is(err, app.ErrViewExists) {
		t.Fatalf("taken name: %v", err)
	}
	if err := vs.Save(readmodel.SavedView{Project: "1", Name: "a", Mode: "board"}, true); err != nil {
		t.Fatal(err)
	}
	if m.vs[0].Name != "a" || m.vs[0].Mode != "board" || len(m.vs) != 2 {
		t.Fatalf("overwrite: %+v", m.vs)
	}
	// another project may have the name
	if err := vs.Save(readmodel.SavedView{Project: "2", Name: "a"}, false); err != nil {
		t.Fatal(err)
	}
	if got, err := vs.List("1"); err != nil || len(got) != 2 {
		t.Fatalf("list 1: %+v %v", got, err)
	}
	if got, err := vs.Get("2", "a"); err != nil || got.Project != "2" {
		t.Fatalf("get: %+v %v", got, err)
	}
	if _, err := vs.Get("2", "b"); !errors.Is(err, app.ErrViewNotFound) {
		t.Fatalf("get missing: %v", err)
	}
	if err := vs.Remove("2", "b"); !errors.Is(err, app.ErrViewNotFound) {
		t.Fatalf("remove missing: %v", err)
	}
	if err := vs.Remove("1", "a"); err != nil {
		t.Fatal(err)
	}
	if len(m.vs) != 2 || m.vs[0].Name != "b" {
		t.Fatalf("after remove: %+v", m.vs)
	}
}

// Replace overwrites a saved view in place; one no longer saved is ErrViewNotFound and the
// file is not written (the TUI's 上書き does not make again a view another asagao removed).
func TestViewsReplace(t *testing.T) {
	m := &memViews{vs: []readmodel.SavedView{{Project: "1", Name: "a"}, {Project: "1", Name: "b"}}}
	vs := app.Views{File: m}
	if err := vs.Replace(readmodel.SavedView{Project: "1", Name: "b", Mode: "board", Status: "open"}); err != nil {
		t.Fatal(err)
	}
	if len(m.vs) != 2 || m.vs[1].Mode != "board" || m.vs[1].Status != "" {
		t.Fatalf("after replace: %+v", m.vs)
	}
	writes := m.writes
	if err := vs.Replace(readmodel.SavedView{Project: "1", Name: "c"}); !errors.Is(err, app.ErrViewNotFound) {
		t.Fatalf("replace missing: %v", err)
	}
	if err := vs.Replace(readmodel.SavedView{Project: "1", Name: " a"}); err == nil {
		t.Fatal("a bad name was taken")
	}
	if m.writes != writes || len(m.vs) != 2 {
		t.Fatalf("written: %d -> %d, %+v", writes, m.writes, m.vs)
	}
}

// Rename changes the name only, in its place; a name taken, too long or not one line, a view
// that is not saved and a file that cannot be used change nothing.
func TestViewsRename(t *testing.T) {
	m := &memViews{vs: []readmodel.SavedView{{Project: "1", Name: "a", Mode: "board"}, {Project: "1", Name: "b", Status: "overdue"}, {Project: "2", Name: "c"}}}
	vs := app.Views{File: m}
	was := slices.Clone(m.vs)
	for _, c := range []struct {
		name, to string
		want     error
	}{
		{"b", "a", app.ErrViewExists}, {"x", "y", app.ErrViewNotFound}, {"c", "y", app.ErrViewNotFound},
		{"b", strings.Repeat("あ", 41), nil}, {"b", "", nil}, {"b", "a\nb", nil}, {"b", "a\x1b[31m", nil}, {"b", " a", nil},
	} {
		err := vs.Rename("1", c.name, c.to)
		if err == nil || c.want != nil && !errors.Is(err, c.want) {
			t.Errorf("%q → %q: %v", c.name, c.to, err)
		}
	}
	if m.writes != 0 || fmt.Sprint(m.vs) != fmt.Sprint(was) {
		t.Fatalf("%d writes, %+v", m.writes, m.vs)
	}
	if err := vs.Rename("1", "b", strings.Repeat("あ", 40)); err != nil {
		t.Fatal(err)
	}
	was[1].Name = strings.Repeat("あ", 40)
	if err := vs.Rename("1", "a", "c"); err != nil { // (another project's c is not in the way)
		t.Fatal(err)
	}
	was[0].Name = "c"
	if fmt.Sprint(m.vs) != fmt.Sprint(was) {
		t.Fatalf("renamed: %+v", m.vs)
	}
	broken := &memViews{vs: []readmodel.SavedView{{Project: "1", Name: "ok"}, {Project: "1", Name: "x", Mode: "gantt"}}}
	if err := (app.Views{File: broken}).Rename("1", "ok", "new"); err == nil || broken.writes != 0 {
		t.Fatalf("a file with a bad view: %v, %d writes", err, broken.writes)
	}
}

// 20 views per project, 500 in the file.
func TestViewsLimits(t *testing.T) {
	m := &memViews{}
	vs := app.Views{File: m}
	for i := range app.MaxViewsPerProject {
		if err := vs.Save(readmodel.SavedView{Project: "1", Name: fmt.Sprint(i)}, false); err != nil {
			t.Fatal(err)
		}
	}
	if err := vs.Save(readmodel.SavedView{Project: "1", Name: "21st"}, false); !errors.Is(err, app.ErrTooManyViews) {
		t.Fatalf("21st: %v", err)
	}
	if err := vs.Save(readmodel.SavedView{Project: "1", Name: "0", Mode: "board"}, true); err != nil {
		t.Fatalf("overwrite at the limit: %v", err)
	}
	m.vs = nil
	for p := range app.MaxViews / 20 {
		for i := range 20 {
			m.vs = append(m.vs, readmodel.SavedView{Project: fmt.Sprint(p + 1), Name: fmt.Sprint(i)})
		}
	}
	if err := vs.Save(readmodel.SavedView{Project: "999", Name: "501st"}, false); !errors.Is(err, app.ErrTooManyViews) {
		t.Fatalf("501st: %v", err)
	}
	if len(m.vs) != app.MaxViews {
		t.Fatalf("%d views", len(m.vs))
	}
}

// One view that is not valid makes the list an error, and no change is written.
func TestViewsBrokenFile(t *testing.T) {
	for name, broken := range map[string][]readmodel.SavedView{
		"bad mode":   {{Project: "1", Name: "ok"}, {Project: "1", Name: "x", Mode: "gantt"}},
		"name twice": {{Project: "1", Name: "x"}, {Project: "1", Name: "x", Mode: "board"}},
		"21 views": slices.Collect(func(yield func(readmodel.SavedView) bool) {
			for i := range 21 {
				yield(readmodel.SavedView{Project: "1", Name: fmt.Sprint(i)})
			}
		}),
	} {
		t.Run(name, func(t *testing.T) {
			m := &memViews{vs: broken}
			vs := app.Views{File: m}
			got, err := vs.List("")
			if err == nil {
				t.Fatalf("listed %+v", got)
			}
			if name == "21 views" && !strings.Contains(err.Error(), `project "1"`) {
				t.Errorf("does not name the project: %v", err)
			}
			if err := vs.Save(readmodel.SavedView{Project: "2", Name: "new"}, false); err == nil {
				t.Fatal("saved")
			}
			if err := vs.Remove("1", "x"); err == nil {
				t.Fatal("removed")
			}
			if m.writes != 0 {
				t.Fatalf("%d writes", m.writes)
			}
		})
	}
}

// viewEnv is a store with Asana gids of digits, a tag, two fields and a person.
type viewEnv struct {
	ctx context.Context
	q   app.Query
	uc  *app.UseCases
	st  *store.Store
}

func newViewEnv(t *testing.T) viewEnv {
	t.Helper()
	ctx := context.Background()
	st := openNewStore(t, filepath.Join(t.TempDir(), "store.db"))
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	must(st.SetMeGID(ctx, "100"))
	must(st.UpsertUsers(ctx, []model.User{{GID: "100", Name: "Me"}, {GID: "101", Name: "田中"}}))
	must(st.UpsertWorkspaces(ctx, []model.Workspace{{GID: "1", Name: "WS"}}))
	must(st.UpsertProjects(ctx, "1", []model.Project{{GID: "1209", Name: "新居", Members: []model.Ref{{GID: "100"}}}}, "100"))
	must(st.UpsertTags(ctx, []model.Tag{{GID: "1201", Name: "急ぎ", Workspace: &model.Ref{GID: "1"}},
		{GID: "1202", Name: "確認待ち", Workspace: &model.Ref{GID: "1"}}}))
	must(st.ReplaceProjectCustomFields(ctx, "1209", []model.CustomFieldSetting{
		{CustomField: model.CustomField{GID: "1203", Name: "Priority", ResourceSubtype: "enum",
			EnumOptions: []model.EnumOption{{GID: "1301", Name: "高"}}}},
		{CustomField: model.CustomField{GID: "1204", Name: "メモ", ResourceSubtype: "text"}},
	}))
	uc := wire.UseCases(st).WithDesk(deskBy, filepath.Join(t.TempDir(), "backups"))
	return viewEnv{ctx: ctx, q: uc.Query(), uc: uc, st: st}
}

func TestResolveView(t *testing.T) {
	e := newViewEnv(t)
	in := readmodel.SavedView{Project: "新居", Name: "急ぎ", Mode: "board", Tags: []string{"急ぎ", "1202"},
		TagMatch: "all", Fields: []string{"priority=高", "メモ"}, Assignees: []string{"me", "田中"}}
	got, err := e.q.ResolveView(e.ctx, in, "assignee, Priority")
	if err != nil {
		t.Fatal(err)
	}
	want := readmodel.SavedView{Project: "1209", Name: "急ぎ", Mode: "board", Tags: []string{"1201", "1202"},
		TagMatch: "all", Fields: []string{"1203=高", "1204"}, Assignees: []string{"me", "101"}, GroupBy: "assignee,field:1203"}
	if fmt.Sprintf("%+v", got) != fmt.Sprintf("%+v", want) {
		t.Fatalf("got  %+v\nwant %+v", got, want)
	}
	// sections alone are "", everyone is no condition
	got, err = e.q.ResolveView(e.ctx, readmodel.SavedView{Project: "1209", Name: "x", Assignees: []string{"any"}}, "section")
	if err != nil || got.GroupBy != "" || got.Assignees != nil {
		t.Fatalf("sections: %+v %v", got, err)
	}
}

func TestResolveViewErrors(t *testing.T) {
	e := newViewEnv(t)
	lp, err := e.uc.Desk(time.Now).CreateProject(e.ctx, desk.NewProject{Name: "手元"})
	if err != nil {
		t.Fatal(err)
	}
	for name, tc := range map[string]struct {
		in      readmodel.SavedView
		groupBy string
		field   string
		has     string
	}{
		"unknown tag, near name": {readmodel.SavedView{Project: "1209", Name: "x", Tags: []string{"急"}}, "", "tags", "急ぎ"},
		"unknown field":          {readmodel.SavedView{Project: "1209", Name: "x", Fields: []string{"優先=高"}}, "", "fields", ""},
		"unknown person":         {readmodel.SavedView{Project: "1209", Name: "x", Assignees: []string{"佐藤"}}, "", "assignees", ""},
		"unknown project":        {readmodel.SavedView{Project: "999", Name: "x"}, "", "project", ""},
		"local project's tags":   {readmodel.SavedView{Project: lp, Name: "x", Tags: []string{"急ぎ"}}, "", "tags", ""},
		"local project grouped":  {readmodel.SavedView{Project: "手元", Name: "x"}, "assignee", "group_by", ""},
		"bad group_by":           {readmodel.SavedView{Project: "1209", Name: "x"}, "nothing", "group_by", ""},
		"bad name first":         {readmodel.SavedView{Project: "nothing", Name: " x"}, "", "name", ""},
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
	for _, p := range []string{lp, "手元"} {
		if v, err := e.q.ResolveView(e.ctx, readmodel.SavedView{Project: p, Name: "x"}, ""); err != nil || v.Project != lp {
			t.Errorf("%s: %+v %v, want the local project's view", p, v, err)
		}
	}
	if _, err := e.q.ResolveView(e.ctx, readmodel.SavedView{Project: "gh:PVT_x", Name: "x"}, ""); err == nil {
		t.Error("a GitHub Project passed")
	}
}

// A view's status filters as the TUI's list filters (f) do (queryRows).
func TestViewSpecFiltersAsTheTUI(t *testing.T) {
	e := newViewEnv(t)
	now := time.Date(2026, 12, 15, 10, 0, 0, 0, time.Local)
	f, tr := false, true
	for status, want := range map[string]struct {
		completed *bool
		dueBefore string
	}{
		"":          {&f, ""},
		"open":      {&f, ""},
		"due_week":  {&f, "2026-12-22"},
		"overdue":   {&f, "2026-12-14"},
		"completed": {&tr, ""},
		"all":       {nil, ""},
	} {
		v := readmodel.SavedView{Project: "1209", Name: "x", Status: status}
		got, err := e.q.BuildFilter(e.ctx, v.Spec(now), now)
		if err != nil {
			t.Fatalf("%s: %v", status, err)
		}
		if fmt.Sprint(deref(got.Completed)) != fmt.Sprint(deref(want.completed)) || got.DueBefore != want.dueBefore ||
			got.ProjectGID != "1209" || len(got.AssigneeGIDs) != 0 {
			t.Errorf("%s: %+v", status, got)
		}
	}
}

func deref(b *bool) string {
	if b == nil {
		return "nil"
	}
	return fmt.Sprint(*b)
}
