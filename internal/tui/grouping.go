package tui

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/amasok/asagao/internal/app"
	"github.com/amasok/asagao/internal/domain/tag"
	"github.com/amasok/asagao/internal/readmodel"
)

// What a project's list and board are grouped by (#94): its sections (as before), a
// single-choice custom field of the project, or the assignee. The choice is kept per
// project in the local store, so it stays after a restart. My Tasks, the inbox and
// search results are grouped as before.

type groupKind int

const (
	groupSection groupKind = iota
	groupField
	groupAssignee
)

// grouping is what the tasks of a project are grouped by.
type grouping struct {
	kind  groupKind
	field readmodel.GroupField // groupField
}

// The stored form of a grouping ("" = sections).
const (
	groupByAssignee    = "assignee"
	groupByFieldPrefix = "field:"
)

func (g grouping) raw() string {
	switch g.kind {
	case groupField:
		return groupByFieldPrefix + g.field.GID
	case groupAssignee:
		return groupByAssignee
	}
	return ""
}

// label is the grouping as the header and the chooser show it.
func (g grouping) label() string {
	switch g.kind {
	case groupField:
		return g.field.Name
	case groupAssignee:
		return "担当者"
	}
	return "セクション"
}

// resolveGrouping reads what project is grouped by. A field that is no longer attached
// to the project, no longer a single-choice field or read-only falls back to sections.
func resolveGrouping(ctx context.Context, st *app.UseCases, project string) grouping {
	raw, err := st.ViewState().GroupBy(ctx, project)
	if err != nil {
		return grouping{}
	}
	switch {
	case raw == groupByAssignee:
		return grouping{kind: groupAssignee}
	case strings.HasPrefix(raw, groupByFieldPrefix):
		gid := strings.TrimPrefix(raw, groupByFieldPrefix)
		fields, err := st.Query().ProjectGroupFields(ctx, project)
		if err != nil {
			return grouping{}
		}
		for _, f := range fields {
			if f.GID == gid && f.Editable {
				return grouping{kind: groupField, field: f}
			}
		}
	}
	return grouping{}
}

// taskGroup is a group of a project's tasks: a header in the list, a column on the board.
type taskGroup struct {
	key, name string
	color     string // Asana's color name of an enum option ("" none)
	// value is what a card moved here gets: the section gid, the option gid, the user gid
	// ("" for 未設定 / 未割り当て); settable says a card can be moved here at all.
	value    string
	settable bool
	// keepList / keepBoard: shown when it has no tasks (in the list / on the board)
	keepList, keepBoard bool
}

// projectGroups returns the groups of a project's tasks under g, in order, and the group
// of each task.
func projectGroups(sc scope, g grouping, tasks []readmodel.TaskSummary) ([]taskGroup, func(readmodel.TaskSummary) int) {
	switch g.kind {
	case groupField:
		return fieldGroups(g.field, tasks)
	case groupAssignee:
		return assigneeGroups(tasks)
	}
	groups := make([]taskGroup, 0, len(sc.sections)+1)
	index := map[string]int{}
	for _, s := range sc.sections {
		index[s.GID] = len(groups)
		// Empty sections are shown too (as in Asana), so they can be renamed, moved or deleted.
		groups = append(groups, taskGroup{key: s.GID, name: s.Name, value: s.GID, settable: true, keepList: true, keepBoard: true})
	}
	other := len(groups)
	groups = append(groups, taskGroup{key: "other", name: "その他"})
	return groups, func(t readmodel.TaskSummary) int {
		for _, m := range t.Memberships {
			if m.ProjectGID == sc.project {
				if i, ok := index[m.SectionGID]; ok {
					return i
				}
			}
		}
		return other
	}
}

// taskEnumValue is the option gid task t has in field ("" none).
func taskEnumValue(t readmodel.TaskSummary, field string) string {
	for _, f := range t.CustomFields {
		if f.GID == field {
			if v, ok := f.Value.(string); ok {
				return v
			}
		}
	}
	return ""
}

// fieldGroups groups by the options of an enum field, in Asana's order and colors. A
// disabled option is shown only while tasks have it; tasks with no value are under
// 未設定, last.
func fieldGroups(f readmodel.GroupField, tasks []readmodel.TaskSummary) ([]taskGroup, func(readmodel.TaskSummary) int) {
	prefix := groupByFieldPrefix + f.GID + ":"
	groups := make([]taskGroup, 0, len(f.Options)+1)
	index := map[string]int{}
	for _, o := range f.Options {
		index[o.GID] = len(groups)
		groups = append(groups, taskGroup{key: prefix + o.GID, name: o.Name, color: o.Color, value: o.GID,
			settable: o.Enabled, keepList: o.Enabled, keepBoard: o.Enabled})
	}
	// values whose option is not known (yet): their own group, not settable
	for _, t := range tasks {
		if v := taskEnumValue(t, f.GID); v != "" {
			if _, ok := index[v]; !ok {
				index[v] = len(groups)
				name := v
				for _, cf := range t.CustomFields {
					if cf.GID == f.GID && cf.Display != "" {
						name = cf.Display
					}
				}
				groups = append(groups, taskGroup{key: prefix + v, name: name})
			}
		}
	}
	none := len(groups)
	groups = append(groups, taskGroup{key: prefix + "none", name: "未設定", settable: true, keepBoard: true})
	return groups, func(t readmodel.TaskSummary) int {
		if i, ok := index[taskEnumValue(t, f.GID)]; ok {
			return i
		}
		return none
	}
}

// assigneeGroups groups by assignee, by name; unassigned tasks are under 未割り当て, last.
func assigneeGroups(tasks []readmodel.TaskSummary) ([]taskGroup, func(readmodel.TaskSummary) int) {
	var users []readmodel.UserRef
	for _, t := range tasks {
		if t.Assignee != nil && t.Assignee.GID != "" && !slices.ContainsFunc(users, func(u readmodel.UserRef) bool { return u.GID == t.Assignee.GID }) {
			users = append(users, readmodel.UserRef{GID: t.Assignee.GID, Name: t.Assignee.Name})
		}
	}
	slices.SortStableFunc(users, func(a, b readmodel.UserRef) int {
		return cmp.Or(strings.Compare(a.Name, b.Name), strings.Compare(a.GID, b.GID))
	})
	groups := make([]taskGroup, 0, len(users)+1)
	index := map[string]int{}
	for _, u := range users {
		index[u.GID] = len(groups)
		name := u.Name
		if name == "" {
			name = u.GID
		}
		groups = append(groups, taskGroup{key: "assignee:" + u.GID, name: name, value: u.GID, settable: true})
	}
	none := len(groups)
	groups = append(groups, taskGroup{key: "assignee:none", name: "未割り当て", settable: true, keepBoard: true})
	return groups, func(t readmodel.TaskSummary) int {
		if t.Assignee != nil {
			if i, ok := index[t.Assignee.GID]; ok {
				return i
			}
		}
		return none
	}
}

// --- colors ---

// optionColors are Asana's colors of enum options (and tags), by the name its GET answers.
var optionColors = map[string]string{
	"red": "#e8384f", "orange": "#fd612c", "yellow-orange": "#fd9a00", "yellow": "#eec300",
	"yellow-green": "#a4cf30", "green": "#62d26f", "blue-green": "#37c5ab", "aqua": "#20aaea",
	"blue": "#4186e0", "indigo": "#7a6ff0", "purple": "#aa62e3", "magenta": "#e362e3",
	"hot-pink": "#ea4e9d", "pink": "#fc91ad", "cool-gray": "#8da3a6",
}

// colorDot is a dot in the Asana color c, or "" when c is none or unknown.
func colorDot(c string) string {
	hex, ok := optionColors[tag.CanonicalColor(c)]
	if !ok {
		return ""
	}
	return lipgloss.NewStyle().Foreground(lipgloss.Color(hex)).Render("●") + " "
}

// --- choosing ---

type groupFieldsMsg struct {
	project string
	fields  []readmodel.GroupField
	current grouping
	err     error
}

type groupBySetMsg struct {
	project, label string
	err            error
}

// openGroupByPicker lets the user choose what the open project is grouped by.
func (m *Model) openGroupByPicker() tea.Cmd {
	project := m.currentProject()
	if project == "" || m.currentScope().kind != scopeProject {
		m.status = "グループ分けはプロジェクトを開いて選んでください"
		return nil
	}
	st := m.deps.App
	return func() tea.Msg {
		fields, err := st.Query().ProjectGroupFields(m.ctx, project)
		return groupFieldsMsg{project: project, fields: fields, current: resolveGrouping(m.ctx, st, project), err: err}
	}
}

func (m *Model) showGroupByPicker(msg groupFieldsMsg) {
	if msg.project != m.currentProject() {
		return
	}
	p := &picker{kind: pickGroupBy, title: "グループ分けの基準（リストとボード）", project: msg.project}
	add := func(item pickerItem) {
		if item.value == msg.current.raw() {
			item.hint = strings.TrimSpace("現在  " + item.hint)
			p.cursor = len(p.items)
		}
		p.items = append(p.items, item)
	}
	add(pickerItem{label: "セクション", value: ""})
	for _, f := range msg.fields {
		item := pickerItem{label: "フィールド: " + f.Name, value: groupByFieldPrefix + f.GID}
		if !f.Editable {
			item.hint, item.checked = "読み取り専用のため選べません", true // checked: not choosable
		}
		add(item)
	}
	add(pickerItem{label: "担当者", value: groupByAssignee})
	m.picker = p
}

// setGroupBy stores the grouping chosen for project and shows the list again.
func (m *Model) setGroupBy(project string, item pickerItem) tea.Cmd {
	if item.checked { // a read-only field
		m.status = "「" + strings.TrimPrefix(item.label, "フィールド: ") + "」は読み取り専用なので、グループ分けには使えません"
		return nil
	}
	st, raw := m.deps.App, item.value
	label := strings.TrimPrefix(item.label, "フィールド: ")
	return func() tea.Msg {
		return groupBySetMsg{project: project, label: label, err: st.ViewState().SetGroupBy(m.ctx, project, raw)}
	}
}

// updateGrouping handles the messages of this file.
func (m *Model) updateGrouping(msg tea.Msg) (tea.Cmd, bool) {
	switch msg := msg.(type) {
	case groupFieldsMsg:
		if msg.err != nil {
			m.status = "カスタムフィールドを読み込めませんでした: " + msg.err.Error()
		} else {
			m.showGroupByPicker(msg)
		}
		return nil, true
	case groupBySetMsg:
		if msg.err != nil {
			m.status = "エラー: " + msg.err.Error()
			return nil, true
		}
		m.status = fmt.Sprintf("「%s」でグループ分けします", msg.label)
		if msg.project != m.currentProject() {
			return nil, true
		}
		m.board.col, m.board.row, m.board.colOffset = 0, 0, 0
		return m.loadTasks(), true
	}
	return nil, false
}
