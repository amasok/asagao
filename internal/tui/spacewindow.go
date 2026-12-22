package tui

import (
	"slices"
	"strings"
	"unicode/utf8"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/amasok/asagao/internal/i18n"
)

// The space window of verbs (Issue #326, board 9-2): the actions without a key of their own
// in four groups, and every action by its name (/). classic keeps its menu (keymap.go).

// moreColumn is one group of the space window: its title, the key that opens it alone, and
// its rows.
type moreColumn struct {
	group, key, title string
	rows              []windowRow
}

// openMore opens the space window on all its groups.
func (m *Model) openMore() tea.Cmd {
	m.openOverlay(overlayMenu)
	m.win = window{kind: windowMore, cursor: -1}
	return tea.Batch(m.loadPlan(), m.prefetchTemplates()) // as the menu: recheck the 402 marks (#68) and the templates
}

// moreColumns are the groups shown, without those that have nothing to do here.
func (m *Model) moreColumns() []moreColumn {
	var out []moreColumn
	acts := m.available()
	for _, g := range verbGroups {
		if m.win.group != "" && m.win.group != g.id {
			continue
		}
		c := moreColumn{group: g.id, key: g.key, title: verbGroupTitle(m.lang, g.id)}
		add := func(a action, label string) {
			c.rows = append(c.rows, windowRow{key: a.key, label: label, act: func(m *Model) tea.Cmd { return m.runAction(a) }})
		}
		for _, h := range verbHomes { // (in the order of the board)
			if i := slices.IndexFunc(acts, func(a action) bool { return a.id == h.id && a.group == g.id }); i >= 0 {
				add(acts[i], moreLabel(m.lang, acts[i]))
			}
		}
		if g.id == groupKept {
			for _, a := range acts {
				if a.group == groupKept {
					add(a, a.label)
				}
			}
		}
		if len(c.rows) > 0 {
			out = append(out, c)
		}
	}
	return out
}

// moreLabel is a's name in the space window.
func moreLabel(l i18n.Lang, a action) string {
	if h, ok := verbHomeOf(a.id); ok && h.label != (i18n.Text{}) {
		return h.label.In(l)
	}
	return a.label
}

// actionNames are every name each action is found by: in both languages, in the space
// window, and as [keys] calls it.
func (m *Model) actionNames() map[string][]string {
	names := map[string][]string{}
	in := *m // (a copy: the commands running meanwhile read m.lang)
	for _, l := range []i18n.Lang{i18n.Ja, i18n.En} {
		in.lang = l
		for _, a := range in.actions() {
			names[a.id] = append(names[a.id], a.label, moreLabel(l, a), a.id)
		}
	}
	return names
}

// moreFound are the rows of the search by name: every action whose name (in either
// language, or as [keys] calls it) has the words typed, those that can be used here first.
func (m *Model) moreFound() []windowRow {
	usable := m.available()
	names := m.actionNames()
	q := strings.ToLower(strings.TrimSpace(m.win.search.query))
	var on, off []windowRow
	seen := map[string]bool{}
	for _, a := range slices.Concat(usable, m.withBindings(m.actions())) {
		if seen[a.id] || !slices.ContainsFunc(names[a.id], func(n string) bool { return strings.Contains(strings.ToLower(n), q) }) {
			continue
		}
		seen[a.id] = true
		row := windowRow{label: a.label, value: m.keysShown(a)}
		if h, ok := verbHomeOf(a.id); ok && h.keys.group != "" { // (as in its group)
			row.label = verbGroupTitle(m.lang, h.keys.group) + " › " + moreLabel(m.lang, a)
		}
		if slices.ContainsFunc(usable, func(b action) bool { return b.id == a.id }) {
			row.act = func(m *Model) tea.Cmd { return m.runAction(a) }
			on = append(on, row)
			continue
		}
		row.why = tMoreOff.In(m.lang)
		if a.needTask && m.actionTask() == nil {
			row.why = tMoreNeeds.In(m.lang)
		}
		off = append(off, row)
	}
	return append(on, off...)
}

// keysShown are the keys that reach a, for a list of actions: its direct keys, or its place
// with space or in a window ("" when classic has none).
func (m *Model) keysShown(a action) string {
	if len(a.shortcut) > 0 {
		return strings.Join(a.shortcut, " ")
	}
	if a.key == "" && !m.verbs() {
		return ""
	}
	return a.menuPath(m.verbs())
}

// moreRows are the rows the cursor moves through.
func (m *Model) moreRows() []windowRow {
	if m.win.search.typing {
		return m.moreFound()
	}
	var out []windowRow
	for _, c := range m.moreColumns() {
		out = append(out, c.rows...)
	}
	return out
}

func (m *Model) handleMoreKey(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	key := msg.String()
	switch key {
	case "up", "ctrl+p":
		m.win.cursor = max(0, m.win.cursor-1)
		return m, nil
	case "down", "ctrl+n":
		m.win.cursor = min(m.win.cursor+1, len(m.moreRows())-1)
		return m, nil
	case "enter":
		if rows := m.moreRows(); m.win.cursor >= 0 && m.win.cursor < len(rows) {
			return m, m.runMoreRow(rows[m.win.cursor])
		}
		return m, nil
	}
	if m.win.search.typing {
		m.typeMore(msg)
		return m, nil
	}
	switch key {
	case "esc", "backspace":
		if m.win.group == "" {
			m.closeOverlay(overlayMenu)
			return m, nil
		}
		m.win = window{kind: windowMore, cursor: -1}
		return m, nil
	case "/":
		m.win = window{kind: windowMore, search: pickerSearch{typing: true}}
		return m, nil
	case "space":
		return m, nil
	}
	cols := m.moreColumns()
	if m.win.group == "" {
		if i := slices.IndexFunc(cols, func(c moreColumn) bool { return c.key == key }); i >= 0 {
			m.win = window{kind: windowMore, group: cols[i].group, cursor: -1}
			return m, nil
		}
	}
	for _, c := range cols {
		if m.win.group == "" && c.key != "" { // (its key opens it first: space t d)
			continue
		}
		for _, r := range c.rows {
			if r.key == key {
				return m, m.runMoreRow(r)
			}
		}
	}
	if m.win.group == "" && slices.ContainsFunc(verbGroups, func(g struct{ id, key string }) bool { return g.key == key && g.key != "" }) {
		m.status = tMoreOff.In(m.lang) // (a group with nothing to do here)
		if key == "t" {
			m.status = tMoreNeeds.In(m.lang)
		}
		return m, nil
	}
	m.status = tMoreArrows.F(m.lang, key)
	return m, nil
}

// runMoreRow closes the window and does what r is; one that cannot be used says why.
func (m *Model) runMoreRow(r windowRow) tea.Cmd {
	if r.act == nil {
		m.status = r.label + ": " + r.why
		return nil
	}
	m.closeOverlay(overlayMenu)
	return r.act(m)
}

// typeMore types into the search by name; esc takes the words off, then ends the search.
func (m *Model) typeMore(msg tea.KeyPressMsg) {
	s := &m.win.search
	switch msg.String() {
	case "esc":
		if s.query == "" {
			m.win = window{kind: windowMore, cursor: -1}
			return
		}
		s.query = ""
	case "backspace", "ctrl+h":
		_, n := utf8.DecodeLastRuneInString(s.query)
		s.query = s.query[:len(s.query)-n]
	case "ctrl+w", "ctrl+u":
		s.query = ""
	default:
		t := typed(msg)
		if t == "" {
			return
		}
		s.query += t
		if utf8.RuneCountInString(s.query) > pickerQueryMax {
			s.query = string([]rune(s.query)[:pickerQueryMax])
		}
	}
	m.win.cursor, m.win.top = 0, 0
}

// renderMore draws the space window over back, at the bottom of the body, as wide as the
// screen.
func (m *Model) renderMore(back string, bodyH int) string {
	r := windowRect{w: m.width, maxH: bodyH, alone: m.width < windowOverWidth || bodyH < windowOverHeight}
	inner := max(1, r.w-4)
	var lines []string
	keep := -1
	title, right := tMoreTitle.In(m.lang), "/ "+m.st.dim.Render(tMoreFindEg.In(m.lang))
	switch {
	case m.win.search.typing:
		right = ""
		lines, keep = m.moreFoundLines(inner)
	default:
		if m.win.group != "" {
			title += " › " + verbGroupTitle(m.lang, m.win.group)
		}
		lines, keep = m.moreLines(inner)
	}
	lines, m.win.top = m.scrolled(lines, m.win.top, keep, r.maxH-2)
	h := 0
	if r.alone {
		h = r.maxH
	}
	r.y = r.maxH // (as low as it goes)
	return m.layWindow(back, m.box(title, right, lines, r.w, h, m.st.accent), r, bodyH)
}

// moreFoundLines are the words typed and the actions found; the line of the cursor.
func (m *Model) moreFoundLines(w int) ([]string, int) {
	lines := []string{"/ " + m.win.search.query + "▏", ""}
	rows := m.moreFound()
	if len(rows) == 0 {
		return append(lines, m.st.dim.Render(tMoreNone.In(m.lang))), -1
	}
	m.win.cursor = clamp(m.win.cursor, 0, len(rows)-1)
	keep := -1
	for i, r := range rows {
		if i == m.win.cursor {
			keep = len(lines)
		}
		lines = append(lines, m.windowRowLine(r, 0, w, i == m.win.cursor))
	}
	return lines, keep
}

// moreLines draws the groups side by side: four in a row, or two, or one, as they fit; the
// actions that keep their classic key below them. It also gives the line of the cursor.
func (m *Model) moreLines(w int) ([]string, int) {
	cols := m.moreColumns()
	var top []moreColumn
	var kept []windowRow
	for _, c := range cols {
		if c.group == groupKept {
			kept = c.rows
		} else {
			top = append(top, c)
		}
	}
	const gap = 3
	widest := 0
	for _, c := range top {
		for _, r := range c.rows {
			widest = max(widest, ansi.StringWidth(r.label)+3)
		}
	}
	fit := func(n int) (int, bool) {
		cw := (w - gap*(n-1)) / n
		return cw, cw >= widest
	}
	n := 1
	for _, k := range []int{4, 2} {
		if _, ok := fit(k); ok {
			n = k
			break
		}
	}
	cw, _ := fit(n)
	cw = max(1, cw)

	var out []string
	keep, at := -1, 0 // at: the row, as moreRows counts them
	// place draws cells side by side in columns cw wide; rows below the first line (head) of
	// each column count as rows
	put := func(block [][]string) {
		high := 0
		for _, c := range block {
			high = max(high, len(c))
		}
		for i := range high {
			var b strings.Builder
			for j, c := range block {
				cell := ""
				if i < len(c) {
					cell = ansi.Truncate(c[i], cw, "…")
				}
				if j < len(block)-1 {
					cell = padRight(cell, cw+gap)
				}
				b.WriteString(cell)
			}
			out = append(out, b.String())
		}
	}
	for len(top) > 0 {
		k := min(n, len(top))
		if len(out) > 0 {
			out = append(out, "")
		}
		var block [][]string
		for _, c := range top[:k] {
			head := c.title
			if c.key != "" && m.win.group == "" {
				head = c.key + "  " + head
			}
			cell := []string{m.st.paneTitle.Render(head)}
			for _, r := range c.rows {
				if at == m.win.cursor {
					keep = len(out) + len(cell)
				}
				cell = append(cell, m.windowRowLine(r, 1, cw, at == m.win.cursor))
				at++
			}
			block = append(block, cell)
		}
		put(block)
		top = top[k:]
	}
	if len(kept) > 0 {
		if len(out) > 0 {
			out = append(out, "")
		}
		out = append(out, m.st.paneTitle.Render(verbGroupTitle(m.lang, groupKept)))
		// (their names are the long ones of classic: as many columns as they fit in)
		widest = 0
		for _, r := range kept {
			widest = max(widest, ansi.StringWidth(r.label)+3)
		}
		for n = 4; n > 1; n-- {
			if _, ok := fit(n); ok {
				break
			}
		}
		cw, _ = fit(n)
		cw = max(1, cw)
		if n == 1 { // (one that does not fit goes on on the next line)
			for _, r := range kept {
				if at == m.win.cursor {
					keep = len(out)
				}
				parts := hang("", r.label, cw-3)
				r.label = parts[0]
				out = append(out, m.windowRowLine(r, 1, cw, at == m.win.cursor))
				for _, p := range parts[1:] {
					out = append(out, "   "+p)
				}
				at++
			}
			return out, keep
		}
		per := (len(kept) + n - 1) / n // down the columns, as the groups are read
		block := make([][]string, 0, n)
		for i, r := range kept {
			if i%per == 0 {
				block = append(block, nil)
			}
			if at == m.win.cursor {
				keep = len(out) + i%per
			}
			c := len(block) - 1
			block[c] = append(block[c], m.windowRowLine(r, 1, cw, at == m.win.cursor))
			at++
		}
		put(block)
	}
	return out, keep
}

// moreFooter are the hints of the space window.
func (m *Model) moreFooter() [][2]string {
	l := m.lang
	switch {
	case m.win.search.typing:
		return [][2]string{{"↑ ↓", tFootMove.In(l)}, {"enter", tFootChoose.In(l)}, {"esc", tFootBack.In(l)}}
	case m.win.group != "":
		return [][2]string{{"/", tMoreFind.In(l)}, {"↑ ↓", tFootMove.In(l)}, {"enter", tFootChoose.In(l)}, {"esc", tFootBack.In(l)}}
	}
	out := [][2]string{{"/", tMoreFind.In(l)}}
	for _, c := range m.moreColumns() {
		if c.key != "" {
			out = append(out, [2]string{c.key, c.title})
		}
	}
	return append(out, [2]string{"esc", tFootClose.In(l)})
}
