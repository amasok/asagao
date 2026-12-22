package tui

import (
	"context"
	"fmt"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/amasok/asagao/internal/app"
	localgid "github.com/amasok/asagao/internal/domain/gid"
	"github.com/amasok/asagao/internal/domain/plan"
	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/readmodel"
	"github.com/amasok/asagao/internal/termsafe"
	"github.com/amasok/asagao/internal/ui/format"
)

// The goals and the portfolios of verbs (Issue #326, openspec tui-verbs design-3.md 6 章,
// board 8-3): two tabs of tables. A subgoal is under its goal, and a portfolio's projects
// under the portfolio, once what they hold was read (goals.go reads the lists).

const (
	// goalFillMax and pfFillMax bound how many goals and portfolios are asked, one by one,
	// for what they hold after a list came; a goal is asked once, a portfolio each time.
	goalFillMax = 20
	pfFillMax   = 10
	goalFillFor = time.Minute
)

// goalExtra is what the tables show besides the lists.
type goalExtra struct {
	goals, portfolios int                                  // how many there are (-1: not known)
	parent            map[string]string                    // a goal's gid: the goal it is under
	unread            []string                             // the goals never asked for what supports them
	pfs               map[string]readmodel.PortfolioDetail // the portfolios' projects
	done              map[string]int                       // a project's gid: percent done, as Asana counts or else by its cached tasks
}

// goalFilledMsg: what the goals or the portfolios of load seq hold was asked for.
type goalFilledMsg struct{ seq int }

// cachedProjects are the projects whose tasks are cached.
func (m *Model) cachedProjects() map[string]bool {
	out := map[string]bool{}
	for _, sc := range m.scopes {
		if sc.kind == scopeProject && sc.fetched {
			out[sc.project] = true
		}
	}
	return out
}

// loadGoalExtra reads the cache for the tables; cached are the projects whose tasks are.
func (m *Model) loadGoalExtra(ctx context.Context, list *readmodel.GoalList, pfs []readmodel.PortfolioView, cached map[string]bool) *goalExtra {
	uc := m.goalUseCases()
	x := &goalExtra{goals: -1, portfolios: -1, parent: map[string]string{}, pfs: map[string]readmodel.PortfolioDetail{}, done: map[string]int{}}
	if list == nil {
		if l, err := uc.List(ctx, ""); err == nil {
			x.goals = len(l.Goals)
		}
	} else {
		x.goals = len(list.Goals)
		for _, g := range list.Goals {
			d, err := uc.Get(ctx, g.GID)
			if err != nil {
				continue
			}
			if d.FetchedAt == "" {
				x.unread = append(x.unread, g.GID)
			}
			for _, s := range d.Supporting {
				if s.Type == "goal" {
					x.parent[s.GID] = g.GID
				}
			}
		}
	}
	if pfs == nil {
		if ps, err := uc.Portfolios(ctx); err == nil {
			x.portfolios = len(ps)
		}
		return x
	}
	x.portfolios = len(pfs)
	for _, p := range pfs {
		d, err := uc.Portfolio(ctx, p.GID)
		if err != nil {
			continue
		}
		x.pfs[p.GID] = *d
		for _, it := range d.Items {
			if it.Type != "project" {
				continue
			}
			if o, err := m.deps.App.Query().ProjectOverview(ctx, it.GID); err == nil && o.Counts != nil && o.Counts.Tasks > 0 {
				x.done[it.GID] = o.Counts.CompletedTasks * 100 / o.Counts.Tasks
				continue
			}
			if !cached[it.GID] {
				continue
			}
			tasks, err := m.deps.App.Query().ListTasksWhere(ctx, app.TaskList{Filter: readmodel.TaskFilter{ProjectGID: it.GID}, Where: app.Where(app.WhereWritable)})
			if err != nil || len(tasks) == 0 {
				continue
			}
			done := 0
			for _, t := range tasks {
				if t.Completed {
					done++
				}
			}
			x.done[it.GID] = done * 100 / len(tasks)
		}
	}
	return x
}

// fillGoals asks Asana for what the goals or the portfolios just listed hold.
func (m *Model) fillGoals() tea.Cmd {
	g, asana, base := &m.goals, m.asana(), m.ctx
	if !m.verbs() || asana == nil || g.extra == nil {
		return nil
	}
	fetch, gids := asana.FetchGoal, g.extra.unread
	gids = gids[:min(len(gids), goalFillMax)]
	if g.portfolios {
		fetch, gids = asana.FetchPortfolio, nil
		for _, p := range g.pfs[:min(len(g.pfs), pfFillMax)] {
			gids = append(gids, p.GID)
		}
	}
	if len(gids) == 0 {
		return nil
	}
	seq := g.seq
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(base, goalFillFor)
		defer cancel()
		for _, id := range gids {
			_ = fetch(ctx, id) // (one refused: the rest)
			if ctx.Err() != nil {
				break
			}
		}
		return goalFilledMsg{seq}
	}
}

// goalEntry is a row of a table: a goal, or a portfolio or something in one.
type goalEntry struct {
	kind, gid, name, url string
	in                   string // the portfolio it is in
	depth                int
	goal                 *readmodel.GoalView
	item                 *readmodel.PortfolioItem
}

// goalEntries are the rows of the table shown.
func (m *Model) goalEntries() []goalEntry {
	g := &m.goals
	x := g.extra
	if x == nil {
		x = &goalExtra{}
	}
	var out []goalEntry
	if g.portfolios {
		for _, p := range g.pfs {
			out = append(out, goalEntry{kind: "portfolio", gid: p.GID, name: p.Name, url: p.PermalinkURL})
			items := x.pfs[p.GID].Items
			for i := range items {
				it := &items[i]
				out = append(out, goalEntry{kind: it.Type, gid: it.GID, name: it.Name, url: it.PermalinkURL, in: p.GID, depth: 1, item: it})
			}
		}
		return out
	}
	if g.list == nil {
		return nil
	}
	listed, under := map[string]bool{}, map[string][]*readmodel.GoalView{}
	for _, gl := range g.list.Goals {
		listed[gl.GID] = true
	}
	for i := range g.list.Goals {
		gl := &g.list.Goals[i]
		p := x.parent[gl.GID]
		if !listed[p] {
			p = ""
		}
		under[p] = append(under[p], gl)
	}
	seen := map[string]bool{}
	var add func(gl *readmodel.GoalView, depth int)
	add = func(gl *readmodel.GoalView, depth int) {
		if seen[gl.GID] {
			return
		}
		seen[gl.GID] = true
		out = append(out, goalEntry{kind: "goal", gid: gl.GID, name: gl.Name, depth: depth, goal: gl})
		for _, sub := range under[gl.GID] {
			add(sub, depth+1)
		}
	}
	for _, gl := range under[""] {
		add(gl, 0)
	}
	for i := range g.list.Goals { // (goals under each other: none is left out)
		add(&g.list.Goals[i], 0)
	}
	return out
}

// goalUnderCursor is the row of the table the cursor is on, and goalCursorTo goes back to it
// when the rows changed (without a gid for the start: the first that is no table's head). A
// project may be in more portfolios than one.
func (m *Model) goalUnderCursor() goalEntry {
	if !m.verbs() || m.goals.detailOpen() || m.goals.cursor == 0 {
		return goalEntry{}
	}
	if rows := m.goalEntries(); m.goals.cursor < len(rows) {
		return rows[m.goals.cursor]
	}
	return goalEntry{}
}

func (m *Model) goalCursorTo(at goalEntry) {
	if !m.verbs() || m.goals.detailOpen() || at.gid == "" && m.goals.cursor != 0 {
		return
	}
	for i, r := range m.goalEntries() {
		if r.gid == at.gid && r.in == at.in || at.gid == "" && (r.goal != nil || r.item != nil) {
			m.goals.cursor = i
			return
		}
	}
}

// goalURL is the page of goal gid. Asana gives a goal no address in what is cached, so it
// is made of the gid, as a task's is (asanaFallbackURL).
func goalURL(gid string) string {
	if asanaFallbackURL(gid, true) == "" {
		return ""
	}
	return "https://app.asana.com/0/goal/" + gid
}

// openGoalPage opens what the cursor is on, or the goal or the portfolio open, in the
// browser.
func (m *Model) openGoalPage() tea.Cmd {
	g := &m.goals
	var kind, gid, url string
	switch {
	case g.goal != nil:
		kind, gid = "goal", g.goal.GID
	case g.pf != nil:
		kind, gid, url = "portfolio", g.pf.GID, g.pf.PermalinkURL
	default:
		rows := m.goalEntries()
		if g.cursor >= len(rows) {
			return nil
		}
		kind, gid, url = rows[g.cursor].kind, rows[g.cursor].gid, rows[g.cursor].url
	}
	if url == "" && asanaFallbackURL(gid, true) != "" {
		switch kind {
		case "goal":
			url = goalURL(gid)
		case "portfolio":
			url = "https://app.asana.com/0/portfolio/" + gid
		case "project":
			url = asanaFallbackURL(gid, true)
		}
	}
	if url == "" || !copyURLOK(localgid.PlaceAsana, url) {
		m.status = tCopyBadURL.In(m.lang)
		return nil
	}
	return m.openURL(url)
}

// goalHints are the footer of the goals and the portfolios (board 8-3).
func (m *Model) goalHints() [][2]string {
	l, g := m.lang, &m.goals
	open, web := [2]string{"enter", tGoalOpen.In(l)}, [2]string{"o", tVerbBrowser.In(l)}
	help := [2]string{"?", tFootHelp.In(l)}
	if g.detailOpen() {
		return [][2]string{open, web, {"r", tGoalReload.In(l)}, {"esc", tFootBack.In(l)}, help}
	}
	out := [][2]string{}
	if m.planOK(plan.Goals) && m.planOK(plan.Portfolios) {
		out = append(out, [2]string{"tab", tGoalSwitch.In(l)})
	}
	return append(out, open, web, [2]string{"esc", tFootClose.In(l)}, help)
}

// renderGoalTable draws the goals or the portfolios, w×h.
func (m *Model) renderGoalTable(w, h int) string {
	g, l, inner := &m.goals, m.lang, max(1, w-4)
	on, x := 0, g.extra
	if g.portfolios {
		on = 1
	}
	if x == nil {
		x = &goalExtra{goals: -1, portfolios: -1}
	}
	tab := func(t i18n.Text, n int) string {
		if n < 0 {
			return t.In(l)
		}
		return fmt.Sprintf("%s %d", t.In(l), n)
	}
	off := map[int]bool{0: !m.planOK(plan.Goals), 1: !m.planOK(plan.Portfolios)}
	tabs := m.tabLine([]string{tab(tGoalsTitle, x.goals), tab(tGoalTabPortfolios, x.portfolios)}, on, off, false)
	if g.current && !g.portfolios {
		tabs += "   " + m.st.dim.Render(tGoalNow.In(l))
	}
	lines := []string{""}
	if g.note != "" {
		lines = append(lines, m.st.today.Render(one(termsafe.String(g.note))), "")
	}
	rows := m.goalEntries()
	fetched := g.pfsFetched
	if !g.portfolios && g.list != nil {
		fetched = g.list.FetchedAt
	}
	switch {
	case len(rows) > 0:
	case g.note != "":
	case !g.portfolios && g.list == nil:
		lines = append(lines, m.st.dim.Render(tLoading.In(l)))
	case fetched == "":
		lines = append(lines, m.st.dim.Render(tFetchOnline.In(l)))
	case g.portfolios:
		lines = append(lines, m.st.dim.Render(tPortfoliosNone.In(l)))
	default:
		lines = append(lines, m.st.dim.Render(tGoalsNone.In(l)))
	}
	widths := goalWidths(inner)
	cells := func(style func(...string) string, c ...string) string {
		s := ""
		for i, v := range c {
			s += padRight(ansi.Truncate(v, widths[i]-1, "…"), widths[i])
		}
		return style(s)
	}
	rule := m.st.dim.Render(strings.Repeat("─", inner))
	if len(rows) > 0 && !g.portfolios {
		lines = append(lines, cells(m.st.dim.Render, tGoalHeadGoal.In(l), tGoalHeadProgress.In(l), tLabelOwner.In(l), tLabelPeriod.In(l)), rule)
	}
	cursorLine := 0
	for i, r := range rows {
		var line string
		plain := func(s ...string) string { return m.st.text().Render(s...) }
		switch {
		case r.goal != nil:
			line = cells(plain, m.goalName(r), m.goalProgress(r.goal), userName(r.goal.Owner), periodName(r.goal))
		case r.item != nil:
			state := ""
			if s := r.item.Status; s != nil {
				word, tint := m.statusWord(s.StatusType)
				state = tint(word)
			}
			pct := "—"
			if n, ok := x.done[r.gid]; ok {
				pct = fmt.Sprintf("%d%%", n)
			}
			line = cells(plain, m.st.headerScope.UnsetBold().Render(one(r.name)), pct, state, m.fullDay(r.item.DueOn))
		default: // a portfolio: the head of its table
			if i > 0 {
				lines = append(lines, "")
			}
			line = cells(m.st.dim.Render, tGoalPortfolioNamed.F(l, one(r.name)), tGoalHeadProgress.In(l), tGoalHeadStatus.In(l), tGoalHeadDue.In(l))
		}
		if i == g.cursor {
			cursorLine = len(lines)
			line = m.highlight(ansi.Strip(line), inner, true, true)
		}
		lines = append(lines, line, rule) // (a line under each row, as the board draws them)
	}
	view := max(1, h-3)
	if cursorLine < g.offset+3 { // (with the table's head when it is near)
		g.offset = max(0, cursorLine-3)
	} else if cursorLine >= g.offset+view {
		g.offset = cursorLine - view + 1
	}
	g.offset = clamp(g.offset, 0, max(0, len(lines)-view))
	return m.pane(tabs, lines[g.offset:], w, h, true)
}

// goalWidths are the columns' widths of a table w wide: 40, 20, 20 and 20 %, the first
// taking what is left. How far a goal is stays whole where there is room for 50.
func goalWidths(w int) [4]int {
	n := w / 5
	at := n
	if w >= 50 {
		at = max(n, 15) // "Off track  20%" and a space
	}
	return [4]int{w - 2*n - at, at, n, n}
}

func (m *Model) goalName(r goalEntry) string {
	name := m.st.headerScope.UnsetBold().Render(one(r.name))
	if r.depth == 0 {
		return name
	}
	return strings.Repeat("  ", r.depth-1) + "└ " + name
}

// goalProgress is a goal's status in its color and how far it is.
func (m *Model) goalProgress(g *readmodel.GoalView) string {
	word := one(format.GoalStatusLabel(m.lang, g.Status))
	if g.Status == "yellow" {
		word = tGoalCaution.In(m.lang)
	}
	switch g.Status {
	case "green", "achieved":
		word = m.st.tag.Render(word)
	case "yellow", "partial":
		word = m.st.today.Render(word)
	case "red", "missed":
		word = m.st.overdue.Render(word)
	default:
		word = m.st.dim.Render(word)
	}
	if p, ok := g.Metric.Progress(); ok {
		word += fmt.Sprintf("  %d%%", int(p*100+0.5))
	}
	return word
}

func userName(u *readmodel.UserRef) string {
	if u == nil {
		return "—"
	}
	return one(u.Name)
}

func periodName(g *readmodel.GoalView) string {
	if g.TimePeriod == nil {
		return "—"
	}
	return one(g.TimePeriod.DisplayName)
}

// fullDay is day (YYYY-MM-DD) with its year, as 2027/01/29.
func (m *Model) fullDay(day string) string {
	if t, err := time.Parse(time.DateOnly, day); err == nil {
		return t.Format("2006/01/02")
	}
	return "—"
}
