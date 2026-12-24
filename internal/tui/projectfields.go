package tui

import (
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/amasok/asagao/internal/app"
	"github.com/amasok/asagao/internal/readmodel"
	"github.com/amasok/asagao/internal/termsafe"
)

// Custom fields themselves (#37): adding an option to an enum field from its chooser
// ("＋ 選択肢を足して設定する…"), and adding a field of the workspace to the project, or
// removing it (space G). Both go through the outbox; what Asana refused (402 / 403) is not
// offered again.

// newOptionValue is the chooser item that adds an option.
const newOptionValue = "\x00new"

func (m *Model) fieldOptions(now time.Time) *app.FieldOptions {
	return m.deps.App.FieldOptions(func() time.Time { return now })
}

func (m *Model) projectFields(now time.Time) *app.ProjectFields {
	return m.deps.App.ProjectFields(func() time.Time { return now })
}

// startNewOption asks for the name of an option to add to field f and set on task t.
func (m *Model) startNewOption(t readmodel.TaskSummary, f readmodel.CustomFieldView) tea.Cmd {
	return m.openPrompt(promptState{mode: promptFieldOption, title: tNewOptionPrompt.F(m.lang, f.Name), hint: tNewOptionHint.In(m.lang),
		submit: func(m *Model, _ *promptState, name string) tea.Cmd { return m.setNewOption(t, f, name) }})
}

// setNewOption adds the option name to field f and sets it on t.
func (m *Model) setNewOption(t readmodel.TaskSummary, f readmodel.CustomFieldView, name string) tea.Cmd {
	options, l := m.fieldOptions(m.deps.Now()), m.lang
	return func() tea.Msg {
		display, err := options.SetWithNewOption(m.ctx, t.GID, f, name)
		if err != nil {
			return fieldSetMsg{task: t, field: f.GID, err: err}
		}
		return fieldSetMsg{task: t, field: f.GID, status: tFieldSetNewOption.F(l, f.Name, display, name)}
	}
}

// --- the project's fields ---

type projectFieldsMsg struct {
	project string
	fields  []readmodel.ProjectFieldView
	refused bool // Asana answered 402 to the project's field settings (Issue #238)
	err     error
}

func (m *Model) openProjectFields() tea.Cmd {
	project := m.currentProject()
	if project == "" {
		return nil
	}
	return m.forHere(m.loadProjectFields(project))
}

func (m *Model) loadProjectFields(project string) tea.Cmd {
	pf, st := m.projectFields(m.deps.Now()), m.deps.App
	return func() tea.Msg {
		if err := pf.Changeable(m.ctx, project); err != nil {
			return projectFieldsMsg{err: err}
		}
		gid, fields, err := pf.List(m.ctx, project, true)
		var refused bool
		if err == nil && len(fields) == 0 {
			refused, err = st.Query().ProjectCustomFieldsRefused(m.ctx, gid)
		}
		return projectFieldsMsg{project: project, fields: fields, refused: refused, err: err}
	}
}

func (m *Model) showProjectFields(msg projectFieldsMsg) {
	l := m.lang
	if len(msg.fields) == 0 {
		if msg.refused { // not that they are not fetched yet: the plan cannot read them
			m.status = tFieldsPlan.In(l)
		} else {
			m.status = tFieldsNotFetched.In(l)
		}
		return
	}
	p := &picker{keepOpen: true, remade: fieldsOf(msg.project), title: tProjectFieldsKeys.F(l, m.currentScope().name)}
	for _, f := range msg.fields {
		mark := map[bool]string{true: "[✓] ", false: "[ ] "}[f.Attached]
		item := pickerItem{label: mark + termsafe.String(f.Name), value: f.GID, checked: f.Attached, hint: f.Type}
		if f.Pending {
			item.hint = tUnsentSuffix.F(l, f.Type)
		}
		item.act = func(m *Model) tea.Cmd { return m.toggleProjectField(msg.project, item) }
		p.items = append(p.items, item)
	}
	m.showAgain(p)
}

// fieldsOf tells the chooser of the fields of project (remade).
func fieldsOf(project string) string { return "fields of " + project }

// toggleProjectField adds the field to the project, or (after asking) removes it.
func (m *Model) toggleProjectField(project string, item pickerItem) tea.Cmd {
	if item.checked {
		name := pickerName(item.label)
		field := item.value
		m.picker = newConfirm(m.lang, tFieldRemoveAsk.F(m.lang, name), nil,
			pickerItem{label: tFieldRemove.In(m.lang), hint: name, act: func(m *Model) tea.Cmd { return m.setProjectField(project, field, name, false) }})
		return nil
	}
	return m.setProjectField(project, item.value, pickerName(item.label), true)
}

// pickerName is a toggle item's label without its mark.
func pickerName(label string) string {
	for _, mark := range []string{"[✓] ", "[ ] "} {
		if len(label) >= len(mark) && label[:len(mark)] == mark {
			return label[len(mark):]
		}
	}
	return label
}

func (m *Model) setProjectField(project, field, name string, add bool) tea.Cmd {
	pf, l := m.projectFields(m.deps.Now()), m.lang
	reload := m.loadProjectFields(project)
	return func() tea.Msg {
		if err := pf.SetHere(m.ctx, project, field, add); err != nil {
			return writeDoneMsg{err: err}
		}
		status := tFieldAdded.F(l, name)
		if !add {
			status = tFieldRemoved.F(l, name)
		}
		msg := reload().(projectFieldsMsg)
		return projectFieldSetMsg{status: status, reload: msg}
	}
}

type projectFieldSetMsg struct {
	status string
	reload projectFieldsMsg
}

// updateProjectFields handles the messages of this file.
func (m *Model) updateProjectFields(msg tea.Msg) (tea.Cmd, bool) {
	switch msg := msg.(type) {
	case projectFieldsMsg:
		if msg.err != nil {
			m.status = tWriteError.F(m.lang, errText(m.lang, msg.err))
			return nil, true
		}
		m.showProjectFields(msg)
		return nil, true
	case projectFieldSetMsg:
		m.status = msg.status
		if m.picker.sameChooser(fieldsOf(msg.reload.project)) && msg.reload.err == nil {
			m.showProjectFields(msg.reload)
		}
		return m.afterWrite(), true
	}
	return nil, false
}
