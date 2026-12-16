package tui

import (
	"fmt"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/colorprofile"
	"github.com/charmbracelet/x/ansi"

	"github.com/amasok/asagao/internal/domain/gid"
	"github.com/amasok/asagao/internal/readmodel"
	"github.com/amasok/asagao/internal/ui/format"
)

// Issue #268: the colors of a card's text, its tags' chips and its border.

// The assignee is blue-green, a due date ahead green, today orange, past red, the fields
// muted; a done card's assignee and due date are muted.
func TestCardTextColorsByKind(t *testing.T) {
	_, m := cardModel(t)
	task := &readmodel.TaskSummary{Name: "色", DueOn: "2026-11-20", Assignee: &readmodel.UserRef{Name: "山田"},
		CustomFields: []readmodel.CustomFieldView{important("優先度", "高")}}
	box := m.cardBox(task, 24, 20, cardToday, false)
	due := shortDue(m.lang, task.DueOn, testNow)
	if !strings.Contains(box[2], m.st.who.Render("@山田")) || !strings.Contains(box[2], m.st.due.Render(due)) {
		t.Errorf("assignee / due ahead: %q", box[2])
	}
	if !strings.Contains(box[3], m.st.dim.Render(padRight("[高]", 22))) {
		t.Errorf("fields not muted: %q", box[3])
	}
	for _, c := range []struct {
		due   string
		style lipgloss.Style
	}{{cardToday, m.st.today}, {"2026-11-10", m.st.overdue}} {
		task.DueOn = c.due
		box = m.cardBox(task, 24, 20, cardToday, false)
		if !strings.Contains(box[2], c.style.Render(shortDue(m.lang, c.due, testNow))) {
			t.Errorf("due %s: %q", c.due, box[2])
		}
	}
	task.Completed = true
	box = m.cardBox(task, 24, 20, cardToday, false)
	if !strings.Contains(box[2], m.st.dim.Render("@山田")) || !strings.Contains(box[2], m.st.dim.Render(shortDue(m.lang, task.DueOn, testNow))) {
		t.Errorf("a done card's assignee / due not muted: %q", box[2])
	}
}

func chipStyle(hex, fg string) lipgloss.Style {
	return lipgloss.NewStyle().Background(lipgloss.Color(hex)).Foreground(lipgloss.Color(fg))
}

// A tag is a chip on its Asana color with dark text; no color, an unknown one and a GitHub
// label are gray chips; a done card's chips are gray.
func TestCardTagChips(t *testing.T) {
	_, m := cardModel(t)
	task := &readmodel.TaskSummary{Name: "札", Tags: []string{"赤", "黄", "無", "柄"}, TagColors: []string{"red", "yellow", "", "plaid"}}
	box := strings.Join(m.cardBox(task, 40, 20, cardToday, false), "\n")
	for _, want := range []string{
		chipStyle("#e8384f", "#1a1a1a").Render(" 赤 "),
		chipStyle("#eec300", "#1a1a1a").Render(" 黄 "),
		m.st.chipGray.Render(" 無 "),
		m.st.chipGray.Render(" 柄 "),
	} {
		if !strings.Contains(box, want) {
			t.Errorf("no %q in\n%q", want, box)
		}
	}
	gh := &readmodel.TaskSummary{Name: "gh", Place: gid.PlaceGitHub, GitHub: &readmodel.GitHubItem{Type: "issue", Repo: "o/r", Number: 1, Labels: []string{"bug"}}}
	if box := strings.Join(m.cardBox(gh, 40, 20, cardToday, false), "\n"); !strings.Contains(box, m.st.chipGray.Render(" bug ")) {
		t.Errorf("GitHub label not a gray chip: %q", box)
	}
	task.Completed = true
	box = strings.Join(m.cardBox(task, 40, 20, cardToday, false), "\n")
	if strings.Contains(box, "#e8384f") || strings.Contains(box, "232;56;79") || !strings.Contains(box, m.st.chipGray.Foreground(m.st.muted).Render(" 赤 ")) {
		t.Errorf("a done card's chips not gray: %q", box)
	}
}

// Dark text on every Asana color; the rule picks white on black.
func TestChipTextDark(t *testing.T) {
	for name, hex := range optionColors {
		if !chipTextDark(hex) {
			t.Errorf("%s (%s): white text", name, hex)
		}
	}
	if chipTextDark("#000000") || !chipTextDark("#ffffff") || !chipTextDark("nothex") {
		t.Error("black wants white text, white and not-a-hex dark")
	}
}

// Six tags 20 wide: two lines and +n; a chip wider than the card is cut with …; TagColors
// shorter than Tags does not fail.
func TestCardTagWrap(t *testing.T) {
	_, m := cardModel(t)
	task := &readmodel.TaskSummary{Name: "x", Tags: []string{"ひとつめ", "ふたつめ", "みっつめ", "よっつめ", "いつつめ", "むっつめ"}, TagColors: []string{"red"}}
	rows := m.cardRows(task, 20, 20)
	var tags []cardRow
	for _, r := range rows {
		if r.kind == cardRowTags || r.kind == cardRowTags2 {
			tags = append(tags, r)
		}
	}
	if len(tags) != 2 || tags[0].kind != cardRowTags || tags[1].kind != cardRowTags2 || tags[1].more == 0 || !strings.HasSuffix(tags[1].text, fmt.Sprintf(" +%d", tags[1].more)) {
		t.Fatalf("tag rows %+v", tags)
	}
	shown := len(tags[0].chips) + len(tags[1].chips)
	if shown+tags[1].more != 6 {
		t.Errorf("%d shown + %d more != 6", shown, tags[1].more)
	}
	for _, r := range tags {
		if w := ansi.StringWidth(r.text); w > 20 {
			t.Errorf("%q is %d wide", r.text, w)
		}
	}
	checkBoxWidths(t, m.cardBox(task, 22, 20, cardToday, false), 22)

	long := &readmodel.TaskSummary{Name: "x", Tags: []string{strings.Repeat("長", 20)}}
	r := m.cardRows(long, 16, 20)[1]
	if r.kind != cardRowTags || !strings.Contains(r.text, "…") || ansi.StringWidth(r.text) > 16 {
		t.Errorf("long chip %+v", r)
	}
	checkBoxWidths(t, m.cardBox(long, 18, 20, cardToday, false), 18)
}

// A card of 6 lines of content in 7 rows loses the fields; in 6 the tags' second line too,
// the first then ending in +n.
func TestCardTrimTags2(t *testing.T) {
	_, m := cardModel(t)
	task := &readmodel.TaskSummary{Name: "abcdef ghijkl mnopq", DueOn: "2026-11-20", Assignee: &readmodel.UserRef{Name: "me"},
		Tags:         []string{"aaaa", "bbbb", "cccc", "dddd"},
		CustomFields: []readmodel.CustomFieldView{important("x", "高")}}
	kinds := func(rows int) ([]cardRowKind, []cardRow) {
		var k []cardRowKind
		rs := m.cardRows(task, 16, rows)
		for _, r := range rs {
			k = append(k, r.kind)
		}
		return k, rs
	}
	all := []cardRowKind{cardRowName, cardRowName2, cardRowWho, cardRowTags, cardRowTags2, cardRowFields}
	if k, _ := kinds(8); fmt.Sprint(k) != fmt.Sprint(all) {
		t.Fatalf("rows 8: %v", k)
	}
	if k, _ := kinds(7); fmt.Sprint(k) != fmt.Sprint(all[:5]) {
		t.Errorf("rows 7: %v", k)
	}
	k, rs := kinds(6)
	if fmt.Sprint(k) != fmt.Sprint(all[:4]) {
		t.Fatalf("rows 6: %v", k)
	}
	if last := rs[3]; last.more == 0 || len(last.chips)+last.more != 4 || !strings.HasSuffix(last.text, fmt.Sprintf(" +%d", last.more)) {
		t.Errorf("rows 6: tags %+v", last)
	}
	if k, _ := kinds(5); fmt.Sprint(k) != fmt.Sprint(all[:3]) {
		t.Errorf("rows 5: %v", k)
	}
}

// The border is in the kind's color: gold milestone (◆ at the name's head, not after),
// purple approval, blue local among Asana's tasks, muted for a task and a GitHub item. A
// selected milestone has a heavy gold border even without the focus.
func TestCardKindBorder(t *testing.T) {
	_, m := cardModel(t)
	top := "╭" + strings.Repeat("─", 18) + "╮"
	gold := lipgloss.NewStyle().Foreground(m.st.milestone)
	for _, c := range []struct {
		name  string
		task  *readmodel.TaskSummary
		style lipgloss.Style
	}{
		{"milestone", &readmodel.TaskSummary{Name: "初回", ResourceSubtype: "milestone"}, gold},
		{"approval", &readmodel.TaskSummary{Name: "予算", ResourceSubtype: "approval"}, lipgloss.NewStyle().Foreground(m.st.approvalColor)},
		{"local", &readmodel.TaskSummary{GID: "desk:0123456789abcdef", Name: "手元", Place: gid.PlaceDesk}, lipgloss.NewStyle().Foreground(m.st.local)},
		{"plain", &readmodel.TaskSummary{Name: "普通"}, m.st.dim},
		{"github", &readmodel.TaskSummary{Name: "gh", ResourceSubtype: "approval", Place: gid.PlaceGitHub, GitHub: &readmodel.GitHubItem{Type: "issue", Repo: "o/r", Number: 1}}, m.st.dim},
	} {
		if box := m.cardBox(c.task, 20, 20, cardToday, false); box[0] != c.style.Render(top) {
			t.Errorf("%s: border %q", c.name, box[0])
		}
	}
	ms := &readmodel.TaskSummary{Name: "初回", ResourceSubtype: "milestone"}
	name, spans := m.cardName(ms)
	if !strings.HasPrefix(name, "☐ ◆ 初回") || strings.HasSuffix(name, "◆") || len(spans) != 1 || spans[0].role != spanMilestone {
		t.Errorf("milestone name %q spans %+v", name, spans)
	}
	m.focus = paneSidebar
	box := m.cardBox(ms, 20, 20, cardToday, true)
	if box[0] != gold.Render("┏"+strings.Repeat("━", 18)+"┓") || !strings.Contains(box[1], gold.Render("◆")) {
		t.Errorf("selected milestone: %q", box[:2])
	}
}

// On a terminal without colors the tags are #name.
func TestCardNoColorTags(t *testing.T) {
	_, m := cardModel(t)
	m.Update(tea.ColorProfileMsg{Profile: colorprofile.Ascii})
	if !m.noColor {
		t.Fatal("Ascii profile: noColor not set")
	}
	task := &readmodel.TaskSummary{Name: "x", Tags: []string{"急ぎ", "外部"}, TagColors: []string{"red", ""}}
	got := strings.Join(boxText(m.cardBox(task, 24, 20, cardToday, false)), "\n")
	if !strings.Contains(got, "#急ぎ #外部") {
		t.Errorf("no #names:\n%s", got)
	}
	m.Update(tea.ColorProfileMsg{Profile: colorprofile.TrueColor})
	if m.noColor {
		t.Error("TrueColor: noColor still set")
	}
}

// The colors go on the marks put there, not on ◆ or [承認待ち] in a task's own name; an
// approval's mark split over the name's two lines is colored on both.
func TestCardNameSpans(t *testing.T) {
	_, m := cardModel(t)
	plain := &readmodel.TaskSummary{Name: "◆ 予算 [承認待ち]"}
	if _, spans := m.cardName(plain); len(spans) != 0 {
		t.Errorf("plain task spans %+v", spans)
	}
	box := strings.Join(m.cardBox(plain, 30, 20, cardToday, false), "")
	if strings.Contains(box, lipgloss.NewStyle().Foreground(m.st.milestone).Render("◆")) || strings.Contains(box, m.st.approval.Render("[承認待ち]")) {
		t.Errorf("plain task's name colored: %q", box)
	}

	ap := &readmodel.TaskSummary{Name: "予算", ResourceSubtype: "approval"}
	mark := format.TaskBadges(m.lang, *ap)
	split := 0
	for cw := 8; cw <= 40; cw++ {
		rows := m.cardRows(ap, cw, 20)
		var pieces []string
		lines := 0
		for _, r := range rows {
			if r.kind != cardRowName && r.kind != cardRowName2 {
				continue
			}
			had := false
			for _, sp := range r.spans {
				if sp.role != spanApproval {
					t.Fatalf("cw %d: span %+v", cw, sp)
				}
				pieces = append(pieces, r.text[sp.start:sp.end])
				had = true
			}
			if had {
				lines++
			}
		}
		joined := strings.Join(pieces, "")
		cut := false
		for _, r := range rows {
			cut = cut || (r.kind <= cardRowName2 && strings.Contains(r.text, "…"))
		}
		if !strings.HasPrefix(mark, joined) || (!cut && joined != mark) {
			t.Errorf("cw %d: colored %q of %q (rows %+v)", cw, joined, mark, rows)
		}
		if lines == 2 && joined == mark {
			split++
			box := strings.Join(m.cardBox(ap, cw+2, 20, cardToday, false), "\n")
			for _, p := range pieces {
				if !strings.Contains(box, m.st.approval.Render(p)) {
					t.Errorf("cw %d: %q not purple: %q", cw, p, box)
				}
			}
		}
	}
	if split == 0 {
		t.Error("no width splits the approval's mark over two lines")
	}
}
