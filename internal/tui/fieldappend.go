package tui

import (
	"errors"
	"fmt"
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
		m.status = "追記は、詳細のテキストのフィールドの行で + を押します"
		return nil
	}
	f := d.CustomFields[it.sub]
	switch {
	case f.Type != readmodel.CFText:
		m.status = outbox.ErrAppendNotText.Error()
		return nil
	case !f.Editable:
		m.status = fmt.Sprintf("「%s」は変更できません（%s）", f.Name, f.Type)
		return nil
	}
	m.openPrompt(promptFieldAppend)
	m.prompt.fieldTask, m.prompt.fieldEdit = d.TaskSummary, f
	m.prompt.input.Prompt = f.Name + " に追記: "
	m.prompt.input.Placeholder = "足す文字列（半角空白で区切って足します。すでにあれば何もしません）"
	return m.prompt.input.Focus()
}

// appendPreview is the value now and after appending what is typed, as the prompt shows
// them.
func (m *Model) appendPreview() (now, after string) {
	cur := fieldInput(m.prompt.fieldEdit)
	now = format.FieldValueShown(m.lang, cur, 0)
	typed := m.prompt.input.Value()
	if strings.TrimSpace(typed) == "" {
		return now, now
	}
	add, err := outbox.CleanAppend(typed)
	if err != nil {
		return now, "（" + err.Error() + "）"
	}
	v, changed := outbox.AppendText(cur, add)
	if !changed {
		return now, v + "（変わりません）"
	}
	if err := outbox.CheckTextFieldSize(m.prompt.fieldEdit.Name, v); err != nil {
		return now, "（" + err.Error() + "）"
	}
	return now, v
}

// appendPromptLines are the lines above the append prompt and the keys below it.
func (m *Model) appendPromptLines() (above []string, below string) {
	now, after := m.appendPreview()
	line := func(label, v string) string {
		return ansi.Truncate(" "+m.st.footer.Render(label+termsafe.String(v)), m.width, "…")
	}
	return []string{line("今: ", now), line("後: ", after)},
		ansi.Truncate(" "+m.st.footerKey.Render("enter")+" "+m.st.footer.Render("追記")+"  "+
			m.st.footerKey.Render("esc")+" "+m.st.footer.Render("やめる"), m.width, "…")
}

// submitAppendField appends text to the prompt's field, then says what it was and is.
func (m *Model) submitAppendField(text string) tea.Cmd {
	relations, t, f := m.relations(m.deps.Now()), m.prompt.fieldTask, m.prompt.fieldEdit
	return func() tea.Msg {
		fields, err := relations.ResolveAppends(m.ctx, t.GID, map[string]string{f.GID: text})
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
		status := fieldChangeStatus(m.lang, f.Name, c.Before, c.After)
		if c.Unchanged {
			status = fmt.Sprintf("「%s」にはすでにあります（変えていません）", f.Name)
		}
		if t.Place.IsDesk() {
			status += "（Asana には送りません）"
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
	return fmt.Sprintf("「%s」: %s → %s", name, format.FieldValueShown(l, before, fieldChangeCut), format.FieldValueShown(l, after, fieldChangeCut))
}
