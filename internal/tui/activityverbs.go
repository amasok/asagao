package tui

import (
	"errors"
	"slices"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/amasok/asagao/internal/app"
	"github.com/amasok/asagao/internal/domain/desk"
	"github.com/amasok/asagao/internal/domain/oneline"
	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/readmodel"
	"github.com/amasok/asagao/internal/ui/format"
)

// ⌂ ローカルの動き (board 9-1, openspec tui-verbs design-5.md 5 章): items of two
// lines by day, what changed beside them, and x that marks them seen (opening it does not).

// who made the changes shown
const (
	actsAll = iota
	actsAI
	actsMe
)

// activityState is what the screen has besides the rows of the list.
type activityState struct {
	rows    []row // as read, without headings, before who and onlyNew (nil: none)
	who     int
	onlyNew bool

	side activitySide
	read int64 // the change side was asked for (0: ask again)
	asks int   // counts the times it was asked: an older answer is dropped
}

// activitySide is what is known now of what a change was about.
type activitySide struct {
	id    int64
	task  *readmodel.TaskDetail // nil: not a task, or it is gone (or not in the cache)
	moved string                // the task it was sent as
	gone  bool
	// comment is the text of the one it was about, now ("": none, or it is gone)
	comment  string
	comments int // of the task's local conversation
	// changed is what it changed, with what that was before (activityundo.go)
	changed readmodel.DeskChanged
}

type activitySideMsg struct {
	side activitySide
	ask  int
}

// activityListed reports whether the list is ⌂ ローカルの動き.
func (m *Model) activityListed() bool {
	return m.currentScope().kind == scopeDeskActivity && m.search.query == "" && m.list.saved == nil
}

// --- the rows ---

// activityRows are the changes read, those shown now by day (rows as they are when the list
// is another).
func (m *Model) activityRows(rows []row) []row {
	if !m.activityListed() {
		return rows
	}
	if m.list.scope != m.scopeKey() { // (just opened: nothing is remembered)
		m.acts = activityState{asks: m.acts.asks}
	}
	m.acts.rows, m.acts.read = nil, 0
	for _, r := range rows {
		if r.act != nil {
			m.acts.rows = append(m.acts.rows, r)
		}
	}
	if len(m.acts.rows) == 0 {
		return rows
	}
	return m.activityShown()
}

// activityShown are the changes who and onlyNew leave, under their days.
func (m *Model) activityShown() []row {
	var out []row
	at, now := -1, m.deps.Now()
	for _, r := range m.acts.rows {
		ai := desk.IsAI(r.act.By)
		switch {
		case m.acts.who == actsAI && !ai, m.acts.who == actsMe && (ai || r.act.By == desk.BySystem), m.acts.onlyNew && !m.activityNew(r.act):
			continue
		}
		day := modifiedDay(m.lang, r.act.At, now)
		if at < 0 || out[at].header != day {
			at = len(out)
			out = append(out, row{header: day, key: "activity:" + day})
		}
		out[at].count++
		r.actLines = true
		out = append(out, r)
	}
	if out == nil {
		return []row{{header: tActsNarrowed.In(m.lang), note: true}}
	}
	return out
}

// activityNew reports whether a is an agent's and not seen: what the sidebar counts.
func (m *Model) activityNew(a *readmodel.DeskActivity) bool {
	return a.ID > m.desk.seen && desk.IsAI(a.By)
}

// activityName is what a change is about, after its box when it is a task.
func (m *Model) activityName(a *readmodel.DeskActivity, selected bool) string {
	name, mark := one(a.Name), markOpen
	if name == "" {
		name = "?"
	}
	if a.TargetGID == a.ProjectGID && a.TargetGID != "" { // (a project's own)
		mark = markLocal
	}
	return m.st.dim.Render(mark) + " " + m.waitingName(name, selected)
}

// activityDid is what a did.
func (m *Model) activityDid(a *readmodel.DeskActivity) string {
	if t, ok := actsDid[desk.Action(a.Action)]; ok {
		return t.In(m.lang)
	}
	verb, note := deskActivityVerb(m.lang, *a)
	return one(strings.TrimSpace(verb + " " + note))
}

func activityClock(a *readmodel.DeskActivity, now time.Time) string {
	t, err := time.Parse(time.RFC3339Nano, a.At)
	if err != nil {
		return "?"
	}
	return t.In(now.Location()).Format("15:04")
}

// activityLines draws r w wide: what it is about, and whether it is new; who did what and
// when, faint. On one line, both side by side.
func (m *Model) activityLines(r row, w int, oneLine, selected bool) []string {
	l, a, sep := m.lang, r.act, tSideSep.In(m.lang)
	chip := ""
	if m.activityNew(a) {
		chip = m.chip(tActsNew.In(l), chipAsked)
	}
	who, at, did := one(format.DeskActor(l, a.By)), activityClock(a, m.deps.Now()), m.activityDid(a)
	if oneLine {
		did = who + sep + at + sep + did
		name, chipW := m.activityName(a, selected), 1+ansi.StringWidth(m.chip(tActsNew.In(l), chipAsked))
		room := max(1, w/2, w-ansi.StringWidth(name)-chipW-1) // (what the name leaves)
		right := m.st.dim.Render(ansi.Truncate(did, room, "…"))
		if chip != "" {
			right += " " + chip
		} else { // (the times stay lined up)
			right += strings.Repeat(" ", chipW)
		}
		return []string{waitingFirst(name, right, w)}
	}
	return []string{waitingFirst(m.activityName(a, selected), chip, w),
		m.st.dim.Render(ansi.Truncate("  "+who+sep+at+sep+did, w, "…"))}
}

// --- its keys ---

// activityKey runs the key of the screen (ok false: not one).
func (m *Model) activityKey(key string) (tea.Cmd, bool) {
	if !m.activityListed() || m.keyContext() != ctxList {
		return nil, false
	}
	cmd := m.commandFor(screenActivity, key)
	if cmd == key { // (f is the action narrow)
		return nil, false
	}
	a := m.selectedDeskActivity()
	if a == nil {
		m.status = tActsPickOne.In(m.lang)
		return nil, true
	}
	act := *a
	if cmd != cmdOut && m.rowLost() { // (the key was for the one that has just gone)
		return nil, true
	}
	switch cmd {
	case cmdWaive:
		return m.markActivitySeen(act.ID), true
	case cmdEdit:
		if !deskRestorable(act.Action) {
			return m.undoChange(act), true
		}
		return m.restoreDeskDeleted(act), true
	case cmdComment:
		return m.replyToActivity(act), true
	case cmdOut:
		side := m.activitySideOf(act)
		if side.task == nil {
			m.status = tActsNoTask.In(m.lang)
			return nil, true
		}
		return m.openWaitingAct(windowOut, side.task.TaskSummary), true
	}
	return nil, false
}

// markActivitySeen is x: the change id and the older ones are seen.
func (m *Model) markActivitySeen(id int64) tea.Cmd {
	if id <= m.desk.seen {
		m.status = tActsSeenBefore.In(m.lang)
		return nil
	}
	m.desk.seen = id
	m.status = tActsSeen.In(m.lang)
	return tea.Batch(m.saveLayout(), m.setRows(m.activityShown()))
}

// replyable reports whether c writes on what act is about.
func (s activitySide) replyable(act readmodel.DeskActivity) bool {
	if s.gone || s.moved != "" || act.TargetGID == "" {
		return false
	}
	switch desk.Action(act.Action) {
	case desk.ActionAddComment, desk.ActionEditComment:
		return true
	}
	return s.comments > 0
}

func (m *Model) replyToActivity(act readmodel.DeskActivity) tea.Cmd {
	s := m.activitySideOf(act)
	switch {
	case !s.replyable(act):
		m.status = tActsNoTalk.In(m.lang)
		return nil
	case desk.IsAnchor(act.TargetGID):
		return m.openAnchorComment(act.TargetGID, desk.OneLine(act.Name))
	case s.task == nil:
		m.status = tActsNoTalk.In(m.lang)
		return nil
	}
	return m.openComment(s.task.TaskSummary)
}

// openActivity is enter: the task (the ⌂ tab of Asana's, when what changed hangs there), or
// the project.
func (m *Model) openActivity(act readmodel.DeskActivity) tea.Cmd {
	s := m.activitySideOf(act)
	switch action := desk.Action(act.Action); {
	case s.moved != "":
		return m.openActivityTask(s.moved, false)
	case desk.IsAnchor(act.TargetGID) && (act.CommentGID != "" || s.comments > 0 || action == desk.ActionDeleteAnchored || action == desk.ActionDeleteComment):
		return m.openAnchor(act.TargetGID, desk.OneLine(act.Name))
	case s.task != nil:
		return m.openActivityTask(s.task.GID, act.CommentGID != "")
	case deskRestorable(act.Action):
		m.status = tDeskGoneNamed.F(m.lang, one(act.Name))
		return nil
	}
	return m.goToDeskTarget(deskTargetMsg{act: act, kind: activityKind(act, s)})
}

// activityKind is the kind of a change that is not of a task there is.
func activityKind(act readmodel.DeskActivity, s activitySide) string {
	if act.TargetGID == act.ProjectGID && !s.gone {
		return app.DeskKindProject
	}
	return ""
}

// openActivityTask opens task g over the whole screen; esc comes back to the changes.
func (m *Model) openActivityTask(g string, talk bool) tea.Cmd {
	m.detail.tab = tabFields
	if talk {
		m.detail.tab = tabTalk
	}
	cmd := m.openTaskDetail(g)
	m.detail.pinned = true // (whatever is read again behind it)
	return cmd
}

// --- what changed ---

// activitySideOf is what is known of what act was about: what is beside the list, or read
// now when the cursor has just come.
func (m *Model) activitySideOf(act readmodel.DeskActivity) activitySide {
	if m.acts.side.id != act.ID || m.acts.read != act.ID {
		m.acts.side, m.acts.read = m.readActivitySide(act), act.ID
		m.acts.asks++
	}
	return m.acts.side
}

func (m *Model) readActivitySide(act readmodel.DeskActivity) activitySide {
	q, s := m.deps.App.Query(), activitySide{id: act.ID, changed: m.changedOf(act)}
	switch {
	case act.TargetGID == "":
		return s
	case act.TargetGID == act.ProjectGID:
		_, err := q.DeskKind(m.ctx, act.TargetGID)
		s.gone = errors.Is(err, readmodel.ErrNotFound)
		return s
	}
	r, err := q.ReadTask(m.ctx, act.TargetGID)
	if err == nil {
		s.task, s.moved = r.Task, r.MovedTo
	}
	if desk.IsAnchor(act.TargetGID) { // (it may not be in the cache: its conversation is here)
		if hung, err := q.Anchored(m.ctx, act.TargetGID, 0); err == nil {
			s.comments = hung.CommentsTotal
			for _, c := range hung.Comments {
				if c.GID == act.CommentGID {
					s.comment = c.TextMD
				}
			}
		}
		return s
	}
	s.gone = err != nil
	if s.task != nil && s.moved == "" {
		for _, c := range s.task.Stories {
			if c.Type == "comment" {
				s.comments++
				if c.GID == act.CommentGID {
					s.comment = c.Text
				}
			}
		}
	}
	return s
}

// followActivity reads what the change under the cursor was about, once it is there.
func (m *Model) followActivity() tea.Cmd {
	if !m.activityListed() {
		return nil
	}
	a := m.selectedDeskActivity()
	if a == nil || m.acts.read == a.ID {
		return nil
	}
	act := *a
	m.acts.read = act.ID
	m.acts.asks++
	ask := m.acts.asks
	return func() tea.Msg { return activitySideMsg{side: m.readActivitySide(act), ask: ask} }
}

func (m *Model) onActivitySide(msg activitySideMsg) {
	if msg.side.id == m.acts.read && msg.ask == m.acts.asks {
		m.acts.side = msg.side
	}
}

// activityBeside reports whether what is beside the list is what changed.
func (m *Model) activityBeside() bool {
	return m.activityListed() && !m.zoom && m.focus != paneDetail && m.selectedDeskActivity() != nil
}

// activityText is how many lines of a comment or a description are beside the list.
const activityText = 12

// activityPane draws what the change under the cursor did, beside the list.
func (m *Model) activityPane(w, h int) string {
	l, inner, a := m.lang, max(1, w-4), m.selectedDeskActivity()
	lines := m.wrapped(m.st.text().Bold(true), one(a.Name), inner)
	lines = append(lines, m.st.dim.Render(ansi.Truncate(one(format.DeskActor(l, a.By))+tSideSep.In(l)+activityClock(a, m.deps.Now()), inner, "…")), "")
	undo := tActsUndoHere
	if s := m.acts.side; s.id == a.ID {
		lines = append(lines, m.activityChange(a, s, inner)...)
		if s.canUndo() {
			undo = tActsUndoThis
		}
	}
	foot := m.wrapped(m.st.dim, undo.F(l, m.screenKeyOf(screenActivity, cmdEdit)), inner)
	room := max(1, h-3)
	if room-len(foot)-1 < 3 || deskRestorable(a.Action) { // (said above already)
		foot = nil
	} else {
		foot = append([]string{""}, foot...)
	}
	lines, _ = m.scrolled(lines, 0, -1, room-len(foot))
	for len(foot) > 0 && len(lines) < room-len(foot) { // (at the bottom)
		lines = append(lines, "")
	}
	return m.titledPane(tActsSide.In(l), "", "", append(lines, foot...), w, h, false)
}

// activityChange are the lines of what a did, from what is there now (s).
func (m *Model) activityChange(a *readmodel.DeskActivity, s activitySide, w int) []string {
	l := m.lang
	added := lipgloss.NewStyle().Foreground(m.st.ok).Render("+ ")
	gone := []string{m.st.dim.Render(tActsGone.In(l))}
	switch action := desk.Action(a.Action); action {
	case desk.ActionAddComment, desk.ActionEditComment:
		if s.comment == "" {
			return gone
		}
		if len(s.changed.Fields) > 0 {
			return m.changedLines(s.changed, w)
		}
		var out []string
		if action == desk.ActionAddComment {
			out = activityTextLines(s.comment, w-2)
			for i := range out {
				lead := "  "
				if i == 0 {
					lead = added
				}
				out[i] = lead + out[i]
			}
		} else { // (only what it says now is kept)
			out = append(m.wrapped(m.st.dim, tActsNoBefore.In(l), w), activityTextLines(s.comment, w)...)
			if othersComment(*a) {
				out = append(append(out, ""), m.wrapped(m.st.dim, tActsAuthorOnly.In(l), w)...)
			}
		}
		if m.activityAwaiting(a) {
			out = append(out, "", m.chip(tChipReply.In(l), chipAsked))
		}
		return out
	}
	switch {
	case deskRestorable(a.Action):
		return m.wrapped(m.st.text(), tActsDeleted.F(l, m.screenKeyOf(screenActivity, cmdEdit)), w)
	case s.gone:
		return gone
	case s.task == nil || s.moved != "":
		return m.wrapped(m.st.text(), m.activityDid(a), w)
	case desk.Action(a.Action) == desk.ActionCreateTask:
		return append([]string{added + m.activityDid(a), ""}, m.activityValues(s.task, w)...)
	case len(s.changed.Fields) > 0:
		return m.changedLines(s.changed, w)
	}
	out := append([]string{m.activityDid(a), ""}, m.wrapped(m.st.dim, tActsNoBefore.In(l), w)...)
	return append(out, m.activityValues(s.task, w)...)
}

// activityTextLines is body w wide, its first activityText lines.
func activityTextLines(body string, w int) []string { return firstLines(body, w, activityText) }

// firstLines is body w wide, its first n lines ("…" after them when there are more).
func firstLines(body string, w, n int) []string {
	var out []string
	for _, line := range strings.Split(strings.TrimSpace(body), "\n") {
		for _, x := range wrapLines(oneline.String(line), max(1, w)) {
			if len(out) == n {
				return append(out, "…")
			}
			out = append(out, x)
		}
	}
	return out
}

// activityAwaiting reports whether a wrote the comment that awaits the user's reply.
func (m *Model) activityAwaiting(a *readmodel.DeskActivity) bool {
	return slices.ContainsFunc(m.desk.awaiting, func(r readmodel.AwaitingReply) bool {
		return r.TaskGID == a.TargetGID && r.Comment == a.CommentGID
	})
}

// activityValues are the fields of t as they are now.
func (m *Model) activityValues(t *readmodel.TaskDetail, w int) []string {
	l := m.lang
	state, due := tActsOpen.In(l), tPropNone.In(l)
	if t.Completed {
		state = tActsDone.In(l)
	}
	if t.DueOn != "" {
		due = one(m.dayNamed(t.DueOn, ""))
	}
	rows := [][2]string{{tActsState.In(l), state}, {tPropDue.In(l), due}}
	label := 0
	for _, r := range rows {
		label = max(label, ansi.StringWidth(r[0])+4)
	}
	var out []string
	for _, r := range rows {
		out = append(out, ansi.Truncate(m.st.dim.Render(padRight(r[0], label))+r[1], w, "…"))
	}
	if strings.TrimSpace(t.Notes) != "" {
		out = append(append(out, "", m.st.dim.Render(tActsNotes.In(l))), activityTextLines(t.Notes, w)...)
	}
	return out
}

// --- the header, the hints and f ---

// activityWords are what narrows the changes ("": nothing).
func (m *Model) activityWords() string {
	var out []string
	if who := []i18n.Text{tActsAll, tActsAI, tActsMe}[m.acts.who]; m.acts.who != actsAll {
		out = append(out, who.In(m.lang))
	}
	if m.acts.onlyNew {
		out = append(out, tActsOnlyNew.In(m.lang))
	}
	return strings.Join(out, tSideSep.In(m.lang))
}

// activityHints are the keys of the list (board 9-1): those that do something on the
// change under the cursor.
func (m *Model) activityHints() [][2]string {
	l := m.lang
	key := func(cmd string, label i18n.Text) [2]string {
		return [2]string{m.screenKeyOf(screenActivity, cmd), label.In(l)}
	}
	var out [][2]string
	if a := m.selectedDeskActivity(); a != nil {
		out = append(out, [2]string{"enter", tFootOpenIt.In(l)})
		if m.acts.side.id == a.ID && m.acts.side.replyable(*a) {
			out = append(out, key(cmdComment, tFootAnswer))
		}
		if deskRestorable(a.Action) {
			out = append(out, key(cmdEdit, tFootUndelete))
		} else if m.acts.side.id == a.ID && m.acts.side.canUndo() {
			out = append(out, key(cmdEdit, tFootUndo))
		}
		out = append(out, key(cmdWaive, tFootSeen))
	}
	return append(out, [2]string{m.actionKey("narrow"), tFootNarrow.In(l)})
}

// screenKeyOf is the first key of command on screen s.
func (m *Model) screenKeyOf(s screenID, command string) string {
	for _, k := range screenKeys[s] {
		if k.command == command {
			return m.screenKeysOf(k)[0]
		}
	}
	return ""
}

// openActivityFilter is f here: who, and only the new ones.
func (m *Model) openActivityFilter() tea.Cmd {
	return m.showAct(&actWindow{kind: windowActivity})
}

func (m *Model) activityFilterRows() []windowRow {
	l := m.lang
	rows := []windowRow{{label: m.st.paneTitle.Render(tActsWho.In(l)), still: true, wide: true}}
	pick := func(set func()) func(m *Model) tea.Cmd {
		return func(m *Model) tea.Cmd {
			set()
			if len(m.acts.rows) == 0 {
				return nil
			}
			return m.setRows(m.activityShown())
		}
	}
	for i, c := range []struct {
		key  string
		name i18n.Text
	}{{"a", tActsAll}, {"i", tActsAI}, {"m", tActsMe}} {
		value := ""
		if m.acts.who == i {
			value = tActsNow.In(l)
		}
		rows = append(rows, windowRow{key: c.key, label: c.name.In(l), value: value, act: pick(func() { m.acts.who = i })})
	}
	value := tApvNo.In(l)
	if m.acts.onlyNew {
		value = tShowYes.In(l)
	}
	return append(rows, windowRow{rule: true},
		windowRow{key: "n", label: tActsOnlyNew.In(l), value: value, open: true, act: pick(func() { m.acts.onlyNew = !m.acts.onlyNew })})
}
