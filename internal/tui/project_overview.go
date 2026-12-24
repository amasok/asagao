package tui

import (
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/amasok/asagao/internal/app"
	"github.com/amasok/asagao/internal/domain/project"
	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/readmodel"
)

// The project overview (O): the project's description, owner, dates, color, progress,
// latest status and brief. It is read from the cache and refreshed from Asana when online;
// e edits the fields in the editor (queued like any other change, offline too).

type overviewLoadedMsg struct {
	project  string
	overview *readmodel.ProjectOverview
	err      error
	// fetchErr is why the refresh from Asana failed (the overview is the cached one).
	fetchErr error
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
	if m.verbs() { // (read and asked by followOverview, overviewpane.go)
		return nil
	}
	return m.loadOverview(project, true)
}

// loadOverview shows the cached overview, then (if fetch and online) refreshes it from
// Asana and shows it again.
func (m *Model) loadOverview(project string, fetch bool) tea.Cmd {
	st, syncer := m.deps.App, m.asana()
	load := func() overviewLoadedMsg {
		o, err := st.Query().ProjectOverview(m.ctx, project)
		return overviewLoadedMsg{project: project, overview: o, err: err}
	}
	cached := func() tea.Msg { return load() }
	if !fetch || syncer == nil {
		return cached
	}
	return tea.Batch(cached, m.background(func() tea.Msg {
		_ = syncer.FetchStatusUpdates(m.ctx, project)
		err := syncer.FetchProjectOverview(m.ctx, project)
		msg := load()
		msg.fetchErr = err
		return msg
	}))
}

func (m *Model) handleOverviewKey(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	if m.picker != nil { // the confirmation of B, over the overview
		return m.handlePickerKey(msg)
	}
	key := msg.String()
	if m.verbs() && slices.Contains([]string{"O", "b", "B", "U", "W"}, key) { // (keys of classic)
		return m, nil
	}
	switch key {
	case "esc", "q", "O":
		m.closeOverlay(overlayOverview)
		if m.overviewView.back && m.verbs() && key != "q" {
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
		if m.verbs() {
			m.openHelp()
		}
	case "e":
		if m.verbs() {
			return m, m.openWriteProject()
		}
		return m, m.editProject()
	case "d":
		if m.verbs() && m.gate("overview") == "" {
			return m, m.confirmDeleteBrief()
		}
	case "b":
		return m, m.editBrief()
	case "B":
		return m, m.confirmDeleteBrief()
	case "U":
		m.closeOverlay(overlayOverview)
		return m, m.openStatuses()
	case "W":
		m.closeOverlay(overlayOverview)
		return m, m.writeStatus()
	}
	return m, nil
}

func (m *Model) renderOverview(w, h int) string {
	if m.verbs() {
		return m.renderOverviewScreen(w, h)
	}
	o := m.overviewView.data
	l := m.lang
	help := tOverviewKeys.In(l)
	if o != nil && o.BriefState != readmodel.BriefUnavailable { // Asana gives the brief
		help = tOverviewKeysBrief.In(l)
	}
	lines := []string{m.st.dim.Render(help), ""}
	if o == nil {
		lines = append(lines, m.st.dim.Render(tLoading.In(l)))
		return m.pane(tOverviewTitle.F(l, m.currentScope().name), lines, w, h, true)
	}
	field := func(label i18n.Text, v string) {
		if v != "" {
			lines = append(lines, m.st.dim.Render(label.In(l)+": ")+v)
		}
	}
	if o.Favorite {
		field(tOverviewFavorite, "★")
	}
	field(tLabelTeam, o.TeamName)
	if o.Owner != nil {
		field(tLabelOwner, o.Owner.Name)
	} else {
		field(tLabelOwner, m.st.dim.Render(tOverviewNone.In(l)))
	}
	if o.StartOn != "" || o.DueOn != "" {
		field(tLabelPeriod, strings.TrimSpace(tSpan.F(l, o.StartOn, o.DueOn)))
	}
	field(tOverviewColor, o.Color)
	if o.Counts != nil {
		field(tLabelProgress, progressBar(l, o.Counts, max(10, min(30, w-30))))
	} else if o.FetchedAt == "" {
		field(tLabelProgress, m.st.dim.Render(tFetchOnline.In(l)))
	}
	if o.Status != nil {
		field(tLabelLatestStatus, m.statusBadge(o.Status.StatusType)+" "+o.Status.Title+"  "+
			m.st.dim.Render(o.Status.Author+"  "+commentTime(l, o.Status.CreatedAt, m.deps.Now())))
	}
	if o.Pending {
		lines = append(lines, m.st.today.Render(tOverviewPending.In(l)))
	}
	lines = append(lines, "", m.st.headerScope.Render(tLabelNotes.In(l)))
	if notes := m.markdown(textMarkdown(o.HTMLNotes, o.Notes), max(10, w-6)); notes != "" {
		lines = append(lines, strings.Split(notes, "\n")...)
	} else {
		lines = append(lines, m.st.dim.Render(tOverviewNoNotes.In(l)))
	}
	switch {
	case o.Brief != nil:
		title := tOverviewBrief.In(l)
		if o.Brief.Title != "" {
			title = tOverviewBriefNamed.F(l, o.Brief.Title)
		}
		lines = append(lines, "", m.st.headerScope.Render(title))
		if o.BriefPending {
			lines = append(lines, m.st.today.Render(tOverviewBriefPending.In(l)))
		}
		lines = append(lines, strings.Split(m.markdown(textMarkdown(o.Brief.HTMLText, o.Brief.Text), max(10, w-6)), "\n")...)
	case o.BriefPending: // deleted here, not sent yet
		lines = append(lines, "", m.st.headerScope.Render(tOverviewBrief.In(l)), m.st.today.Render(tOverviewBriefDeleting.In(l)))
	case o.BriefState == readmodel.BriefNone:
		lines = append(lines, "", m.st.headerScope.Render(tOverviewBrief.In(l)), m.st.dim.Render(tOverviewNoBrief.In(l)))
	}
	m.overviewView.offset = clamp(m.overviewView.offset, 0, max(0, len(lines)-overlayRows(h)))
	return m.pane(tOverviewTitle.F(l, o.Name), lines[m.overviewView.offset:], w, h, true)
}

// progressBar is "■■■□□□ 12 / 30 件完了（40%）" (and the milestones, if any), in l.
func progressBar(l i18n.Lang, c *readmodel.TaskCounts, width int) string {
	done := 0
	if c.Tasks > 0 {
		done = c.CompletedTasks * width / c.Tasks
	}
	s := strings.Repeat("■", done) + strings.Repeat("□", width-done) + tProgressTasks.F(l, c.CompletedTasks, c.Tasks)
	if c.Tasks > 0 {
		s += tProgressPercent.F(l, c.CompletedTasks*100/c.Tasks)
	}
	if c.Milestones > 0 {
		s += tProgressMilestones.F(l, c.CompletedMilestones, c.Milestones)
	}
	return s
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
	return "---\n" + tProjectHelp.In(l) + "\nowner: " + d.Owner + "\nstart_on: " + d.StartOn + "\ndue_on: " + d.DueOn +
		"\ncolor: " + d.Color + "\n---\n\n" + d.Body + "\n"
}

func parseProjectDoc(s string) (projectDoc, error) {
	var d projectDoc
	lines := strings.Split(strings.ReplaceAll(s, "\r\n", "\n"), "\n")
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
		m.sayLeft(tEditEditorLeft.F(m.lang, msg.path, i18n.Message(m.lang, msg.err)))
		return nil
	}
	data, err := os.ReadFile(msg.path)
	if err != nil {
		m.sayLeft(err.Error())
		return nil
	}
	doc, err := parseProjectDoc(string(data))
	if err != nil {
		m.sayLeft(tDocUnreadable.F(m.lang, i18n.Message(m.lang, err), msg.path))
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
			return projectEditedMsg{project: gid, err: &leftError{i18n.Errorf(tProjectEditKept, err, path)}}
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
			return fmt.Errorf("%s: %w", label, fe.Err)
		}
	}
	return err
}

func (m *Model) updateOverview(msg tea.Msg) (tea.Cmd, bool) {
	switch msg := msg.(type) {
	case overviewLoadedMsg:
		if msg.project != m.currentProject() {
			return nil, true
		}
		if msg.err != nil {
			m.status = msg.err.Error()
			return nil, true
		}
		m.overviewView.data = msg.overview
		if msg.fetchErr != nil && m.showing(overlayOverview) {
			m.status = tProjectCachedPart.F(m.lang, i18n.Message(m.lang, msg.fetchErr))
		}
		return nil, true
	case projectEditReadyMsg:
		if msg.err != nil {
			m.status = msg.err.Error()
			return nil, true
		}
		return m.runEditor(msg.path, func(err error) tea.Msg {
			return projectEditDoneMsg{project: msg.project, path: msg.path, original: msg.original, err: err}
		}), true
	case projectEditDoneMsg:
		return m.applyProjectEdit(msg), true
	case projectEditedMsg:
		if msg.err != nil {
			m.sayErr(tWriteError.F(m.lang, i18n.Message(m.lang, msg.err)), msg.err)
			return nil, true
		}
		m.status = msg.status
		return tea.Batch(m.afterWrite(), m.loadOverview(msg.project, false)), true
	case teamChoiceMsg:
		if msg.err != nil {
			m.status = msg.err.Error()
			return nil, true
		}
		items := make([]pickerItem, 0, len(msg.teams))
		for _, t := range msg.teams {
			items = append(items, pickerItem{label: t.Name, value: t.GID})
		}
		m.choosing.newProjectName = msg.name
		m.picker = &picker{kind: pickTeam, title: tTeamChoice.F(m.lang, msg.name), items: items}
		return nil, true
	}
	return nil, false
}

// --- the team of a new project ---

// teamChoiceMsg asks which team a new project goes in (there are several).
type teamChoiceMsg struct {
	name  string
	teams []readmodel.TeamView
	err   error
}
