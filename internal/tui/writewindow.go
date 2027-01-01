package tui

import (
	"errors"
	"image/color"
	"os"
	"slices"
	"strings"
	"time"

	"charm.land/bubbles/v2/textarea"
	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/amasok/asagao/internal/app"
	"github.com/amasok/asagao/internal/domain/desk"
	"github.com/amasok/asagao/internal/domain/oneline"
	"github.com/amasok/asagao/internal/domain/task"
	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/readmodel"
	"github.com/amasok/asagao/internal/termsafe"
)

// The write windows (Issue #326): a adds a task (board 2-2), c writes a comment (2-5). They
// are inputs (prompt.go promptState) drawn over the panes with tabs that say where what is
// typed goes, and what makes it.

// writeTab is a tab of a write window: where what is typed goes.
type writeTab struct {
	mode  promptName // the input it is
	label i18n.Text
	local bool // stays on this computer
	off   bool // cannot be used here (a subtask without a task chosen)
	under bool // a subtask of the window's task, not a task of the screen
	asIs  bool // the name is taken as typed: no date, person or tag is read in it

	// send makes what enter sends: a comment (its window is closed by then), or a task named
	// by the line typed.
	send func(m *Model, text string) tea.Cmd
	// plan is how a task written in the editor is made; false when it cannot go where the
	// window was opened any more (nil: a comment)
	plan func(m *Model) (addPlan, bool)
}

// writeState is what a write window holds besides its input.
type writeState struct {
	id      int            // which window this is (Model.windowSeq): an answer that comes later is only its own
	comment bool           // of a comment, not of a task
	area    textarea.Model // the text of a comment (a task's name is promptState.input)
	tabs    []writeTab     // (none: not a write window)
	tab     int

	commentGID    string // the task commented on (in Asana or on GitHub, or a local-only one)
	subtaskParent string // the task a subtask goes under
	anchorGID     string // the Asana task what is local goes on (anchor.go)
	// a comment on an item of GitHub: where it goes ("owner/name#12") and the item's type
	// (ghcomment.go)
	ghTo, ghType string
	// a task in an Asana project or under an Asana task (Issue #151 段 2): tab switches
	// between Asana (the default, every time) and the desk (local).
	canLocal, local bool
	// localTo is where tab puts the task (Issue #269): the window says it
	localTo localTarget
	// openScope is the screen the window was opened on: a task is made only there (Issue #269)
	openScope scopeKey
	scoped    bool // openScope was set (a opened the window)
	// mustLocal: what is typed was typed as local, and the screen it was reopened on has no
	// local place: it is not made in Asana (Issue #269)
	mustLocal bool

	parentName string // the task a subtask goes under, or a comment is written on
	// The place of a new task as it was when the window opened: moving the cursor behind
	// it, or a sync, does not change it.
	placed               bool
	section, sectionName string
	due                  string // the calendar's day ("": none)

	preview    app.QuickAddResult // what is read of what is typed
	previewSeq int

	followers int                 // who a comment notifies (-1: not known)
	users     []readmodel.UserRef // for @ in a comment (nil: not read yet)
	cand      int                 // the candidate chosen
	candOff   bool                // esc took the candidates off, until the @ is gone

	leaving bool // esc was pressed on what is typed: once more throws it away
	opening bool // ctrl+e was pressed and the editor is not up yet: keys do nothing
	// row is the row of the body it is drawn on, chosen once for a body rowOf high so that
	// it stays as the list behind it changes (0: not chosen).
	row, rowOf int
	saidLines  int // how many of the lines drawn last are what was said (said)
}

const (
	commentMinRows = 3
	commentMaxRows = 8
	// commentMaxLines bounds what can be typed or pasted, far above what Asana takes
	commentMaxLines = 10000
	maxCandidates   = 5
)

// writing reports whether a write window is open.
func (m *Model) writing() bool { return len(m.prompt.tabs) > 0 }

// commenting reports whether it is the one of a comment.
func (m *Model) commenting() bool { return m.prompt.comment }

// writeTo is the tab of the write window that is on (none: the zero tab).
func (m *Model) writeTo() writeTab {
	if p := &m.prompt; p.tab >= 0 && p.tab < len(p.tabs) {
		return p.tabs[p.tab]
	}
	return writeTab{}
}

// localWrite reports whether what is typed stays on this computer.
func (m *Model) localWrite() bool { return m.writeTo().local }

func newArea() textarea.Model {
	a := textarea.New()
	a.Prompt, a.ShowLineNumbers, a.CharLimit = "", false, 0
	a.DynamicHeight, a.MinHeight, a.MaxHeight, a.MaxContentHeight = true, commentMinRows, commentMaxRows, commentMaxLines
	a.KeyMap.InsertNewline.SetKeys("shift+enter", "ctrl+j") // (enter sends)
	a.KeyMap.Paste.SetEnabled(false)                        // (the terminal pastes: tea.PasteMsg)
	st := a.Styles()
	plain := textarea.StyleState{Selection: st.Focused.Selection}
	st.Focused, st.Blurred = plain, plain
	st.Cursor.Blink = false
	a.SetStyles(st)
	return a
}

// --- opening ---

// offers reports whether action id can be used now.
func (m *Model) offers(id string) bool {
	return slices.ContainsFunc(m.available(), func(a action) bool { return a.id == id })
}

// openAdd opens the window that adds a task, on the tab mode; its tabs are given after.
func (m *Model) openAdd(mode promptName) {
	m.openPrompt(promptState{mode: mode})
	m.windowSeq++
	m.prompt.id = m.windowSeq
}

// openWriteComment opens the window of a comment w, on the first of its tabs.
func (m *Model) openWriteComment(w writeState) tea.Cmd {
	w.comment, w.area, w.followers = true, newArea(), -1
	m.openPrompt(promptState{mode: w.tabs[0].mode, writeState: w})
	m.prompt.input.Blur() // (typed in the area)
	return m.prompt.area.Focus()
}

// The tabs of the window that adds a task.

func createTab(local bool) writeTab {
	return writeTab{mode: promptCreate, label: tAddTask, local: local, send: (*Model).createTask, plan: (*Model).planCreate}
}

func subtaskTab(parent string) writeTab {
	return writeTab{mode: promptSubtask, label: tAddSubtask, under: true, local: app.LocalOnly(parent), off: parent == "",
		send: func(m *Model, text string) tea.Cmd { return m.createSubtask(parent, text) },
		plan: func(m *Model) (addPlan, bool) { return m.planSubtask(parent), true }}
}

// anchorSubtaskTab is for a local subtask of Asana task g (never made in Asana).
func anchorSubtaskTab(g string) writeTab {
	return writeTab{mode: promptAnchorSubtask, label: tAddSubtask, under: true, asIs: true, local: true,
		send: func(m *Model, text string) tea.Cmd { return m.addAnchorSubtask(g, text) },
		plan: func(m *Model) (addPlan, bool) {
			return addPlan{in: app.CreateHereInput{Parent: g, Local: true}, done: m.deskAddedHere(), keep: true}, true
		}}
}

// anchorCommentTab is for a comment in the local thread of Asana task g.
func anchorCommentTab(g string) writeTab {
	return writeTab{mode: promptAnchorComment, label: tCommentToLocal, local: true,
		send: func(m *Model, text string) tea.Cmd { return m.addAnchorComment(g, text) }}
}

// setAddTabs gives the add window, just opened, its tabs; sub: for a subtask.
func (m *Model) setAddTabs(sub bool) {
	p := &m.prompt
	sc := m.currentScope()
	p.tab = 0
	if sub && !p.scoped { // (S by [keys]: the add window on its second tab)
		p.openScope, p.scoped = keyOf(sc), true
		p.localTo = m.localPlace()
		p.canLocal = p.localTo != localNone
	}
	m.rememberPlace()
	if p.subtaskParent == "" && m.offers("add_subtask") {
		if t := m.actionTask(); t != nil {
			p.subtaskParent, p.parentName = t.GID, t.Name
		}
	}
	under := subtaskTab(p.subtaskParent)
	if here := sc.kind == scopeProject && sc.local; here && !under.local && !under.off {
		// An Asana task put in a local project: what is typed there stays local under it too
		// (design-1.md 4 章: both of a local project's tabs are ⌂).
		under = anchorSubtaskTab(p.subtaskParent)
		p.anchorGID = p.subtaskParent
		if p.parentName == "" {
			if t := m.actionTask(); t != nil && t.GID == p.subtaskParent {
				p.parentName = t.Name
			}
		}
	}
	create := createTab(sc.kind == scopeProject && sc.local)
	create.off = !m.canCreateHere()
	p.tabs = []writeTab{create, under}
	if p.canLocal {
		here := createTab(true)
		here.label = tAddLocal
		p.tabs = append(p.tabs, here)
	}
	if sub || p.subtaskParent != "" && (m.selectedSubtask() != nil || sc.kind.deskList()) { // (on a subtask's row, or no place for a task)
		m.switchWriteTab(1)
	}
}

// canCreateHere: a task can be made in the scope open (not in a GitHub Project, nor in a list
// of the local data such as ⌂ 返事待ち, which is no place for one).
func (m *Model) canCreateHere() bool {
	sc := m.currentScope()
	return sc.gh == nil && !m.onGitHubScope() && !sc.kind.deskList()
}

// rememberPlace keeps where a new task goes from now on: the section of the task selected,
// or of the heading or the board's empty column the cursor is on, and the calendar's day.
func (m *Model) rememberPlace() {
	p := &m.prompt
	p.placed, p.section, p.sectionName, p.due = true, "", "", ""
	if m.calendarActive() {
		p.due = m.cal.day.Format(time.DateOnly) // the day selected in the calendar
	}
	sc := m.currentScope()
	t := m.selectedTask()
	if sc.kind != scopeProject {
		return
	}
	if t == nil {
		if !m.calendarActive() {
			_, p.section, p.sectionName = m.sectionHere()
		}
		return
	}
	for _, ms := range t.Memberships {
		// (a local-only task's: one of the project's, not the section that is not found,
		// Issue #151 段 2)
		if ms.ProjectGID == sc.project && (!t.Place.IsDesk() || slices.ContainsFunc(sc.sections, func(s readmodel.SectionView) bool { return s.GID == ms.SectionGID })) {
			p.section, p.sectionName = ms.SectionGID, ms.SectionName
		}
	}
}

// placeSection is the section remembered, as it is now: one made offline has another gid
// once it is sent, and one deleted meanwhile is none (the first section).
func (m *Model) placeSection(sc scope) string {
	p := &m.prompt
	if !p.placed {
		m.rememberPlace()
	}
	has := func(f func(s readmodel.SectionView) bool) int { return slices.IndexFunc(sc.sections, f) }
	if p.section == "" || len(sc.sections) == 0 || has(func(s readmodel.SectionView) bool { return s.GID == p.section }) >= 0 {
		return p.section
	}
	if i := has(func(s readmodel.SectionView) bool { return s.Name == p.sectionName }); i >= 0 {
		return sc.sections[i].GID
	}
	return ""
}

// openAnchorAdd opens the add window for a local subtask of Asana task gid (the ⌂ screen).
func (m *Model) openAnchorAdd(gid, name string) tea.Cmd {
	m.openAdd(promptAnchorSubtask)
	m.prompt.anchorGID, m.prompt.parentName = gid, name
	m.prompt.tabs = []writeTab{anchorSubtaskTab(gid)}
	return m.prompt.input.Focus()
}

// openComment opens the comment window on task t: to Asana first, or only local; on an item
// of GitHub, to GitHub (ghcomment.go).
func (m *Model) openComment(t readmodel.TaskSummary) tea.Cmd {
	if t.GitHub != nil || app.OnGitHub(t.GID) {
		return m.openGitHubComment(t)
	}
	gid := t.GID
	w := writeState{commentGID: gid, parentName: t.Name, tabs: []writeTab{{mode: promptComment, label: tCommentToAsana,
		send: func(m *Model, text string) tea.Cmd { return m.addComment(gid, text) }}}}
	if t.Place.IsDesk() {
		w.tabs[0].local, w.tabs[0].label = true, tCommentToLocal
		return m.openWriteComment(w)
	}
	if m.offers("local_thread") {
		w.anchorGID = gid
		w.tabs = append(w.tabs, anchorCommentTab(gid))
	}
	return tea.Batch(m.openWriteComment(w), m.loadCommentPeople(gid))
}

// openAnchorComment opens the comment window for the local notes of Asana task gid.
func (m *Model) openAnchorComment(gid, name string) tea.Cmd {
	return m.openWriteComment(writeState{anchorGID: gid, parentName: name, tabs: []writeTab{anchorCommentTab(gid)}})
}

// commentPeopleMsg is who a comment on task gid notifies and who can be mentioned.
type commentPeopleMsg struct {
	gid       string
	followers int // (-1: not known)
	users     []readmodel.UserRef
}

func (m *Model) loadCommentPeople(gid string) tea.Cmd {
	st := m.deps.App
	return func() tea.Msg {
		msg := commentPeopleMsg{gid: gid, followers: -1}
		msg.users, _ = st.Query().ListUsers(m.ctx) // (not read: @ is typed as it is)
		if r, err := st.Query().ReadTask(m.ctx, gid); err == nil && r.Task != nil && r.Task.DetailsFetchedAt != "" {
			me, _ := st.Query().MeGID(m.ctx)
			msg.followers = 0
			for _, f := range r.Task.Followers {
				if f.GID != me {
					msg.followers++
				}
			}
		}
		return msg
	}
}

// --- keys ---

// switchWriteTab turns to tab i.
func (m *Model) switchWriteTab(i int) {
	p := &m.prompt
	p.tab = i
	p.mode = p.tabs[i].mode
	p.local = p.canLocal && p.tabs[i].local && i > 0
}

// nextWriteTab turns to the next tab that can be used, d ahead.
func (m *Model) nextWriteTab(d int) {
	p := &m.prompt
	for i := 1; i < len(p.tabs); i++ {
		if j := ((p.tab+d*i)%len(p.tabs) + len(p.tabs)) % len(p.tabs); !p.tabs[j].off {
			m.switchWriteTab(j)
			return
		}
	}
	if slices.ContainsFunc(p.tabs, func(t writeTab) bool { return t.off && t.under }) {
		m.status = tAddNoTask.In(m.lang)
	}
}

// typedText is what is typed in the write window open.
func (m *Model) typedText() string {
	if m.commenting() {
		return m.prompt.area.Value()
	}
	return m.prompt.input.Value()
}

func (m *Model) handleWriteKey(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	p := &m.prompt
	key := msg.String()
	if p.opening { // (enter here would make it, and the editor make it again)
		return m, nil
	}
	leaving := p.leaving
	p.leaving = false
	if cs := m.candidates(); len(cs) > 0 {
		p.cand = clamp(p.cand, 0, len(cs)-1)
		switch key {
		case "up", "ctrl+p":
			p.cand = max(0, p.cand-1)
			return m, nil
		case "down", "ctrl+n":
			p.cand = min(p.cand+1, len(cs)-1)
			return m, nil
		case "enter":
			m.putMention(cs[p.cand])
			return m, nil
		case "esc":
			p.candOff = true
			return m, nil
		}
	}
	switch key {
	case "esc":
		if !leaving && strings.TrimSpace(m.typedText()) != "" {
			p.leaving = true
			return m, nil
		}
		m.closePrompt()
		return m, nil
	case "tab", "shift+tab":
		d := 1
		if key == "shift+tab" {
			d = -1
		}
		m.nextWriteTab(d)
		return m, m.readTyped()
	case "enter":
		return m, m.submitWrite()
	case "ctrl+e":
		return m, m.writeInEditor()
	}
	return m, m.typeInWindow(msg)
}

// typeInWindow gives msg, a key or a paste, to the input of the write window. What is
// pasted never sends it: the newlines of a name are spaces, those of a comment stay.
func (m *Model) typeInWindow(msg tea.Msg) tea.Cmd {
	var cmd tea.Cmd
	if m.commenting() {
		m.prompt.area, cmd = m.prompt.area.Update(msg)
		if _, ok := m.mentionTyped(); !ok {
			m.prompt.candOff, m.prompt.cand = false, 0
		}
		return cmd
	}
	before := m.prompt.input.Value()
	m.prompt.input, cmd = m.prompt.input.Update(msg)
	if m.prompt.input.Value() == before {
		return cmd
	}
	return tea.Batch(cmd, m.readTyped())
}

// submitWrite does what enter does: adds the task or sends the comment. The add window
// stays open for the next one.
func (m *Model) submitWrite() tea.Cmd {
	p := &m.prompt
	text := strings.TrimSpace(m.typedText())
	if text == "" {
		return nil
	}
	to, id := m.writeTo(), p.id
	if m.commenting() {
		m.closePrompt()
		return to.send(m, text)
	}
	p.input.Reset()
	p.preview, p.notice = app.QuickAddResult{}, ""
	cmd := to.send(m, text) // (it may open the window again with text, reopenCreate)
	if cmd == nil {
		return nil
	}
	return tea.Batch(func() tea.Msg {
		msg := cmd()
		if d, ok := msg.(writeDoneMsg); ok && d.err != nil {
			d.typed, d.typedIn, d.typedLocal = text, id, to.local
			return d
		}
		return msg
	}, m.readTyped())
}

// keepTyped puts what could not be made back in the add window it was typed in, when that
// is still open on the same side (what was typed as local never goes to Asana) and nothing
// else was typed meanwhile; the message says it otherwise.
func (m *Model) keepTyped(d writeDoneMsg) tea.Cmd {
	if d.typed == "" {
		return nil
	}
	if !m.writing() || m.commenting() || m.prompt.id != d.typedIn || m.localWrite() != d.typedLocal || m.prompt.input.Value() != "" {
		m.sayLeft(m.status + ": " + oneline.String(termsafe.String(d.typed)))
		return nil
	}
	m.prompt.input.SetValue(d.typed)
	m.prompt.input.CursorEnd()
	return m.readTyped()
}

// --- what is read of a task's line ---

type addPreviewMsg struct {
	id  int // the window's
	seq int
	r   app.QuickAddResult
	err error
}

// readTyped reads what is typed in the add window as creating it will (quickCreate), from
// the cache only.
func (m *Model) readTyped() tea.Cmd {
	if !m.writing() || m.commenting() {
		return nil
	}
	p := &m.prompt
	p.previewSeq++
	line, now := strings.TrimSpace(p.input.Value()), m.deps.Now()
	to := m.writeTo()
	if line == "" || to.asIs {
		p.preview = app.QuickAddResult{}
		return nil
	}
	if to.local {
		p.preview, _ = app.ParseQuickAddDates(line, now)
		return nil
	}
	project := ""
	if !to.under {
		project = m.currentProject()
	}
	id, seq, st := p.id, p.previewSeq, m.deps.App
	return func() tea.Msg {
		r, err := st.QuickAdd().In(project).Read(m.ctx, line, now)
		return addPreviewMsg{id: id, seq: seq, r: r, err: err}
	}
}

// paste is a paste, as the keys: only what is uppermost takes it. taken: it is not for the
// search's line.
func (m *Model) paste(msg tea.PasteMsg) (cmd tea.Cmd, taken bool) {
	switch {
	case m.topIs(layerSearch):
		return nil, false
	case m.topIs(layerFrame):
		if f := m.act.show.frame; f.naming && !f.saving { // (a view's name is a line)
			m.status = ""
			m.addViewName(one(strings.NewReplacer("\r\n", " ", "\r", " ", "\n", " ").Replace(strings.TrimSpace(msg.Content))))
		}
		return nil, true
	case !m.topIs(layerPrompt) || !m.writing() || m.prompt.opening:
		return nil, true
	}
	m.status, m.prompt.leaving = "", false
	// Newlines come as \r from some terminals. The characters that reorder or hide text
	// are dropped: what is seen is what is sent.
	msg.Content = termsafe.String(strings.NewReplacer("\r\n", "\n", "\r", "\n").Replace(msg.Content))
	return m.typeInWindow(msg), true
}

func (msg addPreviewMsg) handle(m *Model) tea.Cmd {
	if msg.id == m.prompt.id && msg.seq == m.prompt.previewSeq && msg.err == nil && m.writing() {
		m.prompt.preview = msg.r
	}
	return nil
}

func (msg commentPeopleMsg) handle(m *Model) tea.Cmd {
	if m.commenting() && m.prompt.commentGID == msg.gid {
		m.prompt.followers, m.prompt.users = msg.followers, msg.users
	}
	return nil
}

func (msg writeEditorReadyMsg) handle(m *Model) tea.Cmd {
	if msg.err != nil {
		m.status = tEditStartError.F(m.lang, errText(m.lang, msg.err))
		return m.backToWindow(msg.w)
	}
	return m.runEditor(msg.w.path, func(err error) tea.Msg { return writeEditorDoneMsg{w: msg.w, err: err} })
}

func (msg writeEditorDoneMsg) handle(m *Model) tea.Cmd { return m.applyWriteEditor(msg) }

// --- mentions ---

// mentionTyped is the @word before the cursor of a comment, without the @. An @ after a
// letter or a digit of ASCII is an address, not a mention.
func (m *Model) mentionTyped() (string, bool) {
	lines := strings.Split(m.prompt.area.Value(), "\n")
	row := m.prompt.area.Line()
	if row >= len(lines) {
		return "", false
	}
	before := []rune(lines[row])
	before = before[:clamp(m.prompt.area.Column(), 0, len(before))]
	for i := len(before) - 1; i >= 0; i-- {
		switch r := before[i]; {
		case r == ' ' || r == '\t' || r == '　':
			return "", false
		case r == '@' || r == '＠':
			if i > 0 && before[i-1] < 0x80 && (isASCIIAlnum(before[i-1]) || before[i-1] == '[') {
				return "", false
			}
			return string(before[i+1:]), true
		}
	}
	return "", false
}

func isASCIIAlnum(r rune) bool {
	return r >= '0' && r <= '9' || r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z'
}

// candidates are the people whose name has what is typed after @, at most maxCandidates.
func (m *Model) candidates() []readmodel.UserRef {
	if !m.commenting() || m.localWrite() || m.githubCommenting() || m.prompt.candOff {
		return nil
	}
	q, ok := m.mentionTyped()
	if !ok || q == "" {
		return nil
	}
	var out []readmodel.UserRef
	for _, u := range m.prompt.users {
		if u.GID != "" && strings.Contains(strings.ToLower(u.Name), strings.ToLower(q)) {
			if out = append(out, u); len(out) == maxCandidates {
				break
			}
		}
	}
	return out
}

// mentionEscape escapes what Markdown reads in a name.
var mentionEscape = strings.NewReplacer(`\`, `\\`, `[`, `\[`, `]`, `\]`, `*`, `\*`, `_`, `\_`, "`", "\\`", `<`, `\<`, `~`, `\~`)

// putMention puts u in place of the @word before the cursor, as a comment's Markdown has a
// mention (richtext).
func (m *Model) putMention(u readmodel.UserRef) {
	q, ok := m.mentionTyped()
	if !ok {
		return
	}
	for range len([]rune(q)) + 1 {
		m.prompt.area, _ = m.prompt.area.Update(tea.KeyPressMsg{Code: tea.KeyBackspace})
	}
	m.prompt.area.InsertString("[@" + mentionEscape.Replace(one(u.Name)) + "](asana:user:" + u.GID + ") ")
	m.prompt.cand = 0
}

// --- the editor (ctrl+e, verbs) ---

// writeEditor is what the editor opened from a write window works on.
type writeEditor struct {
	state promptState // the window, to go back to
	path  string
	text  string // the file as it was written
	doc   taskDoc
	read  app.QuickAddResult // what the line had besides the doc's fields (its tags, its type)
}

type (
	writeEditorReadyMsg struct {
		w   writeEditor
		err error
	}
	writeEditorDoneMsg struct {
		w   writeEditor
		err error
	}
)

// writeInEditor opens what is typed in the editor: a comment's text, or a new task's name,
// due date, assignee and section.
func (m *Model) writeInEditor() tea.Cmd {
	if m.deps.RunEditor == nil {
		m.status = tEditNoEditor.In(m.lang)
		return nil
	}
	w := writeEditor{state: m.prompt}
	m.prompt.opening = true // (until w.state is put back)
	if m.commenting() {
		w.text = strings.TrimRight(m.prompt.area.Value(), "\n")
		head := commentTemplate(m.lang)
		if m.localWrite() {
			head = tAnchorTemplate.In(m.lang) + "\n\n"
		}
		if w.text == "" { // (nothing to keep off the edges)
			w.text = head
		} else {
			w.text = EditorText(m.lang, head, w.text)
		}
		return func() tea.Msg {
			var err error
			w.path, err = writeTemp("asagao-comment-*.md", w.text)
			return writeEditorReadyMsg{w: w, err: err}
		}
	}
	p, sc, l, now := m.prompt, m.currentScope(), m.lang, m.deps.Now()
	to := m.writeTo()
	local := to.local
	line, st, project := strings.TrimSpace(p.input.Value()), m.deps.App, ""
	w.doc = taskDoc{Local: local}
	if !to.under {
		project = m.currentProject()
		w.doc.Due = p.due // (the calendar's day is not a subtask's)
		switch {
		case sc.kind != scopeProject:
			w.doc.Assignee = "me"
		case p.localTo != localDefault:
			w.doc.HasSection, w.doc.Section = true, m.placeSectionName(sc)
		}
	}
	return func() tea.Msg {
		var err error
		if local {
			w.read, _ = app.ParseQuickAddDates(line, now)
		} else if w.read, err = st.QuickAdd().In(project).Read(m.ctx, line, now); err != nil {
			return writeEditorReadyMsg{w: w, err: err}
		}
		w.doc.Name = w.read.Name
		if w.read.Due != "" {
			w.doc.Due = w.read.Due
		}
		if a := w.read.Assignee; a != nil {
			w.doc.Assignee = a.Name
			if w.read.AssigneeIsMe {
				w.doc.Assignee = "me"
			}
		}
		w.doc = w.doc.asRead()
		w.text = w.doc.Text(l)
		w.path, err = writeTemp("asagao-task-*.md", w.text)
		return writeEditorReadyMsg{w: w, err: err}
	}
}

// backToWindow opens the write window again as it was.
func (m *Model) backToWindow(w writeEditor) tea.Cmd {
	m.prompt = w.state
	if m.commenting() {
		return m.prompt.area.Focus()
	}
	return m.prompt.input.Focus()
}

// applyWriteEditor makes what was written in the editor; what is empty or as it was makes
// nothing, and the window is open again with what was typed.
func (m *Model) applyWriteEditor(msg writeEditorDoneMsg) tea.Cmd {
	w := msg.w
	if msg.err != nil {
		m.sayLeft(tEditEditorLeft.F(m.lang, w.path, errText(m.lang, msg.err)))
		return m.backToWindow(w)
	}
	data, err := os.ReadFile(w.path)
	if err != nil {
		m.sayLeft(errText(m.lang, err))
		return m.backToWindow(w)
	}
	m.prompt = w.state
	if m.commenting() {
		text := stripCommentTemplate(string(data))
		if m.localWrite() {
			text = dropAnchorTemplate(string(data))
		}
		os.Remove(w.path)
		if text == "" || string(data) == w.text {
			return m.backToWindow(w)
		}
		m.prompt.area.SetValue(text)
		return m.submitWrite()
	}
	if string(data) == w.text {
		os.Remove(w.path)
		return m.backToWindow(w)
	}
	doc, err := parseTaskDoc(string(data)) // (without a name it is not read: the file is kept)
	if err != nil {
		why := ansi.Truncate(oneline.String(errText(m.lang, err)), maxWhy, "…") // (the window cuts the end)
		m.sayLeft(tEditUnreadable.F(m.lang, why, w.path))
		return m.backToWindow(w)
	}
	plan, ok := m.writeTo().plan(m)
	if !ok {
		cmd := m.reopenCreate(w.state.input.Value())
		m.prompt.notice = tEditKept.F(m.lang, w.path) + " " + m.prompt.notice // (only its line is back in the window)
		m.leftSaid = true
		return cmd
	}
	m.prompt.input.Reset()
	m.prompt.preview = app.QuickAddResult{}
	return tea.Batch(m.prompt.input.Focus(), m.createFromDoc(w, doc, plan))
}

// createFromDoc makes the task written in the editor where plan says. The editor's file is
// removed once all of it is saved.
func (m *Model) createFromDoc(w writeEditor, doc taskDoc, plan addPlan) tea.Cmd {
	now := m.deps.Now()
	ctx, tasks, sections := m.ctx, m.tasks(now), m.sections(now)
	typed, id, local := w.state.input.Value(), w.state.id, m.localWrite()
	var wrote wroteLocal
	if plan.in.Local {
		wrote = m.writingOn(plan.in.Parent)
	}
	return func() tea.Msg {
		// The file left is said first: the window cuts the end of what is long.
		left := tEditKept.F(m.lang, w.path) + " "
		fail := func(err error) tea.Msg { // (only its line goes back to the window)
			return writeDoneMsg{err: &leftError{errors.New(left + errText(m.lang, err))}, typed: typed, typedIn: id, typedLocal: local}
		}
		// (its notes are written after it is made: a task without them would be left)
		if err := task.CheckNotesLen(doc.Body); err != nil {
			return fail(err)
		}
		where := ""
		in := plan.in
		in.Name, in.Tags, in.Subtype, in.CustomType = doc.Name, w.read.Tags, w.read.Subtype, w.read.CustomType
		var up app.UpdateTaskInput
		up.Due = &doc.Due
		if doc.Assignee != w.doc.Assignee {
			up.Assignee = &doc.Assignee
		} else if a := w.read.Assignee; a != nil {
			in.Assignee = &a.GID
		}
		u, err := tasks.ResolveUpdate(ctx, up)
		if err != nil {
			return fail(err)
		}
		if u.Due != nil {
			in.Due = *u.Due
		}
		if u.Assignee != nil {
			in.Assignee = u.Assignee
		}
		if in.Project != "" && doc.Section != w.doc.Section {
			if _, in.Section, err = sections.ResolveIn(ctx, in.Project, doc.Section); err != nil {
				return fail(err)
			}
		}
		if in.Local || app.LocalOnly(in.Project) || app.LocalOnly(in.Parent) {
			in.Tags, in.Assignee, in.CustomType = nil, nil, ""
		}
		gid, err := tasks.CreateHere(ctx, in)
		if err != nil && gid == "" {
			return fail(err)
		}
		var rest app.UpdateTaskInput
		if doc.Body != "" {
			rest.Notes = &doc.Body
		}
		if doc.Completed {
			rest.Completed = &doc.Completed
		}
		if rest.Notes != nil || rest.Completed != nil {
			u, uerr := tasks.ResolveUpdateFor(ctx, gid, rest)
			if uerr == nil {
				_, uerr = tasks.UpdateHere(ctx, gid, u)
			}
			if uerr != nil { // (made without its notes: they are only in that file)
				err, where = uerr, left
			}
		}
		if where == "" {
			os.Remove(w.path)
		}
		status := plan.done + termsafe.String(doc.Name)
		if err != nil { // made, but not all of it
			status += " (" + errText(m.lang, err) + ")"
		}
		wrote = wrote.made(gid)
		if plan.keep {
			gid = ""
		}
		d := writeDoneMsg{status: status, gid: gid, wrote: wrote}
		if plan.deskDefault {
			d = m.nameDeskDefault(d)
		}
		d.status, d.left = where+d.status, where != ""
		return d
	}
}

// --- drawing ---

// The width a write window wants to be.
const (
	addWidth     = 84
	commentWidth = 90
)

// renderWrite draws the write window over back, the body behind it.
func (m *Model) renderWrite(back string, bodyH int) string {
	want, title := addWidth, tAddTitle.In(m.lang)
	if m.commenting() {
		want, title = commentWidth, tCommentTitle.In(m.lang)
	}
	r := m.windowSize(want, bodyH)
	m.prompt.saidLines = 0
	edge := m.st.accent
	if m.localWrite() {
		edge = m.st.local
	}
	inner, room := max(1, r.w-4), max(1, r.maxH-2)
	var lines []string
	if m.commenting() {
		lines = m.commentLines(inner, room, edge)
	} else {
		lines = m.addLines(inner, room, edge)
	}
	if n := m.prompt.saidLines; n > 0 && n < len(lines) {
		lines = slices.Insert(lines, len(lines)-n, m.footRule(len(lines)-n, n, room, inner)...)
	}
	if len(lines) > room { // (what was said last stays)
		said, from := min(m.prompt.saidLines, max(1, room-2)), len(lines)-m.prompt.saidLines
		lines = append(slices.Clone(lines[:room-said]), lines[from:from+said]...)
	}
	h := 0
	if r.alone {
		h = r.maxH
	} else {
		r.y = m.writeRow(back, len(lines)+2, bodyH)
	}
	right := ""
	if m.commenting() { // (what the comment is on: the window may hide it)
		right = m.st.dim.Render(ansi.Truncate(one(m.prompt.parentName), max(0, r.w-ansi.StringWidth(title)-10), "…"))
	}
	if m.githubCommenting() { // (where it goes, while it is written: the number is never cut)
		right = m.st.githubText.Render("GitHub") + "  " + ansi.TruncateLeft(m.prompt.ghTo, max(0, ansi.StringWidth(m.prompt.ghTo)-max(0, r.w-ansi.StringWidth(title)-18)), "…")
	}
	return m.layWindow(back, m.box(title, right, lines, r.w, h, edge), r, bodyH)
}

// writeRow is the row of the body the window, high lines high, starts on: the third one, or
// where it leaves what is selected in the list behind it in sight, below it or above it. It
// is chosen once and stays while the window is open.
func (m *Model) writeRow(back string, high, bodyH int) int {
	p := &m.prompt
	if p.rowOf == bodyH {
		return p.row
	}
	p.row, p.rowOf = windowTop, bodyH
	first, last := -1, -1
	for i, l := range strings.Split(ansi.Strip(back), "\n") {
		if strings.Contains(l, selectedBar) {
			if first < 0 {
				first = i
			}
			last = i
		}
	}
	switch {
	case first < 0 || last < windowTop || first >= windowTop+high: // (not hidden)
	case last+1+high <= bodyH:
		p.row = last + 1
	case first >= high:
		p.row = first - high
	}
	return p.row
}

// saidMost is how many lines what is said can take.
const saidMost = 5

// said are the lines at the bottom of a write window, w wide: what was just done or
// refused, or hint.
func (m *Model) said(hint string, w int) []string {
	s := m.st.dim.Render(hint)
	switch {
	case m.prompt.leaving:
		s = m.st.today.Render(tEscAgain.In(m.lang))
	case m.status != "":
		s = m.st.today.Render(oneline.String(m.status))
	case m.prompt.notice != "":
		s = m.st.today.Render(m.prompt.notice)
	}
	lines := hang("", s, w)
	lines = lines[:min(len(lines), saidMost)]
	m.prompt.saidLines = len(lines)
	return lines
}

// writeTabLine draws the tabs of the window.
func (m *Model) writeTabLine() string {
	names := make([]string, len(m.prompt.tabs))
	off := map[int]bool{}
	for i, t := range m.prompt.tabs {
		off[i], names[i] = t.off, t.label.In(m.lang)
		if t.local {
			names[i] = markLocal + " " + names[i]
		}
	}
	return m.tabLine(names, m.prompt.tab, off, m.localWrite())
}

// field is a line of the add window: its name in a column, and its value.
func (m *Model) field(name i18n.Text, value string) string {
	return m.st.label.Render(padRight(name.In(m.lang), 10)) + value
}

func (m *Model) addLines(w, room int, edge color.Color) []string {
	p, l := &m.prompt, m.lang
	framed := room >= 9
	in := w
	if framed {
		in -= 4
	}
	p.input.Prompt, p.input.Placeholder = "", ""
	p.input.SetWidth(max(5, in-1))
	st := p.input.Styles()
	st.Cursor.Color = m.st.bar // (boards 2-2 and 2-3)
	p.input.SetStyles(st)
	lines := []string{p.input.View()}
	if framed {
		lines = strings.Split(m.box("", "", lines, w, 0, edge), "\n")
	}
	lines = append(lines, m.writeTabLine(), m.field(tAddPlace, m.addPlace()))
	none := m.st.dim.Render(tAddNone.In(l))
	hint := tAddHint.In(l)
	to := m.writeTo()
	if to.asIs {
		return append(lines, m.said(tAddLocalOnly.In(l), w)...)
	}
	r := p.preview
	due := r.Due
	if due == "" && !to.under {
		due = p.due
	}
	switch {
	case due != "":
		lines = append(lines, m.field(tAddDue, m.st.today.Render(m.dayWords(due))))
	case r.MidDue:
		lines = append(lines, m.field(tAddDue, m.st.today.Render(tAddMidDue.In(l))))
	default:
		lines = append(lines, m.field(tAddDue, none))
	}
	if to.local {
		return append(lines, m.said(tAddLocalHint.In(l), w)...)
	}
	why := ""
	if r.Unread != "" && r.UnreadReason(l) != "" {
		why = tAddUnread.F(l, one(r.Unread), one(r.UnreadReason(l)))
		if r.NotCached() && m.asana() != nil {
			why += tAddFindLater.In(l)
		}
		why = m.st.today.Render(why)
	}
	unread := func(marks string) bool { return why != "" && strings.ContainsAny(string([]rune(r.Unread)[:1]), marks) }
	who, tags := none, none
	switch {
	case r.Assignee != nil && r.Assignee.Name != "":
		who = one(r.Assignee.Name)
	case r.Assignee != nil && r.AssigneeIsMe:
		who = tAddMe.In(l)
	case unread("@＠"):
		who = why
	case !to.under && m.currentScope().kind != scopeProject: // (assigned to me: CreateHere)
		who = tAddMe.In(l)
	}
	if len(r.Tags) > 0 {
		var names []string
		for _, t := range r.Tags {
			names = append(names, "#"+one(t.Name))
		}
		tags = m.st.who.Render(strings.Join(names, " "))
	}
	if unread("#＃") {
		tags = strings.TrimSpace(strings.TrimPrefix(tags, none) + " " + why)
	}
	lines = append(lines, m.field(tAddAssignee, who), m.field(tAddTags, tags))
	switch {
	case r.Subtype == task.SubtypeCustom:
		lines = append(lines, m.field(tAddType, one(r.CustomTypeName)))
	case r.Subtype != "":
		lines = append(lines, m.field(tAddType, task.SubtypeLabel(l, r.Subtype)))
	case why != "" && !unread("@＠#＃"):
		lines = append(lines, m.field(tAddType, why))
	}
	return append(lines, m.said(hint, w)...)
}

// addPlace says where what is typed goes.
func (m *Model) addPlace() string {
	p, sc := &m.prompt, m.currentScope()
	switch {
	case m.writeTo().under:
		return tAddUnder.F(m.lang, truncateRunes(one(p.parentName), 40))
	case p.local && p.localTo == localDefault:
		return m.st.localText.Render(markLocal+" ") + m.deskDefaultName()
	}
	s := one(sc.name)
	if sc.kind == scopeProject {
		if name := m.placeSectionName(sc); name != "" {
			s += " › " + one(name)
		}
	}
	return s
}

// placeSectionName is the name of the section a new task goes to ("": none): the first of
// the project when none was chosen.
func (m *Model) placeSectionName(sc scope) string {
	g := m.placeSection(sc)
	for _, s := range sc.sections {
		if s.GID == g || g == "" {
			return s.Name
		}
	}
	return m.prompt.sectionName
}

// dayWords is a day with its name when it is near: "明日 12/23 (水)".
func (m *Model) dayWords(day string) string {
	d, err := time.Parse(time.DateOnly, day)
	if err != nil {
		return day
	}
	now := m.deps.Now()
	today := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.UTC)
	s := d.Format("1/2") + " (" + i18n.Weekday(m.lang, d.Weekday()) + ")"
	if d.Year() != today.Year() {
		s = d.Format("2006/1/2") + " (" + i18n.Weekday(m.lang, d.Weekday()) + ")"
	}
	switch d.Sub(today) {
	case 0:
		return tToday.In(m.lang) + " " + s
	case 24 * time.Hour:
		return tTomorrow.In(m.lang) + " " + s
	case -24 * time.Hour:
		return tYesterday.In(m.lang) + " " + s
	}
	return s
}

func (m *Model) commentLines(w, room int, edge color.Color) []string {
	p, l := &m.prompt, m.lang
	var github []string
	under := 3 // (the tabs, who sees it, what is said)
	if m.githubCommenting() {
		github = m.githubCommentFoot(w)
		under = len(github)
	}
	framed := room >= commentMinRows+2+under
	in, rows := w, room-under
	if framed {
		in, rows = in-4, rows-2
	}
	p.area.MinHeight = clamp(rows, 1, commentMinRows)
	p.area.MaxHeight = clamp(rows, p.area.MinHeight, commentMaxRows)
	p.area.SetWidth(max(5, in))
	st := p.area.Styles()
	st.Cursor.Color = m.st.bar
	p.area.SetStyles(st)
	lines := strings.Split(p.area.View(), "\n")
	if framed {
		lines = strings.Split(m.box("", "", lines, w, 0, edge), "\n")
	}
	if cs := m.candidates(); len(cs) > 0 {
		// over the lines below, which come back once a name is put
		for i, u := range cs {
			lines = append(lines, m.windowRowLine(windowRow{label: "@" + one(u.Name)}, 0, w, i == clamp(p.cand, 0, len(cs)-1)))
		}
		return lines
	}
	if github != nil {
		return append(lines, github...)
	}
	notify, hint := "", tCommentHint
	switch {
	case m.localWrite():
		notify, hint = m.st.localText.Render(tCommentLocal.In(l)), tCommentHintLoc
	case p.followers > 0:
		notify = m.st.today.Render(tCommentNotify.N(l, p.followers, p.followers))
	case p.followers == 0:
		notify = m.st.dim.Render(tCommentNotify0.In(l))
	default:
		notify = m.st.today.Render(tCommentNotifyQ.In(l))
	}
	return append(append(lines, m.writeTabLine(), notify), m.said(hint.In(l), w)...)
}

// writeFooter are the hints of a write window.
func (m *Model) writeFooter() [][2]string {
	l, p := m.lang, &m.prompt
	if len(m.candidates()) > 0 {
		return [][2]string{{"↑ ↓", tFootMove.In(l)}, {"enter", tFootPutName.In(l)}, {"esc", tFootClose.In(l)}}
	}
	enter, tab, esc := tFootAddOn, tFootWhere, tFootClose
	if m.githubCommenting() { // (design-327.md 2 章)
		return [][2]string{{"enter", tFootSend.In(l)}, {"shift+enter", tFootNewline.In(l)}, {"esc", tFootQuitWrite.In(l)}}
	}
	if m.commenting() {
		enter, tab, esc = tFootSend, tFootSendTo, tFootQuitWrite
		if m.localWrite() {
			enter = tFootKeep
		}
	}
	out := [][2]string{{"enter", enter.In(l)}}
	if len(p.tabs) > 1 {
		out = append(out, [2]string{"tab", tab.In(l)})
	}
	return append(out, [2]string{"ctrl+e", tFootEditor.In(l)}, [2]string{"esc", esc.In(l)})
}

// --- where a new task goes ---

// addPlan is how what is typed in the add window is made: where it goes, the due date when
// none is typed, what is said before its name, and whether the selection stays.
type addPlan struct {
	in          app.CreateHereInput
	due, done   string
	keep        bool
	deskDefault bool // in the local default project (作業メモ)
}

// planSubtask is the plan of a subtask of parent.
func (m *Model) planSubtask(parent string) addPlan {
	p := addPlan{in: app.CreateHereInput{Parent: parent}, done: tSubtaskAdded.In(m.lang), keep: m.inDetail()} // (in the detail view, stay on the parent)
	if m.prompt.canLocal && m.prompt.local {                                                                  // tab: a local-only subtask of the Asana task
		p.in.Local, p.done, p.keep = true, m.deskAddedHere(), true
	}
	return p
}

// planCreate is the plan of a task in the current context: the selected project (and the
// section of the task selected when the window opened), or — in My Tasks — the default
// workspace, assigned to me. It is false when a task cannot go where the window was opened
// any more (it is not made anywhere else instead).
func (m *Model) planCreate() (addPlan, bool) {
	sc := m.currentScope()
	if m.prompt.scoped && keyOf(sc) != m.prompt.openScope {
		// The screen changed while typing (a local project removed by another process, say):
		// nothing is made, not even in Asana; what was typed is kept (Issue #269).
		return addPlan{}, false
	}
	if m.prompt.mustLocal && !m.prompt.canLocal && (sc.kind != scopeProject || !sc.local) {
		// typed as local, and no local place here: not made in Asana either (Issue #269)
		return addPlan{}, false
	}
	p := addPlan{}
	section := m.placeSection(sc)
	p.due = m.prompt.due
	if sc.kind == scopeProject {
		p.in.Project, p.in.Section = sc.project, section
	}
	if m.prompt.canLocal && m.prompt.local && m.prompt.localTo == localDefault { // in 作業メモ
		return addPlan{in: app.CreateHereInput{Local: true}, due: p.due, keep: true, deskDefault: true}, true
	}
	if m.prompt.canLocal && m.prompt.local { // on the desk, in this Asana project
		p.in.Local, p.done = true, m.deskAddedHere()
		if !placeable(p.in.Section) { // a section made offline is not a place yet: the first one
			p.in.Section = ""
		}
		switch {
		case m.calendarActive(): // (the calendar shows Asana's only)
			p.done, p.keep = markLocal+" "+tDeskAddedHidden.In(m.lang), true
		case m.shownWhere() == whereAsana: // (not shown: say so, the selection stays, Issue #274)
			p.done, p.keep = markLocal+" "+tDeskAddedWhereHidden.In(m.lang), true
		case m.search.query != "": // (shown if it matches the search: the selection stays)
			p.keep = true
		}
		return p, true
	}
	// Not shown by the where (a search's, too): say so, the selection stays (Issue #274).
	// In a local project the task is a local-only one; in a GitHub Project, not Asana's.
	p.done = tWriteCreated.In(m.lang)
	switch where := m.shownWhere(); {
	case app.LocalOnly(p.in.Project) || app.LocalOnly(p.in.Section):
		if where == whereAsana {
			p.done, p.keep = markLocal+" "+tDeskAddedWhereHidden.In(m.lang), true
		}
	case where == whereLocal && sc.gh == nil && !app.OnGitHub(p.in.Project):
		p.done, p.keep = tWriteCreatedWhereHidden.In(m.lang), true
	}
	return p, true
}

// nameDeskDefault adds to what d says the name of the local default project the task was
// made in (made when there was none), read again after it.
func (m *Model) nameDeskDefault(d writeDoneMsg) writeDoneMsg {
	name, err := m.deps.App.Query().DeskDefaultProjectName(m.ctx, m.lang)
	if err != nil || name == "" {
		name = desk.DefaultProjectName(m.lang)
	}
	d.status = markLocal + " " + tDeskAddedDefault.F(m.lang, safeDeskName(name)) + d.status
	return d
}
