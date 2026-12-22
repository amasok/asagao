package tui

import (
	"strings"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/amasok/asagao/internal/textdiff"
)

// The values before and after of an approval drawn as a difference (openspec tui-charm
// design-diff.md 4.4): a short field as "before → after" on one line with the changed
// characters marked, a long one as the lines it removes and adds.
//
// The values are visible (format.Visible) before they are compared, and textdiff returns
// only text of its input: no control of the terminal comes out of a difference. The
// difference is worked out once, when the approval is read (diffChanges, in the command
// of Prepare), never while drawing.

// fieldChange is one field an entry changes: its label, its values before and after as
// they are shown ("" when there is none), and their difference.
type fieldChange struct {
	label, before, after string
	diff                 []textdiff.Line
	whole                bool // too big to compare: every line before removed, every line after added
	diffed               bool
}

// diffChanges works out the differences of cs, drawing on bud.
func diffChanges(bud *textdiff.Budget, cs []fieldChange) {
	for i := range cs {
		var ok bool
		cs[i].diff, ok = textdiff.LinesIn(bud, cs[i].before, cs[i].after)
		cs[i].whole, cs[i].diffed = !ok, true
	}
}

// The marks of a difference on a terminal without colors.
const (
	delOpen, delClose = "[-", "-]"
	insOpen, insClose = "{+", "+}"
)

// hasDiffMark reports whether s holds one of the marks of a difference: an agent's value
// with them is not marked (it could make what does not change look changed).
func hasDiffMark(s string) bool {
	for _, mk := range []string{delOpen, delClose, insOpen, insClose} {
		if strings.Contains(s, mk) {
			return true
		}
	}
	return false
}

// diffLabelWidth is the column of the fields' names: 8, or 6 in a narrow pane.
func diffLabelWidth(inner int) int {
	if inner < 90 {
		return 6
	}
	return 8
}

// changeLines are the lines of the fields cs, none wider than inner.
func (m *Model) changeLines(cs []fieldChange, inner int) []string {
	out, _ := m.changeLinesCut(cs, inner)
	return out
}

// changeLinesCut is changeLines, and whether a changed line of a field was left out
// (maxDiffRows): then not everything approved is shown.
func (m *Model) changeLinesCut(cs []fieldChange, inner int) (out []string, cut bool) {
	labelW := diffLabelWidth(inner)
	if m.verbs() { // (優先度 beside its value when narrow too: board 6-1)
		labelW = 8
	}
	valW := max(8, inner-labelW)
	indent := strings.Repeat(" ", labelW)
	for _, c := range cs {
		if !c.diffed { // (not read through Prepare, as in a test: worked out here, bounded by Lines' own limits)
			var ok bool
			c.diff, ok = textdiff.Lines(c.before, c.after)
			c.whole = !ok
		}
		prefix := padRight(c.label, labelW)
		if ansi.StringWidth(c.label) > labelW-2 { // a long name: on its own line
			out = append(out, c.label)
			prefix = indent
		} else if m.verbs() { // (board 6-1)
			prefix = m.st.dim.Render(prefix)
		}
		if s, ok := m.shortChange(c, valW); ok {
			out = append(out, prefix+s)
			continue
		}
		del, ins := textdiff.Count(c.diff)
		out = append(out, prefix+m.st.dim.Render(tApvLineCounts.F(m.lang, del, ins)))
		if c.whole {
			for _, s := range wrapLines(tApvTooBig.In(m.lang), valW) {
				out = append(out, indent+m.st.today.Render(s))
			}
		}
		rows, rowsCut := m.diffRows(c.diff, valW)
		cut = cut || rowsCut
		for _, row := range rows {
			out = append(out, indent+row)
		}
	}
	return out, cut
}

// emptyValue is the value shown for none.
func (m *Model) emptyValue(s string) string {
	if s == "" {
		return tApvEmptyValue.In(m.lang)
	}
	return s
}

// shortChange is c as "before → after" on one line valW wide, when it is short: no line
// break, no → of its own (it could not be told from the one between), and it fits.
func (m *Model) shortChange(c fieldChange, valW int) (string, bool) {
	if c.whole || strings.Contains(c.before+c.after, "\n") || strings.Contains(c.before+c.after, "→") {
		return "", false
	}
	before, after := m.emptyValue(c.before), m.emptyValue(c.after)
	var del, ins []textdiff.Span
	if c.before != "" && c.after != "" && len(c.diff) == 2 && c.diff[0].Op == textdiff.Delete && c.diff[1].Op == textdiff.Insert {
		del, ins = c.diff[0].Spans, c.diff[1].Spans
	}
	marks := !hasDiffMark(c.before) && !hasDiffMark(c.after)
	changed := c.before != c.after && c.before != "" && c.after != "" // ((なし) → a value is told by the arrow)
	b := m.spansText(before, del, textdiff.Delete, marks, changed)
	a := m.spansText(after, ins, textdiff.Insert, marks, changed)
	s := b + " → " + a
	if ansi.StringWidth(s) > valW {
		return "", false
	}
	return s, true
}

// spansText is a value of a short field with its changed characters marked (the whole
// value when it was not compared by characters).
func (m *Model) spansText(text string, spans []textdiff.Span, op textdiff.Op, marks, changed bool) string {
	word := lipgloss.NewStyle().Foreground(m.st.chipText).Background(m.st.diffDelWord)
	open, cl := delOpen, delClose
	if op == textdiff.Insert {
		word = word.Background(m.st.diffAddWord)
		open, cl = insOpen, insClose
	}
	if !changed {
		return text
	}
	if spans == nil {
		spans = []textdiff.Span{{Op: op, Text: text}}
	}
	var sb strings.Builder
	for _, s := range spans {
		switch {
		case s.Op == textdiff.Equal:
			sb.WriteString(s.Text)
		case m.noColor && marks:
			sb.WriteString(open + s.Text + cl)
		case m.noColor:
			sb.WriteString(s.Text)
		default:
			sb.WriteString(word.Render(s.Text))
		}
	}
	return sb.String()
}

// conflictLine is a conflicting value here (mine) and there (theirs, in Asana or GitHub)
// with their changed characters marked (openspec tui-charm design-3.md 1.1): mine's on
// diffAddWord, theirs' on diffDelWord; without colors in {+…+} and [-…-], unless either
// value holds such a mark (then neither is marked). The values are on one line and safe
// for the terminal (format.ConflictValues); bud bounds the work, and a value too long for
// it is marked whole. An empty value is shown as none and not marked.
func (m *Model) conflictLine(mine, theirs string, bud *textdiff.Budget) (string, string) {
	if mine == "" || theirs == "" || mine == theirs {
		return m.emptyValue(mine), m.emptyValue(theirs)
	}
	var del, ins []textdiff.Span
	if spans, ok := textdiff.CharsIn(bud, theirs, mine); ok {
		for _, s := range spans {
			switch s.Op {
			case textdiff.Equal:
				del, ins = append(del, s), append(ins, s)
			case textdiff.Delete:
				del = append(del, s)
			case textdiff.Insert:
				ins = append(ins, s)
			}
		}
	}
	marks := !hasDiffMark(mine) && !hasDiffMark(theirs)
	return m.spansText(mine, ins, textdiff.Insert, marks, true), m.spansText(theirs, del, textdiff.Delete, marks, true)
}

// seg is a piece of a line of a difference: changed or not.
type seg struct {
	text    string
	changed bool
}

// maxDiffRows is the most rows the difference of one field is drawn in: past it, one line
// says how many lines of the difference are left out (a huge value is not walked whole).
const maxDiffRows = 2000

// diffContext is how many unchanged lines are kept before and after a change: the rest of
// a run of unchanged lines is one line "… N 行同じ".
const diffContext = 3

// sameRuns are the runs of unchanged lines folded (by the index of their first line: how
// many lines), so that the changed lines come first within maxDiffRows. A difference with
// no change is not folded.
func sameRuns(lines []textdiff.Line) map[int]int {
	runs := map[int]int{}
	if !changedFrom(lines, 0) {
		return runs
	}
	for s := 0; s < len(lines); {
		if lines[s].Op != textdiff.Equal {
			s++
			continue
		}
		e := s
		for e < len(lines) && lines[e].Op == textdiff.Equal {
			e++
		}
		head, tail := 0, 0
		if s > 0 {
			head = diffContext
		}
		if e < len(lines) {
			tail = diffContext
		}
		if n := e - s - head - tail; n >= 2 {
			runs[s+head] = n
		}
		s = e
	}
	return runs
}

// changedFrom reports whether lines[i:] removes or adds a line.
func changedFrom(lines []textdiff.Line, i int) bool {
	for _, l := range lines[i:] {
		if l.Op != textdiff.Equal {
			return true
		}
	}
	return false
}

// diffRows are the lines of a line difference, valW wide: each starts with its mark
// ("- ", "+ ", or two spaces), wrapped between graphemes before it is colored, and the
// lines it wraps to start with the same mark and keep the line's background. Unchanged
// lines are kept only around a change (sameRuns). At most maxDiffRows of them, then the
// line of how many are left out; cut is true when a changed line is not (fully) shown.
func (m *Model) diffRows(lines []textdiff.Line, valW int) (out []string, cut bool) {
	plain := unmarkedPairs(lines)
	runs := sameRuns(lines)
	textW := max(4, valW-2)
	left := func(i int) ([]string, bool) { // lines[i:] are not drawn
		return append(out, m.rowsLeft(len(lines)-i)), changedFrom(lines, i)
	}
	for i := 0; i < len(lines); i++ {
		if len(out) >= maxDiffRows {
			return left(i)
		}
		if n := runs[i]; n > 0 {
			out = append(out, m.st.dim.Render("  "+tApvSameLines.N(m.lang, n, n)))
			i += n - 1
			continue
		}
		l := lines[i]
		mark, base, word := "  ", m.st.dim, lipgloss.NewStyle()
		open, cl := "", ""
		switch l.Op {
		case textdiff.Delete:
			mark = "- "
			base = lipgloss.NewStyle().Background(m.st.diffDelLine)
			word = lipgloss.NewStyle().Foreground(m.st.chipText).Background(m.st.diffDelWord)
			open, cl = delOpen, delClose
		case textdiff.Insert:
			mark = "+ "
			base = lipgloss.NewStyle().Background(m.st.diffAddLine)
			word = lipgloss.NewStyle().Foreground(m.st.chipText).Background(m.st.diffAddWord)
			open, cl = insOpen, insClose
		}
		if m.verbs() { // (board 6-1: the lines in red and green, their changed words marked too)
			switch l.Op {
			case textdiff.Delete:
				base = lipgloss.NewStyle().Foreground(m.st.danger)
			case textdiff.Insert:
				base = lipgloss.NewStyle().Foreground(m.st.ok)
			default:
				base = lipgloss.NewStyle()
			}
		}
		segs := []seg{{text: l.Text}}
		if l.Spans != nil {
			segs = segs[:0]
			for _, s := range l.Spans {
				switch {
				case s.Op == textdiff.Equal:
					segs = append(segs, seg{text: s.Text})
				case m.noColor && !plain[i]:
					segs = append(segs, seg{text: open + s.Text + cl})
				case m.noColor:
					segs = append(segs, seg{text: s.Text})
				default:
					segs = append(segs, seg{text: s.Text, changed: true})
				}
			}
		}
		rows, full := wrapSegs(segs, textW, maxDiffRows-len(out))
		for _, row := range rows {
			var sb strings.Builder
			sb.WriteString(base.Render(mark))
			w := 0
			for _, s := range row {
				w += ansi.StringWidth(s.text)
				if s.changed {
					sb.WriteString(word.Render(s.text))
				} else {
					sb.WriteString(base.Render(s.text))
				}
			}
			if l.Op != textdiff.Equal && !m.noColor { // the line's background to the edge
				sb.WriteString(base.Render(strings.Repeat(" ", max(0, textW-w))))
			}
			out = append(out, sb.String())
		}
		if !full { // line i was cut: it and the lines after are left out
			return left(i)
		}
	}
	return out, false
}

// rowsLeft is the line that says n lines of a difference are left out (maxDiffRows).
func (m *Model) rowsLeft(n int) string {
	return m.st.today.Render(tApvRowsLeft.N(m.lang, n, n))
}

// unmarkedPairs are the lines (by index) whose pair holds a mark of a difference: neither
// line of the pair is marked (design-diff.md 4.4). The pairs are as textdiff makes them:
// in a run of changes, the removed lines with the added ones, in order.
func unmarkedPairs(lines []textdiff.Line) map[int]bool {
	plain := map[int]bool{}
	for i := 0; i < len(lines); {
		if lines[i].Op != textdiff.Delete {
			if hasDiffMark(lines[i].Text) {
				plain[i] = true
			}
			i++
			continue
		}
		d := i
		for i < len(lines) && lines[i].Op == textdiff.Delete {
			i++
		}
		in := i
		for i < len(lines) && lines[i].Op == textdiff.Insert {
			i++
		}
		for k := d; k < i; k++ {
			if hasDiffMark(lines[k].Text) {
				plain[k] = true
			}
		}
		for k := 0; k < in-d && in+k < i; k++ {
			if plain[d+k] || plain[in+k] {
				plain[d+k], plain[in+k] = true, true
			}
		}
	}
	return plain
}

// wrapSegs wraps segs at width columns, between graphemes (never inside one), into at
// most maxRows rows: the rest is not walked (a huge line costs only what is drawn). A line
// with nothing on it is one empty row. full is false when it stopped at maxRows.
func wrapSegs(segs []seg, width, maxRows int) (rows [][]seg, full bool) {
	rows = [][]seg{nil}
	w := 0
	full = true
	for _, s := range segs {
		var cur strings.Builder
		flush := func() {
			if cur.Len() > 0 {
				rows[len(rows)-1] = append(rows[len(rows)-1], seg{text: cur.String(), changed: s.changed})
				cur.Reset()
			}
		}
		textdiff.EachGrapheme(s.text, func(g string) bool {
			gw := ansi.StringWidth(g)
			if w+gw > width && w > 0 {
				flush()
				if len(rows) >= maxRows {
					full = false
					return false
				}
				rows = append(rows, nil)
				w = 0
			}
			cur.WriteString(g)
			w += gw
			return true
		})
		flush()
		if !full {
			return rows, false
		}
	}
	return rows, true
}
