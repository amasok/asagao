package tui

import (
	"context"
	"encoding/json"
	"slices"
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/amasok/asagao/internal/app"
	"github.com/amasok/asagao/internal/domain/oneline"
	ghmodel "github.com/amasok/asagao/internal/github/model"
	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/readmodel"
	"github.com/amasok/asagao/internal/termsafe"
	"github.com/amasok/asagao/internal/ui/format"
)

// What a project's board cards and list rows show (Issue #259, #271 design.md 2・3 章):
// "the shown items", in order: "assignee", "due", "tags" and "field:<id>". The choice is
// kept per project in the store (ui:card_fields:<project>) as
// {"columns":[…],"fields":[…]} (fields: the field ids of columns, for an older asagao);
// no key = not chosen (the default: the three words and the important fields).

// The limits of a stored choice (design-fields.md 7.3, #271 design.md 3 章): a longer value
// is not read; ids past the 30th, longer than 100 bytes, empty, repeated or of another
// form are dropped, and items past the 33rd.
const (
	maxCardFieldsRaw = 8 << 10
	maxCardFields    = 30
	maxCardFieldID   = 100
	maxCardColumns   = 3 + maxCardFields
)

// The shown items that are not a field; a field's is cardItemField and its id.
const (
	cardItemAssignee = "assignee"
	cardItemDue      = "due"
	cardItemTags     = "tags"
	cardItemField    = "field:"
)

// cardItemWords are the items that are not a field, in the order the default shows them.
var cardItemWords = []string{cardItemAssignee, cardItemDue, cardItemTags}

// cardChoice is a project's stored choice of what its cards and list rows show (#271).
type cardChoice struct {
	items []string // the items in order; nil: not chosen (the default), empty: none
}

// cardFieldsState is the Model's part about what the open project's cards show.
type cardFieldsState struct {
	// cardFields is the choice of cardFieldsProject (read or made here).
	cardFields        cardChoice
	cardFieldsProject string
	// cardFieldsKnown are the fields of a project as last read (with the tasks or by ").
	cardFieldsKnown cardFieldsKnown
	// cardFieldsGen goes up when cardFields change here and when a write of them ends: a
	// read started before (tasksLoadedMsg.cardFieldsGen) does not bring an older value back.
	cardFieldsGen int
	// cardFieldsSaving is the write running; cardFieldsQueued the latest choice made
	// meanwhile, written next (one write at a time: an older one never lands last).
	cardFieldsSaving *cardFieldsWrite
	cardFieldsQueued *cardFieldsWrite
	// cardFieldsLocal: each project's choice made here, and cardFieldsGen when it was made
	// or its write last ended (a read of the project started before that is not taken: on
	// coming back to a project, too). One entry per project changed in this run.
	cardFieldsLocal map[string]cardFieldsLocal
}

// cardFieldsKnown are the fields project has (CardFieldChoices): ids in the project's
// order and those shown by default (the important single / multi selects). listed false:
// they are not known (not fetched, the plan has none): no field is left out for it.
type cardFieldsKnown struct {
	project       string
	ids, defaults []string
	names         []string // of ids
	listed        bool
}

func knownCardFields(project string, choices []readmodel.CardFieldChoice, state app.CardFieldsState) cardFieldsKnown {
	k := cardFieldsKnown{project: project, listed: state == app.CardFieldsListed || state == app.CardFieldsNone}
	for _, c := range choices {
		k.ids, k.names = append(k.ids, c.ID), append(k.names, c.Name)
		if c.Default {
			k.defaults = append(k.defaults, c.ID)
		}
	}
	return k
}

type cardFieldsLocal struct {
	choice cardChoice
	gen    int
}

// cardFieldsWrite is a choice to store (items nil: forget it).
type cardFieldsWrite struct {
	project string
	choice  cardChoice
}

// cardFieldsJSON is the stored form; each key is read on its own (parseCardFields).
type cardFieldsJSON struct {
	Columns json.RawMessage `json:"columns"`
	Fields  json.RawMessage `json:"fields"`
}

// parseCardFields reads a stored choice of project's cards (#271 design.md 3 章): not
// chosen for none, one too long or one that is not the JSON. columns is read first: the
// known items of the form of project's place, each once, the first maxCardColumns (and
// maxCardFields fields); [] is "none". When columns is missing, not an array or has only
// items dropped, fields (an older asagao's) is read: the three words and its fields.
func parseCardFields(project, raw string) cardChoice {
	if raw == "" || len(raw) > maxCardFieldsRaw {
		return cardChoice{}
	}
	var v cardFieldsJSON
	if err := json.Unmarshal([]byte(raw), &v); err != nil {
		return cardChoice{}
	}
	github := app.OnGitHub(project)
	if items, ok := parseCardColumns(v.Columns, github); ok {
		return cardChoice{items: items}
	}
	var ids []string
	if len(v.Fields) == 0 || json.Unmarshal(v.Fields, &ids) != nil || ids == nil {
		return cardChoice{}
	}
	items := slices.Clone(cardItemWords)
	n := 0
	for _, id := range ids {
		if n == maxCardFields {
			break
		}
		if it := cardItemField + id; cardFieldIDValid(id, github) && !slices.Contains(items, it) {
			items = append(items, it)
			n++
		}
	}
	return cardChoice{items: items}
}

// parseCardColumns reads the stored columns (ok false: none to use, see parseCardFields).
func parseCardColumns(raw json.RawMessage, github bool) ([]string, bool) {
	var elems []json.RawMessage
	if len(raw) == 0 || json.Unmarshal(raw, &elems) != nil || elems == nil {
		return nil, false
	}
	if len(elems) == 0 {
		return []string{}, true
	}
	out, fields := []string{}, 0
	for _, e := range elems {
		if len(out) == maxCardColumns {
			break
		}
		var s string
		if json.Unmarshal(e, &s) != nil || !cardItemValid(s, github) || slices.Contains(out, s) {
			continue
		}
		if strings.HasPrefix(s, cardItemField) {
			if fields == maxCardFields {
				continue
			}
			fields++
		}
		out = append(out, s)
	}
	if len(out) == 0 { // (a later asagao's items only)
		return nil, false
	}
	return out, true
}

// cardItemValid reports whether s is a shown item: a word or a field of the form of its
// place.
func cardItemValid(s string, github bool) bool {
	if slices.Contains(cardItemWords, s) {
		return true
	}
	id, ok := strings.CutPrefix(s, cardItemField)
	return ok && cardFieldIDValid(id, github)
}

// cardFieldIDValid reports whether id is of the form of a field's id: digits (Asana's) or,
// of a GitHub Project, [A-Za-z0-9_-].
func cardFieldIDValid(id string, github bool) bool {
	if id == "" || len(id) > maxCardFieldID {
		return false
	}
	for _, c := range []byte(id) {
		switch {
		case c >= '0' && c <= '9':
		case github && (c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c == '_' || c == '-'):
		default:
			return false
		}
	}
	return true
}

// formatCardFields is the stored form of a choice: its items, and their fields' ids in
// the same order for an older asagao.
func formatCardFields(c cardChoice) string {
	items, fields := c.items, []string{}
	if items == nil {
		items = []string{}
	}
	for _, it := range items {
		if id, ok := strings.CutPrefix(it, cardItemField); ok {
			fields = append(fields, id)
		}
	}
	b, _ := json.Marshal(struct {
		Columns []string `json:"columns"`
		Fields  []string `json:"fields"`
	}{items, fields})
	return string(b)
}

// loadCardFields reads the choice of project's cards (ok false: not read).
func loadCardFields(ctx context.Context, st *app.UseCases, project string) (cardChoice, bool) {
	raw, err := st.ViewState().CardFields(ctx, project)
	if err != nil {
		return cardChoice{}, false
	}
	return parseCardFields(project, raw), true
}

// loadCardFieldsKnown reads the fields project has (nil: not read).
func loadCardFieldsKnown(ctx context.Context, st *app.UseCases, project string) *cardFieldsKnown {
	choices, state, err := st.Query().CardFieldChoices(ctx, project)
	if err != nil {
		return nil
	}
	k := knownCardFields(project, choices, state)
	return &k
}

// chosenCardFields is the open project's choice (ok false: it is not read, or is
// another project's).
func (m *Model) chosenCardFields() (cardChoice, bool) {
	if m.cardFieldsProject == "" || m.cardFieldsProject != m.currentProject() {
		return cardChoice{}, false
	}
	return m.cardFields, true
}

// shownItems are what the open project's cards and list rows show (#271 design.md 2 章):
// the chosen view's, else the project's choice, else the default; a field the project no
// longer has is left out.
func (m *Model) shownItems() []string {
	items, ok := m.viewItems()
	if !ok {
		c, read := m.chosenCardFields()
		if !read || c.items == nil {
			return m.defaultItems()
		}
		items = c.items
	}
	if m.localCards() { // only the due date has a value (#284 design.md 3.3; the choice stays)
		if shows(items, cardItemDue) {
			return []string{cardItemDue}
		}
		return []string{}
	}
	k := m.cardFieldsKnown
	out := make([]string, 0, len(items))
	for _, it := range items {
		if id, field := strings.CutPrefix(it, cardItemField); field && k.project == m.currentProject() && k.listed && !slices.Contains(k.ids, id) {
			continue
		}
		out = append(out, it)
	}
	return out
}

// localCards reports whether the open project is a local one, whose cards and rows can
// show only the due date (no assignee, tags or fields).
func (m *Model) localCards() bool { return app.LocalOnly(m.currentProject()) }

// defaultItems are what is shown when nothing is chosen: the three words, then the
// project's important single / multi select fields (as they are known).
func (m *Model) defaultItems() []string {
	out := slices.Clone(cardItemWords)
	if k := m.cardFieldsKnown; k.project == m.currentProject() {
		for _, id := range k.defaults {
			out = append(out, cardItemField+id)
		}
	}
	return out
}

// shows reports whether items has item.
func shows(items []string, item string) bool { return slices.Contains(items, item) }

// onCardFieldsLoaded takes the choice a read of the tasks brought (onTasksLoaded), unless
// it was changed here since the read started, or a write of it has not ended: then the
// choice made here stays.
func (m *Model) onCardFieldsLoaded(msg tasksLoadedMsg) {
	if msg.cardKnown != nil {
		m.cardFieldsKnown = *msg.cardKnown
	}
	m.takeCardFields(msg.cardFieldsFor, msg.cardFields, msg.cardFieldsGen)
}

// takeCardFields makes c, read from the store for project when m.cardFieldsGen was gen,
// the choice shown, unless the choice of project was changed here since (or its write has
// not ended): then the one made here. A read of no project ("": a saved search, My
// Tasks…) changes nothing, so a choice is never taken for "not chosen" because it was not
// read.
func (m *Model) takeCardFields(project string, c cardChoice, gen int) {
	if project == "" {
		return
	}
	if w := m.pendingCardFields(project); w != nil {
		c = w.choice
	} else if l, ok := m.cardFieldsLocal[project]; ok && l.gen > gen {
		c = l.choice
	}
	m.cardFields, m.cardFieldsProject = c, project
}

// pendingCardFields is the latest choice of project's cards not written yet (nil: none).
func (m *Model) pendingCardFields(project string) *cardFieldsWrite {
	if project == "" {
		return nil
	}
	for _, w := range []*cardFieldsWrite{m.cardFieldsQueued, m.cardFieldsSaving} {
		if w != nil && w.project == project {
			return w
		}
	}
	return nil
}

// setCardFields makes c (items nil: not chosen) the open project's choice and writes it,
// one write at a time.
func (m *Model) setCardFields(project string, c cardChoice) tea.Cmd {
	m.cardFields, m.cardFieldsProject = c, project
	m.cardFieldsGen++
	m.touchCardFields(project, c)
	w := &cardFieldsWrite{project: project, choice: c}
	if m.cardFieldsSaving != nil {
		m.cardFieldsQueued = w
		return nil
	}
	m.cardFieldsSaving = w
	return m.writeCardFields(w)
}

// touchCardFields records c as project's choice made here, at the present cardFieldsGen:
// a read started before is not taken for project (takeCardFields).
func (m *Model) touchCardFields(project string, c cardChoice) {
	if m.cardFieldsLocal == nil {
		m.cardFieldsLocal = map[string]cardFieldsLocal{}
	}
	m.cardFieldsLocal[project] = cardFieldsLocal{choice: c, gen: m.cardFieldsGen}
}

type cardFieldsSavedMsg struct {
	w   *cardFieldsWrite
	err error
}

func (m *Model) writeCardFields(w *cardFieldsWrite) tea.Cmd {
	st := m.deps.App
	return func() tea.Msg {
		var err error
		if w.choice.items == nil {
			err = st.ViewState().ClearCardFields(m.ctx, w.project)
		} else {
			err = st.ViewState().SetCardFields(m.ctx, w.project, formatCardFields(w.choice))
		}
		return cardFieldsSavedMsg{w: w, err: err}
	}
}

// onCardFieldsSaved ends a write: the choice made meanwhile is written next.
func (m *Model) onCardFieldsSaved(msg cardFieldsSavedMsg) tea.Cmd {
	if msg.w != m.cardFieldsSaving {
		return nil
	}
	m.cardFieldsGen++ // a read started during the write may have the value before it
	if l, ok := m.cardFieldsLocal[msg.w.project]; ok {
		m.touchCardFields(msg.w.project, l.choice)
	}
	if msg.err != nil {
		m.status = tWriteError.F(m.lang, errText(m.lang, msg.err))
		if m.pendingCardFields(msg.w.project) == m.cardFieldsSaving { // nothing after it: the next read shows what is stored
			delete(m.cardFieldsLocal, msg.w.project)
		}
	}
	if q := m.cardFieldsQueued; q != nil {
		m.cardFieldsQueued, m.cardFieldsSaving = nil, q
		return m.writeCardFields(q)
	}
	m.cardFieldsSaving = nil
	return nil
}

// --- the chooser (") ---

type cardFieldsMsg struct {
	project string
	choices []readmodel.CardFieldChoice
	state   app.CardFieldsState
	err     error
	// stored: the choice read with them when m.cardFieldsGen was gen (the chooser may come
	// before the tasks' read: it checks what the store has, not "not chosen")
	stored cardChoice
	gen    int
}

// openCardFields reads the fields the open project's cards can show, to choose them, and
// the choice stored.
func (m *Model) openCardFields() tea.Cmd {
	project := m.currentProject()
	if project == "" {
		m.status = tCardFieldsOpenProject.In(m.lang)
		return nil
	}
	st, gen := m.deps.App, m.cardFieldsGen
	return m.forHere(func() tea.Msg {
		choices, state, err := st.Query().CardFieldChoices(m.ctx, project)
		msg := cardFieldsMsg{project: project, choices: choices, state: state, err: err, gen: gen}
		if err == nil {
			raw, rerr := st.ViewState().CardFields(m.ctx, project)
			msg.stored, msg.err = parseCardFields(project, raw), rerr
		}
		return msg
	})
}

// The values of the chooser's items that are not a shown item.
const (
	cardFieldsReset         = "\x00reset"
	cardFieldsAutoWidth     = "\x00auto"
	cardFieldsFollowProject = "\x00follow"
	cardFieldsOwnView       = "\x00own"
)

// cardFieldsOf is what the chooser of what cards show is about: the project, and the fields
// its cards can show.
type cardFieldsOf struct {
	project string
	choices []readmodel.CardFieldChoice
	state   app.CardFieldsState
}

func (m *Model) showCardFields(msg cardFieldsMsg) {
	if msg.project != m.currentProject() { // moved to another project meanwhile
		return
	}
	m.cardFieldsKnown = knownCardFields(msg.project, msg.choices, msg.state)
	m.takeCardFields(msg.project, msg.stored, msg.gen)
	p := &picker{keepOpen: true, note: tCardFieldsOrderKeys.In(m.lang),
		cards: &cardFieldsOf{project: msg.project, choices: msg.choices, state: msg.state}}
	m.picker = p
	m.refreshCardFields(p)
	p.cursor = nextChoosable(p.items, 0, 1)
}

// cardFieldsShown are the items project's cards show now (shownItems), or while an item
// is dragged the order it is dragged to (not written until it is let go).
func (m *Model) cardFieldsShown(p *picker) []string {
	if p.cards.project != m.currentProject() {
		return nil
	}
	if p.drag != nil {
		return p.drag.order
	}
	return m.shownItems()
}

// cardItemLabel is the chooser's name of item and its hint (ok false: a field p does not
// list).
func (m *Model) cardItemLabel(p *picker, item string) (name, hint string, ok bool) {
	l := m.lang
	switch item {
	case cardItemAssignee:
		return tCardFieldsAssignee.In(l), "", true
	case cardItemDue:
		return tCardFieldsDue.In(l), "", true
	case cardItemTags:
		if app.OnGitHub(p.cards.project) {
			return tCardFieldsLabels.In(l), "", true
		}
		return tCardFieldsTags.In(l), "", true
	}
	id, _ := strings.CutPrefix(item, cardItemField)
	i := slices.IndexFunc(p.cards.choices, func(c readmodel.CardFieldChoice) bool { return c.ID == id })
	if i < 0 || p.cards.state != app.CardFieldsListed {
		return "", "", false
	}
	c := p.cards.choices[i]
	hint = cardFieldTypeName(l, p.cards.project, c.Type)
	if c.Default {
		hint = tCardFieldsTypeImportant.F(l, hint)
	}
	return oneline.String(c.Name), hint, true
}

// refreshCardFields shows in p the choice as it is now (design-picker.md 1 章): the first
// rows, the items shown in their order, the others in a fixed order; the cursor staying on
// its item (on the next one when its item went away).
func (m *Model) refreshCardFields(p *picker) {
	l := m.lang
	at := ""
	if p.cursor >= 0 && p.cursor < len(p.items) {
		at = p.items[p.cursor].value
	}
	lv, viewChosen := m.chosenView()
	_, viewOwn := m.viewItems()
	c, read := m.chosenCardFields()
	projectChosen := read && c.items != nil
	shown := m.cardFieldsShown(p)

	var on, off []pickerItem
	add := func(to *[]pickerItem, item string, checked bool) {
		if name, hint, ok := m.cardItemLabel(p, item); ok {
			*to = append(*to, pickerItem{label: checkbox(checked) + name, value: item, name: name, hint: hint, checked: checked})
		}
	}
	for _, it := range shown {
		add(&on, it, true)
	}
	local := m.localCards()
	for _, w := range cardItemWords {
		if local && w != cardItemDue { // (a local project's tasks have no assignee or tags)
			continue
		}
		if !shows(shown, w) {
			add(&off, w, false)
		}
	}
	for _, ch := range p.cards.choices {
		if it := cardItemField + ch.ID; !shows(shown, it) {
			add(&off, it, false)
		}
	}

	now := tCardFieldsDefault.In(l)
	if viewOwn || projectChosen {
		now = tCardFieldsChosen.F(l, len(on))
	}
	scope := oneline.String(m.currentScope().name)
	switch {
	case viewOwn:
		p.title = tCardFieldsTitleView.F(l, termsafe.String(lv.saved.Name), now)
	case viewChosen:
		p.title = tCardFieldsTitle.F(l, scope, now) + " " + tCardFieldsViewFollows.F(l, termsafe.String(lv.saved.Name))
	default:
		p.title = tCardFieldsTitle.F(l, scope, now)
	}

	var items []pickerItem
	switch {
	case viewOwn:
		items = append(items, pickerItem{label: tCardFieldsFollowProject.In(l), value: cardFieldsFollowProject, keep: true})
	case viewChosen:
		items = append(items, pickerItem{label: tCardFieldsOwnView.In(l), value: cardFieldsOwnView, keep: true})
	case projectChosen:
		items = append(items, pickerItem{label: tCardFieldsReset.In(l), value: cardFieldsReset, keep: true})
	}
	if m.mode == viewBoard && !m.boardColumnAuto() {
		items = append(items, pickerItem{label: tCardFieldsAutoWidth.F(l, m.board.colW), value: cardFieldsAutoWidth})
	}
	items = append(items, on...)
	items = append(items, off...)
	switch {
	case local: // (no fields to say anything of)
	case p.cards.state == app.CardFieldsPlan:
		items = append(items, pickerItem{label: tFieldsPlan.In(l), disabled: true})
	case p.cards.state == app.CardFieldsNotFetched && app.OnGitHub(p.cards.project):
		items = append(items, pickerItem{label: tCardFieldsGitHubNotFetched.In(l), disabled: true})
	case p.cards.state == app.CardFieldsNotFetched:
		items = append(items, pickerItem{label: tFieldsNotFetched.In(l), disabled: true})
	case p.cards.state == app.CardFieldsNone || len(p.cards.choices) == 0:
		items = append(items, pickerItem{label: tCardFieldsNone.In(l), disabled: true})
	}
	cursor := slices.IndexFunc(items, func(it pickerItem) bool { return it.value == at && at != "" })
	if cursor < 0 {
		cursor = clamp(p.cursor, 0, max(0, len(items)-1))
	}
	p.items = items
	p.eachActs((*Model).pickCardField)
	p.cursor = p.next(cursor, 1) // (under the words typed, which stay: pickersearch.go)
}

// cardFieldTypeName is a field's type as the chooser shows it.
func cardFieldTypeName(l i18n.Lang, project, t string) string {
	if !app.OnGitHub(project) {
		return format.FieldTypeName(l, t)
	}
	switch t {
	case ghmodel.FieldSingleSelect:
		return format.FieldTypeName(l, readmodel.CFEnum)
	case ghmodel.FieldNumber:
		return format.FieldTypeName(l, readmodel.CFNumber)
	case ghmodel.FieldDate:
		return format.FieldTypeName(l, readmodel.CFDate)
	case ghmodel.FieldText:
		return format.FieldTypeName(l, readmodel.CFText)
	case ghmodel.FieldIteration:
		return tCardFieldsIteration.In(l)
	}
	return oneline.String(t)
}

// countCardFields is how many of items are fields.
func countCardFields(items []string) int {
	n := 0
	for _, it := range items {
		if strings.HasPrefix(it, cardItemField) {
			n++
		}
	}
	return n
}

// pickCardField acts on the item chosen in the chooser, which stays open: an item is
// shown (last) or not, the view gets its own choice or follows the project's, the
// project's choice is forgotten, or the column width goes back to automatic.
func (m *Model) pickCardField(p *picker, item pickerItem) tea.Cmd {
	if p.cards.project != m.currentProject() {
		m.picker = nil
		return nil
	}
	var cmd tea.Cmd
	switch item.value {
	case cardFieldsReset:
		cmd = m.setCardFields(p.cards.project, cardChoice{})
	case cardFieldsAutoWidth:
		m.board.colW = 0
		cmd = m.saveLayout()
	case cardFieldsFollowProject:
		delete(m.list.viewCols, p.cards.project)
	case cardFieldsOwnView:
		if lv, ok := m.chosenView(); ok {
			m.setViewCols(viewColumns{project: p.cards.project, view: lv.saved.Name, items: slices.Clone(m.shownItems()), set: true})
		}
	default:
		shown := m.cardFieldsShown(p)
		var items []string
		if shows(shown, item.value) {
			items = slices.DeleteFunc(slices.Clone(shown), func(it string) bool { return it == item.value })
		} else {
			if strings.HasPrefix(item.value, cardItemField) && countCardFields(shown) >= maxCardFields { // more would not be read back (parseCardFields)
				m.status = tCardFieldsTooMany.F(m.lang, maxCardFields)
				return nil
			}
			items = append(slices.Clone(shown), item.value)
		}
		cmd = m.writeShownItems(p, items)
	}
	m.refreshCardFields(p)
	return cmd
}

// writeShownItems makes items what is shown (design-views.md 3.3): the chosen view's
// when it uses its own (not stored until it is overwritten), else the project's choice.
func (m *Model) writeShownItems(p *picker, items []string) tea.Cmd {
	if items == nil {
		items = []string{}
	}
	if _, ok := m.viewItems(); ok {
		vc := m.list.viewCols[m.currentProject()]
		vc.items = items
		m.setViewCols(vc)
		return nil
	}
	return m.setCardFields(p.cards.project, cardChoice{items: items})
}

// cardFieldsMoveKey moves the shown item under the cursor d places (J・K・shift+↑↓,
// design-picker.md 2 章): only a shown item, not while the list is searched, not past the
// ends.
func (m *Model) cardFieldsMoveKey(p *picker, d int) tea.Cmd {
	if p.cards.project != m.currentProject() {
		m.picker = nil
		return nil
	}
	if p.search.query != "" {
		m.status = tCardFieldsOrderSearch.In(m.lang)
		return nil
	}
	shown := m.cardFieldsShown(p)
	from := -1
	if p.selectable(p.cursor) && p.items[p.cursor].checked {
		from = slices.Index(shown, p.items[p.cursor].value)
	}
	if from < 0 {
		m.status = tCardFieldsOrderShownOnly.In(m.lang)
		return nil
	}
	// past the next shown row (an item the chooser does not list, a field not fetched, is
	// passed over with it)
	to := -1
	for i := p.cursor + d; i >= 0 && i < len(p.items); i += d {
		if p.items[i].checked {
			to = slices.Index(shown, p.items[i].value)
			break
		}
	}
	if to < 0 {
		return nil
	}
	return m.cardFieldsMove(p, from, to)
}

// cardFieldsMove puts the shown item at from at to, and writes what is shown.
func (m *Model) cardFieldsMove(p *picker, from, to int) tea.Cmd {
	items := slices.Clone(m.cardFieldsShown(p))
	if from < 0 || from >= len(items) || to < 0 || to >= len(items) || from == to {
		return nil
	}
	it := items[from]
	items = slices.Insert(slices.Delete(items, from, from+1), to, it)
	cmd := m.writeShownItems(p, items)
	m.refreshCardFields(p)
	return cmd
}

// updateCardFields handles the messages of this file.
func (m *Model) updateCardFields(msg tea.Msg) (tea.Cmd, bool) {
	switch msg := msg.(type) {
	case cardFieldsMsg:
		if msg.err != nil {
			m.status = tFieldLoadError.F(m.lang, errText(m.lang, msg.err))
		} else {
			m.showCardFields(msg)
		}
		return nil, true
	case cardFieldsSavedMsg:
		return m.onCardFieldsSaved(msg), true
	}
	return nil, false
}

// pickerArea is where renderPicker drew the chooser's lines on the screen: rows[k] is the
// item on the screen's row top+k (-1: not an item), between the columns left and right.
type pickerArea struct {
	top, left, right int
	rows             []int
}

// at is the item at the screen's cell (x, y), or -1.
func (a pickerArea) at(x, y int) int {
	k := y - a.top
	if x < a.left || x > a.right || k < 0 || k >= len(a.rows) {
		return -1
	}
	return a.rows[k]
}

// cardFieldsDrag is a shown item dragged with the mouse (design-picker.md 3.2): the order
// when it was pressed, and the order it is dragged to.
type cardFieldsDrag struct {
	item         string
	start, order []string
}

// updateCardFieldsMouse handles the mouse while the chooser of what is shown is open
// (design-picker.md 3): pressing a shown item starts dragging it, moving puts it at the
// shown row under the mouse, letting go writes the order once when it changed. Anything
// else (another button, the wheel, outside the items) does nothing.
func (m *Model) updateCardFieldsMouse(msg tea.Msg) (tea.Cmd, bool) {
	mm, ok := msg.(tea.MouseMsg)
	if !ok || m.picker == nil || m.picker.cards == nil {
		return nil, false
	}
	p := m.picker
	if p.cards.project != m.currentProject() { // moved to another project: the drag is dropped
		m.picker = nil
		return nil, true
	}
	mouse := mm.Mouse()
	switch msg.(type) {
	case tea.MouseClickMsg:
		if mouse.Button != tea.MouseLeft || p.drag != nil || !m.topIs(layerPicker) && !m.topIs(layerFrame) {
			return nil, true
		}
		i := p.area.at(mouse.X, mouse.Y)
		if !p.selectable(i) {
			return nil, true
		}
		p.cursor = i
		if !p.items[i].checked {
			return nil, true
		}
		if p.search.query != "" {
			m.status = tCardFieldsOrderSearch.In(m.lang)
			return nil, true
		}
		shown := m.cardFieldsShown(p)
		if !shows(shown, p.items[i].value) {
			return nil, true
		}
		p.drag = &cardFieldsDrag{item: p.items[i].value, start: slices.Clone(shown), order: slices.Clone(shown)}
		p.note = tCardFieldsDragging.In(m.lang)
	case tea.MouseMotionMsg:
		if p.drag != nil {
			m.cardFieldsDragTo(p, mouse.Y)
		}
	case tea.MouseReleaseMsg:
		d := p.drag
		if d == nil {
			return nil, true
		}
		m.cardFieldsDragTo(p, mouse.Y)
		m.endCardFieldsDrag(p)
		var cmd tea.Cmd
		if !slices.Equal(d.order, d.start) {
			cmd = m.writeShownItems(p, d.order)
		}
		m.refreshCardFields(p)
		return cmd, true
	}
	return nil, true
}

// cardFieldsDragTo puts the dragged item at the shown row on the screen's row y: the
// first or the last one drawn when y is above or below them.
func (m *Model) cardFieldsDragTo(p *picker, y int) {
	first, last := -1, -1 // the screen rows (below p.area.top) of the shown items drawn
	for k, i := range p.area.rows {
		if i >= 0 && i < len(p.items) && p.items[i].checked {
			if first < 0 {
				first = k
			}
			last = k
		}
	}
	if first < 0 {
		return
	}
	i := p.area.rows[clamp(y-p.area.top, first, last)]
	if i < 0 || !p.items[i].checked {
		return
	}
	d := p.drag
	from, to := slices.Index(d.order, d.item), slices.Index(d.order, p.items[i].value)
	if from < 0 || to < 0 || from == to {
		return
	}
	d.order = slices.Insert(slices.Delete(slices.Clone(d.order), from, from+1), to, d.item)
	m.refreshCardFields(p)
}

// endCardFieldsDrag ends the drag (the caller writes or not) and puts back the note.
func (m *Model) endCardFieldsDrag(p *picker) {
	p.drag = nil
	p.note = tCardFieldsOrderKeys.In(m.lang)
}
