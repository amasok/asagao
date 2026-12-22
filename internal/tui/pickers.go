package tui

import (
	"fmt"
	"slices"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/amasok/asagao/internal/app"
	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/readmodel"
)

// Choosers for fields that have a fixed set of values, so nothing has to be typed:
// due date (common dates + "日付を入力…"), the list filter and the task's tags.

// chooserState is what a chooser acts on that outlives it: the next chooser or prompt of
// the same change reads it.
type chooserState struct {
	tags           []readmodel.TagCount  // the tags the tag manager shows (sectiontags.go)
	tag            readmodel.TagCount    // the tag being changed
	timeTask       readmodel.TaskSummary // the task whose time entries are shown (timetracking.go)
	newProjectName string                // pickTeam: the project to create (projects.go)
	sectionProject string                // project whose sections to choose from (detail project line)
}

// --- due date ---

func (m *Model) openDuePicker() tea.Cmd {
	t := m.actionTask()
	if t == nil {
		return nil
	}
	m.openDuePickerFor(*t)
	return nil
}

func (m *Model) openDuePickerFor(t readmodel.TaskSummary) {
	p := &picker{kind: pickDue, title: tDueTitle.F(m.lang, truncateRunes(t.Name, 30)), task: t, items: m.dateItems()}
	p.cursor = markCurrent(m.lang, p.items, t.DueOn)
	m.picker = p
}

// dueItems are the choices of the due date picker: common dates, "日付を入力…" (value "?")
// and "期日なし" (value "").
func dueItems(l i18n.Lang, now time.Time) []pickerItem {
	day := func(d time.Time) string { return d.Format(time.DateOnly) }
	label := func(name i18n.Text, d time.Time) string {
		return padRight(name.In(l), 12) + fmt.Sprintf("%s(%s)", d.Format("1/2"), i18n.Weekday(l, d.Weekday()))
	}
	saturday := now.AddDate(0, 0, (int(time.Saturday)-int(now.Weekday())+7)%7)
	monday := now.AddDate(0, 0, (int(time.Monday)-int(now.Weekday())+7)%7)
	if monday.Format(time.DateOnly) == now.Format(time.DateOnly) {
		monday = monday.AddDate(0, 0, 7)
	}
	options := []struct {
		name i18n.Text
		d    time.Time
	}{
		{tDueToday, now}, {tDueTomorrow, now.AddDate(0, 0, 1)}, {tDueDayAfter, now.AddDate(0, 0, 2)},
		{tDueWeekend, saturday}, {tDueNextMonday, monday}, {tDueInWeek, now.AddDate(0, 0, 7)},
		{tDueIn2Weeks, now.AddDate(0, 0, 14)}, {tDueInMonth, now.AddDate(0, 1, 0)},
	}
	var items []pickerItem
	for _, o := range options {
		items = append(items, pickerItem{label: label(o.name, o.d), value: day(o.d)})
	}
	return append(items, pickerItem{label: tDueType.In(l), value: "?"}, pickerItem{label: tDueNone.In(l), value: ""})
}

func (m *Model) setDue(t readmodel.TaskSummary, due string) tea.Cmd {
	status := tDueSet.F(m.lang, longDue(m.lang, due, ""))
	if due == "" {
		status = tDueCleared.F(m.lang, t.Name)
	}
	return m.updateTask(t, app.TaskUpdate{Due: &due}, status)
}

func (m *Model) startDuePrompt(t readmodel.TaskSummary) tea.Cmd {
	m.openPrompt(promptDue)
	m.prompt.dueTask, m.prompt.bulkDue = t, nil
	due := t.DueOn
	if f, ok := m.awaitingField(t.GID, "due_on"); ok { // Asana's value, not the agent's (approval.go)
		due, _ = f.Base.(string)
		m.prompt.notice = tApvEditNotice.F(m.lang, shortID(f.ApprovalID))
	}
	m.prompt.input.SetValue(due)
	m.prompt.input.CursorEnd()
	return m.prompt.input.Focus()
}

func (m *Model) submitDue(input string) tea.Cmd {
	// the prompt is closed: its marked tasks are done with even if the date is wrong
	tasks := m.prompt.bulkDue
	m.prompt.bulkDue = nil
	due, err := app.ParseDue(input, m.deps.Now())
	if err != nil {
		return func() tea.Msg { return writeDoneMsg{err: err} }
	}
	if tasks != nil {
		return m.askDue(tasks, due)
	}
	return m.setDue(m.prompt.dueTask, due)
}

// --- list filter ---

// openFilterPicker lists the two things f chooses (design.md 1 章): the status, and whose
// tasks are shown where Asana's and the local-only ones mix (disabled elsewhere, with why).
// The cursor is on the status now (below the first heading).
func (m *Model) openFilterPicker() tea.Cmd {
	l := m.lang
	p := &picker{kind: pickFilter, title: tFilterPickTitle.In(l), cursor: 1 + int(m.list.filter)}
	p.items = append(p.items, pickerItem{label: tFilterGroupStatus.In(l), header: true})
	for f := range filterCount {
		item := pickerItem{label: f.Label(l), value: filterValueStatus + fmt.Sprint(int(f))}
		if f == m.list.filter {
			item.hint = tCurrent.In(l)
		}
		p.items = append(p.items, item)
	}
	p.items = append(p.items, pickerItem{label: tFilterGroupWhere.In(l), header: true})
	applies := m.whereApplies()
	for w := range whereCount {
		item := pickerItem{label: w.label(l), value: filterValueWhere + w.name()}
		switch {
		case !applies: // (why it cannot be chosen comes first: one hint)
			item.disabled, item.hint = true, tWhereProjectsOnly.In(l)
		case w == *m.whereOfList():
			item.hint = tCurrent.In(l)
		}
		p.items = append(p.items, item)
	}
	p.items = append(p.items, m.deskFilterItems()...) // (Issue #296)
	m.picker = p
	return nil
}

// The prefixes of the values of f's chooser.
const (
	filterValueStatus = "status:"
	filterValueWhere  = "where:"
)

// chooseFilter puts the item of f's chooser chosen into the list and reloads it.
func (m *Model) chooseFilter(value string) tea.Cmd {
	if ours, ok := m.chooseDeskFilter(value); ours {
		if !ok {
			return nil
		}
		return m.loadTasks()
	}
	if s, ok := strings.CutPrefix(value, filterValueWhere); ok {
		i := slices.Index(readmodel.ViewWheres, s)
		if i < 0 {
			return nil
		}
		*m.whereOfList() = listWhere(i)
		return m.loadTasks()
	}
	var f int
	if _, err := fmt.Sscan(strings.TrimPrefix(value, filterValueStatus), &f); err != nil || f < 0 || f >= int(filterCount) {
		return nil
	}
	m.list.filter = filterMode(f)
	return m.loadTasks()
}

// --- tags of a task (multi-select) ---

type taskTagsMsg struct {
	task readmodel.TaskSummary
	all  []readmodel.TagCount
	has  map[string]bool
	err  error
}

func (m *Model) openTagEditor() tea.Cmd {
	t := m.actionTask()
	if t == nil {
		return nil
	}
	return m.openTagEditorFor(*t)
}

func (m *Model) openTagEditorFor(task readmodel.TaskSummary) tea.Cmd {
	st := m.deps.App
	return func() tea.Msg {
		all, err := st.Query().ListTags(m.ctx)
		if err != nil {
			return taskTagsMsg{err: err}
		}
		mine, err := st.Query().TaskTags(m.ctx, task.GID)
		has := map[string]bool{}
		for _, r := range mine {
			has[r.GID] = true
		}
		return taskTagsMsg{task: task, all: all, has: has, err: err}
	}
}

func (m *Model) showTagEditor(msg taskTagsMsg) {
	cursor := 0
	if m.picker != nil && m.picker.kind == pickTags {
		cursor = m.picker.cursor // refresh in place after a toggle
	}
	p := &picker{kind: pickTags, title: tTagsTitle.F(m.lang, truncateRunes(msg.task.Name, 30)), task: msg.task, cursor: cursor}
	for _, tag := range msg.all {
		mark := "[ ]"
		if msg.has[tag.GID] {
			mark = "[✓]"
		}
		p.items = append(p.items, pickerItem{label: mark + " #" + tag.Name, value: tag.GID, checked: msg.has[tag.GID]})
	}
	p.items = append(p.items, pickerItem{label: tTagNew.In(m.lang), value: "+", keep: true}) // (to make the tag looked for)
	if m.act != nil {
		p.items = append(p.items, pickerItem{label: tWinTagsEdit.In(m.lang), value: tagsManage})
	}
	p.cursor = min(p.cursor, len(p.items)-1)
	if m.picker != nil && m.picker.kind == pickTags {
		p.carrySearch(m.picker)
	}
	m.picker = p
}

func (m *Model) toggleTag(t readmodel.TaskSummary, item pickerItem) tea.Cmd {
	relations := m.relations(m.deps.Now())
	return func() tea.Msg {
		if err := relations.SetTag(m.ctx, t.GID, item.value, !item.checked); err != nil {
			return writeDoneMsg{err: err}
		}
		return tagToggledMsg{task: t}
	}
}

type tagToggledMsg struct{ task readmodel.TaskSummary }

func (m *Model) startNewTag(t readmodel.TaskSummary) tea.Cmd {
	m.openPrompt(promptNewTag)
	m.prompt.tagTask = t
	return m.prompt.input.Focus()
}

func (m *Model) submitNewTag(name string) tea.Cmd {
	relations, t, l := m.relations(m.deps.Now()), m.prompt.tagTask, m.lang
	return func() tea.Msg {
		if err := relations.AddNewTag(m.ctx, t.GID, name); err != nil {
			return writeDoneMsg{err: err}
		}
		return writeDoneMsg{status: tTagAdded.F(l, name)}
	}
}
