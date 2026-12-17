package tui

import (
	"slices"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"

	ghmodel "github.com/amasok/asagao/internal/github/model"
	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/readmodel"
)

// listColsHarness opens 新居 (1001 of viewsStore) as a list.
func listColsHarness(t *testing.T) *harness {
	t.Helper()
	h := viewsHarness(t, viewsStore(t), viewsFile(t))
	h.m.mode = viewList
	h.m.list.lines = true // (the columns are the one-line form's, Issue #290 design-2.md 4 章)
	return h
}

// rowOf is the plain line of the task named name in lines.
func rowOf(t *testing.T, lines []string, name string) string {
	t.Helper()
	for _, l := range lines {
		if s := ansi.Strip(l); strings.Contains(s, name) {
			return s
		}
	}
	t.Fatalf("no row %s in %q", name, lines)
	return ""
}

// The default: the assignee, the due date and the tags in that order, after the name and
// lined up on every row; the important field's [値] is not after the name.
func TestListColumnsDefault(t *testing.T) {
	h := listColsHarness(t)
	cols := h.m.listColumns(100)
	if cols == nil || !slices.Equal(cols.items[:3], cardItemWords) {
		t.Fatalf("columns %+v", cols)
	}
	lines := h.m.listLines(100, 20)
	sofa, gas := rowOf(t, lines, "ソファを買う"), rowOf(t, lines, "ガスの契約")
	if a, b := ansi.StringWidth(sofa[:strings.Index(sofa, "@Me")]), ansi.StringWidth(gas[:strings.Index(gas, "@Partner")]); a != b {
		t.Fatalf("the assignee's column is not lined up (%d, %d):\n%s\n%s", a, b, sofa, gas)
	}
	who, due, tag := strings.Index(sofa, "@Me"), strings.Index(sofa, "11/20"), strings.Index(sofa, "急ぎ")
	if who >= due || due >= tag {
		t.Fatalf("not in the order of the items: %s", sofa)
	}
	if name := sofa[:who]; strings.Contains(name, "[高]") {
		t.Fatalf("the field's badge is after the name: %s", sofa)
	}
	if ansi.StringWidth(sofa) != 100 || ansi.StringWidth(gas) != 100 {
		t.Fatalf("rows are not 100 wide: %d %d", ansi.StringWidth(sofa), ansi.StringWidth(gas))
	}
}

// The columns are in the order chosen, and a field is a column of its own.
func TestListColumnsOrder(t *testing.T) {
	h := listColsHarness(t)
	h.run(h.m.setCardFields("1001", cardChoice{items: []string{"field:3001", "tags", "assignee"}}))
	cols := h.m.listColumns(100)
	if cols == nil || !slices.Equal(cols.items, []string{"field:3001", "tags", "assignee"}) {
		t.Fatalf("columns %+v", cols)
	}
	sofa := rowOf(t, h.m.listLines(100, 20), "ソファを買う")
	f, tag, who := strings.Index(sofa, "[高]"), strings.Index(sofa, "急ぎ"), strings.Index(sofa, "@Me")
	if f < 0 || f >= tag || tag >= who || strings.Contains(sofa, "11/20") {
		t.Fatalf("row %s", sofa)
	}
	if !strings.HasSuffix(strings.TrimRight(sofa, " "), "@Me") {
		t.Fatalf("the last column is not at the end: %s", sofa)
	}
}

// A column no task has a value for is not shown (実家 1002: no due date, no tag).
func TestListColumnsEmptyLeftOut(t *testing.T) {
	h := listColsHarness(t)
	h.openProject("1002")
	h.m.mode = viewList
	cols := h.m.listColumns(100)
	if cols == nil || !slices.Equal(cols.items, []string{cardItemAssignee}) {
		t.Fatalf("columns %+v", cols)
	}
	// none chosen: no column, and no due date on the right
	h.run(h.m.setCardFields("1002", cardChoice{items: []string{}}))
	if cols := h.m.listColumns(100); cols == nil || len(cols.items) != 0 || cols.width != 0 {
		t.Fatalf("none: %+v", cols)
	}
}

// A narrow list leaves out the last columns, keeping 20 for the name.
func TestListColumnsNarrow(t *testing.T) {
	h := listColsHarness(t)
	wide := h.m.listColumns(100)
	cols := h.m.listColumns(40)
	if cols == nil || len(cols.items) >= len(wide.items) || !slices.Equal(cols.items, wide.items[:len(cols.items)]) {
		t.Fatalf("40 wide: %+v (100: %+v)", cols, wide)
	}
	if 2+listColNameMin+cols.width > 40 {
		t.Fatalf("the name keeps less than 20: %+v", cols)
	}
	for _, l := range h.m.listLines(40, 20) {
		if w := ansi.StringWidth(l); w > 40 {
			t.Fatalf("a line %d wide: %q", w, l)
		}
	}
}

// The selected row is not reversed: its columns are where the others' are and keep their
// colors on the chosen background (Issue #290 design-2.md 2.2).
func TestListColumnsSelected(t *testing.T) {
	h := listColsHarness(t)
	h.m.selectInList("501")
	h.m.focus = paneList
	lines := h.m.listLines(100, 20)
	sel, other := rowOf(t, lines, "ソファを買う"), ""
	for _, l := range lines {
		if strings.Contains(l, "@Me") && !strings.Contains(l, "ソファを買う") {
			other = l
		}
	}
	if other == "" {
		t.Skip("no other row with @Me")
	}
	if a, b := ansi.Strip(sel), ansi.Strip(other); strings.Index(a, "@Me") != strings.Index(b, "@Me") {
		t.Fatalf("columns moved:\n%s\n%s", a, b)
	}
	if !strings.Contains(sel, "┃") || !strings.Contains(sel, "@Me") {
		t.Fatalf("the selected row: %q", ansi.Strip(sel))
	}
}

// Colors: the assignee in who, the field muted; a done task's assignee muted too.
func TestListColumnsColors(t *testing.T) {
	h := listColsHarness(t)
	h.run(h.m.setCardFields("1001", cardChoice{items: []string{"assignee", "field:3001"}}))
	cols := h.m.listColumns(100)
	task := *h.m.list.rows[slices.IndexFunc(h.m.list.rows, func(r row) bool { return r.task != nil && r.task.GID == "501" })].task
	line := h.m.taskLineCols(&task, 0, 100, "2026-11-15", cols)
	if !strings.Contains(line, h.m.st.who.Render(padRight("@Me", cols.widths[0]))) {
		t.Fatalf("assignee not in who: %q", line)
	}
	if !strings.Contains(line, h.m.st.dim.Render(padRight("[高]", cols.widths[1]))) {
		t.Fatalf("field not muted: %q", line)
	}
	task.Completed = true
	if line := h.m.taskLineCols(&task, 0, 100, "2026-11-15", cols); !strings.Contains(line, h.m.st.dim.Render(padRight("@Me", cols.widths[0]))) {
		t.Fatalf("a done task's assignee not muted: %q", line)
	}
}

// Without colors a tag is #name.
func TestListColumnsNoColor(t *testing.T) {
	h := listColsHarness(t)
	h.m.noColor = true
	if s := rowOf(t, h.m.listLines(100, 20), "ソファを買う"); !strings.Contains(s, "#急ぎ") {
		t.Fatalf("row %s", s)
	}
}

// Not in a saved search, a search's words, the timeline or My Tasks.
func TestListColumnsOnlyProjectList(t *testing.T) {
	h := listColsHarness(t)
	h.m.search.query = "ソファ"
	if h.m.listColumns(100) != nil {
		t.Fatal("columns while searching")
	}
	h.m.search.query = ""
	h.m.list.saved = &readmodel.SavedSearch{Name: "x"}
	if h.m.listColumns(100) != nil {
		t.Fatal("columns in a saved search")
	}
	h.m.list.saved = nil
	h.m.mode = viewTimeline
	if h.m.listColumns(100) != nil {
		t.Fatal("columns in the timeline")
	}
	h.m.mode = viewList
	h.key("h", "g") // My Tasks
	if h.m.currentScope().kind == scopeProject || h.m.listColumns(100) != nil {
		t.Fatal("columns in My Tasks")
	}
}

// The due column is as wide as its longest date (at least 7, at most 10): English's
// Yesterday and a date of another year are not cut.
func TestListColumnsDueWidth(t *testing.T) {
	h := listColsHarness(t)
	h.m.lang = i18n.En
	listTask(h, "501").DueOn = "2026-11-12" // (testNow is 2026-11-13)
	listTask(h, "502").DueOn = "2027-12-25"
	h.m.list.colsCache = nil
	lines := h.m.listLines(100, 20)
	if s := rowOf(t, lines, "ソファを買う"); !strings.Contains(s, "Yesterday") {
		t.Fatalf("row %s", s)
	}
	if s := rowOf(t, lines, "転居届を出す"); !strings.Contains(s, "27/12/25") {
		t.Fatalf("row %s", s)
	}
	cols := h.m.listColumns(100)
	if i := slices.Index(cols.items, cardItemDue); i < 0 || cols.widths[i] != len("Yesterday") {
		t.Fatalf("columns %+v", cols)
	}
}

// The widths are made again when the items change, not on every draw.
func TestListColumnsCached(t *testing.T) {
	h := listColsHarness(t)
	a := h.m.listColumns(100)
	if b := h.m.listColumns(100); a != b {
		t.Fatal("made again with nothing changed")
	}
	h.run(h.m.setCardFields("1001", cardChoice{items: []string{"assignee"}}))
	if b := h.m.listColumns(100); a == b || !slices.Equal(b.items, []string{"assignee"}) {
		t.Fatalf("not made again: %+v", b)
	}
}

// A GitHub item's row with columns: no assignees and labels after the name; the iteration
// stays unless it is a column, and 外 always stays.
func TestGitHubRowNameWithColumns(t *testing.T) {
	item := &readmodel.TaskSummary{Name: "x", GitHub: &readmodel.GitHubItem{
		Assignees: []string{"me"}, Labels: []string{"bug"}, External: true,
		Fields: []readmodel.GitHubFieldValue{{FieldID: "it", Type: ghmodel.FieldIteration, Value: "Iteration 2"}}}}
	row := func(cols *listCols) string {
		_, parts := githubRowName(0, item, cols)
		return strings.Join(parts, "  ")
	}
	extra := row(nil)
	if !strings.Contains(extra, "@me") || !strings.Contains(extra, "bug") {
		t.Fatalf("without columns: %q", extra)
	}
	extra = row(&listCols{items: []string{"assignee", "tags"}})
	if strings.Contains(extra, "@me") || strings.Contains(extra, "bug") || !strings.Contains(extra, "Iteration 2") || !strings.Contains(extra, tGitHubOutsider.In(0)) {
		t.Fatalf("with columns: %q", extra)
	}
	extra = row(&listCols{items: []string{"field:it"}})
	if strings.Contains(extra, "Iteration 2") {
		t.Fatalf("the iteration column: %q", extra)
	}
}
