package tui

import (
	"context"
	"errors"
	"slices"
	"strings"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/amasok/asagao/internal/app"
	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/readmodel"
	"github.com/amasok/asagao/internal/termsafe"
)

// The named views of an Asana project (Issue #242, design.md 3 章): views.toml's views of
// the project open are tabs under the header; 1〜9 switch to one, ` lists them (and saves,
// overwrites, deletes). Choosing a view puts it into the list's state (mode, filter, tags,
// fields, assignees, grouping); nothing is put in by only opening the project.

// ViewFile is where the named views are kept (app.ViewFile; config.ViewFile).
type ViewFile = app.ViewFile

// viewsState is what the TUI holds of the views: those of one project (as last read), and
// the view last chosen in each project in this run (by name; design.md 3.1).
type viewsState struct {
	project string       // the project views are of ("": none read)
	loading string       // the project whose views are being read
	views   []loadedView // in the file's order
	err     error        // views.toml could not be read: no tabs, nothing saved
	me      string       // my gid ("" unknown): "me" in a view
	chosen  map[string]string
}

// missingValues are a view's values that could not be put in (a tag deleted, a field the
// cache no longer knows, a person not found), as the file has them: they are kept when the
// view is overwritten (design.md 3.3).
type missingValues struct {
	tags, fields, assignees []string
	columns                 []string // "field:<name or gid>" of no field of the project
}

func (v missingValues) count() int {
	return len(v.tags) + len(v.fields) + len(v.assignees) + len(v.columns)
}

// viewColumnNone is a view's columns' word for "nothing" (views.toml cannot keep []).
const viewColumnNone = "none"

// viewColumns are the items the chosen view shows (design-views.md 3.2), not stored until
// the view is overwritten.
type viewColumns struct {
	project, view string   // the project and the view chosen when they were set
	items         []string // empty: none
	set           bool
}

// setViewCols keeps vc as what vc.project's chosen view shows (kept per project, so that
// coming back to a project uses its view's columns again).
func (m *Model) setViewCols(vc viewColumns) {
	if m.list.viewCols == nil {
		m.list.viewCols = map[string]viewColumns{}
	}
	m.list.viewCols[vc.project] = vc
}

// chosenView is the view chosen in the project open while it is still there (not one
// whose content only matches the list's).
func (m *Model) chosenView() (loadedView, bool) {
	vs := m.viewsHere()
	name, ok := m.vw.chosen[m.vw.project]
	if !ok || len(vs) == 0 || m.list.saved != nil {
		return loadedView{}, false
	}
	for _, v := range vs {
		if v.saved.Name == name {
			return v, true
		}
	}
	return loadedView{}, false
}

// viewItems are the items the chosen view shows (ok false: no view is chosen, or it
// follows the project's choice).
func (m *Model) viewItems() ([]string, bool) {
	vc := m.list.viewCols[m.currentProject()]
	if !vc.set || vc.project == "" || vc.project != m.currentProject() {
		return nil, false
	}
	lv, ok := m.chosenView()
	if !ok || lv.saved.Name != vc.view {
		return nil, false
	}
	return vc.items, true
}

// loadedView is a view as views.toml has it and as it is put into the list ("flowed",
// design.md 3.3): gids, "me" as my gid, the values that are missing left out, the grouping
// as the project can have it.
type loadedView struct {
	saved   readmodel.SavedView
	flow    readmodel.SavedView
	narrow  narrowing // flow's conditions with their names (the header's badges)
	groups  groupings // flow's grouping (its label)
	missing missingValues
}

// What to do once the views are read.
type viewsThen int

const (
	viewsJustLoad viewsThen = iota
	viewsThenDigit
	viewsThenPicker
	// viewsThenName applies the view named by --view where the TUI starts (start.go)
	viewsThenName
)

type viewsLoadedMsg struct {
	project string
	views   []loadedView
	me      string
	err     error
	then    viewsThen
	digit   int
}

// viewsProject is the project whose views can be used here: an Asana project or a local
// one (Issue #284; "" elsewhere: My Tasks, the inbox, a GitHub Project), as long as the
// views' file is given.
func (m *Model) viewsProject() string {
	if m.deps.Views == nil || len(m.scopes) == 0 {
		return ""
	}
	sc := m.currentScope()
	if sc.kind != scopeProject || sc.gh != nil || app.OnGitHub(sc.project) {
		return ""
	}
	if sc.local != app.LocalOnly(sc.project) { // (both or neither: a local project's)
		return ""
	}
	return sc.project
}

// deskViews reports whether the views here are a local project's (design.md 2 章): no
// tags, fields, assignees, grouping or where; of the columns only the due date.
func (m *Model) deskViews() bool {
	p := m.viewsProject()
	return p != "" && app.LocalOnly(p)
}

// viewsReady reports whether ` can list the views here.
func (m *Model) viewsReady() bool { return m.viewsProject() != "" }

func (m *Model) viewsFile() app.Views { return app.Views{File: m.deps.Views} }

// viewsHere are the views read of the project open (none when they are of another, or
// could not be read).
func (m *Model) viewsHere() []loadedView {
	if p := m.viewsProject(); p == "" || p != m.vw.project || m.vw.err != nil {
		return nil
	}
	return m.vw.views
}

// loadViewsIfMoved reads the views of the project open when they are not read yet (the
// project changed): loadTasks calls it, so every way into a project reads them.
func (m *Model) loadViewsIfMoved() tea.Cmd {
	p := m.viewsProject()
	if p == "" || p == m.vw.project || p == m.vw.loading {
		return nil
	}
	return m.loadViews(viewsJustLoad, 0)
}

// loadViews reads views.toml again (what the CLI and MCP changed is seen) and puts the
// open project's views as they are put into the list.
func (m *Model) loadViews(then viewsThen, digit int) tea.Cmd {
	p := m.viewsProject()
	if p == "" {
		return nil
	}
	m.vw.loading = p
	views, st, ctx, l := m.viewsFile(), m.deps.App, m.ctx, m.lang
	return func() tea.Msg {
		msg := viewsLoadedMsg{project: p, then: then, digit: digit}
		vs, err := views.List(p)
		if err != nil {
			msg.err = err
			return msg
		}
		msg.views, msg.me, msg.err = flowViews(ctx, l, st, p, vs)
		return msg
	}
}

// flowViews are vs as they are put into project's list: the names of a hand-written file
// as gids (the cache's), "me" as my gid; what is not found is left out (missingValues).
func flowViews(ctx context.Context, l i18n.Lang, st *app.UseCases, project string, vs []readmodel.SavedView) ([]loadedView, string, error) {
	q := st.Query()
	me, _ := q.MeGID(ctx) // (before the first sync: "me" is missing)
	var (
		tags      []readmodel.TagCount
		fields    []readmodel.FieldName
		users     []readmodel.UserRef
		gfields   []readmodel.GroupField
		needTags  bool
		needField bool
		needUsers bool
		needGroup bool
		needCols  bool
		choices   []readmodel.CardFieldChoice
	)
	for _, v := range vs {
		needTags = needTags || len(v.Tags) > 0
		needField = needField || len(v.Fields) > 0
		needUsers = needUsers || len(v.Assignees) > 0
		needGroup = needGroup || strings.Contains(v.GroupBy, "field:")
		needCols = needCols || slices.ContainsFunc(v.Columns, func(c string) bool { return strings.HasPrefix(c, cardItemField) })
	}
	var err error
	if needTags {
		if tags, err = q.ListTags(ctx); err != nil {
			return nil, me, err
		}
	}
	if needField {
		if fields, err = q.CustomFieldNames(ctx); err != nil {
			return nil, me, err
		}
	}
	if needUsers {
		if users, err = q.ListUsers(ctx); err != nil {
			return nil, me, err
		}
	}
	if needGroup {
		if gfields, err = q.ProjectGroupFields(ctx, project); err != nil {
			return nil, me, err
		}
	}
	if needCols {
		cs, state, err := q.CardFieldChoices(ctx, project)
		if err != nil {
			return nil, me, err
		}
		if state == app.CardFieldsListed {
			choices = cs
		}
	}
	out := make([]loadedView, 0, len(vs))
	for _, v := range vs {
		lv := loadedView{saved: v}
		f := readmodel.SavedView{Project: v.Project, Name: v.Name, Mode: v.Mode, Status: v.Status, Where: v.Where}
		f.Columns, lv.missing.columns = flowColumns(v.Columns, choices)
		for _, t := range v.Tags {
			g, name, ok := findTag(tags, t)
			if !ok {
				lv.missing.tags = append(lv.missing.tags, t)
				continue
			}
			if !hasGID(lv.narrow.tags, g) {
				lv.narrow.tags = append(lv.narrow.tags, namedGID{gid: g, name: name})
			}
		}
		for _, x := range v.Fields {
			ff, ok := findField(fields, x)
			if !ok {
				lv.missing.fields = append(lv.missing.fields, x)
				continue
			}
			if !hasField(lv.narrow.fields, ff) {
				lv.narrow.fields = append(lv.narrow.fields, ff)
			}
		}
		for _, a := range v.Assignees {
			if a == "any" || a == "all" { // everyone: no condition
				continue
			}
			p, ok := findUser(ctx, q, users, me, a, tAssigneeFilterSelf.In(l))
			if !ok {
				lv.missing.assignees = append(lv.missing.assignees, a)
				continue
			}
			if !hasGID(lv.narrow.assignees, p.gid) {
				lv.narrow.assignees = append(lv.narrow.assignees, p)
			}
		}
		lv.narrow.tagsAll = v.TagMatch == "all" && len(lv.narrow.tags) > 1
		lv.groups = storedGroupings(v.GroupBy, gfields)
		f.Tags, f.Fields, f.Assignees = gidsOf(lv.narrow.tags), fieldStrings(lv.narrow.fields), gidsOf(lv.narrow.assignees)
		if lv.narrow.tagsAll {
			f.TagMatch = "all"
		}
		f.GroupBy = lv.groups.Stored()
		lv.flow = f.Compact()
		out = append(out, lv)
	}
	return out, me, nil
}

// flowColumns are a view's columns as the TUI uses them (design-views.md 3.1): each
// "field:<name or gid>" as "field:<gid>" of the project's fields (choices), a column
// named twice once; the fields not found are missing. nil when none is left of columns
// that were not "none" (the view follows the project's choice).
func flowColumns(cols []string, choices []readmodel.CardFieldChoice) (flow, missing []string) {
	if cols == nil {
		return nil, nil
	}
	flow = []string{}
	for _, c := range cols {
		if name, ok := strings.CutPrefix(c, cardItemField); ok {
			gid, found := findColumnField(choices, name)
			if !found {
				missing = append(missing, c)
				continue
			}
			c = cardItemField + gid
		}
		if !slices.Contains(flow, c) {
			flow = append(flow, c)
		}
	}
	if len(flow) == 0 {
		return nil, missing
	}
	return flow, missing
}

// findColumnField is the field of choices whose gid is arg, else the one whose name is
// arg (ASCII case ignored); several of the name are none.
func findColumnField(choices []readmodel.CardFieldChoice, arg string) (string, bool) {
	var named []string
	for _, c := range choices {
		if c.ID == arg {
			return c.ID, true
		}
		if asciiOnlyFold(c.Name) == asciiOnlyFold(arg) && !slices.Contains(named, c.ID) {
			named = append(named, c.ID)
		}
	}
	if len(named) != 1 {
		return "", false
	}
	return named[0], true
}

// storedGroupings is raw (ViewState.GroupBy's form) as resolveGrouping reads it for a
// project whose single-choice fields are fields: what cannot be used is dropped.
func storedGroupings(raw string, fields []readmodel.GroupField) groupings {
	if raw == "" {
		return nil
	}
	if g := app.StoredGrouping(raw, nil); g.Kind == groupAssignee {
		return groupings{g}
	}
	return app.StoredGroupings(raw, fields)
}

// findTag is the tag arg names: its gid, or its exact name when one tag has it.
func findTag(tags []readmodel.TagCount, arg string) (gid, name string, ok bool) {
	var named []readmodel.TagCount
	for _, t := range tags {
		if t.GID == arg {
			return t.GID, t.Name, true
		}
		if t.Name == arg {
			named = append(named, t)
		}
	}
	if len(named) == 1 {
		return named[0].GID, named[0].Name, true
	}
	return "", "", false
}

// findField is a view's field condition ("<field>=<value>" or "<field>", the field a gid or
// a name, ASCII case aside, that one field has) as the list keeps it.
func findField(fields []readmodel.FieldName, arg string) (fieldFilter, bool) {
	name, value := readmodel.ParseFieldFilter(arg)
	var named []readmodel.FieldName
	for _, f := range fields {
		if f.GID == name {
			return fieldFilter{field: f.GID, fieldName: f.Name, value: value}, true
		}
		if asciiOnlyFold(f.Name) == asciiOnlyFold(name) && !slices.ContainsFunc(named, func(x readmodel.FieldName) bool { return x.GID == f.GID }) {
			named = append(named, f)
		}
	}
	if len(named) == 1 {
		return fieldFilter{field: named[0].GID, fieldName: named[0].Name, value: value}, true
	}
	return fieldFilter{}, false
}

// asciiOnlyFold is s with ASCII letters in lower case (as SQLite's NOCASE; other letters
// are compared as they are).
func asciiOnlyFold(s string) string {
	b := []byte(s)
	for i, c := range b {
		if 'A' <= c && c <= 'Z' {
			b[i] = c + 'a' - 'A'
		}
	}
	return string(b)
}

// findUser is the person a names: "me" (my gid, named self), a gid, or a name the cache
// resolves.
func findUser(ctx context.Context, q app.Query, users []readmodel.UserRef, me, a, self string) (namedGID, bool) {
	if a == "me" || (me != "" && a == me) {
		if me == "" {
			return namedGID{}, false
		}
		return namedGID{gid: me, name: self}, true
	}
	for _, u := range users {
		if u.GID == a {
			return namedGID{gid: u.GID, name: u.Name}, true
		}
	}
	g, err := q.ResolveUser(ctx, a)
	if err != nil || g == "" {
		return namedGID{}, false
	}
	name := a
	for _, u := range users {
		if u.GID == g {
			name = u.Name
		}
	}
	if g == me {
		name = self
	}
	return namedGID{gid: g, name: name}, true
}

// fieldStrings are the field values chosen as views.toml writes them: "<gid>=<value>", or
// "<gid>" for "has a value".
func fieldStrings(fs []fieldFilter) []string {
	var out []string
	for _, f := range fs {
		if f.value == "" {
			out = append(out, f.field)
		} else {
			out = append(out, f.field+"="+f.value)
		}
	}
	return out
}

// updateViews handles the messages of this file.
func (m *Model) updateViews(msg tea.Msg) (tea.Cmd, bool) {
	switch msg := msg.(type) {
	case viewsLoadedMsg:
		return m.onViewsLoaded(msg), true
	case viewGroupSetMsg:
		if msg.err != nil {
			m.status = tWriteError.F(m.lang, i18n.Message(m.lang, msg.err))
		}
		if msg.project != m.currentProject() {
			return nil, true
		}
		return m.loadTasks(), true
	case viewSavedMsg:
		return m.onViewSaved(msg), true
	}
	return nil, false
}

func (m *Model) onViewsLoaded(msg viewsLoadedMsg) tea.Cmd {
	if m.vw.loading == msg.project {
		m.vw.loading = ""
	}
	if msg.project != m.viewsProject() { // moved to another project meanwhile
		if msg.then == viewsThenName {
			return m.startOnViews(msg) // (the start goes on without the view)
		}
		return nil
	}
	m.vw.project, m.vw.views, m.vw.err = msg.project, msg.views, msg.err
	if msg.err == nil {
		m.vw.me = msg.me
	} else {
		m.vw.views = nil
	}
	if msg.then == viewsThenName {
		return m.startOnViews(msg)
	}
	if msg.err != nil && msg.then != viewsJustLoad {
		m.status = tViewsLoadFailed.F(m.lang, termsafe.String(i18n.Message(m.lang, msg.err)))
		return nil
	}
	if msg.then != viewsJustLoad && (m.picker != nil || m.prompt.mode != promptNone || m.search.active || m.bulkAsk != nil) {
		return nil // something else was opened while the views were read: it stays
	}
	switch msg.then {
	case viewsThenDigit:
		switch {
		case len(m.vw.views) == 0:
			m.status = tViewsNone.F(m.lang, m.actionKey("views"))
		case msg.digit > len(m.vw.views):
			m.status = tViewsNoNumber.F(m.lang, msg.digit)
		default:
			return m.applyView(m.vw.views[msg.digit-1])
		}
	case viewsThenPicker:
		m.showViewPicker()
	}
	return nil
}

// viewDigit switches to the n-th view (1〜9) of the project, as views.toml has it now.
func (m *Model) viewDigit(n int) tea.Cmd {
	if m.viewsProject() == "" {
		m.status = tViewsProjectOnly.In(m.lang)
		return nil
	}
	return m.loadViews(viewsThenDigit, n)
}

// --- the state now, and the view it is ---

// currentView is the list's state now as a view of the project open (flowed: gids, my gid
// as it is): the mode, the filter, the conditions of Issue #240 and the grouping.
func (m *Model) currentView() readmodel.SavedView {
	v := readmodel.SavedView{
		Project:   m.viewsProject(),
		Mode:      readmodel.ViewModes[min(int(m.mode), len(readmodel.ViewModes)-1)],
		Status:    readmodel.ViewStatuses[min(int(m.list.filter), len(readmodel.ViewStatuses)-1)],
		Tags:      gidsOf(m.list.tagFilters),
		Fields:    fieldStrings(m.list.fieldFilters),
		Assignees: gidsOf(m.list.assigneeFilters),
		GroupBy:   m.list.grouping.Stored(),
		Where:     m.whereOfList().name(), // (a view's project is one where it applies)
	}
	if m.list.tagsAll && len(m.list.tagFilters) > 1 {
		v.TagMatch = "all"
	}
	if items, ok := m.viewItems(); ok { // (design-views.md 3.4)
		v.Columns = slices.Clone(items)
		if len(items) == 0 {
			v.Columns = []string{viewColumnNone}
		}
	}
	if m.deskViews() { // only what a local project's view can have (#284 design.md 3.2)
		v.Tags, v.Fields, v.Assignees, v.TagMatch, v.GroupBy = nil, nil, nil, "", ""
		if m.list.localWhere == whereAll { // (local or asana: its references, Issue #313)
			v.Where = ""
		}
		if v.Columns != nil {
			v.Columns = deskColumns(v.Columns)
		}
	}
	return v.Compact()
}

// deskColumns are cols as a local project's view has them: the due date, or none.
func deskColumns(cols []string) []string {
	if slices.Contains(cols, cardItemDue) {
		return []string{cardItemDue}
	}
	return []string{viewColumnNone}
}

// activeView is the view that is the list's now (design.md 3.1): the one last chosen in
// this project while it is still there (changed: the state is no longer the view's), else
// the first whose content is the state's; -1 for none.
func (m *Model) activeView() (int, bool) {
	vs := m.viewsHere()
	if len(vs) == 0 || m.list.saved != nil { // (a saved search shown is no view's state)
		return -1, false
	}
	cur := m.currentView()
	if name, ok := m.vw.chosen[m.vw.project]; ok {
		for i, v := range vs {
			if v.saved.Name == name {
				return i, !v.flow.Same(cur)
			}
		}
	}
	for i, v := range vs {
		if v.flow.Same(cur) {
			return i, false
		}
	}
	return -1, false
}

func (m *Model) chooseView(project, name string) {
	if m.vw.chosen == nil {
		m.vw.chosen = map[string]string{}
	}
	m.vw.chosen[project] = name
}

type viewGroupSetMsg struct {
	project string
	err     error
}

// applyView puts lv into the list (design.md 3.3): the mode, the filter, the conditions
// (each axis replaced, none when the view has none), the grouping (kept per project as |
// keeps it); the search words go, the cursor goes to the top. What could not be found is
// left out and said.
func (m *Model) applyView(lv loadedView) tea.Cmd {
	project := m.viewsProject()
	if project == "" || lv.saved.Project != project {
		return nil
	}
	m.mode = viewMode(max(0, slices.Index(readmodel.ViewModes, orDefault(lv.flow.Mode, readmodel.ViewModes[0]))))
	m.list.filter = filterMode(max(0, slices.Index(readmodel.ViewStatuses, orDefault(lv.flow.Status, readmodel.ViewStatuses[0]))))
	if app.LocalOnly(project) { // (its own: the Asana projects' stays as it is, Issue #313)
		m.list.localWhere = whereOf(lv.flow.Where)
	} else {
		m.list.where = whereOf(lv.flow.Where)
	}
	m.list.tagFilters = slices.Clone(lv.narrow.tags)
	m.list.tagsAll = lv.narrow.tagsAll
	m.list.fieldFilters = slices.Clone(lv.narrow.fields)
	m.list.assigneeFilters = slices.Clone(lv.narrow.assignees)
	m.list.saved = nil
	m.search.query = ""
	m.search.active = false
	m.search.input.Blur()
	m.search.input.Reset()
	m.focus = paneList
	m.tl.follow = ""
	m.list.toTop()
	m.board.col, m.board.row, m.board.colOffset = 0, 0, 0
	m.chooseView(project, lv.saved.Name)
	vc := viewColumns{project: project, view: lv.saved.Name}
	if cols := lv.flow.Columns; cols != nil {
		vc.set = true
		vc.items = slices.DeleteFunc(slices.Clone(cols), func(c string) bool { return c == viewColumnNone })
	}
	m.setViewCols(vc)
	name := termsafe.String(lv.saved.Name)
	if n := lv.missing; n.count() > 0 {
		m.status = tViewMissing.F(m.lang, name, missingSummary(m.lang, n))
	} else {
		m.status = tViewChosen.F(m.lang, name)
	}
	st, raw, ctx := m.deps.App, lv.saved.GroupBy, m.ctx
	return func() tea.Msg {
		return viewGroupSetMsg{project: project, err: st.ViewState().SetGroupBy(ctx, project, raw)}
	}
}

func orDefault(s, def string) string {
	if s == "" {
		return def
	}
	return s
}

// missingSummary says how many of each kind were left out: "タグ 1 つ、項目 2 つ".
func missingSummary(l i18n.Lang, n missingValues) string {
	var parts []string
	if c := len(n.tags); c > 0 {
		parts = append(parts, tViewMissingTags.F(l, c))
	}
	if c := len(n.fields); c > 0 {
		parts = append(parts, tViewMissingFields.F(l, c))
	}
	if c := len(n.assignees); c > 0 {
		parts = append(parts, tViewMissingPeople.F(l, c))
	}
	if c := len(n.columns); c > 0 {
		parts = append(parts, tViewMissingColumns.F(l, c))
	}
	return strings.Join(parts, tViewMissingJoin.In(l))
}

// --- the list of the views (`) ---

// Values of the view chooser's items that are not a view (a view's is viewItemPrefix and
// its name).
const (
	viewItemPrefix   = "view\x00"
	viewItemSave     = "\x00save"
	viewItemOverride = "\x00overwrite"
	viewItemDelete   = "\x00delete"
)

// openViewPicker reads the views again and lists them.
func (m *Model) openViewPicker() tea.Cmd {
	if m.viewsProject() == "" {
		m.status = tViewsProjectOnly.In(m.lang)
		return nil
	}
	return m.loadViews(viewsThenPicker, 0)
}

// viewSummary is a view's mode and conditions as the header writes them.
func (m *Model) viewSummary(lv loadedView) string {
	l := m.lang
	parts := []string{viewModeLabel(l, lv.flow.Mode)}
	if lv.flow.Status != "" {
		f := filterMode(max(0, slices.Index(readmodel.ViewStatuses, lv.flow.Status)))
		parts = append(parts, f.Label(l))
	}
	if w := whereOf(lv.flow.Where); w != whereAll {
		parts = append(parts, w.label(l))
	}
	parts = append(parts, lv.narrow.badges(m.width)...)
	if gs := lv.groups; gs.Nested() || gs.First().Kind != groupSection {
		parts = append(parts, gs.Label(l))
	}
	if cols := lv.flow.Columns; cols != nil {
		n := len(cols)
		if slices.Equal(cols, []string{viewColumnNone}) {
			n = 0
		}
		parts = append(parts, tViewColumnsCount.F(l, n))
	}
	return strings.Join(parts, "  ")
}

func viewModeLabel(l i18n.Lang, mode string) string {
	switch mode {
	case "board":
		return tViewModeBoard.In(l)
	case "timeline":
		return tViewModeTimeline.In(l)
	case "calendar":
		return tViewModeCalendar.In(l)
	}
	return tViewModeList.In(l)
}

// viewTabName is a view's name for a tab, its number first (none past 9).
func viewTabName(i int, name string, cut int) string {
	s := termsafe.String(name)
	if cut > 0 && ansi.StringWidth(s) > cut {
		s = ansi.Truncate(s, cut, "…")
	}
	if i < 9 {
		return string(rune('1'+i)) + " " + s
	}
	return s
}

func (m *Model) showViewPicker() {
	l := m.lang
	vs := m.viewsHere()
	if m.vw.err != nil { // the file cannot be read: nothing is written
		m.status = tViewsLoadFailed.F(l, termsafe.String(i18n.Message(l, m.vw.err)))
		return
	}
	active, dirty := m.activeView()
	p := &picker{kind: pickView, title: tViewsTitle.F(l, termsafe.String(m.currentScope().name))}
	for i, v := range vs {
		hint := m.viewSummary(v)
		if i == active {
			if dirty {
				hint += "  " + tViewChanged.In(l)
			} else {
				hint += "  " + tViewCurrent.In(l)
			}
		}
		num := "  "
		if i < 9 {
			num = string(rune('1'+i)) + " "
		}
		p.items = append(p.items, pickerItem{label: num + termsafe.String(v.saved.Name), value: viewItemPrefix + v.saved.Name, name: v.saved.Name, hint: hint})
	}
	if len(vs) > 0 {
		p.items = append(p.items, pickerItem{label: "────────", header: true})
	}
	if m.list.saved != nil { // what is shown is a saved search's, which a view cannot hold
		p.items = append(p.items, pickerItem{label: tViewSaveNew.In(l), hint: tViewSavedSearchShown.In(l), disabled: true})
	} else {
		p.items = append(p.items, pickerItem{label: tViewSaveNew.In(l), value: viewItemSave})
	}
	if active >= 0 && dirty {
		name := vs[active].saved.Name
		p.items = append(p.items, pickerItem{label: tViewOverwrite.F(l, termsafe.String(name)), value: viewItemOverride, name: name})
	}
	if len(vs) > 0 {
		p.items = append(p.items, pickerItem{label: tViewDeleteOne.In(l), value: viewItemDelete})
	}
	if active >= 0 {
		p.cursor = active
	}
	p.cursor = nextChoosable(p.items, p.cursor, 1)
	m.picker = p
}

// handleViewPicker runs the choice of a chooser of this file; ok is false for others.
func (m *Model) handleViewPicker(p *picker, item pickerItem) (tea.Cmd, bool) {
	switch p.kind {
	case pickView:
		switch item.value {
		case viewItemSave:
			m.openPrompt(promptViewName)
			return m.prompt.input.Focus(), true
		case viewItemOverride:
			return m.overwriteView(item.name), true
		case viewItemDelete:
			m.showDeleteViewTarget()
			return nil, true
		}
		if name, ok := strings.CutPrefix(item.value, viewItemPrefix); ok {
			for _, v := range m.viewsHere() {
				if v.saved.Name == name {
					return m.applyView(v), true
				}
			}
		}
		return nil, true
	case pickDeleteViewTarget:
		name, ok := strings.CutPrefix(item.value, viewItemPrefix)
		if !ok {
			return nil, true
		}
		m.picker = &picker{kind: pickDeleteView, title: tViewDeleteAsk.F(m.lang, termsafe.String(name)),
			items: []pickerItem{{label: tPickCancel.In(m.lang)}, {label: tPickDelete.In(m.lang), value: name}}}
		return nil, true
	case pickDeleteView:
		if item.value == "" {
			return nil, true // やめる
		}
		return m.deleteView(item.value), true
	}
	return nil, false
}

func (m *Model) showDeleteViewTarget() {
	vs := m.viewsHere()
	p := &picker{kind: pickDeleteViewTarget, title: tViewDeleteTitle.In(m.lang)}
	for i, v := range vs {
		p.items = append(p.items, pickerItem{label: viewTabName(i, v.saved.Name, 0), value: viewItemPrefix + v.saved.Name, hint: m.viewSummary(v)})
	}
	if len(p.items) == 0 {
		m.status = tViewsNone.F(m.lang, m.actionKey("views"))
		return
	}
	m.picker = p
}

// --- saving, overwriting, deleting ---

type viewSaveKind int

const (
	viewSaveNew viewSaveKind = iota
	viewSaveOverwrite
	viewSaveDelete
	viewSaveRename // (verbs: viewwindow.go)
)

type viewSavedMsg struct {
	project string
	name    string
	to      string // viewSaveRename: its new name
	kind    viewSaveKind
	err     error
}

// viewToWrite is the state now as views.toml keeps it: my gid as "me".
func (m *Model) viewToWrite(name string) readmodel.SavedView {
	v := m.currentView()
	v.Name = name
	if me := m.vw.me; me != "" {
		for i, a := range v.Assignees {
			if a == me {
				v.Assignees[i] = "me"
			}
		}
	}
	return v
}

// saveNewView saves the state now as a new view named name (the prompt's).
func (m *Model) saveNewView(name string) tea.Cmd {
	project := m.viewsProject()
	switch {
	case project == "" || project != m.vw.project:
		m.status = tViewsProjectOnly.In(m.lang)
		return nil
	case m.vw.err != nil:
		m.status = tViewsLoadFailed.F(m.lang, termsafe.String(i18n.Message(m.lang, m.vw.err)))
		return nil
	case m.list.saved != nil:
		m.status = tViewSavedSearchShown.In(m.lang)
		return nil
	}
	v, views := m.viewToWrite(name), m.viewsFile()
	return func() tea.Msg {
		return viewSavedMsg{project: project, name: name, kind: viewSaveNew, err: views.Save(v, false)}
	}
}

// overwriteView writes the state now over the view named name, with the values of it that
// could not be put in added back (they are not seen, so they are not taken away; design.md
// 3.3), and its grouping as written when the list's is still what it made of it.
func (m *Model) overwriteView(name string) tea.Cmd {
	project := m.viewsProject()
	var lv *loadedView
	for i, v := range m.viewsHere() {
		if v.saved.Name == name {
			lv = &m.vw.views[i]
		}
	}
	if m.list.saved != nil {
		m.status = tViewSavedSearchShown.In(m.lang)
		return nil
	}
	if project == "" || lv == nil {
		m.status = tViewGone.F(m.lang, termsafe.String(name))
		return nil
	}
	v := m.viewToWrite(name)
	if n := lv.missing; n.count() > 0 {
		kept := len(v.Tags)
		v.Tags = appendMissing(v.Tags, n.tags)
		if len(n.tags) > 0 && kept <= 1 && lv.saved.TagMatch == "all" { // (one tag shown matched either way)
			v.TagMatch = "all"
		}
		v.Fields = appendMissing(v.Fields, n.fields)
		v.Assignees = appendMissing(v.Assignees, n.assignees)
	}
	if v.GroupBy == lv.flow.GroupBy { // what could not be used of it stays
		v.GroupBy = lv.saved.GroupBy
	}
	v.Columns = overwriteColumns(v.Columns, *lv)
	views := m.viewsFile()
	return func() tea.Msg {
		return viewSavedMsg{project: project, name: name, kind: viewSaveOverwrite, err: views.Replace(v)}
	}
}

// overwriteColumns are the columns to write over lv (design-views.md 3.4): what the view
// has (names and the columns not found too) when cols is still what it made of it; else
// cols with the columns not found added back, "none" dropped when there are others, as
// many as a view can have; nil (following the project's choice) as it is.
func overwriteColumns(cols []string, lv loadedView) []string {
	if slices.Equal(cols, lv.flow.Columns) {
		return lv.saved.Columns
	}
	if cols == nil || len(lv.missing.columns) == 0 {
		return cols
	}
	out := slices.DeleteFunc(slices.Clone(cols), func(c string) bool { return c == viewColumnNone })
	for _, c := range lv.missing.columns {
		if len(out) >= app.MaxViewColumns || slices.Contains(out, c) ||
			strings.HasPrefix(c, cardItemField) && countCardFields(out) >= app.MaxViewColumnFields {
			continue
		}
		out = append(out, c)
	}
	if len(out) == 0 {
		return []string{viewColumnNone}
	}
	return out
}

func appendMissing(xs, missing []string) []string {
	for _, x := range missing {
		if !slices.Contains(xs, x) {
			xs = append(xs, x)
		}
	}
	return xs
}

// deleteView deletes the view named name; the list stays as it is.
func (m *Model) deleteView(name string) tea.Cmd {
	project := m.viewsProject()
	if project == "" {
		return nil
	}
	views := m.viewsFile()
	return func() tea.Msg {
		return viewSavedMsg{project: project, name: name, kind: viewSaveDelete, err: views.Remove(project, name)}
	}
}

func (m *Model) onViewSaved(msg viewSavedMsg) tea.Cmd {
	l, name := m.lang, termsafe.String(msg.name)
	framed := m.onFrameSaved(msg)
	if msg.err != nil {
		switch {
		case msg.kind != viewSaveNew && errors.Is(msg.err, app.ErrViewNotFound):
			m.status = tViewGone.F(l, name)
		default:
			m.status = tViewSaveFailed.F(l, termsafe.String(i18n.Message(l, msg.err)))
		}
		if msg.kind == viewSaveNew && !framed && msg.project == m.viewsProject() && m.prompt.mode == promptNone {
			m.openPrompt(promptViewName) // the name again, to change it
			m.prompt.input.SetValue(msg.name)
			m.prompt.input.CursorEnd()
			return tea.Batch(m.prompt.input.Focus(), m.loadViews(viewsJustLoad, 0))
		}
		return m.loadViews(viewsJustLoad, 0)
	}
	switch msg.kind {
	case viewSaveNew, viewSaveOverwrite:
		if vc, ok := m.list.viewCols[msg.project]; ok && vc.set && vc.view == m.vw.chosen[msg.project] { // (they are the saved view's now)
			vc.view = msg.name
			m.setViewCols(vc)
		}
		m.chooseView(msg.project, msg.name)
		if msg.kind == viewSaveNew {
			m.status = tViewSaved.F(l, name)
			break
		}
		m.status = tViewOverwritten.F(l, name)
	case viewSaveRename: // (chosen, and its own columns, under its new name)
		if m.vw.chosen[msg.project] == msg.name {
			m.chooseView(msg.project, msg.to)
		}
		if vc, ok := m.list.viewCols[msg.project]; ok && vc.view == msg.name {
			vc.view = msg.to
			m.setViewCols(vc)
		}
		m.status = tFrameRenamed.F(l, termsafe.String(msg.to))
	case viewSaveDelete:
		if m.vw.chosen[msg.project] == msg.name {
			delete(m.vw.chosen, msg.project)
			delete(m.list.viewCols, msg.project)
		}
		m.status = tViewDeleted.F(l, name)
	}
	return m.loadViews(viewsJustLoad, 0)
}

// --- the tabs ---

// viewTabsShown reports whether the tabs' line is drawn under the header: the project open
// has views and neither search words nor a saved search are shown.
func (m *Model) viewTabsShown() bool {
	return !m.verbs() && len(m.viewsHere()) > 0 && m.search.query == "" && m.list.saved == nil
}

// headView is the view shown, for the header of verbs, which has no tabs (board 3-2): its
// digit and name, with * once something else than it is shown ("": none).
func (m *Model) headView() string {
	i, changed := m.activeView()
	if i < 0 || m.search.query != "" {
		return ""
	}
	s := viewTabName(i, one(m.viewsHere()[i].saved.Name), 24)
	if changed {
		s += "*"
	}
	return s
}

// headerHeight is the lines above the panes: the header, and the tabs when shown.
func (m *Model) headerHeight() int {
	if m.viewTabsShown() {
		return 2
	}
	return 1
}

// renderViewTabs draws the tabs' line (design.md 3.1): "  [1 担当者別*]  2 期限切れ  ` ビュー".
// Names are cut to 12 columns; when the tabs still do not fit, those around the active
// one are shown with ‹ › at the ends, and the hint on the right is left out.
func (m *Model) renderViewTabs() string {
	if !m.viewTabsShown() {
		return ""
	}
	vs := m.viewsHere()
	active, dirty := m.activeView()
	tabs := make([]string, len(vs))
	for i, v := range vs {
		s := viewTabName(i, v.saved.Name, 12)
		if i == active {
			if dirty {
				s += "*"
			}
			tabs[i] = m.st.selected.Render("[" + s + "]")
		} else {
			tabs[i] = " " + s + " "
		}
	}
	width := func(lo, hi int) int { // tabs lo..hi with their gaps and marks
		w := 1
		for i := lo; i <= hi; i++ {
			w += ansi.StringWidth(tabs[i]) + 1
		}
		if lo > 0 {
			w += 2
		}
		if hi < len(tabs)-1 {
			w += 2
		}
		return w
	}
	hint := m.st.dim.Render(m.actionKey("views") + " " + tViewsTabHint.In(m.lang))
	lo, hi := 0, len(tabs)-1
	if width(lo, hi)+ansi.StringWidth(hint)+1 <= m.width {
		line := " " + strings.Join(tabs, " ")
		return line + strings.Repeat(" ", max(1, m.width-ansi.StringWidth(line)-ansi.StringWidth(hint))) + hint
	}
	if width(lo, hi) > m.width {
		lo, hi = max(0, active), max(0, active)
		for grown := true; grown; {
			grown = false
			if hi+1 < len(tabs) && width(lo, hi+1) <= m.width {
				hi, grown = hi+1, true
			}
			if lo > 0 && width(lo-1, hi) <= m.width {
				lo, grown = lo-1, true
			}
		}
	}
	line := " "
	if lo > 0 {
		line += "‹ "
	}
	line += strings.Join(tabs[lo:hi+1], " ")
	if hi < len(tabs)-1 {
		line += " ›"
	}
	return ansi.Truncate(line, m.width, "")
}
