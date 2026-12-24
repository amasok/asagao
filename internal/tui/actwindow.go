package tui

import (
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/amasok/asagao/internal/app"
	"github.com/amasok/asagao/internal/domain/oneline"
	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/readmodel"
)

// The windows of the verbs that act on what the cursor is on or what is marked (Issue #326,
// design-2.md): s 項目を変える (setwindow.go), m 移す (movewindow.go), o 外で開く・コピー
// (outwindow.go). What a window is about is settled when it opens: while it is open
// actionTask and markedTasks answer with that, so the choosers its rows open, and a sync
// meanwhile, never turn to another task.
//
// A row is one of the actions that had a key of their own, and passes the same gates as
// that action's key (offered): a window says why instead of hiding it.

// actWindow is such a window.
type actWindow struct {
	kind windowKind
	seq  int // to tell what was read for it (actLoadedMsg)
	// tasks is what it is about: the marked tasks (bulk), or the one. Empty for a project
	// of the sidebar.
	tasks []readmodel.TaskSummary
	bulk  bool
	// inDetail: opened on the task of the detail view, not on the list's
	inDetail bool
	// hung: a local subtask of the ⌂ tab: it stays under its task, or goes elsewhere whole
	hung bool
	// waiting: opened on a row of what waits (waiting.go), not on the list's
	waiting bool
	pull    *readmodel.PullDetail // windowOut: the pull request chosen, which o opens

	cursor, top int
	search      pickerSearch
	choosing    string // the name of the row whose value is being chosen
	step        int    // counts the rows chosen (actStepMsg)

	// what was read for it (loadAct); loaded: it has come
	loaded  bool
	pending string // a key pressed before it had come
	detail  *readmodel.TaskDetail
	fields  []readmodel.CustomFieldView
	project string // the project of the marked tasks ("": not one)
	startOK bool
	gh      []readmodel.GitHubFieldValue // a GitHub Project's fields
	ghWhy   string                       // why they cannot be changed

	filter *filterState // windowFilter (filterwindow.go)
	show   *showState   // windowShow (viewwindow.go)
}

// ofTask reports whether w acts on a task or a project, not on how the list is seen.
func (w *actWindow) ofTask() bool { return w.filter == nil && w.show == nil }

// actLoadedMsg is what an actWindow shows, read off the UI.
type actLoadedMsg struct {
	seq     int
	detail  *readmodel.TaskDetail
	fields  []readmodel.CustomFieldView
	startOK bool
	gh      []readmodel.GitHubFieldValue
	ghCan   bool
	err     error
}

// target is the one task w is about (nil: marked tasks, or a project).
func (w *actWindow) target() *readmodel.TaskSummary {
	if w.bulk || len(w.tasks) == 0 {
		return nil
	}
	return &w.tasks[0]
}

// openAct opens window kind on the marked tasks or the one task selected, and reads what it
// shows. It says why when none of its rows can be used.
func (m *Model) openAct(kind windowKind) tea.Cmd {
	w := &actWindow{kind: kind, inDetail: m.inDetail(), startOK: true}
	if tasks := m.markedTasks(); len(tasks) > 0 {
		w.tasks, w.bulk = tasks, true
		w.project = m.bulkProject(tasks)
	} else if t := m.actionTask(); t != nil {
		w.tasks = []readmodel.TaskSummary{*t}
	} else {
		return nil
	}
	return m.showAct(w)
}

func (m *Model) showAct(w *actWindow) tea.Cmd {
	m.actSeq++
	w.seq = m.actSeq
	m.act = w
	rows := m.actRows()
	if !slices.ContainsFunc(rows, func(r windowRow) bool { return r.act != nil }) {
		m.act = nil
		if len(rows) > 0 {
			m.status = rows[0].why
		}
		return nil
	}
	w.cursor = nextRow(rows, 0, 1)
	return m.loadAct(w)
}

// loadAct reads the detail and the fields of what w is about.
func (m *Model) loadAct(w *actWindow) tea.Cmd {
	if len(w.tasks) == 0 {
		return nil
	}
	st, ctx, now := m.deps.App, m.ctx, m.deps.Now()
	seq, first, bulk, project := w.seq, w.tasks[0], w.bulk, w.project
	if gh, _ := splitGitHub(w.tasks); len(gh) > 0 {
		gid := gh[0].GID
		return func() tea.Msg {
			t, err := st.Query().GitHubItem(ctx, gid)
			if err != nil {
				return actLoadedMsg{seq: seq, err: err}
			}
			d := &readmodel.TaskDetail{TaskSummary: t}
			msg := actLoadedMsg{seq: seq, detail: d, ghCan: githubCanUpdate(d)}
			for _, f := range t.GitHub.Fields {
				if f.ID != "" {
					msg.gh = append(msg.gh, f)
				}
			}
			return msg
		}
	}
	if bulk {
		asked := first.GID // start dates as the plan of the first Asana task says
		if i := slices.IndexFunc(w.tasks, func(t readmodel.TaskSummary) bool { return !t.Place.IsDesk() }); i >= 0 {
			asked = w.tasks[i].GID
		}
		return func() tea.Msg {
			msg := actLoadedMsg{seq: seq, startOK: st.Query().StartDateOffered(ctx, asked, now)}
			if project != "" {
				msg.fields, msg.err = st.Query().ProjectCustomFields(ctx, project)
			}
			return msg
		}
	}
	if first.Place.IsDesk() {
		return func() tea.Msg {
			r, err := st.Query().ReadTask(ctx, first.GID)
			if err == nil && r.Task == nil {
				err = i18n.Errorf(tBulkDeskSent, first.GID)
			}
			if err != nil {
				return actLoadedMsg{seq: seq, err: err}
			}
			return actLoadedMsg{seq: seq, detail: r.Task, fields: r.Task.CustomFields, startOK: true}
		}
	}
	return func() tea.Msg {
		d, err := st.Query().GetTask(ctx, first.GID)
		if err != nil {
			return actLoadedMsg{seq: seq, err: err}
		}
		return actLoadedMsg{seq: seq, detail: d, fields: d.CustomFields, startOK: st.Query().StartDateOffered(ctx, first.GID, now)}
	}
}

// onActLoaded takes what was read for the window open, if it still is.
func (m *Model) onActLoaded(msg actLoadedMsg) tea.Cmd {
	w := m.act
	if w == nil || w.seq != msg.seq {
		return nil
	}
	if msg.err != nil { // (a task gone from the cache, say: its rows still tell why)
		m.status = tWriteError.F(m.lang, errText(m.lang, msg.err))
		w.loaded, w.pending = true, ""
		return nil
	}
	w.loaded, w.detail, w.startOK, w.gh = true, msg.detail, msg.startOK, msg.gh
	w.fields = nil
	for _, f := range msg.fields {
		if f.Editable {
			w.fields = append(w.fields, f)
		}
	}
	if len(msg.gh) > 0 && !msg.ghCan {
		w.ghWhy = i18n.Message(m.lang, app.ErrGitHubReadOnly)
	}
	key := w.pending
	w.pending = ""
	if key == "" || m.picker != nil || m.prompt.mode != promptNone || m.bulkAsk != nil {
		return nil
	}
	return m.actKey(key)
}

// pruneAct narrows what the window open is about to what is still there, as it is now; with
// nothing left it closes, and what it opened with it. The tasks are matched by gid: a sync
// never puts another in their place.
func (m *Model) pruneAct() {
	w := m.act
	if w == nil || len(w.tasks) == 0 {
		return
	}
	if m.picker != nil && m.picker.kind == pickProjects { // (its toggles may take it off this list)
		return
	}
	switch {
	case w.bulk:
		w.tasks = stillShown(w.tasks, m.shownTasks())
	case w.inDetail:
		if m.detail.task == nil {
			w.tasks = nil
		}
	case w.waiting && m.activityListed(): // (of the change it was opened on: activityverbs.go)
	case w.waiting:
		if t := m.waitingTaskOf(w.tasks[0].GID); t != nil && m.showing(overlayWaiting) {
			w.tasks[0] = *t
		} else {
			w.tasks = nil
		}
	default:
		i := slices.IndexFunc(m.list.all, func(r row) bool { return r.task != nil && r.task.GID == w.tasks[0].GID })
		if i < 0 {
			w.tasks = nil
		} else {
			w.tasks[0] = *m.list.all[i].task
		}
	}
	if len(w.tasks) > 0 {
		return
	}
	m.act, m.picker = nil, nil
	if m.prompt.mode != promptNone {
		m.closePrompt()
	}
	m.status = tBulkGone.In(m.lang)
}

// --- the gates ---

// gate says why action id cannot be used on what the window open is about ("": it can).
func (m *Model) gate(id string) string {
	l := m.lang
	i := slices.IndexFunc(m.actions(), func(a action) bool { return a.id == id })
	if i < 0 {
		return tMoreOff.In(l)
	}
	a := m.actions()[i]
	marked := len(m.markedTasks()) > 0
	t := m.actionTask()
	if why := m.deskSendingWhy(a); why != "" {
		return why
	}
	switch {
	case m.linkHides(a):
		return tLinkMissingRefused.In(l)
	case m.githubHides(a, marked):
		return tGitHubReadOnly.In(l)
	case m.deskHides(a, marked):
		return tOnlyAsanaTasks.In(l)
	case marked && !a.bulk:
		return tOneByOne.In(l)
	case a.plan != "" && !m.planOK(a.plan):
		return tNotInPlan.In(l)
	case a.needTask && t == nil && !marked, a.ready != nil && !a.ready(m):
		return tMoreOff.In(l)
	}
	return ""
}

// gated is row with action id's gate: without act and with why when it is closed.
func (m *Model) gated(id string, r windowRow) windowRow {
	if why := m.gate(id); why != "" {
		r.why, r.act = why, nil
	}
	return r
}

// --- its rows ---

func (m *Model) actRows() []windowRow {
	var rows []windowRow
	switch m.act.kind {
	case windowSet:
		rows = m.setWindowRows()
	case windowMove:
		rows = m.moveRows()
	case windowOut:
		rows = m.outRows()
	case windowProject:
		rows = m.projectRows()
	case windowShow:
		rows = m.showWindowRows()
	case windowActivity:
		rows = m.activityFilterRows()
	case windowFilter: // (finds among more than its rows)
		return m.filterRows()
	}
	q := strings.ToLower(strings.TrimSpace(m.act.search.query))
	if q == "" {
		return rows
	}
	return slices.DeleteFunc(rows, func(r windowRow) bool {
		return r.rule || !strings.Contains(strings.ToLower(r.label), q)
	})
}

// nextRow is the nearest row from i in dir that the cursor stops on (-1: none).
func nextRow(rows []windowRow, i, dir int) int {
	for ; i >= 0 && i < len(rows); i += dir {
		if !rows[i].rule && !rows[i].still {
			return i
		}
	}
	return -1
}

func (m *Model) moveActCursor(d int) {
	if n := nextRow(m.actRows(), m.act.cursor+d, d); n >= 0 {
		m.act.cursor = n
		if m.act.filter != nil {
			m.act.filter.at = "" // (moved before its rows came: it stays)
		}
	}
}

// --- its keys ---

func (m *Model) handleActKey(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	w, key := m.act, msg.String()
	switch key {
	case "up", "ctrl+p":
		m.moveActCursor(-1)
		return m, nil
	case "down", "ctrl+n":
		m.moveActCursor(1)
		return m, nil
	case "enter":
		if rows := m.actRows(); w.cursor >= 0 && w.cursor < len(rows) {
			return m, m.runActRow(rows[w.cursor])
		}
		return m, nil
	case "esc":
		if w.search.query != "" || w.search.typing {
			w.search = pickerSearch{}
			w.cursor = nextRow(m.actRows(), 0, 1)
			if w.filter != nil {
				m.sortFacets()
			}
			return m, nil
		}
		m.act = nil
		return m, nil
	}
	if w.search.typing {
		m.typeAct(msg)
		return m, nil
	}
	if !w.ofTask() {
		if cmd, ok := m.seeKey(key); ok {
			return m, cmd
		}
	}
	switch key {
	case "q", "backspace":
		m.act = nil
		return m, nil
	case "/":
		w.search.typing = true
		return m, nil
	case "space":
		return m, nil
	}
	return m, m.actKey(key)
}

// seeKey handles the keys that the windows of seeing (f, v) have besides those of every
// window: j k as ↑ ↓, and ← → to choose among the values of a row.
func (m *Model) seeKey(key string) (tea.Cmd, bool) {
	w := m.act
	dir := 0
	switch {
	case key == "j" && w.show == nil: // (v: ↑ ↓, design.md 4.1)
		m.moveActCursor(1)
		return nil, true
	case key == "k" && w.show == nil:
		m.moveActCursor(-1)
		return nil, true
	case key == "right", key == "l" && w.filter != nil:
		dir = 1
	case key == "left", key == "h" && w.filter != nil:
		dir = -1
	case key == "f" && w.filter != nil:
		return m.clearFilters(), true
	case key == "space" && w.filter != nil:
		key = "enter"
	}
	if w.show != nil {
		if cmd, ok := m.showKey(key); ok {
			return cmd, true
		}
	}
	rows := m.actRows()
	if w.cursor < 0 || w.cursor >= len(rows) {
		return nil, dir != 0 || key == "enter"
	}
	if r := rows[w.cursor]; key == "enter" {
		return m.runActRow(r), true
	} else if dir != 0 {
		if r.turn == nil {
			return nil, true
		}
		return r.turn(m, dir), true
	}
	return nil, false
}

// actKey chooses the row of key.
func (m *Model) actKey(key string) tea.Cmd {
	rows := m.actRows()
	if i := slices.IndexFunc(rows, func(r windowRow) bool { return !r.rule && r.key == key }); i >= 0 {
		m.act.cursor = i
		return m.runActRow(rows[i])
	}
	for i := range rows { // (j and k are one row: taskorder.go)
		if r, ok := orderKey(rows[i], key); ok {
			m.act.cursor = i
			return m.runActRow(r)
		}
	}
	if !m.act.loaded && len(m.act.tasks) > 0 && m.act.kind != windowMove { // (its rows are not all there yet)
		m.act.pending = key
		return nil
	}
	m.status = tMoreArrows.F(m.lang, key)
	return nil
}

func (m *Model) runActRow(r windowRow) tea.Cmd {
	if !r.usable() {
		m.status = strings.TrimSpace(ansi.Strip(r.label)) + ": " + r.why
		return nil
	}
	if r.act == nil {
		return r.turn(m, 1)
	}
	w := m.act
	w.choosing = ""
	if w.ofTask() { // (elsewhere the row says more than its name)
		w.choosing = r.label
	}
	m.bulkDeskSkipped = 0
	cmd := r.act(m)
	if m.act == w && !r.stays && !r.open && m.picker == nil && m.prompt.mode == promptNone && m.bulkAsk == nil {
		m.act = nil // (done: nothing left to choose)
	}
	w.step++
	if r.stays {
		return inStep(cmd, w.seq, w.step)
	}
	return cmd
}

// actStepMsg is what a row that stays read for its chooser: it opens only while the window
// is still where the row was chosen.
type actStepMsg struct {
	seq, step int
	msg       tea.Msg
}

// inStep marks what cmd brings as read for the step of window seq.
func inStep(cmd tea.Cmd, seq, step int) tea.Cmd {
	if cmd == nil {
		return nil
	}
	return func() tea.Msg {
		switch msg := cmd().(type) {
		case nil:
			return nil
		case tea.BatchMsg:
			var out tea.BatchMsg
			for _, c := range msg {
				if c != nil {
					out = append(out, inStep(c, seq, step))
				}
			}
			return out
		case quietMsg: // (out of the count: run by work.run, closing.go)
			return quietMsg{cmd: inStep(msg.cmd, seq, step)}
		default:
			return actStepMsg{seq: seq, step: step, msg: msg}
		}
	}
}

// onActStep takes msg, unless the window was closed or another row chosen since: a chooser
// would open for what the user has left, and act on whatever is selected now.
func (m *Model) onActStep(msg actStepMsg) tea.Cmd {
	if m.act == nil || m.act.seq != msg.seq || m.act.step != msg.step {
		return nil
	}
	_, cmd := m.update(msg.msg)
	return cmd
}

// typeAct types into the search by name of the window open.
func (m *Model) typeAct(msg tea.KeyPressMsg) {
	s := &m.act.search
	switch msg.String() {
	case "backspace", "ctrl+h":
		_, n := utf8.DecodeLastRuneInString(s.query)
		s.query = s.query[:len(s.query)-n]
	case "ctrl+w", "ctrl+u":
		s.query = ""
	default:
		t := typed(msg)
		if t == "" || utf8.RuneCountInString(s.query+t) > pickerQueryMax {
			return
		}
		s.query += t
	}
	m.act.cursor, m.act.top = nextRow(m.actRows(), 0, 1), 0
}

// afterPicker settles, once key was handled by chooser p opened from a window, where the
// screen is: esc goes back one step (the value, the chooser before it, the window), q
// closes them all, and a choice made closes the window.
func (m *Model) afterPicker(p *picker, key string) tea.Cmd {
	if m.act == nil || m.picker == p {
		return nil
	}
	if m.act.filter != nil {
		return m.afterFilterPicker(p, key)
	}
	if m.act.show != nil {
		m.afterShowPicker(p, key)
		return nil
	}
	switch {
	case key == "esc":
		m.picker = p.back
	case key == "q":
		m.act = nil
	case m.picker != nil:
		m.picker.back = p
	case m.bulkAsk != nil:
		m.bulkAsk.back = p
	case m.prompt.mode != promptNone: // (typed; esc comes back to the window)
	default:
		m.act = nil
	}
	return nil
}

// afterPrompt closes the window once what was typed for it was taken.
func (m *Model) afterPrompt(key string) {
	if m.act != nil && key == "enter" && m.prompt.mode == promptNone && m.picker == nil && m.bulkAsk == nil {
		m.act = nil
	}
}

// --- drawing ---

const (
	actWidth     = 68  // a window wants to be this wide
	valueWidth   = 44  // the chooser of a value beside it
	besideWidth  = 130 // the screen from which a value is chosen beside the window
	confirmWidth = 76
)

// actTitle is the title of the window open, and what is on its right: the task, how many,
// or the project.
func (m *Model) actTitle() (string, string) {
	w, l := m.act, m.lang
	title := map[windowKind]i18n.Text{windowSet: tWinSet, windowMove: tWinMove, windowOut: tWinOut,
		windowFilter: tSeeFilter, windowShow: tShowTitle, windowProject: tPaneWrite, windowActivity: tSeeFilter}[w.kind].In(l)
	switch {
	case w.filter != nil:
		n := m.listedCount()
		return title, tWinCount.N(l, n, n)
	case w.bulk:
		return title, tWinCount.N(l, len(w.tasks), len(w.tasks))
	case len(w.tasks) > 0:
		return title, one(w.tasks[0].Name)
	}
	return title, one(m.currentScope().name)
}

// renderAct draws the window open over back, and the chooser of a value beside it, or in
// its place where they do not both fit.
func (m *Model) renderAct(back string, bodyH int) string {
	want := actWidth
	if m.act.show != nil {
		if out, ok := m.renderShowFrame(back, bodyH); ok {
			return out
		}
		want = showWidth
	}
	r := m.windowSize(want, bodyH)
	beside := m.width >= besideWidth && !r.alone && m.picker != nil
	if m.picker != nil && !beside {
		return m.renderPickerOver(back, r, bodyH)
	}
	if beside { // (narrower when the two would not fit)
		r.x = min(r.x, max(0, m.width-r.w-valueWidth-2))
	}
	out := m.layWindow(back, m.actBox(r), r, bodyH)
	if beside {
		v := windowRect{x: r.x + r.w, y: r.y, w: min(valueWidth, m.width-r.x-r.w-1), maxH: r.maxH}
		out = m.renderPickerOver(out, v, bodyH)
	}
	return out
}

func (m *Model) actBox(r windowRect) string {
	w := m.act
	title, right := m.actTitle()
	inner := max(1, r.w-4)
	rows := m.actRows()
	keyW := 1
	if w.filter != nil {
		keyW = 0
	}
	for _, x := range rows {
		keyW = max(keyW, ansi.StringWidth(x.key))
	}
	var lines []string
	if w.search.typing || w.search.query != "" {
		s := "/ " + w.search.query
		if w.search.typing {
			s += "▏"
		}
		lines = append(lines, s)
	}
	keep := -1
	for i, x := range rows {
		if x.rule {
			lines = append(lines, m.ruleLine(inner))
			continue
		}
		if i == w.cursor {
			keep = len(lines)
		}
		lines = append(lines, m.windowRowLine(x, keyW, inner, i == w.cursor))
	}
	if len(rows) == 0 {
		lines = append(lines, m.st.dim.Render(tMoreNone.In(m.lang)))
	}
	foot := m.actNote()
	room := r.maxH - 2
	if foot != "" {
		room--
	}
	lines, w.top = m.scrolled(lines, w.top, keep, room)
	if foot != "" {
		lines = append(lines, m.footRule(len(lines), 1, r.maxH-2, inner)...)
		lines = append(lines, m.st.dim.Render(ansi.Truncate(foot, inner, "…")))
	}
	h := 0
	if r.alone {
		h = r.maxH
	}
	// the title keeps its place: the name of the task is what is cut
	if room := r.w - ansi.StringWidth(title) - 10; room >= 4 {
		right = ansi.Truncate(right, room, "…")
	}
	return m.box(title, m.st.dim.Render(right), lines, r.w, h, m.st.accent)
}

// actNote is the last line of the window open.
func (m *Model) actNote() string {
	w, l := m.act, m.lang
	switch {
	case w.kind == windowSet && w.bulk:
		return tWinSetNote.N(l, len(w.tasks), len(w.tasks))
	case w.kind == windowSet:
		return tWinSetFind.In(l)
	case w.kind == windowMove && len(w.tasks) > 0:
		return tWinMoveNote.In(l)
	case w.kind == windowFilter:
		return tSeeNote.In(l)
	case w.kind == windowShow:
		return tShowNote.In(l)
	case w.kind == windowActivity:
		return tActsNote.In(l)
	}
	return ""
}

// actFooter are the hints of the window open.
func (m *Model) actFooter() [][2]string {
	w, l := m.act, m.lang
	if m.frameFocused() {
		return m.showFooter()
	}
	choose, esc := [2]string{"enter", tFootChoose.In(l)}, [2]string{"esc", tFootClose.In(l)}
	if w.search.typing {
		return [][2]string{{"↑ ↓", tFootMove.In(l)}, choose, {"esc", tFootBack.In(l)}}
	}
	find := [2]string{"/", tMoreFind.In(l)}
	rows := m.actRows()
	first := func(key string, label string) [][2]string {
		if i := slices.IndexFunc(rows, func(r windowRow) bool { return r.key == key }); i >= 0 && rows[i].act != nil {
			return [][2]string{{key, label}}
		}
		return nil
	}
	switch w.kind {
	case windowSet:
		return append(first("s", tEditFieldsDue.In(l)), choose, find, esc)
	case windowMove:
		return append(first("m", tVerbSection.In(l)), choose, esc)
	case windowFilter:
		return [][2]string{{"enter", tFootToggle.In(l)}, {"f", tFootClearAll.In(l)}, find, esc}
	case windowShow:
		return [][2]string{{"v", tShowNext.In(l)}, {tShowFormKeys.In(l), tShowForms.In(l)}, choose, {"s", tShowSaveShort.In(l)}, esc}
	case windowProject, windowActivity:
		return [][2]string{choose, esc}
	}
	return append(first("o", tVerbBrowser.In(l)), choose, esc)
}

// --- a chooser as a window ---

// pickerAsWindow reports whether the chooser open is drawn in a window over the panes: those
// of verbs, and every confirmation.
func (m *Model) pickerAsWindow() bool {
	p := m.picker
	return p != nil && (p.kind != pickCardFields || m.cardFieldsWindow()) && (m.verbs() || m.confirming() == any(p))
}

// windowHeadRoom is how many lines windowHead can have in a window at r, with room left for
// the first answers.
func (m *Model) windowHeadRoom(r windowRect) int {
	n := r.maxH - 2 - min(len(m.picker.items), 3)
	if m.picker.foot != "" {
		n--
	}
	return n
}

// windowHead is the title of the chooser open and the lines above its items, in a window at
// r. Where they do not all fit, the names at the start of the body give way first.
func (m *Model) windowHead(r windowRect) (string, []string) {
	title, lines, names := m.windowHeadLines(r)
	room := m.windowHeadRoom(r)
	fit := func(room int) []string {
		over := len(lines) - room
		if n := names[1] - names[0]; over > 0 && over < n { // ("…" takes a line)
			at := names[1] - over - 1
			return slices.Concat(lines[:at], []string{"  …"}, lines[names[1]:])
		}
		return lines
	}
	warn := m.warnHeadLines(r)
	if len(warn) == 0 {
		return title, fit(room)
	}
	at, head := names[0], fit(room-len(warn)) // under the rows
	if len(head)+len(warn) > room {
		// The warning only tells: what would open without it opens with it (Issue #328). The
		// line over the answers gives way to it, then its own last lines.
		switch head = fit(room); {
		case len(head) > room: // (cut below anyway: the warning first)
			at = 0
		case len(m.picker.items) > 0 && len(head) > at:
			head = head[:len(head)-1]
			if free := max(1, room-len(head)); len(warn) > free {
				warn = warn[:free]
				warn[free-1] = ansi.Truncate(warn[free-1], max(1, r.w-5), "") + "…"
			}
		}
	}
	return title, slices.Concat(head[:at], warn, head[at:])
}

// warnHeadLines are the lines of the chooser's warn, in red, in a window at r.
func (m *Model) warnHeadLines(r windowRect) []string {
	var out []string
	for _, s := range m.picker.warn {
		for _, line := range strings.Split(wrapText(oneline.String(s), max(1, r.w-4), ""), "\n") {
			out = append(out, m.st.overdue.Render(line))
		}
	}
	return out
}

// windowHeadLines are all of them; names is where the names of the body are (from, to).
func (m *Model) windowHeadLines(r windowRect) (string, []string, [2]int) {
	p := m.picker
	var names [2]int
	inner := max(1, r.w-4)
	var lines []string
	add := func(s string, style func(...string) string) {
		if s == "" {
			lines = append(lines, "")
			return
		}
		for _, line := range strings.Split(wrapText(oneline.String(s), inner, ""), "\n") {
			lines = append(lines, style(line))
		}
	}
	plain := func(s ...string) string { return strings.Join(s, "") }
	title := oneline.String(p.title)
	if m.act != nil && p.back == nil && m.act.choosing != "" && !p.asks(m.lang) {
		title = m.act.choosing // (the window's row says the rest)
	} else if ansi.StringWidth(title) > r.w-6 { // a question is never cut
		add(title, m.st.paneTitle.Render)
		title = ""
	}
	for _, s := range p.rows { // (label and value: a confirmation's)
		lab := s[0]
		w := p.rowsWidth()
		for i, part := range strings.Split(wrapText(oneline.String(s[1]), max(1, inner-w-2), ""), "\n") {
			if i > 0 {
				lab = ""
			}
			if strings.HasPrefix(s[1], markLocal) { // (stays on this computer)
				part = m.st.localText.Render(part)
			}
			lines = append(lines, m.st.dim.Render(padRight(lab, w))+"  "+part)
		}
	}
	names[0], names[1] = len(lines), len(lines)
	for i, s := range p.body {
		add(s, plain)
		if i < p.names {
			names[1] = len(lines)
		}
	}
	add2 := len(lines)
	if p.note != "" {
		add(p.note, m.st.dim.Render)
	}
	if p.search.typing || p.search.query != "" {
		s := "/ " + p.search.query
		if p.search.typing {
			s += "▏"
		}
		lines = append(lines, s)
	}
	switch {
	case add2 == 0 || len(p.items) == 0:
	case len(p.rows) > 0 && m.verbs(): // (board 5-2)
		lines = append(lines, m.ruleLine(inner))
	default:
		lines = append(lines, "")
	}
	return title, lines, names
}

// renderPickerOver draws the chooser open in a window over back, at r.
func (m *Model) renderPickerOver(back string, r windowRect, bodyH int) string {
	p := m.picker
	inner := max(1, r.w-4)
	title, head := m.windowHead(r)
	var items []string
	keep := -1
	for i, it := range p.items {
		if !p.shown(i) {
			continue
		}
		if it.header {
			items = append(items, m.st.paneTitle.Render(one(it.label)))
			continue
		}
		if i == p.cursor {
			keep = len(items)
		}
		it.label, it.hint, it.strong = one(it.label), one(it.hint), one(it.strong) // (their spaces line them up)
		row := windowRow{label: it.label, value: it.hint}
		if it.disabled {
			row.why = it.hint
			if row.why == "" {
				row.why = " "
			}
		} else if i != p.cursor {
			switch {
			case it.strong != "":
				row.label = strings.Replace(row.label, it.strong, m.st.headerScope.Render(it.strong), 1)
			case it.localMark != "":
				row.label = strings.Replace(row.label, it.localMark, m.st.localText.Render(it.localMark), 1)
			}
		}
		items = append(items, m.windowRowLine(row, 0, inner, i == p.cursor))
	}
	if p.search.query != "" && !p.matched() {
		items = append(items, m.st.dim.Render(tPickerNoMatch.In(m.lang)))
	}
	// What a confirmation says and its answers scroll together when they do not both fit, so
	// that the answers are always reached.
	foot := 0
	if p.foot != "" {
		foot = 1
	}
	room := r.maxH - 2 - foot
	if len(head)+min(len(items), 3) > room {
		head = slices.Clone(head[:max(0, room-min(len(items), 3))])
		if n := len(head) - 1; n >= 0 { // (more was to be said)
			head[n] = ansi.Truncate(head[n], inner-1, "") + "…"
		}
	}
	items, p.top = m.scrolled(items, p.top, keep, room-len(head))
	all := append(slices.Clone(head), items...)
	if p.foot != "" {
		all = append(all, m.footRule(len(all), 1, r.maxH-2, inner)...)
		all = append(all, m.st.dim.Render(ansi.Truncate(p.foot, inner, "…"))) // (board 5-2)
	}
	h := 0
	if r.alone {
		h = r.maxH
	}
	return m.layWindow(back, m.box(title, "", all, r.w, h, m.st.accent), r, bodyH)
}

// rowsWidth is the width of the names of p.rows.
func (p *picker) rowsWidth() int {
	w := 0
	for _, s := range p.rows {
		w = max(w, ansi.StringWidth(s[0]))
	}
	return w
}

// asks reports whether p is a confirmation (it can be answered やめる).
func (p *picker) asks(l i18n.Lang) bool {
	cancel := tPickCancel.In(l)
	return len(p.body) > 0 || len(p.rows) > 0 || slices.ContainsFunc(p.items, func(it pickerItem) bool { return it.label == cancel })
}

// pickerFooter are the hints of a chooser drawn as a window.
func (m *Model) pickerFooter() [][2]string {
	p, l := m.picker, m.lang
	if m.cardFieldsWindow() && !p.search.typing {
		return m.showFooter()
	}
	if p.search.typing {
		return [][2]string{{"↑ ↓", tFootMove.In(l)}, {"enter", tFootChoose.In(l)}, {"esc", tFootBack.In(l)}}
	}
	if p.asks(l) {
		out := [][2]string{{"enter", tFootChoose.In(l)}}
		if p.editable() {
			out = append(out, [2]string{"e", tDeskEditFirst.In(l)})
		}
		return append(out, [2]string{"esc", tPickCancel.In(l)})
	}
	if p.kind == pickAskTo {
		return [][2]string{{"enter", tFootChoose.In(l)}, {"esc", tFootBack.In(l)}}
	}
	back := tFootClose.In(l)
	if m.act != nil {
		back = tFootBack.In(l)
	}
	return [][2]string{{"enter", tFootChoose.In(l)}, {"/", tMoreFind.In(l)}, {"esc", back}}
}

// --- dates ---

// dayShort is date (YYYY-MM-DD) as "12/22", with the year when it is not this year's.
func (m *Model) dayShort(date string) string {
	d, err := time.Parse(time.DateOnly, date)
	if err != nil {
		return date
	}
	if d.Year() != m.deps.Now().Year() {
		return d.Format("2006/1/2")
	}
	return d.Format("1/2")
}

// dayNamed is date as "12/22 (火)", with its time when it has one ("": なし).
func (m *Model) dayNamed(dueOn, dueAt string) string {
	at := ""
	if t, err := time.Parse(time.RFC3339, dueAt); dueAt != "" && err == nil {
		t = t.Local()
		dueOn, at = t.Format(time.DateOnly), " "+t.Format("15:04")
	}
	d, err := time.Parse(time.DateOnly, dueOn)
	if err != nil {
		return dateOrNone(m.lang, dueOn)
	}
	return m.dayShort(dueOn) + " (" + i18n.Weekday(m.lang, d.Weekday()) + ")" + at
}

// dayRelative is a due date in a row: "今日 12/22", else "12/28".
func (m *Model) dayRelative(dueOn string) string {
	if dueOn == "" {
		return tNone.In(m.lang)
	}
	if dueOn == m.deps.Now().Format(time.DateOnly) {
		return tToday.In(m.lang) + " " + m.dayShort(dueOn)
	}
	return m.dayShort(dueOn)
}

// dateItems are the choices of a date: in a window those of board 4-2, the date on the
// right; else as before (dueItems). The last two are to type it, and none.
func (m *Model) dateItems() []pickerItem {
	l, now := m.lang, m.deps.Now()
	if !m.verbs() {
		return dueItems(l, now)
	}
	item := func(name i18n.Text, d time.Time) pickerItem {
		date := d.Format(time.DateOnly)
		return pickerItem{label: name.In(l), value: date, hint: m.dayNamed(date, "")}
	}
	items := []pickerItem{item(tDueToday, now), item(tDueTomorrow, now.AddDate(0, 0, 1))}
	// (on the weekend this week's Friday is over)
	if wd := now.Weekday(); wd >= time.Monday && wd <= time.Friday {
		items = append(items, item(tDueThisFriday, now.AddDate(0, 0, int(time.Friday-wd))))
	}
	monday := (int(time.Monday)-int(now.Weekday())+6)%7 + 1
	items = append(items, item(tDueNextMonday, now.AddDate(0, 0, monday)))
	return append(items, pickerItem{label: tDueEnter.In(l), value: "?"}, pickerItem{label: tDueNone.In(l), value: ""})
}

// markCurrent marks the item of items whose value is current, and gives its place (0: none).
func markCurrent(l i18n.Lang, items []pickerItem, current string) int {
	for i := range items {
		if it := &items[i]; it.value == current && it.value != "?" {
			it.hint = strings.TrimSpace(it.hint + "  " + tCurrent.In(l))
			return i
		}
	}
	return 0
}
