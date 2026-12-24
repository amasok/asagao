package tui

import (
	"strconv"
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/amasok/asagao/internal/domain/plan"
	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/readmodel"
)

// Custom fields: shown in the detail view (enter changes one: a chooser for enum fields,
// a prompt for the others), as short badges in the list and on the board (the fields a
// project marks as important), and usable as a list filter (space F).

// fieldFilter keeps tasks whose custom field has a value ("" field: no filter).
type fieldFilter struct {
	field, fieldName, value string
}

func (f fieldFilter) label() string { return f.fieldName + "=" + f.value }

// matches is the filter as a TaskFilter's Fields (none when there is no filter).
func (f fieldFilter) matches() []readmodel.FieldMatch {
	switch {
	case f.field == "":
		return nil
	case f.value == "":
		return []readmodel.FieldMatch{{Field: f.field}}
	}
	return []readmodel.FieldMatch{{Field: f.field, Values: []string{f.value}}}
}

// fieldBadgeParts are a task's important enum values, e.g. "高" (the list shows them
// without brackets, openspec tui-charm design-2.md 2.2).
func fieldBadgeParts(t *readmodel.TaskSummary) []string {
	var out []string
	for _, f := range t.CustomFields {
		if f.Important && f.Display != "" && (f.Type == readmodel.CFEnum || f.Type == readmodel.CFMultiEnum) {
			out = append(out, f.Display)
		}
	}
	return out
}

// editCustomField starts changing field f of task t.
func (m *Model) editCustomField(t readmodel.TaskSummary, f readmodel.CustomFieldView) tea.Cmd {
	if !f.Editable {
		m.status = tFieldReadOnly.F(m.lang, f.Name, f.Type)
		return nil
	}
	notice := ""
	if a, ok := m.awaitingField(t.GID, readmodel.AwaitingKey(f.GID)); ok { // Asana's value, not the agent's (approval.go)
		f.Value, f.Display = a.Base, a.Display
		notice = tApvEditNotice.F(m.lang, shortID(a.ApprovalID))
	}
	switch f.Type {
	case readmodel.CFEnum, readmodel.CFMultiEnum:
		m.showFieldPicker(t, f)
		if notice != "" {
			m.status = notice
		}
		return nil
	case readmodel.CFText:
		// The one-line prompt would make its line breaks spaces, and enter would set that
		// (Issue #187): refused, an append still goes after it.
		if strings.ContainsAny(fieldInput(f), "\r\n") {
			if m.act != nil { // (from the window of s: added to)
				return m.openAppendPrompt(t, f)
			}
			m.status = tFieldMultiline.F(m.lang, f.Name)
			return nil
		}
	}
	return m.openFieldPrompt(t, f, promptState{title: f.Name + ": ", hint: fieldPlaceholder(m.lang, f.Type), value: fieldInput(f), notice: notice})
}

// openFieldPrompt opens p, an input whose value replaces the one of field f of t (nothing
// typed clears it).
func (m *Model) openFieldPrompt(t readmodel.TaskSummary, f readmodel.CustomFieldView, p promptState) tea.Cmd {
	p.mode, p.clears = promptField, true
	p.submit = func(m *Model, _ *promptState, typed string) tea.Cmd { return m.setTypedField(t, f, typed) }
	if f.Type == readmodel.CFText {
		p.text, p.onTab = &textEdit{task: t, field: f}, (*Model).turnTextEdit
	}
	return m.openPrompt(p)
}

// fieldPlaceholder is the hint of the prompt for a value of a field of type typ.
func fieldPlaceholder(l i18n.Lang, typ string) string {
	switch typ {
	case readmodel.CFNumber:
		return tFieldHintNumber.In(l)
	case readmodel.CFDate:
		return tFieldHintDate.In(l)
	case readmodel.CFPeople:
		return tFieldHintPeople.In(l)
	}
	return tFieldHintText.In(l)
}

// fieldInput is a field's value as the prompt takes it back: the raw number (the display
// may be formatted, e.g. "¥1,000" or "50%"), the date without a time, else the display.
func fieldInput(f readmodel.CustomFieldView) string {
	switch v := f.Value.(type) {
	case float64:
		return strconv.FormatFloat(v, 'f', -1, 64)
	case string:
		if f.Type == readmodel.CFDate || f.Type == readmodel.CFText {
			return v
		}
	}
	return f.Display
}

// showFieldPicker opens the chooser of an enum field (multi_enum: toggles, stays open).
func (m *Model) showFieldPicker(t readmodel.TaskSummary, f readmodel.CustomFieldView) {
	if len(f.Options) == 0 && !(f.CanAddOption && m.planOK(plan.CustomFields)) {
		m.status = tFieldNoOptions.F(m.lang, f.Name)
		return
	}
	multi := f.Type == readmodel.CFMultiEnum
	p := &picker{title: tFieldTitle.F(m.lang, f.Name, truncateRunes(t.Name, 30))}
	if multi {
		p.keepOpen, p.remade = true, valuesOf(t, f)
		p.title += tFieldMultiKeys.In(m.lang)
	}
	set := func(value any) func(m *Model) tea.Cmd { // (one value: chosen at once)
		return func(m *Model) tea.Cmd { return m.setField(t, f, value, false) }
	}
	selected := map[string]bool{}
	switch v := f.Value.(type) {
	case string:
		selected[v] = true
	case []string:
		for _, g := range v {
			selected[g] = true
		}
	}
	for i, o := range f.Options {
		item := pickerItem{label: o.Name, value: o.GID, checked: selected[o.GID]}
		if multi {
			item.label = map[bool]string{true: "[✓] ", false: "[ ] "}[item.checked] + o.Name
			item.act = func(m *Model) tea.Cmd { return m.toggleFieldOption(p, t, f, o.GID) }
		} else {
			item.act = set(o.GID)
			if item.checked {
				item.hint = tCurrent.In(m.lang)
				p.cursor = i
			}
		}
		p.items = append(p.items, item)
	}
	if f.CanAddOption && m.planOK(plan.CustomFields) {
		p.items = append(p.items, pickerItem{label: tFieldAddOption.In(m.lang), value: newOptionValue,
			act: func(m *Model) tea.Cmd { m.picker = nil; return m.startNewOption(t, f) }})
	}
	if !multi {
		none := pickerItem{label: tFieldClear.In(m.lang), act: set(nil)}
		if len(selected) == 0 {
			none.hint = tCurrent.In(m.lang)
			p.cursor = len(p.items)
		}
		p.items = append(p.items, none)
	}
	if multi {
		m.showAgain(p)
		return
	}
	m.picker = p
}

// valuesOf tells the chooser of the values of field f of task t (remade).
func valuesOf(t readmodel.TaskSummary, f readmodel.CustomFieldView) string {
	return "values of " + fieldKey(t.GID, f.GID)
}

// fieldSetMsg reports a custom field change; reopen keeps a multi_enum chooser open.
type fieldSetMsg struct {
	task   readmodel.TaskSummary
	field  string
	status string
	reopen bool
	err    error
	// display is the value saved, as shown: the before of a save queued meanwhile.
	display string
}

// setField sets field f of task t to value (stored form, nil clears).
func (m *Model) setField(t readmodel.TaskSummary, f readmodel.CustomFieldView, value any, reopen bool) tea.Cmd {
	relations, l := m.relations(m.deps.Now()), m.lang
	return func() tea.Msg {
		display, err := relations.SetFieldHere(m.ctx, t.GID, f.GID, value)
		if err != nil {
			return fieldSetMsg{task: t, field: f.GID, reopen: reopen, err: err}
		}
		status := fieldChangeStatus(l, f.Name, f.Display, display) // before → after (Issue #165)
		if t.Place.IsDesk() {                                      // its local value (Issue #151 段 3)
			status += tFieldNotSent.In(l)
		}
		return fieldSetMsg{task: t, field: f.GID, status: status, reopen: reopen, display: display}
	}
}

// toggleFieldOption adds or removes option of the multi_enum field f of t. The chooser p is
// updated at once, so quick toggles build on each other; the changes are saved one at a
// time (a toggle made while one is being saved is saved after it, with every toggle so far).
func (m *Model) toggleFieldOption(p *picker, t readmodel.TaskSummary, f readmodel.CustomFieldView, option string) tea.Cmd {
	var gids []string
	for i := range p.items {
		it := &p.items[i]
		if it.value == option {
			it.checked = !it.checked
			it.label = map[bool]string{true: "[✓] ", false: "[ ] "}[it.checked] + strings.TrimPrefix(strings.TrimPrefix(it.label, "[✓] "), "[ ] ")
		}
		if it.checked && it.value != newOptionValue {
			gids = append(gids, it.value)
		}
	}
	key := fieldKey(t.GID, f.GID)
	if m.fieldSaving == nil {
		m.fieldSaving, m.fieldQueued = map[string]bool{}, map[string]*queuedField{}
	}
	if m.fieldSaving[key] {
		m.fieldQueued[key] = &queuedField{task: t, field: f, value: gids}
		return nil
	}
	m.fieldSaving[key] = true
	return m.setField(t, f, gids, true)
}

// fieldKey identifies a field of a task: saves of one field are made one at a time.
func fieldKey(task, field string) string { return task + "\x00" + field }

// queuedField is a multi_enum value to save once the change being saved is done.
type queuedField struct {
	task  readmodel.TaskSummary
	field readmodel.CustomFieldView
	value []string
}

// setTypedField is setField for the value typed, input.
func (m *Model) setTypedField(t readmodel.TaskSummary, f readmodel.CustomFieldView, input string) tea.Cmd {
	value, err := m.relations(m.deps.Now()).ParseFieldValue(m.ctx, f.GID, input)
	if err != nil {
		return func() tea.Msg { return writeDoneMsg{err: err} }
	}
	return m.setField(t, f, value, false)
}

// reopenFieldPicker shows the multi_enum chooser again with the stored values.
func (m *Model) reopenFieldPicker(t readmodel.TaskSummary, fieldGID string) tea.Cmd {
	st := m.deps.App
	return func() tea.Msg {
		d, err := st.Query().GetTask(m.ctx, t.GID)
		if err != nil {
			return fieldPickerMsg{err: err}
		}
		for _, f := range d.CustomFields {
			if f.GID == fieldGID {
				return fieldPickerMsg{task: d.TaskSummary, field: f}
			}
		}
		return fieldPickerMsg{}
	}
}

type fieldPickerMsg struct {
	task  readmodel.TaskSummary
	field readmodel.CustomFieldView
	err   error
}

// updateFields handles the messages of this file.
func (m *Model) updateFields(msg tea.Msg) (tea.Cmd, bool) {
	switch msg := msg.(type) {
	case fieldSetMsg:
		if msg.err != nil {
			m.status = tWriteError.F(m.lang, errText(m.lang, msg.err))
			if msg.reopen { // show what is stored; later toggles built on the failed one
				key := fieldKey(msg.task.GID, msg.field)
				delete(m.fieldSaving, key)
				delete(m.fieldQueued, key)
				return m.reopenFieldPicker(msg.task, msg.field), true
			}
			return nil, true
		}
		m.status = msg.status
		if msg.reopen {
			key := fieldKey(msg.task.GID, msg.field)
			if q := m.fieldQueued[key]; q != nil { // toggled meanwhile: save that next
				delete(m.fieldQueued, key)
				f := q.field
				f.Display = msg.display // its before is what was just saved
				return tea.Batch(m.afterWrite(), m.setField(q.task, f, q.value, true)), true
			}
			delete(m.fieldSaving, key)
			return tea.Batch(m.afterWrite(), m.reopenFieldPicker(msg.task, msg.field)), true
		}
		return m.afterWrite(), true
	case fieldPickerMsg:
		if msg.err != nil {
			m.status = tWriteError.F(m.lang, errText(m.lang, msg.err))
		} else if msg.field.GID != "" && m.picker.sameChooser(valuesOf(msg.task, msg.field)) &&
			!m.fieldSaving[fieldKey(msg.task.GID, msg.field.GID)] {
			m.showFieldPicker(msg.task, msg.field)
		}
		return nil, true
	}
	return nil, false
}
