package tui

import (
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/amasok/asagao/internal/domain/desk"
	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/readmodel"
)

// f 絞る (Issue #326, board 3-1, design-3.md 1 章): everything that narrows the list in one
// window. It holds no condition of its own: its rows change those of the list (narrow.go,
// deskfilter.go, searches.go), and the list behind is read again each time.

// The headings a filter window can open on.
const (
	seeStatus = "status"
	seePeople = "people"
	seeTags   = "tags"
	seeFields = "fields"
	seeSaved  = "saved"
)

// facetsShown is how many people and tags the window lists; the rest are behind ほか N ….
const facetsShown = 5

// facet is a person or a tag to narrow by, and how many tasks of the list have it.
type facet struct {
	namedGID
	n int
}

// filterState is what the filter window shows besides the list's own narrowings.
type filterState struct {
	at     string // the row the cursor goes to when the rows come (a windowRow.id)
	loaded bool
	read   int     // the last read asked for; an answer to one before it is dropped
	people []facet // in the order shown: those chosen first
	tags   []facet
	fields []readmodel.FieldOption
	saved  []readmodel.SavedSearch
	why    string // why the saved searches cannot be read
}

type filterLoadedMsg struct {
	seq    int
	read   int
	people []facet
	tags   []facet
	fields []readmodel.FieldOption
	saved  []readmodel.SavedSearch
	why    string
	err    error
}

// openFilterWindow opens f's window with the cursor on heading at ("": the status).
func (m *Model) openFilterWindow(at string) tea.Cmd {
	if m.activityListed() { // (who made the changes: activityverbs.go)
		return m.openActivityFilter()
	}
	if at == "" {
		at = seeStatus
	}
	if m.overviewPaneShown() { // (what is narrowed is seen behind the window)
		m.focus = paneList
	}
	m.actSeq++
	w := &actWindow{kind: windowFilter, seq: m.actSeq, filter: &filterState{at: at}}
	m.act = w
	w.cursor = nextRow(m.actRows(), 0, 1)
	m.actCursorTo(at)
	return m.loadFilter()
}

// actCursorTo puts the window's cursor on row id, if it is there.
func (m *Model) actCursorTo(id string) bool {
	i := slices.IndexFunc(m.actRows(), func(r windowRow) bool { return !r.still && (r.id == id || strings.HasPrefix(r.id, id+":")) })
	if i >= 0 {
		m.act.cursor = i
	}
	return i >= 0
}

// actRowID is the id of the row the window's cursor is on ("": none).
func (m *Model) actRowID() string {
	if rows := m.actRows(); m.act.cursor >= 0 && m.act.cursor < len(rows) {
		return rows[m.act.cursor].id
	}
	return ""
}

// loadFilter reads the people, the tags, the fields and the saved searches, and how many
// tasks of the list have each: those the status, the place and the search leave, whatever
// people, tags and fields are chosen.
func (m *Model) loadFilter() tea.Cmd {
	w := m.act
	st, ctx, l, now := m.deps.App, m.ctx, m.lang, m.deps.Now()
	seq, sc, query, status, where, saved := w.seq, m.currentScope(), m.search.query, m.list.filter, m.shownWhere(), m.list.saved
	found, searches := m.search.remote.foundFor(query), m.searches()
	w.filter.read++
	read := w.filter.read
	return func() tea.Msg {
		msg := filterLoadedMsg{seq: seq, read: read}
		var rows []row
		if saved != nil {
			rows, msg.err = savedRows(ctx, l, st, *saved, query, status, narrowing{}, now)
		} else {
			rows, msg.err = queryRows(ctx, l, st, sc, nil, query, status, where, narrowing{}, now, found)
		}
		if msg.err != nil {
			return msg
		}
		people, tags := map[string]int{}, map[string]int{} // (a task names its tags: two of one name count alike)
		counted := map[string]bool{}
		for _, r := range rows {
			if r.task == nil || r.depth > 0 || counted[r.task.GID] {
				continue
			}
			counted[r.task.GID] = true
			if r.task.Assignee != nil {
				people[r.task.Assignee.GID]++
			}
			for _, t := range r.task.Tags {
				tags[lineName(t)]++ // (the list's are on one line: names.go)
			}
		}
		who := loadAssigneeFilter(ctx, st.Query())
		if msg.err = who.err; msg.err != nil {
			return msg
		}
		for _, p := range filterPeople(l, who) {
			msg.people = append(msg.people, facet{namedGID: p, n: people[p.gid]})
		}
		all, err := st.Query().ListTags(ctx)
		if msg.err = err; err != nil {
			return msg
		}
		for _, t := range all {
			msg.tags = append(msg.tags, facet{namedGID: namedGID{gid: t.GID, name: t.Name}, n: tags[lineName(t.Name)]})
		}
		if msg.fields, msg.err = st.Query().ListFieldOptions(ctx); msg.err != nil {
			return msg
		}
		if msg.saved, err = searches.List(); err != nil {
			msg.why = i18n.Message(l, err)
		}
		return msg
	}
}

// filterPeople are the people to narrow by, once each: me, then the others by name.
func filterPeople(l i18n.Lang, msg assigneeFilterMsg) []namedGID {
	var out []namedGID
	if msg.me != "" {
		out = append(out, namedGID{gid: msg.me, name: tAssigneeFilterSelf.In(l)})
	}
	others := slices.Clone(msg.users)
	sort.SliceStable(others, func(i, j int) bool { return others[i].Name < others[j].Name })
	for _, u := range others {
		if u.GID != "" && !hasGID(out, u.GID) {
			out = append(out, namedGID{gid: u.GID, name: u.Name})
		}
	}
	return out
}

func (m *Model) onFilterLoaded(msg filterLoadedMsg) {
	w := m.act
	if w == nil || w.kind != windowFilter || w.seq != msg.seq || w.filter.read != msg.read {
		return
	}
	if msg.err != nil {
		m.status = tFieldLoadError.F(m.lang, one(i18n.Message(m.lang, msg.err)))
		return
	}
	at := w.filter.at
	if at == "" {
		at = m.actRowID()
	}
	f := w.filter
	first := !f.loaded
	was := map[string]int{} // (the order stays while it is open: the cursor is on one of them)
	for i, x := range slices.Concat(f.people, f.tags) {
		was[x.gid] = i
	}
	f.loaded, f.people, f.tags, f.fields, f.saved, f.why = true, msg.people, msg.tags, msg.fields, msg.saved, msg.why
	if first {
		m.sortFacets()
	} else {
		f.people = withChosen(f.people, m.list.assigneeFilters)
		f.tags = withChosen(f.tags, m.list.tagFilters)
		keep := func(xs []facet) {
			sort.SliceStable(xs, func(i, j int) bool { return was[xs[i].gid] < was[xs[j].gid] })
		}
		keep(f.people)
		keep(f.tags)
	}
	f.at = ""
	m.actCursorTo(at)
}

// withChosen is xs with those chosen that are no longer known, to be taken off.
func withChosen(xs []facet, chosen []namedGID) []facet {
	for _, c := range chosen {
		if !slices.ContainsFunc(xs, func(x facet) bool { return x.gid == c.gid }) {
			xs = append(xs, facet{namedGID: c})
		}
	}
	return xs
}

// sortFacets puts the people and the tags chosen first, then those of the most tasks.
func (m *Model) sortFacets() {
	f := m.act.filter
	order := func(xs []facet, chosen []namedGID) []facet {
		xs = withChosen(xs, chosen)
		sort.SliceStable(xs, func(i, j int) bool {
			if a, b := hasGID(chosen, xs[i].gid), hasGID(chosen, xs[j].gid); a != b {
				return a
			}
			return xs[i].n > xs[j].n
		})
		return xs
	}
	f.people = order(f.people, m.list.assigneeFilters)
	f.tags = order(f.tags, m.list.tagFilters)
}

// --- its rows ---

// choices is a row of values side by side, one of them on: turn chooses the next (dir 1)
// or the one before.
type choices struct {
	names []string
	on    int
}

func (c choices) step(dir int) int { return (c.on + dir + len(c.names)) % len(c.names) }

func (m *Model) filterRows() []windowRow {
	if q := strings.TrimSpace(m.act.search.query); q != "" {
		return m.filterFind(q)
	}
	l, f := m.lang, m.act.filter
	head := m.st.paneTitle.Render
	pink := m.st.text().Foreground(m.st.bar)
	why := func(id string) string {
		if len(m.scopes) == 0 {
			return ""
		}
		why := m.gate(id)
		if why != "" && m.inGitHubProject() {
			why = tSeeNotOnGitHub.In(l)
		}
		return why
	}
	// the status
	rows := []windowRow{{label: head(tSeeStatus.In(l)), value: tSeeOnlyOne.In(l), still: true}}
	st := m.statusChoices()
	sep := tSideSep.In(l)
	if m.width < actWidth { // (the one on beside them)
		sep = tShowJoin.In(l)
	}
	label, value := "  "+strings.Join(st.names, sep), st.names[st.on]
	if ansi.StringWidth(label)+2+ansi.StringWidth(value) > m.windowSize(actWidth, m.height).w-4 { // (no room beside them)
		names := slices.Clone(st.names)
		names[st.on] = "[" + names[st.on] + "]"
		label, value = "  "+strings.Join(names, " "), ""
	}
	rows = append(rows, windowRow{id: seeStatus, label: label, value: value, tint: &pink,
		turn: func(m *Model, dir int) tea.Cmd { return m.filterStatus(filterMode(m.statusChoices().step(dir))) }})

	// the assignee: Asana's people, and a local-only task's own
	if w := why("assignee_filter"); w != "" || m.assigneeFilterOff() {
		if w == "" {
			w = tAssigneeFilterMine.In(l)
		}
		rows = append(rows, windowRow{id: seePeople, label: tSeeAssignee.In(l), why: w})
	} else {
		rows = append(rows, windowRow{label: head(tSeeAssignee.In(l)), value: tSeeAnyCount.In(l), still: true})
		rows = append(rows, m.facetRows(seePeople, f.people, m.list.assigneeFilters)...)
		if m.deskFilterApplies() {
			d := m.deskAssigneeChoices()
			label := "  " + m.st.localText.Render(markLocal) + " " + strings.Join(d.names[1:], tSideSep.In(l))
			rows = append(rows, windowRow{id: "desk", label: label, value: d.names[d.on], tint: m.tintOf(d.on > 0, &pink),
				turn: func(m *Model, dir int) tea.Cmd {
					return m.filterBy(filterValueDeskAssignee + deskAssigneeValues[m.deskAssigneeChoices().step(dir)])
				}})
		}
	}

	// the tags
	if w := why("tag_filter"); w != "" {
		rows = append(rows, windowRow{id: seeTags, label: tSeeTags.In(l), why: w})
	} else {
		match := tSeeAny.In(l)
		if m.list.tagsAll {
			match = tSeeAll.In(l)
		}
		rows = append(rows, windowRow{id: seeTags, label: head(tSeeTags.In(l)), value: match, open: true, act: func(m *Model) tea.Cmd {
			m.list.tagsAll = !m.list.tagsAll
			return m.filtered(false)
		}})
		rows = append(rows, m.facetRows(seeTags, f.tags, m.list.tagFilters)...)
	}

	// the fields
	fields := windowRow{id: seeFields, label: head(tSeeFields.In(l)), value: tSeeOpens.In(l), stays: true, act: (*Model).openFieldOf}
	var names []string
	for _, o := range f.fields {
		if n := one(o.FieldName); !slices.Contains(names, n) {
			names = append(names, n)
		}
	}
	if len(names) > 0 {
		fields.label += "  " + m.someNames(names, 3)
	}
	if chosen := (narrowing{fields: m.list.fieldFilters}).badges(m.width); len(chosen) > 0 {
		fields.value, fields.tint = strings.Join(chosen, " "), &pink
	}
	if w := why("field_filter"); w != "" {
		fields.why, fields.act = w, nil
	} else if f.loaded && len(names) == 0 && len(m.list.fieldFilters) == 0 {
		fields.why, fields.act = tSeeNone.In(l), nil
	}
	rows = append(rows, fields)

	// whose tasks
	p := m.placeChoices()
	place := windowRow{id: "place", label: head(tSeePlace.In(l)) + "  " + tSeePlaces.In(l), value: p.names[p.on], tint: m.tintOf(p.on > 0, &pink),
		turn: func(m *Model, dir int) tea.Cmd {
			return m.filterBy(filterValueWhere + listWhere(m.placeChoices().step(dir)).name())
		}}
	if !m.whereApplies() {
		place.why, place.turn = tWhereProjectsOnly.In(l), nil
	}
	rows = append(rows, place)

	// what a local-only task waits for
	if m.deskFilterApplies() {
		d := m.deskDepsNow()
		rows = append(rows, windowRow{id: "deps", label: head(tSeeDeps.In(l)) + "  " + d, value: tSeeOpens.In(l), act: (*Model).openDepsFilter})
	}

	saved := windowRow{id: seeSaved, label: head(tSeeSaved.In(l)), value: tSeeOpens.In(l), stays: true, act: (*Model).openSavedSearchPicker}
	switch {
	case m.list.saved != nil:
		saved.label += "  " + one(m.list.saved.Name)
	case len(f.saved) > 1:
		saved.label += "  " + tSeeAndMore.F(l, one(f.saved[0].Name), len(f.saved)-1)
	case len(f.saved) == 1:
		saved.label += "  " + one(f.saved[0].Name)
	case f.why != "":
		saved.why, saved.act = one(f.why), nil
	case f.loaded:
		saved.why, saved.act = tSeeNone.In(l), nil
	}
	rows = append(rows, saved)
	// (what enter does is whole: a list of names is cut instead)
	inner := m.windowSize(actWidth, m.height).w - 4
	for i := range rows {
		if r := &rows[i]; (r.id == seeFields || r.id == seeSaved) && r.why == "" {
			r.label = ansi.Truncate(r.label, max(1, inner-min(ansi.StringWidth(r.value), inner/2)-2), "…")
		}
	}
	return rows
}

// tintOf is tint when on (nil: as the other values, dim).
func (m *Model) tintOf(on bool, tint *lipgloss.Style) *lipgloss.Style {
	if on {
		return tint
	}
	return nil
}

// someNames are the first n of names, and how many more.
func (m *Model) someNames(names []string, n int) string {
	s := strings.Join(names[:min(n, len(names))], tSideSep.In(m.lang))
	if len(names) > n {
		s = tSeeAndMore.F(m.lang, s, len(names)-n)
	}
	return s
}

// facetRows are the first people (or tags) of xs, and how many are left.
func (m *Model) facetRows(kind string, xs []facet, chosen []namedGID) []windowRow {
	var out []windowRow
	left := 0
	for i, x := range xs {
		if i >= facetsShown || x.n == 0 && !hasGID(chosen, x.gid) {
			left++
			continue
		}
		out = append(out, m.facetRow(kind, x, hasGID(chosen, x.gid)))
	}
	if left > 0 {
		out = append(out, windowRow{id: kind + ":rest", label: "  " + tSeeRest.F(m.lang, left), stays: true, act: func(m *Model) tea.Cmd {
			if kind == seeTags {
				return m.openTagPicker()
			}
			return m.openAssigneeFilterPicker()
		}})
	}
	return out
}

func (m *Model) facetRow(kind string, x facet, on bool) windowRow {
	name := one(x.name)
	if kind == seeTags {
		name = m.st.who.Render("#" + name)
	}
	count := ""
	if x.n > 0 {
		count = strconv.Itoa(x.n)
	}
	text := m.st.text()
	return windowRow{id: kind + ":" + x.gid, label: "  " + m.checkMark(on) + name, value: count, tint: &text, open: true, act: func(m *Model) tea.Cmd {
		if kind == seeTags {
			m.list.tagFilters = toggleNamed(m.list.tagFilters, x.namedGID)
		} else {
			m.list.assigneeFilters = toggleNamed(m.list.assigneeFilters, x.namedGID)
		}
		return m.filtered(false)
	}}
}

// checkMark is a check box, its mark in the accent.
func (m *Model) checkMark(on bool) string {
	if !on {
		return checkbox(false)
	}
	return strings.Replace(checkbox(true), "✓", m.st.text().Foreground(m.st.bar).Render("✓"), 1)
}

// filterFind are the values whose name has q: all of them, those not listed too.
func (m *Model) filterFind(q string) []windowRow {
	l, f := m.lang, m.act.filter
	has := func(name string) bool { return strings.Contains(strings.ToLower(name), strings.ToLower(q)) }
	var rows []windowRow
	for i, name := range m.statusChoices().names {
		if has(name) {
			rows = append(rows, windowRow{id: "status:" + name, label: "  " + m.checkMark(filterMode(i) == m.list.filter) + name, value: tSeeStatus.In(l), open: true,
				act: func(m *Model) tea.Cmd { return m.filterStatus(filterMode(i)) }})
		}
	}
	if !m.assigneeFilterOff() && m.gate("assignee_filter") == "" {
		for _, x := range f.people {
			if has(x.name) {
				rows = append(rows, m.facetRow(seePeople, x, hasGID(m.list.assigneeFilters, x.gid)))
			}
		}
	}
	if m.gate("tag_filter") == "" {
		for _, x := range f.tags {
			if has("#" + x.name) {
				rows = append(rows, m.facetRow(seeTags, x, hasGID(m.list.tagFilters, x.gid)))
			}
		}
	}
	if m.gate("field_filter") == "" {
		for _, o := range f.fields {
			x := fieldFilter{field: o.FieldGID, fieldName: o.FieldName, value: o.Option}
			name := one(o.FieldName) + ": " + one(o.Option)
			if has(name) {
				rows = append(rows, windowRow{id: "field:" + fieldOptionValue(x), label: "  " + m.checkMark(hasField(m.list.fieldFilters, x)) + name,
					value: tSeeFields.In(l), open: true, act: func(m *Model) tea.Cmd {
						m.toggleFieldFilter(x)
						return m.filtered(false)
					}})
			}
		}
	}
	for _, s := range f.saved {
		if has(s.Name) {
			rows = append(rows, windowRow{id: "saved:" + s.Name, label: "  " + one(s.Name), value: tSeeSaved.In(l), open: true,
				act: func(m *Model) tea.Cmd { return tea.Batch(m.applySavedSearch(s.Name), m.loadFilter()) }})
		}
	}
	return rows
}

// --- the values side by side ---

func (m *Model) statusChoices() choices {
	c := choices{on: int(m.list.filter)}
	for f := range filterCount {
		c.names = append(c.names, m.statusName(f))
	}
	return c
}

// statusName is a status as the window and the header of verbs write it.
func (m *Model) statusName(f filterMode) string {
	switch f {
	case filterDueWeek:
		return tSeeWeek.In(m.lang)
	case filterCompleted:
		return tSeeDone.In(m.lang)
	}
	return f.Label(m.lang)
}

func (m *Model) placeChoices() choices {
	return choices{on: int(*m.whereOfList()), names: []string{tSeeBoth.In(m.lang), tSeeOnlyLocal.In(m.lang), tSeeOnlyAsana.In(m.lang)}}
}

// deskAssigneeValues are the values of a local-only task's own assignee, in the order they
// are shown (deskFilterItems).
var deskAssigneeValues = []string{"", desk.AssigneeMe, desk.AssigneeAgent, desk.AssigneeNone}

func (m *Model) deskAssigneeChoices() choices {
	l := m.lang
	return choices{on: max(0, slices.Index(deskAssigneeValues, m.list.deskAssignee)),
		names: []string{tFilterAll.In(l), tFilterDeskMe.In(l), tFilterDeskAgent.In(l), tFilterDeskNone.In(l)}}
}

// deskDepsNow is the choice of 前提 in force.
func (m *Model) deskDepsNow() string {
	for _, it := range m.deskFilterItems() {
		if it.value == filterValueDeskDeps+m.list.deskDeps {
			return it.label
		}
	}
	return tFilterAll.In(m.lang)
}

// --- what its rows do ---

func (m *Model) filterStatus(f filterMode) tea.Cmd {
	m.list.filter = f
	return m.filtered(true)
}

// filterBy makes the choice value of the classic chooser of f.
func (m *Model) filterBy(value string) tea.Cmd {
	return tea.Batch(m.chooseFilter(value), m.loadFilter())
}

// filtered reads the list again; counts: how many have each value changed too.
func (m *Model) filtered(counts bool) tea.Cmd {
	m.list.toTop()
	if counts {
		return tea.Batch(m.loadTasks(), m.loadFilter())
	}
	return m.loadTasks()
}

// openDepsFilter chooses what a local-only task waits for.
func (m *Model) openDepsFilter() tea.Cmd {
	p := &picker{kind: pickFilter, title: tSeeDeps.In(m.lang)}
	for _, it := range m.deskFilterItems() {
		if !strings.HasPrefix(it.value, filterValueDeskDeps) {
			continue
		}
		if it.value == filterValueDeskDeps+m.list.deskDeps {
			p.cursor = len(p.items)
		}
		p.items = append(p.items, it)
	}
	m.picker = p
	return nil
}

// openFieldOf chooses the field whose values to narrow by.
func (m *Model) openFieldOf() tea.Cmd {
	st, ctx := m.deps.App, m.ctx
	return func() tea.Msg {
		opts, err := st.Query().ListFieldOptions(ctx)
		return fieldsOfMsg{options: opts, err: err}
	}
}

type fieldsOfMsg struct {
	options []readmodel.FieldOption
	err     error
}

func (m *Model) showFieldOf(msg fieldsOfMsg) {
	if msg.err != nil {
		m.status = tFieldLoadError.F(m.lang, i18n.Message(m.lang, msg.err))
		return
	}
	p := &picker{kind: pickFieldOf, title: tSeeFields.In(m.lang), options: msg.options}
	add := func(gid, name string) {
		if !slices.ContainsFunc(p.items, func(it pickerItem) bool { return it.value == gid }) {
			p.items = append(p.items, pickerItem{label: one(name), value: gid, name: name})
		}
	}
	for _, f := range m.list.fieldFilters { // (one gone from the cache can be taken off)
		add(f.field, f.fieldName)
	}
	for _, o := range msg.options {
		add(o.FieldGID, o.FieldName)
	}
	if len(p.items) == 0 {
		m.status = tFieldNoFilter.In(m.lang)
		return
	}
	m.countFieldOf(p)
	m.picker = p
}

// countFieldOf says beside each field of p how many of its values are chosen.
func (m *Model) countFieldOf(p *picker) {
	for i := range p.items {
		n := 0
		for _, f := range m.list.fieldFilters {
			if f.field == p.items[i].value {
				n++
			}
		}
		p.items[i].hint = ""
		if n > 0 {
			p.items[i].hint = strconv.Itoa(n)
		}
	}
}

// fieldOfChosen opens the values of the field chosen in p.
func (m *Model) fieldOfChosen(p *picker, item pickerItem) {
	opts := slices.DeleteFunc(slices.Clone(p.options), func(o readmodel.FieldOption) bool { return o.FieldGID != item.value })
	m.showFieldFilterPickerOf(opts, item.value)
}

// openFilter is the action filter and its kin: in classic their own chooser, in verbs the
// window on their heading.
func openFilter(at string, classic func(*Model) tea.Cmd) func(*Model) tea.Cmd {
	return inWindow(func(m *Model) tea.Cmd { return m.openFilterWindow(at) }, classic)
}

// inWindow runs window in verbs and classic in classic.
func inWindow(window, classic func(*Model) tea.Cmd) func(*Model) tea.Cmd {
	return func(m *Model) tea.Cmd {
		if m.verbs() {
			return window(m)
		}
		return classic(m)
	}
}

// --- taking everything off ---

// clearFilters is f f: every narrowing off but the words searched for.
func (m *Model) clearFilters() tea.Cmd {
	m.act = nil
	n := &m.list
	if n.filter == filterOpen && *m.whereOfList() == whereAll && n.saved == nil && len(n.tagFilters)+len(n.fieldFilters)+len(n.assigneeFilters) == 0 &&
		!n.tagsAll && n.deskAssignee == "" && n.deskDeps == "" {
		m.status = tSeeNothing.In(m.lang)
		return nil
	}
	if m.list.saved != nil {
		m.board.col, m.board.row, m.board.colOffset = 0, 0, 0
	}
	m.list.saved, m.list.filter = nil, filterOpen
	*m.whereOfList() = whereAll
	m.list.deskAssignee, m.list.deskDeps = "", ""
	m.clearNarrowing()
	m.list.toTop()
	m.status = tSeeCleared.In(m.lang)
	return m.loadTasks()
}

// afterFilterPicker settles the window once key was handled by chooser p opened from it: it
// stays open, whatever was chosen.
func (m *Model) afterFilterPicker(p *picker, key string) tea.Cmd {
	switch {
	case key == "q":
		m.act = nil
	case key == "esc":
		m.picker = p.back
		if p.back != nil {
			m.countFieldOf(p.back)
		} else {
			at := m.actRowID()
			m.sortFacets()
			m.actCursorTo(at)
		}
	case m.picker != nil:
		m.picker.back = p
	default: // (what the counts are of changed)
		return m.loadFilter()
	}
	return nil
}

// listedCount is how many tasks the list has as it is narrowed now.
func (m *Model) listedCount() int {
	if m.calendarActive() {
		n := 0
		first := monthStart(m.cal.day).Format(time.DateOnly)
		last := monthStart(m.cal.day).AddDate(0, 1, -1).Format(time.DateOnly)
		for day, ts := range m.cal.tasks {
			if first <= day && day <= last {
				n += len(ts)
			}
		}
		return n
	}
	n := 0
	for _, r := range m.list.all {
		if r.notif == nil && r.task != nil && r.depth == 0 {
			n++
		}
	}
	return n
}
