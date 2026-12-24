package tui

import (
	"fmt"
	"slices"
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/amasok/asagao/internal/app"
	"github.com/amasok/asagao/internal/readmodel"
)

// Choosers for fields that have a fixed set of values, so nothing has to be typed:
// due date (common dates + "日付を入力…"), the list filter and the task's tags.

// chooserState is what a chooser acts on that outlives it: the next chooser or prompt of
// the same change reads it.
type chooserState struct {
	tag            readmodel.TagCount    // the tag being renamed (sectiontags.go)
	timeTask       readmodel.TaskSummary // the task whose time entries are shown (timetracking.go)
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
	p := &picker{title: tDueTitle.F(m.lang, truncateRunes(t.Name, 30)), items: m.dateItems()}
	chooseDate(p.items, func(m *Model, due string) tea.Cmd { return m.setDue(t, due) },
		func(m *Model) tea.Cmd { return m.startDuePrompt(t) })
	p.cursor = markCurrent(m.lang, p.items, t.DueOn)
	m.picker = p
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
	return m.forHere(func() tea.Msg {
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
	})
}

func (m *Model) showTagEditor(msg taskTagsMsg) {
	p := &picker{keepOpen: true, remade: tagsOf(msg.task), title: tTagsTitle.F(m.lang, truncateRunes(msg.task.Name, 30))}
	for _, tag := range msg.all {
		mark := "[ ]"
		if msg.has[tag.GID] {
			mark = "[✓]"
		}
		item := pickerItem{label: mark + " #" + tag.Name, value: tag.GID, checked: msg.has[tag.GID]}
		item.act = func(m *Model) tea.Cmd { return m.toggleTag(msg.task, item) }
		p.items = append(p.items, item)
	}
	p.items = append(p.items, pickerItem{label: tTagNew.In(m.lang), value: "+", keep: true, act: func(m *Model) tea.Cmd { // (to make the tag looked for)
		m.picker = nil
		return m.startNewTag(msg.task)
	}})
	if m.act != nil {
		p.items = append(p.items, pickerItem{label: tWinTagsEdit.In(m.lang), act: func(m *Model) tea.Cmd { // (their names and colors)
			m.picker, m.act = nil, nil
			return m.openTagManager()
		}})
	}
	m.showAgain(p)
}

// tagsOf tells the chooser of t's tags (remade).
func tagsOf(t readmodel.TaskSummary) string { return "tags of " + t.GID }

// showAgain shows p, with the cursor and the words typed of the chooser open when that is the
// same one (remade), read again after one of its items was put on or off.
func (m *Model) showAgain(p *picker) {
	if old := m.picker; old.sameChooser(p.remade) {
		p.cursor = clamp(old.cursor, 0, len(p.items)-1)
		p.carrySearch(old)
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
