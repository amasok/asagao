package tui

import (
	"context"
	"slices"
	"sort"
	"strconv"
	"strings"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/readmodel"
	"github.com/amasok/asagao/internal/termsafe"
)

// The list narrowed by several tags, custom field values and assignees at once (Issue
// #240, design 6 章): the same axis is OR (tags: AND when tagsAll), different axes AND.
// The choosers (T, space F, space %) toggle and stay open, the list reloading behind.

// namedGID is a tag or a person the list is narrowed by: the gid is what is compared, the
// name what the header shows.
type namedGID struct{ gid, name string }

// narrowing is what the list is narrowed by, as handed to the loads (queryRows, savedRows,
// the calendar). Its slices are never changed in place (toggleNamed makes new ones), so a
// load running meanwhile keeps what it was given.
type narrowing struct {
	tags      []namedGID
	tagsAll   bool
	fields    []fieldFilter
	assignees []namedGID
	// a local-only task's own assignee and links (deskassignee.go, Issue #296)
	deskAssignee, deskDeps string
}

// Values of the choosers' items that are not a tag, a field value or a person (gids and
// the field values' keys never start with NUL).
const (
	narrowClear = "\x00clear"
	narrowMatch = "\x00match"
)

// narrowing is what the list is narrowed by now. The assignees are left out on My Tasks
// (its tasks are mine already; they apply again on leaving it).
func (m *Model) narrowing() narrowing {
	n := narrowing{tags: m.list.tagFilters, tagsAll: m.list.tagsAll, fields: m.list.fieldFilters}
	if !m.assigneeFilterOff() {
		n.assignees = m.list.assigneeFilters
	}
	if m.deskFilterApplies() {
		n.deskAssignee, n.deskDeps = m.list.deskAssignee, m.list.deskDeps
		if m.shownWhere() == whereAsana { // (Asana's tasks only: what only local ones have is not asked)
			n.deskAssignee = ""
			if n.deskDeps != deskDepsBlocked {
				n.deskDeps = ""
			}
		}
	}
	return n
}

// assigneeFilterOff reports whether the list cannot be narrowed by assignee: My Tasks
// (with search words too), unless a saved search is shown in its place.
func (m *Model) assigneeFilterOff() bool {
	return m.list.saved == nil && m.currentScope().kind == scopeMyTasks
}

// apply puts n into f; an axis with nothing chosen leaves f's as it is (a saved search's
// conditions of that kind stay, design 6.3).
func (n narrowing) apply(f *readmodel.TaskFilter) {
	if len(n.tags) > 0 {
		f.Tags, f.TagsAll = gidsOf(n.tags), n.tagsAll && len(n.tags) > 1
	}
	if len(n.fields) > 0 {
		f.Fields = fieldMatches(n.fields)
	}
	if len(n.assignees) > 0 {
		f.AssigneeGIDs = gidsOf(n.assignees)
	}
	applyDeskFilter(f, n.deskAssignee, n.deskDeps)
}

func gidsOf(xs []namedGID) []string {
	out := make([]string, len(xs))
	for i, x := range xs {
		out[i] = x.gid
	}
	return out
}

// fieldMatches are the field values chosen as a TaskFilter's Fields: one match per field
// (its values OR), in the order the fields were first chosen.
func fieldMatches(fs []fieldFilter) []readmodel.FieldMatch {
	var out []readmodel.FieldMatch
	at := map[string]int{}
	hasAny := map[string]bool{}
	for _, f := range fs {
		if f.field == "" {
			continue
		}
		i, ok := at[f.field]
		if !ok {
			i = len(out)
			at[f.field] = i
			out = append(out, readmodel.FieldMatch{Field: f.field})
		}
		if f.value == "" {
			hasAny[f.field] = true
		} else {
			out[i].Values = append(out[i].Values, f.value)
		}
	}
	for i := range out {
		if hasAny[out[i].Field] { // "has a value" takes in every value (design 1 章)
			out[i].Values = nil
		}
	}
	return out
}

// toggleNamed is xs with x added (at the end) or, when there, taken out: a new slice.
func toggleNamed(xs []namedGID, x namedGID) []namedGID {
	out := make([]namedGID, 0, len(xs)+1)
	found := false
	for _, y := range xs {
		if y.gid == x.gid {
			found = true
			continue
		}
		out = append(out, y)
	}
	if !found {
		out = append(out, x)
	}
	return out
}

func hasGID(xs []namedGID, gid string) bool {
	for _, x := range xs {
		if x.gid == gid {
			return true
		}
	}
	return false
}

// --- the header ---

// badges are the header's labels of the narrowings, one per axis (a field is an
// axis): "#急ぎ|#確認待ち", "#急ぎ&#確認待ち" (all), "優先度=高|中", "@自分|@田中". One wider
// than a third of w is cut to its first value and how many more: "#急ぎ|…(+3)".
func (n narrowing) badges(w int) []string { return n.badgesJoined(w, "|", "&") }

// badgesJoined are the badges with their values joined by or, and by and where all must
// match (with spaces around them: board 3-1).
func (n narrowing) badgesJoined(w int, or, and string) []string {
	var out []string
	// add puts one badge: prefix once, then the values joined by sep.
	add := func(prefix string, values []string, sep string) {
		s := prefix + strings.Join(values, sep)
		if len(values) > 1 && ansi.StringWidth(s) > w/3 {
			s = prefix + values[0] + sep + "…(+" + strconv.Itoa(len(values)-1) + ")"
		}
		out = append(out, s)
	}
	marked := func(mark string, xs []namedGID) []string {
		vs := make([]string, len(xs))
		for i, x := range xs {
			vs[i] = mark + lineName(x.name)
		}
		return vs
	}
	if len(n.tags) > 0 {
		sep := or
		if n.tagsAll && len(n.tags) > 1 {
			sep = and
		}
		add("", marked("#", n.tags), sep)
	}
	var fieldOrder []string
	byField := map[string][]string{}
	names := map[string]string{}
	for _, f := range n.fields {
		if _, ok := byField[f.field]; !ok {
			fieldOrder = append(fieldOrder, f.field)
		}
		byField[f.field] = append(byField[f.field], lineName(f.value))
		names[f.field] = f.fieldName
	}
	for _, gid := range fieldOrder {
		add(lineName(names[gid])+"=", byField[gid], or)
	}
	if len(n.assignees) > 0 {
		add("", marked("@", n.assignees), or)
	}
	return out
}

// --- the choosers ---

// narrowTitle is a chooser's title: with how many are chosen, when any.
func narrowTitle(l i18n.Lang, plain i18n.Text, counted i18n.Text, n int, args ...any) string {
	if n == 0 {
		return plain.In(l)
	}
	return counted.F(l, append([]any{n}, args...)...)
}

// showTagPicker shows the tags to narrow the list by: those chosen first (to take them
// off), then the others by name.
func (m *Model) showTagPicker(tags []readmodel.TagCount) {
	l := m.lang
	p := &picker{keepOpen: true, note: tNarrowPickerKeys.In(l), items: []pickerItem{
		{label: tNarrowClear.In(l), value: narrowClear, keep: true},
		{value: narrowMatch, hint: tTagMatchHint.In(l), keep: true},
	}}
	open := map[string]int{}
	known := map[string]bool{}
	for _, t := range tags {
		open[t.GID], known[t.GID] = t.Open, true
	}
	hint := func(gid string) string {
		if !known[gid] {
			return ""
		}
		return tTagOpen.F(l, open[gid])
	}
	for _, c := range m.list.tagFilters {
		p.items = append(p.items, pickerItem{value: c.gid, name: c.name, hint: hint(c.gid)})
	}
	for _, t := range tags {
		if !hasGID(m.list.tagFilters, t.GID) {
			p.items = append(p.items, pickerItem{value: t.GID, name: t.Name, hint: hint(t.GID)})
		}
	}
	p.cursor = 2
	if len(p.items) == 2 {
		p.cursor = 0
	}
	p.eachActs((*Model).pickTagFilter)
	m.picker = p
	m.refreshTagPicker(p)
}

// eachActs makes choosing an item of p call choose with it. The item given is the one as it
// was made (its value and name); whether it is on is asked of the list's narrowing.
func (p *picker) eachActs(choose func(m *Model, p *picker, item pickerItem) tea.Cmd) {
	for i := range p.items {
		item := p.items[i]
		p.items[i].act = func(m *Model) tea.Cmd { return choose(m, p, item) }
	}
}

// refreshTagPicker shows in p what the list is narrowed by now.
func (m *Model) refreshTagPicker(p *picker) {
	l := m.lang
	mode := tTagMatchAny.In(l)
	if m.list.tagsAll && len(m.list.tagFilters) > 1 { // one tag: all is the same as any
		mode = tTagMatchAll.In(l)
	}
	p.title = narrowTitle(l, tTagFilterTitle, tTagFilterTitleN, len(m.list.tagFilters), mode)
	for i := range p.items {
		it := &p.items[i]
		switch it.value {
		case narrowClear:
		case narrowMatch:
			it.label = tTagMatchRow.F(l, tTagMatchAny.In(l), tTagMatchAll.In(l))
			it.strong = ""
			if len(m.list.tagFilters) > 1 {
				it.strong = mode
			}
		default:
			it.checked = hasGID(m.list.tagFilters, it.value)
			it.label = checkbox(it.checked) + "#" + termsafe.String(it.name)
		}
	}
}

// pickTagFilter toggles the tag chosen in the tag chooser (or clears the tags, or switches
// how they match) and reloads the list, the chooser staying open.
func (m *Model) pickTagFilter(p *picker, item pickerItem) tea.Cmd {
	switch item.value {
	case narrowClear:
		m.list.tagFilters, m.list.tagsAll = nil, false
	case narrowMatch:
		m.list.tagsAll = !m.list.tagsAll
	default:
		m.list.tagFilters = toggleNamed(m.list.tagFilters, namedGID{gid: item.value, name: item.name})
	}
	m.refreshTagPicker(p)
	p.settle() // (taken off, an item that only stayed goes)
	m.list.toTop()
	return m.loadTasks()
}

// fieldOptionValue is the value of an option's item in the field chooser.
func fieldOptionValue(f fieldFilter) string {
	return f.field + "\x00" + f.fieldName + "\x00" + f.value
}

func parseFieldOption(value string) (fieldFilter, bool) {
	parts := strings.SplitN(value, "\x00", 3) // the value last: a NUL in it stays its own
	if len(parts) != 3 {
		return fieldFilter{}, false
	}
	return fieldFilter{field: parts[0], fieldName: parts[1], value: parts[2]}, true
}

func hasField(fs []fieldFilter, f fieldFilter) bool {
	for _, x := range fs {
		if x.field == f.field && x.value == f.value {
			return true
		}
	}
	return false
}

// showFieldFilterPickerOf shows only the values of the field gid ("": of every field).
func (m *Model) showFieldFilterPickerOf(opts []readmodel.FieldOption, only string) {
	if len(opts) == 0 && len(m.list.fieldFilters) == 0 {
		m.status = tFieldNoFilter.In(m.lang)
		return
	}
	l := m.lang
	p := &picker{keepOpen: true, note: tNarrowPickerKeys.In(l), items: []pickerItem{{label: tNarrowClear.In(l), value: narrowClear, keep: true}}}
	hints := map[string]string{}
	for _, o := range opts {
		hints[fieldOptionValue(fieldFilter{field: o.FieldGID, fieldName: o.FieldName, value: o.Option})] = tFieldFilterOpen.F(l, o.Tasks)
	}
	for _, f := range m.list.fieldFilters {
		if only != "" && f.field != only {
			continue
		}
		v := fieldOptionValue(f)
		p.items = append(p.items, pickerItem{value: v, name: f.label(), hint: hints[v]})
	}
	for _, o := range opts {
		f := fieldFilter{field: o.FieldGID, fieldName: o.FieldName, value: o.Option}
		if !hasField(m.list.fieldFilters, f) {
			p.items = append(p.items, pickerItem{value: fieldOptionValue(f), name: o.FieldName + ": " + o.Option, hint: hints[fieldOptionValue(f)]})
		}
	}
	p.cursor = min(1, len(p.items)-1)
	p.eachActs(func(m *Model, p *picker, item pickerItem) tea.Cmd { return m.pickFieldFilter(p, only, item) })
	m.picker = p
	m.refreshFieldPicker(p)
}

func (m *Model) refreshFieldPicker(p *picker) {
	p.title = narrowTitle(m.lang, tFieldFilterTitle, tFieldFilterTitleN, len(m.list.fieldFilters))
	for i := range p.items {
		it := &p.items[i]
		if f, ok := parseFieldOption(it.value); ok {
			it.checked = hasField(m.list.fieldFilters, f)
			it.label = checkbox(it.checked) + termsafe.String(f.fieldName) + ": " + termsafe.String(f.value)
		}
	}
}

// pickFieldFilter toggles the field value chosen (or clears them all, or those of the field
// only) and reloads the list.
func (m *Model) pickFieldFilter(p *picker, only string, item pickerItem) tea.Cmd {
	if item.value == narrowClear {
		m.list.fieldFilters = slices.DeleteFunc(slices.Clone(m.list.fieldFilters), func(f fieldFilter) bool {
			return only == "" || f.field == only
		})
	} else if f, ok := parseFieldOption(item.value); ok {
		m.toggleFieldFilter(f)
	}
	m.refreshFieldPicker(p)
	p.settle()
	m.list.toTop()
	return m.loadTasks()
}

// toggleFieldFilter puts f among the field values the list is narrowed by, or takes it out.
func (m *Model) toggleFieldFilter(f fieldFilter) {
	out := make([]fieldFilter, 0, len(m.list.fieldFilters)+1)
	for _, x := range m.list.fieldFilters {
		if x.field != f.field || x.value != f.value {
			out = append(out, x)
		}
	}
	if len(out) == len(m.list.fieldFilters) {
		out = append(out, f)
	}
	m.list.fieldFilters = out
}

// assigneeFilterMsg carries the people to narrow the list by.
type assigneeFilterMsg struct {
	users []readmodel.UserRef
	me    string
	err   error
}

// openAssigneeFilterPicker loads the people to narrow the list by (not on My Tasks).
func (m *Model) openAssigneeFilterPicker() tea.Cmd {
	if m.assigneeFilterOff() {
		m.status = tAssigneeFilterMine.In(m.lang)
		return nil
	}
	st, ctx := m.deps.App, m.ctx
	return m.forHere(func() tea.Msg {
		return loadAssigneeFilter(ctx, st.Query())
	})
}

func loadAssigneeFilter(ctx context.Context, q interface {
	ListUsers(context.Context) ([]readmodel.UserRef, error)
	MeGID(context.Context) (string, error)
}) assigneeFilterMsg {
	users, err := q.ListUsers(ctx)
	if err != nil {
		return assigneeFilterMsg{err: err}
	}
	me, _ := q.MeGID(ctx) // (unknown: no 自分)
	return assigneeFilterMsg{users: users, me: me}
}

// showAssigneeFilterPicker shows 自分, then the others by name; those chosen first.
func (m *Model) showAssigneeFilterPicker(msg assigneeFilterMsg) {
	l := m.lang
	if m.assigneeFilterOff() { // moved to My Tasks while loading
		m.status = tAssigneeFilterMine.In(l)
		return
	}
	var people []namedGID
	if msg.me != "" {
		people = append(people, namedGID{gid: msg.me, name: tAssigneeFilterSelf.In(l)})
	}
	others := make([]readmodel.UserRef, 0, len(msg.users))
	for _, u := range msg.users {
		if u.GID != "" && u.GID != msg.me {
			others = append(others, u)
		}
	}
	sort.SliceStable(others, func(i, j int) bool { return others[i].Name < others[j].Name })
	for _, u := range others {
		if !hasGID(people, u.GID) { // once each, should the users come twice
			people = append(people, namedGID{gid: u.GID, name: u.Name})
		}
	}
	for _, c := range m.list.assigneeFilters { // chosen, gone from the people since
		if !hasGID(people, c.gid) {
			people = append(people, c)
		}
	}
	if len(people) == 0 {
		m.status = tAssigneeFilterNone.In(l)
		return
	}
	p := &picker{keepOpen: true, note: tNarrowPickerKeys.In(l), items: []pickerItem{{label: tNarrowClear.In(l), value: narrowClear, keep: true}}}
	for _, chosen := range []bool{true, false} {
		for _, x := range people {
			if hasGID(m.list.assigneeFilters, x.gid) == chosen {
				p.items = append(p.items, pickerItem{value: x.gid, name: x.name})
			}
		}
	}
	p.cursor = 1
	p.eachActs((*Model).pickAssigneeFilter)
	m.picker = p
	m.refreshAssigneePicker(p)
}

func (m *Model) refreshAssigneePicker(p *picker) {
	p.title = narrowTitle(m.lang, tAssigneeFilterTitle, tAssigneeFilterTitleN, len(m.list.assigneeFilters))
	for i := range p.items {
		it := &p.items[i]
		if it.value == narrowClear {
			continue
		}
		it.checked = hasGID(m.list.assigneeFilters, it.value)
		it.label = checkbox(it.checked) + termsafe.String(it.name)
	}
}

// pickAssigneeFilter toggles the person chosen (or clears them all) and reloads the list.
func (m *Model) pickAssigneeFilter(p *picker, item pickerItem) tea.Cmd {
	if item.value == narrowClear {
		m.list.assigneeFilters = nil
	} else {
		m.list.assigneeFilters = toggleNamed(m.list.assigneeFilters, namedGID{gid: item.value, name: item.name})
	}
	m.refreshAssigneePicker(p)
	p.settle()
	m.list.toTop()
	return m.loadTasks()
}

// updateNarrow handles the messages of this file.
func (m *Model) updateNarrow(msg tea.Msg) (tea.Cmd, bool) {
	if msg, ok := msg.(assigneeFilterMsg); ok {
		if msg.err != nil {
			m.status = tAssigneeFilterError.F(m.lang, errText(m.lang, msg.err))
		} else {
			m.showAssigneeFilterPicker(msg)
		}
		return nil, true
	}
	return nil, false
}

// clearNarrowing takes off every narrowing by tag, field and assignee.
func (m *Model) clearNarrowing() {
	m.list.tagFilters, m.list.tagsAll, m.list.fieldFilters, m.list.assigneeFilters = nil, false, nil, nil
}
