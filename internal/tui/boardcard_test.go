package tui

import (
	"context"
	"fmt"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	asana "github.com/amasok/asagao/internal/asana/model"
	"github.com/amasok/asagao/internal/domain/gid"
	"github.com/amasok/asagao/internal/readmodel"
)

// cardModel is the board's model with framed cards (the default; set again here so the
// tests below keep drawing cards whatever the default becomes).
func cardModel(t *testing.T) (*harness, *Model) {
	t.Helper()
	h, _ := boardHarness(t)
	h.m.board.lines = false
	// the project's important fields (important() below), as a read of its fields brings
	// them: the default shows them (#271 design.md 2 章); listed false leaves no field out
	h.m.cardFieldsKnown = cardFieldsKnown{project: h.m.currentProject(), defaults: []string{"f-優先度", "f-x"}}
	return h, h.m
}

const cardToday = "2026-11-13" // testNow

// boxText is a card's lines as the terminal shows them (no colors).
func boxText(lines []string) []string {
	out := make([]string, len(lines))
	for i, l := range lines {
		out[i] = ansi.Strip(l)
	}
	return out
}

// checkBoxWidths fails unless every line of box is iw wide and one terminal line.
func checkBoxWidths(t *testing.T, box []string, iw int) {
	t.Helper()
	for i, l := range box {
		if strings.ContainsAny(l, "\n\r\t") {
			t.Fatalf("line %d has a line break or tab: %q", i, l)
		}
		if w := ansi.StringWidth(l); w != iw {
			t.Fatalf("line %d is %d wide, want %d: %q\n%s", i, w, iw, ansi.Strip(l), strings.Join(boxText(box), "\n"))
		}
	}
}

func important(name, display string) readmodel.CustomFieldView {
	return readmodel.CustomFieldView{GID: "f-" + name, Name: name, Type: readmodel.CFEnum, Display: display, Important: true}
}

// A card is 4 lines with only a short name (期日なし under it), 6 with everything: the due date
// and who, the tags and the fields in one line when they fit.
func TestCardShapeHeights(t *testing.T) {
	t.Parallel()
	_, m := cardModel(t)
	bare := &readmodel.TaskSummary{GID: "x1", Name: "短い"}
	box := m.cardBox(bare, 20, 20, cardToday, false)
	if len(box) != 4 || m.cardHeight(bare, 18, 20) != 4 {
		t.Fatalf("bare card %d lines (height %d):\n%s", len(box), m.cardHeight(bare, 18, 20), strings.Join(boxText(box), "\n"))
	}
	checkBoxWidths(t, box, 20)
	if got := boxText(box); got[0] != "╭"+strings.Repeat("─", 18)+"╮" || got[3] != "╰"+strings.Repeat("─", 18)+"╯" ||
		!strings.HasPrefix(got[1], "│短い ") || !strings.HasPrefix(got[2], "│期日なし ") {
		t.Fatalf("bare card:\n%s", strings.Join(got, "\n"))
	}

	full := &readmodel.TaskSummary{GID: "x2", Name: "見積もりを出す 取引先 A の分と 追加の作業", DueOn: "2026-11-20",
		Assignee: &readmodel.UserRef{GID: "u", Name: "山田"}, Tags: []string{"急ぎ", "外部"},
		CustomFields: []readmodel.CustomFieldView{important("優先度", "高")}}
	box = m.cardBox(full, 24, 20, cardToday, false)
	checkBoxWidths(t, box, 24)
	got := boxText(box)
	if len(got) != 6 || m.cardHeight(full, 22, 20) != 6 {
		t.Fatalf("full card %d lines:\n%s", len(got), strings.Join(got, "\n"))
	}
	if !strings.HasPrefix(got[3], "│11/20 · 山田 ") {
		t.Errorf("due line %q", got[3])
	}
	if !strings.HasPrefix(got[4], "│#急ぎ #外部 高 ") {
		t.Errorf("tags / fields:\n%s", strings.Join(got, "\n"))
	}
}

// A name of one, two and three lines' worth: the third is dropped and the second ends in ….
func TestCardNameWrap(t *testing.T) {
	t.Parallel()
	_, m := cardModel(t)
	for _, c := range []struct {
		name  string
		lines int
		cut   bool
	}{
		{"abc def", 1, false},
		{"abcdefg hij klmn", 1, false}, // (just as wide)
		{"abcdef ghijkl mnopq", 2, false},
		{"abcdef ghijkl mnopq rstuv wxyz abcdef ghijkl", 2, true},
		{strings.Repeat("あ", 30), 2, true}, // no spaces: cut by width
	} {
		rows := m.cardRows(&readmodel.TaskSummary{Name: c.name}, 16, 20)
		rows = rows[:len(rows)-1] // (期日なし)
		if len(rows) != c.lines {
			t.Errorf("%q: %d lines %v", c.name, len(rows), rows)
			continue
		}
		last := rows[len(rows)-1].text
		if strings.HasSuffix(last, "…") != c.cut {
			t.Errorf("%q: last line %q, cut %v", c.name, last, c.cut)
		}
		for _, r := range rows {
			if ansi.StringWidth(r.text) > 16 {
				t.Errorf("%q: %q wider than 16", c.name, r.text)
			}
		}
	}
}

// A Japanese name has no spaces: its first line is filled by width, not left with the ✓ of a
// task done or the ⌂ of a local one alone. The second is under the name, after a ✓.
func TestCardNameWrapNoSpaces(t *testing.T) {
	t.Parallel()
	_, m := cardModel(t)
	for _, c := range []struct {
		task   *readmodel.TaskSummary
		cw     int
		head   string
		second string
	}{
		{&readmodel.TaskSummary{Name: "見積もりを出す（取引先Aの分と、追加の作業）"}, 22, "見積もりを出す（取引先", "Aの分と、追加の作業）"},
		{&readmodel.TaskSummary{Name: "見積もりを出す（取引先Aの分と、追加の作業）", Completed: true}, 22, "✓ 見積もりを出す（取引", "  先Aの分と、追加の作…"},
		{&readmodel.TaskSummary{GID: "desk:0123456789abcdef", Name: "手元の作業をとても長い名前で書いたもの", Place: gid.PlaceDesk}, 20, "⌂ 手元の作業をとても", "長い名前で書いたもの"},
	} {
		rows := m.cardRows(c.task, c.cw, 20)
		if len(rows) != 3 || rows[0].text != c.head || ansi.StringWidth(rows[0].text) < c.cw-1 {
			t.Errorf("%q: %+v", c.task.Name, rows)
			continue
		}
		if rows[1].text != c.second {
			t.Errorf("%q: second line %q", c.task.Name, rows[1].text)
		}
	}
}

// Line breaks and tabs from Asana (a name, a field's value, a tag, an assignee) become
// spaces: every line stays iw wide and the height is what cardHeight says.
func TestCardControlCharacters(t *testing.T) {
	t.Parallel()
	_, m := cardModel(t)
	task := &readmodel.TaskSummary{Name: "一行目\n二行目\tタブ\r\n三", DueOn: "2026-11-20",
		Assignee: &readmodel.UserRef{Name: "山\n田\t太郎"}, Tags: []string{"a\nb", "\tc"},
		CustomFields: []readmodel.CustomFieldView{important("x", "値\n改行\tタブ")}}
	for _, iw := range []int{10, 14, 20, 30, 60} {
		box := m.cardBox(task, iw, 20, cardToday, true)
		checkBoxWidths(t, box, iw)
		if len(box) != m.cardHeight(task, iw-2, 20) {
			t.Fatalf("iw %d: %d lines, cardHeight %d", iw, len(box), m.cardHeight(task, iw-2, 20))
		}
	}
}

// An overdue open card has its due date in the overdue color; a done card's content is in
// the done style (and its due date too).
func TestCardColors(t *testing.T) {
	t.Parallel()
	_, m := cardModel(t)
	late := &readmodel.TaskSummary{Name: "遅れ", DueOn: "2026-11-10", Assignee: &readmodel.UserRef{Name: "me"}}
	box := m.cardBox(late, 24, 20, cardToday, false)
	due := shortDue(m.lang, late.DueOn, testNow)
	if !strings.Contains(box[2], m.st.overdue.Render(due)) {
		t.Errorf("overdue date not in the overdue color: %q", box[2])
	}
	done := &readmodel.TaskSummary{Name: "済み", Completed: true, DueOn: "2026-11-10"}
	box = m.cardBox(done, 24, 20, cardToday, false)
	if !strings.Contains(box[1], onBackground(m.st.done.Render(padRight("✓ 済み", 22)), m.st.itemBg)) {
		t.Errorf("done name not in the done style: %q", box[1])
	}
	if strings.Contains(box[2], m.st.overdue.Render(due)) {
		t.Errorf("a done card's date is overdue-colored: %q", box[2])
	}
}

// A local-only task among Asana's starts with ⌂ (in the local color); it has no assignee or
// tags, so its second line is the due date alone.
func TestCardLocalTask(t *testing.T) {
	t.Parallel()
	_, m := cardModel(t)
	task := &readmodel.TaskSummary{GID: "desk:0123456789abcdef", Name: "手元の作業", DueOn: "2026-11-20", Place: gid.PlaceDesk}
	box := m.cardBox(task, 24, 20, cardToday, false)
	got := boxText(box)
	if len(got) != 4 || !strings.HasPrefix(got[1], "│⌂ 手元の作業") {
		t.Fatalf("local card:\n%s", strings.Join(got, "\n"))
	}
	if strings.TrimSpace(strings.Trim(got[2], "│")) != shortDue(m.lang, task.DueOn, testNow) {
		t.Errorf("due line %q", got[2])
	}
	if !strings.Contains(box[1], strings.TrimSuffix(m.st.localText.Render(markLocal), "\x1b[m")) {
		t.Errorf("⌂ not in the local color: %q", box[1])
	}
	checkBoxWidths(t, box, 24)
}

// A GitHub item: its number and title, every assignee, its labels.
func TestCardGitHubItem(t *testing.T) {
	t.Parallel()
	_, m := cardModel(t)
	task := &readmodel.TaskSummary{GID: "gh:I_1", Name: "ログインを直す", Place: gid.PlaceGitHub,
		GitHub:       &readmodel.GitHubItem{Type: "issue", Repo: "o/repo", Number: 12, Assignees: []string{"alice", "bob\n"}, Labels: []string{"bug", "ui"}},
		CustomFields: []readmodel.CustomFieldView{important("x", "出さない")}}
	got := boxText(m.cardBox(task, 40, 20, cardToday, false))
	all := strings.Join(got, "\n")
	for _, want := range []string{"│repo#12 ログインを直す ", "│alice bob ", "│bug ui "} {
		if !strings.Contains(all, want) {
			t.Errorf("no %q:\n%s", want, all)
		}
	}
	if strings.Contains(got[1], "alice") || strings.Contains(all, "出さない") {
		t.Errorf("assignee in the name line or a field shown:\n%s", all)
	}
}

// The selected card has a heavy border: the color of the selection's bar with the board
// focused, that of the others without.
func TestCardSelected(t *testing.T) {
	t.Parallel()
	_, m := cardModel(t)
	task := &readmodel.TaskSummary{Name: "選んだ"}
	m.focus = paneList
	focused := m.cardBox(task, 20, 20, cardToday, true)
	if got := boxText(focused); !strings.HasPrefix(got[0], "┏━") || !strings.HasPrefix(got[1], "┃") || !strings.HasPrefix(got[2], "┃") || !strings.HasPrefix(got[3], "┗━") {
		t.Fatalf("selected:\n%s", strings.Join(got, "\n"))
	}
	top := "┏" + strings.Repeat("━", 18) + "┓"
	if focused[0] != lipgloss.NewStyle().Foreground(m.st.bar).Render(top) {
		t.Errorf("focused border not in the bar's color: %q", focused[0])
	}
	m.focus = paneSidebar
	if blurred := m.cardBox(task, 20, 20, cardToday, true); blurred[0] != lipgloss.NewStyle().Foreground(m.st.line).Render(top) {
		t.Errorf("unfocused border not muted: %q", blurred[0])
	}
}

// Too high for the column: the second line of tags and fields, then the first, then the due
// date, then the name's second line (the first then ends in …) are left out.
func TestCardTrimOrder(t *testing.T) {
	t.Parallel()
	_, m := cardModel(t)
	task := &readmodel.TaskSummary{Name: "abcdef ghijkl mnopq", DueOn: "2026-11-20",
		Assignee: &readmodel.UserRef{Name: "me"}, Tags: []string{"abcdefghijklm"},
		CustomFields: []readmodel.CustomFieldView{important("x", "高")}}
	kinds := func(rows int) []cardRowKind {
		var k []cardRowKind
		for _, r := range m.cardRows(task, 16, rows) {
			k = append(k, r.kind)
		}
		return k
	}
	for rows, want := range map[int][]cardRowKind{
		7: {cardRowName, cardRowName2, cardRowWho, cardRowTags, cardRowTags2},
		6: {cardRowName, cardRowName2, cardRowWho, cardRowTags},
		5: {cardRowName, cardRowName2, cardRowWho},
		4: {cardRowName, cardRowName2},
		3: {cardRowName},
	} {
		if got := kinds(rows); fmt.Sprint(got) != fmt.Sprint(want) {
			t.Errorf("rows %d: %v, want %v", rows, got, want)
		}
	}
	if r := m.cardRows(task, 16, 3); !strings.HasSuffix(r[0].text, "…") || ansi.StringWidth(r[0].text) > 16 {
		t.Errorf("rows 3: name %q", r[0].text)
	}
}

// A long assignee is cut so that the due date stays; with no room for both, the due date
// alone.
func TestCardLongAssigneeKeepsDue(t *testing.T) {
	t.Parallel()
	_, m := cardModel(t)
	task := &readmodel.TaskSummary{Name: "x", DueOn: "2026-11-20", Assignee: &readmodel.UserRef{Name: "山田太郎さんの長い名前"}}
	due := shortDue(m.lang, task.DueOn, testNow)
	r := m.cardRows(task, 12, 20)[1]
	if r.due != due || !strings.HasSuffix(r.text, "…") || ansi.StringWidth(r.text)+1+ansi.StringWidth(due) > 12 {
		t.Errorf("cw 12: %+v", r)
	}
	r = m.cardRows(task, ansi.StringWidth(due)+2, 20)[1]
	if r.text != "" || r.due != due {
		t.Errorf("no room: %+v", r)
	}
}

// Cards need a content width of 8 (a column 14 wide) and 3 rows (a column 6 high).
func TestCardModeEdges(t *testing.T) {
	t.Parallel()
	_, m := cardModel(t)
	for _, c := range []struct {
		w, visible, h int
		want          bool
	}{
		{13, 1, 20, false}, {14, 1, 20, true}, {27, 2, 20, false}, {28, 2, 20, true},
		{40, 1, 5, false}, {40, 1, 6, true},
	} {
		if got := m.boardCardMode(c.w, c.visible, c.h); got != c.want {
			t.Errorf("w %d visible %d h %d: %v, want %v", c.w, c.visible, c.h, got, c.want)
		}
	}
	m.board.lines = true
	if m.boardCardMode(100, 1, 30) {
		t.Error("the one-line view drew cards")
	}
}

// tallHarness is a board whose first column has 12 cards of different heights.
func tallHarness(t *testing.T, w, height int) *harness {
	t.Helper()
	st := fixtureStore(t)
	ref := func(g, n string) *asana.Ref { return &asana.Ref{GID: g, Name: n} }
	var tasks []asana.Task
	for i := range 12 {
		task := asana.Task{GID: fmt.Sprintf("c%02d", i), Name: fmt.Sprintf("カード%02d", i),
			Memberships: []asana.Membership{{Project: ref("p1", ""), Section: ref("s1", "")}}}
		if i%2 == 1 {
			task.Name += "とても長い名前で二行に折り返すもの" // (no space: cut by width)
			task.Assignee = ref("me", "Me")
			task.DueOn = "2026-11-20"
		}
		if i%3 == 0 {
			task.Tags = []asana.Ref{{GID: "tg", Name: "急ぎ"}}
		}
		tasks = append(tasks, task)
	}
	if err := st.UpsertTasks(context.Background(), tasks); err != nil {
		t.Fatal(err)
	}
	h := projectHarness(t, st, nil)
	h.send(tea.WindowSizeMsg{Width: w, Height: height})
	h.key("v", "v")
	h.m.board.lines = false
	h.m.focus = paneList
	return h
}

// wholeCards fails if the board shows a card cut in half (a top border without its bottom).
func wholeCards(t *testing.T, s, where string) {
	t.Helper()
	tops := strings.Count(s, "╭") + strings.Count(s, "┏")
	bottoms := strings.Count(s, "╰") + strings.Count(s, "┗")
	if tops != bottoms {
		t.Fatalf("%s: %d tops, %d bottoms:\n%s", where, tops, bottoms, s)
	}
}

// Pressing j down a column of cards of different heights keeps the selected card whole on
// screen, and the title counts the hidden cards above and below.
func TestCardScrollKeepsSelectedWhole(t *testing.T) {
	t.Parallel()
	h := tallHarness(t, 100, 24)
	s := h.screen()
	wholeCards(t, s, "start")
	if !strings.Contains(s, "↓") {
		t.Fatalf("no ↓ count with hidden cards:\n%s", s)
	}
	n := len(h.m.boardColumns()[0].tasks)
	for i := 1; i < n; i++ {
		h.key("j")
		s = h.screen()
		wholeCards(t, s, fmt.Sprintf("j %d", i))
		if !strings.Contains(s, "┏") || !strings.Contains(s, "┗") {
			t.Fatalf("j %d: the selected card is not whole on screen:\n%s", i, s)
		}
		name := ansi.Truncate(h.m.boardSelected().Name, 6, "")
		if !strings.Contains(s, "┃"+name) {
			t.Fatalf("j %d: %s not shown:\n%s", i, name, s)
		}
	}
	if !strings.Contains(s, "↑") || strings.Contains(s, "↓") {
		t.Fatalf("at the last card: want ↑ and no ↓:\n%s", s)
	}
	// the count above is the offset of the last card
	w := h.m.boardWidth()
	off := h.m.cardOffset(h.m.boardColumns()[0].tasks, n-1, h.m.boardColW(w, h.m.boardFitColumns(w, 3), 0)-6, boardColumnRows(h.m.boardColumnsHeight(h.m.bodyHeight())))
	if want := fmt.Sprintf("%d ↑%d", n, off); off == 0 || !strings.Contains(s, want) {
		t.Errorf("title: no %q:\n%s", want, s)
	}
}

// ctrl+f moves by the number of cards drawn whole from where the column starts now.
func TestCardPageKeys(t *testing.T) {
	t.Parallel()
	h := tallHarness(t, 100, 24)
	page := h.m.boardRows()
	if page < 1 || page >= boardColumnRows(h.m.boardColumnsHeight(h.m.bodyHeight())) {
		t.Fatalf("page %d: not the number of cards", page)
	}
	before := h.m.board.row
	h.key("ctrl+f")
	if h.m.board.row != before+page {
		t.Fatalf("ctrl+f: row %d, want %d", h.m.board.row, before+page)
	}
	wholeCards(t, h.screen(), "ctrl+f")
	h.m.board.lines = true
	if got, want := h.m.boardRows(), boardColumnRows(h.m.boardColumnsHeight(h.m.bodyHeight())); got != want {
		t.Errorf("one line: page %d, want %d", got, want)
	}
}

// A narrow terminal (a column under 14) or a low one draws one line per card, the choice
// kept; widening draws cards again.
func TestCardFallsBackToLines(t *testing.T) {
	t.Parallel()
	h := tallHarness(t, 100, 24)
	if !strings.Contains(h.screen(), "╭") && !strings.Contains(h.screen(), "┏") {
		t.Fatalf("no cards:\n%s", h.screen())
	}
	for _, size := range [][2]int{{13, 24}, {100, 7}} {
		h.send(tea.WindowSizeMsg{Width: size[0], Height: size[1]})
		w := h.m.boardWidth()
		if h.m.boardCardMode(w, h.m.boardFitColumns(w, 3), h.m.boardColumnsHeight(h.m.bodyHeight())) {
			t.Fatalf("%v: still cards (board %d wide, body %d high)", size, w, h.m.bodyHeight())
		}
		if s := h.screen(); strings.Contains(s, "┏") {
			t.Errorf("%v: cards drawn:\n%s", size, s)
		}
		if h.m.board.lines {
			t.Errorf("%v: the choice changed", size)
		}
	}
	h.send(tea.WindowSizeMsg{Width: 100, Height: 24})
	if !strings.Contains(h.screen(), "┏") {
		t.Errorf("widened: no cards:\n%s", h.screen())
	}
}

// v l switches the board between cards and one line, says so, remembers it, and a new start
// reads it back. (In the list it is the list's own two lines: TestListTwoLines…)
func TestBoardCardsToggle(t *testing.T) {
	t.Parallel()
	h, st := boardHarness(t)
	if h.m.board.lines {
		t.Fatal("the board does not start with cards")
	}
	h.key("}") // another layout key: the default (cards) is not written down
	if v, ok := savedLayout(t, st)["board_lines"]; ok {
		t.Fatalf("board_lines %v written for cards", v)
	}
	h.key("v", "l")
	if !h.m.board.lines || h.m.status != tBoardShownLines.In(h.m.lang) {
		t.Fatalf("v l: lines %v status %q", h.m.board.lines, h.m.status)
	}
	if v, ok := savedLayout(t, st)["board_lines"]; !ok || v != true {
		t.Fatalf("saved board_lines %v (%v)", v, ok)
	}
	h.key("esc")
	if s := h.screen(); strings.Contains(s, "┏") { // (╭ is also the panes' border)
		t.Fatalf("cards after v l:\n%s", s)
	}
	if h2 := projectHarness(t, st, nil); !h2.m.board.lines {
		t.Fatal("one line not restored")
	}
	h.key("v", "l")
	if h.m.board.lines || h.m.status != tBoardShownCards.In(h.m.lang) {
		t.Fatalf("v l again: lines %v status %q", h.m.board.lines, h.m.status)
	}
	if v, ok := savedLayout(t, st)["board_lines"]; ok {
		t.Fatalf("board_lines %v still written for cards", v)
	}
	h.key("esc")
	if !strings.Contains(h.screen(), "┏") {
		t.Fatalf("no cards after v l again:\n%s", h.screen())
	}
	if h3 := projectHarness(t, st, nil); h3.m.board.lines {
		t.Fatal("cards not restored")
	}

	h.m.focus = paneList
	h.key("v", "1") // back to the list
	if h.m.boardActive() {
		t.Fatal("still the board")
	}
	for _, a := range h.m.available() {
		if a.id == "board_cards" {
			t.Fatal("the board's cards offered in the list")
		}
	}
	lines := h.m.board.lines
	h.key("v", "l")
	if h.m.board.lines != lines {
		t.Fatal("v l in the list switched the board")
	}
}

// The board draws framed cards by default (design 8 章): on a start that remembers nothing,
// and with a layout written before board_lines existed.
func TestBoardDefaultIsCards(t *testing.T) {
	t.Parallel()
	h, st := boardHarness(t)
	if v := savedLayout(t, st); len(v) > 1 || len(v) == 1 && v["keys_notice"] != true { // (onStore's)
		t.Fatalf("a layout is remembered: %v", v)
	}
	if h.m.board.lines {
		t.Fatal("nothing remembered: not cards")
	}
	if s := h.screen(); !strings.Contains(s, "┏") {
		t.Fatalf("nothing remembered: no cards drawn:\n%s", s)
	}

	st2 := fixtureStore(t)
	if err := st2.SetLayoutState(t.Context(), `{"detail_ratio":40,"board_column":34}`); err != nil {
		t.Fatal(err)
	}
	if h := projectHarness(t, st2, nil); h.m.board.lines {
		t.Fatal("no board_lines: not cards")
	}
}
