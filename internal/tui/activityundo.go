package tui

import (
	"errors"
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/amasok/asagao/internal/domain/desk"
	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/readmodel"
	"github.com/amasok/asagao/internal/termsafe"
)

// Putting a change of ⌂ ローカルの動き back to what it was before (Issue #329, openspec
// tui-leftovers design-329.md 4 章): what each field was and is beside the list, and e,
// which asks and puts back those that nobody changed since.

// undoLines is how many lines of a long value are shown, before and now.
const undoLines = 3

// keepsBefore reports whether a's action is one that keeps what it replaced.
func keepsBefore(a readmodel.DeskActivity) bool {
	switch desk.Action(a.Action) {
	case desk.ActionUpdateTask, desk.ActionCompleteTask, desk.ActionReopenTask, desk.ActionEditComment:
		return true
	}
	return false
}

// othersComment reports whether a is a comment rewritten by someone other than the user in
// the TUI: only who wrote one changes it.
func othersComment(a readmodel.DeskActivity) bool {
	return desk.Action(a.Action) == desk.ActionEditComment && !desk.CanUndoChange(a.By)
}

// undoable are the fields of c that e puts back, and the others it does not.
func undoable(c readmodel.DeskChanged) (fields, others []readmodel.DeskChangedField) {
	for _, f := range c.Fields {
		if c.Refused == nil && f.CanUndo() {
			fields = append(fields, f)
		} else {
			others = append(others, f)
		}
	}
	return fields, others
}

// canUndo reports whether e puts something of the change s is about back.
func (s activitySide) canUndo() bool {
	fields, _ := undoable(s.changed)
	return len(fields) > 0
}

// changedValue is value v of field, as the screen says it.
func (m *Model) changedValue(field, v string) string {
	l := m.lang
	switch {
	case field == readmodel.DeskFieldCompleted && v == "true":
		return tActsDone.In(l)
	case field == readmodel.DeskFieldCompleted:
		return tActsOpen.In(l)
	case strings.TrimSpace(v) == "":
		return tPropNone.In(l)
	case field == readmodel.DeskFieldDueOn, field == readmodel.DeskFieldStartOn:
		return one(m.dayShort(v))
	case field == readmodel.DeskFieldAssignee && v == desk.AssigneeMe:
		return tLocalAssigneeMe.In(l)
	case field == readmodel.DeskFieldAssignee && v == desk.AssigneeAgent:
		return "AI"
	}
	return v
}

// changedLines are the fields c changed, w wide: "期日  12/20 → 12/25", a long one on lines
// of its own; those that can be put back first.
func (m *Model) changedLines(c readmodel.DeskChanged, w int) []string {
	l := m.lang
	fields, others := undoable(c)
	all := append(fields, others...)
	label := 0
	for _, f := range all {
		label = max(label, ansi.StringWidth(changedField(l, f.Field))+2)
	}
	room := max(1, w-label)
	var out []string
	for _, f := range all {
		var value []string
		before, now := m.changedValue(f.Field, f.Before), m.changedValue(f.Field, f.Now)
		long := f.Field == readmodel.DeskFieldNotes || f.Field == readmodel.DeskFieldText
		switch {
		case f.TooBig:
			value = m.wrapped(m.st.dim, tActsTooBig.In(l), room)
		case f.Later:
			value = m.wrapped(m.st.dim, tActsLater.In(l), room)
		case !long && ansi.StringWidth(one(before)+" → "+one(now)) <= room:
			value = []string{m.st.dim.Render(one(before)+" →") + " " + one(now)}
		default:
			value = append(leadLines(tActsWas.In(l), before, room, m.st.dim), leadLines(tActsIs.In(l), now, room, m.st.text())...)
		}
		for i, s := range value {
			head := strings.Repeat(" ", label)
			if i == 0 {
				head = m.st.dim.Render(padRight(changedField(l, f.Field), label))
			}
			out = append(out, ansi.Truncate(head+s, w, "…"))
		}
	}
	return out
}

// leadLines is the head of v after lead, w wide, its lines lined up.
func leadLines(lead, v string, w int, st lipgloss.Style) []string {
	n := ansi.StringWidth(lead)
	out := firstLines(v, max(1, w-n), undoLines)
	if len(out) > undoLines { // (more: said at the end of the last)
		out = out[:undoLines]
		out[undoLines-1] = ansi.Truncate(out[undoLines-1], max(0, w-n-1), "") + "…"
	}
	for i := range out {
		s := strings.Repeat(" ", n)
		if i == 0 {
			s = lead
		}
		out[i] = st.Render(s + out[i])
	}
	return out
}

// changedField is the name of field.
func changedField(l i18n.Lang, field string) string {
	if t, ok := actsFields[field]; ok {
		return t.In(l)
	}
	return field
}

// changedNames are the names of fields, in a row.
func changedNames(l i18n.Lang, fields []string) string {
	out := make([]string, len(fields))
	for i, f := range fields {
		out[i] = changedField(l, f)
	}
	return strings.Join(out, tActsFieldSep.In(l))
}

// --- e ---

// deskUndoAskMsg: what the change c.act changed, as it is now.
type deskUndoAskMsg struct {
	c       deskChoice
	changed readmodel.DeskChanged
	err     error
}

// undoChange is e on a change that is not a delete: it asks, or says why it cannot.
func (m *Model) undoChange(act readmodel.DeskActivity) tea.Cmd {
	switch {
	case othersComment(act):
		m.status = tActsAuthorOnly.In(m.lang)
		return nil
	case !keepsBefore(act):
		m.status = tActsOnlyThese.In(m.lang)
		return nil
	}
	d, c := m.deps.App.Desk(m.deps.Now), deskChoice{kind: deskChoiceUndo, act: act}
	return func() tea.Msg {
		changed, err := d.Changed(m.ctx, act.ID)
		return deskUndoAskMsg{c: c, changed: changed, err: err}
	}
}

// showUndoConfirm asks whether to put back what can be, saying what stays (やめる first).
func (m *Model) showUndoConfirm(msg deskUndoAskMsg) {
	l := m.lang
	switch {
	case msg.err != nil:
		m.status = tWriteError.F(l, errText(l, msg.err))
		return
	case msg.changed.Refused != nil:
		m.status = errText(l, msg.changed.Refused)
		return
	case len(msg.changed.Fields) == 0:
		m.status = tActsNotKept.In(l)
		return
	}
	fields, others := undoable(msg.changed)
	var later, big []string
	for _, f := range others {
		if f.TooBig {
			big = append(big, f.Field)
		} else {
			later = append(later, f.Field)
		}
	}
	var stays []string
	if len(later) > 0 {
		stays = append(stays, tActsLaterStays.F(l, changedNames(l, later)))
	}
	if len(big) > 0 {
		stays = append(stays, tActsBigStays.F(l, changedNames(l, big)))
	}
	if len(fields) == 0 {
		m.status = strings.Join(stays, " ")
		return
	}
	c := msg.c
	var what []string
	for _, f := range fields {
		c.fields = append(c.fields, f.Field)
		what = append(what, m.undoPhrase(f))
	}
	m.picker = &picker{kind: pickDesk, desk: &c, title: tActsUndoAsk.F(l, truncateRunes(one(c.act.Name), 40)),
		body:  append([]string{tActsUndoWhat.F(l, strings.Join(what, tBulkListSep.In(l)))}, stays...),
		items: []pickerItem{{label: tPickCancel.In(l)}, {label: tDeskRestore.In(l), value: deskYes}}}
}

// undoPhrase says what f goes back to: "期日を 12/20 に", "説明を前の文に".
func (m *Model) undoPhrase(f readmodel.DeskChangedField) string {
	l, name := m.lang, changedField(m.lang, f.Field)
	switch f.Field {
	case readmodel.DeskFieldNotes, readmodel.DeskFieldText:
		if strings.TrimSpace(f.Before) == "" {
			return tActsUndoEmpty.F(l, name)
		}
		return tActsUndoText.F(l, name)
	case readmodel.DeskFieldDueOn, readmodel.DeskFieldStartOn:
		if f.Before != "" {
			return tActsUndoDate.F(l, name, m.changedValue(f.Field, f.Before))
		}
	}
	return tActsUndoValue.F(l, name, truncateRunes(one(m.changedValue(f.Field, f.Before)), 40))
}

// deskUndo puts back the fields asked about; what changed while it was asked stays.
func (m *Model) deskUndo(c deskChoice) tea.Cmd {
	d, l := m.deps.App.Desk(m.deps.Now), m.lang
	return func() tea.Msg {
		r, err := d.UndoChange(m.ctx, c.act.ID, c.fields)
		if err != nil {
			return writeDoneMsg{err: err}
		}
		var said []string
		if len(r.Restored) > 0 {
			said = append(said, tActsUndone.F(l, termsafe.String(desk.OneLine(c.act.Name)), changedNames(l, r.Restored)))
		}
		// (all those that stayed, those said before the question too)
		if len(r.Later) > 0 {
			said = append(said, tActsLaterStayed.F(l, changedNames(l, r.Later)))
		}
		return writeDoneMsg{status: strings.Join(said, " ")}
	}
}

// changedOf reads what act changed, for beside the list (none on an error, or when what it
// was of is gone).
func (m *Model) changedOf(act readmodel.DeskActivity) readmodel.DeskChanged {
	if !keepsBefore(act) || othersComment(act) {
		return readmodel.DeskChanged{}
	}
	c, err := m.deps.App.Desk(m.deps.Now).Changed(m.ctx, act.ID)
	if err != nil || errors.Is(c.Refused, readmodel.ErrNotFound) {
		return readmodel.DeskChanged{}
	}
	return c
}
