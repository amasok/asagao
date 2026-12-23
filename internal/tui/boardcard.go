package tui

import (
	"math"
	"slices"
	"strconv"
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/amasok/asagao/internal/domain/oneline"
	ghmodel "github.com/amasok/asagao/internal/github/model"
	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/readmodel"
	"github.com/amasok/asagao/internal/ui/format"
)

// The board's framed cards (Issue #259, design 2〜4 章; colors Issue #268): a box iw wide
// whose content, cw = iw-2 wide, is the name (one or two lines), the assignee and due date,
// the tags (one or two lines of chips) and the fields; a line with nothing in it is left
// out, so a card is 3 to 8 lines high.

// cardMinContent is the least content width (cw) a card is drawn at; a narrower column
// draws the one-line cards (design 4 章).
const cardMinContent = 8

// cardMinRows is the least number of lines a column has room for to draw cards: a border,
// a name and a border.
const cardMinRows = 3

// cardTagLines is the most lines of tag chips on a card (Issue #268 design 3 章).
const cardTagLines = 2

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
// the card is too high: fields, the tags' second line, the tags, assignee, the name's
// second line (Issue #268 design 5 章).
type cardRowKind int

const (
	cardRowName cardRowKind = iota
	cardRowName2
	cardRowWho
	cardRowTags
	cardRowTags2
	cardRowFields
)

// spanRole is what a colored part of a card's name is.
type spanRole int

const (
	spanLocal     spanRole = iota // ⌂, a local task among Asana's
	spanMilestone                 // ◆ before a milestone's name
	spanApproval                  // an approval's mark ([承認待ち] …)
	spanMuted                     // the marks and fields after a one-line card's name (cardLine)
)

// span is a part of a name line's text, bytes [start, end), drawn in its role's color.
// Made where the marks are put (cardName), never by searching the text: a task's name may
// hold ◆ or [承認待ち] itself (Issue #268 design 4 章).
type span struct {
	start, end int
	role       spanRole
}

// chip is a tag (a GitHub item's label) on a card: its plain name, maybe cut with …, and
// its Asana color name ("" for none).
type chip struct{ name, color string }

// cardRow is a line of a card's content: its plain text (at most cw wide) and how it is
// drawn.
type cardRow struct {
	kind cardRowKind
	text string
	// due is the due date right-aligned at the end of a cardRowWho line ("" if none).
	due string
	// lead: due comes first and text after it, muted (cardDueWho)
	lead bool
	// spans are the colored parts of a name line's text, in order.
	spans []span
	// chips are a tag line's tags; more (on the last tag line) is how many are left out,
	// shown as +n.
	chips []chip
	more  int
	// words are a tag line's in verbs, instead of chips (itemwords.go)
	words []styledWord
}

// taskKind is the kind of a task's card, which colors its border (Issue #268 design 4 章).
type taskKind int

const (
	kindPlain     taskKind = iota // a task, a custom type, a GitHub item: muted
	kindMilestone                 // gold
	kindApproval                  // purple
	kindLocal                     // a local task among Asana's: blue
)

// cardKind is t's card's kind: a GitHub item is always plain (a project's board would be all
// one color); a local task is blue only among Asana's tasks (where it shows ⌂).
func (m *Model) cardKind(t *readmodel.TaskSummary) taskKind {
	switch {
	case t.GitHub != nil:
		return kindPlain
	case t.ResourceSubtype == "milestone":
		return kindMilestone
	case t.ResourceSubtype == "approval":
		return kindApproval
	case t.Place.IsDesk() && !m.currentScope().local:
		return kindLocal
	}
	return kindPlain
}

// kindBorder is the style of t's card's border: its kind's color.
func (m *Model) kindBorder(t *readmodel.TaskSummary) lipgloss.Style {
	switch m.cardKind(t) {
	case kindMilestone:
		return lipgloss.NewStyle().Foreground(m.st.milestone)
	case kindApproval:
		return lipgloss.NewStyle().Foreground(m.st.approvalColor)
	case kindLocal:
		return lipgloss.NewStyle().Foreground(m.st.local)
	}
	return lipgloss.NewStyle().Foreground(m.st.line)
}

// dueStyle is the color of t's due date (the same in the list and on the board, Issue #268
// design 2 章): muted when done or being sent, red when past, orange today, green ahead.
func (m *Model) dueStyle(t *readmodel.TaskSummary, today string) lipgloss.Style {
	if m.verbs() { // (the same in the list and on the board: board 3-3)
		return m.listDueStyle(t, today)
	}
	switch {
	case t.Completed || t.SendingTo != "":
		return m.st.dim
	case t.DueOn != "" && t.DueOn < today:
		return m.st.overdue
	case t.DueOn == today:
		return m.st.today
	}
	return m.st.due
}

// cardName is the plain text of a task's card's name: the check, ⌂ or ◆, the name and its
// marks (not the fields' marks: they have their own line), with the parts to color.
func (m *Model) cardName(t *readmodel.TaskSummary) (string, []span) {
	check := "☐"
	if t.Completed {
		check = "☑"
	}
	if t.SendingTo != "" {
		check = markSending
	}
	s := check + " "
	if m.verbs() { // (board 3-3: no box before a name to do)
		switch {
		case t.SendingTo != "":
		case t.Completed:
			s = "✓ "
		default:
			s = ""
		}
	}
	if m.moving(t, 0) { // (taskorder.go)
		s = markMoving + " "
	}
	if t.Linked { // listed in this local project by reference (Issue #313, design.md 9.2)
		s = markLink + " " + s
	}
	t = m.missingNamed(t)
	var spans []span
	mark := func(text string, role spanRole) {
		spans = append(spans, span{start: len(s), end: len(s) + len(text), role: role})
		s += text
	}
	kind := m.cardKind(t)
	// ⌂ first among Asana's tasks, even on a milestone's (gold) card: as taskName puts them
	// (Issue #293, design.md 6.1).
	if t.GitHub == nil && t.Place.IsDesk() && !m.currentScope().local {
		mark(markLocal, spanLocal)
		s += " "
	}
	switch kind {
	case kindMilestone:
		mark(markMilestone, spanMilestone)
		s += " "
	}
	if t.GitHub != nil {
		s += githubCardTitle(m.lang, t)
	} else {
		s += oneline.String(t.Name)
		bt := *t
		bt.WaitingAgents = 0 // (the user's to do is ⧗AI N under the name, cardWho; Issue #296)
		badges := oneline.String(format.TaskBadges(m.lang, bt))
		if kind == kindMilestone { // ◆ is at the head
			badges = strings.TrimSpace(strings.TrimPrefix(badges, markMilestone))
		}
		if badges != "" {
			s += " "
			// An approval's mark is the first of its badges: [承認待ち].
			if i := strings.Index(badges, "]"); kind == kindApproval && strings.HasPrefix(badges, "[") && i > 0 {
				mark(badges[:i+1], spanApproval)
				badges = badges[i+1:]
			}
			s += badges
		}
	}
	if t.Pending && !t.Place.IsDesk() {
		s += " " + markPending
	}
	if t.AwaitingApproval && !m.verbs() { // (a chip there: cardWords)
		s += " " + markAwaiting
	}
	if t.MaybeInAsana || t.MaybeOnGitHub {
		s += " " + tDeskMaybeCard.In(m.lang)
	}
	return s, spans
}

// clipSpans are the parts of spans within bytes [from, to) of a text, moved by shift: the
// spans of a piece of the text put at another place.
func clipSpans(spans []span, from, to, shift int) []span {
	var out []span
	for _, sp := range spans {
		if s, e := max(sp.start, from), min(sp.end, to); s < e {
			out = append(out, span{start: s + shift, end: e + shift, role: sp.role})
		}
	}
	return out
}

// keptLen is how many bytes of orig the cut text keeps: cut is orig, or a prefix of it
// followed by ….
func keptLen(orig, cut string) int {
	if strings.HasPrefix(orig, cut) {
		return len(cut)
	}
	return len(strings.TrimSuffix(cut, "…"))
}

// cardWho is a card's assignees as one plain line: @name, every @login of a GitHub item, or
// a local-only task's own assignee and the agents waiting on it ("@自分 ⧗AI 2", Issue #296).
func cardWho(l i18n.Lang, t *readmodel.TaskSummary) string {
	if t.GitHub != nil {
		return githubCardAssignees(t)
	}
	if t.Place.IsDesk() {
		return strings.TrimSpace(deskAssigneeMark(l, t) + " " + deskAgentsWaitMark(l, t))
	}
	if t.Assignee != nil && t.Assignee.Name != "" {
		return "@" + oneline.String(t.Assignee.Name)
	}
	return ""
}

// cardChips are a card's tags (a GitHub item's labels, which have no color) with their
// colors. TagColors shorter than Tags (a summary made elsewhere) leaves the rest colorless.
func cardChips(t *readmodel.TaskSummary) []chip {
	names, colors := t.Tags, t.TagColors
	if t.GitHub != nil {
		names, colors = t.GitHub.Labels, nil
	}
	var out []chip
	for i, n := range names {
		if n = oneline.String(n); n == "" {
			continue
		}
		c := chip{name: n}
		if i < len(colors) {
			c.color = colors[i]
		}
		out = append(out, c)
	}
	return out
}

// cardTags are a card's tag lines cw wide, at most lines of them (Issue #268 design 3 章):
// the chips from the left, the next line when one does not fit; when some are left out,
// " +n" ends the last line (a chip is moved off it to make room, or the only one is cut).
// A chip is " name " (#name on a terminal without colors); one wider than cw is cut with ….
func (m *Model) cardTags(t *readmodel.TaskSummary, cw, lines int) []cardRow {
	chips := cardChips(t)
	if len(chips) == 0 || lines <= 0 {
		return nil
	}
	pad := 2
	if m.noColor {
		pad = 1
	}
	width := func(c chip) int { return ansi.StringWidth(c.name) + pad }
	fit := func(c chip, w int) chip {
		if width(c) > w {
			c.name = ansi.Truncate(c.name, max(0, w-pad), "…")
		}
		return c
	}
	rowWidth := func(row []chip) int {
		w := len(row) - 1
		for _, c := range row {
			w += width(c)
		}
		return w
	}
	var rows [][]chip
	placed := 0
	for _, c := range chips {
		c = fit(c, cw)
		if n := len(rows); n > 0 && rowWidth(rows[n-1])+1+width(c) <= cw {
			rows[n-1] = append(rows[n-1], c)
		} else if n < lines {
			rows = append(rows, []chip{c})
		} else {
			break
		}
		placed++
	}
	more := len(chips) - placed
	last := len(rows) - 1
	for more > 0 {
		pw := 2 + len(strconv.Itoa(more)) // " +n"
		row := rows[last]
		if rowWidth(row)+pw <= cw {
			break
		}
		if len(row) > 1 {
			rows[last] = row[:len(row)-1]
			more++
			continue
		}
		row[0] = fit(row[0], cw-pw)
		break
	}
	out := make([]cardRow, len(rows))
	for i, row := range rows {
		parts := make([]string, len(row))
		for j, c := range row {
			if m.noColor {
				parts[j] = "#" + c.name
			} else {
				parts[j] = " " + c.name + " "
			}
		}
		r := cardRow{kind: cardRowTags, text: strings.Join(parts, " "), chips: row}
		if i > 0 {
			r.kind = cardRowTags2
		}
		if i == last && more > 0 {
			r.more = more
			r.text += " +" + strconv.Itoa(more)
		}
		out[i] = r
	}
	return out
}

// cardFieldText is a card's field line (and the one-line card's marks): the fields of the
// shown items (#271 design.md 2 章) with a value, of any type, in their order: a choice as
// [値], another as 名前:値 (cardfields.go, design-fields.md 7.1).
func (m *Model) cardFieldText(t *readmodel.TaskSummary) string {
	return m.cardFieldTextOf(t, m.shownItems())
}

// cardFieldTextOf is cardFieldText with the shown items items.
func (m *Model) cardFieldTextOf(t *readmodel.TaskSummary, items []string) string {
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
	for _, it := range items {
		id, ok := strings.CutPrefix(it, cardItemField)
		if !ok {
			continue
		}
		if t.GitHub != nil {
			if i := slices.IndexFunc(t.GitHub.Fields, func(f readmodel.GitHubFieldValue) bool { return f.FieldID == id }); i >= 0 {
				f := t.GitHub.Fields[i]
				part(f.Type == ghmodel.FieldSingleSelect || f.Type == ghmodel.FieldIteration, f.Name, f.Value)
			}
		} else if i := slices.IndexFunc(t.CustomFields, func(f readmodel.CustomFieldView) bool { return f.GID == id }); i >= 0 {
			f := t.CustomFields[i]
			part(f.Type == readmodel.CFEnum || f.Type == readmodel.CFMultiEnum, f.Name, f.Display)
		}
	}
	return strings.Join(parts, " ")
}

// cardRows are the lines of a card cw wide that fit in rows lines of a column (borders
// included): every line with something in it, then left out from the bottom as design 5 章
// says until it fits.
func (m *Model) cardRows(t *readmodel.TaskSummary, cw, rows int) []cardRow {
	name, spans := m.cardName(t)
	var out []cardRow
	if ansi.StringWidth(name) <= cw {
		out = append(out, cardRow{kind: cardRowName, text: name, spans: spans})
	} else {
		// At a space when the line is still more than half full; else (Japanese has no
		// spaces: Wrap would leave the line with only ☐) by width.
		first := ansi.Truncate(strings.SplitN(wrapText(name, cw, ""), "\n", 2)[0], cw, "")
		if !strings.HasPrefix(name, first) || ansi.StringWidth(strings.TrimRight(first, " "))*2 < cw {
			first = ansi.Truncate(name, cw, "")
		}
		rest := ""
		if strings.HasPrefix(name, first) { // (always: name is plain text)
			rest = strings.TrimLeft(name[len(first):], " ")
		}
		text := strings.TrimRight(first, " ")
		out = append(out, cardRow{kind: cardRowName, text: text, spans: clipSpans(spans, 0, len(text), 0)})
		if rest != "" {
			at := len(name) - len(rest)
			indent := 2 // under the name, after the box
			if m.verbs() && !t.Completed && t.SendingTo == "" {
				indent = 0
			}
			cut := ansi.Truncate(rest, cw-indent, "…")
			out = append(out, cardRow{kind: cardRowName2, text: strings.Repeat(" ", indent) + cut,
				spans: clipSpans(spans, at, at+keptLen(rest, cut), indent-at)})
		}
	}
	items := m.shownItems() // (#271: what is not shown is left out)
	due, who := "", ""
	if shows(items, cardItemDue) {
		due = oneline.String(shortDue(m.lang, t.DueOn, m.deps.Now()))
	}
	if shows(items, cardItemAssignee) {
		who = cardWho(m.lang, t)
	}
	if m.verbs() {
		if r, ok := m.cardDueWho(t, items, due, who, cw); ok {
			out = append(out, r)
		}
	} else if who != "" || due != "" {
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
	if m.verbs() {
		out = append(out, m.cardWords(t, items, cw, cardTagLines)...)
	} else if shows(items, cardItemTags) {
		out = append(out, m.cardTags(t, cw, cardTagLines)...)
	}
	if f := m.cardFieldTextOf(t, items); f != "" && !m.verbs() {
		out = append(out, cardRow{kind: cardRowFields, text: ansi.Truncate(f, cw, "…")})
	}
	for len(out)+2 > rows && len(out) > 1 {
		last := out[len(out)-1]
		out = out[:len(out)-1]
		switch last.kind {
		case cardRowName2: // the name in one line: cut where it ends
			text := ansi.Truncate(name, cw, "…")
			out[0].text, out[0].spans = text, clipSpans(spans, 0, keptLen(name, text), 0)
		case cardRowTags2: // the tags in one line, +n counting the second's
			if m.verbs() {
				out[len(out)-1] = m.cardWords(t, items, cw, 1)[0]
			} else {
				out[len(out)-1] = m.cardTags(t, cw, 1)[0]
			}
		}
	}
	return out
}

// cardDueWho is the line under the name on a card of verbs (board 3-3): the due date, then
// who does it ("今日 · 佐藤 花子"), 未割り当て for nobody and 期日なし when there is neither.
func (m *Model) cardDueWho(t *readmodel.TaskSummary, items []string, due, who string, cw int) (cardRow, bool) {
	if who != "" {
		who = m.whoWord(t)
	} else if t.GitHub == nil && !t.Place.IsDesk() && due != "" && shows(items, cardItemAssignee) {
		who = tDetailUnassigned.In(m.lang)
	}
	if due == "" && who == "" {
		if t.GitHub != nil || !shows(items, cardItemDue) {
			return cardRow{}, false
		}
		return cardRow{kind: cardRowWho, text: ansi.Truncate(tDueNone.In(m.lang), cw, "…"), lead: true}, true
	}
	due = ansi.Truncate(due, cw, "…")
	if due != "" && who != "" {
		if room := cw - ansi.StringWidth(due) - 3; room >= 2 {
			who = " · " + ansi.Truncate(who, room, "…")
		} else {
			who = "" // no room for both: the due date stays
		}
	}
	return cardRow{kind: cardRowWho, text: ansi.Truncate(who, cw, "…"), due: due, lead: true}, true
}

// cardHeight is the height of t's card cw wide in a column with rows lines: what cardBox
// draws, counted without drawing.
func (m *Model) cardHeight(t *readmodel.TaskSummary, cw, rows int) int {
	return len(m.cardRows(t, cw, rows)) + 2
}

// cardBox draws t's card iw wide (borders included) in a column with rows lines. The border
// is in the card's kind's color (Issue #268 design 4 章); the selected card has a heavy
// one, a plain card's in the accent color when the board has the focus.
func (m *Model) cardBox(t *readmodel.TaskSummary, iw, rows int, today string, selected bool) []string {
	cw := iw - 2
	border := m.kindBorder(t)
	tl, tr, bl, br, hz, vt := "╭", "╮", "╰", "╯", "─", "│"
	if selected {
		tl, tr, bl, br, hz, vt = "┏", "┓", "┗", "┛", "━", "┃"
		if m.focus == paneList && m.cardKind(t) == kindPlain {
			border = border.Foreground(m.st.bar)
		}
	}
	faded := t.SendingTo != "" || t.Completed
	content, who := lipgloss.NewStyle(), m.st.who
	switch {
	case t.SendingTo != "":
		content, who = m.st.dim, m.st.dim
	case t.Completed:
		content, who = m.st.done, m.st.dim
	}
	side := border.Render(vt)
	lines := []string{border.Render(tl + strings.Repeat(hz, cw) + tr)}
	for _, r := range m.cardRows(t, cw, rows) {
		var s string
		switch r.kind {
		case cardRowName, cardRowName2:
			name := content
			if selected && !faded && m.verbs() && m.focus == paneList {
				name = m.st.headerScope
			}
			s = m.renderSpans(padRight(r.text, cw), r.spans, name, faded)
		case cardRowTags, cardRowTags2:
			s = m.renderChips(r, cw, faded)
			if len(r.words) > 0 {
				s = m.renderWords(r, cw, faded)
			}
		case cardRowWho:
			pad := max(0, cw-ansi.StringWidth(r.text)-ansi.StringWidth(r.due))
			s = who.Render(r.text) + strings.Repeat(" ", pad) + m.dueStyle(t, today).Render(r.due)
			if r.lead {
				s = m.dueStyle(t, today).Render(r.due) + m.st.dim.Render(r.text) + strings.Repeat(" ", pad)
			}
		default:
			s = m.st.dim.Render(padRight(r.text, cw))
		}
		if m.verbs() { // (board 3-3)
			bg := m.st.itemBg
			if selected && m.focus == paneList {
				bg = m.st.itemSelBg
			}
			s = onBackground(s, bg)
		}
		lines = append(lines, side+s+side)
	}
	return append(lines, border.Render(bl+strings.Repeat(hz, cw)+br))
}

// renderSpans draws text in content, its spans in their roles' colors (muted, as content,
// when the task is done or being sent; ⌂ stays blue).
func (m *Model) renderSpans(text string, spans []span, content lipgloss.Style, faded bool) string {
	var b strings.Builder
	at := 0
	for _, sp := range spans {
		if sp.start < at || sp.end > len(text) { // (never: spans are in order, in the text)
			continue
		}
		b.WriteString(content.Render(text[at:sp.start]))
		style := content
		switch {
		case sp.role == spanLocal:
			style = m.st.localText
		case sp.role == spanMuted:
			style = m.st.dim
		case faded:
		case sp.role == spanMilestone:
			style = lipgloss.NewStyle().Foreground(m.st.milestone)
		case sp.role == spanApproval:
			style = m.st.approval
		}
		b.WriteString(style.Render(text[sp.start:sp.end]))
		at = sp.end
	}
	if at < len(text) {
		b.WriteString(content.Render(text[at:]))
	}
	return b.String()
}

// renderChips draws a tag line cw wide: its chips one space apart, then +n (muted).
func (m *Model) renderChips(r cardRow, cw int, faded bool) string {
	parts := make([]string, len(r.chips))
	for i, c := range r.chips {
		parts[i] = m.tagChip(c.name, c.color, faded)
	}
	s := strings.Join(parts, " ")
	if r.more > 0 {
		s += m.st.dim.Render(" +" + strconv.Itoa(r.more))
	}
	return s + strings.Repeat(" ", max(0, cw-ansi.StringWidth(r.text)))
}

// tagChip draws a tag: " name " on its Asana color, the text dark or white whichever stands
// out more; gray for no color, a color this does not know (only the table's hex reaches the
// terminal), a GitHub label, or a done task (its text muted too). On a terminal without
// colors a chip could not be told from the text, so it is #name.
func (m *Model) tagChip(name, color string, faded bool) string {
	if m.noColor {
		return m.st.dim.Render("#" + name)
	}
	style := m.st.chipGray
	if faded {
		style = style.Foreground(m.st.muted)
	} else if hex, ok := optionHex(color); ok {
		fg := m.st.chipFg.light
		if chipTextDark(hex) {
			fg = m.st.chipFg.dark
		}
		style = lipgloss.NewStyle().Background(lipgloss.Color(hex)).Foreground(fg)
	}
	return style.Render(" " + name + " ")
}

// chipTextDark reports whether text on the background hex (#rrggbb) is clearer dark
// (#1a1a1a) than white: the higher WCAG contrast ratio. Not a hex: dark.
func chipTextDark(hex string) bool {
	bg, ok := luminance(hex)
	if !ok {
		return true
	}
	dark, _ := luminance("#1a1a1a")
	return (bg+0.05)/(dark+0.05) >= 1.05/(bg+0.05)
}

// luminance is the WCAG relative luminance of #rrggbb.
func luminance(hex string) (float64, bool) {
	h := strings.TrimPrefix(hex, "#")
	if len(h) != 6 {
		return 0, false
	}
	v, err := strconv.ParseUint(h, 16, 32)
	if err != nil {
		return 0, false
	}
	lin := func(c uint64) float64 {
		s := float64(c) / 255
		if s <= 0.04045 {
			return s / 12.92
		}
		return math.Pow((s+0.055)/1.055, 2.4)
	}
	return 0.2126*lin(v>>16&0xff) + 0.7152*lin(v>>8&0xff) + 0.0722*lin(v&0xff), true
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
