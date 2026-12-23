package tui

import (
	"slices"
	"strings"
	"unicode/utf8"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/termsafe"
)

// The help (?, board 9-3 of Issue #326): what works on this screen first; tab turns to
// every key (the ones until now and the ones of verbs, as actions() and screenKeys have
// them) and to the marks and colors.

type helpTab int

const (
	helpHere  helpTab = iota // what works on this screen
	helpAll                  // every key
	helpMarks                // the marks and colors
	helpTabs                 // (how many)
)

// helpState is the help open.
type helpState struct {
	tab    helpTab
	top    int // the first line shown
	search pickerSearch
	// settings: opened from キーの設定 (space k): headed by where the settings are
	settings bool
}

// openHelp shows the help from its start.
func (m *Model) openHelp() {
	m.openOverlay(overlayHelp)
	m.help, m.waiting.helpBack, m.helpFrom = helpState{}, false, overlayNone
}

// openHelpOver shows the help of one of the agent's screens (verbs), which closing it goes
// back to.
func (m *Model) openHelpOver(from overlayKind) {
	m.openHelp()
	m.helpFrom = from
}

// helpScreens are the screens openHelpOver is used from.
var helpScreens = map[overlayKind]screenID{overlayAsk: screenAsk, overlayProposals: screenProposals, overlayChatList: screenChatList}

// helpScreen is the screen the help was opened over, if it is one of them.
func (m *Model) helpScreen() (screenID, bool) {
	if m.helpFrom == overlayAsk && m.askView.waitsForRequest() {
		return screenAskWait, true
	}
	s, ok := helpScreens[m.helpFrom]
	return s, ok
}

// helpClose are the keys that close the help; the others (but those that scroll it, turn
// its tabs and search) do nothing there (Issue #232).
var helpClose = []string{"esc", "q", "?"}

func (m *Model) handleHelpKey(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	key := msg.String()
	if m.help.search.typing {
		m.typeHelp(msg)
		return m, nil
	}
	room := m.helpRoom()
	switch {
	case key == "esc" && m.help.search.query != "":
		m.help.search.query, m.help.top = "", 0
	case slices.Contains(helpClose, key):
		m.closeOverlay(overlayHelp)
		if m.waiting.helpBack { // (opened from what waits)
			m.openOverlay(overlayWaiting)
			m.waiting.helpBack = false
			return m, m.chooseApproval()
		}
		if m.helpFrom != overlayNone {
			m.openOverlay(m.helpFrom)
			m.helpFrom = overlayNone
		}
	case key == "tab":
		m.help = helpState{tab: (m.help.tab + 1) % helpTabs, settings: m.help.settings}
	case key == "shift+tab":
		m.help = helpState{tab: (m.help.tab + helpTabs - 1) % helpTabs, settings: m.help.settings}
	case key == "/": // (every key: this screen's are among them)
		m.help = helpState{tab: helpAll, settings: m.help.settings, search: pickerSearch{typing: true}}
	case key == "j" || key == "down":
		m.scrollHelp(1)
	case key == "k" || key == "up":
		m.scrollHelp(-1)
	case key == "g" || key == "home":
		m.help.top = 0
	case key == "G" || key == "end":
		m.scrollHelp(len(m.helpBody(m.width - 4)))
	default:
		if d, ok := pageDelta(key, max(1, room/2), room); ok {
			m.scrollHelp(d)
		}
	}
	return m, nil
}

// typeHelp types into the search of the help.
func (m *Model) typeHelp(msg tea.KeyPressMsg) {
	s := &m.help.search
	switch msg.String() {
	case "esc":
		if s.query == "" {
			s.typing = false
		}
		s.query = ""
	case "enter":
		s.typing = false
	case "backspace", "ctrl+h":
		_, n := utf8.DecodeLastRuneInString(s.query)
		s.query = s.query[:len(s.query)-n]
	case "ctrl+w", "ctrl+u":
		s.query = ""
	case "down":
		m.scrollHelp(1)
		return
	case "up":
		m.scrollHelp(-1)
		return
	default:
		if t := typed(msg); t != "" && utf8.RuneCountInString(s.query+t) <= pickerQueryMax {
			s.query += t
		}
	}
	m.help.top = 0
}

// helpRoom is how many lines of the help are seen: the body without its frame, the tabs
// and the blank below them.
func (m *Model) helpRoom() int { return max(1, max(3, m.height-m.headerHeight()-1)-4) }

func (m *Model) scrollHelp(d int) {
	last := max(0, len(m.helpBody(m.width-4))-(m.helpRoom()-1))
	if last == 1 { // (one line below: it fits in place of the line that says so)
		last = 0
	}
	m.help.top = clamp(m.help.top+d, 0, last)
}

// renderHelp draws the help in the body w×h.
func (m *Model) renderHelp(w, h int) string {
	names := []string{tHelpTabHere.In(m.lang), tHelpTabAll.In(m.lang), tHelpTabMarks.In(m.lang)}
	head := m.tabLine(names, int(m.help.tab), nil, false)
	if s := m.help.search; s.typing || s.query != "" {
		head += "   / " + s.query
		if s.typing {
			head += "▏"
		}
	}
	lines := m.helpBody(w - 4)
	room := h - 4
	lines, m.help.top = m.scrolled(lines, m.help.top, -1, room)
	return m.box("", "", append([]string{head, ""}, lines...), w, h, m.st.lineFocus)
}

// helpHeader is the left of the header while the help is open: what screen it is about.
func (m *Model) helpHeader() string {
	if s, ok := m.helpScreen(); ok {
		return m.st.header.Render(tHelpHead.In(m.lang)) + m.st.dim.Render("  "+screenTitles[s].In(m.lang))
	}
	view := tViewModeList
	switch {
	case m.boardActive():
		view = tViewModeBoard
	case m.timelineActive():
		view = tViewModeTimeline
	case m.calendarActive():
		view = tViewModeCalendar
	}
	return m.st.header.Render(tHelpHead.In(m.lang)) + m.st.dim.Render("  "+tHelpWhere.F(m.lang, one(m.currentScope().name), view.In(m.lang)))
}

// helpBody is every line of the tab shown, w wide.
func (m *Model) helpBody(w int) []string {
	switch m.help.tab {
	case helpAll:
		return m.helpAllLines(w)
	case helpMarks:
		return m.helpMarkLines(w)
	}
	if m.verbs() {
		return m.helpHereLines(w)
	}
	return m.helpLines(w + 4)
}

// --- this screen ---

// helpRow is a line of この画面: the actions it is about (shown when one of them can be
// used), what they do, and a word after it.
type helpRow struct {
	ids         []string
	label, note i18n.Text
}

// helpVerbs are the lines of this screen in verbs, in the board's order (9-3). A verb whose
// window comes in a later stage is told with what its key does now.
var helpVerbs = []struct {
	title i18n.Text
	rows  []helpRow
}{
	{tHelpDo, []helpRow{
		{[]string{"add_task"}, tVerbAdd, tVerbAddOn},
		{[]string{"edit"}, tVerbEdit, tVerbEditor},
		{[]string{"comment"}, tVerbComment, i18n.Text{}},
		{[]string{"complete"}, tVerbDone, i18n.Text{}},
		{[]string{"inbox_read"}, tFootReadUnread, i18n.Text{}},
		{[]string{"delete_task", "delete_local_project"}, tSideDelete, i18n.Text{}},
		{[]string{"change"}, tFootSet, tEditFieldsDue},
		{[]string{"move_to"}, tVerbMove, tVerbSection},
		{[]string{"mark"}, tVerbMark, tVerbMarkAll},
	}},
	{tHelpSee, []helpRow{
		{[]string{"narrow"}, tVerbFilter, tVerbClear},
		{[]string{"show_as"}, tVerbView, tVerbNextForm},
		{[]string{helpViews}, tVerbViews, i18n.Text{}},
		{[]string{helpFind}, tVerbSearch, i18n.Text{}},
		{[]string{"group_prev", "group_next"}, tVerbHeadings, i18n.Text{}},
		{[]string{helpGroups}, tVerbHeadings, i18n.Text{}},
		{[]string{helpDetailTab}, tCmdDetailTab, i18n.Text{}},
		{[]string{"narrower", "wider"}, tVerbWidth, i18n.Text{}},
		{[]string{"collapse", "collapse_all", "expand_all"}, tVerbFold, i18n.Text{}},
		{[]string{"open_out"}, tVerbOutside, tVerbBrowser},
	}},
	{tHelpAsk, []helpRow{
		{[]string{"ask_agent"}, tVerbAsk, i18n.Text{}},
		{[]string{"outbox"}, tVerbWaiting, i18n.Text{}},
		{[]string{cmdApprove}, tVerbGoAhead, tHelpWaiting},
		{[]string{cmdEdit}, tVerbEdit, tHelpWaiting},
		{[]string{cmdDiscard}, tVerbDrop, tHelpWaiting},
		{[]string{"sync"}, tVerbSync, i18n.Text{}},
		{[]string{helpMore}, tVerbMore, i18n.Text{}},
		{[]string{"help"}, tVerbHelp, i18n.Text{}},
	}},
}

// windowTwice are the actions that open a window, and the row of it used most (its key is
// the window's by default: "s s 期日").
var windowTwice = map[string]string{"change": "s", "move_to": "m", "narrow": "f", "show_as": "v", "open_out": "o"}

// The lines of helpVerbs that are not about an action.
const (
	helpViews     = ":views"
	helpFind      = ":find"
	helpGroups    = ":groups"
	helpDetailTab = ":detail_tabs"
	helpMore      = ":more"
)

// helpHereLines are what works on this screen in verbs: the board's three columns and the
// movement.
func (m *Model) helpHereLines(w int) []string {
	if s, ok := m.helpScreen(); ok {
		return m.helpScreenLines(s, w)
	}
	acts, activity := m.available(), m.activityListed() && m.keyContext() == ctxList
	var cols [][]string
	for _, g := range helpVerbs {
		rows := [][2]string{}
		for _, r := range g.rows {
			keys := m.helpRowKeys(r.ids, acts)
			if keys == "" || activity && r.ids[0] == "narrow" { // (whose changes: below)
				continue
			}
			label := r.label.In(m.lang)
			switch note := r.note.In(m.lang); {
			case r.note == tHelpWaiting:
				label = m.st.dim.Render("("+note+")") + " " + label
			case windowTwice[r.ids[0]] != "": // (the key again: what is used most)
				label += "  " + m.st.dim.Render(keys+" "+windowTwice[r.ids[0]]+" "+note)
			case note != "":
				label += "  " + m.st.dim.Render(note)
			}
			rows = append(rows, [2]string{keys, label})
		}
		cols = append(cols, m.helpBlock(g.title.In(m.lang), rows, w))
	}
	lines := columnsEven(cols, w)
	var own [][2]string // the keys the user gave ([keys]) to what is in a window of verbs
	for _, a := range acts {
		if h, ok := verbHomeOf(a.id); ok && len(h.keys.direct) == 0 && len(a.shortcut) > 0 {
			own = append(own, [2]string{strings.Join(a.shortcut, " "), a.label})
		}
	}
	if len(own) > 0 {
		lines = append(append(lines, ""), m.helpBlock(tHelpOwn.In(m.lang), own, w)...)
	}
	if activity { // (its own keys first: activityverbs.go)
		var rows [][2]string
		for _, k := range screenKeys[screenActivity] {
			rows = append(rows, [2]string{strings.Join(k.verbs, " "), k.label.In(m.lang)})
		}
		rows = append(rows, [2]string{m.actionKey("narrow"), tCmdWhose.In(m.lang)})
		lines = append(append(m.helpBlock(tScreenActs.In(m.lang), rows, w), ""), lines...)
	}
	return m.helpWithMoves(lines, m.helpMoves(acts), w)
}

// helpWithMoves is lines and, on the last lines of the help when all is seen (board 9-3),
// moves.
func (m *Model) helpWithMoves(lines []string, moves string, w int) []string {
	last := strings.Split(wrapText(moves, max(1, w), ""), "\n")
	for i, s := range last {
		last[i] = m.st.dim.Render(s)
	}
	lines = append(lines, "")
	for len(lines) < m.helpRoom()-len(last) {
		lines = append(lines, "")
	}
	return append(lines, last...)
}

// helpMoves is the line of the keys that move: the arrows', and those of acts that move and
// do something on the way.
func (m *Model) helpMoves(acts []action) string {
	s := tHelpMoves.In(m.lang)
	for _, r := range []helpRow{{ids: []string{"mark_down", "mark_up"}, label: tHelpMarkRun}, {ids: []string{"open_arrived"}, label: tHelpArrived}} {
		if keys := m.helpRowKeys(r.ids, acts); keys != "" {
			s += tSideSep.In(m.lang) + strings.ReplaceAll(keys, "  ", " ") + " " + r.label.In(m.lang)
		}
	}
	return s
}

// helpScreenLines are the keys of screen s alone, then those that move.
func (m *Model) helpScreenLines(s screenID, w int) []string {
	var rows [][2]string
	for _, k := range screenKeys[s] {
		keys := strings.Join(k.keysIn(m.verbs()), " ")
		label := k.name(m.lang, m.verbs())
		if keys == "" {
			continue
		}
		if n := len(rows); n > 0 && rows[n-1][1] == label { // (the two ways of one operation)
			rows[n-1][0] += " " + keys
			continue
		}
		rows = append(rows, [2]string{keys, label})
	}
	rows = append(rows, [2]string{"esc", tFootClose.In(m.lang)})
	lines := m.helpBlock(screenTitles[s].In(m.lang), rows, w)
	return m.helpWithMoves(lines, tHelpMoves.In(m.lang), w)
}

// helpRowKeys are the keys of a line of helpVerbs, "" when nothing of it works here.
func (m *Model) helpRowKeys(ids []string, acts []action) string {
	ctx := m.keyContext()
	switch ids[0] {
	case helpViews:
		if m.viewsReady() && ctx&(ctxList|ctxBoard|ctxCalendar) != 0 {
			return tHelpDigits.In(m.lang)
		}
		return ""
	case helpFind:
		return "/"
	case helpGroups:
		if ctx == ctxList && m.timelineActive() { // (its [ ] move the days)
			return "(  )"
		}
		return ""
	case helpDetailTab:
		if ctx != ctxDetail || len(m.detailTabs()) < 2 {
			return ""
		}
		if m.zoom {
			return "tab  [  ]"
		}
		return "[  ]"
	case helpMore:
		return "space"
	case cmdApprove, cmdEdit, cmdDiscard:
		for _, k := range screenKeys[screenApprovals] {
			if k.command == ids[0] {
				return k.keysIn(m.verbs())[0]
			}
		}
		return ""
	}
	var keys []string
	for _, id := range ids {
		for _, a := range acts {
			if a.id != id {
				continue
			}
			if len(a.shortcut) > 0 {
				keys = append(keys, a.shortcut[0])
			} else {
				keys = append(keys, a.menuPath(m.verbs()))
			}
		}
	}
	return strings.Join(keys, "  ")
}

// helpBlock is a titled list of keys and what they do on lines w wide, the keys in a column.
func (m *Model) helpBlock(title string, rows [][2]string, w int) []string {
	kw := 0
	for _, r := range rows {
		kw = max(kw, ansi.StringWidth(r[0]))
	}
	out := []string{m.st.paneTitle.Render(title)}
	for _, r := range rows {
		out = append(out, hang(m.keyCaps(r[0])+strings.Repeat(" ", kw-ansi.StringWidth(r[0]))+"  ", r[1], w)...)
	}
	return out
}

// keyCaps draws keys ("[  ]", "space t d") as key caps, with the spaces between them plain.
func (m *Model) keyCaps(keys string) string {
	parts := strings.Split(keys, " ")
	for i, p := range parts {
		if p != "" {
			parts[i] = m.st.keyCap.Render(p)
		}
	}
	return strings.Join(parts, " ")
}

// columnsEven places columns side by side in equal widths when they fit w, one below the
// other when they do not.
func columnsEven(cols [][]string, w int) []string {
	cw := (w - 3*(len(cols)-1)) / max(1, len(cols))
	high, fit := 0, true
	for _, c := range cols {
		high = max(high, len(c))
		for _, l := range c {
			fit = fit && ansi.StringWidth(l) <= cw
		}
	}
	if !fit {
		return layoutColumns(cols, w)
	}
	out := make([]string, high)
	for i := range out {
		for j, c := range cols {
			cell := ""
			if i < len(c) {
				cell = c[i]
			}
			if j < len(cols)-1 {
				cell = padRight(cell, cw+3)
			}
			out[i] += cell
		}
	}
	return out
}

// --- every key ---

// helpKeyRow is a line of すべてのキー: the keys in force, what they do, and the keys in the
// other set.
type helpKeyRow struct {
	now, label, other string
	names             []string // what it is found by
}

// helpAllLines are every key, by the kind of what it does and by screen, those that have
// the words typed.
func (m *Model) helpAllLines(w int) []string {
	q := strings.ToLower(strings.TrimSpace(m.help.search.query))
	var groups []string // titles, in order
	rows := map[string][]helpKeyRow{}
	add := func(title string, r helpKeyRow) {
		if q != "" && !slices.ContainsFunc(append(r.names, r.now, r.other, r.label), func(s string) bool { return strings.Contains(strings.ToLower(s), q) }) {
			return
		}
		if _, ok := rows[title]; !ok {
			groups = append(groups, title)
		}
		rows[title] = append(rows[title], r)
	}
	names := m.actionNames()
	seen := map[string]bool{}
	for _, g := range groupOrder {
		for _, a := range m.withBindings(m.actions()) {
			if a.home != g || seen[a.id] {
				continue
			}
			seen[a.id] = true
			add(groupTitle(m.lang, g), helpKeyRow{now: m.keysShown(a), label: a.label, other: m.otherKeys(a), names: names[a.id]})
		}
	}
	for s := range screenEnd {
		for _, k := range screenKeys[s] {
			now, other := strings.Join(k.keysIn(m.verbs()), " "), strings.Join(k.keysIn(!m.verbs()), " ")
			if now == other {
				other = ""
			}
			add(screenTitles[s].In(m.lang), helpKeyRow{now: now, label: k.name(m.lang, m.verbs()), other: other,
				names: []string{k.name(i18n.Ja, m.verbs()), k.name(i18n.En, m.verbs())}})
		}
	}
	for _, r := range m.navHelp() {
		add(tHelpNavTitle.In(m.lang), helpKeyRow{now: r[0], label: r[1]})
	}

	var out []string
	if m.help.settings && q == "" {
		out = append(m.helpSettings(w), "")
	}
	if len(groups) == 0 {
		return append(out, m.st.dim.Render(tHelpNoKey.In(m.lang)))
	}
	otherSet := tHelpNow
	if m.verbs() {
		otherSet = tHelpBefore
	}
	kw, lw := 0, 0
	for _, g := range groups {
		for _, r := range rows[g] {
			kw, lw = max(kw, ansi.StringWidth(r.now)), max(lw, ansi.StringWidth(r.label))
		}
	}
	lw = min(lw, max(10, w-kw-2-30)) // (room for the other set's keys)
	for i, g := range groups {
		if i > 0 {
			out = append(out, "")
		}
		out = append(out, m.st.paneTitle.Render(g))
		for _, r := range rows[g] {
			s := r.label
			if r.other != "" {
				if ansi.StringWidth(s) < lw {
					s = padRight(s, lw)
				}
				s += "  " + m.st.dim.Render(otherSet.In(m.lang)+": "+r.other)
			}
			out = append(out, hang(m.keyCaps(r.now)+strings.Repeat(" ", kw-ansi.StringWidth(r.now))+"  ", s, w)...)
		}
	}
	return out
}

// hang is head and text on lines w wide, what does not fit going on below text's start.
func hang(head, text string, w int) []string {
	in := ansi.StringWidth(head)
	lines := strings.Split(wrapText(text, max(10, w-in), ""), "\n")
	for i := range lines {
		if i == 0 {
			lines[i] = head + lines[i]
		} else {
			lines[i] = strings.Repeat(" ", in) + lines[i]
		}
	}
	return lines
}

// otherKeys are a's keys in the set of keys not in force, "" when they are the same.
func (m *Model) otherKeys(a action) string {
	verbs := !m.verbs()
	k := a.classic
	if verbs {
		k = a.verbs
	}
	b := action{id: a.id, shortcut: k.direct, group: k.group, key: k.menu}
	other := ""
	switch {
	case len(b.shortcut) > 0:
		other = strings.Join(b.shortcut, " ")
	case b.key != "" || verbs:
		other = b.menuPath(verbs)
	}
	if other == m.keysShown(a) {
		return ""
	}
	return other
}

// helpSettings says where the settings are and how to change the keys in them; asagao does
// not write them.
func (m *Model) helpSettings(w int) []string {
	l := m.lang
	var out []string
	for _, s := range []string{
		m.st.paneTitle.Render(tActKeySettings.In(l)),
		tHelpSettingsFile.F(l, termsafe.String(m.deps.ConfigFile)),
		tHelpSettingsMap.F(l, m.keymap()),
		tHelpSettingsKeys.In(l),
		m.st.dim.Render(tHelpSettingsNote.In(l)),
	} {
		out = append(out, hang("", s, w)...)
	}
	return out
}

// --- marks and colors ---

// helpMarkLines are the marks (marks.go) and what they say, in their colors.
func (m *Model) helpMarkLines(w int) []string {
	st := m.st
	styles := map[string]lipgloss.Style{markLocal: st.localText, markGitHub: st.githubText, markPending: st.today, markAwaiting: st.today,
		markReply: st.localText, markConflict: st.errorText, markFailed: st.errorText, markOffline: st.errorText, markSubtasks: st.dim,
		markMilestone: lipgloss.NewStyle().Foreground(st.milestone), markPull: st.today}
	kw := 0
	for _, w := range markWords {
		kw = max(kw, ansi.StringWidth(w.mark))
	}
	var out []string
	for _, x := range markWords {
		s := x.mark
		if style, ok := styles[x.mark]; ok {
			s = style.Render(s)
		}
		out = append(out, hang(padRight(s, kw)+"  ", x.means.In(m.lang), w)...)
	}
	out = append(out, "")
	for _, c := range []struct {
		style lipgloss.Style
		means i18n.Text
	}{{st.errorText, tColorRed}, {st.today, tColorOrange}, {st.localText, tColorBlue}, {st.githubText, tColorPurple}, {st.dim, tColorDim}} {
		out = append(out, hang(c.style.Render("■")+"  ", c.means.In(m.lang), w)...)
	}
	return out
}

// helpFooter are the hints of the help.
func (m *Model) helpFooter() [][2]string {
	l := m.lang
	if m.help.search.typing {
		return [][2]string{{"enter", tFootChoose.In(l)}, {"esc", tFootBack.In(l)}}
	}
	next := []i18n.Text{tHelpTabAll, tHelpTabMarks, tHelpTabHere}[m.help.tab]
	return [][2]string{{"tab", next.In(l)}, {"/", tHelpFind.In(l)}, {"esc", tFootClose.In(l)}}
}
