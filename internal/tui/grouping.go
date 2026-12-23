package tui

import (
	"context"
	"fmt"
	"slices"
	"strconv"
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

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
// groupings is the one or two axes of a project's list, outer first (#241); the board
// uses the first only.
type (
	grouping  = app.Grouping
	groupings = app.Groupings
	taskGroup = app.TaskGroup
)

const (
	groupSection  = app.GroupBySection
	groupField    = app.GroupByField
	groupAssignee = app.GroupByAssignee
)

// resolveGrouping reads what project is grouped by: one axis or two (app.StoredGroupings).
// A field that is no longer attached to the project, no longer a single-choice field or
// read-only is dropped (one axis falls back to sections); a local project (the desk) is
// always grouped by its sections (its tasks have no assignee or custom fields), a GitHub
// Project by one axis only (design 6 章).
func resolveGrouping(ctx context.Context, st *app.UseCases, project string) groupings {
	if project == "" || !app.Can(project, capability.OpGroupBy) {
		return nil
	}
	raw, err := st.ViewState().GroupBy(ctx, project)
	if app.OnGitHub(project) { // by its Status unless another is chosen (ghprojects.go)
		first, _, _ := strings.Cut(raw, ",") // one axis only
		g, _ := st.Query().GitHubGrouping(ctx, project, first)
		return groupings{g}
	}
	if err != nil || raw == "" {
		return nil
	}
	if g := app.StoredGrouping(raw, nil); g.Kind == groupAssignee { // needs no field
		return groupings{g}
	}
	fields, err := st.Query().ProjectGroupFields(ctx, project)
	if err != nil {
		return nil
	}
	return app.StoredGroupings(raw, fields)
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
	return sc.kind == scopeProject && m.search.query == "" && m.list.saved == nil && m.list.grouping.First().Kind != groupSection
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
// the color dot, the name; a header of the second of two axes indented (design 3.1).
func headerText(r row) string {
	if r.collapsed {
		return fmt.Sprintf("%s%s %s%s (%d)", r.indent(), markFolded, dotText(r.color), lineName(r.header), r.count)
	}
	return r.indent() + markExpanded + " " + dotText(r.color) + lineName(r.header)
}

// headingText is headerText in the keymap in force: in verbs the count is always there
// ("▾ 作業中  4", boards 2-1 and 8-4), and the group's color is not.
func (m *Model) headingText(r row) string {
	if !m.verbs() || r.key == "" {
		return headerText(r)
	}
	mark := markExpanded
	if r.collapsed {
		mark = markFolded
	}
	return fmt.Sprintf("%s%s %s  %d", r.indent(), mark, lineName(r.header), r.count)
}

// headingLine is r's header drawn w wide: in verbs its name in the accent and the count
// faint (boards 1-1 and 1-3).
func (m *Model) headingLine(r row, w int) string {
	text := ansi.Truncate(m.headingText(r), w, "…")
	if !m.verbs() || r.key == "" {
		return withDot(m.st.sectionHeader, text, r.color)
	}
	name := strings.TrimSuffix(text, fmt.Sprintf("  %d", r.count))
	return m.st.paneTitle.Render(name) + m.st.dim.Render(text[len(name):])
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
	current groupings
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
	current := msg.current.First().Stored() // (the second is chosen in the second step)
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
	if !app.Can(msg.project, capability.OpGroupBy) { // a local project: its sections only
		section := tGroupSection.In(m.lang)
		add(pickerItem{label: section, value: "", name: section})
		m.picker = p
		return
	}
	// An Asana project: the first of two steps (design 2 章).
	p.title = tGroupByTitle1.In(m.lang)
	p.groupBy = &groupByChoice{fields: msg.fields, current: msg.current}
	for _, it := range m.groupAxisItems(msg.fields, grouping{}, false) {
		add(it)
	}
	if msg.refused { // why no field is offered: not that the project has none
		m.status = tGroupFieldsPlan.In(m.lang)
	}
	m.picker = p
}

// groupByChoice is what the grouping chooser of an Asana project carries from its first
// step (pickGroupBy) to its second (pickGroupBy2).
type groupByChoice struct {
	fields  []readmodel.GroupField
	current groupings
	first   grouping // pickGroupBy2: the first axis chosen
}

// groupAxisItems are the axes the chooser offers: sections, the project's single-choice
// fields (a read-only one shown but not choosable) and the assignee, in this order; with
// skip, all but first. Their value is the axis's Grouping.Stored.
func (m *Model) groupAxisItems(fields []readmodel.GroupField, first grouping, skip bool) []pickerItem {
	var items []pickerItem
	add := func(g grouping, item pickerItem) {
		if skip && g.Kind == first.Kind && g.Field.GID == first.Field.GID {
			return
		}
		items = append(items, item)
	}
	section := tGroupSection.In(m.lang)
	add(grouping{}, pickerItem{label: section, value: "", name: section})
	for _, f := range fields {
		g := grouping{Kind: groupField, Field: f}
		item := pickerItem{label: tGroupField.F(m.lang, f.Name), value: g.Stored(), name: f.Name}
		if !f.Editable {
			item.hint, item.checked = tGroupReadOnlyHint.In(m.lang), true // checked: not choosable
		}
		add(g, item)
	}
	assignee := tGroupAssignee.In(m.lang)
	g := grouping{Kind: groupAssignee}
	add(g, pickerItem{label: assignee, value: g.Stored(), name: assignee})
	return items
}

// groupByFirstChosen is enter in the chooser's first step: for an Asana project, the second
// step (what to group the first axis's groups by, or 分けない); else the grouping is set.
// Nothing is stored before the second step's enter; its esc leaves the grouping as it was.
func (m *Model) groupByFirstChosen(p *picker, item pickerItem) tea.Cmd {
	if p.groupBy == nil || item.checked { // a local or GitHub project; a read-only field
		return m.setGroupBy(p.project, item)
	}
	c := *p.groupBy
	c.first = app.StoredGrouping(item.value, c.fields)
	firstLabel := c.first.Label(m.lang)
	q := &picker{kind: pickGroupBy2, title: tGroupByTitle2.F(m.lang, firstLabel), project: p.project, groupBy: &c}
	// the second axis now: marked 現在 when the first stays as it is
	current := "-" // (no item has it)
	if c.current.First().Stored() == item.value {
		current = ""
		if c.current.Nested() {
			current = c.current[1].Stored()
			if current == "" {
				current = "section"
			}
		}
	}
	none := tGroupNoSecond.In(m.lang)
	items := []pickerItem{{label: none, value: item.value, name: firstLabel}}
	if current == "" {
		items[0].hint = tCurrent.In(m.lang)
	}
	for _, it := range m.groupAxisItems(c.fields, c.first, true) {
		axis := it.value
		if axis == "" {
			axis = "section"
		}
		if axis == current {
			it.hint = strings.TrimSpace(tCurrent.In(m.lang) + "  " + it.hint)
			q.cursor = len(items)
		}
		if !it.checked {
			second := app.StoredGrouping(it.value, c.fields)
			gs := groupings{c.first, second}
			it.value, it.name = gs.Stored(), gs.Label(m.lang)
		}
		items = append(items, it)
	}
	q.items = items
	m.picker = q
	return nil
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

// nestedList reports whether m works on two axes: a project's list (or timeline) grouped
// by two, not searched; the board uses the first axis only (design 4).
func (m *Model) nestedList() bool {
	if len(m.scopes) == 0 { // not started (ActionIDs)
		return false
	}
	sc := m.currentScope()
	return sc.kind == scopeProject && m.search.query == "" && m.list.saved == nil && m.list.grouping.Nested() && !m.boardActive()
}

// moveLabel is the label of m: what it changes in the open list or board.
func (m *Model) moveLabel() string {
	if m.nestedList() {
		return tActMoveGrouped.In(m.lang)
	}
	if m.sectionsNotGroups() {
		switch g := m.list.grouping.First(); g.Kind {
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
	if m.nestedList() {
		return tHintMoveGrouped.In(m.lang)
	}
	if m.sectionsNotGroups() {
		switch m.list.grouping.First().Kind {
		case groupField, app.GroupByGitHubField:
			return truncateRunes(m.list.grouping.First().Field.Name, 6)
		case groupAssignee:
			return tHintMoveAssignee.In(m.lang)
		}
	}
	return tHintMove.In(m.lang)
}

// moveOrRegroup is m: moves to a section, or changes what the tasks are grouped by.
func (m *Model) moveOrRegroup() tea.Cmd {
	if m.nestedList() {
		return m.pickGroupAxis()
	}
	var axis grouping // sections
	if m.sectionsNotGroups() {
		axis = m.list.grouping.First()
	}
	return m.moveAlong(axis)
}

// moveAlong is m for one axis: the chooser of its value (a section, an option of the
// field, an assignee) for the marked tasks or the selected one.
func (m *Model) moveAlong(axis grouping) tea.Cmd {
	switch axis.Kind {
	case groupAssignee:
		return orMarked((*Model).bulkAssignee, (*Model).openAssigneePicker)(m)
	case groupField, app.GroupByGitHubField:
		return m.openGroupValuePicker(axis)
	}
	if m.onGitHubScope() || (m.actionTask() != nil && m.actionTask().GitHub != nil) { // not grouped
		m.status = tGitHubReadOnly.In(m.lang)
		return nil
	}
	// In a local project an Asana subtask opened under a reference has no section there:
	// refused at once (the detail's task is checked against the desk when moved, moveLink).
	if _, local := m.localScope(); local && len(m.markedTasks()) == 0 && m.onOpenedSubtask() {
		if t := m.actionTask(); t != nil && !t.Place.IsDesk() {
			m.status = tLinkSubtaskNoMove.In(m.lang)
			return nil
		}
	}
	return orMarked((*Model).bulkMove, func(m *Model) tea.Cmd { m.openSectionPicker(); return nil })(m)
}

// pickGroupAxis is m in a list of two axes (design 3.3): first which axis to change (the
// cursor on the first, as the board's H / L), then that axis's chooser (moveAlong).
// Without marks nor a task under the cursor (a header) it says so instead.
func (m *Model) pickGroupAxis() tea.Cmd {
	if len(m.markedTasks()) == 0 && m.actionTask() == nil {
		m.status = tMoveNoTask.In(m.lang)
		return nil
	}
	gs := slices.Clone(m.list.grouping)
	p := &picker{kind: pickGroupAxis, title: tMoveAxisTitle.In(m.lang), axes: gs}
	for i, g := range gs {
		p.items = append(p.items, pickerItem{label: tMoveAxisLevel.F(m.lang, i+1, g.Label(m.lang)), value: strconv.Itoa(i)})
	}
	m.picker = p
	return nil
}

// groupAxisChosen opens the chooser of the axis chosen in p (pickGroupAxis).
func (m *Model) groupAxisChosen(p *picker, item pickerItem) tea.Cmd {
	i, err := strconv.Atoi(item.value)
	if err != nil || i < 0 || i >= len(p.axes) {
		return nil
	}
	return m.moveAlong(p.axes[i])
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
	p := &picker{kind: pickGroupValue, title: tFieldTitle.F(m.lang, g.Field.Name, truncateRunes(task.Name, 30)), task: task, axis: g}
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
	gr := p.axis // the axis chosen (design 3.3), not necessarily the list's first
	if i >= 0 && gr.Kind == app.GroupByGitHubField {
		if p.bulk == nil {
			return m.moveCard(p.task, gr, p.groups[i])
		}
		f := readmodel.GitHubFieldValue{ID: gr.Field.GID, Name: gr.Field.Name}
		return m.changeGitHubField(p.bulk, f, p.groups[i].Value, p.groups[i].Name, true, 0)
	}
	if i < 0 || gr.Kind != groupField {
		return nil
	}
	if p.bulk == nil {
		return m.moveCard(p.task, gr, p.groups[i])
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
