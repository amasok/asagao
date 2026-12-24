package tui

import (
	"slices"
	"strings"
	"unicode/utf8"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/amasok/asagao/internal/app"
	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/readmodel"
)

// v 見せ方 (Issue #326, boards 3-2 and 3-6, design-3.md 2, 3 章): how the list is shown in one
// window: its layout, its grouping, the items it shows, the panes, and the project's named
// views. Its rows run the actions that had a key of their own.

// showWidth is how wide the window wants to be: its four layouts, and the one on.
const showWidth = 76

// The rows of the window a choice is made in side by side, and those opened on.
const (
	showForms  = "forms"
	showViews  = "views"
	showFields = "fields"
)

// showState is what the window of v shows besides what is remembered elsewhere.
type showState struct {
	form  viewMode // the layout the cursor of its row is on
	view  int      // the view, likewise
	frame *viewFrame
}

// openShow opens the window with the cursor on row at ("": the first).
func (m *Model) openShow(at string) tea.Cmd {
	m.actSeq++
	w := &actWindow{kind: windowShow, seq: m.actSeq, show: &showState{form: m.shownMode()}}
	if i, _ := m.activeView(); i > 0 {
		w.show.view = i
	}
	m.act = w
	w.cursor = nextRow(m.actRows(), 0, 1)
	if at != "" {
		m.actCursorTo(at)
	}
	if m.viewsReady() { // (views.toml as it is now)
		return m.loadViews(viewsJustLoad, 0)
	}
	return nil
}

// openShowFields opens the window and the items shown, a step below it.
func (m *Model) openShowFields() tea.Cmd {
	cmd := m.openShow(showFields)
	rows := m.actRows()
	return tea.Batch(cmd, m.runActRow(rows[m.act.cursor]))
}

// shownMode is the layout on the screen: the one chosen, or the list where that one is not
// shown (a search, the inbox).
func (m *Model) shownMode() viewMode {
	switch {
	case m.boardActive():
		return viewBoard
	case m.timelineActive():
		return viewTimeline
	case m.calendarActive():
		return viewCalendar
	}
	return viewList
}

// formWhy says why the scope open cannot be shown in mode ("": it can).
func (m *Model) formWhy(mode viewMode) string {
	l, sc := m.lang, m.currentScope()
	switch {
	case m.search.query != "":
		return tViewSearching.In(l)
	case mode == viewList:
		return ""
	case sc.kind == scopeRecent, sc.kind == scopeInbox, sc.kind.deskList():
		return tListOnly.F(l, sc.name)
	case sc.gh != nil && mode != viewBoard:
		return tGitHubListAndBoardOnly.In(l)
	case mode != viewCalendar && sc.kind != scopeProject:
		return tShowProjectForm.F(l, m.formName(mode))
	}
	return ""
}

func (m *Model) formName(mode viewMode) string {
	return viewModeLabel(m.lang, readmodel.ViewModes[mode])
}

// chooseForm shows the scope in mode and closes the window, or says why not.
func (m *Model) chooseForm(mode viewMode) tea.Cmd {
	if why := m.formWhy(mode); why != "" {
		m.status = why
		return nil
	}
	m.act = nil
	return m.showMode(mode)
}

// showWindowRows are the rows of the window.
func (m *Model) showWindowRows() []windowRow {
	l, s := m.lang, m.act.show
	pink, text := m.st.text().Foreground(m.st.bar), m.st.text()
	head := func(t i18n.Text) windowRow {
		return windowRow{label: m.st.paneTitle.Render(t.In(l)), still: true, wide: true}
	}
	yes := func(on bool, a, b i18n.Text) string {
		if on {
			return a.In(l)
		}
		return b.In(l)
	}
	narrow := func(id string, r windowRow) windowRow {
		if m.narrow() {
			r.why, r.act = tShowNarrow.In(l), nil
			return r
		}
		return m.gated(id, r)
	}
	rule := windowRow{rule: true}

	rows := []windowRow{head(tShowForm), {id: showForms, wide: true, label: m.formsLabel(), value: m.formName(m.shownMode()), tint: &pink, open: true,
		act: func(m *Model) tea.Cmd { return m.chooseForm(m.act.show.form) },
		turn: func(m *Model, dir int) tea.Cmd {
			m.act.show.form = (m.act.show.form + viewMode(dir) + 4) % 4
			return nil
		}}, rule}
	if m.width <= showWidth {
		rows[1].value = ""
	}

	group := windowRow{key: "g", label: tShowGroup.In(l), value: one(m.list.grouping.Label(l)), tint: &text, stays: true, act: (*Model).openGroupByPicker}
	switch {
	case m.currentScope().kind != scopeProject || m.currentProject() == "":
		group.why, group.act = tShowProject.In(l), nil
	case m.search.query != "" || m.list.saved != nil:
		group.why, group.act = tShowSearching.In(l), nil
	case m.calendarActive():
		group.why, group.act = tShowNotCalendar.In(l), nil
	}
	fields := windowRow{id: showFields, key: "p", label: tShowFields.In(l), value: m.shownItemNames(), tint: &text, stays: true, act: (*Model).openCardFields}
	if m.currentProject() == "" {
		fields.why, fields.act = tShowProject.In(l), nil
	}
	lines := windowRow{key: "l", label: tShowLines.In(l), value: yes(m.list.lines, tShowOneLine, tShowTwoLines), tint: &text, open: true, act: (*Model).toggleListLines}
	switch {
	case m.boardActive():
		lines.value, lines.act = yes(m.board.lines, tShowOneLine, tShowCards), (*Model).toggleBoardCards
	case m.shownMode() != viewList:
		lines.why, lines.act = tShowListBoard.In(l), nil
	case m.currentScope().kind.deskList() && !m.activityListed():
		lines.why, lines.act = tMoreOff.In(l), nil
	}
	rows = append(rows, group, fields, lines, rule)

	full := func(on bool) *windowRow { // (dim while it is not on, board 3-2)
		r := windowRow{key: "z", label: tShowZoom.In(l), value: yes(on, tShowYes, tShowNo), act: (*Model).toggleListZoom}
		if on {
			r.tint = &text
		}
		return &r
	}(m.listZoomed())
	side := yes(!m.hideSidebar, tShowOn, tShowOff)
	if m.wideForm() && !m.hideSidebar { // (view.go sidebarAway)
		side = tShowOnEsc.In(l)
	}
	rows = append(rows,
		narrow("sidebar", windowRow{key: "b", label: tShowSidebar.In(l), value: side, tint: &text, open: true,
			act: func(m *Model) tea.Cmd { return m.layoutKey("b") }}),
		narrow("hide_detail", windowRow{key: "d", label: tShowDetail.In(l), value: yes(!m.hideDetail, tShowOn, tShowOff), tint: &text, open: true,
			act: func(m *Model) tea.Cmd { return m.layoutKey("\\") }}),
		narrow("list_zoom", *full))
	if m.focus == paneDetail || m.zoom { // (enter opens it from the list)
		rows = append(rows, windowRow{key: "f", label: tShowDetailZoom.In(l), value: yes(m.zoom, tShowYes, tShowNo), tint: &text,
			act: func(m *Model) tea.Cmd { return m.viewKey("z") }})
	}

	rows = append(rows, rule, head(tShowViews))
	views := windowRow{id: showViews, wide: true, value: tShowDigits.In(l), open: true}
	save := windowRow{key: "s", label: tShowSave.In(l), open: true, act: (*Model).openViewFrame}
	why := m.viewsWhy()
	switch vs := m.viewsHere(); {
	case why != "":
		views.label, views.why = "  "+tShowSwitch.In(l), why
	case len(vs) == 0:
		views.label, views.why = "  "+tShowSwitch.In(l), tSeeNone.In(l)
	default:
		s.view = clamp(s.view, 0, len(vs)-1)
		used, _ := m.activeView()
		views.label = m.viewsLabel(vs, m.act.cursor == len(rows) || s.view == used)
		if m.width <= showWidth {
			views.value = ""
		}
		views.act = func(m *Model) tea.Cmd { return m.applyView(vs[m.act.show.view]) }
		views.open = false
		views.turn = func(m *Model, dir int) tea.Cmd {
			m.act.show.view = clamp(m.act.show.view+dir, 0, len(vs)-1)
			return nil
		}
	}
	if why == "" && m.list.saved != nil {
		why = tViewSavedSearchShown.In(l)
	}
	if why != "" {
		save.why, save.act = why, nil
	}
	return append(rows, views, save)
}

// viewsWhy says why the scope open has no views to choose or save ("": it can).
func (m *Model) viewsWhy() string {
	switch {
	case !m.viewsReady():
		return tShowProject.In(m.lang)
	case m.vw.project == m.viewsProject() && m.vw.err != nil: // (nothing is written over it)
		return tViewsLoadFailed.F(m.lang, one(errText(m.lang, m.vw.err)))
	}
	return ""
}

// formsLabel is the four layouts side by side, those not for this scope dim. Where the name
// of the one on does not fit beside them, it is in brackets instead.
func (m *Model) formsLabel() string {
	var parts []string
	narrow := m.width <= showWidth
	for f := viewList; f <= viewCalendar; f++ {
		n, name := string(rune('1'+f)), m.formName(f)
		switch {
		case f == m.act.show.form && (f != m.shownMode() || narrow): // (moved to, not chosen yet)
			parts = append(parts, m.st.paneTitle.Render("["+n+" "+name+"]"))
		case m.formWhy(f) != "" && f != m.shownMode():
			parts = append(parts, m.st.dim.Faint(true).Render(n+" "+name))
		default:
			parts = append(parts, m.st.keyCap.Render(n)+" "+name)
		}
	}
	if narrow {
		return "  " + strings.Join(parts, " ")
	}
	return "  " + strings.Join(parts, "   ")
}

// viewsLabel is the project's views side by side, the one enter chooses in brackets when
// marked (the cursor is on them, or that view is the list's now); where
// they do not all fit, from the first one that lets it be seen.
func (m *Model) viewsLabel(vs []loadedView, marked bool) string {
	at := m.act.show.view
	// (not bodyHeight: the footer asks for these rows, and only the width matters)
	room := m.windowSize(showWidth, m.height).w - 4 - 2
	if m.width > showWidth { // (narrower, the names take the place of the hint)
		room -= ansi.StringWidth(tShowDigits.In(m.lang)) + 2
	}
	names := make([]string, len(vs))
	for i, v := range vs {
		names[i] = viewTabName(i, one(v.saved.Name), 24)
		if i == at && marked {
			names[i] = "[" + names[i] + "]"
		}
	}
	from := 0
	for from < at && ansi.StringWidth(strings.Join(names[from:at+1], "   ")) > room {
		from++
	}
	return "  " + ansi.Truncate(strings.Join(names[from:], "   "), max(1, room), "…")
}

// shownItemNames are the names of the items the cards and rows show.
func (m *Model) shownItemNames() string {
	l, k := m.lang, m.cardFieldsKnown
	var names []string
	more := 0
	for _, it := range m.shownItems() {
		switch it {
		case cardItemDue:
			names = append(names, tCardFieldsDue.In(l))
		case cardItemAssignee:
			names = append(names, tShowAssignee.In(l))
		case cardItemTags:
			if m.inGitHubProject() {
				names = append(names, tCardFieldsLabels.In(l))
			} else {
				names = append(names, tCardFieldsTags.In(l))
			}
		default:
			id := strings.TrimPrefix(it, cardItemField)
			if i := slices.Index(k.ids, id); i >= 0 && i < len(k.names) && k.project == m.currentProject() {
				names = append(names, one(k.names[i]))
			} else {
				more++
			}
		}
	}
	s := strings.Join(names, tShowJoin.In(l))
	switch {
	case s == "" && more == 0:
		return tNone.In(l)
	case more > 0:
		return tSeeAndMore.F(l, s, more)
	}
	return s
}

// showKey handles the keys of the window that no row has; ok is false for the others.
func (m *Model) showKey(key string) (tea.Cmd, bool) {
	switch key {
	case "1", "2", "3", "4":
		return m.chooseForm(viewMode(key[0] - '1')), true
	case "v":
		if m.search.query != "" {
			m.status = tViewSearching.In(m.lang)
			return nil, true
		}
		m.act = nil
		return m.viewKey("v"), true
	}
	return nil, false
}

// --- the frame on its right: saving, renaming and deleting views ---

// viewFrame is the frame ビューに保存. The last of its rows is a new view.
type viewFrame struct {
	cursor, top int
	naming      bool   // a name is being typed
	name        string // what was typed
	renaming    string // the view whose name it is ("": a new view)
	asking      string // the view to overwrite, while it is asked about
	asked       *string
	saving      bool // written, not come back yet: no key until it has
}

// question is the overwrite asked about, one for each time it is (nil: none; confirming).
func (f *viewFrame) question() any {
	if f.asking == "" {
		return nil
	}
	return f.asked
}

// openViewFrame opens the frame, on the row of a new view.
func (m *Model) openViewFrame() tea.Cmd {
	why := m.viewsWhy()
	if why == "" && m.list.saved != nil {
		why = tViewSavedSearchShown.In(m.lang)
	}
	if why != "" {
		m.status = why
		return nil
	}
	m.act.show.frame = &viewFrame{cursor: len(m.viewsHere())}
	return nil
}

// cardFieldsWindow reports whether the items shown are being chosen in the window of v.
func (m *Model) cardFieldsWindow() bool {
	return m.act != nil && m.act.show != nil && m.picker != nil && m.picker.cards != nil
}

// frameFocused reports whether the keys go to the frame rather than the window beside it.
func (m *Model) frameFocused() bool {
	return m.act != nil && m.act.show != nil && m.act.show.frame != nil && (m.picker == nil || m.cardFieldsWindow())
}

// handleFrameKey handles key in the frame.
func (m *Model) handleFrameKey(msg tea.KeyPressMsg) tea.Cmd {
	f, key := m.act.show.frame, msg.String()
	if f.saving {
		return nil
	}
	vs := m.viewsHere()
	f.cursor = clamp(f.cursor, 0, len(vs))
	switch {
	case f.asking != "":
		name := f.asking
		switch key {
		case "y", "Y":
			f.asking = ""
			return m.frameWrites(m.overwriteView(name))
		case "esc", "n", "q":
			f.asking = ""
		}
		return nil
	case f.naming:
		return m.typeViewName(msg)
	}
	on := ""
	if f.cursor < len(vs) {
		on = vs[f.cursor].saved.Name
	}
	switch key {
	case "j", "down", "ctrl+n":
		f.cursor = min(f.cursor+1, len(vs))
	case "k", "up", "ctrl+p":
		f.cursor = max(f.cursor-1, 0)
	case "enter":
		if on == "" {
			f.naming, f.name, f.renaming = true, "", ""
		} else {
			f.asking, f.asked = on, &on
		}
	case "e":
		if on == "" {
			m.status = tFrameNew.In(m.lang)
			return nil
		}
		f.naming, f.name, f.renaming = true, on, on
	case "d":
		if on == "" {
			m.status = tFrameNew.In(m.lang)
			return nil
		}
		q := newConfirm(m.lang, tViewDeleteAsk.F(m.lang, one(on)), nil,
			pickerItem{label: tPickDelete.In(m.lang), act: func(m *Model) tea.Cmd { return m.deleteView(on) }})
		q.back = m.picker
		m.picker = q
	case "tab", "esc", "backspace":
		m.act.show.frame = nil
	case "q":
		m.act, m.picker = nil, nil
	}
	return nil
}

// typeViewName types the name of a view: enter saves it, esc gives it up.
func (m *Model) typeViewName(msg tea.KeyPressMsg) tea.Cmd {
	f := m.act.show.frame
	switch msg.String() {
	case "esc":
		f.naming = false
	case "enter":
		name := strings.TrimSpace(f.name)
		switch {
		case name == "":
			m.status = tFrameEmpty.In(m.lang)
		case f.renaming == "":
			return m.frameWrites(m.saveNewView(name))
		case name == f.renaming:
			f.naming = false
		default:
			return m.frameWrites(m.renameView(f.renaming, name))
		}
	case "backspace", "ctrl+h":
		_, n := utf8.DecodeLastRuneInString(f.name)
		f.name = f.name[:len(f.name)-n]
	case "ctrl+u", "ctrl+w":
		f.name = ""
	default:
		m.addViewName(typed(msg))
	}
	return nil
}

// addViewName adds t, typed or pasted, to the name; one that would be too long is not taken.
func (m *Model) addViewName(t string) {
	f := m.act.show.frame
	if t == "" {
		return
	}
	if utf8.RuneCountInString(f.name+t) > app.MaxViewNameLen {
		m.status = tFrameLong.F(m.lang, app.MaxViewNameLen)
		return
	}
	f.name += t
}

// frameWrites waits for what cmd writes (nil: it was refused).
func (m *Model) frameWrites(cmd tea.Cmd) tea.Cmd {
	m.act.show.frame.saving = cmd != nil
	return cmd
}

// renameView gives the view named name the name to.
func (m *Model) renameView(name, to string) tea.Cmd {
	project := m.viewsProject()
	if project == "" {
		return nil
	}
	views := m.viewsFile()
	return func() tea.Msg {
		return viewSavedMsg{project: project, name: name, to: to, kind: viewSaveRename, err: views.Rename(project, name, to)}
	}
}

// onFrameSaved settles the window once what the frame wrote came back: a view saved closes
// it, a name that was refused is there to be changed. ok is false when no frame waited.
func (m *Model) onFrameSaved(msg viewSavedMsg) bool {
	if m.act == nil || m.act.show == nil || m.act.show.frame == nil {
		return false
	}
	f := m.act.show.frame
	if !f.saving && msg.kind != viewSaveDelete {
		return false
	}
	f.saving = false
	if msg.err != nil {
		return true
	}
	f.naming, f.name = false, ""
	if msg.kind == viewSaveNew || msg.kind == viewSaveOverwrite {
		m.act, m.picker = nil, nil
	}
	return true
}

// afterShowPicker settles the window once chooser p opened from it was handled.
func (m *Model) afterShowPicker(p *picker, key string) {
	switch f := m.act.show.frame; {
	case f != nil && f.naming: // (it came over the name being typed, which stays)
		if m.picker == nil {
			m.picker = p.back
		}
	case f != nil && p.confirm && key != "q": // (a view deleted or not: the frame)
		m.picker = p.back
	case key == "esc":
		m.picker = p.back
	case key != "q" && m.picker != nil:
		m.picker.back = p
	default:
		m.act = nil
	}
}

// --- drawing them ---

const (
	fieldsWidth = 48 // the items shown
	frameWidth  = 40 // the frame beside them
)

// renderShowFrame draws the items shown and the frame, side by side or the one the keys go
// to where the screen is narrow; ok is false when neither is open.
func (m *Model) renderShowFrame(back string, bodyH int) (string, bool) {
	s := m.act.show
	cards := m.cardFieldsWindow()
	if m.picker != nil && !cards || !cards && s.frame == nil {
		return "", false
	}
	want := showWidth
	if cards {
		want = fieldsWidth
	}
	r := m.windowSize(want, bodyH)
	beside := m.width >= besideWidth && !r.alone && m.viewsWhy() == ""
	if beside {
		r.x = min(r.x, max(0, m.width-r.w-frameWidth-1))
	}
	out := back
	if beside || s.frame == nil {
		if cards {
			out = m.layWindow(out, m.cardFieldsBox(r), r, bodyH)
		} else {
			out = m.layWindow(out, m.actBox(r), r, bodyH)
		}
	}
	if beside || s.frame != nil {
		v := r
		if beside {
			v = windowRect{x: r.x + r.w, y: r.y, w: frameWidth, maxH: r.maxH}
		}
		out = m.layWindow(out, m.viewFrameBox(v), v, bodyH)
	}
	return out, true
}

// cardFieldsBox draws the items shown and to choose from (board 3-6).
func (m *Model) cardFieldsBox(r windowRect) string {
	p, l := m.picker, m.lang
	inner := max(1, r.w-4)
	var head, lines []string
	if p.search.typing || p.search.query != "" {
		s := "/ " + p.search.query
		if p.search.typing {
			s += "▏"
		}
		head = append(head, s)
	}
	var at []int
	keep, on := -1, 0
	for i, it := range p.items {
		if it.checked {
			on++
		}
		if !p.shown(i) {
			continue
		}
		sel := i == p.cursor && m.act.show.frame == nil
		if i == p.cursor {
			keep = len(lines)
		}
		row := windowRow{label: one(it.label), value: one(it.hint)}
		if it.disabled {
			row.why = " "
		} else if it.checked {
			row.label = strings.Replace(row.label, "✓", m.st.text().Foreground(m.st.bar).Render("✓"), 1)
		}
		lines = append(lines, m.windowRowLine(row, 0, inner, sel))
		at = append(at, i)
	}
	if p.search.query != "" && !p.matched() {
		lines, at = append(lines, m.st.dim.Render(tPickerNoMatch.In(l))), append(at, -1)
	}
	foot := tFieldsNote.In(l)
	if p.drag != nil {
		foot = p.note
	}
	room := r.maxH - 3 - len(head)
	shown, top := m.scrolled(lines, p.top, keep, room)
	p.top = top
	rows := slices.Repeat([]int{-1}, len(head))
	for i := range shown {
		if len(lines) > room && i == len(shown)-1 && top+i < len(lines)-1 { // (how many are left)
			rows = append(rows, -1)
			continue
		}
		rows = append(rows, at[top+i])
	}
	all := append(head, shown...)
	all = append(all, m.footRule(len(all), 1, r.maxH-2, inner)...)
	all = append(all, m.st.dim.Render(ansi.Truncate(foot, inner, "…")))
	h := 0
	if r.alone {
		h = r.maxH
	}
	box := m.box(tFieldsTitle.In(l), m.st.dim.Render(tFieldsCount.N(l, on, on)), all, r.w, h, m.st.accent)
	y := r.y
	if !r.alone {
		y = max(0, min(r.y, m.bodyHeight()-len(all)-2)) // (as layWindow puts it)
	}
	p.area = pickerArea{top: headerHeight + y + 1, left: r.x + 2, right: r.x + r.w - 3, rows: rows}
	return box
}

// viewFrameBox draws the frame ビューに保存.
func (m *Model) viewFrameBox(r windowRect) string {
	l, f := m.lang, m.act.show.frame
	inner := max(1, r.w-4)
	vs := m.viewsHere()
	on := -1
	if f != nil {
		on = clamp(f.cursor, 0, len(vs))
	} else {
		f = &viewFrame{}
	}
	pink := m.st.text().Foreground(m.st.bar)
	num := func(i int) string {
		if i < 9 {
			return string(rune('1'+i)) + "  "
		}
		return "   "
	}
	var lines []string
	for i, v := range vs {
		row := windowRow{label: num(i) + one(v.saved.Name), value: viewModeLabel(l, v.flow.Mode)}
		if f.naming && f.renaming == v.saved.Name {
			row.label, row.value, row.tint = num(i)+one(f.name)+"█", tFrameRename.In(l), &pink
		}
		row.label = ansi.Truncate(row.label, max(1, inner-2-ansi.StringWidth(row.value)), "…")
		lines = append(lines, m.windowRowLine(row, 0, inner, i == on))
	}
	last := windowRow{label: num(len(vs)) + m.st.dim.Render(tFrameName.In(l)), value: tFrameCreate.In(l), tint: &pink}
	if f.naming && f.renaming == "" {
		// (its end is what is being typed)
		last.label = num(len(vs)) + ansi.TruncateLeft(one(f.name)+"█", max(0, ansi.StringWidth(one(f.name))+1-(inner-5-ansi.StringWidth(last.value))), "")
	}
	lines = append(lines, m.windowRowLine(last, 0, inner, on == len(vs)))
	var foot []string
	if f.asking != "" {
		for _, s := range strings.Split(wrapText(tFrameAsk.F(l, one(f.asking)), inner, ""), "\n") {
			foot = append(foot, m.st.today.Render(s))
		}
		foot = append(foot, m.st.dim.Render(tFrameAskKeys.In(l)))
	} else {
		foot = append(foot, m.st.dim.Render(tFrameKeys.In(l)))
	}
	lines, f.top = m.scrolled(lines, f.top, on, r.maxH-2-len(foot))
	lines = append(lines, m.footRule(len(lines), len(foot), r.maxH-2, inner)...)
	h := 0
	if r.alone {
		h = r.maxH
	}
	return m.box(tFrameTitle.In(l), "", append(lines, foot...), r.w, h, m.st.accent)
}

// showFooter are the hints while the items shown or the frame are open.
func (m *Model) showFooter() [][2]string {
	l := m.lang
	esc := [2]string{"esc", tFootBack.In(l)}
	if !m.frameFocused() {
		out := [][2]string{{"enter", tFootToggle.In(l)}, {"K J", tFieldsOrder.In(l)}}
		if m.viewsWhy() == "" {
			out = append(out, [2]string{"tab", tFieldsToFrame.In(l)})
		}
		return append(out, esc)
	}
	switch f := m.act.show.frame; {
	case f.asking != "":
		return [][2]string{{"y", tFrameOverwrite.In(l)}, {"esc", tFootQuitWrite.In(l)}}
	case f.naming:
		return [][2]string{{"enter", tFrameSave.In(l)}, {"esc", tFootQuitWrite.In(l)}}
	}
	return [][2]string{{"enter", tFrameSave.In(l)}, {"e", tFrameFix.In(l)}, {"d", tFrameDelete.In(l)}, esc}
}
