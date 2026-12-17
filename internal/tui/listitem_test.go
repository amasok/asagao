package tui

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/amasok/asagao/internal/domain/gid"
	"github.com/amasok/asagao/internal/domain/pullreq"
	"github.com/amasok/asagao/internal/readmodel"
)

// Issue #290 stage 2 (openspec tui-charm design-2.md): the list's tasks in two lines, with
// a bar and a background, the chips, the blank lines, the scrolling and ' for one line.

// itemOf is the item whose first line holds name in the screen s, with its second line
// (the list's two-line form, Issue #290), joined by a space.
func itemOf(t *testing.T, s, name string) string {
	t.Helper()
	lines := strings.Split(s, "\n")
	for i, l := range lines {
		if strings.Contains(l, name) {
			if i+1 < len(lines) {
				return l + " " + lines[i+1]
			}
			return l
		}
	}
	t.Fatalf("no row %q:\n%s", name, s)
	return ""
}

// rowIndex is the index of the first of lines holding s (plain), or -1.
func rowIndex(lines []string, s string) int {
	return slices.IndexFunc(lines, func(l string) bool { return strings.Contains(ansi.Strip(l), s) })
}

// On My Tasks a task is two lines: its name, then its due date and project; one blank line
// between two items, none under a header, one before a header but the first.
func TestListTwoLinesMyTasks(t *testing.T) {
	h := newHarness(t, 160, 40)
	h.m.focus = paneList
	lines := h.m.listLines(100, 30)
	i := rowIndex(lines, "☐ 電気の契約")
	if i < 0 || i+1 >= len(lines) {
		t.Fatalf("no item 電気の契約 in %q", lines)
	}
	if second := ansi.Strip(lines[i+1]); !strings.Contains(second, "今日 · 新居プロジェクト") {
		t.Fatalf("the second line: %q", second)
	}
	for j, l := range lines {
		plain := strings.TrimSpace(ansi.Strip(l))
		if j == 0 && plain == "" {
			t.Fatalf("a blank line on top: %q", lines)
		}
		if plain == "" && j > 0 && strings.TrimSpace(ansi.Strip(lines[j-1])) == "" {
			t.Fatalf("two blank lines at %d: %q", j, lines)
		}
		if strings.HasPrefix(plain, "▾") && j+1 < len(lines) && strings.TrimSpace(ansi.Strip(lines[j+1])) == "" {
			t.Fatalf("a blank line under the header %q", plain)
		}
		if strings.HasPrefix(plain, "▾") && j > 0 && strings.TrimSpace(ansi.Strip(lines[j-1])) != "" {
			t.Fatalf("no blank line before the header %q: %q", plain, lines)
		}
	}
	for _, l := range lines {
		if p := ansi.Strip(l); strings.Contains(p, "☐") && !strings.HasPrefix(p, "│ ") && !strings.HasPrefix(p, "┃ ") {
			t.Fatalf("an item without its bar: %q", p)
		}
	}
}

// The chosen item: the thick bar and the chosen background on both lines (the muted bar
// when the focus is elsewhere); the others the thin bar. Not reversed.
func TestListChosenItem(t *testing.T) {
	h := projectHarness(t, fixtureStore(t), nil)
	h.m.selectInList("t4")
	today := testNow.Format("2006-01-02")
	cols := h.m.listColumns(96) // (the list 98 wide less the bar)
	task := listTask(h, "t4")
	want := h.m.renderItem(h.m.taskItemLines(task, 0, 96, today, cols), 98, itemSelected)
	lines := h.m.listLines(98, 26)
	if i := slices.Index(lines, want[0]); i < 0 || lines[i+1] != want[1] {
		t.Fatalf("the chosen item is not drawn with itemSelected:\n%q\nin %q", want, lines)
	}
	if n := strings.Count(ansi.Strip(strings.Join(lines, "\n")), "┃"); n != 2 {
		t.Fatalf("%d thick bars, want the chosen item's 2", n)
	}
	h.m.focus = paneDetail
	blur := h.m.renderItem(h.m.taskItemLines(task, 0, 96, today, cols), 98, itemSelectedBlur)
	if lines := h.m.listLines(98, 26); !slices.Contains(lines, blur[0]) {
		t.Fatalf("without the focus, not itemSelectedBlur:\n%q\nin %q", blur, lines)
	}
	if blur[0] == want[0] {
		t.Fatal("the chosen item looks the same with the focus and without")
	}
}

// The chips in their order: the first on the right of the first line, the others at the
// head of the second; no ⏳ and no brackets.
func TestListTaskChips(t *testing.T) {
	_, m := cardModel(t)
	task := &readmodel.TaskSummary{GID: "c1", Name: "見積もり", ResourceSubtype: "approval", AwaitingApproval: true}
	m.list.pulls = map[string]pullreq.Badge{"c1": {Segments: []pullreq.Segment{{Text: "[PR 要修正]", Tone: pullreq.Red}}, NeedsFix: true}}
	var got []string
	for _, c := range m.taskChips(task) {
		got = append(got, c.text)
	}
	if want := []string{"要承認", "承認待ち", "PR 要修正"}; !slices.Equal(got, want) {
		t.Fatalf("chips %q, want %q", got, want)
	}
	lines := m.taskItemLines(task, 0, 80, cardToday, nil)
	if !strings.Contains(lines[0], m.chip("要承認", chipApprove)) {
		t.Fatalf("the first chip on the first line: %q", lines[0])
	}
	first, second := ansi.Strip(lines[0]), ansi.Strip(lines[1])
	if strings.Contains(first, "承認待ち") || !strings.HasPrefix(strings.TrimSpace(second), "承認待ち · PR 要修正") {
		t.Fatalf("the other chips at the head of the second line: %q / %q", first, second)
	}
	for _, l := range append(lines, m.taskLine(task, 0, 80, cardToday)) {
		if p := ansi.Strip(l); strings.Contains(p, markAwaiting) || strings.Contains(p, "[") {
			t.Fatalf("⏳ or brackets: %q", p)
		}
	}
	// A local-only task awaiting the user's reply: 返事待ち, in yellow.
	reply := &readmodel.TaskSummary{GID: "desk:0123456789abcdef", Name: "手順", Place: gid.PlaceDesk, AwaitingReply: true}
	if c := m.taskChips(reply); len(c) != 1 || c[0].kind != chipWarn || c[0].text != "返事待ち" {
		t.Fatalf("reply chips %+v", c)
	}
	// Narrow: the name keeps 10, the chip goes to the second line.
	lines = m.taskItemLines(task, 0, 20, cardToday, nil)
	if strings.Contains(ansi.Strip(lines[0]), "要承認") || !strings.Contains(ansi.Strip(lines[1]), "要承認") {
		t.Fatalf("narrow: %q", lines)
	}
	// Without colors: in brackets.
	m.noColor = true
	if l := ansi.Strip(m.taskItemLines(task, 0, 80, cardToday, nil)[0]); !strings.Contains(l, "[要承認]") {
		t.Fatalf("no color: %q", l)
	}
}

// The due date on the second line: today yellow, past red, tomorrow muted.
func TestListDueColors(t *testing.T) {
	_, m := cardModel(t)
	for _, c := range []struct {
		due  string
		want func(...string) string
	}{
		{cardToday, m.st.today.Render},
		{"2026-11-10", m.st.overdue.Render},
		{"2026-11-14", m.st.dim.Render},
	} {
		task := &readmodel.TaskSummary{GID: "d" + c.due, Name: "x", DueOn: c.due}
		second := m.taskItemLines(task, 0, 60, cardToday, nil)[1]
		if !strings.Contains(second, c.want(shortDue(m.lang, c.due, testNow))) {
			t.Errorf("%s: %q", c.due, second)
		}
	}
}

// A project's list with columns: the second line has the items shown in their order (the
// due date first), and no due date when it is not shown.
func TestListTwoLinesProjectItems(t *testing.T) {
	h := listColsHarness(t)
	h.m.list.lines = false
	h.m.list.colsCache = nil
	cols := h.m.listColumns(100)
	task := listTask(h, "501")
	second := ansi.Strip(h.m.taskItemLines(task, 0, 100, "2026-11-15", cols)[1])
	if !strings.Contains(second, "@Me") || !strings.Contains(second, " · ") {
		t.Fatalf("the second line: %q", second)
	}
	due := shortDue(h.m.lang, task.DueOn, testNow)
	if task.DueOn != "" && !strings.HasPrefix(strings.TrimSpace(second), due) {
		t.Fatalf("the due date not first: %q", second)
	}
	h.run(h.m.setCardFields("1001", cardChoice{items: []string{"assignee"}}))
	h.m.list.colsCache = nil
	cols = h.m.listColumns(100)
	if second := ansi.Strip(h.m.taskItemLines(task, 0, 100, "2026-11-15", cols)[1]); task.DueOn != "" && strings.Contains(second, due) {
		t.Fatalf("the due date not shown is on the second line: %q", second)
	}
}

// Scrolling: an item is drawn whole or not at all, the cursor's item is on the screen,
// "↓ あと N 件" says how many tasks are below, and a page moves by the tasks shown.
func TestListTwoLinesScroll(t *testing.T) {
	h := newHarness(t, 100, 32)
	rows := []row{{header: "今日", key: "today"}}
	for i := range 20 {
		rows = append(rows, row{task: &readmodel.TaskSummary{GID: fmt.Sprintf("x%02d", i), Name: fmt.Sprintf("task %02d", i)}})
	}
	h.m.list.rows, h.m.list.all = rows, rows
	h.m.list.cursor, h.m.list.offset = 1, 0
	h.m.focus = paneList
	if h.m.listOneLine() {
		t.Fatal("32 high is two lines")
	}
	for _, target := range []int{9, 15, 20, 1} {
		h.m.list.cursor = target
		h.m.ensureListVisible()
		lines := h.m.listLines(60, h.m.listHeight())
		if len(lines) > h.m.listHeight() {
			t.Fatalf("cursor %d: %d lines in %d", target, len(lines), h.m.listHeight())
		}
		name := fmt.Sprintf("task %02d", target-1)
		i := rowIndex(lines, name)
		if i < 0 || i+1 >= len(lines) || !strings.Contains(ansi.Strip(lines[i+1]), "┃") {
			t.Fatalf("cursor %d: its item is not whole on the screen: %q", target, lines)
		}
		shown := 0
		for j, l := range lines {
			p := ansi.Strip(l)
			if strings.Contains(p, "☐ task") {
				shown++
				if j+1 >= len(lines) || !strings.HasPrefix(ansi.Strip(lines[j+1]), "│") && !strings.HasPrefix(ansi.Strip(lines[j+1]), "┃") {
					t.Fatalf("cursor %d: an item cut in half at %d: %q", target, j, lines)
				}
			}
		}
		last := ansi.Strip(lines[len(lines)-1])
		below := 20 - (h.m.list.offset - 1) - shown
		if h.m.list.offset == 0 {
			below = 20 - shown
		}
		if below > 0 && !strings.Contains(last, fmt.Sprintf("↓ あと %d 件", below)) {
			t.Fatalf("cursor %d: the last line %q, %d below", target, last, below)
		}
		if below == 0 && strings.Contains(last, "↓") {
			t.Fatalf("cursor %d: ↓ with nothing below: %q", target, last)
		}
	}
	h.m.list.cursor, h.m.list.offset = 1, 0
	fit := h.m.listRowsFit()
	h.send(keyMsg("ctrl+f"))
	if h.m.list.cursor != 1+fit {
		t.Fatalf("ctrl+f moved to %d, want %d", h.m.list.cursor, 1+fit)
	}
}

// ' switches the list between two lines and one, says so, remembers it apart from the
// board's, and the footer offers the other form. The timeline and a low list are one line.
func TestListLinesToggle(t *testing.T) {
	h, st := boardHarness(t)
	h.key("v", "v", "v") // back to the list
	h.m.focus = paneList
	if h.m.list.lines || h.m.listOneLine() {
		t.Fatal("the list does not start in two lines")
	}
	footer := func() string { // (the keys, not the status line that says what ' did)
		saved := h.m.status
		h.m.status = ""
		defer func() { h.m.status = saved }()
		return ansi.Strip(h.m.renderFooter())
	}
	if !strings.Contains(footer(), "' 1 行にする") {
		t.Fatalf("footer: %q", footer())
	}
	h.key("'")
	if !h.m.list.lines || h.m.status != tListShownOne.In(h.m.lang) || h.m.board.lines {
		t.Fatalf("' : list %v board %v status %q", h.m.list.lines, h.m.board.lines, h.m.status)
	}
	if v, ok := savedLayout(t, st)["list_lines"]; !ok || v != true {
		t.Fatalf("saved list_lines %v (%v)", v, ok)
	}
	if _, ok := savedLayout(t, st)["board_lines"]; ok {
		t.Fatal("board_lines written by the list's '")
	}
	if !strings.Contains(footer(), "' 2 行にする") {
		t.Fatalf("footer: %q", footer())
	}
	if h2 := projectHarness(t, st, nil); !h2.m.list.lines || h2.m.board.lines {
		t.Fatalf("restored list %v board %v", h2.m.list.lines, h2.m.board.lines)
	}
	h.key("'")
	if h.m.list.lines || h.m.status != tListShownTwo.In(h.m.lang) {
		t.Fatalf("' again: %v %q", h.m.list.lines, h.m.status)
	}
	// the board's ' leaves the list's choice
	h.key("v")
	h.key("'")
	if !h.m.board.lines || h.m.list.lines {
		t.Fatalf("board's ': board %v list %v", h.m.board.lines, h.m.list.lines)
	}
	h.key("v") // the timeline: one line, its bars line up with the rows
	if !h.m.timelineActive() || !h.m.listOneLine() {
		t.Fatalf("timeline %v one line %v", h.m.timelineActive(), h.m.listOneLine())
	}
}

// A resize from one line (low) to two lines keeps the chosen item on the screen, whole.
func TestListResizeKeepsChosenItem(t *testing.T) {
	h := newHarness(t, 100, 30)
	extra := 30 - h.m.listHeight()
	rows := []row{{header: "今日", key: "today"}}
	for i := range 20 {
		rows = append(rows, row{task: &readmodel.TaskSummary{GID: fmt.Sprintf("x%02d", i), Name: fmt.Sprintf("task %02d", i)}})
	}
	h.m.list.rows, h.m.list.all = rows, rows
	h.m.focus = paneList
	h.send(tea.WindowSizeMsg{Width: 100, Height: 11 + extra}) // one line
	h.m.list.cursor = 10
	h.m.ensureListVisible()
	h.send(tea.WindowSizeMsg{Width: 100, Height: 14 + extra}) // two lines
	if h.m.listOneLine() {
		t.Fatal("14 high is two lines")
	}
	lines := h.m.listLines(60, h.m.listHeight())
	if i := rowIndex(lines, "task 09"); i < 0 || i+1 >= len(lines) || !strings.Contains(ansi.Strip(lines[i+1]), "┃") {
		t.Fatalf("the chosen item is not on the screen after the resize: %q", lines)
	}
}

// A line break or a tab in a name from Asana does not make the item higher (as the board's
// cards: one line).
func TestListNameLineBreak(t *testing.T) {
	_, m := cardModel(t)
	task := &readmodel.TaskSummary{GID: "n1", Name: "一行目\n二行目\tタブ", ParentName: "親\n名前", DueOn: cardToday}
	for _, l := range append(m.taskItemLines(task, 0, 60, cardToday, nil), m.taskLine(task, 0, 60, cardToday)) {
		if strings.ContainsAny(ansi.Strip(l), "\n\t") {
			t.Fatalf("a line break in the item: %q", l)
		}
	}
	if got := len(strings.Split(strings.Join(m.renderItem(m.taskItemLines(task, 0, 60, cardToday, nil), 62, itemPlain), "\n"), "\n")); got != 2 {
		t.Fatalf("the item is %d lines", got)
	}
}

// A done local-only task changed a moment ago: who changed it is muted too.
func TestListDoneLocalTaskMuted(t *testing.T) {
	_, m := cardModel(t)
	at := testNow.Add(-2 * time.Minute).Format(time.RFC3339Nano)
	task := &readmodel.TaskSummary{GID: "desk:00000000000000c1", Name: "手順", Place: gid.PlaceDesk, ChangedBy: "mcp:claude-code", ChangedAt: at}
	who, recent := deskWho(m.lang, task, testNow)
	if who == "" || !recent {
		t.Fatalf("deskWho %q %v", who, recent)
	}
	if second := m.taskItemLines(task, 0, 60, cardToday, nil)[1]; !strings.Contains(second, m.st.localText.Render(who)) {
		t.Fatalf("open: not in the local color: %q", second)
	}
	task.Completed = true
	if second := m.taskItemLines(task, 0, 60, cardToday, nil)[1]; !strings.Contains(second, m.st.dim.Render(who)) {
		t.Fatalf("done: not muted: %q", second)
	}
}

// Lower than 12 lines inside the list: one line, the choice kept.
func TestListLowIsOneLine(t *testing.T) {
	extra := 30 - newHarness(t, 100, 30).m.listHeight() // (the header, the footer, the borders)
	low, high := newHarness(t, 100, 11+extra), newHarness(t, 100, 12+extra)
	if got := low.m.listHeight(); got != 11 || !low.m.listOneLine() || low.m.list.lines {
		t.Fatalf("listHeight %d: one line %v (chosen %v)", got, low.m.listOneLine(), low.m.list.lines)
	}
	if got := high.m.listHeight(); got != 12 || high.m.listOneLine() {
		t.Fatalf("listHeight %d: one line %v", got, high.m.listOneLine())
	}
	for _, l := range low.m.listLines(60, 11) {
		if strings.TrimSpace(ansi.Strip(l)) == "" {
			t.Fatalf("a blank line in the one-line form: %q", low.m.listLines(60, 11))
		}
	}
}
