package tui

import (
	"image/color"
	"strings"

	"charm.land/lipgloss/v2"

	"github.com/amasok/asagao/internal/app"
	"github.com/amasok/asagao/internal/domain/oneline"
	"github.com/amasok/asagao/internal/i18n"
)

// What verbs says of how the tasks are seen (Issue #326, design-3.md 4 章): the header's
// words, without brackets, and the hints of the board, the timeline and the calendar.

// headName is the name of what is shown, colored.
func (m *Model) headName() string {
	sc := m.currentScope()
	switch {
	case m.showing(overlayWaiting):
		return m.waitingHeadName()
	case m.chatScreen(): // (boards 7-2, 7-3 and 7-5)
		return m.chatHeadName()
	case m.nameInHeader(): // (the task shown over the whole screen: boards 2-3 and 9-4)
		return m.detailHeadName()
	case m.showing(overlayGoals):
		return m.st.paneTitle.Render(tGoalsAndPortfolios.In(m.lang))
	case sc.gh != nil:
		return m.st.paneTitle.Render(githubName(sc))
	case sc.local || sc.kind.deskList():
		return m.st.localHead.Render(markLocal + " " + one(sc.name))
	}
	return m.st.paneTitle.Render(one(sc.name))
}

// githubName is 「◇ owner/number title」.
func githubName(s scope) string {
	t := markGitHub + " " + oneline.String(s.gh.Spec)
	if s.name != "" && s.name != s.gh.Spec {
		t += " " + one(s.name)
	}
	return t
}

// headForm is the form shown when it is not the list ("" then): the calendar's with its
// month, which is said nowhere else.
func (m *Model) headForm() string {
	l := m.lang
	switch {
	case m.calendarActive():
		day := m.cal.day
		if day.IsZero() {
			day = m.deps.Now()
		}
		return tHeadCalendarBare.In(l) + tSideSep.In(l) + monthStart(day).Format(tSeeMonth.In(l))
	case m.timelineActive():
		return tTlTitle.In(l)
	case m.boardActive():
		return tPaneBoard.In(l)
	}
	return ""
}

// headGroup says what the groups are of, where no title of a pane does.
func (m *Model) headGroup() string {
	l, sc, g := m.lang, m.currentScope(), m.list.grouping
	if sc.kind != scopeProject || m.search.query != "" || m.calendarActive() {
		return ""
	}
	if sc.gh != nil {
		if g.First().Kind == app.GroupByGitHubField && !githubUnfetched(sc) {
			return tGitHubGroupedBy.F(l, one(g.First().Field.Name))
		}
		return ""
	}
	if !m.boardActive() && !m.timelineActive() || !g.Nested() && g.First().Kind == groupSection {
		return ""
	}
	label := g.Label(l)
	if m.boardActive() {
		label = g.First().Label(l)
	}
	return tSeeGrouped.F(l, one(label))
}

// headWords are the header's words after the name: the filter, the form, what narrows the
// tasks and what is marked.
func (m *Model) headWords() []string {
	if m.showing(overlayGoals) || m.showing(overlayWaiting) || m.chatScreen() {
		return nil
	}
	if m.nameInHeader() {
		return m.detailHeadWords()
	}
	l := m.lang
	dim, chip := m.st.headerFilter, m.st.chipAsked
	var out []string
	say := func(style lipgloss.Style, s string) {
		if s != "" {
			out = append(out, style.Render(s))
		}
	}
	if m.search.query != "" {
		say(dim, tHeadSearch.F(l, one(m.search.query)))
	}
	// (a Project of GitHub's lists the open items as it is: said when it is another, board 8-4)
	// (a local project says that it is one: boards 5-1 and 5-2)
	sc := m.currentScope()
	if sc.local {
		say(dim, tTabLocal.In(l))
	}
	if sc.kind != scopeInbox && !sc.kind.deskList() && (sc.gh == nil && !sc.local || m.list.filter != filterOpen) {
		say(dim, m.statusName(m.list.filter))
	}
	say(dim, m.headForm())
	say(dim, m.headGroup())
	say(dim, m.headView())
	if m.listZoomed() && !m.zoom {
		say(dim, tSeeListOnly.F(l, m.listZoomBackKey()))
	}
	switch m.shownWhere() {
	case whereLocal:
		say(m.st.localHead, whereLocal.label(l))
	case whereAsana:
		say(dim, whereAsana.label(l))
	}
	say(dim, m.savedSearchLabel())
	for _, b := range m.narrowing().badgesJoined(m.width, " | ", " & ") {
		say(chip, " "+b+" ")
	}
	for _, b := range m.deskFilterBadges() {
		say(m.st.localHead, strings.TrimSuffix(strings.TrimPrefix(b, "["), "]"))
	}
	if m.inboxListed() && m.inboxUnread > 0 {
		say(dim, tInboxUnreadHead.F(l, m.inboxUnread))
	}
	if m.activityListed() { // (board 9-1)
		if n := m.deskUnread(); n > 0 {
			say(dim, tActsUnseen.N(l, n, n))
		}
		if s := m.activityWords(); s != "" {
			say(chip, " "+s+" ")
		}
	}
	if n := m.markCount(); n > 0 {
		say(m.st.chipMark, " "+tHeadMarked.N(l, n, n)+" ")
	}
	return out
}

// formHints are the hints of the board, the timeline, the calendar and a Project of
// GitHub's, in the order of the boards 3-3, 3-4, 3-5 and 8-4 (ok false: another form).
func (m *Model) formHints(github bool, add func(id string, label i18n.Text), put func(key string, label i18n.Text)) bool {
	ctx := m.keyContext()
	if ctx == ctxSidebar || ctx == ctxDetail {
		return false
	}
	switch {
	case github:
		add("change", tFootSet)
		if m.onGitHubCommentable() {
			add("comment", tFootComment)
		}
		add("open_out", tFootOnGitHub)
		add("narrow", tFootNarrow)
		add("show_as", tFootShow)
	case ctx == ctxCalendar:
		put("[ ]", tFootMonths)
		add("add_task", tFootAddDay)
		add("move_to", tFootMoveDay)
		add("show_as", tFootShow)
		put("enter", tFootDayList)
	case m.timelineActive():
		put("[ ]", tFootPeriods)
		add("change", tFootSetDate)
		add("move_to", tVerbMove)
		add("show_as", tFootShow)
		add("narrow", tFootNarrow)
	case ctx == ctxBoard:
		add("move_to", tVerbMove)
		add("change", tFootSet)
		add("add_task", tFootAddOnce)
		add("show_as", tFootShow)
		add("narrow", tFootNarrow)
	default:
		return false
	}
	return true
}

// searchHints are the keys while / is typed (board 2-1, design-3.md 1 章).
func (m *Model) searchHints() [][2]string {
	l := m.lang
	out := [][2]string{{"enter", tFootResults.In(l)}}
	if m.search.query != "" {
		out = append(out, [2]string{"tab", tFootAskAsana.In(l)})
	}
	return append(out, [2]string{"esc", tFootStop.In(l)})
}

// onBackground is the drawn s with bg behind what has no background of its own.
func onBackground(s string, bg color.Color) string {
	open, _, ok := strings.Cut(lipgloss.NewStyle().Background(bg).Render("x"), "x")
	if !ok || open == "" {
		return s
	}
	const reset = "\x1b[m"
	return open + strings.ReplaceAll(s, reset, reset+open) + reset
}
