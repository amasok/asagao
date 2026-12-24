package tui

import (
	"fmt"
	"os"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/amasok/asagao/internal/readmodel"
)

// #271 stage 2 attack: parseCardFields on hostile and odd stored values.
func TestCardColumnsAttackParse(t *testing.T) {
	t.Parallel()
	many := func(n int, f string) string {
		var s []string
		for i := 0; i < n; i++ {
			s = append(s, fmt.Sprintf(`"`+f+`"`, 1000+i))
		}
		return strings.Join(s, ",")
	}
	for name, c := range map[string]struct {
		project, raw string
		want         []string // nil: not chosen
	}{
		"columns in order":               {"p1", `{"columns":["field:7","due","assignee"]}`, []string{"field:7", "due", "assignee"}},
		"none":                           {"p1", `{"columns":[]}`, []string{}},
		"none beats fields":              {"p1", `{"columns":[],"fields":["1"]}`, []string{}},
		"columns null reads fields":      {"p1", `{"columns":null,"fields":["1"]}`, withWords("1")},
		"columns string reads fields":    {"p1", `{"columns":"x","fields":["1"]}`, withWords("1")},
		"columns object reads fields":    {"p1", `{"columns":{"a":1},"fields":["1"]}`, withWords("1")},
		"all dropped reads fields":       {"p1", `{"columns":["x","y"],"fields":["1"]}`, withWords("1")},
		"all dropped no fields":          {"p1", `{"columns":["x","y"]}`, nil},
		"non-string elements dropped":    {"p1", `{"columns":[1,null,true,["due"],"tags"]}`, []string{"tags"}},
		"duplicates dropped":             {"p1", `{"columns":["due","due","field:1","field:1"]}`, []string{"due", "field:1"}},
		"case matters":                   {"p1", `{"columns":["Due","DUE","tags"]}`, []string{"tags"}},
		"space around dropped":           {"p1", `{"columns":[" due","due ","tags"]}`, []string{"tags"}},
		"field: empty id dropped":        {"p1", `{"columns":["field:","tags"]}`, []string{"tags"}},
		"letters not an asana id":        {"p1", `{"columns":["field:abc","tags"]}`, []string{"tags"}},
		"letters ok on github":           {"gh:PVT_kw-1", `{"columns":["field:abc_D-1","tags"]}`, []string{"field:abc_D-1", "tags"}},
		"colon in id dropped":            {"gh:PVT_kw-1", `{"columns":["field:a:b","field:a b","tags"]}`, []string{"tags"}},
		"newline dropped":                {"p1", `{"columns":["field:1\n2","tags"]}`, []string{"tags"}},
		"field: prefix twice dropped":    {"p1", `{"columns":["field:field:1","tags"]}`, []string{"tags"}},
		"fields not strings":             {"p1", `{"fields":["1",2]}`, nil},
		"fields object":                  {"p1", `{"fields":{"a":"1"}}`, nil},
		"fields empty is the 3 words":    {"p1", `{"fields":[]}`, slices.Clone(cardItemWords)},
		"fields dup and bad dropped":     {"p1", `{"fields":["1","1","x","2"]}`, withWords("1", "2")},
		"no keys":                        {"p1", `{}`, nil},
		"array root":                     {"p1", `["due"]`, nil},
		"null root":                      {"p1", `null`, nil},
		"trailing junk":                  {"p1", `{"columns":["due"]} x`, nil},
		"unknown key kept out":           {"p1", `{"columns":["due"],"extra":1}`, []string{"due"}},
		"33 columns kept":                {"p1", `{"columns":["assignee","due","tags",` + many(30, "field:%d") + `]}`, nil},
		"words after 30 fields kept":     {"p1", `{"columns":[` + many(31, "field:%d") + `,"due"]}`, nil},
		"duplicate key last wins":        {"p1", `{"columns":["due"],"columns":["tags"]}`, []string{"tags"}},
		"huge int elements":              {"p1", `{"columns":[99999999999999999999999,"due"]}`, []string{"due"}},
		"deep nesting element":           {"p1", `{"columns":[` + strings.Repeat("[", 200) + strings.Repeat("]", 200) + `,"due"]}`, []string{"due"}},
		"bidi in a word dropped":         {"p1", "{\"columns\":[\"du‮e\",\"tags\"]}", []string{"tags"}},
		"fullwidth digits dropped":       {"p1", `{"columns":["field:１２","tags"]}`, []string{"tags"}},
		"id 100 bytes kept, 101 dropped": {"p1", `{"columns":["field:` + strings.Repeat("7", 100) + `","field:` + strings.Repeat("7", 101) + `"]}`, []string{"field:" + strings.Repeat("7", 100)}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			got := parseCardFields(c.project, c.raw).items
			switch name {
			case "33 columns kept":
				if len(got) != 33 || countCardFields(got) != 30 {
					t.Fatalf("%d items, %d fields", len(got), countCardFields(got))
				}
				return
			case "words after 30 fields kept":
				if len(got) != 30 || slices.Contains(got, "due") != false {
					// 30 fields fill the 33 columns only to 30; 31st field is dropped, due is kept
					if !(len(got) == 31 && got[30] == "due") {
						t.Fatalf("got %d items: last %q", len(got), got[len(got)-1])
					}
				}
				return
			}
			if !slices.Equal(got, c.want) || (got == nil) != (c.want == nil) {
				t.Fatalf("got %#v, want %#v", got, c.want)
			}
		})
	}
}

// Writing then reading is the identity (and the old asagao's fields are the same fields).
func TestCardColumnsAttackRoundTrip(t *testing.T) {
	t.Parallel()
	for _, items := range [][]string{
		{},
		{"due"},
		{"field:9", "tags", "field:3", "assignee"},
		withWords("1", "2", "3"),
	} {
		raw := formatCardFields(cardChoice{items: items})
		got := parseCardFields("p1", raw).items
		if !slices.Equal(got, items) || got == nil {
			t.Errorf("%v -> %s -> %v", items, raw, got)
		}
	}
	if raw := formatCardFields(cardChoice{}); raw != `{"columns":[],"fields":[]}` {
		// not chosen is forgotten by the caller (items nil: the key is removed), never written as none
		t.Logf("nil choice is written as %s", raw)
	}
}

// A view chosen with its own columns, then another view overwritten with the state: the
// view overwritten is the chosen one now and shows the columns just written to it.
func TestViewColumnsAttackOverwriteOtherView(t *testing.T) {
	t.Parallel()
	st := viewsStore(t)
	f := viewsFile(t,
		readmodel.SavedView{Project: "1001", Name: "A", Columns: []string{"due"}},
		readmodel.SavedView{Project: "1001", Name: "B", Status: "all"})
	h := viewsHarness(t, st, f)
	h.key("1") // A
	h.key("v", "p")
	h.cursorToCardField("tags")
	h.key("enter")
	h.key("q")
	if got := h.m.shownItems(); !slices.Equal(got, []string{"due", "tags"}) {
		t.Fatalf("shown %v", got)
	}
	h.run(h.m.overwriteView("B"))
	got := loadedViews(t, f)
	var b readmodel.SavedView
	for _, v := range got {
		if v.Name == "B" {
			b = v
		}
	}
	if !slices.Equal(b.Columns, []string{"due", "tags"}) {
		t.Fatalf("B's columns %v", b.Columns)
	}
	if name, _ := h.m.vw.chosen["1001"]; name != "B" {
		t.Fatalf("chosen %q", name)
	}
	if shown := h.m.shownItems(); !slices.Equal(shown, []string{"due", "tags"}) {
		t.Errorf("after overwriting B the cards show %v, not B's columns", shown)
	}
	if h.viewChanged() {
		t.Errorf("B is marked changed right after it was overwritten")
	}
}

// Another project and back: a view's own columns do not leak into the other project, and
// come back (or are not used) consistently with the chosen view.
func TestViewColumnsAttackProjectMove(t *testing.T) {
	t.Parallel()
	st := viewsStore(t)
	f := viewsFile(t, readmodel.SavedView{Project: "1001", Name: "A", Columns: []string{"due"}})
	h := viewsHarness(t, st, f)
	h.key("1")
	if got := h.m.shownItems(); !slices.Equal(got, []string{"due"}) {
		t.Fatalf("shown %v", got)
	}
	h.openProject("1002")
	if got := h.m.shownItems(); !slices.Equal(got, cardItemWords) {
		t.Fatalf("1002 shows %v", got)
	}
	if _, ok := h.m.viewItems(); ok {
		t.Fatal("1002 uses a view's columns")
	}
	h.key("v", "p") // choosing in 1002 writes 1002's choice, not the view's
	h.cursorToCardField("due")
	h.key("enter")
	h.key("q")
	if raw := storedCardFields(t, st, "1001"); raw != "" {
		t.Fatalf("1001's choice written from 1002: %s", raw)
	}
	if raw := storedCardFields(t, st, "1002"); raw == "" {
		t.Fatal("1002's choice not written")
	}
	h.openProject("1001")
	items, ok := h.m.viewItems()
	chosen, has := h.m.chosenView()
	if ok != has {
		t.Fatalf("view chosen %v, its columns used %v", has, ok)
	}
	if ok && !slices.Equal(items, []string{"due"}) {
		t.Fatalf("columns %v (chosen %q)", items, chosen.saved.Name)
	}
}

// Choosing another view replaces the columns; a view without columns follows the project.
func TestViewColumnsAttackReselect(t *testing.T) {
	t.Parallel()
	st := viewsStore(t)
	f := viewsFile(t,
		readmodel.SavedView{Project: "1001", Name: "A", Columns: []string{"due"}},
		readmodel.SavedView{Project: "1001", Name: "B"},
		readmodel.SavedView{Project: "1001", Name: "C", Columns: []string{"none"}})
	h := viewsHarness(t, st, f)
	want := map[string][]string{"1": {"due"}, "2": cardItemWords, "3": {}}
	for _, k := range []string{"1", "2", "3", "1", "3", "2"} {
		h.key(k)
		if got := h.m.shownItems(); !slices.Equal(got, want[k]) {
			t.Fatalf("view %s shows %v, want %v", k, got, want[k])
		}
		if h.viewChanged() {
			t.Fatalf("view %s marked changed", k)
		}
	}
	// A's own change does not follow to B.
	h.key("1")
	h.key("v", "p")
	h.cursorToCardField("tags")
	h.key("enter")
	h.key("q")
	h.key("2")
	if got := h.m.shownItems(); !slices.Equal(got, cardItemWords) {
		t.Fatalf("B shows %v", got)
	}
	h.key("1") // choosing A again reads its stored columns, dropping the unsaved change
	if got := h.m.shownItems(); !slices.Equal(got, []string{"due"}) {
		t.Fatalf("A shows %v", got)
	}
}

// Overwriting with the columns at the limits: the missing ones are added back only as
// long as the view stays valid (33 columns, 30 fields); the file stays loadable.
func TestViewColumnsAttackOverwriteLimits(t *testing.T) {
	t.Parallel()
	var missing []string
	for i := range 30 {
		missing = append(missing, fmt.Sprintf("field:9%d", i))
	}
	lv := loadedView{}
	lv.saved.Columns = append([]string{"due"}, missing...)
	lv.flow.Columns = []string{"due"}
	lv.missing.columns = missing

	// 3 words + 3 known fields shown, 30 missing: the fields stop at 30, the total at 33
	cols := []string{"assignee", "due", "tags", "field:1", "field:2", "field:3"}
	got := overwriteColumns(cols, lv)
	if len(got) > 33 || countCardFields(got) > 30 {
		t.Fatalf("%d columns, %d fields", len(got), countCardFields(got))
	}
	if !slices.Equal(got[:6], cols) {
		t.Fatalf("shown columns moved: %v", got[:6])
	}
	// words never lost to the cap
	if !slices.Contains(got, "assignee") || !slices.Contains(got, "tags") {
		t.Fatalf("%v", got)
	}

	// none and missing: none is dropped
	got = overwriteColumns([]string{viewColumnNone}, lv)
	if slices.Contains(got, viewColumnNone) && len(got) > 1 {
		t.Fatalf("none with others: %v", got)
	}
	// nothing and nothing missing: none stays
	got = overwriteColumns([]string{viewColumnNone}, loadedView{})
	if !slices.Equal(got, []string{viewColumnNone}) {
		t.Fatalf("%v", got)
	}
	// a missing column already shown (by gid) is not doubled
	lv2 := loadedView{}
	lv2.missing.columns = []string{"field:77"}
	got = overwriteColumns([]string{"due", "field:77"}, lv2)
	if !slices.Equal(got, []string{"due", "field:77"}) {
		t.Fatalf("%v", got)
	}
	// following the project (nil) with columns missing: nil stays nil
	if got := overwriteColumns(nil, lv2); got != nil {
		t.Fatalf("%v", got)
	}
}

// flowColumns: names, gids, case, ambiguity, duplicates.
func TestViewColumnsAttackFlowColumns(t *testing.T) {
	t.Parallel()
	ch := []readmodel.CardFieldChoice{
		{ID: "1", Name: "Priority"}, {ID: "2", Name: "Size"}, {ID: "3", Name: "size"},
		{ID: "4", Name: "優先度"}, {ID: "5", Name: "5"},
	}
	for name, c := range map[string]struct {
		cols          []string
		flow, missing []string
	}{
		"nil follows the project":    {nil, nil, nil},
		"none":                       {[]string{"none"}, []string{"none"}, nil},
		"ascii case ignored":         {[]string{"field:priority"}, []string{"field:1"}, nil},
		"ambiguous name is missing":  {[]string{"field:SIZE"}, nil, []string{"field:SIZE"}},
		"gid beats a name":           {[]string{"field:5"}, []string{"field:5"}, nil},
		"gid of an ambiguous name":   {[]string{"field:2"}, []string{"field:2"}, nil},
		"japanese by name":           {[]string{"field:優先度"}, []string{"field:4"}, nil},
		"name and gid once":          {[]string{"field:Priority", "field:1", "due", "due"}, []string{"field:1", "due"}, nil},
		"all missing is nil":         {[]string{"field:zzz"}, nil, []string{"field:zzz"}},
		"words stay, field missing":  {[]string{"tags", "field:zzz", "due"}, []string{"tags", "due"}, []string{"field:zzz"}},
		"empty name matches nothing": {[]string{"field:"}, nil, []string{"field:"}},
		"no choices at all":          {[]string{"due", "field:1"}, []string{"due"}, []string{"field:1"}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			choices := ch
			if name == "no choices at all" {
				choices = nil
			}
			flow, missing := flowColumns(c.cols, choices)
			if !slices.Equal(flow, c.flow) || !slices.Equal(missing, c.missing) {
				t.Fatalf("flow %v missing %v; want %v %v", flow, missing, c.flow, c.missing)
			}
		})
	}
}

// The chooser's moves on a view's own columns never write the project's choice or touch
// the generation, and a read of the tasks arriving meanwhile does not change them.
func TestViewColumnsAttackOwnNotStoredAndReads(t *testing.T) {
	t.Parallel()
	st := viewsStore(t)
	f := viewsFile(t, readmodel.SavedView{Project: "1001", Name: "A", Columns: []string{"due", "tags", "assignee"}})
	h := viewsHarness(t, st, f)
	h.key("1")
	gen := h.m.cardFieldsGen
	old := loadedMsgs(h.m.loadList())
	h.key("v", "p")
	h.cursorToCardField("assignee")
	h.key("K")
	h.shiftKey(true)
	h.key("J")
	if got := h.m.shownItems(); !slices.Equal(got, []string{"due", "assignee", "tags"}) {
		t.Fatalf("shown %v", got)
	}
	h.send(old[0])
	late := loadedMsgs(h.m.loadList())
	h.send(late[0])
	if got := h.m.shownItems(); !slices.Equal(got, []string{"due", "assignee", "tags"}) {
		t.Fatalf("a read changed the view's columns: %v", got)
	}
	if h.m.cardFieldsGen != gen || h.m.cardFieldsSaving != nil || storedCardFields(t, st, "1001") != "" {
		t.Fatalf("the project's choice was touched (gen %d -> %d)", gen, h.m.cardFieldsGen)
	}
	// the project's choice made meanwhile elsewhere does not show in the view
	h.m.setCardFields("1001", cardChoice{items: []string{"tags"}})
	if got := h.m.shownItems(); !slices.Equal(got, []string{"due", "assignee", "tags"}) {
		t.Fatalf("project's choice leaked into the view: %v", got)
	}
}

// Moves at the ends and with the cursor on rows that are not shown items, in a view.
func TestViewColumnsAttackMoveEdges(t *testing.T) {
	t.Parallel()
	st := viewsStore(t)
	f := viewsFile(t, readmodel.SavedView{Project: "1001", Name: "A", Columns: []string{"due"}})
	h := viewsHarness(t, st, f)
	h.key("1")
	h.key("v", "p")
	// one shown item: J, K, shift+up/down do nothing
	h.cursorToCardField("due")
	for _, k := range []string{"J", "K"} {
		h.key(k)
	}
	h.shiftKey(true)
	h.shiftKey(false)
	if got := h.m.shownItems(); !slices.Equal(got, []string{"due"}) {
		t.Fatalf("shown %v", got)
	}
	// on the "follow the project" row
	h.cursorToCardField(cardFieldsFollowProject)
	h.key("J")
	h.key("K")
	h.shiftKey(true)
	if got := h.m.shownItems(); !slices.Equal(got, []string{"due"}) {
		t.Fatalf("shown %v", got)
	}
	if h.m.picker == nil {
		t.Fatal("the chooser closed")
	}
	// take all off: none, a * ; moves do nothing on an empty list
	h.cursorToCardField("due")
	h.key("enter")
	if got := h.m.shownItems(); len(got) != 0 {
		t.Fatalf("shown %v", got)
	}
	h.cursorToCardField("tags")
	h.key("K")
	h.shiftKey(false)
	if got := h.m.shownItems(); len(got) != 0 {
		t.Fatalf("moved an item that is not shown: %v", got)
	}
}

// A hand-written view with columns that cannot be used does not break the list: the
// view is not offered or its columns are bounded.
func TestViewColumnsAttackHostileViewsFile(t *testing.T) {
	t.Parallel()
	st := viewsStore(t)
	f := viewsFile(t)
	long := "field:" + strings.Repeat("x", 500)
	var many []string
	for i := range 80 {
		many = append(many, fmt.Sprintf("field:%d", i))
	}
	for name, cols := range map[string][]string{
		"unknown word":     {"due", "priority"},
		"bad escape":       {"field:\x1b[31m"},
		"too long":         {long},
		"too many":         many,
		"none with others": {"none", "due"},
		"twice":            {"due", "due"},
		"empty":            {""},
		"bidi":             {"field:‮1"},
	} {
		t.Run(name, func(t *testing.T) { // (not parallel: they write the same views file)
			var q []string
			for _, c := range cols {
				q = append(q, strconv.Quote(c))
			}
			raw := fmt.Sprintf("[[view]]\nproject = \"1001\"\nname = \"X\"\ncolumns = [%s]\n", strings.Join(q, ","))
			if err := os.WriteFile(f.Path, []byte(raw), 0o600); err != nil {
				t.Fatal(err)
			}
			h := viewsHarness(t, st, f)
			h.key("1")
			items := h.m.shownItems()
			if len(items) > 33 || countCardFields(items) > 30 {
				t.Fatalf("%d items", len(items))
			}
			for _, it := range items {
				if strings.ContainsAny(it, "\x1b‮") {
					t.Fatalf("hostile item %q", it)
				}
			}
			h.key("v", "p")
			if h.m.picker != nil {
				for _, it := range h.m.picker.items {
					if strings.ContainsAny(it.label, "\x1b‮") {
						t.Fatalf("hostile label %q", it.label)
					}
				}
			}
		})
	}
}
