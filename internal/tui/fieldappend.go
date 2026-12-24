package tui

import (
	"errors"
	"strings"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/amasok/asagao/internal/app"
	"github.com/amasok/asagao/internal/domain/outbox"
	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/readmodel"
	"github.com/amasok/asagao/internal/termsafe"
	"github.com/amasok/asagao/internal/ui/format"
)

// Appending to a text custom field (Issue #165, design 6 章): + on a field of the detail
// view opens a prompt with the value now and, as it is typed, the value after (what MCP's
// and the CLI's dry run show). It is written without a confirm token (the user sees the
// value): sent as an append to the value Asana has then.

// fieldChangeCut is how many characters of a value before and after a saved change shows.
const fieldChangeCut = 40

// startAppendField opens the append prompt for the text field under the detail cursor.
func (m *Model) startAppendField() tea.Cmd {
	it, d := m.currentItem(), m.detail.task
	if it == nil || d == nil || it.kind != itemCustomField || it.sub >= len(d.CustomFields) {
		m.status = tAppendWhere.In(m.lang)
		return nil
	}
	f := d.CustomFields[it.sub]
	switch {
	case f.Type != readmodel.CFText:
		m.status = errText(m.lang, outbox.ErrAppendNotText)
		return nil
	case !f.Editable:
		m.status = tFieldReadOnly.F(m.lang, f.Name, f.Type)
		return nil
	}
	return m.openAppendPrompt(d.TaskSummary, f)
}

// openAppendPrompt opens the append prompt for text field f of t.
func (m *Model) openAppendPrompt(t readmodel.TaskSummary, f readmodel.CustomFieldView) tea.Cmd {
	return m.openAppendTyped(t, f, "")
}

// openAppendTyped is openAppendPrompt with typed in it.
func (m *Model) openAppendTyped(t readmodel.TaskSummary, f readmodel.CustomFieldView, typed string) tea.Cmd {
	return m.openPrompt(promptState{mode: promptFieldAppend, title: tAppendPrompt.F(m.lang, f.Name), hint: tAppendPlaceholder.In(m.lang), value: typed,
		text: &textEdit{task: t, field: f, adds: true, sep: outbox.AppendSepSpace}, onTab: (*Model).turnTextEdit,
		submit: func(m *Model, p *promptState, text string) tea.Cmd { return m.appendField(t, f, p.text.sep, text) }})
}

// textEdit is the text field an input changes: what is typed replaces its value, or is
// added after it with sep.
type textEdit struct {
	task  readmodel.TaskSummary
	field readmodel.CustomFieldView
	adds  bool
	sep   string // the separator, outbox's (tab switches it, Issue #187)
}

// addingText is the text field what is typed is added to (nil: none).
func (m *Model) addingText() *textEdit {
	if e := m.prompt.text; e != nil && e.adds {
		return e
	}
	return nil
}

// turnTextEdit is tab in the input of a text field: from the window of s it goes round the
// three ways (setwindow.go), else it switches the separator of what is added.
func (m *Model) turnTextEdit() {
	switch {
	case m.textFieldPrompt():
		m.switchTextField()
	case m.addingText() != nil:
		m.prompt.text.switchSep()
	}
}

// The words of the separator of an append (Issue #187).
var (
	tAppendPlaceholder  = i18n.New("足す文字列（tab で区切りを空白・改行に切り替えます。すでにあれば何もしません）", "the text to add (tab switches the separator: space or newline; nothing is added if it is there)")
	tAppendSepKey       = i18n.New("区切り: %s", "separator: %s")
	tAppendSepSpace     = i18n.New("空白", "space")
	tAppendSepNewline   = i18n.New("改行", "newline")
	tAppendKeyAppend    = i18n.New("追記", "append")
	tAppendKeyCancel    = i18n.New("やめる", "cancel")
	tAppendUnchangedTag = i18n.New("（変わりません）", " (unchanged)")
	tAppendWhere        = i18n.New("追記は、s でテキストの項目を選び、入力欄で tab を押します", "To append, choose a text field with s, then press tab in its input")
	tAppendPrompt       = i18n.New("%s に追記: ", "Append to %s: ")
	tAppendError        = i18n.New("（%s）", "(%s)")
	tAppendNow          = i18n.New("今: ", "Now: ")
	tAppendAfter        = i18n.New("後: ", "After: ")
	tAppendThere        = i18n.New("「%s」にはすでにあります（変えていません）", "\"%s\" has it already (not changed)")
	tFieldChanged       = i18n.New("「%s」: %s → %s", "\"%s\": %s → %s")
)

// switchSep switches the separator between a space and a newline (Issue #187).
func (e *textEdit) switchSep() {
	if e.sep == outbox.AppendSepNewline {
		e.sep = outbox.AppendSepSpace
	} else {
		e.sep = outbox.AppendSepNewline
	}
}

// sepName is the separator as the keys of the input show it.
func (e *textEdit) sepName(l i18n.Lang) string {
	if e.sep == outbox.AppendSepNewline {
		return tAppendSepNewline.In(l)
	}
	return tAppendSepSpace.In(l)
}

// appendBase is the value e's field is appended to: Asana's (the base) when an agent's
// change of it awaits approval, as the write appends to it (design-tui.md 6 章), else the
// cache's.
func (m *Model) appendBase(e *textEdit) string {
	f := e.field
	if a, ok := m.awaitingField(e.task.GID, readmodel.AwaitingKey(f.GID)); ok {
		if s, ok := a.Base.(string); ok {
			return s
		}
		return a.Display
	}
	return fieldInput(f)
}

// appendPreview is the value now and after appending what is typed, as the prompt shows
// them.
func (m *Model) appendPreview(e *textEdit) (now, after string) {
	cur := m.appendBase(e)
	now = format.FieldValueShown(m.lang, cur, 0)
	typed := m.prompt.input.Value()
	if strings.TrimSpace(typed) == "" {
		return now, now
	}
	add, err := outbox.CleanAppend(typed)
	if err != nil {
		return now, tAppendError.F(m.lang, errText(m.lang, err))
	}
	v, changed := outbox.AppendTextSep(cur, add, e.sep)
	if !changed {
		return now, format.OneLineValue(v) + tAppendUnchangedTag.In(m.lang)
	}
	if err := outbox.CheckTextFieldSize(e.field.Name, v); err != nil {
		return now, tAppendError.F(m.lang, errText(m.lang, err))
	}
	return now, format.OneLineValue(v)
}

// appendPromptLines are the lines above the append prompt and the keys below it.
func (m *Model) appendPromptLines(e *textEdit) (above []string, below string) {
	now, after := m.appendPreview(e)
	line := func(label, v string) string {
		return ansi.Truncate(" "+m.st.footer.Render(label+termsafe.String(v)), m.width, "…")
	}
	return []string{line(tAppendNow.In(m.lang), now), line(tAppendAfter.In(m.lang), after)},
		ansi.Truncate(" "+m.st.footerKey.Render("enter")+" "+m.st.footer.Render(tAppendKeyAppend.In(m.lang))+"  "+
			m.st.footerKey.Render("tab")+" "+m.st.footer.Render(tAppendSepKey.F(m.lang, e.sepName(m.lang)))+"  "+
			m.st.footerKey.Render("esc")+" "+m.st.footer.Render(tAppendKeyCancel.In(m.lang)), m.width, "…")
}

// appendField appends text to field f of t with sep, then says what it was and is.
func (m *Model) appendField(t readmodel.TaskSummary, f readmodel.CustomFieldView, sep, text string) tea.Cmd {
	relations, l := m.relations(m.deps.Now()), m.lang
	return func() tea.Msg {
		fields, err := relations.ResolveAppends(m.ctx, t.GID, sep, map[string]string{f.GID: text})
		if err != nil {
			return fieldSetMsg{task: t, field: f.GID, err: fieldPromptErr(err)}
		}
		plan, err := relations.PlanFields(m.ctx, t.GID, fields)
		if err != nil {
			return fieldSetMsg{task: t, field: f.GID, err: fieldPromptErr(err)}
		}
		if err := relations.WriteFields(m.ctx, t.GID, fields, nil); err != nil {
			return fieldSetMsg{task: t, field: f.GID, err: fieldPromptErr(err)}
		}
		c := plan.Changes[0]
		status := fieldChangeStatus(l, f.Name, c.Before, c.After)
		if c.Unchanged {
			status = tAppendThere.F(l, f.Name)
		}
		if t.Place.IsDesk() {
			status += tFieldNotSent.In(l)
		}
		return fieldSetMsg{task: t, field: f.GID, status: status}
	}
}

// fieldPromptErr is a use case's error without the argument's name it puts first.
func fieldPromptErr(err error) error {
	if fe := (*app.FieldError)(nil); errors.As(err, &fe) {
		return fe.Err
	}
	return err
}

// fieldChangeStatus says a saved change of field name: 「name」: before → after, each cut
// to fieldChangeCut characters.
func fieldChangeStatus(l i18n.Lang, name, before, after string) string {
	return tFieldChanged.F(l, name, format.FieldValueShown(l, before, fieldChangeCut), format.FieldValueShown(l, after, fieldChangeCut))
}
