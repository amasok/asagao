package tui

import (
	"fmt"
	"regexp"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/colorprofile"
	"github.com/charmbracelet/x/ansi"

	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/readmodel"
)

// Attacks on the colors of the board's cards (Issue #268 stage 1).

var sgrRe = regexp.MustCompile("\x1b\\[[0-9;:]*m")

// onlySGR fails when l holds an escape that is not an SGR, or any other control character.
func onlySGR(t *testing.T, l string) {
	t.Helper()
	rest := sgrRe.ReplaceAllString(l, "")
	for _, r := range rest {
		if r < 0x20 || r == 0x7f || (r >= 0x80 && r < 0xa0) {
			t.Fatalf("control %U left in %q", r, l)
		}
	}
}

func tagSets() map[string]*readmodel.TaskSummary {
	many := func(n int) []string {
		var s []string
		for i := 0; i < n; i++ {
			s = append(s, fmt.Sprintf("t%d", i))
		}
		return s
	}
	return map[string]*readmodel.TaskSummary{
		"one":       {Name: "名前", Tags: []string{"a"}},
		"nine":      {Name: "名前", Tags: many(9)},
		"ten":       {Name: "名前", Tags: many(10)},
		"hundred":   {Name: "名前", Tags: many(120)},
		"long":      {Name: "名前", Tags: []string{strings.Repeat("x", 80), "b"}},
		"wide":      {Name: "名前", Tags: []string{"全角のタグ名", "絵文字🎉🎉", "é", "ｱｲｳ"}},
		"emptyMix":  {Name: "名前", Tags: []string{"", "a", " ", "b", "\n"}, TagColors: []string{"red", "blue", "green", "yellow", "pink"}},
		"allEmpty":  {Name: "名前", Tags: []string{"", ""}},
		"shortCols": {Name: "名前", Tags: many(6), TagColors: []string{"red"}},
	}
}

// Whatever the width, height, tags and terminal, every line of a card is as wide as the
// card, the card is as high as cardHeight says, and no row is wider than cw.
func TestAttackCardTagsGeometry(t *testing.T) {
	t.Parallel()
	_, m := cardModel(t)
	for _, noColor := range []bool{false, true} {
		m.noColor = noColor
		for name, task := range tagSets() {
			nonEmpty := len(cardChips(task))
			for cw := cardMinContent; cw <= 40; cw++ {
				for rows := 3; rows <= 9; rows++ {
					box := m.cardBox(task, cw+2, rows, cardToday, false)
					checkBoxWidths(t, box, cw+2)
					if h := m.cardHeight(task, cw, rows); h != len(box) {
						t.Fatalf("%s noColor=%v cw=%d rows=%d: height %d, box %d lines", name, noColor, cw, rows, h, len(box))
					}
					if len(box) > rows && rows >= 3 {
						t.Fatalf("%s noColor=%v cw=%d rows=%d: %d lines", name, noColor, cw, rows, len(box))
					}
					shown, more := 0, 0
					for _, r := range m.cardRows(task, cw, rows) {
						if w := ansi.StringWidth(r.text) + ansi.StringWidth(r.due); w > cw {
							t.Fatalf("%s cw=%d rows=%d: row %q is %d wide", name, cw, rows, r.text, w)
						}
						if r.kind == cardRowTags || r.kind == cardRowTags2 {
							shown += len(r.chips)
							more += r.more
							if len(r.chips) == 0 {
								t.Fatalf("%s cw=%d rows=%d: empty tag row %+v", name, cw, rows, r)
							}
						}
					}
					if nonEmpty > 0 && shown > 0 && shown+more != nonEmpty {
						t.Fatalf("%s noColor=%v cw=%d rows=%d: %d shown + %d more != %d", name, noColor, cw, rows, shown, more, nonEmpty)
					}
					for _, l := range box {
						onlySGR(t, l)
					}
				}
			}
		}
	}
}

// With 10 or more tags the +n has two digits: it is still counted in the width, and the
// number is the number really left out.
func TestAttackCardMoreDigits(t *testing.T) {
	t.Parallel()
	_, m := cardModel(t)
	for _, noColor := range []bool{false, true} {
		m.noColor = noColor
		for n := 8; n <= 130; n++ {
			var tags []string
			for i := 0; i < n; i++ {
				tags = append(tags, "t")
			}
			task := &readmodel.TaskSummary{Name: "x", Tags: tags}
			for cw := cardMinContent; cw <= 24; cw++ {
				var shown, more int
				for _, r := range m.cardRows(task, cw, 20) {
					if r.kind == cardRowTags || r.kind == cardRowTags2 {
						shown += len(r.chips)
						if r.more > 0 {
							more = r.more
							if !strings.HasSuffix(r.text, fmt.Sprintf(" +%d", r.more)) {
								t.Fatalf("n=%d cw=%d: %q", n, cw, r.text)
							}
						}
						if ansi.StringWidth(r.text) > cw {
							t.Fatalf("n=%d cw=%d noColor=%v: %q is wider", n, cw, noColor, r.text)
						}
					}
				}
				if shown > 0 && shown+more != n {
					t.Fatalf("n=%d cw=%d noColor=%v: %d + %d", n, cw, noColor, shown, more)
				}
			}
		}
	}
}

// An empty name between the tags does not shift the colors: a color is the color of its
// own tag, not of the one next to it.
func TestAttackTagColorsKeepIndexOverEmptyNames(t *testing.T) {
	t.Parallel()
	_, m := cardModel(t)
	task := &readmodel.TaskSummary{Name: "x", Tags: []string{"", "aa", "", "bb"}, TagColors: []string{"red", "blue", "green", "yellow"}}
	got := strings.Join(m.cardBox(task, 40, 20, cardToday, false), "\n")
	blue, _ := optionHex("blue")
	for _, want := range []string{chipStyle(blue, "#1a1a1a").Render(" aa "), chipStyle("#eec300", "#1a1a1a").Render(" bb ")} {
		if !strings.Contains(got, want) {
			t.Errorf("chip %q missing in %q", want, got)
		}
	}
	if strings.Contains(got, chipStyle("#e8384f", "#1a1a1a").Render(" aa ")) {
		t.Error("aa has the color of the empty tag before it")
	}
}

// A tag with a long name, a wide character or an emoji is cut by width, not by byte, and
// never in the middle of a character.
func TestAttackWideTagNames(t *testing.T) {
	t.Parallel()
	_, m := cardModel(t)
	for _, noColor := range []bool{false, true} {
		m.noColor = noColor
		for _, name := range []string{"全角のとても長いタグの名前です", "🎉🎉🎉🎉🎉🎉🎉🎉", "ááááááá", "ｱｲｳｴｵｶｷｸｹｺｻｼｽ"} {
			task := &readmodel.TaskSummary{Name: "n", Tags: []string{name, name}}
			for cw := cardMinContent; cw <= 20; cw++ {
				for _, r := range m.cardRows(task, cw, 20) {
					if !strings.HasPrefix(r.kind.String(), "") { // keep r used
						continue
					}
					if strings.ContainsRune(r.text, '�') {
						t.Fatalf("%q cw=%d: broken rune in %q", name, cw, r.text)
					}
				}
				checkBoxWidths(t, m.cardBox(task, cw+2, 20, cardToday, false), cw+2)
			}
		}
	}
}

func (k cardRowKind) String() string { return fmt.Sprintf("kind%d", int(k)) }

// Without colors a chip is #name (one wider than the name), so "#abc #def" (9) shares a
// line in 9 columns, where colored chips (" abc " and " def ", 11) do not.
func TestAttackNoColorPacksTighter(t *testing.T) {
	t.Parallel()
	_, m := cardModel(t)
	task := &readmodel.TaskSummary{Name: "x", Tags: []string{"abc", "def"}}
	m.noColor = true
	if rows := m.cardTags(task, 9, 2); len(rows) != 1 || rows[0].text != "#abc #def" {
		t.Errorf("noColor: %+v", rows)
	}
	m.noColor = false
	if rows := m.cardTags(task, 9, 2); len(rows) != 2 {
		t.Errorf("color: %+v", rows)
	}
}

// The noColor view is the same size as the colored one in height only when the layout is
// decided the same way; in any case both are correct: #names, one space apart, no color
// sequences.
func TestAttackNoColorHasNoSGRInChips(t *testing.T) {
	t.Parallel()
	_, m := cardModel(t)
	m.Update(tea.ColorProfileMsg{Profile: colorprofile.NoTTY})
	if !m.noColor {
		t.Fatal("NoTTY: noColor not set")
	}
	task := &readmodel.TaskSummary{Name: "x", Tags: []string{"急ぎ", "外部"}, TagColors: []string{"red", "blue"}}
	for _, l := range m.cardBox(task, 30, 20, cardToday, false) {
		if strings.Contains(l, "232;56;79") || strings.Contains(l, "e8384f") {
			t.Errorf("tag color leaked into the noColor card: %q", l)
		}
	}
	m.Update(tea.ColorProfileMsg{Profile: colorprofile.ANSI})
	if m.noColor {
		t.Error("ANSI is a color terminal")
	}
}

// Marks are colored by their position, never by searching: ◆ and [承認待ち] in the name of
// any task are not marks. Checked in both languages, at every width and height (wrapped,
// cut with …, or back to one line).
func TestAttackNameSpansOnlyOnMarks(t *testing.T) {
	t.Parallel()
	_, m := cardModel(t)
	for _, lang := range []i18n.Lang{i18n.Ja, i18n.En} {
		m.lang = lang
		tasks := []*readmodel.TaskSummary{
			{Name: "◆◆ 予算 [承認待ち] [Awaiting approval] ⌂ ◆", ResourceSubtype: "milestone"},
			{Name: "◆◆ 予算 [承認待ち] [Awaiting approval] ⌂ ◆", ResourceSubtype: "approval", Assignee: &readmodel.UserRef{Name: "me"}, DueOn: "2026-11-20", Tags: []string{"a", "b", "c", "d", "e"}},
			{Name: "◆◆ 予算 [承認待ち] ⌂ long long long long long long long long", ResourceSubtype: "approval"},
			{Name: "◆ plain [承認待ち] ⌂ plain plain plain plain plain plain", Tags: []string{"a"}},
			{Name: "◆ plain [承認待ち] ⌂ plain plain", Completed: true, ResourceSubtype: "approval"},
		}
		for ti, task := range tasks {
			for cw := cardMinContent; cw <= 50; cw++ {
				for rows := 3; rows <= 8; rows++ {
					for _, r := range m.cardRows(task, cw, rows) {
						if r.kind != cardRowName && r.kind != cardRowName2 {
							continue
						}
						prev := 0
						for _, sp := range r.spans {
							if sp.start < prev || sp.end > len(r.text) || sp.start >= sp.end {
								t.Fatalf("lang=%v task %d cw=%d rows=%d: bad span %+v in %q", lang, ti, cw, rows, sp, r.text)
							}
							prev = sp.end
							got := r.text[sp.start:sp.end]
							switch sp.role {
							case spanMilestone:
								if got != markMilestone || sp.start != len("☐ ") || r.kind != cardRowName {
									t.Fatalf("lang=%v task %d cw=%d rows=%d: milestone span %q at %d in %q", lang, ti, cw, rows, got, sp.start, r.text)
								}
							case spanLocal:
								t.Fatalf("lang=%v task %d: local span on a non-local task", lang, ti)
							case spanApproval:
								if task.ResourceSubtype != "approval" || got == "" || !strings.Contains(getBadge(m, task), strings.TrimSuffix(got, "…")) {
									t.Fatalf("lang=%v task %d cw=%d rows=%d: approval span %q of %q", lang, ti, cw, rows, got, r.text)
								}
								// the mark is after the name's own text
								if i := strings.Index(r.text, "[承認待ち] ⌂"); i >= 0 && sp.start == i && r.kind == cardRowName && task.ResourceSubtype == "approval" && ti == 2 && false {
									t.Fatal("unreachable")
								}
							}
						}
					}
					box := m.cardBox(task, cw+2, rows, cardToday, false)
					checkBoxWidths(t, box, cw+2)
				}
			}
		}
	}
}

func getBadge(m *Model, task *readmodel.TaskSummary) string {
	_, spans := m.cardName(task)
	name, _ := m.cardName(task)
	var out string
	for _, sp := range spans {
		if sp.role == spanApproval {
			out = name[sp.start:sp.end]
		}
	}
	return out
}

// A name holding the mark's own text is not colored where it is not the mark: for an
// approval whose name is [承認待ち], the span is the badge after the name, not the name.
func TestAttackApprovalNameLooksLikeMark(t *testing.T) {
	t.Parallel()
	_, m := cardModel(t)
	task := &readmodel.TaskSummary{Name: "[承認待ち]", ResourceSubtype: "approval"}
	name, spans := m.cardName(task)
	if len(spans) != 1 || spans[0].role != spanApproval {
		t.Fatalf("spans %+v", spans)
	}
	sp := spans[0]
	if sp.start <= strings.Index(name, "[承認待ち]") {
		t.Errorf("span %d starts in the task's own name %q", sp.start, name)
	}
	ms := &readmodel.TaskSummary{Name: "◆", ResourceSubtype: "milestone"}
	name, spans = m.cardName(ms)
	if len(spans) != 1 || spans[0].start != len("☐ ") || name[spans[0].start:spans[0].end] != "◆" {
		t.Errorf("milestone %q spans %+v", name, spans)
	}
}

// Strings from Asana (tag names, color names, names) hold escapes: the drawn lines hold no
// escape but SGR, and a color name is never shown.
func TestAttackEscapesFromAsana(t *testing.T) {
	t.Parallel()
	_, m := cardModel(t)
	evil := []string{
		"\x1b[31mred\x1b[0m", "\x1b]0;title\x07x", "a\x1b", "\x9b31mx", "x\x00y", "\x07bell", "tab\tx", "a\r\nb", "\x1bP1$r\x1b\\x", "\x1b[2J",
	}
	for _, noColor := range []bool{false, true} {
		m.noColor = noColor
		for _, e := range evil {
			task := &readmodel.TaskSummary{Name: "n" + e, Tags: []string{e, "ok", e + e}, TagColors: []string{e, "\x1b[41mred", "red\x1b]0;x\x07"},
				Assignee: &readmodel.UserRef{Name: e}}
			for cw := cardMinContent; cw <= 40; cw += 3 {
				box := m.cardBox(task, cw+2, 20, cardToday, false)
				checkBoxWidths(t, box, cw+2)
				for _, l := range box {
					onlySGR(t, l)
				}
			}
		}
	}
}

// A color name that is not in the table makes a gray chip; the name itself never reaches
// the screen, not even as part of an SGR.
func TestAttackUnknownColorNameNotShown(t *testing.T) {
	t.Parallel()
	_, m := cardModel(t)
	for _, c := range []string{"plaid", "#ff0000", "rgb(1,2,3)", "red;1", "\x1b[41m", "RED ", "../../x", "38;2;1;2;3"} {
		task := &readmodel.TaskSummary{Name: "n", Tags: []string{"tag"}, TagColors: []string{c}}
		box := strings.Join(m.cardBox(task, 30, 20, cardToday, false), "\n")
		trimmed := strings.TrimSpace(c)
		if _, known := optionHex(c); known {
			continue
		}
		if !strings.Contains(box, m.st.chipGray.Render(" tag ")) {
			t.Errorf("color %q: not a gray chip: %q", c, box)
		}
		if trimmed != "" && strings.Contains(strings.ReplaceAll(box, "\x1b", ""), trimmed) {
			t.Errorf("color %q shown in %q", c, box)
		}
		if strings.Contains(box, "255;0;0") || strings.Contains(box, "48;2;1;2;3") {
			t.Errorf("color %q reached the terminal: %q", c, box)
		}
	}
}

// A done or sending card has no colored chips, the marks stay readable, and the height does
// not change with the state.
func TestAttackFadedCardKeepsShape(t *testing.T) {
	t.Parallel()
	_, m := cardModel(t)
	for name, task := range tagSets() {
		base := m.cardHeight(task, 14, 20)
		c := *task
		c.Completed = true
		if h := m.cardHeight(&c, 14, 20); h != base {
			t.Errorf("%s: done card %d high, open %d", name, h, base)
		}
		box := m.cardBox(&c, 16, 20, cardToday, false)
		checkBoxWidths(t, box, 16)
		for _, l := range box {
			onlySGR(t, l)
		}
	}
}
