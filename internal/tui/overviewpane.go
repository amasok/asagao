package tui

import (
	"context"
	"strconv"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/amasok/asagao/internal/app"
	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/readmodel"
	"github.com/amasok/asagao/internal/termsafe"
	"github.com/amasok/asagao/internal/ui/format"
)

// The overview of verbs (Issue #326, openspec tui-verbs design-3.md 5 章, board 8-1): with
// the cursor on a project of the sidebar, its overview takes the place of the list and the
// detail; space p o shows the same on the whole screen. It is drawn from the cache at once;
// Asana is asked once the cursor has rested, about the project it rests on only.

const (
	// overviewDelay is how long the cursor must rest on a project before Asana is asked.
	overviewDelay = 150 * time.Millisecond
	// overviewTimeout bounds what is asked then.
	overviewTimeout = 30 * time.Second
)

// overviewPane is what the overview shows of a project.
type overviewPane struct {
	project string // "": no overview shown
	seq     int    // of the project shown: a wait or an answer of another is not taken
	read    int    // the reads of the cache begun, and the newest shown (one may come late)
	shown   int
	data    *overviewData
	why     string // why Asana was not asked, or did not answer
	waiting bool   // not connected when the cursor rested: asked once it is
}

// overviewData is the overview as the cache has it.
type overviewData struct {
	o       readmodel.ProjectOverview
	members int
	// what its tasks say; counted: they are cached
	counted     bool
	done, total int
	groups      []overviewGroup
}

// overviewGroup is a section (a GitHub Project: an option of its Status) and its tasks.
type overviewGroup struct {
	name       string
	open, done int
}

type (
	overviewRestedMsg struct{ seq int }
	overviewReadMsg   struct {
		seq, read int
		data      *overviewData
		err       error
	}
	overviewAskedMsg struct {
		seq int
		err error
	}
)

// overviewPaneShown reports whether the overview is shown beside the sidebar.
func (m *Model) overviewPaneShown() bool {
	return m.verbs() && m.focus == paneSidebar && !m.narrow() && !m.zoom && !m.hideSidebar && !m.listZoomed() &&
		len(m.scopes) > 0 && m.currentProject() != "" && m.search.query == "" && !m.search.active && m.list.saved == nil
}

// overviewFor is the project whose overview is shown ("": none is).
func (m *Model) overviewFor() string {
	if m.verbs() && m.showing(overlayOverview) || m.overviewPaneShown() {
		return m.currentProject()
	}
	return ""
}

// followOverview reads the overview of the project now shown when it is another than before
// msg, and again after what changes it.
func (m *Model) followOverview(msg tea.Msg) tea.Cmd {
	if !m.verbs() {
		return nil
	}
	p := m.overviewFor()
	if m.ov.waiting && p != "" && p == m.ov.project && m.asana() != nil { // (connected since)
		m.ov.waiting = false
		return m.askOverview()
	}
	if was := m.ov.project; p != was {
		m.ov = overviewPane{project: p, seq: m.ov.seq + 1, read: m.ov.read, shown: m.ov.read}
		if p == "" {
			if m.currentProject() == was { // to its list before the cursor rested: its tasks are still wanted
				return m.openProjectLater()
			}
			return nil
		}
		m.overviewView.offset = 0
		seq := m.ov.seq
		return tea.Batch(m.readOverview(), m.background(tea.Tick(overviewDelay, func(time.Time) tea.Msg { return overviewRestedMsg{seq} })))
	}
	if p == "" {
		return nil
	}
	switch msg.(type) {
	case tasksLoadedMsg, scopesLoadedMsg, overviewLoadedMsg:
		return m.readOverview()
	}
	return nil
}

// readOverview reads the overview shown from the cache.
func (m *Model) readOverview() tea.Cmd {
	m.ov.read++
	seq, read, sc, l := m.ov.seq, m.ov.read, m.currentScope(), m.lang
	st, ctx := m.deps.App, m.ctx
	return func() tea.Msg {
		d, err := loadOverviewData(ctx, l, st, sc)
		return overviewReadMsg{seq: seq, read: read, data: d, err: err}
	}
}

func loadOverviewData(ctx context.Context, l i18n.Lang, st *app.UseCases, sc scope) (*overviewData, error) {
	q, d := st.Query(), &overviewData{}
	switch {
	case sc.gh != nil:
		d.o = readmodel.ProjectOverview{GID: sc.project, Name: sc.name}
	case sc.local:
		_, o, err := q.DeskProjectDetail(ctx, sc.project)
		if err != nil {
			return nil, err
		}
		d.o = o
	default:
		o, err := q.ProjectOverview(ctx, sc.project)
		if err != nil {
			return nil, err
		}
		d.o = *o
		users, err := q.ProjectMembers(ctx, sc.project)
		if err != nil {
			return nil, err
		}
		d.members = len(users)
	}
	if !sc.fetched {
		return d, nil
	}
	d.counted = true
	f := readmodel.TaskFilter{ProjectGID: sc.project}
	var g grouping
	where := app.Where(app.WhereWritable)
	if sc.gh != nil { // by its Status, however its list is grouped
		g, _ = q.GitHubGrouping(ctx, sc.project, "")
		where = app.WhereGitHub
	}
	tasks, err := q.ListTasksWhere(ctx, app.TaskList{Filter: f, Where: where, IncludeLinks: sc.local})
	if err != nil {
		return nil, err
	}
	groups, bucket := projectGroups(l, sc, g, tasks)
	in := make([]overviewGroup, len(groups))
	for _, t := range tasks {
		b := bucket(t)
		d.total++
		if t.Completed {
			d.done++
			in[b].done++
		} else {
			in[b].open++
		}
	}
	for i, gr := range groups {
		if in[i].name = gr.Name; in[i].open+in[i].done > 0 || gr.KeepList {
			d.groups = append(d.groups, in[i])
		}
	}
	return d, nil
}

// updateOverviewPane takes what the overview shown waits for.
func (m *Model) updateOverviewPane(msg tea.Msg) (tea.Cmd, bool) {
	switch msg := msg.(type) {
	case overviewReadMsg:
		if msg.seq != m.ov.seq || msg.read <= m.ov.shown {
			return nil, true
		}
		m.ov.shown = msg.read
		if msg.err != nil {
			m.ov.why = i18n.Message(m.lang, msg.err)
			return nil, true
		}
		m.ov.data = msg.data
		m.overviewView.data = &msg.data.o // (what the brief's delete asks about)
		return nil, true
	case overviewRestedMsg:
		if msg.seq != m.ov.seq || m.ov.project == "" {
			return nil, true
		}
		return m.askOverview(), true
	case overviewAskedMsg:
		if msg.seq != m.ov.seq || m.ov.project == "" {
			return nil, true
		}
		m.ov.why = ""
		if msg.err != nil {
			m.ov.why = tProjectCachedPart.F(m.lang, i18n.Message(m.lang, msg.err))
		}
		return m.readOverview(), true
	}
	return nil, false
}

// askOverview asks Asana for the project the cursor rests on: its latest status, counts and
// brief, and its tasks when they are not cached yet.
func (m *Model) askOverview() tea.Cmd {
	sc := m.currentScope()
	if sc.local || sc.gh != nil {
		return nil
	}
	var open tea.Cmd
	if !sc.fetched && m.opening != sc.project {
		open = m.openProject(sc.project, false)
	}
	asana := m.asana()
	if asana == nil {
		m.ov.waiting = true
		if m.offline() {
			m.ov.why = tOvOffline.In(m.lang)
		}
		return open
	}
	seq, project, base := m.ov.seq, sc.project, m.ctx
	return tea.Batch(open, m.background(func() tea.Msg {
		ctx, cancel := context.WithTimeout(base, overviewTimeout)
		defer cancel()
		_ = asana.FetchStatusUpdates(ctx, project)
		return overviewAskedMsg{seq: seq, err: asana.FetchProjectOverview(ctx, project)}
	}))
}

// --- drawing it ---

// renderOverviewPane is the overview beside the sidebar, w×h.
func (m *Model) renderOverviewPane(w, h int) string {
	inner, room := max(1, w-4), max(1, h-3)
	lines := m.overviewLines(inner, false)
	if note := m.overviewNote(); note != "" { // (its last line, whatever is above)
		lines = append(lines[:min(len(lines), max(0, room-2))], "")
		for len(lines) < room-1 {
			lines = append(lines, "")
		}
		lines = append(lines, m.st.dim.Render(note))
	}
	return m.pane(tVerbOverview.In(m.lang), lines, w, h, false)
}

// overviewNote says what e writes of the project shown ("": nothing).
func (m *Model) overviewNote() string {
	if sc := m.currentScope(); sc.local || sc.gh != nil {
		return ""
	}
	return tOvWrite.F(m.lang, m.actionKey("write_project"))
}

// renderOverviewScreen is the overview on the whole screen (verbs).
func (m *Model) renderOverviewScreen(w, h int) string {
	lines := m.overviewLines(max(1, w-4), true)
	m.overviewView.offset = clamp(m.overviewView.offset, 0, max(0, len(lines)-overlayRows(h)))
	return m.pane(tVerbOverview.In(m.lang), lines[m.overviewView.offset:], w, h, true)
}

// overviewLines are the lines of the overview, w wide. whole: the description of an Asana
// project too, at the end.
func (m *Model) overviewLines(w int, whole bool) []string {
	l, d, sc := m.lang, m.ov.data, m.currentScope()
	out := []string{m.st.headerScope.Render(one(sc.name))}
	if d == nil {
		if m.ov.why != "" {
			return append(out, m.st.today.Render(one(m.ov.why)))
		}
		return append(out, m.st.dim.Render(tLoading.In(l)))
	}
	head := func(t i18n.Text) string { return m.st.paneTitle.Render(t.In(l)) }
	text := func(s string) {
		for _, line := range strings.Split(wrapText(termsafe.String(strings.TrimSpace(s)), w, ""), "\n") {
			out = append(out, m.st.text().Render(line))
		}
	}
	notes := func(md string) {
		out = append(out, strings.Split(m.markdown(md, w), "\n")...)
	}
	if about := m.overviewAbout(d); about != "" {
		out = append(out, m.st.dim.Render(about))
	}
	if m.ov.why != "" {
		out = append(out, m.st.today.Render(one(m.ov.why)))
	}
	if d.o.Pending {
		out = append(out, m.st.today.Render(tOverviewPending.In(l)))
	}
	out = append(out, "")
	if !d.counted {
		out = append(out, m.st.dim.Render(tOvOpen.In(l)))
	} else {
		out = append(out, m.st.text().Render(tOvDone.F(l, d.done, d.total)), m.doneBar(d.done, d.total, w))
	}
	out = append(out, "")
	if sc.local {
		if n := strings.TrimSpace(d.o.Notes); n != "" {
			out = append(out, head(tLabelNotes))
			notes(n)
			out = append(out, "")
		}
	}
	if s := d.o.Status; s != nil {
		word, _ := m.statusWord(s.StatusType)
		badge := m.chip(word, statusChip(s.StatusType)) // (board 8-1)
		at := s.CreatedAt
		if t, err := time.Parse(time.RFC3339, at); err == nil {
			at = m.overviewDay(t.In(m.deps.Now().Location()).Format(time.DateOnly))
		}
		out = append(out, head(tLabelLatestStatus)+"  "+badge+"  "+m.st.dim.Render(one(at+" "+s.Author)))
		if strings.TrimSpace(s.Text) != "" {
			text(s.Text)
		} else {
			text(s.Title)
		}
		out = append(out, "")
	}
	switch b := d.o.Brief; {
	case b != nil:
		out = append(out, head(tOverviewBrief))
		if d.o.BriefPending {
			out = append(out, m.st.today.Render(tOverviewBriefPending.In(l)))
		}
		if b.Title != "" {
			out = append(out, m.st.headerScope.Render(one(b.Title)))
		}
		notes(textMarkdown(b.HTMLText, b.Text))
		out = append(out, "")
	case d.o.BriefPending: // deleted here, not sent yet
		out = append(out, head(tOverviewBrief), m.st.today.Render(tOverviewBriefDeleting.In(l)), "")
	}
	if d.counted && len(d.groups) > 0 {
		title := tOvSections
		if sc.gh != nil {
			title = tOvStatus
		}
		out = append(out, head(title))
		out = append(out, m.overviewGroups(d.groups, w)...)
	}
	if whole && !sc.local && sc.gh == nil {
		if n := textMarkdown(d.o.HTMLNotes, d.o.Notes); strings.TrimSpace(n) != "" {
			out = append(out, "", head(tLabelNotes))
			notes(n)
		}
	}
	return out
}

// overviewAbout is the line under the name: the owner, the dates and the members; of a
// GitHub Project, when it was read.
func (m *Model) overviewAbout(d *overviewData) string {
	l, sc := m.lang, m.currentScope()
	var about []string
	if sc.gh != nil {
		fresh, _ := m.githubFreshness()
		return "GitHub" + tSideSep.In(l) + fresh
	}
	if d.o.Owner != nil {
		about = append(about, tLabelOwner.In(l)+" "+one(d.o.Owner.Name))
	}
	if d.o.StartOn != "" || d.o.DueOn != "" {
		about = append(about, strings.TrimSpace(tSpan.F(l, m.overviewDay(d.o.StartOn), m.overviewDay(d.o.DueOn))))
	}
	if d.members > 0 {
		about = append(about, tOvMembers.N(l, d.members, d.members))
	}
	return strings.Join(about, tSideSep.In(l))
}

// overviewDay is day (YYYY-MM-DD) as 11/02, with its year when it is not this one.
func (m *Model) overviewDay(day string) string {
	t, err := time.Parse(time.DateOnly, day)
	if err != nil {
		return day
	}
	if t.Year() == m.deps.Now().Year() {
		return t.Format("01/02")
	}
	return t.Format("2006/01/02")
}

// overviewGroups are the groups and how many of their tasks are open, w wide; one with
// nothing open is faint, with how many are done.
func (m *Model) overviewGroups(groups []overviewGroup, w int) []string {
	var out []string
	for _, g := range groups {
		n, style := g.open, m.st.text()
		if g.open == 0 {
			n, style = g.done, m.st.dim
		}
		count := strconv.Itoa(n)
		name := ansi.Truncate(one(g.name), max(1, w-ansi.StringWidth(count)-1), "…")
		out = append(out, style.Render(padRight(name, w-ansi.StringWidth(count))+count))
	}
	return out
}

// doneBar is how much of total is done, w wide.
func (m *Model) doneBar(done, total, w int) string {
	n := 0
	if total > 0 {
		n = done * w / total
	}
	left := m.st.dim.Render(strings.Repeat("░", w-n))
	if !m.noColor { // (board 8-1: the same bar, darker)
		left = lipgloss.NewStyle().Foreground(m.st.line).Render(strings.Repeat("█", w-n))
	}
	return m.st.tag.Render(strings.Repeat("█", n)) + left
}

// statusChip is the background of project status t.
func statusChip(t string) chipKind {
	switch t {
	case "at_risk", "on_hold":
		return chipAsk
	case "off_track":
		return chipFix
	case "on_track", "complete":
		return chipUnsent
	}
	return chipMuted
}

// statusWord is the name of project status t and its color.
func (m *Model) statusWord(t string) (string, func(...string) string) {
	word := one(format.StatusLabel(m.lang, t))
	if t == "at_risk" { // (as the boards 8-1 and 8-3 say it)
		word = tSeeAtRisk.In(m.lang)
	}
	switch t {
	case "on_track", "complete":
		return word, m.st.tag.Render
	case "at_risk", "on_hold":
		return word, m.st.today.Render
	case "off_track":
		return word, m.st.overdue.Render
	}
	return word, m.st.dim.Render
}

// --- e: what is written of a project ---

// openWriteProject opens e's window on the project of the sidebar, or of the overview.
func (m *Model) openWriteProject() tea.Cmd {
	return m.showAct(&actWindow{kind: windowProject, loaded: true})
}

func (m *Model) projectRows() []windowRow {
	l := m.lang
	return []windowRow{
		m.gated("write_status", windowRow{key: "s", label: tOvRowStatus.In(l), act: (*Model).writeStatus}),
		m.gated("overview", windowRow{key: "b", label: tOvRowBrief.In(l), act: (*Model).editBrief}),
		m.gated("overview", windowRow{key: "i", label: tOvRowFields.In(l), act: (*Model).editProject}),
	}
}
