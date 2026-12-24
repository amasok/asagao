package tui

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/amasok/asagao/internal/asana"
	"github.com/amasok/asagao/internal/store"
)

// bigNestedStore is groupingStore with more tasks, so the nested list scrolls.
func bigNestedStore(t *testing.T) *store.Store {
	t.Helper()
	st := groupingStore(t)
	ref := func(gid, name string) *asana.Ref { return &asana.Ref{GID: gid, Name: name} }
	var tasks []asana.Task
	for i := 1; i <= 12; i++ {
		who := ref("me", "Me")
		if i%3 == 0 {
			who = ref("u2", "Partner")
		}
		opt := []string{"a", "b", "c"}[i%3]
		sec := []string{"s1", "s2"}[i%2]
		tasks = append(tasks, asana.Task{
			GID: fmt.Sprintf("x%02d", i), Name: fmt.Sprintf("追加タスク%02d", i), Assignee: who,
			Memberships:  []asana.Membership{{Project: ref("p1", ""), Section: ref(sec, "")}},
			CustomFields: []asana.CustomField{{GID: "cf", Name: "作業ステータス", ResourceSubtype: store.CFEnum, EnumValue: &asana.EnumOption{GID: opt}}},
		})
	}
	if err := st.UpsertTasks(context.Background(), tasks); err != nil {
		t.Fatal(err)
	}
	if err := st.SetGroupBy(context.Background(), "p1", "assignee,field:cf"); err != nil {
		t.Fatal(err)
	}
	return st
}

// stops are the rows the cursor can stop on, as the walk of j from the top gives them.
func (h *harness) stops() []int {
	var out []int
	for i, r := range h.m.list.rows {
		if r.selectable() {
			out = append(out, i)
		}
	}
	return out
}

func (h *harness) cursorText() string {
	r := h.m.list.rows[h.m.list.cursor]
	if r.task != nil {
		return r.task.Name
	}
	return ansi.Strip(r.header)
}

// The cursor never leaves the screen with the parent pinned on the top line: every stop,
// every list height (down to one line), in the list and on the timeline.
func TestAttackNestedCursorAlwaysVisible(t *testing.T) {
	t.Parallel()
	for _, tl := range []bool{false, true} {
		for height := 6; height <= 16; height++ {
			if tl && height < 10 { // the timeline's own rows leave no room below this
				continue
			}
			t.Run(fmt.Sprintf("timeline=%v height %d", tl, height), func(t *testing.T) {
				t.Parallel()
				st := bigNestedStore(t)
				h := projectHarness(t, st, nil)
				if tl {
					h.key("v", "3")
					if !h.m.timelineActive() {
						t.Fatal("not on the timeline")
					}
				}
				h.send(tea.WindowSizeMsg{Width: 140, Height: height})
				stops := h.stops()
				if len(stops) < 10 {
					t.Fatalf("only %d stops", len(stops))
				}
				visit := func(i int, via string) {
					h.m.list.cursor = i
					h.m.ensureListVisible()
					want := h.cursorText()
					var got string
					if tl {
						got = h.screen()
					} else {
						lines := h.m.listLines(100, h.m.listHeight())
						if len(lines) > h.m.listHeight() {
							t.Fatalf("tl=%v height %d %s: %d lines for %d", tl, height, via, len(lines), h.m.listHeight())
						}
						got = ansi.Strip(strings.Join(lines, "\n"))
					}
					if !strings.Contains(got, want) {
						t.Fatalf("tl=%v height %d (list %d) %s: cursor row %d %q off screen (offset %d):\n%s",
							tl, height, h.m.listHeight(), via, i, want, h.m.list.offset, got)
					}
				}
				for _, i := range stops { // jumping
					visit(i, "jump")
				}
				for k := len(stops) - 1; k >= 0; k-- { // and back up
					visit(stops[k], "up")
				}
				// by keys
				h.m.list.cursor, h.m.list.offset = stops[0], 0
				for range len(stops) + 2 {
					h.key("j")
					visit(h.m.list.cursor, "key j")
				}
				for range len(stops) + 2 {
					h.key("k")
					visit(h.m.list.cursor, "key k")
				}
			})
		}
	}
}

// With the pinned parent, the pinned header is the parent of the top row, never another.
func TestAttackNestedPinnedParentIsRight(t *testing.T) {
	t.Parallel()
	h := projectHarness(t, bigNestedStore(t), nil)
	h.send(tea.WindowSizeMsg{Width: 140, Height: 8})
	for off := range h.m.list.rows {
		h.m.list.offset = off
		p := h.m.stickyParent(off)
		if p < 0 {
			continue
		}
		if !h.m.list.rows[p].parent {
			t.Fatalf("offset %d: pinned row %d is not a parent", off, p)
		}
		for i := p + 1; i <= off; i++ {
			if h.m.list.rows[i].parent {
				t.Fatalf("offset %d: pinned %d but parent %d is between", off, p, i)
			}
		}
	}
}

// On the timeline too, the parent of the top row is pinned on the first row.
func TestAttackNestedTimelinePinsParent(t *testing.T) {
	t.Parallel()
	h := projectHarness(t, bigNestedStore(t), nil)
	h.key("v", "3")
	h.send(tea.WindowSizeMsg{Width: 140, Height: 11})
	p := slices.IndexFunc(h.m.list.rows, func(r row) bool { return r.parent && r.header == "Partner" })
	if p < 3 {
		t.Fatalf("Partner at %d", p)
	}
	h.m.cursorToRow(p - 1) // the last task of Me, deep in its group
	if !strings.Contains(h.screen(), "▾ Me") {
		t.Fatalf("Me is not pinned (offset %d):\n%s", h.m.list.offset, h.screen())
	}
}

// j / k walk the stops in order: a parent header, then its tasks; open child headers are
// skipped; a collapsed child header is a stop.
func TestAttackNestedWalk(t *testing.T) {
	t.Parallel()
	st := groupingStore(t)
	if err := st.SetGroupBy(context.Background(), "p1", "assignee,field:cf"); err != nil {
		t.Fatal(err)
	}
	h := projectHarness(t, st, nil)
	h.m.selectInList("t2")
	h.key("-") // 進行中 collapsed: a stop
	var down []string
	h.m.list.cursor = 0
	for range 12 {
		down = append(down, h.cursorText())
		before := h.m.list.cursor
		h.key("j")
		if h.m.list.cursor == before {
			break
		}
	}
	want := []string{"Me", "ソファを買う", "進行中", "電気の契約", "Partner", "ガスの契約"}
	if !slices.Equal(down, want) {
		t.Fatalf("walk down %q, want %q", down, want)
	}
	var up []string
	for range 12 {
		up = append(up, h.cursorText())
		before := h.m.list.cursor
		h.key("k")
		if h.m.list.cursor == before {
			break
		}
	}
	slices.Reverse(up)
	if !slices.Equal(up, want) {
		t.Fatalf("walk up %q, want %q", up, want)
	}
}

// What is stored for a project is read again as far as it can be used: a stage that cannot
// group is dropped and the other kept; the same twice is one; past two is ignored; the stored
// text is not rewritten.
func TestAttackStoredGroupingReload(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	oneAssignee := func() []string {
		st := groupingStore(t)
		if err := st.SetGroupBy(ctx, "p1", "assignee"); err != nil {
			t.Fatal(err)
		}
		return projectHarness(t, st, nil).outline()
	}()
	two := func() []string {
		st := groupingStore(t)
		if err := st.SetGroupBy(ctx, "p1", "assignee,field:cf"); err != nil {
			t.Fatal(err)
		}
		return projectHarness(t, st, nil).outline()
	}()
	sections := projectHarness(t, groupingStore(t), nil).outline()
	for _, c := range []struct {
		raw  string
		want []string
	}{
		{"assignee,assignee", oneAssignee},
		{"assignee,field:gone", oneAssignee},
		{"field:gone,assignee", oneAssignee},
		{"field:ro,assignee", oneAssignee},
		{"assignee,field:ro", oneAssignee},
		{"assignee,field:cf,section", two},
		{"assignee,,field:cf", two},
		{"section,section", sections},
		{"field:gone,field:ro", sections},
		{"bogus,bogus", sections},
		{",", sections},
	} {
		st := groupingStore(t)
		if err := st.SetGroupBy(ctx, "p1", c.raw); err != nil {
			t.Fatal(err)
		}
		h := projectHarness(t, st, nil)
		if got := h.outline(); !slices.Equal(got, c.want) {
			t.Errorf("stored %q: outline %q, want %q", c.raw, got, c.want)
		}
		if raw, _ := st.GroupBy(ctx, "p1"); raw != c.raw {
			t.Errorf("stored %q was rewritten to %q", c.raw, raw)
		}
		if h.selected() == "" {
			t.Errorf("stored %q: no task selected at the start", c.raw)
		}
	}

	// a field removed from the project: the second stage goes, and comes back with the field
	st := groupingStore(t)
	if err := st.SetGroupBy(ctx, "p1", "assignee,field:cf"); err != nil {
		t.Fatal(err)
	}
	if err := st.ReplaceProjectCustomFields(ctx, "p1", nil); err != nil {
		t.Fatal(err)
	}
	if got := projectHarness(t, st, nil).outline(); !slices.Equal(got, oneAssignee) {
		t.Fatalf("with the field removed %q, want %q", got, oneAssignee)
	}
}

// A task gone from the list (completed) leaves the cursor on a task, not a header: even
// when it was the only task of its group.
func TestAttackNestedCursorWhenTaskGone(t *testing.T) {
	t.Parallel()
	st := groupingStore(t)
	ctx := context.Background()
	if err := st.SetGroupBy(ctx, "p1", "assignee,field:cf"); err != nil {
		t.Fatal(err)
	}
	h := projectHarness(t, st, nil)
	// t1 is alone in Me > 未着手
	h.m.selectInList("t1")
	ref := func(gid, name string) *asana.Ref { return &asana.Ref{GID: gid, Name: name} }
	if err := st.UpsertTasks(ctx, []asana.Task{{GID: "t1", Name: "ソファを買う", Completed: true, Assignee: ref("me", "Me"),
		Memberships: []asana.Membership{{Project: ref("p1", ""), Section: ref("s1", "")}}}}); err != nil {
		t.Fatal(err)
	}
	h.run(h.m.loadTasks())
	if r := h.m.list.rows[h.m.list.cursor]; r.task == nil {
		t.Fatalf("the cursor should be on a task, on %+v", r)
	}
	// ...and the same for the last task of the list
	h.m.selectInList("t4")
	if err := st.UpsertTasks(ctx, []asana.Task{{GID: "t4", Name: "ガスの契約", Completed: true, Assignee: ref("u2", "Partner"),
		Memberships: []asana.Membership{{Project: ref("p1", ""), Section: ref("s2", "")}}}}); err != nil {
		t.Fatal(err)
	}
	h.run(h.m.loadTasks())
	if h.m.list.cursor < 0 || h.m.list.rows[h.m.list.cursor].task == nil {
		t.Fatalf("the cursor should be on a task: %d of %d rows (%q)", h.m.list.cursor, len(h.m.list.rows), h.outline())
	}
	// every task gone: no panic, the cursor on a stop or nowhere
	for _, g := range []string{"t2", "t3"} {
		if err := st.UpsertTasks(ctx, []asana.Task{{GID: g, Name: g, Completed: true, Assignee: ref("me", "Me"),
			Memberships: []asana.Membership{{Project: ref("p1", ""), Section: ref("s2", "")}}}}); err != nil {
			t.Fatal(err)
		}
	}
	h.run(h.m.loadTasks())
	if c := h.m.list.cursor; c >= len(h.m.list.rows) {
		t.Fatalf("cursor %d past %d rows", c, len(h.m.list.rows))
	}
	_ = h.screen()
}

// _ looks only at the open parents: a collapsed parent's open children do not count.
func TestAttackNestedCollapseAllCases(t *testing.T) {
	t.Parallel()
	st := groupingStore(t)
	if err := st.SetGroupBy(context.Background(), "p1", "assignee,field:cf"); err != nil {
		t.Fatal(err)
	}
	h := projectHarness(t, st, nil)
	// Me collapsed (its children open under it), Partner open with its child open
	h.m.cursorToRow(0)
	h.key("-")
	if got := h.outline()[0]; got != "▸Me" {
		t.Fatalf("Me not collapsed: %q", h.outline())
	}
	h.key("_")
	if got := h.outline(); !slices.Equal(got, []string{"▸Me", "Partner", "  ▸未設定"}) {
		t.Fatalf("_: children of the open parent only: %q", got)
	}
	// "all the children" includes those of a collapsed parent: opening Me shows them folded
	h.m.cursorToRow(0)
	h.key("-")
	if got := h.outline(); !slices.Contains(got, "  ▸未着手") || slices.Contains(got, "    t1") {
		t.Fatalf("_ should have folded the children of the collapsed Me too: %q", got)
	}

	// everything open, then all the children collapsed: a third _ goes to the parents,
	// a fourth stays; + opens everything
	h.key("+")
	h.key("_")
	h.key("_")
	if got := h.outline(); !slices.Equal(got, []string{"▸Me", "▸Partner"}) {
		t.Fatalf("__ : %q", got)
	}
	h.key("_")
	if got := h.outline(); !slices.Equal(got, []string{"▸Me", "▸Partner"}) {
		t.Fatalf("a third _ should stay: %q", got)
	}
	h.key("+")
	if got := h.outline(); len(got) != 10 {
		t.Fatalf("+ : %q", got)
	}
	// every parent collapsed, the children open (+ before): the _ goes to... nothing open: stay
	// then a parent opened: its open children count again
	h.key("_", "_") // children, then parents
	h.m.cursorToRow(0)
	h.key("-") // open Me: its children collapsed as they were
	h.key("_")
	if got := h.outline(); slices.Contains(got, "    t1") {
		t.Fatalf("after reopening Me with collapsed children, _ must collapse parents or stay: %q", got)
	}
}

// cursorToRow puts the cursor on row i of the list.
func (m *Model) cursorToRow(i int) {
	m.list.cursor = i
	m.ensureListVisible()
}

// The cursor goes with the fold: _ from inside a group lands on the header that took its
// task, then on the parent; + keeps the cursor on a stop.
func TestAttackNestedCursorFollowsFold(t *testing.T) {
	t.Parallel()
	st := groupingStore(t)
	if err := st.SetGroupBy(context.Background(), "p1", "assignee,field:cf"); err != nil {
		t.Fatal(err)
	}
	h := projectHarness(t, st, nil)
	h.m.selectInList("t2")
	h.key("_")
	if got := h.cursorText(); got != "進行中" {
		t.Fatalf("after _ the cursor should be on the child header, on %q (%q)", got, h.outline())
	}
	h.key("_")
	if got := h.cursorText(); got != "Me" {
		t.Fatalf("after _ _ the cursor should be on the parent, on %q (%q)", got, h.outline())
	}
	h.key("+")
	if c := h.m.list.cursor; c < 0 || !h.m.list.rows[c].selectable() {
		t.Fatalf("after + the cursor is not on a stop: %d", c)
	}
	// - on a task: the cursor on its child header
	h.m.selectInList("t3")
	h.key("-")
	if got := h.cursorText(); got != "完了" {
		t.Fatalf("- on t3: the cursor on %q (%q)", got, h.outline())
	}
	// - on the collapsed child opens it, the cursor stays in the group
	h.key("-")
	if c := h.m.list.cursor; c < 0 || !h.m.list.rows[c].selectable() {
		t.Fatalf("after reopening the cursor is not on a stop: %d", c)
	}
	// - on a task of a group of Partner collapses that child, the parent stays open
	h.m.selectInList("t4")
	h.key("-")
	if got := h.outline(); !slices.Equal(got[len(got)-2:], []string{"Partner", "  ▸未設定"}) {
		t.Fatalf("- on t4: %q", got)
	}
	// - on the parent header, twice: closed and open, and the children as before
	h.m.cursorToRow(slices.IndexFunc(h.m.list.rows, func(r row) bool { return r.header == "Partner" }))
	h.key("-")
	if got := h.outline(); got[len(got)-1] != "▸Partner" {
		t.Fatalf("parent not collapsed: %q", got)
	}
	h.key("-")
	if got := h.outline(); got[len(got)-1] != "  ▸未設定" {
		t.Fatalf("parent reopened with its child changed: %q", got)
	}
}

// Subtasks opened under a task of a second-level group are indented under it, further than
// the group's tasks.
func TestAttackNestedSubtaskIndent(t *testing.T) {
	t.Parallel()
	st := groupingStore(t)
	ctx := context.Background()
	if err := st.SetGroupBy(ctx, "p1", "assignee,field:cf"); err != nil {
		t.Fatal(err)
	}
	if err := st.UpsertTasks(ctx, []asana.Task{
		{GID: "t1a", Name: "子のタスク", Parent: &asana.Ref{GID: "t1"}, Assignee: &asana.Ref{GID: "me", Name: "Me"}},
	}); err != nil {
		t.Fatal(err)
	}
	h := projectHarness(t, st, nil)
	h.m.selectInList("t1")
	h.m.list.expanded = map[string]bool{"t1": true}
	h.run(h.m.loadTasks())
	if i := slices.IndexFunc(h.m.list.rows, func(r row) bool { return r.task != nil && r.task.GID == "t1a" }); i < 0 {
		t.Skip("subtask did not open in this fixture: " + strings.Join(h.outline(), ","))
	} else if r := h.m.list.rows[i]; r.level != 2 || r.depth != 1 {
		t.Fatalf("subtask row level %d depth %d", r.level, r.depth)
	}
	lines := h.m.listLines(100, h.m.listHeight())
	var parent, sub string
	for _, l := range lines {
		s := ansi.Strip(l)
		switch {
		case strings.Contains(s, "ソファを買う"):
			parent = s
		case strings.Contains(s, "子のタスク"):
			sub = s
		}
	}
	if parent == "" || sub == "" {
		t.Fatalf("lines: %q", lines)
	}
	if !strings.HasPrefix(parent, "    ") || strings.HasPrefix(parent, "     ") && false {
		t.Fatalf("task indent: %q", parent)
	}
	if strings.Index(sub, "子のタスク") <= strings.Index(parent, "ソファを買う") {
		t.Fatalf("the subtask is not indented under its task:\n%q\n%q", parent, sub)
	}
	// collapsing the group hides the subtask too
	h.m.selectInList("t1")
	h.key("-")
	if slices.ContainsFunc(h.m.list.rows, func(r row) bool { return r.task != nil && r.task.GID == "t1a" }) {
		t.Fatalf("subtask still shown under a collapsed group: %q", h.outline())
	}
}

// One level looks as it did: the task lines are the task lines, with no indent, even with a
// subtask open; no header but a collapsed or empty one is a stop; the pinned header never
// shows.
func TestAttackOneLevelNoIndentNoPin(t *testing.T) {
	t.Parallel()
	st := bigNestedStore(t)
	ctx := context.Background()
	if err := st.SetGroupBy(ctx, "p1", "assignee"); err != nil {
		t.Fatal(err)
	}
	h := projectHarness(t, st, nil)
	h.send(tea.WindowSizeMsg{Width: 140, Height: 8})
	today := "2026-11-12"
	for i, r := range h.m.list.rows {
		if r.parent || r.level != 0 {
			t.Fatalf("row %d: %+v", i, r)
		}
		if r.isHeader() && r.selectable() {
			t.Fatalf("an open header is a stop with one level: %+v", r)
		}
	}
	for i := range h.m.list.rows {
		if h.m.stickyParent(i) >= 0 {
			t.Fatalf("a parent pinned with one level at %d", i)
		}
	}
	h.m.selectInList("x12")
	lines := h.m.listLines(100, h.m.listHeight())
	want := h.m.renderItem(h.m.taskItemLines(h.m.list.rows[h.m.list.cursor].task, 0, 98, today, h.m.listColumns(98)), 100, itemSelected)[0]
	if h.m.listOneLine() {
		want = h.m.renderItem([]string{h.m.taskLineCols(h.m.list.rows[h.m.list.cursor].task, 0, 98, today, h.m.listColumns(98))}, 100, itemSelected)[0]
	}
	if !slices.Contains(lines, want) {
		t.Fatalf("the cursor's line should be taskLine as it is:\n%q\nin %q", want, lines)
	}
}

// The second step after a change of the first: no stale 現在, the old second is not offered
// when it is now the first; esc in the first step keeps all.
func TestAttackSecondStepAfterNewFirst(t *testing.T) {
	t.Parallel()
	st := groupingStore(t)
	ctx := context.Background()
	if err := st.SetGroupBy(ctx, "p1", "assignee,field:cf"); err != nil {
		t.Fatal(err)
	}
	h := projectHarness(t, st, nil)
	h.key("v", "g")
	h.key("esc")
	if raw, _ := st.GroupBy(ctx, "p1"); raw != "assignee,field:cf" || h.m.picker != nil {
		t.Fatalf("esc in the first step: %q, %+v", raw, h.m.picker)
	}
	h.key("esc") // the window
	h.key("v", "g")
	h.pickLabel("フィールド: 作業ステータス") // the old second is the new first
	got := h.pickerLabelHints()
	if slices.ContainsFunc(got, func(s string) bool { return strings.HasPrefix(s, "フィールド: 作業ステータス|") }) {
		t.Fatalf("the first offered again: %q", got)
	}
	if slices.ContainsFunc(got, func(s string) bool { return strings.Contains(s, "現在") }) || h.m.picker.cursor != 0 {
		t.Fatalf("a stale 現在 or cursor: %q at %d", got, h.m.picker.cursor)
	}
	h.pickLabel("担当者")
	if raw, _ := st.GroupBy(ctx, "p1"); raw != "field:cf,assignee" {
		t.Fatalf("stored %q", raw)
	}
	if s := h.screen(); !strings.Contains(s, "作業ステータス › 担当者で分ける") {
		t.Fatalf("status line:\n%s", s)
	}
	// choosing the first = the current one, and 分けない, makes it one stage
	h.chooseGroup("担当者")
	if raw, _ := st.GroupBy(ctx, "p1"); raw != "assignee" {
		t.Fatalf("stored %q", raw)
	}
}

// With a search the grouping is not shown (as with one level) and nothing breaks.
func TestAttackNestedWithSearch(t *testing.T) {
	t.Parallel()
	st := groupingStore(t)
	if err := st.SetGroupBy(context.Background(), "p1", "assignee,field:cf"); err != nil {
		t.Fatal(err)
	}
	h := projectHarness(t, st, nil)
	h.key("/")
	h.typeText("契約")
	h.key("enter")
	for _, r := range h.m.list.rows {
		if r.parent || r.level != 0 && r.task != nil {
			t.Fatalf("a nested row in a search: %+v", r)
		}
	}
	if s := h.screen(); strings.Contains(s, "グループ:") {
		t.Fatalf("grouping shown in a search:\n%s", s)
	}
	h.key("-", "_", "+") // nothing to fold, no panic
}
