package tui

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"

	"github.com/amasok/asagao/internal/readmodel"
)

// colsHostile is a string with the controls an outside value could carry.
const colsHostile = "a\x1b[31mb\x07c\x00d\re\nf\x9bg‮h"

// noControls fails when s (the plain text of a line) has an escape or other control.
func noControls(t *testing.T, what, s string) {
	t.Helper()
	for _, r := range s {
		if r < 0x20 || (r >= 0x7f && r < 0xa0) || r == 0x202e {
			t.Fatalf("%s: control %U in %q", what, r, s)
		}
	}
}

func listTask(h *harness, gid string) *readmodel.TaskSummary {
	for _, r := range h.m.list.all {
		if r.task != nil && r.task.GID == gid {
			return r.task
		}
	}
	h.t.Fatalf("no task %s", gid)
	return nil
}

// No line is wider than w, with wide characters, long values, marks and subtask depth,
// selected or not, at every width.
func TestListColumnsAttackWidth(t *testing.T) {
	t.Parallel()
	h := listColsHarness(t)
	h.run(h.m.setCardFields("1001", cardChoice{items: []string{"assignee", "due", "tags", "field:3001"}}))
	long := strings.Repeat("あ", 30)
	a := listTask(h, "501")
	a.Name = strings.Repeat("長い名前ー", 20)
	a.Assignee.Name = long
	a.DueOn = "2031-12-31"
	a.Tags = []string{long, "短", "x"}
	a.TagColors = []string{"red", "blue", "green"}
	a.CustomFields[0].Display = long
	for _, marks := range []bool{false, true} {
		h.m.list.marked = nil
		if marks {
			h.m.list.marked = map[string]bool{"501": true}
		}
		for w := 24; w <= 140; w++ { // (below that the name's floor of 4 is wider than w, as before)
			h.m.list.colsCache = nil
			for depth := 0; depth <= 3; depth++ {
				cols := h.m.listColumns(w)
				for _, task := range []*readmodel.TaskSummary{a, listTask(h, "503")} {
					line := h.m.taskLineCols(task, depth, w, "2026-11-15", cols)
					if got := ansi.StringWidth(line); got > w {
						t.Fatalf("w=%d depth=%d marks=%v: %d wide: %q", w, depth, marks, got, ansi.Strip(line))
					}
				}
			}
		}
	}
	for _, w := range []int{30, 60, 100} {
		h.m.list.colsCache = nil
		for _, l := range h.m.listLines(w, 20) {
			if got := ansi.StringWidth(l); got > w {
				t.Fatalf("listLines w=%d: %d wide: %q", w, got, ansi.Strip(l))
			}
		}
	}
}

// A subtask (depth>0) whose values are not in m.list.all and are longer than the widths
// made from it: still cut to its column.
func TestListColumnsAttackSubtaskLonger(t *testing.T) {
	t.Parallel()
	h := listColsHarness(t)
	cols := h.m.listColumns(100)
	sub := &readmodel.TaskSummary{GID: "9001", Name: strings.Repeat("子", 40), DueOn: "2026-11-20",
		Assignee: &readmodel.UserRef{Name: strings.Repeat("長", 40)}, Tags: []string{strings.Repeat("タ", 50)}}
	line := h.m.taskLineCols(sub, 2, 100, "2026-11-15", cols)
	if got := ansi.StringWidth(line); got != 100 {
		t.Fatalf("%d wide: %q", got, ansi.Strip(line))
	}
}

// Control characters in the assignee, tag and field value are not in the columns.
func TestListColumnsAttackControls(t *testing.T) {
	t.Parallel()
	h := listColsHarness(t)
	h.run(h.m.setCardFields("1001", cardChoice{items: []string{"assignee", "due", "tags", "field:3001"}}))
	a := listTask(h, "501")
	a.Assignee.Name = colsHostile
	a.Tags = []string{colsHostile}
	a.TagColors = []string{"red"}
	a.CustomFields[0].Display = colsHostile
	h.m.list.colsCache = nil
	for _, nc := range []bool{false, true} {
		h.m.noColor = nc
		cols := h.m.listColumns(120)
		line := h.m.taskLineCols(a, 0, 120, "2026-11-15", cols)
		two := h.m.taskItemLines(a, 0, 120, "2026-11-15", cols)
		for _, l := range append([]string{line}, two...) {
			noControls(t, fmt.Sprintf("noColor=%v", nc), ansi.Strip(l))
			if strings.Contains(l, "\x07") || strings.Contains(l, "\x9b") {
				t.Fatalf("raw control in %q", l)
			}
		}
	}
}

// Same for a GitHub item's assignees, labels and fields.
func TestListColumnsAttackGitHubControls(t *testing.T) {
	t.Parallel()
	h := listColsHarness(t)
	h.run(h.m.setCardFields("1001", cardChoice{items: []string{"assignee", "tags", "field:f1"}}))
	g := listTask(h, "501")
	g.GitHub = &readmodel.GitHubItem{Assignees: []string{colsHostile}, Labels: []string{colsHostile},
		Fields: []readmodel.GitHubFieldValue{{FieldID: "f1", Name: colsHostile, Value: colsHostile}}}
	h.m.list.colsCache = nil
	cols := h.m.listColumns(120)
	if cols == nil {
		t.Fatal("no columns")
	}
	noControls(t, "github", ansi.Strip(h.m.taskLineCols(g, 0, 120, "2026-11-15", cols)))
	for _, l := range h.m.taskItemLines(g, 0, 120, "2026-11-15", cols) {
		noControls(t, "github two lines", ansi.Strip(l))
	}
}

// The cache follows a reload, a change of items, the width and NO_COLOR.
func TestListColumnsAttackCacheFresh(t *testing.T) {
	t.Parallel()
	h := listColsHarness(t)
	h.run(h.m.setCardFields("1001", cardChoice{items: []string{"assignee", "tags"}}))
	first := h.m.listColumns(100)
	wAssignee := first.widths[0]

	// width
	if narrow := h.m.listColumns(30); narrow == first || narrow.width > 30-2-listColNameMin {
		t.Fatalf("narrow %+v", narrow)
	}
	if again := h.m.listColumns(100); again.width != first.width || !slices.Equal(again.items, first.items) {
		t.Fatalf("back to 100: %+v vs %+v", again, first)
	}

	// no color: the tag chip is #name, one wider than a colored chip? widths must follow.
	colored := h.m.listColumns(100)
	h.m.noColor = true
	plain := h.m.listColumns(100)
	if plain == colored {
		t.Fatal("NO_COLOR did not make the columns again")
	}
	want := h.m.listColumns(100)
	h.m.list.colsCache = nil
	if fresh := h.m.listColumns(100); !slices.Equal(fresh.widths, want.widths) {
		t.Fatalf("NO_COLOR stale: %v vs fresh %v", want.widths, fresh.widths)
	}
	h.m.noColor = false
	if back := h.m.listColumns(100); !slices.Equal(back.widths, colored.widths) {
		t.Fatalf("color stale: %v vs %v", back.widths, colored.widths)
	}

	// a reload makes new rows (the longer name widens the column)
	rows := slices.Clone(h.m.list.all)
	t0 := *rows[slices.IndexFunc(rows, func(r row) bool { return r.task != nil })].task
	t0.Assignee = &readmodel.UserRef{Name: "Longer Assignee"}
	for i := range rows {
		if rows[i].task != nil {
			rows[i].task = &t0
			break
		}
	}
	h.m.list.all = rows
	if got := h.m.listColumns(100); got.widths[0] <= wAssignee {
		t.Fatalf("reload not seen: %v (was %d)", got.widths, wAssignee)
	}

	// an item change
	h.run(h.m.setCardFields("1001", cardChoice{items: []string{"tags"}}))
	if got := h.m.listColumns(100); !slices.Equal(got.items, []string{"tags"}) {
		t.Fatalf("items %+v", got)
	}
}

// A project switched to and back gets its own columns (the cache is not shared by project).
func TestListColumnsAttackCacheAcrossProjects(t *testing.T) {
	t.Parallel()
	h := listColsHarness(t)
	a := h.m.listColumns(100)
	h.openProject("1002")
	h.m.mode = viewList
	b := h.m.listColumns(100)
	if b == a || (b != nil && slices.Equal(b.items, a.items) && slices.Equal(b.widths, a.widths)) {
		t.Fatalf("project B got A's columns: %+v %+v", a, b)
	}
}

// The language changes the weekday words of the due column, so its cache must follow.
func TestListColumnsAttackLangCache(t *testing.T) {
	t.Parallel()
	h := listColsHarness(t)
	c1 := h.m.listColumns(100)
	h.m.lang = 1 - h.m.lang
	if h.m.listColumns(100) == c1 {
		t.Fatal("language change not seen")
	}
}

// Folded rows count in the widths: m.list.all, not m.list.rows.
func TestListColumnsAttackFoldedWidth(t *testing.T) {
	t.Parallel()
	h := listColsHarness(t)
	h.run(h.m.setCardFields("1001", cardChoice{items: []string{"assignee"}}))
	listTask(h, "503").Assignee.Name = "Partnerrrrrr"
	h.m.list.colsCache = nil
	want := h.m.listColumns(100).widths[0]
	for i := range h.m.list.all {
		if h.m.list.all[i].header != "" {
			h.m.list.all[i].collapsed = true
		}
	}
	h.m.list.rows = slices.DeleteFunc(slices.Clone(h.m.list.rows), func(r row) bool { return r.task != nil && r.task.GID == "503" })
	h.m.list.colsCache = nil
	if got := h.m.listColumns(100).widths[0]; got != want {
		t.Fatalf("folded row not counted: %d vs %d", got, want)
	}
}

// The assignee column is at most 14, due 7, tags 24, field 16.
func TestListColumnsAttackLimits(t *testing.T) {
	t.Parallel()
	h := listColsHarness(t)
	h.run(h.m.setCardFields("1001", cardChoice{items: []string{"assignee", "due", "tags", "field:3001"}}))
	a := listTask(h, "501")
	a.Assignee.Name = strings.Repeat("x", 60)
	a.Tags = []string{strings.Repeat("t", 60)}
	a.CustomFields[0].Display = strings.Repeat("v", 60)
	h.m.list.colsCache = nil
	cols := h.m.listColumns(200)
	want := []int{listColWhoMax, listColDueW, listColTagsMax, listColFieldMax}
	if !slices.Equal(cols.widths, want) {
		t.Fatalf("widths %v, want %v", cols.widths, want)
	}
	// and the name keeps 20
	for w := 25; w < 80; w++ {
		h.m.list.colsCache = nil
		c := h.m.listColumns(w)
		if 2+listColNameMin+c.width > w && len(c.items) > 0 {
			t.Fatalf("w=%d: %+v", w, c)
		}
	}
}
