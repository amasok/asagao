package tui

import (
	"context"
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
)

// outline is the list's rows as "<indent>name" for headers ("▸" when collapsed) and
// "<indent>gid" for tasks, to compare the shape of two levels of grouping.
func (h *harness) outline() []string {
	var out []string
	for _, r := range h.m.list.rows {
		switch {
		case r.task != nil:
			out = append(out, r.indent()+r.task.GID)
		case r.isHeader() && !r.note:
			mark := ""
			if r.collapsed {
				mark = "▸"
			}
			out = append(out, r.indent()+mark+r.header)
		}
	}
	return out
}

func (h *harness) pickerLabelHints() []string {
	var out []string
	for _, it := range h.m.picker.items {
		out = append(out, it.label+"|"+it.hint)
	}
	return out
}

// | chooses two levels: the second step offers 分けない and the axes but the first one, a
// read-only field shown but not choosable; esc leaves the grouping as it was.
func TestGroupByTwoStepsChooser(t *testing.T) {
	st := groupingStore(t)
	h := projectHarness(t, st, nil)
	h.key("v", "g")
	if h.m.picker.title != "グループ分け（1 段目）" {
		t.Fatalf("title %q", h.m.picker.title)
	}
	h.pickLabel("担当者")
	if !h.titled(tGroupByTitle2) {
		t.Fatalf("no second step: %+v", h.m.picker)
	}
	if !strings.Contains(h.m.picker.title, "担当者 の中を") {
		t.Fatalf("title %q", h.m.picker.title)
	}
	want := []string{"分けない|", "セクション|", "フィールド: 作業ステータス|", "フィールド: 承認|読み取り専用のため選べません"}
	if got := h.pickerLabelHints(); !slices.Equal(got, want) || h.m.picker.cursor != 0 {
		t.Fatalf("second step = %q cursor %d, want %q at 0", got, h.m.picker.cursor, want)
	}
	h.key("esc")
	if raw, _ := st.GroupBy(context.Background(), "p1"); raw != "" || h.m.list.grouping.First().Kind != groupSection {
		t.Fatalf("esc changed the grouping: %q %+v", raw, h.m.list.grouping)
	}

	h.chooseGroups("担当者", "承認") // read-only: refused, nothing stored
	if raw, _ := st.GroupBy(context.Background(), "p1"); raw != "" || !strings.Contains(h.m.status, "読み取り専用") {
		t.Fatalf("a read-only second level was stored: %q, status %q", raw, h.m.status)
	}

	h.chooseGroups("担当者", "作業ステータス")
	if raw, _ := st.GroupBy(context.Background(), "p1"); raw != "assignee,field:cf" {
		t.Fatalf("stored %q", raw)
	}
	if !h.m.list.grouping.Nested() || !strings.Contains(h.m.status, "担当者 › 作業ステータス") {
		t.Fatalf("grouping %+v status %q", h.m.list.grouping, h.m.status)
	}
	if s := h.screen(); !strings.Contains(s, "担当者 › 作業ステータスで分ける") {
		t.Fatalf("status line:\n%s", s)
	}

	// again: 現在 on the first, then on the second; 分けない makes one level
	h.key("v", "g")
	if it := h.m.picker.items[h.m.picker.cursor]; it.label != "担当者" || !strings.Contains(it.hint, "現在") {
		t.Fatalf("first step cursor on %+v", it)
	}
	h.key("enter")
	if it := h.m.picker.items[h.m.picker.cursor]; it.label != "フィールド: 作業ステータス" || !strings.Contains(it.hint, "現在") {
		t.Fatalf("second step cursor on %+v", it)
	}
	h.pickLabel("分けない")
	if raw, _ := st.GroupBy(context.Background(), "p1"); raw != "assignee" || h.m.list.grouping.Nested() {
		t.Fatalf("分けない: stored %q, %+v", raw, h.m.list.grouping)
	}

	// another first than now: the cursor on 分けない, no 現在
	h.key("v", "g")
	h.pickLabel("セクション")
	if got := h.pickerLabelHints(); h.m.picker.cursor != 0 || slices.ContainsFunc(got, func(s string) bool { return strings.Contains(s, "現在") }) {
		t.Fatalf("second step after another first: %q cursor %d", got, h.m.picker.cursor)
	}
	if slices.Contains(h.pickerLabelHints(), "セクション|") {
		t.Fatalf("the first axis offered again: %q", h.pickerLabelHints())
	}
}

// A local project has one step only (its sections).
func TestGroupByLocalProjectOneStep(t *testing.T) {
	st := fixtureStore(t)
	assigneeDesk(t, st)
	h := deskHarness(t, st, 140, 30)
	h.openDeskProject("調べもの")
	h.run(h.m.openGroupByPicker())
	if !h.choosing("セクション") {
		t.Fatalf("no chooser: %+v (%s)", h.m.picker, h.m.status)
	}
	h.key("enter")
	if h.m.picker != nil || !strings.Contains(h.m.status, "「セクション」でグループ分けします") {
		t.Fatalf("the choice should be set at once: picker %+v status %q", h.m.picker, h.m.status)
	}
}

// Two levels: a parent header, its children indented by 2, their tasks by 4; a child is made
// of its parent's tasks only; the cursor starts on a task; the status line; read again from
// the store.
func TestGroupByNestedRows(t *testing.T) {
	st := groupingStore(t)
	if err := st.SetGroupBy(context.Background(), "p1", "assignee,field:cf"); err != nil {
		t.Fatal(err)
	}
	h := projectHarness(t, st, nil)
	want := []string{"Me", "  未着手", "    t1", "  進行中", "    t2", "  完了", "    t3", "Partner", "  未設定", "    t4"}
	if got := h.outline(); !slices.Equal(got, want) {
		t.Fatalf("outline = %q, want %q", got, want)
	}
	if h.selected() != "t1" {
		t.Fatalf("the cursor should start on the first task, on %d (%q)", h.m.list.cursor, h.selected())
	}
	s := h.screen()
	for _, w := range []string{"担当者 › 作業ステータスで分ける", "▾ Me", "  ▾ 未着手", "    ┃ ☐"} { // (the item's bar after the indent, Issue #290)
		if !strings.Contains(s, w) {
			t.Fatalf("screen missing %q:\n%s", w, s)
		}
	}
	// the parent header is a stop for the cursor; a child header (open) is not
	h.key("k")
	if h.m.list.cursor != 0 || !h.m.list.rows[0].parent {
		t.Fatalf("k from the first task should stop on the parent header: %d", h.m.list.cursor)
	}
	h.key("j")
	if h.selected() != "t1" {
		t.Fatalf("j should skip the open child header: %q", h.selected())
	}

	// the timeline: the same rows, indented as the list
	h.key("v", "3")
	if !h.m.timelineActive() {
		t.Fatal("not on the timeline")
	}
	if s := h.screen(); !strings.Contains(s, "  ▾ 未着手") || !strings.Contains(s, "    ソファを買う") {
		t.Fatalf("timeline:\n%s", s)
	}
	h.key("v", "1")

	// section as the second: the parent's tasks only
	if err := st.SetGroupBy(context.Background(), "p1", "assignee,section"); err != nil {
		t.Fatal(err)
	}
	h.run(h.m.loadTasks())
	want = []string{"Me", "  家具", "    t1", "  手続き", "    t2", "    t3", "Partner", "  手続き", "    t4"}
	if got := h.outline(); !slices.Equal(got, want) {
		t.Fatalf("assignee,section outline = %q, want %q", got, want)
	}
	// sections first: the status line still says it
	if err := st.SetGroupBy(context.Background(), "p1", "section,assignee"); err != nil {
		t.Fatal(err)
	}
	h.run(h.m.loadTasks())
	if s := h.screen(); !strings.Contains(s, "セクション › 担当者で分ける") {
		t.Fatalf("section,assignee status line:\n%s", s)
	}
}

// One level looks as before: no indent, no parent stop, no › in the status line.
func TestGroupByOneLevelUnchanged(t *testing.T) {
	st := groupingStore(t)
	h := projectHarness(t, st, nil)
	h.chooseGroup("担当者")
	for _, r := range h.m.list.rows {
		if r.level != 0 || r.parent {
			t.Fatalf("one level row %+v", r)
		}
	}
	if s := h.screen(); !strings.Contains(s, "担当者で分ける") || strings.Contains(s, "› 担当者") || strings.Contains(s, "担当者 ›") {
		t.Fatalf("status line:\n%s", s)
	}
	h.chooseGroup("セクション")
	if s := h.screen(); strings.Contains(s, "担当者で分ける") {
		t.Fatalf("by sections no status:\n%s", s)
	}
}

// - / _ / + with two levels (design 3.2), and the keys kept in the store.
func TestGroupByNestedCollapse(t *testing.T) {
	st := groupingStore(t)
	ctx := context.Background()
	h := projectHarness(t, st, nil)
	// a parent collapsed with one level stays collapsed with two (the same key)
	h.chooseGroup("担当者")
	h.m.selectInList("t1")
	h.key("-")
	h.chooseGroups("担当者", "作業ステータス")
	if got := h.outline(); !slices.Equal(got, []string{"▸Me", "Partner", "  未設定", "    t4"}) {
		t.Fatalf("after the regroup: %q", got)
	}
	h.key("_") // an open child under an open parent: children
	if got := h.outline(); !slices.Equal(got, []string{"▸Me", "Partner", "  ▸未設定"}) {
		t.Fatalf("_ once: %q", got)
	}
	h.key("_") // no open child: parents
	if got := h.outline(); !slices.Equal(got, []string{"▸Me", "▸Partner"}) {
		t.Fatalf("_ twice: %q", got)
	}
	h.key("+")
	if got := h.outline(); len(got) != 10 {
		t.Fatalf("+ should open all: %q", got)
	}

	// - on a task: its child group; on the collapsed child header: open it
	h.m.selectInList("t2")
	h.key("-")
	if got := h.outline(); !slices.Equal(got[:6], []string{"Me", "  未着手", "    t1", "  ▸進行中", "  完了", "    t3"}) {
		t.Fatalf("- on t2: %q", got)
	}
	raw, _ := st.CollapsedGroups(ctx, "p1")
	if !strings.Contains(raw, "|") {
		t.Fatalf("the child's key should be <parent>|<child>: %s", raw)
	}
	if r := h.m.list.rows[h.m.list.cursor]; r.header != "進行中" {
		t.Fatalf("cursor on %+v", r)
	}
	h.key("-")
	if got := h.outline(); len(got) != 10 {
		t.Fatalf("- on the child header should open it: %q", got)
	}
	// - on the parent header: collapse / open it, the children as they were
	h.m.selectInList("t3")
	h.key("-") // 完了 collapsed
	h.m.list.cursor = 0
	h.key("-")
	if got := h.outline(); got[0] != "▸Me" || slices.Contains(got, "    t1") {
		t.Fatalf("- on the parent: %q", got)
	}
	h.m.list.cursor = 0
	h.key("-")
	if got := h.outline(); !slices.Contains(got, "  ▸完了") || !slices.Contains(got, "    t1") {
		t.Fatalf("opening the parent should keep its children as they were: %q", got)
	}

	// kept in the store: a new TUI shows the same
	h2 := projectHarness(t, st, nil)
	if got, want := h2.outline(), h.outline(); !slices.Equal(got, want) {
		t.Fatalf("after a restart %q, want %q", got, want)
	}
}

// The board uses the first level only.
func TestGroupByNestedBoard(t *testing.T) {
	st := groupingStore(t)
	if err := st.SetGroupBy(context.Background(), "p1", "assignee,field:cf"); err != nil {
		t.Fatal(err)
	}
	h := projectHarness(t, st, nil)
	h.key("v", "v")
	if got := h.columns(); !slices.Equal(got, []string{"Me ***", "Partner *", "未割り当て "}) { // (as with one level)
		t.Fatalf("columns = %v", got)
	}
	if s := h.screen(); !strings.Contains(s, "担当者で分ける") || strings.Contains(s, "› 作業ステータスで分ける") {
		t.Fatalf("board status line:\n%s", s)
	}
}

// Scrolled below a parent header, the list pins it on the top line, and the cursor stays
// on screen.
func TestGroupByNestedStickyParent(t *testing.T) {
	st := groupingStore(t)
	if err := st.SetGroupBy(context.Background(), "p1", "assignee,field:cf"); err != nil {
		t.Fatal(err)
	}
	h := projectHarness(t, st, nil)
	h.send(tea.WindowSizeMsg{Width: 140, Height: 8}) // 3 rows of the list
	h.m.selectInList("t3")
	lines := h.m.listLines(60, h.m.listHeight())
	if len(lines) == 0 || !strings.Contains(ansi.Strip(lines[0]), "Me") {
		t.Fatalf("the parent header should be pinned: %q", lines)
	}
	if !strings.Contains(ansi.Strip(strings.Join(lines, "\n")), "電気の契約") {
		t.Fatalf("the cursor's task should be shown: %q", lines)
	}
	if len(lines) > h.m.listHeight() {
		t.Fatalf("%d lines for a height of %d", len(lines), h.m.listHeight())
	}
	h.m.selectInList("t1")
	if lines := h.m.listLines(60, h.m.listHeight()); strings.Count(ansi.Strip(strings.Join(lines, "\n")), "▾ Me") != 1 { // (@Me is the assignee's column)
		t.Fatalf("at the top the header is not pinned again: %q", lines)
	}
}
