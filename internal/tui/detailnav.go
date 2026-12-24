package tui

import (
	"time"

	"charm.land/bubbles/v2/viewport"
	tea "charm.land/bubbletea/v2"

	"github.com/amasok/asagao/internal/app"
	"github.com/amasok/asagao/internal/readmodel"
)

// The detail view is a list of items: the task's fields, its subtasks and "add" rows.
// j/k move between items, enter changes the item (a chooser, the editor, or opening a
// subtask). Opened subtasks stack up; backspace returns to the parent.

// detailState is the state of the detail pane.
type detailState struct {
	task *readmodel.TaskDetail
	me   string // the logged-in user when task was loaded: their comments can be changed
	// meGID is the logged-in user as last read, given to the next reads of the detail so
	// they do not read it again (#223); a sync forgets it ("": read it).
	meGID string
	view  viewport.Model
	// startOffered: the task can be given a start date (startdate.go)
	startOffered bool
	fetchingFor  string // gid whose details are being fetched from Asana
	// seq counts the reads of the detail (loadDetail): only the last one's answer is taken
	seq int
	// sentTo is the Asana task a local task shown was sent to (deskMovedOn), and sentNote
	// what was said of it
	sentTo, sentNote string

	tab detailTab // the tab chosen (shownTab)
	// queuedDrawn is the note of what waits to be sent, as 項目 was drawn with it (noteInFields)
	queuedDrawn string
	// drawnFields is the task whose 項目 was drawn last ("": something else was)
	drawnFields string
	// bare: only the task's name is known (it is not read yet, or not in the cache): the ⌂
	// tab alone is there (openAnchor)
	bare bool
	// pinned: shown whatever is selected in the list (openAnchor, holdDetail)
	pinned bool
	// gone: the task shown was deleted elsewhere while it had the keys. It is shown as it was
	// last read, and nothing acts on it (nor on the task the list selects instead).
	gone bool
	// backTab is the tab to turn to when the task backGID is read (leaveLocal)
	backGID string
	backTab detailTab
	follow  int // the newest comment is selected once there are this many (0: no)
	rows    int // the lines of the pane under its title (fitDetail)

	stack          []string     // tasks opened from the detail view (subtasks); top is shown
	cursor         int          // selected item in the detail view
	items          []detailItem // items of the rendered detail (fields, subtasks, add rows)
	renderedActive bool         // the detail was last rendered with selectable items
	returnTo       string       // subtask to reselect after going back to its parent

	// pulls are the task's pull requests (pulls.go); pullsAsked when each one's details
	// were last asked for from here (not asked again sooner than detailRefreshAge).
	pulls      app.TaskPullsView
	pullsAsked map[string]time.Time
	// anchored is what hangs on the Asana task shown, on this computer (anchor.go)
	anchored readmodel.DeskAnchored

	// gh is what an item of a GitHub Project is shown with (ghprojects.go); ghAsked when its
	// details were last asked of GitHub from here, ghFailed whether that failed, ghFetching
	// the item whose details are being fetched (one at a time).
	gh         *githubDetail
	ghAsked    map[string]time.Time
	ghFailed   map[string]bool
	ghFetching string
}

type itemKind int

const (
	itemName itemKind = iota
	itemAssignee
	itemDue
	itemSection
	itemTags
	itemCompleted
	itemParent
	itemNotes
	itemSubtask
	itemAddSubtask
	itemAddComment
	itemLike
	itemFollowers
	itemProjects // "＋ プロジェクトに追加 / 外す"
	itemAttachment
	itemAddAttachment
	itemCustomField   // sub: index into CustomFields
	itemDetachedField // sub: index into DetachedFields (a local-only task's, Issue #151 段 3)
	itemGitHubField   // sub: index into GitHub.Fields (ghwrite.go)
	itemSubtype       // task type
	itemApproval      // approval status
	itemCustomStatus  // status of a custom task type (#59)
	itemDependency    // sub: index into Dependencies
	itemAddDependency //
	itemDependent     // sub: index into Dependents
	itemAddDependent  //
	itemComment       // sub: index into Stories (only comments the user can delete: my own, and any of a local task)
	itemStart         // start date (startdate.go)
	itemPull          // sub: index into the pull requests shown (pulls.go)
	itemAddPull       // "＋ PR を結び付ける"
	itemPullsRemoved  // "AI が外した結び付け (n)"
)

type detailItem struct {
	kind itemKind
	sub  int // index into Subtasks for itemSubtask
	line int // first line of the item in the rendered detail
	h    int // how many lines it has (0: one)
}

// detailGID is the task shown in the detail pane: the top of the stack, or the list selection.
func (m *Model) detailGID() string {
	if n := len(m.detail.stack); n > 0 {
		return m.detail.stack[n-1]
	}
	if t := m.selectedTask(); t != nil {
		return t.GID
	}
	return ""
}

// inDetail reports whether keys act on the detail view rather than the list.
func (m *Model) inDetail() bool { return (m.focus == paneDetail || m.zoom) && m.detail.task != nil }

// actionTask is the task that actions apply to: the task shown in the detail view while it
// has focus, otherwise the list selection.
func (m *Model) actionTask() *readmodel.TaskSummary {
	if m.act != nil && m.act.ofTask() { // (what the window open is about, whatever the cursor is on now)
		return m.act.target()
	}
	if m.showing(overlayWaiting) { // (never the one behind: waiting.go)
		return m.waitingTask()
	}
	if m.inDetail() {
		if m.detail.bare || m.detail.gone { // (nothing is known of it to act on, or it is no more)
			return nil
		}
		return &m.detail.task.TaskSummary
	}
	return m.selectedTask()
}

// confirmClearDetached asks before clearing a value its field can no longer have.
func (m *Model) confirmClearDetached(f readmodel.CustomFieldView) {
	m.picker = newConfirm(m.lang, pickActs, tClearDetachedAsk.F(m.lang, f.Name), nil,
		pickerItem{label: tAnchorDelete.In(m.lang), act: func(m *Model) tea.Cmd { return m.clearDetached(f.GID) }})
}

// clearDetached clears the value of field gid that the local-only task shown can no longer
// have (Issue #151 段 3).
func (m *Model) clearDetached(gid string) tea.Cmd {
	if d := m.detail.task; d != nil {
		for _, f := range d.DetachedFields {
			if f.GID == gid {
				return m.setField(d.TaskSummary, f, nil, false)
			}
		}
	}
	return nil
}

func (m *Model) currentItem() *detailItem {
	if !m.inDetail() || m.detail.cursor < 0 || m.detail.cursor >= len(m.detail.items) {
		return nil
	}
	return &m.detail.items[m.detail.cursor]
}

// selectedSubtask returns the subtask under the detail cursor, if any.
func (m *Model) selectedSubtask() *readmodel.TaskSummary {
	it := m.currentItem()
	if it == nil || it.kind != itemSubtask || it.sub >= len(m.detail.task.Subtasks) {
		return nil
	}
	return &m.detail.task.Subtasks[it.sub]
}

// resetDetailNav forgets the subtask stack (when the list selection changes).
func (m *Model) resetDetailNav() {
	m.detail.stack, m.detail.pinned = nil, false
	m.detail.cursor = 0
}

// openDetail shows the selected list task full screen (enter in the list / board).
func (m *Model) openDetail() tea.Cmd {
	if m.selectedTask() == nil {
		return nil
	}
	m.zoom = true
	m.focus = paneDetail
	m.detail.cursor = 0
	m.refreshDetailView()
	if d := m.detail.task; d != nil && d.GitHub != nil && d.GID == m.selectedTask().GID {
		return m.refreshGitHubItem(d) // an item's details are fetched when it is opened (ghprojects.go)
	}
	return nil
}

// moveDetailCursor moves between items; past the last item it scrolls (to read comments).
func (m *Model) moveDetailCursor(delta int) {
	n := len(m.detail.items)
	if n == 0 {
		m.scrollDetail(delta)
		return
	}
	next := m.detail.cursor + delta
	switch {
	case next >= n:
		m.scrollDetail(1)
		return
	case next < 0:
		m.detail.view.GotoTop()
		return
	}
	m.detail.cursor = next
	m.refreshDetailView()
	m.scrollToCursor()
}

func (m *Model) scrollDetail(delta int) {
	if delta > 0 {
		m.detail.view.ScrollDown(delta)
	} else {
		m.detail.view.ScrollUp(-delta)
	}
}

// scrollToCursor keeps the selected item visible.
func (m *Model) scrollToCursor() {
	it := m.currentItem()
	if it == nil {
		return
	}
	top, h := m.detail.view.YOffset(), m.detail.view.Height()
	switch {
	case it.line < top:
		m.detail.view.SetYOffset(max(0, it.line-1))
	case it.h > 1 && it.line+it.h > top+h: // (a comment: as much of it as fits)
		m.detail.view.SetYOffset(min(it.line, it.line+it.h-h))
	case it.line >= top+h:
		m.detail.view.SetYOffset(it.line - h + 2)
	}
}

// activateItem runs enter on the selected item.
func (m *Model) activateItem() tea.Cmd {
	it := m.currentItem()
	if it == nil || m.detail.task == nil {
		return nil
	}
	d := m.detail.task
	switch it.kind {
	case itemName, itemNotes:
		return m.editTask(d.GID)
	case itemAssignee:
		return m.openAssigneePicker()
	case itemDue:
		return m.openDuePicker()
	case itemStart:
		return m.openStartPicker(*d)
	case itemSection:
		if it.sub < len(d.Memberships) {
			m.choosing.sectionProject = d.Memberships[it.sub].ProjectGID
		}
		m.openSectionPicker()
		return nil
	case itemLike:
		return m.toggleLike()
	case itemSubtype:
		return m.openSubtypePicker(*d)
	case itemApproval:
		return m.openApprovalPicker(d.TaskSummary)
	case itemCustomStatus:
		return m.openCustomStatusPicker(*d)
	case itemDependency:
		if it.sub < len(d.Dependencies) {
			return m.openDependencyActions(d.TaskSummary, d.Dependencies[it.sub], false)
		}
	case itemDependent:
		if it.sub < len(d.Dependents) {
			return m.openDependencyActions(d.TaskSummary, d.Dependents[it.sub], true)
		}
	case itemAddDependency:
		return m.dependencyTargets(d.TaskSummary, false, "")
	case itemAddDependent:
		return m.dependencyTargets(d.TaskSummary, true, "")
	case itemGitHubField:
		if d.GitHub != nil && it.sub < len(d.GitHub.Fields) {
			return m.editGitHubField([]readmodel.TaskSummary{d.TaskSummary}, d.GitHub.Fields[it.sub], false, 0)
		}
	case itemCustomField:
		if it.sub < len(d.CustomFields) {
			return m.editCustomField(d.TaskSummary, d.CustomFields[it.sub])
		}
	case itemDetachedField: // a value it can no longer have: cleared, once confirmed (it cannot be written again)
		if it.sub < len(d.DetachedFields) {
			m.confirmClearDetached(d.DetachedFields[it.sub])
		}
	case itemFollowers:
		return m.openFollowers()
	case itemProjects:
		return m.openProjects()
	case itemAttachment:
		if it.sub < len(d.Attachments) {
			return m.openAttachmentActions(d.Attachments[it.sub])
		}
	case itemComment:
		if it.sub < len(d.Stories) {
			return m.openCommentActions(d.Stories[it.sub])
		}
	case itemAddAttachment:
		return m.startAttach()
	case itemPull:
		return m.openPullActions(it.sub)
	case itemAddPull:
		m.openPrompt(promptAddPull)
		return m.prompt.input.Focus()
	case itemPullsRemoved:
		return m.openPullsRemoved()
	case itemTags:
		return m.openTagEditor()
	case itemCompleted:
		return m.toggleComplete(d.TaskSummary)
	case itemParent:
		if d.Parent != nil {
			return m.pushDetail(d.Parent.GID)
		}
	case itemSubtask:
		if sub := m.selectedSubtask(); sub != nil {
			return m.pushDetail(sub.GID)
		}
	case itemAddSubtask:
		return m.startSubtask()
	case itemAddComment:
		return m.editComment(d.GID)
	}
	return nil
}

// pushDetail opens another task (a subtask or the parent) inside the detail view.
func (m *Model) pushDetail(gid string) tea.Cmd {
	if len(m.detail.stack) == 0 {
		m.detail.stack = append(m.detail.stack, m.detail.task.GID)
	}
	m.detail.stack = append(m.detail.stack, gid)
	m.detail.cursor = 0
	return tea.Batch(m.loadDetail(gid), m.debounceDetail(gid))
}

// popDetail returns to the previous task in the detail view; false if there is none.
func (m *Model) popDetail() (tea.Cmd, bool) {
	if len(m.detail.stack) < 2 {
		return nil, false
	}
	child := m.detail.stack[len(m.detail.stack)-1]
	m.detail.stack = m.detail.stack[:len(m.detail.stack)-1]
	parent := m.detail.stack[len(m.detail.stack)-1]
	if len(m.detail.stack) == 1 && m.selectedTask() != nil && m.selectedTask().GID == parent {
		m.detail.stack = nil // back at the list selection
	}
	m.detail.returnTo = child
	return m.loadDetail(parent), true
}

// placeCursorAfterLoad restores the cursor when the shown task (re)loads.
func (m *Model) placeCursorAfterLoad(sameTask bool) {
	if m.detail.returnTo != "" { // back from a subtask: select it
		m.refreshDetailView()
		for i, it := range m.detail.items {
			if it.kind == itemSubtask && it.sub < len(m.detail.task.Subtasks) && m.detail.task.Subtasks[it.sub].GID == m.detail.returnTo {
				m.detail.cursor = i
			}
		}
		m.detail.returnTo = ""
		return
	}
	if !sameTask {
		m.detail.cursor = 0
	}
}

func (m *Model) handleDetailKey(key string) tea.Cmd {
	switch key {
	case "j", "down":
		m.moveDetailCursor(1)
	case "k", "up":
		m.moveDetailCursor(-1)
	case "ctrl+d", "pgdown":
		m.detail.view.HalfPageDown()
	case "ctrl+u", "pgup":
		m.detail.view.HalfPageUp()
	case "ctrl+f": // a page (Issue #244); the cursor stays, as with ctrl+d
		m.detail.view.PageDown()
	case "ctrl+b":
		m.detail.view.PageUp()
	case "g", "home":
		m.detail.cursor = 0
		m.refreshDetailView()
		m.detail.view.GotoTop()
	case "G", "end":
		m.detail.cursor = max(0, len(m.detail.items)-1)
		m.refreshDetailView()
		m.detail.view.GotoBottom()
	case "enter", "l", "right":
		return m.activateItem()
	case "h", "left":
		if !m.zoom {
			m.focus = paneList
		}
	}
	return nil
}
