package tui

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/amasok/asagao/internal/app"
	"github.com/amasok/asagao/internal/readmodel"
	"github.com/amasok/asagao/internal/store"
)

// attackHarness is viewsHarness with Deps changed by mut.
func attackHarness(t *testing.T, st *store.Store, f ViewFile, mut func(*Deps)) *harness {
	t.Helper()
	d := onStore(st, Deps{Now: func() time.Time { return testNow }, Views: f})
	if mut != nil {
		mut(&d)
	}
	m := New(context.Background(), d)
	h := &harness{t: t, m: m}
	h.send(tea.WindowSizeMsg{Width: 140, Height: 30})
	h.run(m.Init())
	h.openProject("1001")
	return h
}

func viewNamed(vs []readmodel.SavedView, name string) (readmodel.SavedView, bool) {
	for _, v := range vs {
		if v.Name == name {
			return v, true
		}
	}
	return readmodel.SavedView{}, false
}

func hasCtrlChar(s string) bool {
	return strings.ContainsFunc(s, func(r rune) bool { return r < 0x20 && r != '\n' || r == 0x7f })
}

// --- 1. overwriting keeps what could not be found ---

func TestAttackViewOverwriteKeepsMissingValues(t *testing.T) {
	t.Parallel()
	st := viewsStore(t)
	orig := readmodel.SavedView{Project: "1001", Name: "古い", Tags: []string{"2001", "9999", "消えたタグ"},
		Fields: []string{"3001=高", "8888=x", "知らない項目"}, Assignees: []string{"4002", "7777", "いない人"}, GroupBy: "assignee,field:3999"}
	f := viewsFile(t, orig)
	h := viewsHarness(t, st, f)
	h.key("1")
	if got := gidsOf(h.m.list.tagFilters); !slices.Equal(got, []string{"2001"}) {
		t.Fatalf("tags %v", got)
	}
	// unchanged grouping, changed filter
	h.chooseFilter(filterAll)
	h.key("`")
	h.pickLabel("上書き")
	v, _ := viewNamed(loadedViews(t, f), "古い")
	for _, want := range []string{"9999", "消えたタグ"} {
		if !slices.Contains(v.Tags, want) {
			t.Errorf("tag %q lost: %+v", want, v)
		}
	}
	for _, want := range []string{"8888=x", "知らない項目"} {
		if !slices.Contains(v.Fields, want) {
			t.Errorf("field %q lost: %+v", want, v)
		}
	}
	for _, want := range []string{"7777", "いない人"} {
		if !slices.Contains(v.Assignees, want) {
			t.Errorf("assignee %q lost: %+v", want, v)
		}
	}
	if v.GroupBy != "assignee,field:3999" || v.Status != "all" {
		t.Errorf("group_by %q status %q: %+v", v.GroupBy, v.Status, v)
	}
}

func TestAttackViewOverwriteChangedGroupingIsWritten(t *testing.T) {
	t.Parallel()
	st := viewsStore(t)
	f := viewsFile(t, readmodel.SavedView{Project: "1001", Name: "古い", GroupBy: "assignee,field:3999"})
	h := viewsHarness(t, st, f)
	h.key("1")
	if err := st.SetGroupBy(context.Background(), "1001", "field:3001"); err != nil {
		t.Fatal(err)
	}
	h.run(h.m.loadTasks())
	h.key("`")
	h.pickLabel("上書き")
	v, _ := viewNamed(loadedViews(t, f), "古い")
	if v.GroupBy != "field:3001" {
		t.Fatalf("group_by %q", v.GroupBy)
	}
}

// "me" that cannot be known (before the first sync) is not lost on overwrite.
func TestAttackViewOverwriteKeepsMeWhenUnknown(t *testing.T) {
	t.Parallel()
	st := viewsStore(t)
	if err := st.SetMeGID(context.Background(), ""); err != nil {
		t.Fatal(err)
	}
	f := viewsFile(t, readmodel.SavedView{Project: "1001", Name: "自分", Assignees: []string{"me"}})
	h := viewsHarness(t, st, f)
	h.key("1")
	if len(h.m.list.assigneeFilters) != 0 {
		t.Fatalf("me put in without a gid: %+v", h.m.list.assigneeFilters)
	}
	h.chooseFilter(filterAll)
	h.key("`")
	h.pickLabel("上書き")
	v, _ := viewNamed(loadedViews(t, f), "自分")
	if !slices.Contains(v.Assignees, "me") {
		t.Fatalf("me lost: %+v (status %q)", v, h.m.status)
	}
}

// --- 2. the CLI changes the file between the picker and the choice ---

func TestAttackViewOverwriteAfterCLIRemoved(t *testing.T) {
	t.Parallel()
	st := viewsStore(t)
	f := viewsFile(t,
		readmodel.SavedView{Project: "1001", Name: "A", Status: "all"},
		readmodel.SavedView{Project: "1001", Name: "B", Mode: "board"},
	)
	h := viewsHarness(t, st, f)
	h.key("1")
	h.chooseFilter(filterOverdue)
	h.key("`")
	if err := (appViews(f)).Remove("1001", "A"); err != nil {
		t.Fatal(err)
	}
	h.pickLabel("上書き")
	vs := loadedViews(t, f)
	if _, ok := viewNamed(vs, "A"); ok {
		t.Fatalf("overwrite remade the removed view: %+v", vs)
	}
	if _, ok := viewNamed(vs, "B"); !ok || len(vs) != 1 {
		t.Fatalf("other views touched: %+v", vs)
	}
	if !strings.Contains(h.m.status, "もうありません") {
		t.Fatalf("status %q", h.m.status)
	}
}

func TestAttackViewOverwriteAfterCLIChanged(t *testing.T) {
	t.Parallel()
	st := viewsStore(t)
	f := viewsFile(t, readmodel.SavedView{Project: "1001", Name: "A", Status: "all"})
	h := viewsHarness(t, st, f)
	h.key("1")
	h.chooseFilter(filterOverdue)
	h.key("`")
	if err := f.UpdateViews(func(vs []readmodel.SavedView) ([]readmodel.SavedView, error) {
		return append(vs, readmodel.SavedView{Project: "1001", Name: "C", Mode: "calendar"}), nil
	}); err != nil {
		t.Fatal(err)
	}
	h.pickLabel("上書き")
	vs := loadedViews(t, f)
	if _, ok := viewNamed(vs, "C"); !ok || len(vs) != 2 {
		t.Fatalf("the CLI's view was lost: %+v", vs)
	}
	if a, _ := viewNamed(vs, "A"); a.Status != "overdue" {
		t.Fatalf("A not overwritten: %+v", a)
	}
}

func TestAttackViewDeleteAfterCLIRemoved(t *testing.T) {
	t.Parallel()
	st := viewsStore(t)
	f := viewsFile(t,
		readmodel.SavedView{Project: "1001", Name: "A"},
		readmodel.SavedView{Project: "1001", Name: "B", Mode: "board"},
	)
	h := viewsHarness(t, st, f)
	h.key("`")
	h.pickLabel("ビューを削除")
	h.pickLabel("2 B")
	if err := (appViews(f)).Remove("1001", "B"); err != nil {
		t.Fatal(err)
	}
	h.pickLabel("削除する")
	vs := loadedViews(t, f)
	if len(vs) != 1 || vs[0].Name != "A" {
		t.Fatalf("after delete %+v", vs)
	}
	if !strings.Contains(h.m.status, "もうありません") {
		t.Fatalf("status %q", h.m.status)
	}
}

func TestAttackViewSaveNameTakenMeanwhile(t *testing.T) {
	t.Parallel()
	st := viewsStore(t)
	f := viewsFile(t)
	h := viewsHarness(t, st, f)
	h.key("`")
	h.pickLabel("新しいビューとして保存")
	h.typeText("同名")
	other := readmodel.SavedView{Project: "1001", Name: "同名", Mode: "calendar"}
	if err := f.SaveViews([]readmodel.SavedView{other}); err != nil {
		t.Fatal(err)
	}
	h.key("enter")
	vs := loadedViews(t, f)
	if len(vs) != 1 || vs[0].Mode != "calendar" {
		t.Fatalf("written over the CLI's view: %+v", vs)
	}
	if h.m.prompt.mode != promptViewName {
		t.Fatalf("prompt not back (mode %v, status %q)", h.m.prompt.mode, h.m.status)
	}
	if h.m.prompt.input.Value() != "同名" || h.m.status == "" {
		t.Fatalf("value %q status %q", h.m.prompt.input.Value(), h.m.status)
	}
}

func TestAttackViewSave21st(t *testing.T) {
	t.Parallel()
	st := viewsStore(t)
	f := viewsFile(t)
	h := viewsHarness(t, st, f)
	h.key("`")
	h.pickLabel("新しいビューとして保存")
	h.typeText("21")
	var vs []readmodel.SavedView
	for i := 0; i < 20; i++ {
		vs = append(vs, readmodel.SavedView{Project: "1001", Name: fmt.Sprintf("v%02d", i)})
	}
	if err := f.SaveViews(vs); err != nil {
		t.Fatal(err)
	}
	h.key("enter")
	if got := loadedViews(t, f); len(got) != 20 {
		t.Fatalf("%d views", len(got))
	}
	if h.m.prompt.mode != promptViewName {
		t.Fatalf("prompt not back: %v status %q", h.m.prompt.mode, h.m.status)
	}
}

// --- 3. a broken views.toml ---

func TestAttackViewBrokenFiles(t *testing.T) {
	t.Parallel()
	cases := map[string]string{
		"unknown key":  "[[view]]\nproject = \"1001\"\nname = \"x\"\nunknown = 1\n",
		"not toml":     "[[view\nname = ",
		"bad mode":     "[[view]]\nproject = \"1001\"\nname = \"x\"\nmode = \"\x1b[31mred\"\n",
		"bad group":    "[[view]]\nproject = \"1001\"\nname = \"x\"\ngroup_by = \"priority\"\n",
		"twice":        "[[view]]\nproject = \"1001\"\nname = \"x\"\n[[view]]\nproject = \"1001\"\nname = \"x\"\n",
		"esc in value": "[[view]]\nproject = \"1001\"\nname = \"\x1b[2Jx\"\n",
	}
	for name, content := range cases {
		t.Run(name, func(t *testing.T) {
			st := viewsStore(t)
			f := viewsFile(t)
			if err := os.WriteFile(f.Path, []byte(content), 0o600); err != nil {
				t.Fatal(err)
			}
			h := viewsHarness(t, st, f)
			if h.m.headerHeight() != 1 || h.m.viewTabsShown() {
				t.Fatal("tabs of a broken file")
			}
			h.key("`")
			if h.m.picker != nil || h.m.status == "" {
				t.Fatalf("picker %+v status %q", h.m.picker, h.m.status)
			}
			if hasCtrlChar(h.m.status) {
				t.Fatalf("control characters in status %q", h.m.status)
			}
			h.key("1")
			if hasCtrlChar(h.m.status) || !strings.Contains(h.m.status, "ビューを読み込めませんでした") {
				t.Fatalf("status %q", h.m.status)
			}
			if hasCtrlChar(strings.ReplaceAll(h.screen(), "\n", "")) {
				t.Fatalf("control characters on screen")
			}
			// saving, overwriting and deleting are refused
			if cmd := h.m.saveNewView("y"); cmd != nil {
				h.run(cmd)
			}
			if cmd := h.m.overwriteView("x"); cmd != nil {
				h.run(cmd)
			}
			if cmd := h.m.deleteView("x"); cmd != nil {
				h.run(cmd)
			}
			if b, _ := os.ReadFile(f.Path); !bytes.Equal(b, []byte(content)) {
				t.Fatalf("file changed: %q", b)
			}
		})
	}
}

// --- 4. which tab is lit ---

func litTabs(s string) int { return strings.Count(s, "[") }

func TestAttackViewTwinsOneLit(t *testing.T) {
	t.Parallel()
	st := viewsStore(t)
	same := readmodel.SavedView{Project: "1001", Mode: "board", Status: "all"}
	a, b, c := same, same, same
	a.Name, b.Name, c.Name = "A", "B", "C"
	h := viewsHarness(t, st, viewsFile(t, a, b, c))
	if n := litTabs(ansi.Strip(h.m.renderViewTabs())); n != 0 {
		t.Fatalf("lit before anything: %d", n)
	}
	h.key("2")
	tabs := ansi.Strip(h.m.renderViewTabs())
	if litTabs(tabs) != 1 || !strings.Contains(tabs, "[2 B]") {
		t.Fatalf("tabs %q", tabs)
	}
	// the chosen one stays lit though the first twin is the same
	h.key("3")
	if tabs = ansi.Strip(h.m.renderViewTabs()); litTabs(tabs) != 1 || !strings.Contains(tabs, "[3 C]") {
		t.Fatalf("tabs %q", tabs)
	}
}

func TestAttackViewNoStarRightAfterSwitchByNamesAndMe(t *testing.T) {
	t.Parallel()
	st := viewsStore(t)
	f := viewsFile(t,
		readmodel.SavedView{Project: "1001", Name: "名前", Tags: []string{"急ぎ", "確認待ち"}, TagMatch: "all", Fields: []string{"優先度=高"}, Assignees: []string{"me", "Partner"}, GroupBy: "assignee,field:3001"},
		readmodel.SavedView{Project: "1001", Name: "自分", Assignees: []string{"me"}},
	)
	h := viewsHarness(t, st, f)
	for _, d := range []string{"1", "2", "1"} {
		h.key(d)
		if tabs := ansi.Strip(h.m.renderViewTabs()); strings.Contains(tabs, "*") || litTabs(tabs) != 1 {
			t.Fatalf("after %s: %q", d, tabs)
		}
	}
	// f, v change it: *; the same digit goes back
	h.chooseFilter(filterAll)
	if tabs := ansi.Strip(h.m.renderViewTabs()); !strings.Contains(tabs, "1 名前*]") {
		t.Fatalf("no * after f: %q", tabs)
	}
	h.key("1")
	if tabs := ansi.Strip(h.m.renderViewTabs()); strings.Contains(tabs, "*") {
		t.Fatalf("* after going back: %q", tabs)
	}
	h.key("v")
	if tabs := ansi.Strip(h.m.renderViewTabs()); !strings.Contains(tabs, "*") {
		t.Fatalf("no * after v: %q", tabs)
	}
	h.key("1")
	if tabs := ansi.Strip(h.m.renderViewTabs()); strings.Contains(tabs, "*") {
		t.Fatalf("* after going back: %q", tabs)
	}
	h.key("|")
	if h.m.picker == nil {
		t.Fatal("no | picker")
	}
	h.key("esc")
	// tag order does not matter
	h.m.list.tagFilters = []namedGID{h.m.list.tagFilters[1], h.m.list.tagFilters[0]}
	if _, dirty := h.m.activeView(); dirty {
		t.Fatal("the order of tags is a change")
	}
}

// --- 5. deleting ---

func TestAttackViewDeleteKeepsStateAndGrouping(t *testing.T) {
	t.Parallel()
	st := viewsStore(t)
	f := viewsFile(t,
		readmodel.SavedView{Project: "1001", Name: "A", Status: "all", GroupBy: "assignee"},
		readmodel.SavedView{Project: "1001", Name: "B", Mode: "board", GroupBy: "field:3001"},
	)
	h := viewsHarness(t, st, f)
	h.key("1")
	ctx := context.Background()
	// delete the other one: grouping and state stay A's
	h.key("`")
	h.pickLabel("ビューを削除")
	h.pickLabel("2 B")
	h.pickLabel("削除する")
	if raw, _ := st.GroupBy(ctx, "1001"); raw != "assignee" {
		t.Fatalf("grouping memory %q", raw)
	}
	if h.m.list.filter != filterAll || h.m.mode != viewList {
		t.Fatal("state changed")
	}
	if i, dirty := h.m.activeView(); i != 0 || dirty {
		t.Fatalf("active %d dirty %v", i, dirty)
	}
	// delete the current one: nothing is lit, the state and the memory stay
	h.key("`")
	h.pickLabel("ビューを削除")
	h.pickLabel("1 A")
	h.pickLabel("削除する")
	if raw, _ := st.GroupBy(ctx, "1001"); raw != "assignee" {
		t.Fatalf("grouping memory %q", raw)
	}
	if h.m.list.filter != filterAll {
		t.Fatal("state changed")
	}
	if len(loadedViews(t, f)) != 0 {
		t.Fatal("not deleted")
	}
	if h.m.headerHeight() != 1 {
		t.Fatal("tabs with no views")
	}
}

func TestAttackViewDeleteCurrentLightsNothing(t *testing.T) {
	t.Parallel()
	st := viewsStore(t)
	f := viewsFile(t,
		readmodel.SavedView{Project: "1001", Name: "A", Status: "all"},
		readmodel.SavedView{Project: "1001", Name: "B", Mode: "board"},
	)
	h := viewsHarness(t, st, f)
	h.key("1")
	h.key("`")
	h.pickLabel("ビューを削除")
	h.pickLabel("1 A")
	h.pickLabel("削除する")
	if i, _ := h.m.activeView(); i != -1 {
		t.Fatalf("active %d after deleting the current view", i)
	}
	if tabs := ansi.Strip(h.m.renderViewTabs()); litTabs(tabs) != 0 {
		t.Fatalf("tabs %q", tabs)
	}
}

// A deleted view is forgotten as the chosen one: a view of the same name that comes later
// is not "the view last chosen" (it would show * for a state it was never put into).
func TestAttackViewDeletedChoiceForgotten(t *testing.T) {
	t.Parallel()
	st := viewsStore(t)
	f := viewsFile(t, readmodel.SavedView{Project: "1001", Name: "A", Status: "all"})
	h := viewsHarness(t, st, f)
	h.key("1")
	h.key("`")
	h.pickLabel("ビューを削除")
	h.pickLabel("1 A")
	h.pickLabel("削除する")
	if err := f.SaveViews([]readmodel.SavedView{{Project: "1001", Name: "A", Mode: "board"}}); err != nil {
		t.Fatal(err)
	}
	h.key("`")
	h.key("esc")
	if i, _ := h.m.activeView(); i != -1 {
		t.Fatalf("a new view of the deleted one's name is current: %d", i)
	}
}

// --- 6. keys ---

func TestAttackViewKeysNoClash(t *testing.T) {
	t.Parallel()
	st := viewsStore(t)
	h := viewsHarness(t, st, viewsFile(t, readmodel.SavedView{Project: "1001", Name: "A"}))
	for _, mode := range []viewMode{viewList, viewBoard, viewTimeline, viewCalendar} {
		h.m.mode = mode
		owners := map[string]string{}
		for _, a := range h.m.available() {
			for _, s := range a.shortcut {
				if len(s) == 1 && '1' <= s[0] && s[0] <= '9' {
					t.Errorf("mode %v: action %q has the digit %q", mode, a.id, s)
				}
				if o, dup := owners[s]; dup {
					t.Errorf("mode %v: %q is %s and %s", mode, s, o, a.id)
				}
				owners[s] = a.id
			}
		}
		if owners["`"] != "views" {
			t.Errorf("mode %v: ` is %q", mode, owners["`"])
		}
	}
	// the board's 0 and $, and { } \ are not views'
	h.m.mode = viewBoard
	for _, k := range []string{"0", "$", "{", "}", "\\"} {
		before := h.m.vw.chosen
		h.key(k)
		if len(before) != 0 || len(h.m.vw.chosen) != 0 {
			t.Errorf("%q chose a view", k)
		}
	}
}

func TestAttackViewDigitBoundDifferentlyWins(t *testing.T) {
	t.Parallel()
	st := viewsStore(t)
	f := viewsFile(t, readmodel.SavedView{Project: "1001", Name: "A", Status: "all"})
	h := attackHarness(t, st, f, func(d *Deps) { d.KeyBindings = map[string][]string{"collapse_all": {"1"}} })
	h.key("1")
	if len(h.m.vw.chosen) != 0 || h.m.list.filter != filterOpen {
		t.Fatalf("1 chose the view though [keys] bound it: %+v", h.m.vw.chosen)
	}
	h.key("2") // not bound: view 2 does not exist
	if !strings.Contains(h.m.status, "ビュー 2 はありません") {
		t.Fatalf("status %q", h.m.status)
	}
}

func TestAttackViewDigitsInOtherPanes(t *testing.T) {
	t.Parallel()
	st := viewsStore(t)
	f := viewsFile(t, readmodel.SavedView{Project: "1001", Name: "A", Status: "all"})
	chosen := func(h *harness, what string) {
		t.Helper()
		if len(h.m.vw.chosen) != 0 || h.m.list.filter != filterOpen {
			t.Fatalf("%s: a digit chose a view", what)
		}
	}
	t.Run("sidebar", func(t *testing.T) {
		h := viewsHarness(t, st, f)
		h.key("h", "1")
		chosen(h, "sidebar")
	})
	t.Run("detail", func(t *testing.T) {
		h := viewsHarness(t, st, f)
		h.key("enter", "1")
		chosen(h, "detail")
	})
	t.Run("picker", func(t *testing.T) {
		h := viewsHarness(t, st, f)
		h.key("`", "1")
		chosen(h, "picker")
	})
	t.Run("search input", func(t *testing.T) {
		h := viewsHarness(t, st, f)
		h.key("/", "1")
		chosen(h, "search")
		if h.m.search.input.Value() != "1" {
			t.Fatalf("the digit did not reach the input: %q", h.m.search.input.Value())
		}
	})
	t.Run("prompt", func(t *testing.T) {
		h := viewsHarness(t, st, f)
		h.key("`")
		h.pickLabel("新しいビューとして保存")
		h.key("1")
		chosen(h, "prompt")
		if h.m.prompt.input.Value() != "1" {
			t.Fatalf("the digit did not reach the prompt: %q", h.m.prompt.input.Value())
		}
	})
	t.Run("help", func(t *testing.T) {
		h := viewsHarness(t, st, f)
		h.key("?", "1")
		chosen(h, "help")
	})
}

func TestAttackViewNotInMyTasks(t *testing.T) {
	t.Parallel()
	st := viewsStore(t)
	h := viewsHarness(t, st, viewsFile(t, readmodel.SavedView{Project: "1001", Name: "A"}))
	h.key("h", "g", "l") // My Tasks
	if h.m.viewsReady() {
		t.Fatal("views ready in My Tasks")
	}
	if a, ok := mustAvailable(h.m, "`"); ok {
		t.Fatalf("` in the menu in My Tasks: %+v", a.id)
	}
	if h.m.headerHeight() != 1 {
		t.Fatal("tabs in My Tasks")
	}
	h.key("1")
	if !strings.Contains(h.m.status, "プロジェクトで使えます") {
		t.Fatalf("status %q", h.m.status)
	}
	h.m.status = ""
	h.key("`")
	if h.m.picker != nil {
		t.Fatal("picker in My Tasks")
	}
}

// --- 7. layout ---

func TestAttackViewTabsNeverWiderThanScreen(t *testing.T) {
	t.Parallel()
	var vs []readmodel.SavedView
	names := []string{"とても長い名前のビューその一", "B", "日本語の名前", "D", "EEEEEEEEEEEEEEEEEEEE", "F", "G", "H", "I", "J", "K", "L"}
	for _, n := range names {
		vs = append(vs, readmodel.SavedView{Project: "1001", Name: n, Status: "all", Tags: []string{n}})
	}
	const step, run = 3, 8 * 3 // every third width, eight widths a subtest
	for from := 8; from <= 150; from += run {
		t.Run(fmt.Sprint("from ", from), func(t *testing.T) {
			t.Parallel()
			h := viewsHarness(t, viewsStore(t), viewsFile(t, vs...))
			for w := from; w < from+run && w <= 150; w += step {
				h.send(tea.WindowSizeMsg{Width: w, Height: 30})
				for d := 1; d <= 9; d++ {
					h.key(fmt.Sprint(d))
					s := ansi.Strip(h.m.renderViewTabs())
					if ansi.StringWidth(s) > w || strings.Contains(s, "\n") {
						t.Fatalf("width %d digit %d: %d columns: %q", w, d, ansi.StringWidth(s), s)
					}
					if w >= 20 && !strings.Contains(s, fmt.Sprintf("[%d ", d)) {
						t.Fatalf("width %d: the lit tab %d is not visible: %q", w, d, s)
					}
				}
			}
		})
	}
}

func TestAttackViewTabsHintAndArrows(t *testing.T) {
	t.Parallel()
	st := viewsStore(t)
	h := viewsHarness(t, st, viewsFile(t,
		readmodel.SavedView{Project: "1001", Name: "A", Status: "all"},
		readmodel.SavedView{Project: "1001", Name: "B", Mode: "board"}))
	if s := ansi.Strip(h.m.renderViewTabs()); !strings.Contains(s, "` ビュー") || strings.ContainsAny(s, "‹›") {
		t.Fatalf("wide: %q", s)
	}
	// tabs fit, the hint does not
	h.send(tea.WindowSizeMsg{Width: 16, Height: 30})
	if s := ansi.Strip(h.m.renderViewTabs()); strings.Contains(s, "ビュー") || ansi.StringWidth(s) > 16 || !strings.Contains(s, "1 A") || !strings.Contains(s, "2 B") {
		t.Fatalf("narrow: %q", s)
	}
}

func TestAttackViewHeaderHeightWithoutViews(t *testing.T) {
	t.Parallel()
	st := viewsStore(t)
	h := viewsHarness(t, st, viewsFile(t, readmodel.SavedView{Project: "1002", Name: "実家のビュー"}))
	if h.m.headerHeight() != 1 || h.m.renderViewTabs() != "" {
		t.Fatal("tabs in a project without views")
	}
	before := len(strings.Split(h.screen(), "\n"))
	if before != 30 {
		t.Fatalf("lines %d", before)
	}
	h.openProject("1002")
	if h.m.headerHeight() != 2 {
		t.Fatal("no tabs in 実家")
	}
	if n := len(strings.Split(h.screen(), "\n")); n != 30 {
		t.Fatalf("lines with tabs %d", n)
	}
}

func TestAttackViewScreensFitHeight(t *testing.T) {
	t.Parallel()
	for _, size := range [][2]int{{140, 30}, {80, 20}, {60, 14}, {40, 12}} {
		w, hgt := size[0], size[1]
		for _, mode := range []viewMode{viewList, viewBoard, viewTimeline, viewCalendar} {
			t.Run(fmt.Sprintf("%dx%d mode %v", w, hgt, mode), func(t *testing.T) {
				t.Parallel()
				st := viewsStore(t)
				f := viewsFile(t, readmodel.SavedView{Project: "1001", Name: "A", Status: "all"}, readmodel.SavedView{Project: "1001", Name: "B", Mode: "board"})
				for _, extra := range []string{"", "?", "!", "space", "`"} {
					name := fmt.Sprintf("%dx%d mode %v %q", w, hgt, mode, extra)
					h := viewsHarness(t, st, f)
					h.send(tea.WindowSizeMsg{Width: w, Height: hgt})
					h.m.mode = mode
					h.run(h.m.loadTasks())
					switch extra {
					case "space":
						h.key("space")
					case "":
					default:
						h.key(extra)
					}
					if h.m.headerHeight() != 2 && extra == "" {
						t.Fatalf("%s: no tabs", name)
					}
					screenFits(t, h.screen(), w, hgt, name)
				}
			})
		}
	}
}

// --- 8. moving between projects ---

func TestAttackViewMovingKeepsFilters(t *testing.T) {
	t.Parallel()
	st := viewsStore(t)
	f := viewsFile(t,
		readmodel.SavedView{Project: "1001", Name: "A", Status: "all", Mode: "board", Tags: []string{"2001"}},
		readmodel.SavedView{Project: "1002", Name: "実家のビュー", Status: "overdue"})
	h := viewsHarness(t, st, f)
	h.key("1")
	h.openProject("1002")
	if h.m.list.filter != filterAll || h.m.mode != viewBoard || len(h.m.list.tagFilters) != 1 {
		t.Fatalf("moving changed the state: %v %v %+v", h.m.list.filter, h.m.mode, h.m.list.tagFilters)
	}
	if got := h.m.viewsHere(); len(got) != 1 || got[0].saved.Name != "実家のビュー" {
		t.Fatalf("views of 1002: %+v", got)
	}
	// 1001's "A" is not the chosen one of 1002
	if i, _ := h.m.activeView(); i != -1 {
		t.Fatalf("active %d", i)
	}
}

func TestAttackViewLoadedAfterMovingIsDropped(t *testing.T) {
	t.Parallel()
	st := viewsStore(t)
	f := viewsFile(t,
		readmodel.SavedView{Project: "1001", Name: "新居のビュー", Status: "all"})
	h := viewsHarness(t, st, f)
	stale := h.m.loadViews(viewsThenDigit, 1) // for 新居
	// move on without running anything
	h.key("h")
	var cmds []tea.Cmd
	for i := range h.m.scopes {
		if h.m.scopes[i].project == "1002" {
			cmds = append(cmds, h.m.moveScope(i-h.m.scopeCursor))
		}
	}
	if h.m.currentProject() != "1002" {
		t.Fatal("no 1002")
	}
	// the old read comes back now
	msg := stale()
	h.send(msg)
	if h.m.list.filter != filterOpen || len(h.m.vw.chosen) != 0 {
		t.Fatalf("the old project's view was put into 実家: filter %v chosen %v", h.m.list.filter, h.m.vw.chosen)
	}
	if got := h.m.viewsHere(); len(got) != 0 || h.m.viewTabsShown() {
		t.Fatalf("tabs of the old project: %+v", got)
	}
	for _, c := range cmds {
		h.run(c)
	}
	if got := h.m.viewsHere(); len(got) != 0 {
		t.Fatalf("views of 実家: %+v", got)
	}
}

func appViews(f ViewFile) app.Views { return app.Views{File: f} }
