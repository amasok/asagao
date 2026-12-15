package tui

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/amasok/asagao/internal/asana"
	"github.com/amasok/asagao/internal/config"
	"github.com/amasok/asagao/internal/readmodel"
	"github.com/amasok/asagao/internal/store"
)

// viewsStore is a cache with Asana's gids (digits, as views.toml needs): the project 1001
// 新居 (sections 11 家具, 12 手続き), another project 1002 実家, me 4001 and 4002 Partner,
// the tags 2001 急ぎ and 2002 確認待ち, the enum field 3001 優先度 (高, 低) on 1001.
func viewsStore(t *testing.T) *store.Store {
	t.Helper()
	isolateDirs(t)
	ctx := context.Background()
	st, err := openStore(t, ctx, filepath.Join(t.TempDir(), "store.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	ref := func(gid, name string) *asana.Ref { return &asana.Ref{GID: gid, Name: name} }
	must(st.SetMeGID(ctx, "4001"))
	must(st.UpsertUsers(ctx, []asana.User{{GID: "4001", Name: "Me"}, {GID: "4002", Name: "Partner"}}))
	must(st.UpsertProjects(ctx, "w1", []asana.Project{
		{GID: "1001", Name: "新居", Members: []asana.Ref{{GID: "4001"}}},
		{GID: "1002", Name: "実家", Members: []asana.Ref{{GID: "4001"}}},
	}, "4001"))
	for _, p := range []string{"1001", "1002"} {
		must(st.SetProjectTaskState(ctx, p, readmodel.TasksAll))
	}
	must(st.ReplaceSections(ctx, "1001", []asana.Section{{GID: "11", Name: "家具"}, {GID: "12", Name: "手続き"}}))
	prio := asana.CustomField{GID: "3001", Name: "優先度", ResourceSubtype: store.CFEnum, EnumOptions: []asana.EnumOption{{GID: "31", Name: "高"}, {GID: "32", Name: "低"}}}
	must(st.ReplaceProjectCustomFields(ctx, "1001", []asana.CustomFieldSetting{{CustomField: prio}}))
	in := func(sec string) []asana.Membership {
		return []asana.Membership{{Project: ref("1001", ""), Section: ref(sec, "")}}
	}
	value := func(o string) []asana.CustomField {
		f := prio
		f.EnumValue = &asana.EnumOption{GID: o}
		return []asana.CustomField{f}
	}
	must(st.UpsertTasks(ctx, []asana.Task{
		{GID: "501", Name: "ソファを買う", DueOn: "2026-11-20", Assignee: ref("4001", "Me"), Memberships: in("11"),
			Tags: []asana.Ref{{GID: "2001", Name: "急ぎ"}}, CustomFields: value("31")},
		{GID: "502", Name: "転居届を出す", DueOn: "2026-11-10", Assignee: ref("4001", "Me"), Memberships: in("12"),
			Tags: []asana.Ref{{GID: "2002", Name: "確認待ち"}}, CustomFields: value("32")},
		{GID: "503", Name: "ガスの契約", Assignee: ref("4002", "Partner"), Memberships: in("12"), CustomFields: value("31")},
		{GID: "601", Name: "片付け", Assignee: ref("4001", "Me"), Memberships: []asana.Membership{{Project: ref("1002", "")}}},
	}))
	return st
}

// viewsFile is a views.toml with vs in a temporary folder.
func viewsFile(t *testing.T, vs ...readmodel.SavedView) config.ViewFile {
	t.Helper()
	f := config.ViewFile{Path: filepath.Join(t.TempDir(), "views.toml")}
	if len(vs) > 0 {
		if err := f.SaveViews(vs); err != nil {
			t.Fatal(err)
		}
	}
	return f
}

// viewsHarness opens 新居 (1001) with the list focused.
func viewsHarness(t *testing.T, st *store.Store, f ViewFile) *harness {
	t.Helper()
	m := New(context.Background(), onStore(st, Deps{Now: func() time.Time { return testNow }, Views: f}))
	h := &harness{t: t, m: m}
	h.send(tea.WindowSizeMsg{Width: 140, Height: 30})
	h.run(m.Init())
	h.openProject("1001")
	return h
}

// openProject moves the sidebar to project and focuses the list.
func (h *harness) openProject(project string) {
	h.t.Helper()
	h.key("h", "g")
	for i := 0; i < len(h.m.scopes) && h.m.currentProject() != project; i++ {
		h.key("j")
	}
	if h.m.currentProject() != project {
		h.t.Fatalf("no project %s in %+v", project, h.m.scopes)
	}
	h.key("l")
}

func loadedViews(t *testing.T, f config.ViewFile) []readmodel.SavedView {
	t.Helper()
	vs, err := f.LoadViews()
	if err != nil {
		t.Fatal(err)
	}
	return vs
}

// Saving puts the state into views.toml by gid ("me" for me), and switching to the view
// puts all of it back (its grouping into ViewState too) with no * on its tab.
func TestViewSaveAndSwitch(t *testing.T) {
	st := viewsStore(t)
	f := viewsFile(t)
	h := viewsHarness(t, st, f)
	if h.m.headerHeight() != 1 || strings.Contains(h.screen(), "` ビュー") {
		t.Fatalf("a project without views has no tabs:\n%s", h.screen())
	}

	// the state: board, 期限切れ, #急ぎ & #確認待ち, 優先度=高, me, grouped by assignee › 優先度
	h.m.mode = viewBoard
	h.m.list.filter = filterOverdue
	h.m.list.tagFilters = []namedGID{{"2001", "急ぎ"}, {"2002", "確認待ち"}}
	h.m.list.tagsAll = true
	h.m.list.fieldFilters = []fieldFilter{{field: "3001", fieldName: "優先度", value: "高"}}
	h.m.list.assigneeFilters = []namedGID{{"4001", "自分"}}
	if err := st.SetGroupBy(context.Background(), "1001", "assignee,field:3001"); err != nil {
		t.Fatal(err)
	}
	h.run(h.m.loadTasks())

	h.key("`")
	if h.m.picker == nil || h.m.picker.kind != pickView {
		t.Fatalf("` did not list the views: %+v (status %q)", h.m.picker, h.m.status)
	}
	h.pickLabel("新しいビューとして保存")
	if h.m.prompt.mode != promptViewName {
		t.Fatalf("prompt %v", h.m.prompt.mode)
	}
	h.typeText("急ぎボード")
	h.key("enter")
	want := readmodel.SavedView{Project: "1001", Name: "急ぎボード", Mode: "board", Status: "overdue", Tags: []string{"2001", "2002"},
		TagMatch: "all", Fields: []string{"3001=高"}, Assignees: []string{"me"}, GroupBy: "assignee,field:3001"}
	if got := loadedViews(t, f); len(got) != 1 || !got[0].Same(want) || got[0].Name != want.Name || !slices.Equal(got[0].Assignees, []string{"me"}) {
		t.Fatalf("saved %+v, want %+v (status %q)", got, want, h.m.status)
	}
	if s := h.screen(); !strings.Contains(s, "[1 急ぎボード]") || h.m.headerHeight() != 2 {
		t.Fatalf("the saved view is the current tab:\n%s", s)
	}

	// another state, then 1: all of it back
	h.m.mode = viewList
	h.m.list.filter = filterOpen
	h.m.list.tagFilters, h.m.list.tagsAll, h.m.list.fieldFilters, h.m.list.assigneeFilters = nil, false, nil, nil
	if err := st.SetGroupBy(context.Background(), "1001", ""); err != nil {
		t.Fatal(err)
	}
	h.run(h.m.loadTasks())
	if s := h.screen(); !strings.Contains(s, "[1 急ぎボード*]") {
		t.Fatalf("a changed state has *:\n%s", s)
	}
	h.key("1")
	if h.m.mode != viewBoard || h.m.list.filter != filterOverdue || !h.m.list.tagsAll || len(h.m.list.tagFilters) != 2 ||
		len(h.m.list.fieldFilters) != 1 || len(h.m.list.assigneeFilters) != 1 || h.m.list.assigneeFilters[0].gid != "4001" {
		t.Fatalf("not put back: mode %v filter %v %+v", h.m.mode, h.m.list.filter, h.m.list)
	}
	if raw, _ := st.GroupBy(context.Background(), "1001"); raw != "assignee,field:3001" || h.m.list.grouping.Stored() != raw {
		t.Fatalf("grouping %q / %q", raw, h.m.list.grouping.Stored())
	}
	if s := h.screen(); !strings.Contains(s, "[1 急ぎボード]") || strings.Contains(s, "急ぎボード*") {
		t.Fatalf("no * right after switching:\n%s", s)
	}
	// T etc. add *; the same digit goes back
	h.m.list.tagFilters = h.m.list.tagFilters[:1]
	if _, dirty := h.m.activeView(); !dirty {
		t.Fatal("a change is not *")
	}
	h.key("1")
	if _, dirty := h.m.activeView(); dirty || len(h.m.list.tagFilters) != 2 {
		t.Fatalf("1 did not go back: %+v", h.m.list.tagFilters)
	}
}

// A view written with names and "me" by hand is put in as gids, and has no * then; of two
// views with the same content, one is current.
func TestViewNamesAndTwins(t *testing.T) {
	st := viewsStore(t)
	f := viewsFile(t,
		readmodel.SavedView{Project: "1001", Name: "名前で", Tags: []string{"急ぎ"}, Fields: []string{"優先度=高"}, Assignees: []string{"me", "Partner"}},
		readmodel.SavedView{Project: "1001", Name: "同じ", Tags: []string{"2001"}, Fields: []string{"3001=高"}, Assignees: []string{"4001", "4002"}},
	)
	h := viewsHarness(t, st, f)
	h.key("1")
	if got := gidsOf(h.m.list.tagFilters); !slices.Equal(got, []string{"2001"}) {
		t.Fatalf("tags %v (status %q)", got, h.m.status)
	}
	if got := gidsOf(h.m.list.assigneeFilters); !slices.Equal(got, []string{"4001", "4002"}) {
		t.Fatalf("assignees %v", got)
	}
	if i, dirty := h.m.activeView(); i != 0 || dirty {
		t.Fatalf("active %d dirty %v", i, dirty)
	}
	if s := h.screen(); strings.Count(s, "[") < 1 || !strings.Contains(s, "[1 名前で]") || strings.Contains(s, "[2 同じ]") {
		t.Fatalf("one current tab:\n%s", s)
	}
}

// A tag that is gone is left out and said; overwriting the view keeps it in the file.
func TestViewMissingTagKeptOnOverwrite(t *testing.T) {
	st := viewsStore(t)
	f := viewsFile(t, readmodel.SavedView{Project: "1001", Name: "急ぎ", Tags: []string{"2001", "9999"}, GroupBy: "assignee,field:3999"})
	h := viewsHarness(t, st, f)
	h.key("1")
	if got := gidsOf(h.m.list.tagFilters); !slices.Equal(got, []string{"2001"}) || !strings.Contains(h.m.status, "タグ 1 つ") {
		t.Fatalf("tags %v status %q", got, h.m.status)
	}
	h.chooseFilter(filterAll)
	h.key("`")
	h.pickLabel("上書き")
	vs := loadedViews(t, f)
	if len(vs) != 1 || !slices.Contains(vs[0].Tags, "9999") || vs[0].Status != "all" || vs[0].GroupBy != "assignee,field:3999" {
		t.Fatalf("after overwrite %+v (status %q)", vs, h.m.status)
	}
}

// Deleting asks which and then whether; いいえ keeps it, はい removes it without switching.
func TestViewDelete(t *testing.T) {
	st := viewsStore(t)
	f := viewsFile(t,
		readmodel.SavedView{Project: "1001", Name: "A", Mode: "board"},
		readmodel.SavedView{Project: "1001", Name: "B", Status: "all"},
	)
	h := viewsHarness(t, st, f)
	h.key("`")
	h.pickLabel("ビューを削除")
	h.pickLabel("2 B")
	h.pickLabel("やめる")
	if len(loadedViews(t, f)) != 2 {
		t.Fatal("やめる deleted")
	}
	h.key("`")
	h.pickLabel("ビューを削除")
	h.pickLabel("2 B")
	h.pickLabel("削除する")
	if vs := loadedViews(t, f); len(vs) != 1 || vs[0].Name != "A" {
		t.Fatalf("after delete %+v", vs)
	}
	if h.m.list.filter != filterOpen || h.m.mode != viewList {
		t.Fatal("deleting switched")
	}
}

// A views.toml that cannot be read: no tabs, ` says why, and nothing is written.
func TestViewBrokenFile(t *testing.T) {
	st := viewsStore(t)
	f := viewsFile(t)
	bad := "[[view]]\nproject = \"1001\"\nname = \"x\"\nunknown = 1\n"
	if err := os.WriteFile(f.Path, []byte(bad), 0o600); err != nil {
		t.Fatal(err)
	}
	h := viewsHarness(t, st, f)
	if h.m.headerHeight() != 1 {
		t.Fatal("tabs of a broken file")
	}
	h.key("`")
	if h.m.picker != nil || !strings.Contains(h.m.status, "ビューを読み込めませんでした") {
		t.Fatalf("picker %+v status %q", h.m.picker, h.m.status)
	}
	h.key("1")
	if !strings.Contains(h.m.status, "ビューを読み込めませんでした") {
		t.Fatalf("status %q", h.m.status)
	}
	if b, _ := os.ReadFile(f.Path); string(b) != bad {
		t.Fatalf("written: %q", b)
	}
}

// Digits: none, past the last, outside a project; a search is cleared by a digit; moving
// to another project puts nothing in.
func TestViewDigits(t *testing.T) {
	st := viewsStore(t)
	f := viewsFile(t)
	h := viewsHarness(t, st, f)
	h.key("1")
	if !strings.Contains(h.m.status, "ビューがありません") {
		t.Fatalf("status %q", h.m.status)
	}
	if err := f.SaveViews([]readmodel.SavedView{{Project: "1001", Name: "A", Status: "all"}}); err != nil {
		t.Fatal(err)
	}
	h.key("2") // read again: the CLI's view is there
	if !strings.Contains(h.m.status, "ビュー 2 はありません") {
		t.Fatalf("status %q", h.m.status)
	}
	h.key("/")
	h.typeText("ソファ")
	h.key("enter")
	if h.m.search.query == "" || h.m.viewTabsShown() {
		t.Fatal("search: no tabs")
	}
	h.key("1")
	if h.m.search.query != "" || h.m.list.filter != filterAll {
		t.Fatalf("query %q filter %v", h.m.search.query, h.m.list.filter)
	}
	h.m.list.filter = filterOpen
	h.openProject("1002")
	if h.m.list.filter != filterOpen {
		t.Fatal("moving put a view in")
	}
	h.key("h", "g", "l") // My Tasks
	h.key("1")
	if !strings.Contains(h.m.status, "プロジェクトで使えます") {
		t.Fatalf("status %q", h.m.status)
	}
}

// While a saved search is shown (its conditions are not a view's), ` offers no save nor
// overwrite, no view is current, and saving is refused without writing.
func TestViewNotSavedWithSavedSearch(t *testing.T) {
	st := viewsStore(t)
	f := viewsFile(t, readmodel.SavedView{Project: "1001", Name: "A"})
	h := viewsHarness(t, st, f)
	h.key("1")
	h.m.list.saved = &readmodel.SavedSearch{Name: "急ぎ", Tags: []string{"急ぎ"}}
	if i, _ := h.m.activeView(); i != -1 {
		t.Fatalf("current %d with a saved search", i)
	}
	h.key("`")
	if h.m.picker == nil {
		t.Fatalf("no list: %q", h.m.status)
	}
	for _, it := range h.m.picker.items {
		if it.value == viewItemSave || it.value == viewItemOverride {
			t.Fatalf("offered %+v", it)
		}
	}
	h.key("esc")
	if cmd := h.m.saveNewView("B"); cmd != nil || !strings.Contains(h.m.status, "保存した検索") {
		t.Fatalf("saved: status %q", h.m.status)
	}
	if vs := loadedViews(t, f); len(vs) != 1 {
		t.Fatalf("written %+v", vs)
	}
}

// What is opened while the views are read stays: the list of views (or a digit's switch)
// does not replace it.
func TestViewLoadDoesNotReplaceAnotherChooser(t *testing.T) {
	st := viewsStore(t)
	h := viewsHarness(t, st, viewsFile(t, readmodel.SavedView{Project: "1001", Name: "A", Status: "all"}))
	for _, then := range []viewsThen{viewsThenPicker, viewsThenDigit} {
		cmd := h.m.loadViews(then, 1)
		other := &picker{kind: pickFilter}
		h.m.picker = other
		h.run(cmd)
		if h.m.picker != other || h.m.list.filter != filterOpen {
			t.Fatalf("then %v: picker %+v filter %v", then, h.m.picker, h.m.list.filter)
		}
		h.m.picker = nil
	}
}

// The tabs' line fits the width: names cut at 12, and ‹ › around the current one.
func TestViewTabsWidth(t *testing.T) {
	st := viewsStore(t)
	var vs []readmodel.SavedView
	for _, n := range []string{"とても長い名前のビューその一", "B", "C", "D", "E", "F", "G", "H", "I", "J", "K"} {
		vs = append(vs, readmodel.SavedView{Project: "1001", Name: n, Status: "all", Mode: "board", Tags: []string{n}})
	}
	h := viewsHarness(t, st, viewsFile(t, vs...))
	if s := h.m.renderViewTabs(); !strings.Contains(s, "1 とても長い…") {
		t.Fatalf("not cut: %q", s)
	}
	h.send(tea.WindowSizeMsg{Width: 40, Height: 30})
	h.key("5")
	s := h.m.renderViewTabs()
	if w := ansi.StringWidth(s); w > 40 || !strings.Contains(s, "‹") || !strings.Contains(s, "›") || !strings.Contains(s, "5 E") {
		t.Fatalf("tabs at 40: %q", s)
	}
}
