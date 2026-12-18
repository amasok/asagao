package tui

import (
	"slices"
	"strconv"
	"strings"
	"time"

	"charm.land/bubbles/v2/textinput"
	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/amasok/asagao/internal/app"
	"github.com/amasok/asagao/internal/domain/desk"
	localgid "github.com/amasok/asagao/internal/domain/gid"
	"github.com/amasok/asagao/internal/domain/oneline"
	"github.com/amasok/asagao/internal/domain/outbox"
	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/readmodel"
	"github.com/amasok/asagao/internal/richtext"
	"github.com/amasok/asagao/internal/textdiff"
	"github.com/amasok/asagao/internal/ui/format"
)

// Writes (complete / create / comment) are applied to the local store immediately and
// queued in the outbox; a sync is then requested to send them. Offline, they simply wait.

type promptKind int

// promptState is the text input in the footer: its kind and what it changes. Opening a
// prompt forgets what the one before it changed, so a target left over from an earlier
// prompt is never taken for this one.
type promptState struct {
	input textinput.Model
	mode  promptKind // promptNone: closed
	// notice is a line shown above the input: the field has a change awaiting approval, and
	// the input starts from Asana's value (approval.go)
	notice string

	commentGID      string                    // promptComment: the task commented on
	renameGID       string                    // promptRenameSection: the section renamed
	newSectionAfter string                    // promptNewSection: the section to add it after
	subtaskParent   string                    // promptSubtask: the parent
	dueTask         readmodel.TaskSummary     // promptDue and promptStart: the task
	bulkDue         []readmodel.TaskSummary   // promptDue for the marked tasks (bulk.go)
	newProjectLocal bool                      // promptNewProject: on the desk, not in Asana (desksend.go)
	bulkField       []readmodel.TaskSummary   // promptBulkField: the marked tasks (bulkedit.go)
	bulkStart       []readmodel.TaskSummary   // promptBulkStart: the marked tasks (bulkedit.go)
	tagTask         readmodel.TaskSummary     // promptNewTag: the task to tag
	fieldTask       readmodel.TaskSummary     // promptField, promptFieldOption, promptFieldAppend: the task
	fieldEdit       readmodel.CustomFieldView // promptField, promptFieldOption, promptFieldAppend: the field
	fieldSep        string                    // promptFieldAppend: the separator, outbox's (tab switches it, Issue #187)
	depTask         readmodel.TaskSummary     // promptDepSearch: the task
	depDependents   bool                      // promptDepSearch: add a dependent, not a dependency
	dupSource       string                    // promptDuplicate: the task duplicated
	attachTask      string                    // promptAttach: the task attached to
	timeEntry       string                    // promptTimeEdit: the entry edited
	// promptGitHubField: GitHub's items whose field ghField is changed (ghwrite.go); ghBulk:
	// they are the marked ones (asked y/n first); ghSkipped: Asana's tasks marked, left out
	ghItems   []readmodel.TaskSummary
	ghField   readmodel.GitHubFieldValue
	ghBulk    bool
	ghSkipped int
	// promptAnchorSubtask, promptAnchorComment: the Asana task (anchor.go)
	anchorGID string
	// promptAsk: what is asked about, as it was chosen when the prompt opened (tab switches
	// its scope), and how many tasks each scope holds, counted once (ask.go)
	ask       askTarget
	askCounts map[app.AskScope]string
	// promptProposalName: the number of the proposal renamed (proposals.go)
	proposalN int
	// promptCreate, promptSubtask in an Asana project or under an Asana task (Issue #151
	// 段 2): tab switches between Asana (the default, every time) and the desk (local);
	// base is the prompt after the switch's head.
	canLocal, local bool
	base            string
	// localTo is where tab puts the task (Issue #269): the guide line above the input says it
	localTo localTarget
	// openScope is the screen promptCreate was opened on: a task is made only there (Issue #269)
	openScope scopeKey
	scoped    bool // openScope was set (a opened the prompt)
	// mustLocal: what is typed was typed as local, and the screen it was reopened on has no
	// local place: it is not made in Asana (Issue #269)
	mustLocal bool
}

// localTarget is where a local-only task made with `a` / `S` and tab goes (Issue #269).
type localTarget int

const (
	localNone    localTarget = iota // no switch
	localHere                       // in the Asana project open
	localDefault                    // in the local default project (作業メモ)
	localUnder                      // under the Asana task (S)
)

// scopeKey is what identifies a screen for promptState.openScope.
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
	m.prompt.canLocal, m.prompt.local, m.prompt.base = true, false, m.prompt.input.Prompt
	m.prompt.localTo = t
	m.setCreateHead()
}

// setCreateHead puts the head of where the task goes before the prompt.
func (m *Model) setCreateHead() {
	if m.prompt.local {
		m.prompt.input.Prompt = m.st.localText.Render(markLocal+" "+tCreateHeadLocal.In(m.lang)) + m.prompt.base
		m.prompt.input.Placeholder = tCreateHintLocal.In(m.lang)
		return
	}
	m.prompt.input.Prompt = tCreateHeadAsana.In(m.lang) + m.prompt.base
	m.prompt.input.Placeholder = tCreateHintAsana.In(m.lang)
}

// setLocalOnlyHead is the head in a local project: only local, no switch.
func (m *Model) setLocalOnlyHead() {
	m.prompt.input.Prompt = m.st.localText.Render(markLocal+" "+tCreateHeadLocal.In(m.lang)) + m.prompt.input.Prompt
	m.prompt.input.Placeholder = tCreateHintLocal.In(m.lang)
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
		return localNone // (only local there: setLocalOnlyHead)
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

// openCreate opens the task prompt (a) for the screen open.
func (m *Model) openCreate() {
	m.openPrompt(promptCreate)
	sc := m.currentScope()
	m.prompt.openScope, m.prompt.scoped = keyOf(sc), true
	if t := m.localPlace(); t != localNone {
		m.offerLocal(t)
	} else if m.desk.on && sc.kind == scopeProject && sc.local {
		m.setLocalOnlyHead()
	}
}

// createGuide is the line above the task prompt when tab switches it (Issue #269).
func (m *Model) createGuide() string {
	name := m.deskDefaultName()
	var s string
	switch {
	case m.prompt.local && m.prompt.localTo == localDefault:
		s = tCreateGuideBackDefault.F(m.lang, name)
	case m.prompt.local:
		s = tCreateGuideBack.In(m.lang)
	case m.prompt.localTo == localDefault:
		s = tCreateGuideDefault.F(m.lang, name)
	case m.prompt.localTo == localUnder:
		s = tCreateGuideUnder.In(m.lang)
	default:
		s = tCreateGuideHere.In(m.lang)
	}
	rest, ok := strings.CutPrefix(s, "tab")
	if !ok {
		return m.st.localText.Render(s)
	}
	return m.st.localText.Bold(true).Render("tab") + m.st.localText.Render(rest)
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

const (
	promptNone promptKind = iota
	promptCreate
	promptComment
	promptRenameSection
	promptSubtask
	promptDue
	promptNewTag
	promptDuplicate
	promptAttach
	promptNewProject
	promptField     // a custom field (fields.go)
	promptDepSearch // search for a task to link (deps.go)
	promptNewSection
	promptRenameTag
	promptTimeAdd          // record time on a task (timetracking.go)
	promptTimeEdit         // change a time tracking entry
	promptTemplateProject  // name of a project made from a template (templates.go)
	promptDuplicateProject // name of a project's copy
	promptFieldOption      // a new option of an enum field (projectfields.go)
	promptStart            // a task's start date (startdate.go)
	promptBulkField        // a custom field of the marked tasks (bulkedit.go)
	promptBulkStart        // the start date of the marked tasks (bulkedit.go)
	promptAddPull          // a pull request to link to the task shown (pulls.go)
	promptGitHubField      // a date, number or text field of GitHub's items (ghwrite.go)
	promptAnchorSubtask    // a local subtask of an Asana task (anchor.go)
	promptAnchorComment    // a comment of an Asana task's local thread (anchor.go)
	promptFieldAppend      // a text to append to a text custom field (fieldappend.go)
	promptAsk              // a question to the agent of [agent] about a task (ask.go)
	promptViewName         // the name of a new named view of the project (views.go)
	promptProposalName     // the name of a proposal to make (proposals.go)

	promptEnd // (not an input: past the last one, for the test that sorts them all, arrive.go composing)
)

type outboxCounts struct{ pending, conflict, failed int }

type (
	outboxLoadedMsg struct {
		counts   outboxCounts
		ops      []outbox.Op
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
		return outboxLoadedMsg{counts: c, ops: ops, discards: discards, recent: recent, discardErr: discardErr}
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
	if m.showing(overlayAnchor) {
		cmds = append(cmds, m.loadAnchor(m.anchorView.gid))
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
	switch msg := msg.(type) {
	case outboxLoadedMsg:
		if msg.err == nil {
			m.outbox, m.outboxView.ops = msg.counts, msg.ops
			m.outboxView.cursor = clamp(m.outboxView.cursor, 0, max(0, len(m.outboxView.ops)-1))
			m.outboxView.discards = msg.recent
			if len(msg.discards) > 0 {
				m.status = m.discardStatus(msg.discards)
			}
			if msg.discardErr != nil {
				m.status = tWriteDiscardsError.F(m.lang, i18n.Message(m.lang, msg.discardErr))
			}
		}
		return m, nil, true
	case taskTagsMsg:
		if msg.err != nil {
			m.status = tWriteTagsError.F(m.lang, i18n.Message(m.lang, msg.err))
		} else {
			m.showTagEditor(msg)
		}
		return m, nil, true
	case followersMsg:
		if msg.err != nil {
			m.status = tWriteUsersError.F(m.lang, i18n.Message(m.lang, msg.err))
		} else {
			m.showFollowers(msg)
		}
		return m, nil, true
	case relationToggledMsg:
		if msg.kind == pickFollowers {
			return m, tea.Batch(m.afterWrite(), m.openFollowersFor(msg.task)), true
		}
		m.showProjects(msg.task)
		return m, m.afterWrite(), true
	case tagToggledMsg:
		return m, tea.Batch(m.afterWrite(), m.openTagEditorFor(msg.task)), true
	case imagesReadyMsg:
		return m, m.onImagesReady(msg), true
	case usersLoadedMsg:
		if msg.err != nil {
			m.status = tWriteUsersError.F(m.lang, i18n.Message(m.lang, msg.err))
		} else {
			m.showAssigneePicker(msg.users)
		}
		return m, nil, true
	case tagsLoadedMsg:
		if msg.err != nil {
			m.status = tWriteTagsError.F(m.lang, i18n.Message(m.lang, msg.err))
		} else {
			m.showTagPicker(msg.tags)
		}
		return m, nil, true
	case resetAskMsg, resetDoneMsg:
		cmd, _ := m.updateReset(msg)
		return m, cmd, true
	case writeDoneMsg:
		if msg.err != nil {
			m.status = tWriteError.F(m.lang, errText(m.lang, msg.err))
			return m, nil, true
		}
		m.status = msg.status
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
		if t == nil || m.focus == paneSidebar {
			return nil
		}
		return m.toggleComplete(*t)
	case "e":
		if t == nil || m.focus == paneSidebar {
			return nil
		}
		return m.editTask(t.GID)
	case "C":
		if t == nil || m.focus == paneSidebar {
			return nil
		}
		return m.editComment(t.GID)
	case "a":
		m.openCreate()
		return m.prompt.input.Focus()
	case "c":
		if t == nil || m.focus == paneSidebar {
			return nil
		}
		m.openPrompt(promptComment)
		m.prompt.commentGID = t.GID
		return m.prompt.input.Focus()
	case "!":
		m.openOverlay(overlayOutbox)
		m.outboxView.top = 0
		// the approvals first, when there are (approval.go)
		m.apv.section, m.apv.screen, m.apv.queue, m.apv.ask = sectionApprovals, nil, nil, nil
		m.forgetPreviews()
		m.apv.listTop, m.apv.openPending = 0, true
		return tea.Batch(m.loadOutbox(), m.chooseApproval()) // (opening chooses the cursor's)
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

func (m *Model) openPrompt(kind promptKind) {
	m.prompt = promptState{input: m.prompt.input, mode: kind}
	m.prompt.input.Reset()
	if p, ok := promptTexts[kind]; ok {
		m.prompt.input.Prompt, m.prompt.input.Placeholder = p[0].In(m.lang), ""
		if p[1] != nil {
			m.prompt.input.Placeholder = p[1].In(m.lang)
		}
	}
	switch kind {
	case promptAnchorSubtask, promptAnchorComment:
		m.prompt.input.Prompt = markLocal + " " + m.prompt.input.Prompt
	case promptAsk:
		m.prompt.input.Placeholder = tPromptAskHint.F(m.lang, m.agentName())
	}
}

func (m *Model) handlePromptKey(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	switch msg.String() {
	case "esc":
		m.prompt.input.Blur()
		m.prompt = promptState{input: m.prompt.input} // a bulk date prompt is cancelled too
		return m, nil
	case "tab":
		if m.prompt.canLocal && (m.prompt.mode == promptCreate || m.prompt.mode == promptSubtask) {
			m.prompt.local = !m.prompt.local
			m.setCreateHead()
			return m, nil
		}
		if m.prompt.mode == promptFieldAppend { // a space or a newline (Issue #187)
			m.switchAppendSeparator()
			return m, nil
		}
		if m.prompt.mode == promptAsk { // the scope: task → tree → project (Issue #262)
			m.switchAskScope()
			return m, nil
		}
	case "enter":
		value := strings.TrimSpace(m.prompt.input.Value())
		kind := m.prompt.mode
		m.prompt.mode = promptNone
		m.prompt.input.Blur()
		if kind == promptDue { // empty clears the due date
			return m, m.submitDue(value)
		}
		if kind == promptStart { // empty clears the start date
			return m, m.submitStart(value)
		}
		if kind == promptField { // empty clears the field
			return m, m.submitField(value)
		}
		if kind == promptBulkField { // empty clears the field
			return m, m.submitBulkField(value)
		}
		if kind == promptBulkStart { // empty clears the start date
			return m, m.submitBulkStart(value)
		}
		if kind == promptGitHubField { // empty clears the field
			return m, m.submitGitHubField(value)
		}
		if value == "" {
			return m, nil
		}
		switch kind {
		case promptCreate:
			return m, m.createTask(value)
		case promptRenameSection:
			return m, m.renameSection(m.prompt.renameGID, value)
		case promptNewSection:
			return m, m.createSection(value)
		case promptRenameTag:
			return m, m.submitTagName(value)
		case promptTimeAdd, promptTimeEdit:
			return m, m.submitTime(kind, value)
		case promptSubtask:
			return m, m.createSubtask(m.prompt.subtaskParent, value)
		case promptNewTag:
			return m, m.submitNewTag(value)
		case promptFieldOption:
			return m, m.submitNewOption(value)
		case promptFieldAppend:
			return m, m.submitAppendField(value)
		case promptDuplicate:
			return m, m.duplicate(value)
		case promptAttach:
			return m, m.attach(value)
		case promptAddPull:
			return m, m.linkPull(value)
		case promptAnchorSubtask:
			return m, m.addAnchorSubtask(m.prompt.anchorGID, value)
		case promptAnchorComment:
			return m, m.addAnchorComment(m.prompt.anchorGID, value)
		case promptAsk:
			return m, m.startAsk(m.prompt.ask, value)
		case promptProposalName:
			m.renameProposal(m.prompt.proposalN, value)
			return m, nil
		case promptViewName: // (as typed: a name with spaces around it is refused, not trimmed)
			return m, m.saveNewView(m.prompt.input.Value())
		case promptNewProject:
			if m.prompt.newProjectLocal {
				return m, m.createLocalProject(value)
			}
			return m, m.createProject(value)
		case promptTemplateProject:
			return m, m.makeProjectFromTemplate(value)
		case promptDuplicateProject:
			return m, m.duplicateProject(value)
		case promptDepSearch:
			return m, m.dependencyTargets(m.prompt.depTask, m.prompt.depDependents, value)
		}
		if m.prompt.commentGID != "" {
			return m, m.addComment(m.prompt.commentGID, value)
		}
		return m, nil
	}
	var cmd tea.Cmd
	m.prompt.input, cmd = m.prompt.input.Update(msg)
	return m, cmd
}

// createTask creates a task in the current context: the selected project (and the section
// of the selected task), or — in My Tasks — the default workspace, assigned to me. The
// assignee, due date and tags may be at the end of input (quick add, see quickCreate).
func (m *Model) createTask(input string) tea.Cmd {
	now := m.deps.Now()
	var defaultDue string
	if m.calendarActive() {
		defaultDue = m.cal.day.Format(time.DateOnly) // the day selected in the calendar
	}
	sc := m.currentScope()
	if m.prompt.scoped && keyOf(sc) != m.prompt.openScope {
		// The screen changed while typing (a local project removed by another process, say):
		// nothing is made, not even in Asana; what was typed is kept (Issue #269).
		return m.reopenCreate(input)
	}
	if m.prompt.mustLocal && !m.prompt.canLocal && (sc.kind != scopeProject || !sc.local) {
		// typed as local, and no local place here: not made in Asana either (Issue #269)
		cmd := m.reopenCreate(input)
		m.prompt.notice = tLocalNoPlace.In(m.lang)
		return cmd
	}
	var in app.CreateHereInput
	if sc.kind == scopeProject {
		in.Project = sc.project
		if t := m.selectedTask(); t != nil {
			for _, ms := range t.Memberships {
				// (a local-only task's: one of the project's, not the section that is not
				// found, Issue #151 段 2)
				if ms.ProjectGID == sc.project && (!t.Place.IsDesk() || slices.ContainsFunc(sc.sections, func(s readmodel.SectionView) bool { return s.GID == ms.SectionGID })) {
					in.Section = ms.SectionGID
				}
			}
		}
	}
	if m.prompt.canLocal && m.prompt.local && m.prompt.localTo == localDefault { // tab: in 作業メモ
		return m.createInDeskDefault(input, now, defaultDue)
	}
	if m.prompt.canLocal && m.prompt.local { // tab: on the desk, in this Asana project
		in.Local = true
		if !placeable(in.Section) { // a section made offline is not a place yet: the first one
			in.Section = ""
		}
		if m.calendarActive() { // (the calendar shows Asana's only)
			return m.quickCreate(input, now, in, defaultDue, markLocal+" "+tDeskAddedHidden.In(m.lang), true)
		}
		if m.shownWhere() == whereAsana { // (not shown: say so, the selection stays, Issue #274)
			return m.quickCreate(input, now, in, defaultDue, markLocal+" "+tDeskAddedWhereHidden.In(m.lang), true)
		}
		if m.search.query != "" { // (shown if it matches the search: the selection stays)
			return m.quickCreate(input, now, in, defaultDue, m.deskAddedHere(), true)
		}
		return m.quickCreate(input, now, in, defaultDue, m.deskAddedHere(), false)
	}
	// Not shown by the where (a search's, too): say so, the selection stays (Issue #274).
	// In a local project the task is a local-only one; in a GitHub Project, not Asana's.
	switch where := m.shownWhere(); {
	case app.LocalOnly(in.Project) || app.LocalOnly(in.Section):
		if where == whereAsana {
			return m.quickCreate(input, now, in, defaultDue, markLocal+" "+tDeskAddedWhereHidden.In(m.lang), true)
		}
	case where == whereLocal && sc.gh == nil && !app.OnGitHub(in.Project):
		return m.quickCreate(input, now, in, defaultDue, tWriteCreatedWhereHidden.In(m.lang), true)
	}
	return m.quickCreate(input, now, in, defaultDue, tWriteCreated.In(m.lang), false)
}

// createInDeskDefault makes a local-only task in the local default project (作業メモ, made
// when there is none), from My Tasks and the like; the status line names it, read again
// after the task is made, and the selection stays (the task is not on this screen).
func (m *Model) createInDeskDefault(input string, now time.Time, defaultDue string) tea.Cmd {
	cmd := m.quickCreateOnDesk(input, now, app.CreateHereInput{Local: true}, defaultDue, "", true)
	ctx, st, l := m.ctx, m.deps.App, m.lang
	return func() tea.Msg {
		msg := cmd()
		d, ok := msg.(writeDoneMsg)
		if !ok || d.err != nil {
			return msg
		}
		name, err := st.Query().DeskDefaultProjectName(ctx, l)
		if err != nil || name == "" {
			name = desk.DefaultProjectName(l)
		}
		d.status = markLocal + " " + tDeskAddedDefault.F(l, safeDeskName(name)) + d.status
		return d
	}
}

// reopenCreate opens the task prompt again for the screen now open, with what was typed,
// and says the place changed.
func (m *Model) reopenCreate(typed string) tea.Cmd {
	// typed as local: tab chosen, opened in a local project, or so before
	wasLocal := m.prompt.local || m.prompt.openScope.local || m.prompt.mustLocal
	m.openCreate()
	if wasLocal {
		sc := m.currentScope()
		switch {
		case m.prompt.canLocal: // (still local, as it was chosen)
			m.prompt.local = true
			m.setCreateHead()
		case sc.kind != scopeProject || !sc.local: // no local place here: not made in Asana
			m.prompt.mustLocal = true
		}
	}
	m.prompt.input.SetValue(typed)
	m.prompt.input.CursorEnd()
	m.prompt.notice = tPlaceChanged.In(m.lang)
	return m.prompt.input.Focus()
}

// deskAddedHere is said when a local-only task was made in an Asana project, or under an
// Asana task, with tab.
func (m *Model) deskAddedHere() string { return markLocal + " " + tDeskAddedHere.In(m.lang) }

func (m *Model) addComment(taskGID, text string) tea.Cmd {
	comments, l := m.comments(m.deps.Now()), m.lang
	return func() tea.Msg {
		// Markdown -> Asana rich text, like the comment editor (C), the CLI and MCP
		if _, err := comments.Add(m.ctx, taskGID, text); err != nil {
			return writeDoneMsg{err: deskKeepTyped(l, err, text, "asagao-comment-*.md")}
		}
		return writeDoneMsg{status: tWriteCommented.In(l)}
	}
}

// --- outbox overlay ---

func (m *Model) handleOutboxKey(key string) (tea.Model, tea.Cmd) {
	if m.wk != nil { // the passkeys' screen (webkeys.go)
		return m.handleWebKeysKey(key)
	}
	if key == "P" && m.apv.screen == nil && m.apv.ask == nil {
		return m, m.openWebKeys()
	}
	if m.showApprovals() || m.apv.screen != nil || m.apv.ask != nil {
		return m.handleApprovalKey(key)
	}
	if key == "tab" && len(m.apv.items) > 0 {
		m.apv.section = sectionApprovals
		m.outboxView.top = 0
		return m, m.chooseApproval()
	}
	var op *outbox.Op
	if m.outboxView.cursor < len(m.outboxView.ops) {
		op = &m.outboxView.ops[m.outboxView.cursor]
	}
	resolve := func(action app.ResolveAction, status string) tea.Cmd {
		if op == nil {
			return nil
		}
		if op.State == outbox.StateSending { // the keys do nothing while Push has it
			m.status = tOutboxSending.In(m.lang)
			return nil
		}
		st, id, onGitHub := m.deps.App, op.ID, op.Place == outbox.PlaceGitHub
		if onGitHub && action == app.KeepRemote {
			status = tOutboxKeptGitHub.In(m.lang)
		}
		return func() tea.Msg {
			r, err := st.Outbox().Resolve(m.ctx, id, action)
			if err != nil {
				return writeDoneMsg{err: err}
			}
			if onGitHub { // sent to GitHub now, not with Asana's sync (ghwrite.go)
				n := 0
				if r.Push {
					n = 1
				}
				return githubFieldsQueuedMsg{said: status, queued: n}
			}
			// afterWrite requests a sync, which sends a requeued entry.
			return writeDoneMsg{status: status, refresh: r.RefreshGID}
		}
	}
	switch key {
	case "esc", "q", "!":
		m.closeOverlay(overlayOutbox)
	case "j", "down":
		m.outboxView.cursor = clamp(m.outboxView.cursor+1, 0, max(0, len(m.outboxView.ops)-1))
		m.showOpCursor()
	case "k", "up":
		m.outboxView.cursor = clamp(m.outboxView.cursor-1, 0, max(0, len(m.outboxView.ops)-1))
		m.showOpCursor()
	case "ctrl+f", "ctrl+b", "ctrl+d", "ctrl+u", "pgdown", "pgup": // scroll, e.g. through the full text of dropped changes
		d, _ := pageDelta(key, m.outboxHeight()/2, m.outboxHeight())
		m.outboxView.top = max(0, m.outboxView.top+d)
	case "l":
		return m, resolve(app.KeepLocal, tOutboxKeptLocal.In(m.lang))
	case "s":
		return m, resolve(app.KeepRemote, tOutboxKeptAsana.In(m.lang))
	case "d":
		return m, resolve(app.Discard, tCancelled.In(m.lang))
	case "R":
		return m, resolve(app.Retry, tOutboxRetry.In(m.lang))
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
// the space menu key.
func (m *Model) actionKey(id string) string {
	for _, a := range m.withBindings(m.actions()) {
		if a.id == id {
			if len(a.shortcut) > 0 {
				return a.shortcut[0]
			}
			return "space " + a.key
		}
	}
	return "space"
}

// recentDiscards is how many dropped changes the outbox overlay lists.
const recentDiscards = 20

// outboxHeight is the number of overlay lines on screen (see View and pane).
func (m *Model) outboxHeight() int { return max(1, max(3, m.height-m.headerHeight()-1)-3) }

// showOpCursor scrolls the overlay so that the selected entry is on screen, all its lines.
func (m *Model) showOpCursor() {
	line, n := m.outboxCursorLine()
	if line < m.outboxView.top {
		m.outboxView.top = line
	} else if line+n > m.outboxView.top+m.outboxHeight() {
		m.outboxView.top = max(line, line+n-m.outboxHeight())
	}
}

// outboxCursorLine is the overlay line of the selected entry and how many lines it takes
// (see outboxLines; the overlay is the screen wide, renderOutbox).
func (m *Model) outboxCursorLine() (line, n int) {
	_, line, n = m.outboxLayout(max(10, m.width-4), nil)
	return line, n
}

func (m *Model) renderOutbox(w, h int) string {
	if m.wk != nil {
		return m.renderWebKeys(w, h)
	}
	if m.apv.ask != nil && len(m.apv.askOutside) > 0 { // what discarding takes with it (Issue #294)
		return m.pane(tApvDiscardWhat.In(m.lang), m.discardAskLines(m.apv.askOutside), w, h, true)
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
	visible := max(1, h-3)
	m.outboxView.top = clamp(m.outboxView.top, 0, max(0, len(lines)-visible))
	return m.pane(tOutboxTitle.In(m.lang), lines[m.outboxView.top:], w, h, true)
}

// outboxLines are all the lines of the outbox overlay for an inner width.
func (m *Model) outboxLines(inner int) []string {
	if m.showApprovals() { // the approvals' section (approval.go)
		list, _ := m.approvalListLines(inner) // (its keys are in the footer)
		return append([]string{m.approvalTabs(), ""}, list...)
	}
	lines, _, _ := m.outboxLayout(inner, textdiff.NewBudget(textdiff.ApprovalSteps))
	return lines
}

// outboxLayout are the lines of the section of unsent changes, inner wide (openspec
// tui-charm design-3.md 1.1), with the line of the selected entry and how many it takes.
// bud bounds the differences of the conflicting values; nil leaves them unmarked (the
// lines are the same in number: to find the cursor's line).
func (m *Model) outboxLayout(inner int, bud *textdiff.Budget) (lines []string, cursor, n int) {
	if len(m.apv.items) > 0 {
		lines = append(lines, m.approvalTabs(), "")
	}
	if held := m.githubHeldShown(); held != "" {
		lines = append(lines, m.st.errorText.Render(markGitHub+" "+held), "")
	}
	if len(m.outboxView.ops) == 0 {
		lines = append(lines, tOutboxEmpty.In(m.lang))
	} else {
		lines = append(lines, m.st.dim.Render(ansi.Truncate("  "+m.outboxCounts(), inner, "…")), "")
	}
	for i, op := range m.outboxView.ops {
		if i > 0 {
			lines = append(lines, "")
		}
		item := m.opItemLines(op, i == m.outboxView.cursor, inner, bud)
		if i == m.outboxView.cursor {
			cursor, n = len(lines), len(item)
		}
		lines = append(lines, item...)
	}
	if bud == nil { // (the dropped changes are below every entry)
		return lines, cursor, n
	}
	if len(m.outboxView.discards) > 0 { // faint, no bar nor background
		lines = append(lines, "", m.st.dim.Render(tOutboxDiscards.In(m.lang)))
		for _, d := range m.outboxView.discards {
			mark := ""
			if d.Place == outbox.PlaceGitHub {
				mark = m.st.githubText.Render(markGitHub) + " "
			}
			lines = append(lines, "  "+mark+format.DiscardLine(m.lang, d)+m.st.dim.Render("  "+shortTime(d.DiscardedAt)))
			for _, dt := range format.DiscardDetails(m.lang, d, richtext.ToEditableMarkdown) {
				lines = append(lines, m.st.dim.Render("    "+dt.Label+":"))
				for _, l := range strings.Split(ansi.Wrap(dt.Text, max(10, inner-6), ""), "\n") {
					lines = append(lines, "      "+l)
				}
			}
		}
	}
	return lines, cursor, n
}

// outboxFooter are the keys of the section of unsent changes (design-3.md 1.1): s names
// where the selected entry goes (Asana or GitHub).
func (m *Model) outboxFooter() [][2]string {
	l := m.lang
	where := format.WhereAsana
	if c := m.outboxView.cursor; c < len(m.outboxView.ops) && m.outboxView.ops[c].Place == outbox.PlaceGitHub {
		where = format.WhereGitHub
	}
	hints := [][2]string{{"j/k", tFootMove.In(l)}, {"l", tFootOutboxMine.In(l)}, {"s", tFootOutboxTheirs.F(l, where)},
		{"d", tFootOutboxCancel.In(l)}, {"R", tFootOutboxRetry.In(l)}}
	if len(m.apv.items) > 0 {
		hints = append(hints, [2]string{"tab", tFootOutboxApv.In(l)})
	}
	return append(hints, [2]string{"P", "passkey"}, [2]string{"esc", tFootClose.In(l)})
}

// outboxCounts is the line over the entries: "↑ 未送信 3 · 競合 1 · 失敗 1" (the unsent
// count takes those being sent; the others only when there are some).
func (m *Model) outboxCounts() string {
	var unsent, conflict, failed int
	for _, op := range m.outboxView.ops {
		switch op.State {
		case outbox.StateConflict:
			conflict++
		case outbox.StateFailed:
			failed++
		default:
			unsent++
		}
	}
	l := m.lang
	parts := []string{format.OpStateLabel(l, outbox.StatePending) + " " + strconv.Itoa(unsent)}
	if conflict > 0 {
		parts = append(parts, format.OpStateLabel(l, outbox.StateConflict)+" "+strconv.Itoa(conflict))
	}
	if failed > 0 {
		parts = append(parts, format.OpStateLabel(l, outbox.StateFailed)+" "+strconv.Itoa(failed))
	}
	return "↑ " + strings.Join(parts, " · ")
}

// opItemLines draws outbox entry op as an item inner wide (design-3.md 1.1): what it is
// about (◇ before a change to GitHub) with its state's chip on the right; faint, what it
// changes; then, in conflict, the values here and there with the keys that settle it, or
// why it failed (in red, with R) or waits (faint). bud bounds the differences of the
// values (nil: not marked).
func (m *Model) opItemLines(op outbox.Op, selected bool, inner int, bud *textdiff.Budget) []string {
	l := m.lang
	cw := max(4, inner-2)
	kind := chipMuted // unsent, being sent or checked: nothing to do
	switch op.State {
	case outbox.StateConflict:
		kind = chipWarn
	case outbox.StateFailed:
		kind = chipDanger
	}
	chip := m.chip(format.OpLabel(l, op), kind)
	what := format.DescribeChange(l, op)
	name := op.TaskName
	switch outbox.SubjectOf(op.Kind) {
	case outbox.SubjectSection, outbox.SubjectTag, outbox.SubjectEnumOption: // (the change names it)
	default:
		if name == "" {
			name = op.TaskGID
		}
	}
	first, second := one(name), one(what)
	if first == "" {
		first, second = second, ""
	}
	if op.Place == outbox.PlaceGitHub { // a change to GitHub (Issue #106)
		first = m.st.githubText.Render(markGitHub) + " " + first
	}
	rw := ansi.StringWidth(chip)
	first = ansi.Truncate(first, max(1, cw-rw-1), "…")
	lines := []string{first + strings.Repeat(" ", max(1, cw-ansi.StringWidth(first)-rw)) + chip}
	if second != "" {
		lines = append(lines, m.st.dim.Render(second))
	}
	if op.State == outbox.StateConflict {
		lines = append(lines, m.conflictRows(op, cw, bud)...)
	} else if _, text := format.OpNote(l, op); text != "" {
		text = one(text)
		if op.State == outbox.StateFailed {
			key := m.st.dim.Render(tOutboxRetryKey.In(l))
			text = ansi.Truncate(text, max(1, cw-ansi.StringWidth(key)-6), "…")
			lines = append(lines, m.st.errorText.Render(text)+"      "+key)
		} else { // e.g. being checked against Asana: nothing to do
			lines = append(lines, m.st.dim.Render(text))
		}
	}
	state := itemPlain
	if selected {
		state = itemSelected
	}
	return m.renderItem(lines, inner, state)
}

// conflictRows are the lines of op's conflicting values, cw wide: "こちら … Asana …" and
// the keys that settle it on one line, or here and there each on its own line when they do
// not fit. Values too wide for their line are shown from a little before where they first
// differ (… before), so that the difference is on the screen; what is still too wide is cut,
// as an item's lines are. A field is named when there are several.
func (m *Model) conflictRows(op outbox.Op, cw int, bud *textdiff.Budget) []string {
	l := m.lang
	vs := format.ConflictValues(l, op) // (cut at format.ConflictValueMax runes)
	// the marks of a difference without colors ({+…+}, [-…-]) take room the plain widths
	// do not count: room for two of each (the same whether worked out or not, so that the
	// lines are as many when the cursor's line is counted)
	marksW := 0
	if m.noColor {
		marksW = 8
	}
	var out []string
	keysShown := false
	for _, v := range vs {
		if v.Note != "" {
			out = append(out, m.st.dim.Render(v.Note))
			continue
		}
		// (invisible characters shown, so that values that differ do not look the same)
		mine, theirs := visible(v.Mine), visible(v.Theirs)
		prefix := ""
		if len(vs) > 1 {
			prefix = one(v.Label) + "  "
		}
		keys := ""
		if !keysShown {
			keys = m.st.dim.Render(tOutboxConflictKeys.F(l, v.Where))
			keysShown = true
		}
		hereW := ansi.StringWidth(prefix+tOutboxHere.In(l)) + 1
		thereW := ansi.StringWidth(v.Where) + 1
		withKeys := func(s string, w int) string {
			if keys != "" && w+6+ansi.StringWidth(keys) <= cw {
				return s + "      " + keys
			}
			return s
		}
		plainW := ansi.StringWidth(m.emptyValue(mine)) + ansi.StringWidth(m.emptyValue(theirs)) + marksW
		oneLine := hereW+3+thereW+plainW <= cw
		indentW := ansi.StringWidth(prefix)
		if !oneLine {
			mine, theirs = aroundDifference(mine, theirs, cw-max(hereW, indentW+thereW)-marksW/2)
		}
		mineS, theirsS := m.emptyValue(mine), m.emptyValue(theirs)
		if bud != nil {
			mineS, theirsS = m.conflictLine(mine, theirs, bud)
		}
		here := m.st.dim.Render(tOutboxHere.In(l)) + " " + mineS
		there := m.st.dim.Render(v.Where) + " " + theirsS
		if oneLine {
			out = append(out, withKeys(prefix+here+"   "+there, hereW+3+thereW+plainW))
			continue
		}
		out = append(out, prefix+here, withKeys(strings.Repeat(" ", indentW)+there,
			indentW+thereW+ansi.StringWidth(m.emptyValue(theirs))+marksW/2))
	}
	return out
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
