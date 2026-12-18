package tui

import (
	"context"
	"encoding/json"
	"slices"
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/amasok/asagao/internal/app"
)

// Collapsible groups in the list view. The collapsed groups of each scope (project or
// My Tasks) are remembered in the local store, so they stay collapsed after a restart.

func (m *Model) scopeKey() string {
	if sc := m.currentScope(); sc.kind == scopeProject {
		if sc.project == "" && sc.gh != nil { // a GitHub Project not fetched
			return "github:" + sc.gh.Spec
		}
		return sc.project
	} else if sc.kind == scopeInbox {
		return "inbox"
	} else if sc.kind == scopeDeskActivity {
		return "desk-activity"
	} else if sc.kind == scopeDeskProgress {
		return "desk-progress"
	} else if sc.kind == scopeDeskMissing {
		return "desk-missing"
	} else if sc.kind == scopeDeskAwaiting {
		return "desk-awaiting"
	} else if sc.kind == scopeDeskWaitingAgents {
		return "desk-waiting-agents"
	}
	return "my"
}

// loadCollapsed reads the collapsed group keys of a scope (in a command goroutine).
func loadCollapsed(ctx context.Context, st *app.UseCases, scope string) map[string]bool {
	out := map[string]bool{}
	v, err := st.ViewState().CollapsedGroups(ctx, scope)
	if err != nil || v == "" {
		return out
	}
	var keys []string
	if json.Unmarshal([]byte(v), &keys) == nil {
		for _, k := range keys {
			out[k] = true
		}
	}
	return out
}

func (m *Model) saveCollapsed() tea.Cmd {
	keys := make([]string, 0, len(m.list.collapsed))
	for k := range m.list.collapsed {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	b, _ := json.Marshal(keys)
	st, scope := m.deps.App, m.scopeKey()
	return func() tea.Msg {
		_ = st.ViewState().SetCollapsedGroups(m.ctx, scope, string(b))
		return nil
	}
}

// visibleRows drops the tasks of collapsed groups (search results are never collapsed).
func (m *Model) visibleRows() []row {
	if m.search.query != "" || len(m.list.collapsed) == 0 {
		out := make([]row, len(m.list.all))
		copy(out, m.list.all)
		for i := range out {
			out[i].collapsed = false
		}
		return out
	}
	out := make([]row, 0, len(m.list.all))
	// hidingParent: under a collapsed header of the first axis (its child headers too);
	// hiding: under a collapsed header of its own group (design 3.2)
	hiding, hidingParent := false, false
	for _, r := range m.list.all {
		if r.isHeader() {
			if r.level == 0 {
				hidingParent = false
			}
			if hidingParent {
				continue
			}
			r.collapsed = m.list.collapsed[r.key] && !r.note
			hiding = r.collapsed
			hidingParent = r.parent && r.collapsed
			out = append(out, r)
			continue
		}
		if !hiding && !hidingParent {
			out = append(out, r)
		}
	}
	return out
}

// groupAt returns the index of the group header for the row at i: with two axes, a task's
// header of the second axis, a header itself.
func (m *Model) groupAt(i int) int {
	for ; i >= 0; i-- {
		if i < len(m.list.rows) && m.list.rows[i].isHeader() && !m.list.rows[i].note {
			return i
		}
	}
	return -1
}

// parentAt returns the index of the header of the first of two axes the row at i is under
// (or is), or -1 (one axis, or above the groups).
func (m *Model) parentAt(i int) int {
	for i = min(i, len(m.list.rows)-1); i >= 0; i-- {
		r := m.list.rows[i]
		if r.parent {
			return i
		}
		if r.isHeader() && !r.note && r.level == 0 { // a group of one axis
			return -1
		}
	}
	return -1
}

// stickyParent is the header of the first of two axes to pin on the top line of the list
// when the list starts below it, inside its group (design 3.1), or -1.
func (m *Model) stickyParent(offset int) int {
	if offset <= 0 || offset >= len(m.list.rows) {
		return -1
	}
	if p := m.parentAt(offset); p >= 0 && p < offset {
		return p
	}
	return -1
}

// groupStarts returns, in row order, the rows a group starts on (design 4.2): a header that
// can be selected (collapsed, an empty section, the first of two axes) itself, otherwise
// its first selectable row below. Headers in a row share a start; it is listed once.
func (m *Model) groupStarts() []int {
	var out []int
	for i, r := range m.list.rows {
		if !r.isHeader() || r.note {
			continue
		}
		s := i
		if !r.selectable() {
			s = m.nextTaskRow(i, 1)
		}
		if s >= 0 && (len(out) == 0 || out[len(out)-1] != s) {
			out = append(out, s)
		}
	}
	return out
}

// jumpGroup moves the cursor to the start of the next group (dir 1, `)`), or to the start
// of the current group, or the previous one when already there (dir -1, `(`). Without
// groups, or past the last one, it does not move.
func (m *Model) jumpGroup(dir int) tea.Cmd {
	starts := m.groupStarts()
	target := -1
	if dir > 0 {
		if i := slices.IndexFunc(starts, func(s int) bool { return s > m.list.cursor }); i >= 0 {
			target = starts[i]
		}
	} else {
		for _, s := range starts {
			if s < m.list.cursor {
				target = s
			}
		}
	}
	if target < 0 {
		return nil
	}
	return m.moveList(target - m.list.cursor)
}

// toggleGroup collapses the group under the cursor, or expands it if it is collapsed.
func (m *Model) toggleGroup() tea.Cmd {
	h := m.groupAt(m.list.cursor)
	if h < 0 || m.search.query != "" {
		return nil
	}
	key := m.list.rows[h].key
	if m.list.collapsed == nil {
		m.list.collapsed = map[string]bool{}
	}
	if m.list.collapsed[key] {
		delete(m.list.collapsed, key)
		m.showRows()
		m.list.cursor = m.nextTaskRow(h+1, 1)
		if m.list.cursor < 0 || m.groupAt(m.list.cursor) != h {
			m.list.cursor = h
		}
	} else {
		m.list.collapsed[key] = true
		m.showRows()
		m.list.cursor = h
	}
	m.ensureListVisible()
	cmds := []tea.Cmd{m.saveCollapsed()}
	if t := m.selectedTask(); t != nil {
		cmds = append(cmds, m.loadDetail(t.GID))
	}
	return tea.Batch(cmds...)
}

// setAllGroups collapses (true) or expands (false) every group.
func (m *Model) setAllGroups(collapse bool) tea.Cmd {
	if m.search.query != "" {
		return nil
	}
	var prev, prevGroup, prevParent string
	if c := m.list.cursor; c >= 0 && c < len(m.list.rows) {
		prev = m.list.rows[c].id()
		if h := m.groupAt(c); h >= 0 {
			prevGroup = m.list.rows[h].key
		}
		if p := m.parentAt(c); p >= 0 {
			prevParent = m.list.rows[p].key
		}
	}
	nested := m.twoAxes()
	switch {
	case collapse && nested:
		m.collapseNested()
	case collapse:
		m.list.collapsed = map[string]bool{}
		for _, r := range m.list.all {
			if r.isHeader() && !r.note {
				m.list.collapsed[r.key] = true
			}
		}
	default:
		m.list.collapsed = map[string]bool{}
	}
	m.showRows()
	m.selectInList(prev)
	// two axes, a task folded away: the cursor goes to the header it is under (not the
	// first one of the list)
	if collapse && nested && (prev == "" || m.list.cursor < 0 || m.list.rows[m.list.cursor].id() != prev) {
		for _, key := range []string{prevGroup, prevParent} {
			if i := slices.IndexFunc(m.list.rows, func(r row) bool { return key != "" && r.isHeader() && r.key == key && r.selectable() }); i >= 0 {
				m.list.cursor = i
				m.ensureListVisible()
				break
			}
		}
	}
	return m.saveCollapsed()
}

// twoAxes reports whether the list has two axes of grouping (a header of the first).
func (m *Model) twoAxes() bool {
	return slices.ContainsFunc(m.list.all, func(r row) bool { return r.parent })
}

// collapseNested is _ with two axes (design 3.2): when a header of the second axis is open
// under an open header of the first, every header of the second is collapsed (the first
// stay as they are: two levels of contents); else every header of the first is.
func (m *Model) collapseNested() {
	if m.list.collapsed == nil {
		m.list.collapsed = map[string]bool{}
	}
	openChild, parentOpen := false, false
	for _, r := range m.list.all {
		switch {
		case r.parent:
			parentOpen = !m.list.collapsed[r.key]
		case r.isHeader() && r.level == 1 && parentOpen && !m.list.collapsed[r.key]:
			openChild = true
		}
	}
	for _, r := range m.list.all {
		if (openChild && r.isHeader() && r.level == 1) || (!openChild && r.parent) {
			m.list.collapsed[r.key] = true
		}
	}
}

// --- section rename ---

// sectionUnderCursor returns the section to rename: the board column, the list group
// (in a project), or the section of the selected task when it is in a single project.
func (m *Model) sectionUnderCursor() (gid, name string) {
	sc := m.currentScope()
	if m.sectionsNotGroups() {
		// grouped by a field or the assignee (grouping.go): the groups are not sections; the
		// detail of a task has the task's section in the project
		if t := m.actionTask(); t != nil && m.inDetail() {
			for _, ms := range t.Memberships {
				if ms.ProjectGID == sc.project {
					return ms.SectionGID, ms.SectionName
				}
			}
		}
		return "", ""
	}
	if m.boardActive() {
		cols := m.boardColumns()
		if m.board.col < len(cols) && cols[m.board.col].Settable {
			return cols[m.board.col].Value, cols[m.board.col].Name
		}
		return "", ""
	}
	if sc.kind == scopeProject && m.search.query == "" {
		// (not その他, nor a section of local-only tasks that is not found: no section to change)
		h := m.groupAt(m.list.cursor)
		if p := m.parentAt(m.list.cursor); p >= 0 {
			// two axes, the first by sections (design 3.4): the section is the group of the
			// first; a header of the second has the key <section>|<its own>, not a section's
			h = p
		}
		if h >= 0 {
			if key := m.list.rows[h].key; key != "other" && !strings.HasPrefix(key, app.MissingSectionKey) && !strings.Contains(key, "|") {
				return key, m.list.rows[h].header
			}
		}
		return "", ""
	}
	if t := m.selectedTask(); t != nil && len(t.Memberships) == 1 {
		return t.Memberships[0].SectionGID, t.Memberships[0].SectionName
	}
	return "", ""
}

func (m *Model) startRenameSection() tea.Cmd {
	gid, name := m.sectionUnderCursor()
	if gid == "" && m.sectionsNotGroups() && !m.inDetail() {
		m.status = tSectionsOnlyBySection.In(m.lang)
		return nil
	}
	if gid == "" {
		m.status = tRenameNoSection.In(m.lang)
		return nil
	}
	m.openPrompt(promptRenameSection)
	m.prompt.renameGID = gid
	m.prompt.input.SetValue(name)
	m.prompt.input.CursorEnd()
	return m.prompt.input.Focus()
}

func (m *Model) renameSection(gid, name string) tea.Cmd {
	sections, l := m.sections(m.deps.Now()), m.lang
	return func() tea.Msg {
		if _, err := sections.RenameHere(m.ctx, gid, name); err != nil {
			return writeDoneMsg{err: err}
		}
		return writeDoneMsg{status: tSectionRenamed.F(l, name)}
	}
}
