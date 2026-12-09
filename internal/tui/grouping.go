package tui

import (
	"context"
	"fmt"
	"slices"
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/amasok/asagao/internal/app"
	"github.com/amasok/asagao/internal/domain/capability"
	"github.com/amasok/asagao/internal/domain/oneline"
	"github.com/amasok/asagao/internal/domain/tag"
	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/readmodel"
)

// What a project's list and board are grouped by (#94): its sections (as before), a
// single-choice custom field of the project, or the assignee. The choice is kept per
// project in the local store, so it stays after a restart. My Tasks, the inbox and
// search results are grouped as before.

// grouping is what the tasks of a project are grouped by, and taskGroup a group of them
// (a header in the list, a column on the board): app's, shared with the CLI and MCP (#96).
type (
	grouping  = app.Grouping
	taskGroup = app.TaskGroup
)

const (
	groupSection  = app.GroupBySection
	groupField    = app.GroupByField
	groupAssignee = app.GroupByAssignee
)

// resolveGrouping reads what project is grouped by. A field that is no longer attached
// to the project, no longer a single-choice field or read-only falls back to sections; a
// local project (the desk) is always grouped by its sections (its tasks have no assignee
// or custom fields).
func resolveGrouping(ctx context.Context, st *app.UseCases, project string) grouping {
	if project == "" || !app.Can(project, capability.OpGroupBy) {
		return grouping{}
	}
	raw, err := st.ViewState().GroupBy(ctx, project)
	if app.OnGitHub(project) { // by its Status unless another is chosen (ghprojects.go)
		g, _ := st.Query().GitHubGrouping(ctx, project, raw)
		return g
	}
	if err != nil || raw == "" {
		return grouping{}
	}
	if g := app.StoredGrouping(raw, nil); g.Kind == groupAssignee { // needs no field
		return g
	}
	fields, err := st.Query().ProjectGroupFields(ctx, project)
	if err != nil {
		return grouping{}
	}
	return app.StoredGrouping(raw, fields)
}

// projectGroups returns the groups of a project's tasks under g, in order, and the group
// of each task.
func projectGroups(l i18n.Lang, sc scope, g grouping, tasks []readmodel.TaskSummary) ([]taskGroup, func(readmodel.TaskSummary) int) {
	return app.GroupTasks(l, g, sc.project, sc.sections, tasks)
}

// sectionsNotGroups reports whether the open project's list or board is grouped by
// something other than its sections, so its groups and columns are not sections.
func (m *Model) sectionsNotGroups() bool {
	if len(m.scopes) == 0 { // not started (ActionIDs)
		return false
	}
	sc := m.currentScope()
	return sc.kind == scopeProject && m.search.query == "" && m.list.saved == nil && m.list.grouping.Kind != groupSection
}

// --- colors ---

// optionColors are Asana's colors of enum options (and tags), by the name its GET answers.
var optionColors = map[string]string{
	"red": "#e8384f", "orange": "#fd612c", "yellow-orange": "#fd9a00", "yellow": "#eec300",
	"yellow-green": "#a4cf30", "green": "#62d26f", "blue-green": "#37c5ab", "aqua": "#20aaea",
	"blue": "#4186e0", "indigo": "#7a6ff0", "purple": "#aa62e3", "magenta": "#e362e3",
	"hot-pink": "#ea4e9d", "pink": "#fc91ad", "cool-gray": "#8da3a6",
}

func optionHex(c string) (string, bool) {
	hex, ok := optionColors[tag.CanonicalColor(c)]
	return hex, ok
}

// dotText is the dot put before the name of a group in the Asana color c ("● "), or ""
// when c is none or unknown. withDot colors it.
func dotText(c string) string {
	if _, ok := optionHex(c); ok {
		return "● "
	}
	return ""
}

// headerText is the text of a group header in the list: ▾ / ▸ (collapsed, with its count),
// the color dot, the name.
func headerText(r row) string {
	if r.collapsed {
		return fmt.Sprintf("%s %s%s (%d)", markFolded, dotText(r.color), r.header, r.count)
	}
	return markExpanded + " " + dotText(r.color) + r.header
}

// withDot renders text in style, its first dot ("● ", from dotText) in the Asana color c.
// The parts are styled one by one, so the dot's color does not end the style of the rest.
func withDot(style lipgloss.Style, text, c string) string {
	hex, ok := optionHex(c)
	i := strings.Index(text, "● ")
	if !ok || i < 0 {
		return style.Render(text)
	}
	dot := style.Foreground(lipgloss.Color(hex)).Render("●")
	return style.Render(text[:i]) + dot + style.Render(text[i+len("●"):])
}

// --- choosing ---

type groupFieldsMsg struct {
	project string
	fields  []readmodel.GroupField
	refused bool // Asana answered 402 to the project's field settings (Issue #231)
	current grouping
	err     error
}

type groupBySetMsg struct {
	project, label string
	none           bool // not grouped (a GitHub Project's 分けない)
	err            error
}

// openGroupByPicker lets the user choose what the open project is grouped by.
func (m *Model) openGroupByPicker() tea.Cmd {
	project := m.currentProject()
	if project == "" || m.currentScope().kind != scopeProject {
		m.status = tGroupOpenProject.In(m.lang)
		return nil
	}
	if m.search.query != "" || m.list.saved != nil {
		m.status = tGroupSearching.In(m.lang)
		return nil
	}
	st := m.deps.App
	if app.OnGitHub(project) {
		return func() tea.Msg {
			fields, err := st.Query().GitHubGroupFields(m.ctx, project)
			return groupFieldsMsg{project: project, fields: fields, current: resolveGrouping(m.ctx, st, project), err: err}
		}
	}
	return func() tea.Msg {
		fields, err := st.Query().ProjectGroupFields(m.ctx, project)
		var refused bool
		if err == nil && len(fields) == 0 {
			refused, err = st.Query().ProjectCustomFieldsRefused(m.ctx, project)
		}
		return groupFieldsMsg{project: project, fields: fields, refused: refused, current: resolveGrouping(m.ctx, st, project), err: err}
	}
}

func (m *Model) showGroupByPicker(msg groupFieldsMsg) {
	if msg.project != m.currentProject() {
		return
	}
	p := &picker{kind: pickGroupBy, title: tGroupByTitle.In(m.lang), project: msg.project}
	current := msg.current.Stored()
	add := func(item pickerItem) {
		if item.value == current {
			item.hint = strings.TrimSpace(tCurrent.In(m.lang) + "  " + item.hint)
			p.cursor = len(p.items)
		}
		p.items = append(p.items, item)
	}
	field := func(name string, g grouping) pickerItem {
		return pickerItem{label: tGroupField.F(m.lang, name), value: g.Stored(), name: name}
	}
	if app.OnGitHub(msg.project) { // its single-select and iteration fields, or none
		if current == "" {
			current = app.GitHubNoGrouping
		}
		for _, f := range msg.fields {
			add(field(oneline.String(f.Name), grouping{Kind: app.GroupByGitHubField, Field: f}))
		}
		none := tGitHubNoGrouping.In(m.lang)
		add(pickerItem{label: none, value: app.GitHubNoGrouping, name: none})
		m.picker = p
		return
	}
	section := tGroupSection.In(m.lang)
	add(pickerItem{label: section, value: "", name: section})
	if !app.Can(msg.project, capability.OpGroupBy) { // a local project: its sections only
		m.picker = p
		return
	}
	for _, f := range msg.fields {
		item := field(f.Name, grouping{Kind: groupField, Field: f})
		if !f.Editable {
			item.hint, item.checked = tGroupReadOnlyHint.In(m.lang), true // checked: not choosable
		}
		add(item)
	}
	assignee := tGroupAssignee.In(m.lang)
	add(pickerItem{label: assignee, value: grouping{Kind: groupAssignee}.Stored(), name: assignee})
	if msg.refused { // why no field is offered: not that the project has none
		m.status = tGroupFieldsPlan.In(m.lang)
	}
	m.picker = p
}

// setGroupBy stores the grouping chosen for project and shows the list again.
func (m *Model) setGroupBy(project string, item pickerItem) tea.Cmd {
	if item.checked { // a read-only field
		m.status = tGroupReadOnly.F(m.lang, item.name)
		return nil
	}
	st, raw := m.deps.App, item.value
	label, none := item.name, raw == app.GitHubNoGrouping
	return func() tea.Msg {
		return groupBySetMsg{project: project, label: label, none: none, err: st.ViewState().SetGroupBy(m.ctx, project, raw)}
	}
}

// updateGrouping handles the messages of this file.
func (m *Model) updateGrouping(msg tea.Msg) (tea.Cmd, bool) {
	switch msg := msg.(type) {
	case groupFieldsMsg:
		if msg.err != nil {
			m.status = tFieldLoadError.F(m.lang, i18n.Message(m.lang, msg.err))
		} else {
			m.showGroupByPicker(msg)
		}
		return nil, true
	case groupBySetMsg:
		if msg.err != nil {
			m.status = tWriteError.F(m.lang, i18n.Message(m.lang, msg.err))
			return nil, true
		}
		if msg.project != m.currentProject() { // moved to another project meanwhile
			return nil, true
		}
		m.status = tGroupSet.F(m.lang, msg.label)
		if msg.none {
			m.status = tGroupNone.In(m.lang)
		}
		m.board.col, m.board.row, m.board.colOffset = 0, 0, 0
		return m.loadTasks(), true
	}
	return nil, false
}

// --- m while grouped (#100) ---

// While a project is grouped by a field or the assignee, m (and its menu entry) changes
// what the tasks are grouped by, as H / L do on the board: the field's value (the same
// groups as the board's columns) or the assignee. With marks it acts on the marked tasks.

// moveLabel is the label of m: what it changes in the open list or board.
func (m *Model) moveLabel() string {
	if m.sectionsNotGroups() {
		switch g := m.list.grouping; g.Kind {
		case groupField, app.GroupByGitHubField:
			return tActMoveField.F(m.lang, g.Field.Name)
		case groupAssignee:
			return tActMoveAssignee.In(m.lang)
		}
	}
	return tActMoveSection.In(m.lang)
}

// moveHint is the short name of m in the footer while tasks are marked.
func (m *Model) moveHint() string {
	if m.sectionsNotGroups() {
		switch m.list.grouping.Kind {
		case groupField, app.GroupByGitHubField:
			return truncateRunes(m.list.grouping.Field.Name, 6)
		case groupAssignee:
			return tHintMoveAssignee.In(m.lang)
		}
	}
	return tHintMove.In(m.lang)
}

// moveOrRegroup is m: moves to a section, or changes what the tasks are grouped by.
func (m *Model) moveOrRegroup() tea.Cmd {
	if m.sectionsNotGroups() {
		switch g := m.list.grouping; g.Kind {
		case groupAssignee:
			return orMarked((*Model).bulkAssignee, (*Model).openAssigneePicker)(m)
		case groupField, app.GroupByGitHubField:
			return m.openGroupValuePicker(g)
		}
	}
	if m.onGitHubScope() || (m.actionTask() != nil && m.actionTask().GitHub != nil) { // not grouped
		m.status = tGitHubReadOnly.In(m.lang)
		return nil
	}
	return orMarked((*Model).bulkMove, func(m *Model) tea.Cmd { m.openSectionPicker(); return nil })(m)
}

// openGroupValuePicker lets the user choose the group (an option of the field g, or 未設定)
// to move the marked tasks, or the selected one, to: the board's columns that a card can
// be moved to with H / L.
func (m *Model) openGroupValuePicker(g grouping) tea.Cmd {
	tasks := m.markedTasks()
	var task readmodel.TaskSummary
	if len(tasks) == 0 {
		t := m.actionTask()
		if t == nil {
			return nil
		}
		task, tasks = *t, nil
	}
	groups, bucket := projectGroups(m.lang, m.currentScope(), g, nil)
	p := &picker{kind: pickGroupValue, title: tFieldTitle.F(m.lang, g.Field.Name, truncateRunes(task.Name, 30)), task: task}
	if tasks != nil {
		p.setBulk(tasks, tBulkFieldTitle, m.lang, g.Field.Name)
	}
	current := -1
	if tasks == nil {
		current = bucket(task)
	}
	for i, gr := range groups {
		if !gr.Settable {
			continue
		}
		item := pickerItem{label: gr.Name, value: gr.Key}
		if i == current {
			item.hint = tCurrent.In(m.lang)
			p.cursor = len(p.items)
		}
		p.items = append(p.items, item)
		p.groups = append(p.groups, gr)
	}
	m.picker = p
	return nil
}

// groupValueChosen moves the tasks of p (pickGroupValue) to the group chosen: one task as
// H / L moves its card, the marked ones after the confirmation.
func (m *Model) groupValueChosen(p *picker, item pickerItem) tea.Cmd {
	i := slices.IndexFunc(p.groups, func(g taskGroup) bool { return g.Key == item.value })
	gr := m.list.grouping
	if i >= 0 && gr.Kind == app.GroupByGitHubField {
		if p.bulk == nil {
			return m.moveCard(p.task, p.groups[i])
		}
		f := readmodel.GitHubFieldValue{ID: gr.Field.GID, Name: gr.Field.Name}
		return m.changeGitHubField(p.bulk, f, p.groups[i].Value, p.groups[i].Name, true, 0)
	}
	if i < 0 || gr.Kind != groupField {
		return nil
	}
	if p.bulk == nil {
		return m.moveCard(p.task, p.groups[i])
	}
	var value any
	if v := p.groups[i].Value; v != "" {
		value = v
	}
	return m.askField(p.bulk, groupFieldView(gr), value, p.groups[i].Name)
}

// groupFieldView is the field grouped by, as a field to set.
func groupFieldView(g grouping) readmodel.CustomFieldView {
	return readmodel.CustomFieldView{GID: g.Field.GID, Name: g.Field.Name, Type: readmodel.CFEnum, Editable: g.Field.Editable}
}
