package tui

import (
	"errors"
	"os"
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/amasok/asagao/internal/app"
	"github.com/amasok/asagao/internal/domain/project"
	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/readmodel"
)

// The project overview on the whole screen (drawn by overviewpane.go, whose followOverview
// reads it and asks Asana), and the editor for the project's fields (queued like any other
// change, offline too).

type overviewLoadedMsg struct {
	project  string
	overview *readmodel.ProjectOverview
	err      error
}

func (m *Model) openOverview() tea.Cmd {
	project := m.currentProject()
	if project == "" {
		return nil
	}
	m.openOverlay(overlayOverview)
	m.overviewView.offset, m.overviewView.back = 0, false
	if m.overviewView.data != nil && m.overviewView.data.GID != project {
		m.overviewView.data = nil
	}
	return nil
}

// loadOverview reads the cached overview of project.
func (m *Model) loadOverview(project string) tea.Cmd {
	st := m.deps.App
	return func() tea.Msg {
		o, err := st.Query().ProjectOverview(m.ctx, project)
		return overviewLoadedMsg{project: project, overview: o, err: err}
	}
}

func (m *Model) handleOverviewKey(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	switch key := msg.String(); key {
	case "esc", "q":
		m.closeOverlay(overlayOverview)
		if m.overviewView.back && key != "q" {
			m.openOverlay(overlayGoals)
		}
	case "j", "down":
		m.overviewView.offset++
	case "k", "up":
		m.overviewView.offset = max(0, m.overviewView.offset-1)
	case "g", "home":
		m.overviewView.offset = 0
	case "ctrl+f", "ctrl+b", "ctrl+d", "ctrl+u", "pgdown", "pgup":
		d, _ := pageDelta(key, 10, m.overlayHeight())
		m.overviewView.offset = max(0, m.overviewView.offset+d)
	case "?":
		m.openHelp()
	case "e":
		return m, m.openWriteProject()
	case "d":
		if m.gate("overview") == "" {
			return m, m.confirmDeleteBrief()
		}
	}
	return m, nil
}

// --- editing the project in the editor ---

// projectDoc is a project's fields as the editor shows them.
type projectDoc struct {
	Owner, StartOn, DueOn, Color, Body string
}

// asRead is d as parseProjectDoc reads it from its own Text (taskDoc.asRead).
func (d projectDoc) asRead() projectDoc {
	return projectDoc{Owner: frontLine(d.Owner), StartOn: frontLine(d.StartOn), DueOn: frontLine(d.DueOn),
		Color: frontLine(d.Color), Body: frontBody(d.Body)}
}

// Text is the editor's file of d, its explanation in l.
func (d projectDoc) Text(l i18n.Lang) string {
	d = d.asRead()
	return EditorText(l, frontHead(tProjectHelp.In(l)), "owner: "+d.Owner+"\nstart_on: "+d.StartOn+"\ndue_on: "+d.DueOn+
		"\ncolor: "+d.Color+"\n---\n\n"+d.Body)
}

func parseProjectDoc(s string) (projectDoc, error) {
	var d projectDoc
	lines := strings.Split(ReadEditorText(frontHead(""), strings.ReplaceAll(s, "\r\n", "\n")), "\n")
	if len(lines) == 0 || strings.TrimSpace(lines[0]) != "---" {
		return d, i18n.Errorf(tEditNoStart)
	}
	end := -1
	for i := 1; i < len(lines); i++ {
		if strings.TrimSpace(lines[i]) == "---" {
			end = i
			break
		}
	}
	if end < 0 {
		return d, i18n.Errorf(tEditNoEnd)
	}
	for _, l := range lines[1:end] {
		if strings.HasPrefix(strings.TrimSpace(l), "#") || strings.TrimSpace(l) == "" {
			continue
		}
		key, value, ok := strings.Cut(l, ":")
		if !ok {
			return d, i18n.Errorf(tEditBadLine, l)
		}
		value = strings.TrimSpace(value)
		switch strings.TrimSpace(key) {
		case "owner":
			d.Owner = value
		case "start_on":
			d.StartOn = value
		case "due_on":
			d.DueOn = value
		case "color":
			d.Color = value
		default:
			return d, i18n.Errorf(tEditBadKey, strings.TrimSpace(key))
		}
	}
	d.Body = strings.TrimSpace(strings.Join(lines[end+1:], "\n"))
	return d, nil
}

// input is what changed from original, as the use case's input (nil: unchanged).
func (d projectDoc) input(original projectDoc) app.UpdateProjectInput {
	var in app.UpdateProjectInput
	changed := func(now, before string) *string {
		if now == before {
			return nil
		}
		return &now
	}
	original = original.asRead()
	in.Owner = changed(d.Owner, original.Owner)
	in.StartOn = changed(d.StartOn, original.StartOn)
	in.DueOn = changed(d.DueOn, original.DueOn)
	in.Color = changed(d.Color, original.Color)
	in.Notes = changed(d.Body, original.Body)
	return in
}

type (
	projectEditReadyMsg struct {
		project, path string
		original      projectDoc
		err           error
	}
	projectEditDoneMsg struct {
		project, path string
		original      projectDoc
		err           error
	}
	projectEditedMsg struct {
		project, status string
		err             error
	}
)

func (m *Model) editProject() tea.Cmd {
	project := m.currentProject()
	if project == "" || m.deps.RunEditor == nil {
		return nil
	}
	st, l := m.deps.App, m.lang
	return func() tea.Msg {
		o, err := st.Query().ProjectOverview(m.ctx, project)
		if err != nil {
			return projectEditReadyMsg{err: err}
		}
		doc := projectDoc{StartOn: o.StartOn, DueOn: o.DueOn, Color: o.Color, Body: editableBody(o.HTMLNotes, o.Notes, nil)}
		if o.Owner != nil {
			doc.Owner = o.Owner.Name
			if me, _ := st.Query().MeGID(m.ctx); me == o.Owner.GID {
				doc.Owner = "me"
			}
		}
		path, err := writeTemp("asagao-project-*.md", doc.Text(l))
		return projectEditReadyMsg{project: project, path: path, original: doc, err: err}
	}
}

func (m *Model) applyProjectEdit(msg projectEditDoneMsg) tea.Cmd {
	if msg.err != nil {
		m.sayLeft(tEditEditorLeft.F(m.lang, msg.path, errText(m.lang, msg.err)))
		return nil
	}
	data, err := os.ReadFile(msg.path)
	if err != nil {
		m.sayLeft(errText(m.lang, err))
		return nil
	}
	doc, err := parseProjectDoc(string(data))
	if err != nil {
		m.sayLeft(tDocUnreadable.F(m.lang, errText(m.lang, err), msg.path))
		return nil
	}
	in := doc.input(msg.original)
	if in == (app.UpdateProjectInput{}) {
		os.Remove(msg.path)
		m.status = tEditNoChange.In(m.lang)
		return nil
	}
	projects := m.deps.App.Projects(m.deps.Now)
	path, gid, l := msg.path, msg.project, m.lang
	return func() tea.Msg {
		u, err := projects.ResolveUpdate(m.ctx, in)
		if err == nil {
			_, err = projects.UpdateHere(m.ctx, gid, u)
		}
		if err != nil {
			err = fieldMessage(l, err)
			return projectEditedMsg{project: gid, err: &leftError{errors.New(tProjectEditKept.F(l, errText(l, err), path))}}
		}
		os.Remove(path)
		return projectEditedMsg{project: gid, status: tProjectChanged.In(l)}
	}
}

// fieldMessage puts the field's label (in l) before the error inside an *app.FieldError.
func fieldMessage(l i18n.Lang, err error) error {
	var fe *app.FieldError
	if errors.As(err, &fe) {
		if label := project.FieldLabel(l, fe.Field); label != "" {
			return i18n.Errorf(tErrorOf, label, fe.Err)
		}
	}
	return err
}

func (msg overviewLoadedMsg) handle(m *Model) tea.Cmd {
	if msg.project != m.currentProject() {
		return nil
	}
	if msg.err != nil {
		m.status = errText(m.lang, msg.err)
		return nil
	}
	m.overviewView.data = msg.overview
	return nil
}

func (msg projectEditReadyMsg) handle(m *Model) tea.Cmd {
	if msg.err != nil {
		m.status = errText(m.lang, msg.err)
		return nil
	}
	return m.runEditor(msg.path, func(err error) tea.Msg {
		return projectEditDoneMsg{project: msg.project, path: msg.path, original: msg.original, err: err}
	})
}

func (msg projectEditDoneMsg) handle(m *Model) tea.Cmd { return m.applyProjectEdit(msg) }

func (msg projectEditedMsg) handle(m *Model) tea.Cmd {
	if msg.err != nil {
		m.sayErr(tWriteError.F(m.lang, errText(m.lang, msg.err)), msg.err)
		return nil
	}
	m.status = msg.status
	return tea.Batch(m.afterWrite(), m.loadOverview(msg.project))
}

func (msg teamChoiceMsg) handle(m *Model) tea.Cmd {
	if msg.err != nil {
		m.sayLeft(tTeamChoice.F(m.lang, one(msg.name)) + ": " + errText(m.lang, msg.err)) // (the name typed is only there)
		return nil
	}
	if !m.teamsMayOpen() {
		m.teams = append(m.teams, msg)
		return nil
	}
	items := make([]pickerItem, 0, len(msg.teams))
	for _, t := range msg.teams {
		items = append(items, pickerItem{label: t.Name, act: func(m *Model) tea.Cmd { return m.createProjectInTeam(msg.name, t.GID) }})
	}
	m.picker = &picker{title: tTeamChoice.F(m.lang, msg.name), items: items, team: &msg}
	return nil
}

// --- the team of a new project ---

// teamChoiceMsg asks which team a new project goes in (there are several).
type teamChoiceMsg struct {
	name  string
	teams []readmodel.TeamView
	err   error
}

// teamsMayOpen reports whether the choice of the team can open now: it comes wherever the
// user is by then (forhere.go whenLeft), and takes the place of no other chooser, neither
// one open nor one asked for here. Nor does it open under what is over the choosers, which
// may open one itself.
func (m *Model) teamsMayOpen() bool {
	return m.picker == nil && !m.coversChoosers() && !m.askedHere()
}

// teamsAfter opens the next choice of a team that waited, once nothing is over the screen.
// before is the chooser open before msg: a choice of a team whose place something read or
// written took (not the user, by a key) waits again, for the name typed is only there.
func (m *Model) teamsAfter(msg tea.Msg, before *picker) {
	if _, own := msg.(ownMsg); own && before != nil && before.team != nil && m.picker != before {
		m.teams = append([]teamChoiceMsg{*before.team}, m.teams...)
	}
	if len(m.teams) == 0 || m.act != nil || !m.teamsMayOpen() {
		return
	}
	next := m.teams[0]
	m.teams = m.teams[1:]
	next.handle(m)
	if m.picker != nil {
		m.picker.late, m.confirmAt = true, m.deps.Now() // (tooSoon)
	}
}
