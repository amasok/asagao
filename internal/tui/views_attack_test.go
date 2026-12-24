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
	h.overwriteChosen()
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
	h.overwriteChosen()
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
	h.overwriteChosen()
	v, _ := viewNamed(loadedViews(t, f), "自分")
	if !slices.Contains(v.Assignees, "me") {
		t.Fatalf("me lost: %+v (status %q)", v, h.m.status)
	}
}

// --- 2. the CLI changes the file between the question and the answer ---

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
	h.toViewFrame("A")
	h.key("enter")
	if err := (appViews(f)).Remove("1001", "A"); err != nil {
		t.Fatal(err)
	}
	h.key("y")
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
	h.toViewFrame("A")
	h.key("enter")
	if err := f.UpdateViews(func(vs []readmodel.SavedView) ([]readmodel.SavedView, error) {
		return append(vs, readmodel.SavedView{Project: "1001", Name: "C", Mode: "calendar"}), nil
	}); err != nil {
		t.Fatal(err)
	}
	h.key("y")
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
	h.toViewFrame("B")
	h.key("d")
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
	h.toViewFrame("")
	h.key("enter")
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
	if h.m.act == nil || h.m.act.show.frame == nil { // the name again, to change it
		t.Fatalf("the frame is closed (status %q)", h.m.status)
	}
	if f := h.m.act.show.frame; !f.naming || f.saving || f.name != "同名" || h.m.status == "" {
		t.Fatalf("frame %+v status %q", f, h.m.status)
	}
}

func TestAttackViewSave21st(t *testing.T) {
	t.Parallel()
	st := viewsStore(t)
	f := viewsFile(t)
	h := viewsHarness(t, st, f)
	h.toViewFrame("")
	h.key("enter")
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
	if h.m.act == nil || h.m.act.show.frame == nil || !h.m.act.show.frame.naming || h.m.act.show.frame.name != "21" {
		t.Fatalf("the name is not back: %+v status %q", h.m.act, h.m.status)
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
			h.key("v")
			if hasCtrlChar(strings.ReplaceAll(h.screen(), "\n", "")) {
				t.Fatalf("control characters in the window")
			}
			h.key("s")
			if h.m.act == nil || h.m.act.show.frame != nil || h.m.status == "" {
				t.Fatalf("window %+v status %q", h.m.act, h.m.status)
			}
			if hasCtrlChar(h.m.status) {
				t.Fatalf("control characters in status %q", h.m.status)
			}
			h.key("esc")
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

// --- 4. which view is said to be shown ---

func TestAttackViewTwinsOneShown(t *testing.T) {
	t.Parallel()
	st := viewsStore(t)
	same := readmodel.SavedView{Project: "1001", Mode: "board", Status: "all"}
	a, b, c := same, same, same
	a.Name, b.Name, c.Name = "A", "B", "C"
	h := viewsHarness(t, st, viewsFile(t, a, b, c))
	if s := h.m.headView(); s != "" {
		t.Fatalf("%q before anything", s)
	}
	h.key("2")
	if s := h.m.headView(); s != "2 B" {
		t.Fatalf("%q", s)
	}
	// the chosen one stays though the first twin is the same
	h.key("3")
	if s := h.m.headView(); s != "3 C" {
		t.Fatalf("%q", s)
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
		if s := h.m.headView(); !strings.HasPrefix(s, d+" ") || h.viewChanged() {
			t.Fatalf("after %s: %q", d, s)
		}
	}
	// f, v change it: *; the same digit goes back
	h.chooseFilter(filterAll)
	if s := h.m.headView(); s != "1 名前*" {
		t.Fatalf("no * after f: %q", s)
	}
	h.key("1")
	if h.viewChanged() {
		t.Fatalf("* after going back: %q", h.m.headView())
	}
	h.key("v", "v")
	if !h.viewChanged() {
		t.Fatalf("no * after v: %q", h.m.headView())
	}
	h.key("1")
	if h.viewChanged() {
		t.Fatalf("* after going back: %q", h.m.headView())
	}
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
	h.deleteViewNamed("B")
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
	h.deleteViewNamed("A")
	if raw, _ := st.GroupBy(ctx, "1001"); raw != "assignee" {
		t.Fatalf("grouping memory %q", raw)
	}
	if h.m.list.filter != filterAll {
		t.Fatal("state changed")
	}
	if len(loadedViews(t, f)) != 0 {
		t.Fatal("not deleted")
	}
	if s := h.m.headView(); s != "" {
		t.Fatalf("%q with no views", s)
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
	h.deleteViewNamed("A")
	if i, _ := h.m.activeView(); i != -1 {
		t.Fatalf("active %d after deleting the current view", i)
	}
	if s := h.m.headView(); s != "" {
		t.Fatalf("header %q", s)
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
	h.deleteViewNamed("A")
	if err := f.SaveViews([]readmodel.SavedView{{Project: "1001", Name: "A", Mode: "board"}}); err != nil {
		t.Fatal(err)
	}
	h.key("v") // (reads them again)
	h.key("esc")
	if len(h.m.viewsHere()) != 1 {
		t.Fatal("the new view is not read")
	}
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
		if owners["v"] != "show_as" {
			t.Errorf("mode %v: v is %q", mode, owners["v"])
		}
	}
	// the board's 0 and $, and { } are not views'
	h.m.mode = viewBoard
	for _, k := range []string{"0", "$", "{", "}"} {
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
	t.Run("window", func(t *testing.T) { // (1 is the list there)
		h := viewsHarness(t, st, f)
		h.key("v", "1")
		chosen(h, "window")
	})
	t.Run("picker", func(t *testing.T) {
		h := viewsHarness(t, st, f)
		h.key("v", "g", "1")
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
	t.Run("name", func(t *testing.T) {
		h := viewsHarness(t, st, f)
		h.toViewFrame("")
		h.key("enter", "1")
		chosen(h, "name")
		if got := h.m.act.show.frame.name; got != "1" {
			t.Fatalf("the digit did not reach the name: %q", got)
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
	if slices.ContainsFunc(h.m.available(), func(a action) bool { return a.id == "views" }) {
		t.Fatal("views offered in My Tasks")
	}
	if s := h.m.headView(); s != "" {
		t.Fatalf("%q in My Tasks", s)
	}
	h.key("1")
	if !strings.Contains(h.m.status, "プロジェクトで使えます") {
		t.Fatalf("status %q", h.m.status)
	}
	h.key("v", "s")
	if h.m.act == nil || h.m.act.show.frame != nil {
		t.Fatal("the frame in My Tasks")
	}
}

// --- 7. layout ---

// The views in the window of v are one line of it, the one chosen in brackets, and the
// header with its name is no wider than the screen.
func TestAttackViewNamesNeverWiderThanScreen(t *testing.T) {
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
					screenFits(t, h.screen(), w, 30, fmt.Sprintf("width %d view %d", w, d))
					h.key("v")
					h.m.act.show.view = d - 1
					s := ansi.Strip(h.m.viewsLabel(h.m.viewsHere(), true))
					if ansi.StringWidth(s) > w || strings.Contains(s, "\n") {
						t.Fatalf("width %d view %d: %d columns: %q", w, d, ansi.StringWidth(s), s)
					}
					if w >= 20 && !strings.Contains(s, fmt.Sprintf("[%d ", d)) {
						t.Fatalf("width %d: the view %d is not visible: %q", w, d, s)
					}
					screenFits(t, h.screen(), w, 30, fmt.Sprintf("width %d view %d: window", w, d))
					h.key("esc")
				}
			}
		})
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
				for _, extra := range []string{"", "?", "!", "space", "v"} {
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
	if got := h.m.viewsHere(); len(got) != 0 || h.m.headView() != "" {
		t.Fatalf("views of the old project: %+v", got)
	}
	for _, c := range cmds {
		h.run(c)
	}
	if got := h.m.viewsHere(); len(got) != 0 {
		t.Fatalf("views of 実家: %+v", got)
	}
}

func appViews(f ViewFile) app.Views { return app.Views{File: f} }
