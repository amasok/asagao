package tui

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/amasok/asagao/internal/readmodel"
	"github.com/amasok/asagao/internal/termsafe"
)

// Changing a custom field of the marked tasks at once (#100, space $): choose a field of
// the project (one that can be written), then its value: from the options for a single- or
// multi-choice field (a multi-choice field is set to the options chosen: the others are
// removed), typed as in the detail view for the other types. As the other bulk changes,
// it asks "N 件の…します (y/n)" and writes each task with the same use case as a single
// change (one outbox entry per task); tasks that already have the value are not counted.
// With no marks it changes the selected task as its detail view does.

// fieldsMsg: the fields to choose from, for the marked tasks (bulk) or the one task.
type fieldsMsg struct {
	bulk   []readmodel.TaskSummary // the marked tasks; nil: task
	task   readmodel.TaskSummary
	fields []readmodel.CustomFieldView
	err    error
}

// Values of the items of the multi-choice chooser that are not options.
const (
	multiApply = "\x00apply"
	multiClear = "\x00clear"
)

// changeField starts changing a custom field of the marked tasks, or of the selected one.
func (m *Model) changeField() tea.Cmd {
	st, ctx := m.deps.App, m.ctx
	if tasks := m.markedTasks(); len(tasks) > 0 {
		project := m.bulkProject(tasks)
		if project == "" {
			m.status = "どのプロジェクトのカスタムフィールドを変えるか決められません（プロジェクトを開いてから選んでください）"
			return nil
		}
		return func() tea.Msg {
			fields, err := st.Query().ProjectCustomFields(ctx, project)
			return fieldsMsg{bulk: tasks, fields: fields, err: err}
		}
	}
	t := m.actionTask()
	if t == nil {
		return nil
	}
	gid := t.GID
	return func() tea.Msg {
		d, err := st.Query().GetTask(ctx, gid)
		if err != nil {
			return fieldsMsg{err: err}
		}
		return fieldsMsg{task: d.TaskSummary, fields: d.CustomFields}
	}
}

// bulkProject is the open project, or the one project all of tasks are in ("" neither).
func (m *Model) bulkProject(tasks []readmodel.TaskSummary) string {
	if sc := m.currentScope(); sc.kind == scopeProject {
		return sc.project
	}
	project := ""
	for i, t := range tasks {
		if len(t.Memberships) != 1 || (i > 0 && t.Memberships[0].ProjectGID != project) {
			return ""
		}
		project = t.Memberships[0].ProjectGID
	}
	return project
}

// showFieldChooser lets the user choose the field to change.
func (m *Model) showFieldChooser(msg fieldsMsg) {
	if msg.bulk != nil {
		// the list may have been reloaded while the fields were read
		if msg.bulk = stillShown(msg.bulk, m.shownTasks()); len(msg.bulk) == 0 {
			m.status = "対象のタスクが一覧から見えなくなったので取り消しました"
			return
		}
	} else if t := m.actionTask(); t == nil || t.GID != msg.task.GID { // moved meanwhile
		return
	}
	var fields []readmodel.CustomFieldView
	for _, f := range msg.fields {
		if f.Editable {
			fields = append(fields, f)
		}
	}
	if len(fields) == 0 {
		m.status = "変更できるカスタムフィールドがありません"
		return
	}
	title := "変更するカスタムフィールド（" + truncateRunes(termsafe.String(msg.task.Name), 30) + "）"
	if msg.bulk != nil {
		title = fmt.Sprintf("%d 件の変更するカスタムフィールド", len(msg.bulk))
	}
	p := &picker{kind: pickChangeField, title: title, task: msg.task, bulk: msg.bulk, fields: fields}
	for _, f := range fields {
		p.items = append(p.items, pickerItem{label: f.Name, value: f.GID, hint: fieldTypeName(f.Type)})
	}
	m.picker = p
}

// fieldTypeName is the type of a custom field as the chooser shows it.
func fieldTypeName(t string) string {
	switch t {
	case readmodel.CFEnum:
		return "単一選択"
	case readmodel.CFMultiEnum:
		return "複数選択"
	case readmodel.CFNumber:
		return "数値"
	case readmodel.CFDate:
		return "日付"
	case readmodel.CFPeople:
		return "ユーザー"
	case readmodel.CFText:
		return "テキスト"
	}
	return t
}

// fieldChosen goes on to the value of the field chosen in p (pickChangeField).
func (m *Model) fieldChosen(p *picker, item pickerItem) tea.Cmd {
	i := slices.IndexFunc(p.fields, func(f readmodel.CustomFieldView) bool { return f.GID == item.value })
	if i < 0 {
		return nil
	}
	f := p.fields[i]
	if p.bulk == nil { // one task: as its detail view changes it
		return m.editCustomField(p.task, f)
	}
	switch f.Type {
	case readmodel.CFEnum, readmodel.CFMultiEnum:
		if len(f.Options) == 0 {
			m.status = fmt.Sprintf("「%s」の選択肢がまだ取得されていません（同期すると選べます）", f.Name)
			return nil
		}
		m.showBulkFieldPicker(p.bulk, f)
		return nil
	}
	m.openPrompt(promptBulkField)
	m.prompt.bulkField, m.prompt.fieldEdit = p.bulk, f
	m.prompt.input.Prompt = fmt.Sprintf("%d 件の%s: ", len(p.bulk), f.Name)
	switch f.Type {
	case readmodel.CFNumber:
		m.prompt.input.Placeholder = "数値（空欄で空にする）"
	case readmodel.CFDate:
		m.prompt.input.Placeholder = "2026-12-01 / 明日 / +3d（空欄で空にする）"
	case readmodel.CFPeople:
		m.prompt.input.Placeholder = "me / 名前（カンマ区切りで複数。空欄で空にする）"
	default:
		m.prompt.input.Placeholder = "テキスト（空欄で空にする）"
	}
	return m.prompt.input.Focus()
}

// showBulkFieldPicker lets the user choose the value of an enum / multi_enum field for
// the marked tasks. A multi_enum field's options are toggled, then set with 置き換える.
func (m *Model) showBulkFieldPicker(tasks []readmodel.TaskSummary, f readmodel.CustomFieldView) {
	if f.Type == readmodel.CFMultiEnum {
		p := &picker{kind: pickBulkFieldMulti, title: fmt.Sprintf("%d 件の%s  enter / space で選ぶ・選んだ値に置き換える（足す・外すではありません）", len(tasks), f.Name),
			bulk: tasks, field: f}
		for _, o := range f.Options {
			p.items = append(p.items, pickerItem{label: "[ ] " + o.Name, value: o.GID})
		}
		p.items = append(p.items, pickerItem{label: "→ 選んだ値に置き換える", value: multiApply}, pickerItem{label: "（未設定にする）", value: multiClear})
		m.picker = p
		return
	}
	p := &picker{kind: pickBulkField, title: fmt.Sprintf("%d 件の%s", len(tasks), f.Name), bulk: tasks, field: f}
	for _, o := range f.Options {
		p.items = append(p.items, pickerItem{label: o.Name, value: o.GID})
	}
	p.items = append(p.items, pickerItem{label: "（未設定にする）", value: ""})
	m.picker = p
}

// toggleBulkOption toggles an option of the multi_enum chooser for the marked tasks, or
// confirms the chosen ones (置き換える / 未設定にする).
func (m *Model) toggleBulkOption(p *picker, item pickerItem) tea.Cmd {
	switch item.value {
	case multiApply, multiClear:
		var gids, names []string
		if item.value == multiApply {
			for _, it := range p.items {
				if it.checked {
					gids = append(gids, it.value)
					names = append(names, strings.TrimPrefix(it.label, "[✓] "))
				}
			}
			if len(gids) == 0 {
				m.status = "選択肢を選んでから置き換えてください（すべて外すときは「未設定にする」）"
				return nil
			}
		}
		m.picker = nil
		var value any
		if len(gids) > 0 {
			slices.Sort(gids)
			value = gids
		}
		return m.askField(p.bulk, p.field, value, strings.Join(names, "、"))
	}
	for i := range p.items {
		if it := &p.items[i]; it.value == item.value {
			it.checked = !it.checked
			it.label = map[bool]string{true: "[✓] ", false: "[ ] "}[it.checked] + strings.TrimPrefix(strings.TrimPrefix(it.label, "[✓] "), "[ ] ")
		}
	}
	return nil
}

// submitBulkField reads the value typed for the marked tasks (promptBulkField).
func (m *Model) submitBulkField(input string) tea.Cmd {
	tasks, f := m.prompt.bulkField, m.prompt.fieldEdit
	m.prompt.bulkField = nil
	if tasks == nil {
		return nil
	}
	value, err := m.relations(m.deps.Now()).ParseFieldValue(m.ctx, f.GID, input)
	if err != nil {
		return func() tea.Msg { return writeDoneMsg{err: err} }
	}
	display := input
	if s, ok := value.(string); ok && f.Type == readmodel.CFDate {
		display = s
	}
	return m.askField(tasks, f, value, display)
}

// askField confirms setting field f of tasks to value (the stored form; nil clears), shown
// as display. Tasks that already have the value are left out.
func (m *Model) askField(tasks []readmodel.TaskSummary, f readmodel.CustomFieldView, value any, display string) tea.Cmd {
	var change []readmodel.TaskSummary
	for _, t := range tasks {
		if !sameFieldValue(taskFieldValue(t, f.GID), value) {
			change = append(change, t)
		}
	}
	name := termsafe.String(f.Name)
	display = termsafe.String(display)
	question, done, unchanged := "の「"+name+"」を「"+display+"」にします", "「"+name+"」を「"+display+"」にしました",
		"すべてすでに「"+name+"」が「"+display+"」です"
	switch {
	case isEmptyFieldValue(value):
		question, done, unchanged = "の「"+name+"」を未設定にします", "「"+name+"」を未設定にしました", "すべてすでに「"+name+"」が未設定です"
	case f.Type == readmodel.CFMultiEnum:
		question, done = "の「"+name+"」を「"+display+"」に置き換えます（ほかの値は外れます）", "「"+name+"」を「"+display+"」に置き換えました"
	}
	project := m.bulkProject(tasks)
	return m.ask(&bulkPlan{tasks: change, question: question, done: done,
		apply: func(m *Model, now time.Time) func(context.Context, readmodel.TaskSummary) error {
			relations := m.relations(now)
			return func(ctx context.Context, t readmodel.TaskSummary) error {
				if !hasField(t, f.GID, project) {
					return fmt.Errorf("「%s」のないタスクです（プロジェクトに入っていません）", name)
				}
				_, err := relations.SetFieldHere(ctx, t.GID, f.GID, value)
				return err
			}
		}}, unchanged)
}

// hasField reports whether task t can have the field: it is in project (whose field it
// is), or has the field already.
func hasField(t readmodel.TaskSummary, field, project string) bool {
	if project != "" && sectionInProject(t, project) {
		return true
	}
	return slices.ContainsFunc(t.CustomFields, func(f readmodel.CustomFieldView) bool { return f.GID == field })
}

// sectionInProject reports whether t is in project.
func sectionInProject(t readmodel.TaskSummary, project string) bool {
	return slices.ContainsFunc(t.Memberships, func(ms readmodel.MembershipView) bool { return ms.ProjectGID == project })
}

// taskFieldValue is the value of field of task t (nil none).
func taskFieldValue(t readmodel.TaskSummary, field string) any {
	for _, f := range t.CustomFields {
		if f.GID == field {
			return f.Value
		}
	}
	return nil
}

// isEmptyFieldValue reports whether v is no value: nil, "", or no options / users.
func isEmptyFieldValue(v any) bool {
	switch v := v.(type) {
	case nil:
		return true
	case string:
		return v == ""
	case []string:
		return len(v) == 0
	case []any:
		return len(v) == 0
	}
	return false
}

// sameFieldValue reports whether two values of a field (the stored form) are the same.
func sameFieldValue(a, b any) bool {
	if isEmptyFieldValue(a) || isEmptyFieldValue(b) {
		return isEmptyFieldValue(a) && isEmptyFieldValue(b)
	}
	as, aok := stringsOf(a)
	bs, bok := stringsOf(b)
	if aok || bok {
		if !aok || !bok {
			return false
		}
		as, bs = slices.Clone(as), slices.Clone(bs)
		slices.Sort(as)
		slices.Sort(bs)
		return slices.Equal(as, bs)
	}
	return a == b
}

// stringsOf is v as a list of gids, when it is one.
func stringsOf(v any) ([]string, bool) {
	switch v := v.(type) {
	case []string:
		return v, true
	case []any:
		out := make([]string, 0, len(v))
		for _, e := range v {
			s, ok := e.(string)
			if !ok {
				return nil, false
			}
			out = append(out, s)
		}
		return out, true
	}
	return nil, false
}

// handleChangeFieldPicker handles a choice in the choosers of this file.
func (m *Model) handleChangeFieldPicker(p *picker, item pickerItem) (tea.Cmd, bool) {
	switch p.kind {
	case pickChangeField:
		return m.fieldChosen(p, item), true
	case pickGroupValue:
		return m.groupValueChosen(p, item), true
	case pickBulkField:
		var value any
		if item.value != "" {
			value = item.value
		}
		return m.askField(p.bulk, p.field, value, item.label), true
	}
	return nil, false
}

func (m *Model) updateChangeField(msg tea.Msg) (tea.Cmd, bool) {
	if msg, ok := msg.(fieldsMsg); ok {
		if msg.err != nil {
			m.status = "カスタムフィールドを読み込めませんでした: " + termsafe.String(msg.err.Error())
		} else {
			m.showFieldChooser(msg)
		}
		return nil, true
	}
	return nil, false
}
