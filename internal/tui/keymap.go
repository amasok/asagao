package tui

import (
	"slices"
	"strings"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/amasok/asagao/internal/domain/capability"
	localgid "github.com/amasok/asagao/internal/domain/gid"
	"github.com/amasok/asagao/internal/domain/plan"
	"github.com/amasok/asagao/internal/i18n"
)

// Keys are organised in three layers:
//
//  1. Movement, the same everywhere: j/k ↑↓, h/l ←→, g/G, ctrl+d/u, enter, esc/backspace, tab.
//  2. A few frequent actions, also the same everywhere: x 完了, a 追加, e 編集, c コメント, / 検索.
//  3. Everything else lives in the space menu (which-key style): press space, see what can
//     be done here, press the key. Most menu items also work directly (their shortcut).
//
// The registry below drives the menu, the help screen (?) and the footer, so what is shown
// is always what works.

type keyCtx int

const (
	ctxSidebar keyCtx = 1 << iota
	ctxList
	ctxBoard
	ctxDetail
	ctxCalendar

	ctxTask = ctxList | ctxBoard | ctxDetail // a task is selected / shown
	ctxAll  = ctxSidebar | ctxTask | ctxCalendar
)

func (m *Model) keyContext() keyCtx {
	switch {
	case m.showing(overlayWaiting): // (its rows: waiting.go)
		return ctxList
	case m.inDetail():
		return ctxDetail
	case m.focus == paneSidebar:
		return ctxSidebar
	case m.boardActive():
		return ctxBoard
	case m.calendarActive():
		return ctxCalendar
	}
	return ctxList
}

type action struct {
	id          string   // name used in config.toml [keys] to rebind the shortcut
	key         string   // key in the space menu ("": not in the menu, only its shortcut)
	shortcut    []string // keys that work directly
	group       string
	label       string
	ctx         keyCtx
	needTask    bool                // needs a selected (or shown) task
	needProject bool                // needs a project to be open
	needInbox   bool                // only in the inbox (notifications)
	plan        string              // a feature the workspace's plan may lack (plan.*): hidden without it
	bulk        bool                // also acts on the marked tasks (bulk.go), so usable with them and no selection
	ready       func(m *Model) bool // offered only when it returns true (nil: always)
	// noTask: needTask's action also offered with no task nor marks when it returns true
	// (its run says in the status line why it does nothing there)
	noTask func(m *Model) bool
	run    func(m *Model) tea.Cmd

	// The keys in each set of keys (verbkeys.go): key, shortcut and group above are those in
	// force. home is the group in classic: what kind of action it is, in both sets.
	classic, verbs keySet
	home           string
}

// The menu's groups: ids, whose names are groupTitle's.
const (
	groupTask    = "task"
	groupView    = "view"
	groupProject = "project"
	groupOther   = "other"
	// groupVerb is of the actions that only open a window of verbs, or move: they go through
	// none of the gates of groupTask, the rows of their windows do (actwindow.go's gate).
	// It is never shown in a menu.
	groupVerb = "verb"
)

var groupOrder = []string{groupTask, groupView, groupProject, groupOther}

// groupTitle is the name of group g in l.
func groupTitle(l i18n.Lang, g string) string {
	switch g {
	case groupTask:
		return tGroupTask.In(l)
	case groupView:
		return tGroupView.In(l)
	case groupProject:
		return tGroupProject.In(l)
	}
	return tGroupOther.In(l)
}

// actions is every action, with the keys of the TUI's set of keys ([ui] keymap).
func (m *Model) actions() []action { return m.actionsFor(m.keymap()) }

// actionTable is every action with its keys in classic (those in verbs: verbHomes).
func (m *Model) actionTable() []action {
	l := m.lang
	return []action{
		// task
		{id: "add_task", key: "a", shortcut: []string{"a"}, group: groupTask, label: tActAddTask.In(l), ctx: ctxAll, run: func(m *Model) tea.Cmd { return m.writeKey("a") }},
		{id: "add_subtask", key: "s", shortcut: []string{"S"}, group: groupTask, label: tActAddSubtask.In(l), ctx: ctxTask, needTask: true, run: (*Model).startSubtask},
		{id: "complete", key: "x", shortcut: []string{"x"}, group: groupTask, label: tActComplete.In(l), ctx: ctxTask, needTask: true, bulk: true, noTask: (*Model).onHeading, run: orMarked((*Model).bulkComplete, func(m *Model) tea.Cmd { return m.writeKey("x") })},
		{id: "edit", key: "e", shortcut: []string{"e"}, group: groupTask, label: tActEdit.In(l), ctx: ctxTask, needTask: true, noTask: (*Model).onHeading, run: func(m *Model) tea.Cmd { return m.writeKey("e") }},
		{id: "due", key: "d", group: groupTask, label: tActDue.In(l), ctx: ctxTask, needTask: true, bulk: true, run: orMarked((*Model).bulkDue, (*Model).openDuePicker)},
		{id: "assignee", key: "u", shortcut: []string{"@"}, group: groupTask, label: tActAssignee.In(l), ctx: ctxTask, needTask: true, bulk: true, run: orMarked(withField(capability.FieldAssignee, (*Model).bulkAssignee), (*Model).openAssigneePicker)},
		{id: "tags", key: "t", group: groupTask, label: tActTags.In(l), ctx: ctxTask, needTask: true, run: (*Model).openTagEditor},
		{id: "manage_tags", key: "y", group: groupTask, label: tActManageTags.In(l), ctx: ctxAll, plan: plan.Tags, run: (*Model).openTagManager},
		{id: "move", key: "m", shortcut: []string{"m"}, group: groupTask, label: m.moveLabel(), ctx: ctxTask, needTask: true, bulk: true, noTask: (*Model).nestedList, run: (*Model).moveOrRegroup},
		{id: "edit_fields", key: "$", group: groupTask, label: tActEditFields.In(l), ctx: ctxTask, needTask: true, bulk: true, run: orMarked(withField(capability.FieldCustomFields, (*Model).bulkEditFields), (*Model).editFields)},
		{id: "append_field", shortcut: []string{"+"}, group: groupTask, label: tActAppendField.In(l), ctx: ctxDetail, needTask: true, run: (*Model).startAppendField},
		{id: "comment", key: "c", shortcut: []string{"c"}, group: groupTask, label: tActComment.In(l), ctx: ctxTask, needTask: true, run: func(m *Model) tea.Cmd { return m.writeKey("c") }},
		{id: "comment_editor", key: "C", shortcut: []string{"C"}, group: groupTask, label: tActCommentEditor.In(l), ctx: ctxTask, needTask: true, run: func(m *Model) tea.Cmd { return m.writeKey("C") }},
		{id: "like", key: "L", group: groupTask, label: tActLike.In(l), ctx: ctxTask, needTask: true, run: (*Model).toggleLike},
		{id: "followers", key: "w", group: groupTask, label: tActFollowers.In(l), ctx: ctxTask, needTask: true, run: (*Model).openFollowers},
		{id: "projects", key: "P", group: groupTask, label: tActProjects.In(l), ctx: ctxTask, needTask: true, run: (*Model).openProjects},
		{id: "duplicate", key: "D", group: groupTask, label: tActDuplicate.In(l), ctx: ctxTask, needTask: true, run: (*Model).startDuplicate},
		{id: "set_parent", key: "p", group: groupTask, label: tActSetParent.In(l), ctx: ctxTask, needTask: true, run: (*Model).openParentPicker},
		{id: "delete_task", key: "Z", group: groupTask, label: tActDeleteTask.In(l), ctx: ctxTask, needTask: true, bulk: m.verbs(), noTask: (*Model).onHeading, run: (*Model).deleteKey},
		// ; : what hangs on the Asana task on this computer (anchor.go)
		{id: "local_thread", key: ";", shortcut: []string{";"}, group: groupTask, label: tActLocalThread.F(l, markLocal), ctx: ctxTask, needTask: true, ready: (*Model).anchorReady, run: (*Model).openAnchorOfTask},
		// ~ (space ^): a local task (or, in the sidebar, project) goes to Asana; an Asana
		// task comes to the desk. ready keeps the two apart (desksend.go). Not u: space u is
		// the assignee, and "x / space x" are the same (Issue #232).
		{id: "send_to_asana", key: "^", shortcut: []string{"~"}, group: groupTask, label: tActSendToAsana.In(l), ctx: ctxTask | ctxSidebar, ready: (*Model).deskReadyToSend, run: (*Model).startDeskSend},
		{id: "copy_to_local", key: "^", shortcut: []string{"~"}, group: groupTask, label: tActCopyToLocal.In(l), ctx: ctxTask, needTask: true, ready: (*Model).deskReadyToCopy, run: (*Model).startDeskCopy},
		// . : ask the agent of [agent] about the task (ask.go)
		{id: "ask_agent", key: ".", group: groupTask, label: tActAskAgent.In(l), ctx: ctxTask | ctxSidebar, needTask: true, bulk: m.verbs(), noTask: (*Model).askWithoutTask, ready: (*Model).askReady, run: (*Model).startAskPrompt},
		{id: "time", key: "h", group: groupTask, label: tActTime.In(l), ctx: ctxTask, needTask: true, plan: plan.TimeTracking, run: (*Model).openTimeEntries},
		{id: "attach", key: "A", group: groupTask, label: tActAttach.In(l), ctx: ctxTask, needTask: true, run: (*Model).startAttach},
		{id: "images", key: "i", shortcut: []string{"i"}, group: groupTask, label: tActImages.In(l), ctx: ctxTask, needTask: true, run: (*Model).viewImages},
		{id: "browser", key: "o", shortcut: []string{"o"}, group: groupTask, label: tActBrowser.In(l), ctx: ctxTask, needTask: true, run: (*Model).openInBrowser},
		// : (y directly): copy the task's (in the sidebar, the project's) URL, link or gid (copy.go, Issue #287)
		{id: "copy_link", key: ":", shortcut: []string{"y"}, group: groupTask, label: tActCopy.In(l), ctx: ctxTask | ctxSidebar, needTask: true, noTask: (*Model).copyReadyInSidebar, ready: (*Model).copyReady, run: (*Model).openCopyMenu},
		// view
		{id: "filter", key: "f", shortcut: []string{"f"}, group: groupView, label: tActFilter.In(l), ctx: ctxAll, run: openFilter(seeStatus, (*Model).openFilterPicker)},
		{id: "tag_filter", key: "T", shortcut: []string{"T"}, group: groupView, label: tActTagFilter.In(l), ctx: ctxAll, run: openFilter(seeTags, (*Model).openTagPicker)},
		{id: "search_asana", key: "g", group: groupView, label: tActSearchAsana.In(l), ctx: ctxAll, run: (*Model).searchAsana},
		{id: "saved_search", key: "/", group: groupView, label: tActSavedSearch.In(l), ctx: ctxAll, run: openFilter(seeSaved, (*Model).openSavedSearchPicker)},
		{id: "field_filter", key: "F", group: groupView, label: tActFieldFilter.In(l), ctx: ctxAll, run: openFilter(seeFields, (*Model).openFieldFilterPicker)},
		{id: "assignee_filter", key: "%", group: groupView, label: tActAssigneeFilter.In(l), ctx: ctxAll, run: openFilter(seePeople, (*Model).openAssigneeFilterPicker)},
		{id: "view", key: "v", shortcut: []string{"v"}, group: groupView, label: tActView.In(l), ctx: ctxList | ctxBoard | ctxCalendar, run: func(m *Model) tea.Cmd { return m.viewKey("v") }},
		{id: "zoom", key: "z", shortcut: []string{"z"}, group: groupView, label: tActZoom.In(l), ctx: ctxTask, needTask: true, run: func(m *Model) tea.Cmd { return m.viewKey("z") }},
		// ` : the project's named views (views.go, Issue #242); 1〜9 switch to one (handleKey)
		{id: "views", key: "`", shortcut: []string{"`"}, group: groupView, label: tActViews.In(l), ctx: ctxList | ctxBoard | ctxCalendar | ctxSidebar, needProject: true, ready: (*Model).viewsReady, run: inWindow(func(m *Model) tea.Cmd { return m.openShow(showViews) }, (*Model).openViewPicker)},
		{id: "group_by", key: "|", shortcut: []string{"|"}, group: groupView, label: tActGroupBy.In(l), ctx: ctxList | ctxBoard, needProject: true, run: (*Model).openGroupByPicker},
		// ' : framed cards or one line on the board (boardcard.go, Issue #259)
		{id: "board_cards", key: "'", shortcut: []string{"'"}, group: groupView, label: tActBoardCards.In(l), ctx: ctxBoard, run: (*Model).toggleBoardCards},
		// ' : two lines or one line per task in the list (view.go listLines, Issue #290)
		{id: "list_lines", key: "'", shortcut: []string{"'"}, group: groupView, label: tActListLines.In(l), ctx: ctxList, run: (*Model).toggleListLines},
		{id: "card_fields", key: `"`, shortcut: []string{`"`}, group: groupView, label: tActCardFields.In(l), ctx: ctxList | ctxBoard, needProject: true, run: inWindow((*Model).openShowFields, (*Model).openCardFields)},
		{id: "collapse", key: "-", shortcut: []string{"-"}, group: groupView, label: tActCollapse.In(l), ctx: ctxList, run: (*Model).toggleGroup},
		{id: "collapse_all", key: "_", shortcut: []string{"_"}, group: groupView, label: tActCollapseAll.In(l), ctx: ctxList, run: func(m *Model) tea.Cmd { return m.setAllGroups(true) }},
		{id: "expand_all", key: "+", shortcut: []string{"+", "="}, group: groupView, label: tActExpandAll.In(l), ctx: ctxList, run: func(m *Model) tea.Cmd { return m.setAllGroups(false) }},
		{id: "sidebar", key: "b", shortcut: []string{"b"}, group: groupView, label: tActSidebar.In(l), ctx: ctxAll, run: func(m *Model) tea.Cmd { return m.layoutKey("b") }},
		{id: "wider", key: ">", shortcut: []string{">"}, group: groupView, label: tActWider.In(l), ctx: ctxAll, ready: (*Model).detailWidthKeys, run: func(m *Model) tea.Cmd { return m.layoutKey(">") }},
		{id: "narrower", key: "<", shortcut: []string{"<"}, group: groupView, label: tActNarrower.In(l), ctx: ctxAll, ready: (*Model).detailWidthKeys, run: func(m *Model) tea.Cmd { return m.layoutKey("<") }},
		// ¥ too: the JIS keyboard's ¥ key sends ¥ (\ is option+¥); runMenuKey reads ¥ as \
		{id: "hide_detail", key: "\\", shortcut: []string{"\\", "¥"}, group: groupView, label: tActHideDetail.In(l), ctx: ctxSidebar | ctxList | ctxDetail, ready: (*Model).detailPaneToggleable, run: func(m *Model) tea.Cmd { return m.layoutKey("\\") }},
		// Z : the list alone on the whole screen, not remembered (layout.go, Issue #306); not
		// in the menu, where Z deletes
		{id: "list_zoom", shortcut: []string{"Z"}, group: groupView, label: tActListZoom.In(l), ctx: ctxSidebar | ctxList | ctxBoard | ctxCalendar | ctxDetail, ready: func(m *Model) bool { return !m.zoom }, run: (*Model).toggleListZoom},
		{id: "mark", key: "V", shortcut: []string{"V"}, group: groupView, label: tActMark.In(l), ctx: ctxList, run: (*Model).toggleMark},
		{id: "mark_down", shortcut: []string{"J", "shift+down"}, group: groupView, label: tActMarkDown.In(l), ctx: ctxList, run: func(m *Model) tea.Cmd { return m.markStep(+1) }},
		{id: "mark_up", shortcut: []string{"K", "shift+up"}, group: groupView, label: tActMarkUp.In(l), ctx: ctxList, run: func(m *Model) tea.Cmd { return m.markStep(-1) }},
		{id: "mark_group", key: "&", shortcut: []string{"ctrl+v"}, group: groupView, label: tActMarkGroup.In(l), ctx: ctxList, run: (*Model).toggleMarkGroup},
		{id: "mark_all", key: "*", shortcut: []string{"*"}, group: groupView, label: tActMarkAll.In(l), ctx: ctxList, run: (*Model).toggleMarkAll},
		{id: "inbox_read", key: "R", shortcut: []string{"R"}, group: groupView, label: tActInboxRead.In(l), ctx: ctxList, needInbox: true, run: (*Model).toggleNotificationRead},
		{id: "inbox_read_all", key: "Y", group: groupView, label: tActInboxReadAll.In(l), ctx: ctxList, needInbox: true, run: (*Model).markAllNotificationsRead},
		// project
		{id: "rename_section", key: "E", shortcut: []string{"E"}, group: groupProject, label: tActRenameSection.In(l), ctx: ctxList | ctxBoard | ctxDetail, run: (*Model).startRenameSection},
		{id: "new_section", key: "n", group: groupProject, label: tActNewSection.In(l), ctx: ctxList | ctxBoard, needProject: true, plan: plan.Sections, run: (*Model).startNewSection},
		{id: "section_up", key: "K", group: groupProject, label: tActSectionUp.In(l), ctx: ctxList | ctxBoard, needProject: true, plan: plan.Sections, run: func(m *Model) tea.Cmd { return m.moveSection(-1) }},
		{id: "section_down", key: "J", group: groupProject, label: tActSectionDown.In(l), ctx: ctxList | ctxBoard, needProject: true, plan: plan.Sections, run: func(m *Model) tea.Cmd { return m.moveSection(+1) }},
		{id: "delete_section", key: "H", group: groupProject, label: tActDeleteSection.In(l), ctx: ctxList | ctxBoard, needProject: true, plan: plan.Sections, run: (*Model).confirmDeleteSection},
		{id: "new_project", key: "N", group: groupProject, label: m.newProjectLabel(), ctx: ctxAll, run: (*Model).startNewProject},
		{id: "delete_anchored", key: "Z", group: groupOther, label: tActDeleteAnchored.F(l, markLocal), ctx: ctxList, ready: func(m *Model) bool { return m.selectedAnchorRow() != nil }, run: (*Model).confirmDeleteAnchored},
		{id: "delete_local_project", key: "Z", group: groupProject, label: tActDeleteLocalProject.In(l), ctx: ctxSidebar, ready: func(m *Model) bool { return m.currentScope().local }, run: (*Model).deleteLocalProject},
		{id: "task_from_template", key: "G", group: groupProject, label: tActTaskFromTemplate.In(l), ctx: ctxList | ctxBoard, needProject: true, ready: (*Model).hasTaskTemplates, run: (*Model).startTaskFromTemplate},
		{id: "project_from_template", key: "B", group: groupProject, label: tActProjectFromTemplate.In(l), ctx: ctxAll, plan: plan.ProjectTemplates, ready: (*Model).hasProjectTemplates, run: (*Model).startProjectFromTemplate},
		{id: "duplicate_project", key: "S", group: groupProject, label: tActDuplicateProject.In(l), ctx: ctxAll, needProject: true, run: (*Model).startDuplicateProject},
		{id: "overview", key: "O", group: groupProject, label: tActOverview.In(l), ctx: ctxAll, needProject: true, run: (*Model).openOverview},
		{id: "statuses", key: "U", group: groupProject, label: tActStatuses.In(l), ctx: ctxAll, needProject: true, run: (*Model).openStatuses},
		{id: "write_status", key: "W", group: groupProject, label: tActWriteStatus.In(l), ctx: ctxAll, needProject: true, run: (*Model).writeStatus},
		{id: "project_fields", key: "#", group: groupProject, label: tActProjectFields.In(l), ctx: ctxAll, needProject: true, plan: plan.CustomFields, run: (*Model).openProjectFields},
		{id: "members", key: "M", group: groupProject, label: tActMembers.In(l), ctx: ctxAll, needProject: true, run: (*Model).openMembers},
		{id: "goals", key: "Q", group: groupProject, label: tActGoals.In(l), ctx: ctxAll, plan: plan.Goals, run: (*Model).openGoals},
		{id: "portfolios", key: "l", group: groupProject, label: tActPortfolios.In(l), ctx: ctxAll, plan: plan.Portfolios, run: (*Model).openPortfolios},
		{id: "archive", key: "X", group: groupProject, label: m.archiveLabel(), ctx: ctxAll, needProject: true, run: (*Model).confirmArchive},
		// other
		{id: "sync", key: "r", shortcut: []string{"r"}, group: groupOther, label: tActSync.In(l), ctx: ctxAll, run: (*Model).syncNow},
		{id: "reset", key: "I", group: groupOther, label: tActReset.In(l), ctx: ctxAll, run: (*Model).startReset},
		{id: "outbox", key: "!", shortcut: []string{"!"}, group: groupOther, label: tActOutbox.In(l), ctx: ctxAll, run: func(m *Model) tea.Cmd { return m.writeKey("!") }},
		// ctrl+o: the place another process handed the TUI (arrive.go, Issue #297; taken in
		// Update before the other keys, while nothing is being written)
		{id: "open_arrived", shortcut: []string{"ctrl+o"}, group: groupOther, label: tActOpenArrived.In(l), ctx: ctxAll, run: (*Model).openHeld},
		// , : the conversations with the agent kept on this computer (chatlist.go, Issue #262)
		{id: "agent_chats", key: ",", group: groupOther, label: tActAgentChats.In(l), ctx: ctxAll, run: func(m *Model) tea.Cmd { return m.openChatList("", false) }},
		{id: "help", key: "?", group: groupOther, label: tActHelp.In(l), ctx: ctxAll, run: func(m *Model) tea.Cmd { m.openHelp(); return nil }},
		{id: "quit", key: "q", group: groupOther, label: tActQuit.In(l), ctx: ctxAll, run: func(*Model) tea.Cmd { return tea.Quit }},
		// in the space window of verbs; classic has them elsewhere (the sidebar, the detail's
		// rows, the outbox overlay), so no key there (one can be given in [keys])
		{id: "key_settings", group: groupOther, label: tActKeySettings.In(l), ctx: ctxAll, run: (*Model).openKeySettings},
		{id: "passkeys", group: groupOther, label: tActPasskeys.In(l), ctx: ctxAll, run: (*Model).openPasskeys},
		{id: "link_pull", group: groupTask, label: tActLinkPull.In(l), ctx: ctxTask, needTask: true, ready: (*Model).linkPullReady, run: (*Model).startLinkPull},
		{id: "local_activity", group: groupOther, label: deskActivity(l), ctx: ctxAll, ready: func(m *Model) bool { return m.scopeIndex(scopeDeskActivity) >= 0 }, run: func(m *Model) tea.Cmd { return m.goScope(scopeDeskActivity) }},
		{id: "local_progress", group: groupOther, label: markLocal + " " + tAnchorProgress.In(l), ctx: ctxAll, ready: (*Model).hasProgress, run: (*Model).goProgress},
		// the windows of verbs (actwindow.go) and the headings (headings.go)
		{id: "change", group: groupVerb, label: tActChange.In(l), ctx: ctxTask, needTask: true, bulk: true, run: func(m *Model) tea.Cmd { return m.openAct(windowSet) }},
		{id: "move_to", group: groupVerb, label: tActMoveTo.In(l), ctx: ctxTask | ctxSidebar | ctxCalendar, needTask: true, bulk: true, noTask: (*Model).moveToWithoutTask, run: (*Model).openMoveTo},
		{id: "open_out", group: groupVerb, label: tActOpenOut.In(l), ctx: ctxTask | ctxSidebar, needTask: true, bulk: true, noTask: (*Model).copyReadyInSidebar, run: (*Model).openOut},
		{id: "narrow", group: groupVerb, label: tActNarrow.In(l), ctx: ctxAll, run: func(m *Model) tea.Cmd { return m.openFilterWindow(seeStatus) }},
		{id: "show_as", group: groupVerb, label: tActShow.In(l), ctx: ctxAll, run: func(m *Model) tea.Cmd { return m.openShow("") }},
		{id: "write_project", group: groupVerb, label: tActWriteProject.In(l), ctx: ctxSidebar, needProject: true, run: (*Model).openWriteProject},
		{id: "group_prev", group: groupVerb, label: tActGroupPrev.In(l), ctx: ctxList, ready: (*Model).headingsReady, run: func(m *Model) tea.Cmd { return m.jumpHeading(-1) }},
		{id: "group_next", group: groupVerb, label: tActGroupNext.In(l), ctx: ctxList, ready: (*Model).headingsReady, run: func(m *Model) tea.Cmd { return m.jumpHeading(1) }},
	}
}

// withBindings applies the user's [keys] overrides to the shortcuts.
func (m *Model) withBindings(actions []action) []action {
	for i, a := range actions {
		if keys, ok := m.deps.KeyBindings[a.id]; ok {
			actions[i].shortcut = keys
		}
	}
	if m.verbs() {
		return m.yieldDefaults(actions)
	}
	// Keys that came later with an action: one who had already bound the key to another
	// action keeps it there, and the action loses its default key (unless it is rebound
	// itself). y came with copy_link (Issue #287), Z with list_zoom (Issue #306).
	for _, late := range lateDefaultKeys {
		if _, ok := m.deps.KeyBindings[late.id]; ok || !m.boundElsewhere(late.id, late.key) {
			continue
		}
		for i, a := range actions {
			if a.id == late.id {
				actions[i].shortcut = slices.DeleteFunc(slices.Clone(a.shortcut), func(k string) bool { return k == late.key })
			}
		}
	}
	return actions
}

// lateDefaultKeys are the default keys of classic added after [keys] could already bind them
// elsewhere (verbs does the same with every default key, yieldDefaults).
var lateDefaultKeys = []struct{ id, key string }{{"copy_link", "y"}, {"list_zoom", "Z"}}

// boundElsewhere reports whether the user's [keys] bind key to an action but id.
func (m *Model) boundElsewhere(id, key string) bool {
	for other, keys := range m.deps.KeyBindings {
		if other != id && slices.Contains(keys, key) {
			return true
		}
	}
	return false
}

// ActionIDs lists the names that can be used in config.toml [keys].
func ActionIDs() []string {
	var ids []string
	for _, a := range (&Model{}).actions() {
		ids = append(ids, a.id)
	}
	return ids
}

// ActionKeys are the default keys of an action in both sets of keys, as they are pressed
// ("x", "space d"; "space /": only found by its name).
type ActionKeys struct{ ID, Verbs, Classic string }

// DefaultKeys lists every action (ActionIDs) with its default keys, for asagao keys.
func DefaultKeys() []ActionKeys {
	keys := func(id string, k keySet, verbs bool) string {
		switch id { // (their direct keys are fixed: handleKey)
		case "help":
			return "?"
		case "quit":
			return "q"
		}
		a := action{id: id, shortcut: k.direct, group: k.group, key: k.menu}
		if len(a.shortcut) > 0 {
			return strings.Join(a.shortcut, " ")
		}
		if a.key == "" && !verbs {
			return "-"
		}
		return a.menuPath(verbs)
	}
	var out []ActionKeys
	for _, a := range (&Model{}).actions() {
		out = append(out, ActionKeys{ID: a.id, Verbs: keys(a.id, a.verbs, true), Classic: keys(a.id, a.classic, false)})
	}
	return out
}

// keysShared are the actions that share their keys on purpose: ready offers one of them
// at a time (send_to_asana for a local task, copy_to_local for an Asana one; delete_anchored
// in 進み具合 and 見つからない, where no row is a task to delete).
var keysShared = [][2]string{{"send_to_asana", "copy_to_local"}, {"delete_task", "delete_anchored"}}

func sharesKeys(a, b string) bool {
	return slices.Contains(keysShared, [2]string{a, b}) || slices.Contains(keysShared, [2]string{b, a})
}

// KeyConflicts says which of the user's [keys] (bindings) make an action answer the same
// key of keymap as another that may be offered at the same place, in l: "[keys] complete
// and due have the same key "d" …". The default keys have none; only the pairs with an
// action bindings rebinds are told.
func KeyConflicts(l i18n.Lang, keymap string, bindings map[string][]string) []string {
	m := &Model{deps: Deps{KeyBindings: bindings, Keymap: keymap}, lang: l}
	acts := m.withBindings(m.actions())
	var out []string
	for i, a := range acts {
		for _, b := range acts[i+1:] {
			_, ra := bindings[a.id]
			_, rb := bindings[b.id]
			if (!ra && !rb) || a.ctx&b.ctx == 0 || a.needInbox != b.needInbox || sharesKeys(a.id, b.id) {
				continue
			}
			for _, k := range a.shortcut {
				if slices.Contains(b.shortcut, k) {
					out = append(out, tKeyConflict.F(l, a.id, b.id, k, a.id))
				}
			}
		}
	}
	return out
}

// available returns the actions usable right now, in menu order.
func (m *Model) available() []action {
	ctx := m.keyContext()
	hasTask := m.actionTask() != nil
	hasMarked := len(m.markedTasks()) > 0
	activity := m.deskListActions()
	local := m.localFocused()
	var out []action
	for _, a := range m.withBindings(m.actions()) {
		if local && localVerbs[a.id] { // (what the ⌂ tab has selected: localVerb)
			out = append(out, a)
			continue
		}
		if activity && !deskActivityAction(a) && !m.anchorListAction(a) {
			continue
		}
		if a.ctx&ctx == 0 || (a.needTask && !hasTask && !(a.bulk && hasMarked) && !(a.noTask != nil && a.noTask(m))) || (a.needProject && m.currentProject() == "") ||
			(a.needInbox && m.currentScope().kind != scopeInbox) || (a.plan != "" && !m.planOK(a.plan)) ||
			(a.ready != nil && !a.ready(m)) || m.deskHides(a, hasMarked) || m.githubHides(a, hasMarked) || m.linkHides(a) || m.inboxHides(a) {
			continue
		}
		out = append(out, a)
	}
	return out
}

// deskListActions reports whether only what suits a list of the desk (手元の動き, 進み具合, …)
// is offered. In verbs a task opened from one is a task like the others.
func (m *Model) deskListActions() bool {
	return m.currentScope().kind.deskList() && !(m.verbs() && m.inDetail())
}

// deskActivityAction reports whether a is offered in 手元の動き (desk.go): no task's
// operation (x, a, …), nothing that narrows or arranges a list of tasks; the rest
// (the layout, sync, the outbox, help, what works anywhere in the project group) stays.
func deskActivityAction(a action) bool {
	if a.id == "show_as" { // (the panes: its layouts say they are not for this list)
		return true
	}
	switch a.home {
	case groupTask:
		return false
	case groupView:
		switch a.id {
		case "sidebar", "wider", "narrower", "hide_detail", "list_zoom":
			return true
		}
		return false
	}
	return !a.needProject && !a.needTask
}

// runShortcut runs the action bound directly to key in this context, if any.
func (m *Model) runShortcut(key string) (tea.Cmd, bool) {
	offered := m.available()
	if m.verbs() { // what the user's [keys] bind first (design.md 3.1)
		slices.SortStableFunc(offered, func(a, b action) int {
			_, ba := m.deps.KeyBindings[a.id]
			_, bb := m.deps.KeyBindings[b.id]
			return btoi(bb) - btoi(ba)
		})
	}
	for _, a := range offered {
		if slices.Contains(a.shortcut, key) {
			return m.runAction(a), true
		}
	}
	if cmd, ok := m.activityKey(key); ok { // (activityverbs.go)
		return cmd, true
	}
	if msg := m.inboxHiddenKey(key); msg != "" { // the task's, not the notification's (inboxverbs.go)
		m.status = msg
		return nil, true
	}
	if msg := m.linkHiddenKey(key); msg != "" { // a reference not found (Issue #313)
		m.status = msg
		return nil, true
	}
	if msg := m.deskHiddenKey(key); msg != "" { // not for a local task: say why, change nothing
		m.status = msg
		return nil, true
	}
	if msg := m.githubHiddenKey(key, false); msg != "" { // GitHub's things are only read
		m.status = msg
		return nil, true
	}
	if msg := m.verbElsewhere(key); msg != "" { // a verb with nothing to act on (headings.go)
		m.status = msg
		return nil, true
	}
	if msg := m.movedKey(key); msg != "" { // a key of classic that verbs moved (verbkeys.go)
		m.status = msg
		return nil, true
	}
	return nil, false
}

// runAction runs a, one of those available, unless the task is being sent to Asana.
func (m *Model) runAction(a action) tea.Cmd {
	if m.headingLost(a.id) { // (meant for the heading that has just gone)
		return nil
	}
	if cmd, ok := m.headingVerb(a.id); ok {
		return cmd
	}
	if cmd, ok := m.localVerb(a.id); ok { // (never the Asana task under it: anchor.go)
		return cmd
	}
	if cmd, ok := m.tabVerb(a.id); ok { // (detailtabs.go)
		return cmd
	}
	if m.deskSendingRefuses(a) {
		return nil
	}
	m.bulkDeskSkipped = 0
	if a.id == "add_task" && m.verbs() && m.keyContext() == ctxSidebar { // (what the sidebar lists)
		return m.startNewProject()
	}
	return a.run(m)
}

// runMenuKey runs the menu entry for key (after space).
func (m *Model) runMenuKey(key string) tea.Cmd {
	if key == "esc" || key == "space" {
		return nil
	}
	if key == "¥" { // the JIS keyboard's ¥ key (hide_detail's \)
		key = "\\"
	}
	for _, a := range m.available() {
		if a.key == key {
			return m.runAction(a)
		}
	}
	if msg := m.githubHiddenKey(key, true); msg != "" {
		m.status = msg
		return nil
	}
	m.status = tKeyNotHere.F(m.lang, key)
	return nil
}

func (m *Model) openInBrowser() tea.Cmd {
	t := m.actionTask()
	if t == nil {
		return nil
	}
	if localgid.IsLocal(t.GID) {
		m.status = tNotSentYet.In(m.lang)
		return nil
	}
	return m.openURL(t.PermalinkURL)
}

func (m *Model) syncNow() tea.Cmd {
	if m.syncState.running {
		m.status = tSyncRunning.In(m.lang)
		return nil
	}
	m.status = tSyncStarting.In(m.lang)
	return m.startSyncAsked(true)
}

// --- rendering ---

// menuLine is one line of the menu: a group title, an entry, or the blank between groups.
type menuLine struct {
	text  string
	title bool
}

// menuPages lays out the which-key style menu: the actions available here, grouped, in
// as many columns as it takes to be at most maxH lines high (labels are cut to fit the
// columns when it has to be narrow). When even the narrowest columns are too high, the
// menu is split into pages, turned with the menuNext/menuPrev keys, so every entry can be
// seen on a short screen too; the pages keep the labels whole (#184: the English ones
// are longer), with as many columns on a page as fit.
func (m *Model) menuPages(w, maxH int) [][]string {
	maxH = max(1, maxH)
	groups := map[string][]action{}
	for _, a := range m.available() {
		if a.key != "" {
			groups[a.group] = append(groups[a.group], a)
		}
	}
	var lines []menuLine
	for _, g := range groupOrder {
		if len(groups[g]) == 0 {
			continue
		}
		if len(lines) > 0 {
			lines = append(lines, menuLine{})
		}
		lines = append(lines, menuLine{text: m.st.paneTitle.Render(groupTitle(m.lang, g)), title: true})
		for _, a := range groups[g] {
			lines = append(lines, menuLine{text: m.st.footerKey.Render(padRight(a.key, 2)) + " " + a.label})
		}
	}
	if len(lines) == 0 {
		return [][]string{nil}
	}
	inner := w - 4
	widest := 0
	for _, l := range lines {
		widest = max(widest, ansi.StringWidth(l.text))
	}
	// as many columns as fit at full width, more (narrower) when still too high
	n := max(1, min(len(lines), (inner+menuGap)/(widest+menuGap)))
	for (len(lines)+n-1)/n > maxH && (inner-menuGap*n)/(n+1) >= menuMinWidth {
		n++
	}
	cw := max(1, min(widest, (inner-menuGap*(n-1))/n))
	// the lowest columns that hold everything in n of them; maxH (and pages) when none do
	h := min(maxH, (len(lines)+n-1)/n)
	cols := flowMenu(lines, h)
	for len(cols) > n && h < maxH {
		h++
		cols = flowMenu(lines, h)
	}
	if len(cols) > n && cw < widest {
		// Pages are needed even with the labels cut: keep them whole and fill the pages
		// with as many columns, each as wide as its own lines, as fit.
		return packMenuPages(flowMenu(lines, maxH), maxH, inner)
	}
	widths := make([]int, len(cols))
	for i := range widths {
		widths[i] = cw
	}
	var pages [][]string
	for len(cols) > 0 {
		k := min(n, len(cols))
		pages = append(pages, joinMenuColumns(cols[:k], h, widths[:k]))
		cols, widths = cols[k:], widths[k:]
	}
	return pages
}

// packMenuPages lays columns h high on pages inner wide: each column as wide as its
// widest line (cut only when wider than the page), as many on a page as fit.
func packMenuPages(cols [][]menuLine, h, inner int) [][]string {
	var pages [][]string
	for len(cols) > 0 {
		var widths []int
		used := 0
		for len(widths) < len(cols) {
			w := 0
			for _, l := range cols[len(widths)] {
				w = max(w, ansi.StringWidth(l.text))
			}
			w = max(1, min(w, inner))
			if len(widths) > 0 && used+menuGap+w > inner {
				break
			}
			if len(widths) > 0 {
				used += menuGap
			}
			used += w
			widths = append(widths, w)
		}
		k := len(widths)
		pages = append(pages, joinMenuColumns(cols[:k], h, widths))
		cols = cols[k:]
	}
	return pages
}

// flowMenu pours the menu lines into columns at most h high. A column does not start
// with the blank between groups nor end with a group's title.
func flowMenu(lines []menuLine, h int) [][]menuLine {
	var cols [][]menuLine
	for i := 0; i < len(lines); {
		if lines[i].text == "" {
			i++
			continue
		}
		end := min(len(lines), i+h)
		if end < len(lines) && end-1 > i && lines[end-1].title {
			end--
		}
		cols = append(cols, lines[i:end])
		i = end
	}
	return cols
}

// joinMenuColumns draws columns of the widths side by side, h lines high.
func joinMenuColumns(cols [][]menuLine, h int, widths []int) []string {
	out := make([]string, h)
	for c, col := range cols {
		for r := range h {
			cell := ""
			if r < len(col) {
				cell = ansi.Truncate(col[r].text, widths[c], "…")
			}
			if c < len(cols)-1 {
				cell = padRight(cell, widths[c]) + strings.Repeat(" ", menuGap)
			}
			out[r] += cell
		}
	}
	return out
}

// menuLayout lays the menu out for the screen: below the task list when it fits there on
// one page, otherwise alone in the body (the list would show only its title anyway), in
// pages when it needs them.
func (m *Model) menuLayout() (pages [][]string, alone bool) {
	bodyH := max(3, m.height-m.headerHeight()-1)
	if bodyH-6 >= menuMinLines { // the pane's border and title, and some of the body
		if pages := m.menuPages(m.width, bodyH-6); len(pages) == 1 {
			return pages, false
		}
	}
	return m.menuPages(m.width, bodyH-3), true
}

// currentMenuPage returns the lines of the menu page shown, its number, the count of
// pages and whether the menu takes the whole body (menuLayout).
func (m *Model) currentMenuPage() (lines []string, page, count int, alone bool) {
	pages, alone := m.menuLayout()
	p := min(max(0, m.menuPage), len(pages)-1)
	return pages[p], p, len(pages), alone
}

// turnMenuPage moves to the next (+1) or previous (-1) page of the menu, round.
func (m *Model) turnMenuPage(d int) {
	_, p, n, _ := m.currentMenuPage()
	m.menuPage = ((p+d)%n + n) % n
}

// menuNext and menuPrev turn the menu's pages; none of them is a menu key.
var (
	menuNext = []string{"tab", "j", "down", "pgdown", "ctrl+d", "ctrl+f"}
	menuPrev = []string{"shift+tab", "k", "up", "pgup", "ctrl+u", "ctrl+b"}
)

// menuGap is the space between the menu's columns; menuMinWidth the narrowest column;
// menuMinLines the fewest lines the menu gets beside the task list.
const (
	menuGap      = 3
	menuMinWidth = 18
	menuMinLines = 4
)

// layoutColumns places columns side by side, wrapping to more rows of columns when narrow.
func layoutColumns(cols [][]string, w int) []string {
	var out []string
	for len(cols) > 0 {
		used, n := 0, 0
		var widths []int
		for n < len(cols) {
			cw := 0
			for _, l := range cols[n] {
				cw = max(cw, ansi.StringWidth(l))
			}
			if n > 0 && used+cw+3 > w {
				break
			}
			widths = append(widths, cw)
			used += cw + 3
			n++
		}
		height := 0
		for _, c := range cols[:n] {
			height = max(height, len(c))
		}
		for r := range height {
			var b strings.Builder
			for i, c := range cols[:n] {
				cell := ""
				if r < len(c) {
					cell = c[r]
				}
				if i < n-1 {
					cell = padRight(cell, widths[i]) + "   "
				}
				b.WriteString(cell)
			}
			out = append(out, b.String())
		}
		cols = cols[n:]
		if len(cols) > 0 {
			out = append(out, "")
		}
	}
	return out
}

// navHelp describes movement keys for the current context.
func (m *Model) navHelp() [][2]string {
	rows := m.contextNavHelp()
	switch m.keyContext() {
	case ctxList, ctxBoard, ctxCalendar: // the project's named views (views.go)
		if m.viewsReady() {
			rows = append(rows, [2]string{tNavViewsKeys.In(m.lang), tNavViews.In(m.lang)})
		}
	}
	return rows
}

// contextNavHelp is navHelp without the keys of the named views.
func (m *Model) contextNavHelp() [][2]string {
	l := m.lang
	// ctrl+ is written on both keys: "ctrl+f / b" reads as b alone (the sidebar's key)
	page := [2]string{"ctrl+f / ctrl+b", tNavPage.In(l)}
	half := [2]string{"ctrl+d / ctrl+u", tNavHalfPage.In(l)}
	group := [2]string{"( / )", tNavGroup.In(l)}
	switch m.keyContext() {
	case ctxDetail:
		return [][2]string{{"[ / ]", tNavDetailTab.In(l)}, {"j / k", tNavDetailMove.In(l)}, {"enter", tNavDetailEnter.In(l)}, page,
			{"ctrl+d / ctrl+u", tNavScroll.In(l)}, {"backspace", tNavBackParent.In(l)}, {"esc / q", tNavCloseDetail.In(l)}}
	case ctxBoard:
		return [][2]string{{"h / l", tNavColumn.In(l)}, {"0 / $", tNavEndColumn.In(l)}, {"j / k", tNavCard.In(l)}, page, half,
			{"H / L", tNavCardMove.In(l)}, {"{ / }", tNavColumnWidth.In(l)}, {"'", tNavBoardCards.In(l)}, {`"`, tNavCardFields.In(l)}, {"enter", tNavOpenDetail.In(l)}}
	case ctxSidebar:
		return [][2]string{{"j / k", tNavChooseProject.In(l)}, page, half, {"enter / l", tNavToList.In(l)}}
	case ctxCalendar:
		return [][2]string{{"h / l", tNavDay.In(l)}, {"j / k", tNavWeek.In(l)}, {"n / p", tNavMonth.In(l)}, {".", tNavToday.In(l)},
			{"enter", tNavDayTasks.In(l)}, {"a", tNavDayAdd.In(l)}}
	}
	if m.timelineActive() {
		// 前 / 後 / 待 are the timeline's marks as it draws them (timeline.go)
		return [][2]string{{"j / k", tNavTask.In(l)}, page, half, group, {"l / →", tNavTimelineOpen.In(l)}, {"h / ←", tNavClose.In(l)},
			{"[ / ]", tNavWeekShift.In(l)}, {"{ / }", tNavDayWidth.In(l)}, {".", tNavBackToday.In(l)}, {"enter", tNavOpenDetail.In(l)},
			{tTlBothMarks.In(l), tNavDepBefore.In(l)}, {tTlWaiting.In(l), tNavDepWaiting.In(l)}}
	}
	return [][2]string{{"j / k", tNavTask.In(l)}, {"l / →", tNavOpenSubtasks.In(l)}, {"h / ←", tNavClose.In(l)},
		{"enter", tNavOpenDetail.In(l)}, {"g / G", tNavFirstLast.In(l)}, page, half, group, {`"`, tNavCardFields.In(l)}, {"tab", tNavSwitchPane.In(l)}}
}

// keyClearSearch takes the search (/) off the list (back, model.go), after the marks if
// there are some; an empty list says so.
const keyClearSearch = "esc"

// footerCommon are the hints that end the footer (renderFooter keeps them when it has to
// leave hints out).
func (m *Model) footerCommon() [][2]string {
	return [][2]string{{"space", tFootMenu.In(m.lang)}, {"?", tFootHelp.In(m.lang)}}
}

// footerHints are the few keys shown at the bottom for the current context.
func (m *Model) footerHints() [][2]string {
	l := m.lang
	common := m.footerCommon()
	if m.overlay == overlayNone && m.localFocused() {
		return m.anchorFooter()
	}
	if m.showing(overlayAsk) { // the agent's answer: only its keys work (ask.go, #185)
		return m.askFooter()
	}
	if m.showing(overlayChatList) { // the conversations: only the list's keys work (chatlist.go)
		return m.chatListFooter()
	}
	if m.showing(overlayProposals) { // the proposals: only their keys work (proposals.go)
		return m.proposalsFooter()
	}
	if m.lanePickerOpen() { // n's chooser over the approvals (approvallane.go)
		return [][2]string{{"enter", tFootChoose.In(l)}, {"esc", tFootClose.In(l)}}
	}
	if m.showing(overlayWaiting) && m.wk == nil && (m.apv.screen == nil || m.verbs()) && m.apv.ask == nil {
		return m.waitingFooter() // (waiting.go)
	}
	if hints, ok := m.githubFooterHints(); ok { // GitHub's things are only read (ghprojects.go)
		return append(hints, common...)
	}
	switch m.keyContext() {
	case ctxDetail:
		if m.zoom { // the full-screen detail: back as its title says (tPaneDetailZoom, #230)
			return append([][2]string{{"j/k", tFootItem.In(l)}, {"[ ]", tFootNextTab.In(l)}, {"enter", tFootChange.In(l)}, {"x", tFootDone.In(l)}, {"e", tFootEdit.In(l)}, {"c", tFootComment.In(l)}, {"z / esc", tFootBack.In(l)}}, common...)
		}
		return append([][2]string{{"j/k", tFootItem.In(l)}, {"[ ]", tFootNextTab.In(l)}, {"enter", tFootChange.In(l)}, {"x", tFootDone.In(l)}, {"e", tFootEdit.In(l)}, {"c", tFootComment.In(l)}, {"backspace", tFootBack.In(l)}, {"esc", tFootClose.In(l)}}, common...)
	case ctxBoard:
		return append([][2]string{{"h/l", tFootColumn.In(l)}, {"j/k", tFootCard.In(l)}, {"H/L", tFootMoveCard.In(l)}, {"enter", tFootOpen.In(l)}, {"x", tFootDone.In(l)}, {"a", tFootAdd.In(l)}}, common...)
	case ctxSidebar:
		return append([][2]string{{"j/k", tFootChoose.In(l)}, {"enter", tFootOpenProject.In(l)}, {"/", tFootSearch.In(l)}}, common...)
	case ctxCalendar:
		return append([][2]string{{"h/l", tFootDay.In(l)}, {"j/k", tFootWeek.In(l)}, {"n/p", tFootMonth.In(l)}, {".", tFootToday.In(l)}, {"enter", tFootDayTasks.In(l)}, {"a", tFootAdd.In(l)}, {"v", tFootView.In(l)}}, common...)
	}
	if n := len(m.markedTasks()); n > 0 {
		return append([][2]string{{tFootMarked.N(l, n, n), ""}, {m.actionKey("complete"), tFootDone.In(l)}, {m.actionKey("move"), m.moveHint()}, {m.actionKey("edit_fields"), tFootEdit.In(l)},
			{m.markKeys(), tFootMark.In(l)}, {"esc", tFootUnmark.In(l)}}, common...)
	}
	if k := m.currentScope().kind; k == scopeDeskProgress || k == scopeDeskMissing { // (anchor.go)
		return append([][2]string{{"j/k", tFootMove.In(l)}, {"enter", tFootOpenLocal.In(l)}, {"space Z", tFootDeleteAll.In(l)}, {"f", tFootFilter.In(l)}}, common...)
	}
	if m.currentScope().kind == scopeDeskAwaiting { // (awaiting.go)
		return append([][2]string{{"j/k", tFootMove.In(l)}, {"enter", tFootOpen.In(l)}}, common...)
	}
	if m.currentScope().kind == scopeDeskActivity { // no task's operation here (desk.go)
		enter := tFootToTask.In(l)
		if a := m.selectedDeskActivity(); a != nil && deskRestorable(a.Action) {
			enter = tFootRestore.In(l)
		}
		return append([][2]string{{"j/k", tFootMove.In(l)}, {"enter", enter}, {"/", tFootSearch.In(l)}}, common...)
	}
	if m.currentScope().kind == scopeInbox { // notifications, not a task list (#228)
		return append([][2]string{{"j/k", tFootMove.In(l)}, {"enter", tFootOpen.In(l)},
			{m.actionKey("inbox_read"), tFootReadUnread.In(l)}, {m.actionKey("inbox_read_all"), tFootAllRead.In(l)}}, common...)
	}
	if m.timelineActive() {
		return append([][2]string{{"j/k", tFootMove.In(l)}, {"l/h", tFootSubtasks.In(l)}, {"[/]", tFootWeek.In(l)}, {"{/}", tFootWidth.In(l)}, {".", tFootToday.In(l)}, {"enter", tFootOpen.In(l)}, {m.markKeys(), tFootMark.In(l)}, {"v", tFootView.In(l)}}, common...)
	}
	hints := [][2]string{{"j/k", tFootMove.In(l)}, {"l/h", tFootSubtasks.In(l)}, {"enter", tFootOpen.In(l)}, {"x", tFootDone.In(l)}, {"a", tFootAdd.In(l)}, {"e", tFootEdit.In(l)}}
	if m.deskReadyToSend() { // a local task (desksend.go)
		hints = append(hints, [2]string{m.actionKey("send_to_asana"), tFootSendToAsana.In(l)})
	}
	lines := tFootOneLine.In(l)
	if m.list.lines {
		lines = tFootTwoLines.In(l)
	}
	hints = append(hints, [2]string{"/", tFootSearch.In(l)}, [2]string{m.markKeys(), tFootMark.In(l)})
	if k := m.actionKey("list_lines"); !strings.HasPrefix(k, "space") { // (unbound: only in the menu)
		hints = append(hints, [2]string{k, lines})
	}
	return append(hints, common...)
}

// markKeys are the keys that mark tasks, for the footer: "V/J/K".
func (m *Model) markKeys() string {
	var keys []string
	for _, id := range []string{"mark", "mark_down", "mark_up"} {
		if k := m.actionKey(id); !strings.HasPrefix(k, "space") { // unbound: none
			keys = append(keys, k)
		}
	}
	return strings.Join(keys, "/")
}
