package tui

import (
	"slices"
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/amasok/asagao/internal/app"
	"github.com/amasok/asagao/internal/domain/oneline"
	ghmodel "github.com/amasok/asagao/internal/github/model"
	"github.com/amasok/asagao/internal/readmodel"
	"github.com/amasok/asagao/internal/ui/format"
)

// The board's framed cards (Issue #259, design 2〜4 章): a box iw wide whose content, cw =
// iw-2 wide, is the name (one or two lines), the assignee and due date, the tags and the
// fields; a line with nothing in it is left out, so a card is 3 to 7 lines high.

// cardMinContent is the least content width (cw) a card is drawn at; a narrower column
// draws the one-line cards (design 4 章).
const cardMinContent = 8

// cardMinRows is the least number of lines a column has room for to draw cards: a border,
// a name and a border.
const cardMinRows = 3

// boardCardMode reports whether a board w wide with visible columns h high draws cards:
// chosen (not the one-line view), and the narrowest column (w/visible) and the height have
// room for one (design 4 章). Decided at every drawing, nothing is remembered.
func (m *Model) boardCardMode(w, visible, h int) bool {
	if m.board.lines || visible <= 0 {
		return false
	}
	return w/visible-6 >= cardMinContent && boardColumnRows(h) >= cardMinRows
}

// toggleBoardCards switches the board between framed cards and one line per card (', design
// 5 章) and remembers it.
func (m *Model) toggleBoardCards() tea.Cmd {
	m.board.lines = !m.board.lines
	m.status = tBoardShownCards.In(m.lang)
	if m.board.lines {
		m.status = tBoardShownLines.In(m.lang)
	}
	return m.saveLayout()
}

// cardRowKind is what a line of a card's content is, in the order they are left out when
// the card is too high: fields, tags, assignee, the name's second line (design 4 章).
type cardRowKind int

const (
	cardRowName cardRowKind = iota
	cardRowName2
	cardRowWho
	cardRowTags
	cardRowFields
)

// cardRow is a line of a card's content: its plain text (at most cw wide) and how it is
// drawn.
type cardRow struct {
	kind cardRowKind
	text string
	// due is the due date right-aligned at the end of a cardRowWho line ("" if none).
	due string
}

// cardName is the plain text of a task's card's name: the check, ⌂, the name and its marks
// (not the fields' marks: they have their own line).
func (m *Model) cardName(t *readmodel.TaskSummary) string {
	check := "☐"
	if t.Completed {
		check = "☑"
	}
	if t.SendingTo != "" {
		check = markSending
	}
	local := ""
	if t.Place.IsDesk() && !m.currentScope().local {
		local = markLocal + " "
	}
	name := oneline.String(t.Name)
	if t.GitHub != nil {
		name = githubCardTitle(m.lang, t)
	} else if badges := format.TaskBadges(m.lang, *t); badges != "" {
		name += " " + oneline.String(badges)
	}
	if t.Pending && !t.Place.IsDesk() {
		name += " " + markPending
	}
	if t.AwaitingApproval {
		name += " " + markAwaiting
	}
	if t.MaybeInAsana || t.MaybeOnGitHub {
		name += " " + tDeskMaybeCard.In(m.lang)
	}
	return check + " " + local + name
}

// cardWho is a card's assignees as one plain line: @name, or every @login of a GitHub item.
func cardWho(t *readmodel.TaskSummary) string {
	if t.GitHub != nil {
		return githubCardAssignees(t)
	}
	if t.Assignee != nil && t.Assignee.Name != "" {
		return "@" + oneline.String(t.Assignee.Name)
	}
	return ""
}

// cardTags is a card's tags (a GitHub item's labels) as #name separated by spaces.
func cardTags(t *readmodel.TaskSummary) string {
	names := t.Tags
	if t.GitHub != nil {
		names = t.GitHub.Labels
	}
	var parts []string
	for _, n := range names {
		if n = oneline.String(n); n != "" {
			parts = append(parts, "#"+n)
		}
	}
	return strings.Join(parts, " ")
}

// cardFieldText is a card's field line (and the one-line card's marks): when the project's
// cards' fields are not chosen, the important enum values as [値] (none for a GitHub item;
// design 2.1); when they are, the chosen fields with a value, of any type, in the order
// chosen: a choice as [値], another as 名前:値 (cardfields.go, design-fields.md 7.1).
func (m *Model) cardFieldText(t *readmodel.TaskSummary) string {
	chosen, ok := m.chosenCardFields()
	var parts []string
	part := func(choice bool, name, value string) {
		if value = oneline.String(value); value == "" {
			return
		}
		if choice {
			parts = append(parts, "["+value+"]")
		} else {
			parts = append(parts, oneline.String(name)+":"+value)
		}
	}
	switch {
	case !ok && t.GitHub != nil:
	case !ok:
		for _, f := range t.CustomFields {
			if app.CardFieldDefault(f) {
				part(true, f.Name, f.Display)
			}
		}
	case t.GitHub != nil:
		for _, id := range chosen {
			if i := slices.IndexFunc(t.GitHub.Fields, func(f readmodel.GitHubFieldValue) bool { return f.FieldID == id }); i >= 0 {
				f := t.GitHub.Fields[i]
				part(f.Type == ghmodel.FieldSingleSelect || f.Type == ghmodel.FieldIteration, f.Name, f.Value)
			}
		}
	default:
		for _, id := range chosen {
			if i := slices.IndexFunc(t.CustomFields, func(f readmodel.CustomFieldView) bool { return f.GID == id }); i >= 0 {
				f := t.CustomFields[i]
				part(f.Type == readmodel.CFEnum || f.Type == readmodel.CFMultiEnum, f.Name, f.Display)
			}
		}
	}
	return strings.Join(parts, " ")
}

// cardRows are the lines of a card cw wide that fit in rows lines of a column (borders
// included): every line with something in it, then left out from the bottom as design 4 章
// says until it fits.
func (m *Model) cardRows(t *readmodel.TaskSummary, cw, rows int) []cardRow {
	name := m.cardName(t)
	var out []cardRow
	if ansi.StringWidth(name) <= cw {
		out = append(out, cardRow{kind: cardRowName, text: name})
	} else {
		// At a space when the line is still more than half full; else (Japanese has no
		// spaces: Wrap would leave the line with only ☐) by width.
		first := ansi.Truncate(strings.SplitN(ansi.Wrap(name, cw, ""), "\n", 2)[0], cw, "")
		if !strings.HasPrefix(name, first) || ansi.StringWidth(strings.TrimRight(first, " "))*2 < cw {
			first = ansi.Truncate(name, cw, "")
		}
		rest := ""
		if strings.HasPrefix(name, first) { // (always: name is plain text)
			rest = strings.TrimLeft(name[len(first):], " ")
		}
		out = append(out, cardRow{kind: cardRowName, text: strings.TrimRight(first, " ")})
		if rest != "" {
			out = append(out, cardRow{kind: cardRowName2, text: "  " + ansi.Truncate(rest, cw-2, "…")})
		}
	}
	due := oneline.String(shortDue(m.lang, t.DueOn, m.deps.Now()))
	if who := cardWho(t); who != "" || due != "" {
		dueW := ansi.StringWidth(due)
		switch {
		case due == "":
			out = append(out, cardRow{kind: cardRowWho, text: ansi.Truncate(who, cw, "…")})
		case who == "" || cw < dueW+3: // no room for both: the due date stays
			out = append(out, cardRow{kind: cardRowWho, due: ansi.Truncate(due, cw, "…")})
		default:
			out = append(out, cardRow{kind: cardRowWho, text: ansi.Truncate(who, cw-dueW-1, "…"), due: due})
		}
	}
	if tags := cardTags(t); tags != "" {
		out = append(out, cardRow{kind: cardRowTags, text: ansi.Truncate(tags, cw, "…")})
	}
	if f := m.cardFieldText(t); f != "" {
		out = append(out, cardRow{kind: cardRowFields, text: ansi.Truncate(f, cw, "…")})
	}
	for len(out)+2 > rows && len(out) > 1 {
		last := out[len(out)-1]
		out = out[:len(out)-1]
		if last.kind == cardRowName2 { // the name in one line: cut where it ends
			out[0].text = ansi.Truncate(name, cw, "…")
		}
	}
	return out
}

// cardHeight is the height of t's card cw wide in a column with rows lines: what cardBox
// draws, counted without drawing.
func (m *Model) cardHeight(t *readmodel.TaskSummary, cw, rows int) int {
	return len(m.cardRows(t, cw, rows)) + 2
}

// cardBox draws t's card iw wide (borders included) in a column with rows lines. The
// selected card has a heavy border, in the accent color when the board has the focus.
func (m *Model) cardBox(t *readmodel.TaskSummary, iw, rows int, today string, selected bool) []string {
	cw := iw - 2
	border := m.st.dim
	tl, tr, bl, br, hz, vt := "╭", "╮", "╰", "╯", "─", "│"
	if selected {
		tl, tr, bl, br, hz, vt = "┏", "┓", "┗", "┛", "━", "┃"
		if m.focus == paneList {
			border = border.Foreground(m.st.accent)
		}
	}
	content := lipgloss.NewStyle()
	switch {
	case t.SendingTo != "":
		content = m.st.dim
	case t.Completed:
		content = m.st.done
	}
	local := t.Place.IsDesk() && !m.currentScope().local // (cardName's ⌂)
	side := border.Render(vt)
	lines := []string{border.Render(tl + strings.Repeat(hz, cw) + tr)}
	for _, r := range m.cardRows(t, cw, rows) {
		var s string
		switch r.kind {
		case cardRowName:
			text := padRight(r.text, cw)
			if before, after, ok := strings.Cut(text, markLocal); ok && local {
				s = content.Render(before) + m.st.localText.Render(markLocal) + content.Render(after)
			} else {
				s = content.Render(text)
			}
		case cardRowTags:
			s = m.st.dim.Render(padRight(r.text, cw))
		case cardRowWho:
			dueStyle := content
			if !t.Completed && t.SendingTo == "" && t.DueOn != "" && t.DueOn < today {
				dueStyle = m.st.overdue
			}
			pad := max(0, cw-ansi.StringWidth(r.text)-ansi.StringWidth(r.due))
			s = content.Render(r.text+strings.Repeat(" ", pad)) + dueStyle.Render(r.due)
		default:
			s = content.Render(padRight(r.text, cw))
		}
		lines = append(lines, side+s+side)
	}
	return append(lines, border.Render(bl+strings.Repeat(hz, cw)+br))
}

// cardOffset is the first card shown in a column whose card row is selected: 0 when the
// cards up to it fit in rows lines, else the least offset that puts it at the bottom
// (design 3 章). Only the cards above it that can be shown are counted.
func (m *Model) cardOffset(tasks []*readmodel.TaskSummary, row, cw, rows int) int {
	if row <= 0 || row >= len(tasks) {
		return 0
	}
	used := m.cardHeight(tasks[row], cw, rows)
	o := row
	for o > 0 {
		h := m.cardHeight(tasks[o-1], cw, rows)
		if used+h > rows {
			break
		}
		used += h
		o--
	}
	return o
}

// cardsFit is how many cards from offset are drawn whole in rows lines (the last that does
// not fit is not drawn by half).
func (m *Model) cardsFit(tasks []*readmodel.TaskSummary, offset, cw, rows int) int {
	used, n := 0, 0
	for r := offset; r < len(tasks); r++ {
		h := m.cardHeight(tasks[r], cw, rows)
		if used+h > rows {
			break
		}
		used += h
		n++
	}
	return n
}
