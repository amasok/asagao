package tui

import (
	"strings"

	"github.com/amasok/asagao/internal/domain/desk"
	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/readmodel"
)

// f's groups for the local-only tasks (Issue #296, openspec/changes/archive/2026-12-18-desk-assignee
// design-tui.md 7.5): their own assignee, and their links (前提). Offered where local-only
// tasks are listed: a local project, an Asana project and a search (where they mix);
// elsewhere disabled with why, as 表示するタスク is.

// The values of the links group (design.md 5.2).
const (
	deskDepsBlocked       = "blocked"
	deskDepsBlocking      = "blocking"
	deskDepsBlockingAgent = "blocking_agent"
)

// The prefixes of the values of f's chooser for these groups.
const (
	filterValueDeskAssignee = "deskassignee:"
	filterValueDeskDeps     = "deskdeps:"
)

var (
	tFilterGroupDeskAssignee = i18n.New("担当 (ローカル)", "Assignee (local)")
	tFilterGroupDeskDeps     = i18n.New("前提", "Prerequisites")
	tFilterDeskMe            = i18n.New("自分", "Me")
	tFilterDeskAgent         = i18n.New("AI", "AI")
	tFilterDeskNone          = i18n.New("未設定", "Not set")
	tFilterDeskBlocked       = i18n.New("前提待ち", "Waiting on a prerequisite")
	tFilterDeskBlocking      = i18n.New("待たれている", "Waited on")
	tFilterDeskBlockingAgent = i18n.New("AI が待っている", "Agents waiting")
	tFilterDeskOnlyLocal     = i18n.New("ローカルのタスクが出る一覧だけ", "only where local tasks are listed")
)

// deskFilterApplies reports whether f's local groups narrow the list now: a local
// project's, or where Asana's and the local-only tasks mix (whereApplies).
func (m *Model) deskFilterApplies() bool {
	if m.list.saved != nil || len(m.scopes) == 0 {
		return false
	}
	sc := m.currentScope()
	return m.whereApplies() || (sc.kind == scopeProject && sc.local)
}

// applyDeskFilter narrows f by a local-only task's own assignee and links (the values of
// list.deskAssignee and list.deskDeps; "" leaves f as it is). An assignee and the tasks
// others wait on are only local-only tasks' (no Asana task is kept then); 前提待ち is
// Asana's too (its open dependencies).
func applyDeskFilter(f *readmodel.TaskFilter, assignee, deps string) {
	switch assignee {
	case desk.AssigneeMe, desk.AssigneeAgent:
		f.LocalAssignees, f.AssigneeLocalValues = []string{assignee}, true
	case desk.AssigneeNone:
		f.LocalAssignees, f.AssigneeLocalValues = []string{""}, true
	}
	switch deps {
	case deskDepsBlocked:
		f.Blocked = true
	case deskDepsBlocking:
		f.Blocking = true
	case deskDepsBlockingAgent:
		f.BlockingAgent = true
	}
}

// deskFilterItems are f's local groups: their headings and choices, the current one
// marked; all disabled with why where they do not apply.
func (m *Model) deskFilterItems() []pickerItem {
	l := m.lang
	applies := m.deskFilterApplies()
	var items []pickerItem
	group := func(heading i18n.Text, prefix, current string, choices []pickerItem) {
		items = append(items, pickerItem{label: heading.In(l), header: true})
		for _, it := range choices {
			v := it.value
			it.value = prefix + v
			switch {
			case !applies:
				it.disabled, it.hint = true, tFilterDeskOnlyLocal.In(l)
			case v == current:
				it.hint = tCurrent.In(l)
			}
			items = append(items, it)
		}
	}
	group(tFilterGroupDeskAssignee, filterValueDeskAssignee, m.list.deskAssignee, []pickerItem{
		{label: tFilterAll.In(l)}, {label: tFilterDeskMe.In(l), value: desk.AssigneeMe},
		{label: tFilterDeskAgent.In(l), value: desk.AssigneeAgent}, {label: tFilterDeskNone.In(l), value: desk.AssigneeNone}})
	group(tFilterGroupDeskDeps, filterValueDeskDeps, m.list.deskDeps, []pickerItem{
		{label: tFilterAll.In(l)}, {label: tFilterDeskBlocked.In(l), value: deskDepsBlocked},
		{label: tFilterDeskBlocking.In(l), value: deskDepsBlocking}, {label: tFilterDeskBlockingAgent.In(l), value: deskDepsBlockingAgent}})
	return items
}

// chooseDeskFilter puts a choice of f's local groups into the list (false: value is not
// one of theirs).
func (m *Model) chooseDeskFilter(value string) (bool, bool) {
	if v, ok := strings.CutPrefix(value, filterValueDeskAssignee); ok {
		switch v {
		case "", desk.AssigneeMe, desk.AssigneeAgent, desk.AssigneeNone:
			m.list.deskAssignee = v
			return true, true
		}
		return true, false
	}
	if v, ok := strings.CutPrefix(value, filterValueDeskDeps); ok {
		switch v {
		case "", deskDepsBlocked, deskDepsBlocking, deskDepsBlockingAgent:
			m.list.deskDeps = v
			return true, true
		}
		return true, false
	}
	return false, false
}

// deskFilterBadges are the header's labels of the local groups chosen ([@AI],
// [AI が待っている]), where they narrow the list.
func (m *Model) deskFilterBadges() []string {
	n, l := m.narrowing(), m.lang
	var out []string
	switch n.deskAssignee {
	case desk.AssigneeMe:
		out = append(out, "["+tDeskAssigneeMe.In(l)+"]")
	case desk.AssigneeAgent:
		out = append(out, "["+tDeskAssigneeAgent.In(l)+"]")
	case desk.AssigneeNone:
		out = append(out, "[@"+tFilterDeskNone.In(l)+"]")
	}
	switch n.deskDeps {
	case deskDepsBlocked:
		out = append(out, "["+tFilterDeskBlocked.In(l)+"]")
	case deskDepsBlocking:
		out = append(out, "["+tFilterDeskBlocking.In(l)+"]")
	case deskDepsBlockingAgent:
		out = append(out, "["+tFilterDeskBlockingAgent.In(l)+"]")
	}
	return out
}
