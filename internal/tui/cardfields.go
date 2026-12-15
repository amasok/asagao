package tui

import (
	"context"
	"encoding/json"
	"slices"

	tea "charm.land/bubbletea/v2"

	"github.com/amasok/asagao/internal/app"
	"github.com/amasok/asagao/internal/domain/oneline"
	ghmodel "github.com/amasok/asagao/internal/github/model"
	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/readmodel"
	"github.com/amasok/asagao/internal/ui/format"
)

// The fields a project's board cards show (Issue #259, design-fields.md): the important
// ones until some are chosen with ", then those. The choice is kept per project in the
// store (ui:card_fields:<project>) as {"fields":[…]}; no key = not chosen.

// The limits of a stored choice (design-fields.md 7.3): a longer value is not read; ids past
// the 30th, longer than 100 bytes, empty, repeated or of another form are dropped.
const (
	maxCardFieldsRaw = 8 << 10
	maxCardFields    = 30
	maxCardFieldID   = 100
)

// cardFieldsState is the Model's part about the open project's cards' fields.
type cardFieldsState struct {
	// cardFields are the fields chosen for cardFieldsProject's cards, in the project's
	// order (nil: not chosen, the important ones; empty: none).
	cardFields        []string
	cardFieldsProject string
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

type cardFieldsLocal struct {
	fields []string
	gen    int
}

// cardFieldsWrite is a choice to store: fields (nil: forget it).
type cardFieldsWrite struct {
	project string
	fields  []string
}

type cardFieldsJSON struct {
	Fields []string `json:"fields"`
}

// parseCardFields reads a stored choice of project's cards' fields: nil (not chosen) for
// none, one too long or one that is not the JSON; otherwise the ids that are of the form of
// project's place (an Asana field's digits, a GitHub field's [A-Za-z0-9_-]), each once, the
// first maxCardFields of them (an empty, non-nil slice for none).
func parseCardFields(project, raw string) []string {
	if raw == "" || len(raw) > maxCardFieldsRaw {
		return nil
	}
	var v cardFieldsJSON
	if err := json.Unmarshal([]byte(raw), &v); err != nil || v.Fields == nil {
		return nil
	}
	github := app.OnGitHub(project)
	out := []string{}
	for _, id := range v.Fields {
		if len(out) == maxCardFields {
			break
		}
		if cardFieldIDValid(id, github) && !slices.Contains(out, id) {
			out = append(out, id)
		}
	}
	return out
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

// formatCardFields is the stored form of a choice.
func formatCardFields(fields []string) string {
	if fields == nil {
		fields = []string{}
	}
	b, _ := json.Marshal(cardFieldsJSON{Fields: fields})
	return string(b)
}

// loadCardFields reads the choice of project's cards' fields (nil: not chosen; ok false:
// not read).
func loadCardFields(ctx context.Context, st *app.UseCases, project string) ([]string, bool) {
	raw, err := st.ViewState().CardFields(ctx, project)
	if err != nil {
		return nil, false
	}
	return parseCardFields(project, raw), true
}

// chosenCardFields are the fields chosen for the open project's cards (ok false: none are
// chosen, or they are another project's).
func (m *Model) chosenCardFields() ([]string, bool) {
	if m.cardFields == nil || m.cardFieldsProject != m.currentProject() {
		return nil, false
	}
	return m.cardFields, true
}

// onCardFieldsLoaded takes the choice a read of the tasks brought (onTasksLoaded), unless
// it was changed here since the read started, or a write of it has not ended: then the
// choice made here stays.
func (m *Model) onCardFieldsLoaded(msg tasksLoadedMsg) {
	m.takeCardFields(msg.cardFieldsFor, msg.cardFields, msg.cardFieldsGen)
}

// takeCardFields makes fields, read from the store for project when m.cardFieldsGen was
// gen, the choice shown, unless the choice of project was changed here since (or its write
// has not ended): then the one made here. A read of no project ("": a saved search, My
// Tasks…) changes nothing, so a choice is never taken for "not chosen" because it was not
// read.
func (m *Model) takeCardFields(project string, fields []string, gen int) {
	if project == "" {
		return
	}
	if w := m.pendingCardFields(project); w != nil {
		fields = w.fields
	} else if l, ok := m.cardFieldsLocal[project]; ok && l.gen > gen {
		fields = l.fields
	}
	m.cardFields, m.cardFieldsProject = fields, project
}

// pendingCardFields is the latest choice of project's cards' fields not written yet (nil:
// none).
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

// setCardFields makes fields (nil: not chosen) the open project's choice and writes it, one
// write at a time.
func (m *Model) setCardFields(project string, fields []string) tea.Cmd {
	m.cardFields, m.cardFieldsProject = fields, project
	m.cardFieldsGen++
	m.touchCardFields(project, fields)
	w := &cardFieldsWrite{project: project, fields: fields}
	if m.cardFieldsSaving != nil {
		m.cardFieldsQueued = w
		return nil
	}
	m.cardFieldsSaving = w
	return m.writeCardFields(w)
}

// touchCardFields records fields as project's choice made here, at the present
// cardFieldsGen: a read started before is not taken for project (takeCardFields).
func (m *Model) touchCardFields(project string, fields []string) {
	if m.cardFieldsLocal == nil {
		m.cardFieldsLocal = map[string]cardFieldsLocal{}
	}
	m.cardFieldsLocal[project] = cardFieldsLocal{fields: fields, gen: m.cardFieldsGen}
}

type cardFieldsSavedMsg struct {
	w   *cardFieldsWrite
	err error
}

func (m *Model) writeCardFields(w *cardFieldsWrite) tea.Cmd {
	st := m.deps.App
	return func() tea.Msg {
		var err error
		if w.fields == nil {
			err = st.ViewState().ClearCardFields(m.ctx, w.project)
		} else {
			err = st.ViewState().SetCardFields(m.ctx, w.project, formatCardFields(w.fields))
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
		m.touchCardFields(msg.w.project, l.fields)
	}
	if msg.err != nil {
		m.status = tWriteError.F(m.lang, i18n.Message(m.lang, msg.err))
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
	stored []string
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
	return func() tea.Msg {
		choices, state, err := st.Query().CardFieldChoices(m.ctx, project)
		msg := cardFieldsMsg{project: project, choices: choices, state: state, err: err, gen: gen}
		if err == nil {
			raw, rerr := st.ViewState().CardFields(m.ctx, project)
			msg.stored, msg.err = parseCardFields(project, raw), rerr
		}
		return msg
	}
}

// The values of the chooser's first two items; a field's is its id.
const (
	cardFieldsReset     = "\x00reset"
	cardFieldsAutoWidth = "\x00auto"
)

func (m *Model) showCardFields(msg cardFieldsMsg) {
	if msg.project != m.currentProject() { // moved to another project meanwhile
		return
	}
	m.takeCardFields(msg.project, msg.stored, msg.gen)
	p := &picker{kind: pickCardFields, project: msg.project, note: tNarrowPickerKeys.In(m.lang),
		cardChoices: msg.choices, cardState: msg.state}
	m.picker = p
	m.refreshCardFields(p)
	p.cursor = nextChoosable(p.items, 0, 1)
}

// cardFieldsShown are the fields project's cards show now: those chosen, or (none chosen)
// the choices shown by default.
func (m *Model) cardFieldsShown(p *picker) []string {
	if chosen, ok := m.chosenCardFields(); ok && m.cardFieldsProject == p.project {
		return chosen
	}
	var out []string
	for _, c := range p.cardChoices {
		if c.Default {
			out = append(out, c.ID)
		}
	}
	return out
}

// refreshCardFields shows in p the choice as it is now, the cursor staying on its item (on
// the next one when its item went away).
func (m *Model) refreshCardFields(p *picker) {
	l := m.lang
	at := ""
	if p.cursor >= 0 && p.cursor < len(p.items) {
		at = p.items[p.cursor].value
	}
	_, chosen := m.chosenCardFields()
	shown := m.cardFieldsShown(p)
	p.title = tCardFieldsTitle.F(l, oneline.String(m.currentScope().name), tCardFieldsDefault.In(l))
	if chosen { // those the project has (one it no longer has is not shown)
		n := 0
		for _, c := range p.cardChoices {
			if slices.Contains(shown, c.ID) {
				n++
			}
		}
		p.title = tCardFieldsTitle.F(l, oneline.String(m.currentScope().name), tCardFieldsChosen.F(l, n))
	}
	var items []pickerItem
	if chosen {
		items = append(items, pickerItem{label: tCardFieldsReset.In(l), value: cardFieldsReset, keep: true})
	}
	if !m.boardColumnAuto() {
		items = append(items, pickerItem{label: tCardFieldsAutoWidth.F(l, m.board.colW), value: cardFieldsAutoWidth})
	}
	switch {
	case p.cardState == app.CardFieldsPlan:
		items = append(items, pickerItem{label: tFieldsPlan.In(l), disabled: true})
	case p.cardState == app.CardFieldsNotFetched && app.OnGitHub(p.project):
		items = append(items, pickerItem{label: tCardFieldsGitHubNotFetched.In(l), disabled: true})
	case p.cardState == app.CardFieldsNotFetched:
		items = append(items, pickerItem{label: tFieldsNotFetched.In(l), disabled: true})
	case p.cardState == app.CardFieldsNone || len(p.cardChoices) == 0:
		items = append(items, pickerItem{label: tCardFieldsNone.In(l), disabled: true})
	default:
		for _, c := range p.cardChoices {
			on := slices.Contains(shown, c.ID)
			hint := cardFieldTypeName(l, p.project, c.Type)
			if c.Default {
				hint = tCardFieldsTypeImportant.F(l, hint)
			}
			name := oneline.String(c.Name)
			items = append(items, pickerItem{label: checkbox(on) + name, value: c.ID, name: name, hint: hint, checked: on})
		}
	}
	cursor := slices.IndexFunc(items, func(it pickerItem) bool { return it.value == at && at != "" })
	if cursor < 0 {
		cursor = clamp(p.cursor, 0, max(0, len(items)-1))
	}
	p.items = items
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

// pickCardField acts on the item chosen in the chooser, which stays open: a field is
// shown or not (what the cards show now ± it becomes the choice, in the project's order),
// the choice is forgotten, or the column width goes back to automatic.
func (m *Model) pickCardField(p *picker, item pickerItem) tea.Cmd {
	if p.project != m.currentProject() {
		m.picker = nil
		return nil
	}
	var cmd tea.Cmd
	switch item.value {
	case cardFieldsReset:
		cmd = m.setCardFields(p.project, nil)
	case cardFieldsAutoWidth:
		m.board.colW = 0
		cmd = m.saveLayout()
	default:
		shown := m.cardFieldsShown(p)
		fields := []string{}
		for _, c := range p.cardChoices { // only the fields the project has now
			if on := slices.Contains(shown, c.ID); on != (c.ID == item.value) {
				fields = append(fields, c.ID)
			}
		}
		if len(fields) > maxCardFields { // more would not be read back (parseCardFields)
			m.status = tCardFieldsTooMany.F(m.lang, maxCardFields)
			return nil
		}
		cmd = m.setCardFields(p.project, fields)
	}
	m.refreshCardFields(p)
	return cmd
}

// updateCardFields handles the messages of this file.
func (m *Model) updateCardFields(msg tea.Msg) (tea.Cmd, bool) {
	switch msg := msg.(type) {
	case cardFieldsMsg:
		if msg.err != nil {
			m.status = tFieldLoadError.F(m.lang, i18n.Message(m.lang, msg.err))
		} else {
			m.showCardFields(msg)
		}
		return nil, true
	case cardFieldsSavedMsg:
		return m.onCardFieldsSaved(msg), true
	}
	return nil, false
}
