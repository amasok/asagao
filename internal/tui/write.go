package tui

import (
	"fmt"
	"slices"
	"strings"
	"time"

	"charm.land/bubbles/v2/textinput"
	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/amasok/asagao/internal/app"
	localgid "github.com/amasok/asagao/internal/domain/gid"
	"github.com/amasok/asagao/internal/domain/outbox"
	"github.com/amasok/asagao/internal/readmodel"
	"github.com/amasok/asagao/internal/richtext"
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
	// promptAsk: the task asked about, as it was chosen when the prompt opened (ask.go)
	askGID, askName string
	// promptCreate, promptSubtask in an Asana project or under an Asana task (Issue #151
	// 段 2): tab switches between Asana (the default, every time) and the desk (local);
	// base is the prompt after the switch's head.
	canLocal, local bool
	base            string
}

// Heads of the task prompt that tab switches (createHead).
const (
	createHeadAsana = "Asana に追加 ▸ "
	createHeadLocal = markLocal + " 手元に追加 ▸ "
)

// offerLocal lets tab switch the open task prompt to the desk; it starts on Asana.
func (m *Model) offerLocal() {
	m.prompt.canLocal, m.prompt.local, m.prompt.base = true, false, m.prompt.input.Prompt
	m.setCreateHead()
}

// setCreateHead puts the head of where the task goes before the prompt.
func (m *Model) setCreateHead() {
	if m.prompt.local {
		m.prompt.input.Prompt = m.st.localText.Render(createHeadLocal) + m.prompt.base
		m.prompt.input.Placeholder = "タスク名  （例: 計測の手順を決める 明日）— Asana には送りません。tab で Asana に"
		return
	}
	m.prompt.input.Prompt = createHeadAsana + m.prompt.base
	m.prompt.input.Placeholder = "タスク名  （例: 牛乳を買う @me 明日 #買い物 / +3d / 2026-12-01）— tab で手元に"
}

// asanaPlaceHere reports whether a local-only task can be made where the user is: an Asana
// project (not a local one, nor GitHub's) open, not searching.
func (m *Model) asanaPlaceHere() bool {
	sc := m.currentScope()
	// (one made offline, local:…, is not in Asana yet: nothing is placed in it until it is)
	return sc.kind == scopeProject && !sc.local && sc.gh == nil && placeable(sc.project) && m.search.query == ""
}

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
	return tea.Batch(m.loadOutboxOnly(), m.loadPlan())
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
	if cmd, ok := m.updateFields(msg); ok {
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
				m.status = "破棄した変更の記録を読み込めませんでした（未送信の変更の一覧は使えます）: " + msg.discardErr.Error()
			}
		}
		return m, nil, true
	case taskTagsMsg:
		if msg.err != nil {
			m.status = "タグを読み込めませんでした: " + msg.err.Error()
		} else {
			m.showTagEditor(msg)
		}
		return m, nil, true
	case followersMsg:
		if msg.err != nil {
			m.status = "メンバーを読み込めませんでした: " + msg.err.Error()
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
			m.status = "メンバーを読み込めませんでした: " + msg.err.Error()
		} else {
			m.showAssigneePicker(msg.users)
		}
		return m, nil, true
	case tagsLoadedMsg:
		if msg.err != nil {
			m.status = "タグを読み込めませんでした: " + msg.err.Error()
		} else {
			m.showTagPicker(msg.tags)
		}
		return m, nil, true
	case resetAskMsg, resetDoneMsg:
		cmd, _ := m.updateReset(msg)
		return m, cmd, true
	case writeDoneMsg:
		if msg.err != nil {
			m.status = "エラー: " + errText(msg.err)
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
		m.openPrompt(promptCreate)
		if m.asanaPlaceHere() && !m.calendarActive() {
			m.offerLocal()
		}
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
		return m.loadOutbox()
	}
	return nil
}

func (m *Model) toggleComplete(t readmodel.TaskSummary) tea.Cmd {
	done := !t.Completed
	if done {
		return m.updateTask(t, app.TaskUpdate{Completed: &done}, "完了にしました: "+t.Name)
	}
	return m.updateTask(t, app.TaskUpdate{Completed: &done}, "未完了に戻しました: "+t.Name)
}

func (m *Model) openPrompt(kind promptKind) {
	m.prompt = promptState{input: m.prompt.input, mode: kind}
	m.prompt.input.Reset()
	switch kind {
	case promptCreate:
		m.prompt.input.Prompt = "新しいタスク: "
		m.prompt.input.Placeholder = "タスク名  （例: 牛乳を買う @me 明日 #買い物 / +3d / 2026-12-01）"
	case promptComment:
		m.prompt.input.Prompt = "コメント: "
		m.prompt.input.Placeholder = "Enter で投稿 / Esc で取り消し"
	case promptRenameSection:
		m.prompt.input.Prompt = "セクション名: "
		m.prompt.input.Placeholder = "Enter で変更 / Esc で取り消し"
	case promptNewSection:
		m.prompt.input.Prompt = "新しいセクション: "
		m.prompt.input.Placeholder = "Enter で追加 / Esc で取り消し"
	case promptRenameTag:
		m.prompt.input.Prompt = "タグ名: "
		m.prompt.input.Placeholder = "Enter で変更 / Esc で取り消し"
	case promptTimeAdd, promptTimeEdit:
		m.prompt.input.Prompt = "作業時間: "
		m.prompt.input.Placeholder = "1h30m / 45m / 1:30 のあとに日付（昨日 / 2026-11-12。省略で今日）"
	case promptSubtask:
		m.prompt.input.Prompt = "サブタスク: "
		m.prompt.input.Placeholder = "サブタスク名  （例: 見積もりを取る @me +3d）"
	case promptDue:
		m.prompt.input.Prompt = "期日: "
		m.prompt.input.Placeholder = "2026-12-01 / 明日 / +3d（空欄で期日なし）"
	case promptStart, promptBulkStart:
		m.prompt.input.Prompt = "開始日: "
		m.prompt.input.Placeholder = "2026-12-01 / 明日 / +3d（空欄で開始日なし。期日より後にはできません）"
	case promptNewTag:
		m.prompt.input.Prompt = "新しいタグ: "
		m.prompt.input.Placeholder = "タグ名"
	case promptDuplicate:
		m.prompt.input.Prompt = "複製したタスクの名前: "
		m.prompt.input.Placeholder = ""
	case promptNewProject:
		m.prompt.input.Prompt = "新しいプロジェクト: "
		m.prompt.input.Placeholder = "プロジェクト名（すぐ Asana に作られます）"
	case promptTemplateProject:
		m.prompt.input.Prompt = "テンプレートから作るプロジェクト: "
		m.prompt.input.Placeholder = "プロジェクト名（すぐ Asana に作られます）"
	case promptDuplicateProject:
		m.prompt.input.Prompt = "複製したプロジェクトの名前: "
		m.prompt.input.Placeholder = "プロジェクト名（すぐ Asana に作られます）"
	case promptDepSearch:
		m.prompt.input.Prompt = "タスクを検索: "
		m.prompt.input.Placeholder = "タスク名の一部"
	case promptAttach:
		m.prompt.input.Prompt = "添付するファイル: "
		m.prompt.input.Placeholder = "~/Downloads/見積書.pdf（ファイルのパス）"
	case promptAddPull:
		m.prompt.input.Prompt = "結び付ける PR: "
		m.prompt.input.Placeholder = "PR の URL か owner/name#番号"
	case promptAnchorSubtask:
		m.prompt.input.Prompt = markLocal + " 手元のサブタスク: "
		m.prompt.input.Placeholder = "名前（Asana には送りません）"
	case promptAnchorComment:
		m.prompt.input.Prompt = markLocal + " 手元の会話: "
		m.prompt.input.Placeholder = "Enter で書く（Asana には送りません）/ Esc で取り消し"
	case promptAsk:
		m.prompt.input.Prompt = "エージェントに聞く: "
		m.prompt.input.Placeholder = "Enter で送る / Esc でやめる（" + m.agentName() + "）"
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
			return m, m.startAsk(m.prompt.askGID, m.prompt.askName, value)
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
			return m, m.openDependencyTargets(m.prompt.depTask, m.prompt.depDependents, value)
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
	if m.prompt.canLocal && m.prompt.local { // tab: on the desk, in this Asana project
		in.Local = true
		if !placeable(in.Section) { // a section made offline is not a place yet: the first one
			in.Section = ""
		}
		return m.quickCreate(input, now, in, defaultDue, deskAddedHere, false)
	}
	return m.quickCreate(input, now, in, defaultDue, "タスクを作成しました: ", false)
}

// deskAddedHere is said when a local-only task was made in an Asana project, or under an
// Asana task, with tab.
const deskAddedHere = markLocal + " 手元に追加しました（Asana には送りません）: "

func (m *Model) addComment(taskGID, text string) tea.Cmd {
	comments := m.comments(m.deps.Now())
	return func() tea.Msg {
		// Markdown -> Asana rich text, like the comment editor (C), the CLI and MCP
		if _, err := comments.Add(m.ctx, taskGID, text); err != nil {
			return writeDoneMsg{err: deskKeepTyped(err, text, "asagao-comment-*.md")}
		}
		return writeDoneMsg{status: "コメントしました"}
	}
}

// --- outbox overlay ---

func (m *Model) handleOutboxKey(key string) (tea.Model, tea.Cmd) {
	var op *outbox.Op
	if m.outboxView.cursor < len(m.outboxView.ops) {
		op = &m.outboxView.ops[m.outboxView.cursor]
	}
	resolve := func(action app.ResolveAction, status string) tea.Cmd {
		if op == nil {
			return nil
		}
		if op.State == outbox.StateSending { // the keys do nothing while Push has it
			m.status = "送信中の変更は操作できません（送信が終わると結果が表示されます）"
			return nil
		}
		st, id, onGitHub := m.deps.App, op.ID, op.Place == outbox.PlaceGitHub
		if onGitHub && action == app.KeepRemote {
			status = "GitHub の値を採りました"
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
	case "ctrl+d", "pgdown": // scroll, e.g. through the full text of dropped changes
		m.outboxView.top += max(1, m.outboxHeight()/2)
	case "ctrl+u", "pgup":
		m.outboxView.top = max(0, m.outboxView.top-max(1, m.outboxHeight()/2))
	case "l":
		return m, resolve(app.KeepLocal, "こちらの値で上書きします")
	case "s":
		return m, resolve(app.KeepRemote, "Asana の値を採用しました")
	case "d":
		return m, resolve(app.Discard, "取り消しました")
	case "R":
		return m, resolve(app.Retry, "もう一度送ります")
	}
	return m, nil
}

// discardStatus is the one-line notice for changes dropped by a push.
func (m *Model) discardStatus(ds []readmodel.Discard) string {
	s := format.DiscardHeading(m.lang, ds[0]) + ": " + format.DiscardLine(m.lang, ds[0])
	if len(ds) > 1 {
		s += fmt.Sprintf(" ほか %d 件（%s で一覧）", len(ds)-1, m.actionKey("outbox"))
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

// opStateWidth fits the widest state label, "[自動確認中]"; detail lines under an entry
// start where its description does.
const opStateWidth = 12

var opDetailIndent = strings.Repeat(" ", opStateWidth+1)

// recentDiscards is how many dropped changes the outbox overlay lists.
const recentDiscards = 20

// outboxHeight is the number of overlay lines on screen (see View and pane).
func (m *Model) outboxHeight() int { return max(1, max(3, m.height-2)-3) }

// showOpCursor scrolls the overlay so that the selected entry is on screen.
func (m *Model) showOpCursor() {
	line := m.outboxCursorLine()
	if line < m.outboxView.top {
		m.outboxView.top = line
	} else if line >= m.outboxView.top+m.outboxHeight() {
		m.outboxView.top = line - m.outboxHeight() + 1
	}
}

// outboxCursorLine is the overlay line of the selected entry (see outboxLines).
func (m *Model) outboxCursorLine() int {
	line := 2 // help, blank
	if m.githubHeldShown() != "" {
		line += 2 // why GitHub's changes wait, blank
	}
	for _, op := range m.outboxView.ops[:min(m.outboxView.cursor, len(m.outboxView.ops))] {
		line++
		line += len(format.ConflictLines(m.lang, op))
		if _, text := format.OpNote(m.lang, op); text != "" {
			line++
		}
	}
	return line
}

func (m *Model) renderOutbox(w, h int) string {
	lines := m.outboxLines(w - 4)
	visible := max(1, h-3)
	m.outboxView.top = clamp(m.outboxView.top, 0, max(0, len(lines)-visible))
	return m.pane("未送信の変更", lines[m.outboxView.top:], w, h, true)
}

// outboxLines are all the lines of the outbox overlay for an inner width.
func (m *Model) outboxLines(inner int) []string {
	lines := []string{
		m.st.dim.Render("j/k 移動   l こちらの値で上書き（競合）   s Asana / GitHub の値を採用（競合）   d 取り消し   R 再送（失敗）   ctrl+d/u スクロール   esc 閉じる"),
		"",
	}
	if held := m.githubHeldShown(); held != "" {
		lines = append(lines, m.st.errorText.Render(markGitHub+" "+held), "")
	}
	if len(m.outboxView.ops) == 0 {
		lines = append(lines, "未送信の変更はありません")
	}
	for i, op := range m.outboxView.ops {
		style := m.st.dim // pending, sending (Push has it; nothing to resolve)
		switch op.State {
		case outbox.StateConflict:
			style = m.st.today
		case outbox.StateFailed:
			style = m.st.errorText
		}
		what := format.DescribeOp(m.lang, op)
		if op.Place == outbox.PlaceGitHub { // a change to GitHub (Issue #106)
			what = m.st.githubText.Render(markGitHub) + " " + what
		}
		line := style.Render(padRight("["+format.OpLabel(m.lang, op)+"]", opStateWidth)) + " " + what
		lines = append(lines, m.highlight(line, inner, i == m.outboxView.cursor, true))
		for _, c := range format.ConflictLines(m.lang, op) {
			lines = append(lines, opDetailIndent+c)
		}
		if _, text := format.OpNote(m.lang, op); text != "" {
			note := m.st.dim // e.g. being checked against Asana: nothing to do
			if op.State == outbox.StateFailed {
				note = m.st.errorText
			}
			lines = append(lines, note.Render(opDetailIndent+text))
		}
	}
	if len(m.outboxView.discards) > 0 {
		lines = append(lines, "", m.st.dim.Render("最近破棄した変更（Asana で削除されていたもの・初期化で消したもの・Asana が受け付けず手元に戻したもの。書いた内容は下に全文があります）"))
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
	return lines
}

// shortTime formats an RFC 3339 time as local "01/02 15:04" ("" if it does not parse).
func shortTime(s string) string {
	t, err := time.Parse(time.RFC3339, s)
	if err != nil {
		return ""
	}
	return t.Local().Format("01/02 15:04")
}
