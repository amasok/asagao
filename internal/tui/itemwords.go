package tui

import (
	"strings"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/amasok/asagao/internal/domain/oneline"
	ghmodel "github.com/amasok/asagao/internal/github/model"
	"github.com/amasok/asagao/internal/readmodel"
)

// The words of verbs for what a task's row and card show under its name (Issue #326, openspec
// tui-verbs, boards 2-1, 3-3 and 8-4): 佐藤 花子, #文言, 高.

// styledWord is a word and its color.
type styledWord struct {
	text  string
	style lipgloss.Style
	chip  bool // drawn as the chip kind
	kind  chipKind
}

// whoWord is who does t, without the @ of classic ("": nobody).
func (m *Model) whoWord(t *readmodel.TaskSummary) string {
	who := cardWho(m.lang, t)
	if t.GitHub != nil {
		return strings.ReplaceAll(strings.TrimPrefix(who, "@"), " @", " ")
	}
	if t.Place.IsDesk() { // (@自分, @AI: whose words they are is told by the mark)
		return who
	}
	return strings.TrimPrefix(who, "@")
}

// tagWord is t's tags (a GitHub item's labels, which have no #): "#急ぎ #文言".
func tagWord(t *readmodel.TaskSummary) string {
	var out []string
	for _, c := range cardChips(t) {
		if t.GitHub == nil {
			c.name = "#" + c.name
		}
		out = append(out, c.name)
	}
	return strings.Join(out, " ")
}

// fieldWord is t's value of the field id: a choice as it is, in its option's color, another
// with the field's name.
func (m *Model) fieldWord(t *readmodel.TaskSummary, id string) (styledWord, bool) {
	name, value, color, choice := "", "", "", false
	if t.GitHub != nil {
		for _, f := range t.GitHub.Fields {
			if f.FieldID == id {
				name, value, color, choice = f.Name, f.Value, f.Color, f.Type == ghmodel.FieldSingleSelect || f.Type == ghmodel.FieldIteration
			}
		}
	} else {
		for _, f := range t.CustomFields {
			if f.GID == id {
				name, value, color, choice = f.Name, f.Display, f.Color, f.Type == readmodel.CFEnum || f.Type == readmodel.CFMultiEnum
			}
		}
	}
	w := styledWord{text: oneline.String(value), style: m.st.dim}
	if w.text == "" {
		return w, false
	}
	if !choice {
		w.text = oneline.String(name) + ":" + w.text
	} else if hex, ok := optionHex(color); ok {
		w.style = lipgloss.NewStyle().Foreground(lipgloss.Color(hex))
	}
	return w, true
}

// rowWords are t's values of the items shown but the due date, for the second line of a row:
// who does it (未割り当て: nobody), its tags, its fields' values; muted, as the board draws them.
func (m *Model) rowWords(t *readmodel.TaskSummary, items []string) []string {
	var out []string
	add := func(s string) {
		if s != "" {
			out = append(out, m.st.dim.Render(ansi.Truncate(s, listColFieldMax, "…")))
		}
	}
	for _, it := range items {
		switch it {
		case cardItemDue:
		case cardItemAssignee:
			who := m.whoWord(t)
			if who == "" && !t.Place.IsDesk() {
				who = tDetailUnassigned.In(m.lang)
			}
			add(who)
		case cardItemTags:
			add(tagWord(t))
		default:
			if w, ok := m.fieldWord(t, strings.TrimPrefix(it, cardItemField)); ok {
				add(w.text)
			}
		}
	}
	return out
}

// cardWords are the lines of a card under who does it, cw wide, at most lines of them: its
// first chip, its tags, then its fields' values, a space between; what does not fit is cut
// with ….
func (m *Model) cardWords(t *readmodel.TaskSummary, items []string, cw, lines int) []cardRow {
	var words []styledWord
	if chips := m.verbChips(t); len(chips) > 0 {
		words = append(words, styledWord{text: chips[0].text, chip: true, kind: chips[0].kind})
	}
	for _, it := range items {
		switch it {
		case cardItemDue, cardItemAssignee:
		case cardItemTags:
			for _, s := range strings.Fields(tagWord(t)) {
				words = append(words, styledWord{text: s, style: m.st.who})
			}
		default:
			if w, ok := m.fieldWord(t, strings.TrimPrefix(it, cardItemField)); ok {
				words = append(words, w)
			}
		}
	}
	var rows []cardRow
	for i, w := range words {
		if w.chip { // (as wide as it is drawn)
			w.text = ansi.Strip(m.chip(ansi.Truncate(w.text, max(1, cw-2), "…"), w.kind))
		}
		n := len(rows)
		if n > 0 && ansi.StringWidth(rows[n-1].text)+1+ansi.StringWidth(w.text) <= cw {
			rows[n-1].text += " " + w.text
			rows[n-1].words = append(rows[n-1].words, w)
			continue
		}
		if n == lines { // (what is left)
			last := &rows[n-1]
			if room := cw - ansi.StringWidth(last.text); room >= 2 {
				last.text += " …"
				last.words = append(last.words, styledWord{text: "…", style: m.st.dim})
			}
			break
		}
		w.text = ansi.Truncate(w.text, cw, "…")
		kind := cardRowTags
		if i > 0 {
			kind = cardRowTags2
		}
		rows = append(rows, cardRow{kind: kind, text: w.text, words: []styledWord{w}})
	}
	return rows
}

// renderWords draws a line of cardWords cw wide.
func (m *Model) renderWords(r cardRow, cw int, faded bool) string {
	parts := make([]string, len(r.words))
	for i, w := range r.words {
		if w.chip && !faded && !m.noColor {
			parts[i] = m.chip(strings.TrimSpace(w.text), w.kind)
			continue
		}
		if faded {
			w.style = m.st.dim
		}
		parts[i] = w.style.Render(w.text)
	}
	return strings.Join(parts, " ") + strings.Repeat(" ", max(0, cw-ansi.StringWidth(r.text)))
}
