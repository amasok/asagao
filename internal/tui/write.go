package tui

import (
	"slices"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/amasok/asagao/internal/app"
	"github.com/amasok/asagao/internal/domain/desk"
	localgid "github.com/amasok/asagao/internal/domain/gid"
	"github.com/amasok/asagao/internal/domain/oneline"
	"github.com/amasok/asagao/internal/domain/outbox"
	"github.com/amasok/asagao/internal/readmodel"
	"github.com/amasok/asagao/internal/richtext"
	"github.com/amasok/asagao/internal/ui/format"
)

// Writes (complete / create / comment) are applied to the local store immediately and
// queued in the outbox; a sync is then requested to send them. Offline, they simply wait.

// localTarget is where a local-only task made with `a` / `S` and tab goes (Issue #269).
type localTarget int

const (
	localNone    localTarget = iota // no switch
	localHere                       // in the Asana project open
	localDefault                    // in the local default project (作業メモ)
	localUnder                      // under the Asana task (S)
)

// scopeKey is what identifies a screen for writeState.openScope.
type scopeKey struct {
	kind    scopeKind
	project string
	local   bool
}

func keyOf(sc scope) scopeKey {
	k := sc.kind
	if k == scopeRecent { // (the inbox's slot: one or the other, as the inbox can be read)
		k = scopeInbox
	}
	return scopeKey{kind: k, project: sc.project, local: sc.local}
}

// offerLocal lets tab switch the open task prompt to the desk, to t; it starts on Asana.
func (m *Model) offerLocal(t localTarget) {
	m.prompt.canLocal, m.prompt.local, m.prompt.localTo = true, false, t
}

// localPlace is where a local-only task made with `a` and tab goes from the screen open
// (Issue #269): the Asana project open (its list, board or calendar, searching or not), or
// the local default project from My Tasks, the inbox and the recent changes.
func (m *Model) localPlace() localTarget {
	if !m.desk.on {
		return localNone
	}
	sc := m.currentScope()
	switch {
	case sc.kind == scopeProject && sc.local:
		return localNone // (only local there: setAddTabs)
	case sc.kind == scopeProject && sc.gh == nil:
		// (one made offline, local:…, is not in Asana yet: nothing is placed in it until it is)
		if placeable(sc.project) {
			return localHere
		}
		return localNone
	case sc.kind == scopeMyTasks || sc.kind == scopeInbox || sc.kind == scopeRecent:
		return localDefault
	}
	return localNone
}

// openCreate opens the window that adds a task (a) for the screen open.
func (m *Model) openCreate() {
	m.openAdd(promptCreate)
	m.prompt.openScope, m.prompt.scoped = keyOf(m.currentScope()), true
	if t := m.localPlace(); t != localNone {
		m.offerLocal(t)
	}
	m.setAddTabs(false)
}

// deskDefaultName is the local default project's name as last read, made one short line
// (local data is written by agents too).
func (m *Model) deskDefaultName() string {
	name := m.desk.defaultName
	if name == "" {
		name = desk.DefaultProjectName(m.lang)
	}
	return safeDeskName(name)
}

func safeDeskName(name string) string { return truncateRunes(oneline.String(name), 30) }

// placeable reports whether a local-only task can be placed in, or under, Asana's g: one
// in Asana (not local-only, not GitHub's, not made offline and unsent).
func placeable(g string) bool { return localgid.IsServer(g) }

type outboxCounts struct{ pending, conflict, failed int }

type (
	outboxLoadedMsg struct {
		counts   outboxCounts
		ops      []outbox.Op
		unsent   []outbox.Op         // (unsentSend.all)
		who      map[int64]string    // (outboxScreen.who)
		discards []readmodel.Discard // dropped changes to announce (now marked as notified)
		recent   []readmodel.Discard // recently dropped changes, to show in full
		// discardErr: the dropped changes could not be read; the outbox itself still opens.
		discardErr error
		err        error
	}
	writeDoneMsg struct {
		status  string
		gid     string // task to select afterwards
		refresh string // task to fetch again from Asana (after dropping a local change)
		err     error
		unmark  []string // the marked tasks that are done with (askwindow.go)
		failed  bool     // status says that nothing was saved (applyDeskEdit)
		left    bool     // status names a file in which what was written was left (sayLeft)
		// typed is the line of the add window that could not be made, typedIn the window it
		// was typed in (writeState.id) and typedLocal whether it was for this computer only
		typed      string
		typedIn    int
		typedLocal bool
		wrote      wroteLocal // what was put on an Asana task on this computer
	}
)

func (m *Model) loadOutbox() tea.Cmd {
	return tea.Batch(m.loadOutboxOnly(), m.loadApprovals(), m.loadPlan())
}

func (m *Model) loadOutboxOnly() tea.Cmd {
	st := m.deps.App
	return func() tea.Msg {
		var c outboxCounts
		var err error
		c.pending, c.conflict, c.failed, err = st.Query().OutboxCounts(m.ctx)
		if err != nil {
			return outboxLoadedMsg{err: err}
		}
		ops, err := st.Query().ListOps(m.ctx)
		if err != nil {
			return outboxLoadedMsg{err: err}
		}
		unsent, err := st.Outbox().Unsent(m.ctx)
		if err != nil {
			return outboxLoadedMsg{err: err}
		}
		// Changes dropped because their task was deleted in Asana are announced once
		// (here or by the CLI); if marking fails they are announced again next time.
		// Changes deleted by a reset are not announced: the user confirmed them and was
		// shown the backup (they are still listed in the overlay).
		// The dropped changes are extra information: if they cannot be read (e.g. one bad
		// row), the outbox still opens so conflicts and failures can be resolved.
		taken, discardErr := st.Outbox().TakeDiscards(m.ctx)
		discards := taken.Announce
		if taken.MarkErr != nil {
			discards = nil
		}
		recent, err := st.Query().RecentDiscards(m.ctx, recentDiscards)
		if err != nil {
			discardErr = err
		}
		return outboxLoadedMsg{counts: c, ops: ops, unsent: unsent, who: m.conflictWho(m.ctx, st, ops), discards: discards, recent: recent, discardErr: discardErr}
	}
}

// requestSync sends queued writes as soon as possible.
func (m *Model) requestSync() tea.Cmd {
	if m.syncState.running {
		m.syncState.again = true
		return nil
	}
	return m.startSync()
}

// tasks returns the task use cases on the cache, with the clock stopped at now: the time
// the key was pressed, which the TUI's writes use. The use cases only write locally and
// queue in the outbox; sending is afterWrite's sync, as for every other write.
func (m *Model) tasks(now time.Time) *app.Tasks {
	return m.deps.App.Tasks(func() time.Time { return now }, nil)
}

// comments is the comment use case, with a clock that reads now (see tasks).
func (m *Model) comments(now time.Time) *app.Comments {
	return m.deps.App.Comments(func() time.Time { return now })
}

// statusUpdates is the status update use cases, with a clock that reads now (see tasks).
func (m *Model) statusUpdates(now time.Time) *app.Status {
	return m.deps.App.Status(func() time.Time { return now })
}

// relations is the use cases on a task's relations, with a clock that reads now (see tasks).
func (m *Model) relations(now time.Time) *app.Relations {
	return m.deps.App.Relations(func() time.Time { return now })
}

// sections is the use cases on sections, with a clock that reads now (see tasks).
func (m *Model) sections(now time.Time) *app.Sections {
	return m.deps.App.Sections(func() time.Time { return now })
}

// copies is the duplicate and attach use cases, with a clock that reads now (see tasks).
func (m *Model) copies(now time.Time) *app.Copies {
	return m.deps.App.Copies(m.deps.CacheDir, func() time.Time { return now })
}

// notifications is the inbox use cases, with a clock that reads now (see tasks).
func (m *Model) notifications(now time.Time) *app.Notifications {
	return m.deps.App.Notifications(func() time.Time { return now })
}

// afterWrite reloads everything a write can change and asks for a sync.
func (m *Model) afterWrite() tea.Cmd {
	return tea.Batch(m.reloadShown(), m.requestSync())
}

// reloadShown reloads everything a write can change (afterWrite without the sync).
func (m *Model) reloadShown() tea.Cmd {
	cmds := []tea.Cmd{m.loadScopes(), m.loadTasks(), m.loadOutbox()}
	if gid := m.detailGID(); gid != "" {
		cmds = append(cmds, m.loadDetail(gid))
	}
	if m.localShown() {
		cmds = append(cmds, m.loadAnchor(m.anchorView.gid))
	}
	if m.showing(overlayWaiting) {
		cmds = append(cmds, m.loadWaiting())
	}
	return tea.Batch(cmds...)
}

func (m *Model) updateWrite(msg tea.Msg) (tea.Model, tea.Cmd, bool) {
	if cmd, ok := m.updateEditFields(msg); ok {
		return m, cmd, true
	}
	if cmd, ok := m.updateBulk(msg); ok {
		return m, cmd, true
	}
	if cmd, ok := m.updateVerbWindows(msg); ok {
		return m, cmd, true
	}
	if cmd, ok := m.updateGrouping(msg); ok {
		return m, cmd, true
	}
	if cmd, ok := m.updateCardFields(msg); ok {
		return m, cmd, true
	}
	if cmd, ok := m.updateFields(msg); ok {
		return m, cmd, true
	}
	if cmd, ok := m.updateNarrow(msg); ok {
		return m, cmd, true
	}
	if cmd, ok := m.updateDeps(msg); ok {
		return m, cmd, true
	}
	if cmd, ok := m.updateTaskOps(msg); ok {
		return m, cmd, true
	}
	if cmd, ok := m.updateSectionTags(msg); ok {
		return m, cmd, true
	}
	if cmd, ok := m.updateProjectFields(msg); ok {
		return m, cmd, true
	}
	if cmd, ok := m.updateTimeTracking(msg); ok {
		return m, cmd, true
	}
	if cmd, ok := m.updateDeskSend(msg); ok {
		return m, cmd, true
	}
	if cmd, ok := m.updateGitHubWrite(msg); ok {
		return m, cmd, true
	}
	if cmd, ok := m.updateUnsent(msg); ok {
		return m, cmd, true
	}
	switch msg := msg.(type) {
	case outboxLoadedMsg:
		if msg.err == nil {
			m.outbox = msg.counts
			m.outboxView.send.all, m.outboxView.send.plan = msg.unsent, nil
			m.setUnsent(msg.ops, msg.who)
			m.outboxView.discards = msg.recent
			if len(msg.discards) > 0 {
				m.status = m.discardStatus(msg.discards)
			}
			if msg.discardErr != nil {
				m.status = tWriteDiscardsError.F(m.lang, errText(m.lang, msg.discardErr))
			}
			m.chooseTab(chooseOutbox)
		}
		return m, nil, true
	case waitingLoadedMsg:
		m.onWaitingLoaded(msg)
		return m, nil, true
	case replyWaivedMsg:
		return m, m.onReplyWaived(msg), true
	case taskTagsMsg:
		if msg.err != nil {
			m.status = tWriteTagsError.F(m.lang, errText(m.lang, msg.err))
		} else {
			m.showTagEditor(msg)
		}
		return m, nil, true
	case followersMsg:
		if msg.err != nil {
			m.status = tWriteUsersError.F(m.lang, errText(m.lang, msg.err))
		} else {
			m.showFollowers(msg)
		}
		return m, nil, true
	case relationToggledMsg:
		if !m.picker.sameChooser(msg.of) { // closed meanwhile
			return m, m.afterWrite(), true
		}
		if msg.of == followersOf(msg.task) {
			return m, tea.Batch(m.afterWrite(), m.openFollowersFor(msg.task)), true
		}
		m.showProjects(msg.task)
		return m, m.afterWrite(), true
	case tagToggledMsg:
		if !m.picker.sameChooser(tagsOf(msg.task)) { // closed meanwhile
			return m, m.afterWrite(), true
		}
		return m, tea.Batch(m.afterWrite(), m.openTagEditorFor(msg.task)), true
	case imagesReadyMsg:
		return m, m.onImagesReady(msg), true
	case usersLoadedMsg:
		if msg.err != nil {
			m.status = tWriteUsersError.F(m.lang, errText(m.lang, msg.err))
		} else {
			m.showAssigneePicker(msg.task, msg.users)
		}
		return m, nil, true
	case tagsLoadedMsg:
		if msg.err != nil {
			m.status = tWriteTagsError.F(m.lang, errText(m.lang, msg.err))
		} else {
			m.showTagPicker(msg.tags)
		}
		return m, nil, true
	case resetAskMsg, resetDoneMsg:
		cmd, _ := m.updateReset(msg)
		return m, cmd, true
	case writeDoneMsg:
		if msg.err != nil {
			m.sayErr(tWriteError.F(m.lang, errText(m.lang, msg.err)), msg.err)
			m.detail.follow = 0
			return m, m.keepTyped(msg), true
		}
		if m.status = msg.status; msg.left {
			m.sayLeft(msg.status)
		}
		m.showWrote(msg.wrote)
		m.unmark(msg.unmark)
		if msg.gid != "" {
			m.list.selectAfter = msg.gid
		}
		if msg.refresh != "" {
			return m, tea.Batch(m.afterWrite(), m.fetchDetails(msg.refresh)), true
		}
		return m, m.afterWrite(), true
	}
	return m, nil, false
}

func (m *Model) writeKey(key string) tea.Cmd {
	t := m.actionTask()
	switch key {
	case "x":
		if sub := m.selectedSubtask(); sub != nil {
			return m.toggleComplete(*sub) // the subtask selected in the detail view
		}
		if t == nil || m.inSidebar() {
			return nil
		}
		return m.toggleComplete(*t)
	case "e":
		if t == nil || m.inSidebar() {
			return nil
		}
		return m.editTask(t.GID)
	case "C":
		if t == nil || m.inSidebar() {
			return nil
		}
		return m.editComment(t.GID)
	case "a":
		m.openCreate()
		return m.prompt.input.Focus()
	case "c":
		if t == nil || m.inSidebar() {
			return nil
		}
		return m.openComment(*t)
	case "!":
		return m.openWaiting() // (waiting.go)
	}
	return nil
}

func (m *Model) toggleComplete(t readmodel.TaskSummary) tea.Cmd {
	done := !t.Completed
	if done {
		return m.updateTask(t, app.TaskUpdate{Completed: &done}, tWriteCompleted.F(m.lang, t.Name))
	}
	return m.updateTask(t, app.TaskUpdate{Completed: &done}, tWriteReopened.F(m.lang, t.Name))
}

// createTask creates a task where planCreate says (the place the add window was opened on).
// The assignee, due date and tags may be at the end of input (quick add, see quickCreate).
func (m *Model) createTask(input string) tea.Cmd {
	p, ok := m.planCreate()
	if !ok {
		return m.reopenCreate(input)
	}
	cmd := m.quickCreate(input, m.deps.Now(), p.in, p.due, p.done, p.keep)
	if !p.deskDefault {
		return cmd
	}
	return func() tea.Msg {
		msg := cmd()
		if d, ok := msg.(writeDoneMsg); ok && d.err == nil {
			return m.nameDeskDefault(d)
		}
		return msg
	}
}

// reopenCreate opens the add window again for the screen now open, with what was typed,
// and says the place changed.
func (m *Model) reopenCreate(typed string) tea.Cmd {
	// typed as local: tab chosen, opened in a local project, or so before
	wasLocal := m.prompt.local || m.prompt.openScope.local || m.prompt.mustLocal
	notice := tPlaceChanged
	if m.prompt.mustLocal && m.prompt.scoped && keyOf(m.currentScope()) == m.prompt.openScope {
		notice = tLocalNoPlace // (the same screen: it has no local place)
	}
	m.openCreate()
	if wasLocal {
		sc := m.currentScope()
		switch {
		case m.prompt.canLocal: // (still local, as it was chosen)
			m.switchWriteTab(len(m.prompt.tabs) - 1)
		case sc.kind != scopeProject || !sc.local: // no local place here: not made in Asana
			m.prompt.mustLocal = true
			m.prompt.tabs = m.prompt.tabs[:1] // (nor as a subtask of an Asana task)
		}
	}
	m.prompt.input.SetValue(typed)
	m.prompt.input.CursorEnd()
	m.prompt.notice = notice.In(m.lang)
	return m.prompt.input.Focus()
}

// deskAddedHere is said when a local-only task was made in an Asana project, or under an
// Asana task, with tab.
func (m *Model) deskAddedHere() string { return markLocal + " " + tDeskAddedHere.In(m.lang) }

func (m *Model) addComment(taskGID, text string) tea.Cmd {
	comments, l := m.comments(m.deps.Now()), m.lang
	m.followComment(taskGID)
	return func() tea.Msg {
		// Markdown -> Asana rich text, like the comment editor (C), the CLI and MCP
		if _, err := comments.Add(m.ctx, taskGID, text); err != nil {
			return writeDoneMsg{err: deskKeepTyped(l, err, text, "asagao-comment-*.md")}
		}
		return writeDoneMsg{status: tWriteCommented.In(l)}
	}
}

// --- the tab of the changes not sent (waiting.go) ---

func (m *Model) handleOutboxKey(key string) (tea.Model, tea.Cmd) {
	if moved := m.movedScreenKey(screenOutbox, key); moved != "" {
		m.status = moved
		return m, nil
	}
	cmd := m.commandFor(screenOutbox, key)
	if c, ok := m.handleUnsentKey(cmd); ok {
		return m, c
	}
	switch cmd {
	case "esc", "q", cmdCloseScreen:
		m.leaveWaiting()
	case "j", "down":
		m.outboxView.cursor = clamp(m.outboxView.cursor+1, 0, max(0, len(m.outboxView.ops)-1))
		m.showOpCursor()
	case "k", "up":
		m.outboxView.cursor = clamp(m.outboxView.cursor-1, 0, max(0, len(m.outboxView.ops)-1))
		m.showOpCursor()
	case "ctrl+f", "ctrl+b", "ctrl+d", "ctrl+u", "pgdown", "pgup": // scroll, e.g. through the full text of dropped changes
		d, _ := pageDelta(key, m.outboxHeight()/2, m.outboxHeight())
		m.outboxView.top = max(0, m.outboxView.top+d)
	}
	return m, nil
}

// discardStatus is the one-line notice for changes dropped by a push.
func (m *Model) discardStatus(ds []readmodel.Discard) string {
	s := format.DiscardHeading(m.lang, ds[0]) + ": " + format.DiscardLine(m.lang, ds[0])
	if len(ds) > 1 {
		s += tOutboxMoreDiscards.N(m.lang, len(ds)-1, len(ds)-1, m.actionKey("outbox"))
	}
	return s
}

// actionKey is how to run action id with the user's key bindings: its first shortcut, or
// the way to it (menuPath).
func (m *Model) actionKey(id string) string {
	for _, a := range m.withBindings(m.actions()) {
		if a.id == id {
			if len(a.shortcut) > 0 {
				return a.shortcut[0]
			}
			return a.menuPath()
		}
	}
	return "space"
}

// recentDiscards is how many dropped changes the outbox overlay lists.
const recentDiscards = 20

// outboxHeight is the number of overlay lines on screen (see View and pane).
func (m *Model) outboxHeight() int { return max(1, max(3, m.height-headerHeight-1)-3) }

// showOpCursor scrolls the overlay so that the selected entry is on screen, all its lines.
func (m *Model) showOpCursor() {
	line, n := m.outboxCursorLine()
	h := max(1, m.outboxHeight()-len(m.sendPanel(max(10, m.width-4))))
	if line < m.outboxView.top {
		m.outboxView.top = line
	} else if line+n > m.outboxView.top+h {
		m.outboxView.top = max(line, line+n-h)
	}
}

// outboxCursorLine is the overlay line of the selected entry and how many lines it takes
// (see outboxLines; the overlay is the screen wide, renderOutbox).
func (m *Model) outboxCursorLine() (line, n int) {
	_, line, n = m.outboxLayout(max(10, m.width-4), false)
	return line, n
}

func (m *Model) renderOutbox(w, h int) string {
	if m.wk != nil {
		return m.renderWebKeys(w, h)
	}
	if m.apv.screen != nil {
		return m.renderApprovalScreen(w, h)
	}
	if m.showApprovals() { // split: the approvals above, what one holds below (approvalsplit.go)
		if topH, per, split := approvalSplit(m.height, h, len(m.apv.items)); split {
			return m.renderApprovalSplit(w, h, topH, per)
		}
	}
	lines := m.outboxLines(max(10, w-4))
	panel := m.sendPanel(max(10, w-4)) // (what a sends first: unsentsend.go)
	visible := max(1, h-3-len(panel))
	m.outboxView.top = clamp(m.outboxView.top, 0, max(0, len(lines)-visible))
	if !m.showApprovals() { // (board 6-3: no title; what asks first is said below)
		shown := slices.Clone(lines[m.outboxView.top:min(len(lines), m.outboxView.top+visible)])
		for len(shown) < visible {
			shown = append(shown, "")
		}
		shown = append(shown, panel...)
		if len(m.outboxView.ops) > 0 {
			shown = append(shown, m.st.dim.Render(ansi.Truncate(tUnsentAsks.In(m.lang), max(10, w-4), "…")))
		}
		return m.boxPane(shown, w, h, true)
	}
	return m.pane(tWaitTitle.In(m.lang), lines[m.outboxView.top:], w, h, true)
}

// outboxLines are all the lines of the outbox overlay for an inner width.
func (m *Model) outboxLines(inner int) []string {
	if m.showApprovals() { // the approvals' section (approval.go)
		list, _ := m.approvalListLines(inner) // (its keys are in the footer)
		return append([]string{m.waitingTabs(inner), m.waitingBand()}, list...)
	}
	lines, _, _ := m.outboxLayout(inner, true)
	return lines
}

// outboxLayout are the lines of the section of unsent changes, inner wide (openspec
// tui-charm design-3.md 1.1), with the line of the selected entry and how many it takes;
// whole: with the dropped changes, which are below every entry.
func (m *Model) outboxLayout(inner int, whole bool) (lines []string, cursor, n int) {
	lines = append(lines, m.waitingTabs(inner), "")
	if held := m.githubHeldShown(); held != "" {
		lines = append(lines, m.st.errorText.Render(markGitHub+" "+held), "")
	}
	if len(m.outboxView.ops) == 0 {
		lines = append(lines, tOutboxEmpty.In(m.lang))
	}
	for i, op := range m.outboxView.ops {
		if i > 0 {
			lines = append(lines, "")
		}
		item := m.unsentLines(op, i == m.outboxView.cursor, inner)
		if i == m.outboxView.cursor {
			cursor, n = len(lines), len(item)
		}
		lines = append(lines, item...)
	}
	if whole && len(m.outboxView.discards) > 0 { // faint, no bar nor background
		lines = append(lines, "", m.st.dim.Render(tOutboxDiscards.In(m.lang)))
		for _, d := range m.outboxView.discards {
			mark := ""
			if d.Place == outbox.PlaceGitHub {
				mark = m.st.githubText.Render(markGitHub) + " "
			}
			lines = append(lines, "  "+mark+format.DiscardLine(m.lang, d)+m.st.dim.Render("  "+shortTime(d.DiscardedAt)))
			for _, dt := range format.DiscardDetails(m.lang, d, richtext.ToEditableMarkdown) {
				lines = append(lines, m.st.dim.Render("    "+dt.Label+":"))
				for _, l := range strings.Split(wrapText(dt.Text, max(10, inner-6), ""), "\n") {
					lines = append(lines, "      "+l)
				}
			}
		}
	}
	return lines, cursor, n
}

// conflictContext is how many characters before where two values first differ
// aroundDifference keeps.
const conflictContext = 8

// aroundDifference are a and b from a little before where they first differ (with … before
// them), when that is past the middle of w columns and either is wider than w; else a and b
// as they are.
func aroundDifference(a, b string, w int) (string, string) {
	if ansi.StringWidth(a) <= w && ansi.StringWidth(b) <= w {
		return a, b
	}
	ra, rb := []rune(a), []rune(b)
	p := 0
	for p < len(ra) && p < len(rb) && ra[p] == rb[p] {
		p++
	}
	if p <= conflictContext || ansi.StringWidth(string(ra[:p])) <= w/2 {
		return a, b
	}
	start := p - conflictContext
	return "…" + string(ra[start:]), "…" + string(rb[start:])
}

// shortTime formats an RFC 3339 time as local "01/02 15:04" ("" if it does not parse).
func shortTime(s string) string {
	t, err := time.Parse(time.RFC3339, s)
	if err != nil {
		return ""
	}
	return t.Local().Format("01/02 15:04")
}
