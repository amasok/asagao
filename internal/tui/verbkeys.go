package tui

import (
	"slices"

	tea "charm.land/bubbletea/v2"

	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/settings"
)

// The two sets of keys ([ui] keymap, Issue #326): classic, the keys until now, and verbs,
// one key per verb that means the same on every screen. actions() (keymap.go) writes each
// action with its classic keys; verbHomes says where it is in verbs. The keys in force
// (action.shortcut, group and key) are those of the TUI's set (actionsFor), with the
// user's [keys] over them (withBindings).

// keySet is how an action is reached in one set of keys.
type keySet struct {
	direct []string // the keys that work directly
	group  string   // its group in the space menu ("": not in the menu, only found by name)
	menu   string   // its key there ("": chosen with ↑↓ or by name)
}

// The groups of the space window of verbs besides groupTask, groupProject and groupOther.
const (
	groupGo = "go"
	// groupKept holds the actions that have no key of verbs yet: the windows they go to
	// come in the later stages of Issue #326 (openspec tui-verbs tasks.md). They keep their
	// classic key of the space menu.
	groupKept = "kept"
)

// verbGroups are the groups of the space window in order, with the key that opens each.
var verbGroups = []struct{ id, key string }{{groupTask, "t"}, {groupProject, "p"}, {groupGo, "g"}, {groupOther, ""}, {groupKept, ""}}

// verbGroupTitle is the name of group g of the space window.
func verbGroupTitle(l i18n.Lang, g string) string {
	switch g {
	case groupTask:
		return tGroupTask.In(l)
	case groupProject:
		return tGroupProject.In(l)
	case groupGo:
		return tGroupGo.In(l)
	case groupKept:
		return tGroupKept.In(l)
	}
	return tGroupRest.In(l)
}

// verbHome is where an action is in verbs, and its short name in the space window.
type verbHome struct {
	id    string
	keys  keySet
	label i18n.Text // (zero: the action's label)
	// moved is where its classic direct key went, told when the key is pressed ("S は a の
	// あと tab に変わりました"); zero when the key still works or the action never had one.
	moved i18n.Text
	// path is the keys that reach it when it is neither direct nor in the space window's
	// groups: those of the window it is in ("a tab"), or of the heading it is about ("[ e").
	// Its classic direct keys tell it, unless moved says more.
	path string
}

// verbHomes are the actions whose keys are settled in verbs, in the order of the space
// window (board 9-2). An action that is not here keeps its classic keys: a direct key works
// as before, and one that is only in the space menu is listed under groupKept.
var verbHomes = []verbHome{
	{id: "duplicate", keys: keySet{group: groupTask, menu: "d"}, label: tVerbDuplicate},
	{id: "time", keys: keySet{group: groupTask, menu: "h"}, label: tVerbTime},
	{id: "attach", keys: keySet{group: groupTask, menu: "a"}, label: tActAttach},
	{id: "task_from_template", keys: keySet{group: groupTask, menu: "n"}, label: tVerbFromTemplate},
	{id: "link_pull", keys: keySet{group: groupTask, menu: "p"}, label: tActLinkPull},

	{id: "members", keys: keySet{group: groupProject, menu: "m"}, label: tVerbMembers},
	{id: "write_status", keys: keySet{group: groupProject, menu: "u"}, label: tVerbWriteStatus},
	{id: "project_fields", keys: keySet{group: groupProject, menu: "f"}, label: tVerbFields},
	{id: "duplicate_project", keys: keySet{group: groupProject, menu: "d"}, label: tVerbDuplicate},
	{id: "archive", keys: keySet{group: groupProject, menu: "x"}, label: tVerbArchive},
	{id: "project_from_template", keys: keySet{group: groupProject, menu: "n"}, label: tVerbFromTemplate},
	{id: "overview", keys: keySet{group: groupProject, menu: "o"}, label: tVerbOverview},
	{id: "statuses", keys: keySet{group: groupProject, menu: "l"}, label: tVerbStatuses},
	{id: "manage_tags", keys: keySet{group: groupProject, menu: "g"}, label: tVerbTags},

	{id: "local_activity", keys: keySet{group: groupGo, menu: "l"}, label: tDeskActivityName},
	{id: "agent_chats", keys: keySet{group: groupGo, menu: "c"}, label: tVerbChats},
	{id: "local_progress", keys: keySet{group: groupGo, menu: "p"}, label: tAnchorProgress},
	{id: "goals", keys: keySet{group: groupGo, menu: "g"}, label: tVerbGoals},
	{id: "portfolios", keys: keySet{group: groupGo, menu: "f"}, label: tVerbPortfolios},

	{id: "sync", keys: keySet{direct: []string{"r"}, group: groupOther, menu: "r"}},
	{id: "key_settings", keys: keySet{group: groupOther, menu: "k"}, label: tActKeySettings},
	{id: "passkeys", keys: keySet{group: groupOther, menu: "w"}, label: tActPasskeys},
	{id: "reset", keys: keySet{group: groupOther, menu: "i"}, label: tVerbReset},
	{id: "quit", keys: keySet{group: groupOther, menu: "q"}},

	// reached by a direct key or in a window: found by name in the space window
	{id: "add_task", keys: keySet{direct: []string{"a"}}},
	{id: "add_subtask", moved: tMovedSubtask, path: "a tab"},
	{id: "edit", keys: keySet{direct: []string{"e"}}},
	{id: "local_thread", path: "[ ]"}, // (a tab of the detail)
	{id: "comment", keys: keySet{direct: []string{"c"}}},
	{id: "comment_editor", moved: tMovedCommentEditor, path: "c ctrl+e"},
	{id: "help", keys: keySet{direct: []string{"?"}}},

	// the verbs on what is under the cursor, and what is in their windows (Issue #326 stage 2)
	{id: "change", keys: keySet{direct: []string{"s"}}},
	{id: "due", path: "s s"},
	{id: "assignee", path: "s a"},
	{id: "tags", path: "s t"},
	{id: "edit_fields", path: "s"},
	{id: "append_field", moved: tMovedAppend, path: "s"},
	{id: "like", path: "s l"},
	{id: "followers", path: "s w"},
	{id: "move_to", keys: keySet{direct: []string{"m"}}},
	{id: "move", path: "m m"},
	{id: "projects", path: "m p"},
	{id: "set_parent", path: "m o"},
	{id: "send_to_asana", path: "m u"},
	{id: "copy_to_local", path: "m l"},
	{id: "open_out", keys: keySet{direct: []string{"o"}}},
	{id: "browser", path: "o o"},
	{id: "copy_link", path: "o u"},
	{id: "images", path: "o i"},
	{id: "delete_task", keys: keySet{direct: []string{"d"}}},
	{id: "ask_agent", keys: keySet{direct: []string{"@"}}},
	{id: "mark_down", keys: keySet{direct: []string{"shift+down"}}, path: "V"},
	{id: "mark_up", keys: keySet{direct: []string{"shift+up"}}, path: "V"},
	{id: "group_prev", keys: keySet{direct: []string{"["}}},
	{id: "group_next", keys: keySet{direct: []string{"]"}}},
	{id: "mark_group", moved: tMovedMarkGroup, path: "[ V"},
	{id: "rename_section", moved: tMovedRenameSection, path: "[ e"},
	{id: "new_section", path: "[ a"},
	{id: "section_up", path: "[ m k"},
	{id: "section_down", path: "[ m j"},
	{id: "delete_section", path: "[ d"},
	{id: "new_project"}, // (a in the sidebar)
	{id: "delete_local_project", keys: keySet{direct: []string{"d"}}},

	// seeing: what narrows the list, how it is shown, the projects (stage 3)
	{id: "narrow", keys: keySet{direct: []string{"f"}}},
	{id: "filter", path: "f"},
	{id: "tag_filter", path: "f"},
	{id: "field_filter", path: "f"},
	{id: "assignee_filter", path: "f"},
	{id: "saved_search", path: "f"},
	{id: "search_asana", path: "/ tab"},
	{id: "show_as", keys: keySet{direct: []string{"v"}}},
	{id: "view", path: "v v"},
	{id: "zoom", path: "v f"},
	{id: "views", path: "v"},
	{id: "group_by", path: "v g"},
	{id: "board_cards", path: "v l"},
	{id: "list_lines", path: "v l"},
	{id: "card_fields", path: "v p"},
	{id: "sidebar", path: "v b"},
	{id: "hide_detail", path: "v d"},
	{id: "list_zoom", path: "v z"},
	{id: "wider", keys: keySet{direct: []string{"}"}}, path: "}"},
	{id: "narrower", keys: keySet{direct: []string{"{"}}, path: "{"},
	{id: "write_project", keys: keySet{direct: []string{"e"}}},

	// what waits, and what stays behind (stage 4)
	{id: "outbox", keys: keySet{direct: []string{"!"}}},
	{id: "inbox_read", keys: keySet{direct: []string{"x"}}, path: "x"},
	{id: "inbox_read_all", path: "* x"},
	{id: "delete_anchored", keys: keySet{direct: []string{"d"}}},
}

func verbHomeOf(id string) (verbHome, bool) {
	i := slices.IndexFunc(verbHomes, func(h verbHome) bool { return h.id == id })
	if i < 0 {
		return verbHome{}, false
	}
	return verbHomes[i], true
}

// keymap is the TUI's set of keys: settings.KeymapVerbs or KeymapClassic.
func (m *Model) keymap() string {
	if m.deps.Keymap == settings.KeymapVerbs {
		return settings.KeymapVerbs
	}
	return settings.KeymapClassic
}

// verbs reports whether the keys are those of verbs.
func (m *Model) verbs() bool { return m.keymap() == settings.KeymapVerbs }

// actionsFor is every action with its keys in both sets, those of keymap in force.
func (m *Model) actionsFor(keymap string) []action {
	acts := m.actionTable()
	for i := range acts {
		a := &acts[i]
		a.classic = keySet{direct: a.shortcut, group: a.group, menu: a.key}
		a.verbs = keptKeys(a.classic)
		if h, ok := verbHomeOf(a.id); ok {
			a.verbs = h.keys
		}
		if keymap == settings.KeymapVerbs {
			a.shortcut, a.group, a.key = a.verbs.direct, a.verbs.group, a.verbs.menu
			a.home = a.classic.group
		} else {
			a.home = a.group
		}
	}
	return acts
}

// keptKeys are the keys in verbs of an action that has no place there yet: its classic
// ones. In the space window it is listed only without a direct key, and without its key
// when the window uses that for something else.
func keptKeys(c keySet) keySet {
	k := keySet{direct: c.direct}
	if len(c.direct) > 0 || c.menu == "" {
		return k
	}
	k.group, k.menu = groupKept, c.menu
	if spaceKeyTaken(c.menu) {
		k.menu = ""
	}
	return k
}

// spaceKeyTaken reports whether key does something on the first page of the space window.
func spaceKeyTaken(key string) bool {
	if key == "/" {
		return true
	}
	for _, g := range verbGroups {
		if g.key == key {
			return true
		}
	}
	return slices.ContainsFunc(verbHomes, func(h verbHome) bool { return h.keys.group == groupOther && h.keys.menu == key })
}

// menuPath is how a is reached without a direct key: "space d" in classic, "space t d" in
// verbs, else the keys of the window it is in, else "space /" (found by name).
func (a action) menuPath(verbs bool) string {
	if !verbs {
		return "space " + a.key
	}
	if a.key == "" {
		if h, ok := verbHomeOf(a.id); ok && h.path != "" {
			return h.path
		}
		return "space /"
	}
	for _, g := range verbGroups {
		if g.id == a.group && g.key != "" {
			return "space " + g.key + " " + a.key
		}
	}
	return "space " + a.key
}

// yieldDefaults takes the default keys the user's [keys] give to another action away from
// the actions that are not in [keys]: what the user wrote always wins (design.md 3.1). An
// action that loses its key is still found by name in the space window.
func (m *Model) yieldDefaults(acts []action) []action {
	for i := range acts {
		a := &acts[i]
		if _, ok := m.deps.KeyBindings[a.id]; ok || len(a.shortcut) == 0 {
			continue
		}
		a.shortcut = slices.DeleteFunc(slices.Clone(a.shortcut), func(k string) bool {
			_, taken := m.takenBy(acts, *a, k)
			return taken
		})
	}
	return acts
}

// takenBy is the action to which the user's [keys] give k, the default key of a, where
// both may be offered.
func (m *Model) takenBy(acts []action, a action, k string) (string, bool) {
	for _, b := range acts {
		if _, ok := m.deps.KeyBindings[b.id]; !ok || b.id == a.id || a.ctx&b.ctx == 0 ||
			(b.needInbox && !a.needInbox) || sharesKeys(a.id, b.id) {
			continue
		}
		if slices.Contains(b.shortcut, k) {
			return b.id, true
		}
	}
	return "", false
}

// LostKeys says, in l, which default keys of keymap the user's [keys] (bindings) gave to
// another action, and where the action that had each is now. classic keeps them as before
// (KeyConflicts), so it has none.
func LostKeys(l i18n.Lang, keymap string, bindings map[string][]string) []string {
	m := &Model{deps: Deps{KeyBindings: bindings, Keymap: keymap}, lang: l}
	if !m.verbs() {
		return nil
	}
	acts := m.actions()
	for i, a := range acts {
		if keys, ok := bindings[a.id]; ok {
			acts[i].shortcut = keys
		}
	}
	var out []string
	for _, a := range acts {
		if _, ok := bindings[a.id]; ok {
			continue
		}
		for _, k := range a.shortcut {
			if by, ok := m.takenBy(acts, a, k); ok {
				out = append(out, tKeyLost.F(l, k, by, a.label))
			}
		}
	}
	return out
}

// movedKey is what to say for key when it was the direct key of an action that is reached
// another way in verbs ("" when it was not).
func (m *Model) movedKey(key string) string {
	if !m.verbs() {
		return ""
	}
	ctx, said := m.keyContext(), ""
	if (key == "(" || key == ")") && ctx == ctxList && !m.timelineActive() {
		return tKeyMoved.F(m.lang, "( )", "[ ]")
	}
	for _, a := range m.actions() {
		h, ok := verbHomeOf(a.id)
		if !ok || h.wentTo(m.lang) == "" || a.ctx&ctx == 0 || !slices.Contains(a.classic.direct, key) || slices.Contains(h.keys.direct, key) {
			continue
		}
		// of two that shared the key, the one that can be used here (~)
		if said == "" || a.ready == nil || a.ready(m) {
			said = tKeyMoved.F(m.lang, key, h.wentTo(m.lang))
		}
	}
	return said
}

// wentTo is where the classic direct keys of h went ("": nowhere).
func (h verbHome) wentTo(l i18n.Lang) string {
	if h.moved == (i18n.Text{}) {
		return h.path
	}
	return h.moved.In(l)
}

// --- actions of verbs only ---

// openKeySettings shows every key, headed by where the settings are and how to change them.
func (m *Model) openKeySettings() tea.Cmd {
	m.openHelp()
	m.help.tab, m.help.settings = helpAll, true
	return nil
}

// openPasskeys opens the passkeys' screen (P in the outbox overlay) from anywhere: over the
// approvals, where esc goes back to.
func (m *Model) openPasskeys() tea.Cmd {
	return tea.Batch(m.openWaitingAt(sectionApprovals), m.openWebKeys())
}

// hasProgress reports whether 進み具合 has something to list.
func (m *Model) hasProgress() bool {
	return m.scopeIndex(scopeDeskProgress) >= 0 ||
		slices.ContainsFunc(m.anchorScopes(), func(s scope) bool { return s.kind == scopeDeskProgress })
}

// goProgress opens 進み具合. In verbs the sidebar has its line only while it is open
// (setProjects).
func (m *Model) goProgress() tea.Cmd {
	if m.scopeIndex(scopeDeskProgress) < 0 {
		for _, s := range m.anchorScopes() {
			if at := m.scopeIndex(scopeDeskActivity) + 1; s.kind == scopeDeskProgress && at > 0 {
				m.scopes = slices.Insert(m.scopes, at, s)
				if m.scopeCursor >= at {
					m.scopeCursor++
				}
			}
		}
	}
	return m.goScope(scopeDeskProgress)
}

// startLinkPull asks for the pull request to link to the task selected.
func (m *Model) startLinkPull() tea.Cmd {
	t := m.actionTask()
	if t == nil {
		return nil
	}
	m.openPrompt(promptAddPull)
	m.prompt.pullTask = t.GID
	return m.prompt.input.Focus()
}

// linkPullReady: a pull request can be linked to the task selected (as the detail's row).
func (m *Model) linkPullReady() bool {
	t := m.actionTask()
	return t != nil && t.GitHub == nil && t.SendingTo == ""
}

// goScope moves to the line of the sidebar that shows k.
func (m *Model) goScope(k scopeKind) tea.Cmd {
	i := m.scopeIndex(k)
	if i < 0 {
		return nil
	}
	m.zoom, m.detail.stack = false, nil
	m.search.query = ""
	m.search.input.Reset()
	m.focus = paneList
	if i == m.scopeCursor {
		return m.loadTasks()
	}
	return m.moveScope(i - m.scopeCursor)
}

// scopeIndex is the sidebar's line that shows k (-1: none).
func (m *Model) scopeIndex(k scopeKind) int {
	return slices.IndexFunc(m.scopes, func(s scope) bool { return s.kind == k })
}
