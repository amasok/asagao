package tui

import (
	"fmt"
	"strings"

	"github.com/charmbracelet/x/ansi"
)

// The sidebar of verbs (boards 1-1, 2-1 and 9-4, Issue #326): the names start at the same
// column, a number on the right, and each group's heading under a blank line while all of it
// fits.

// verbSidebarLines are the lines of the sidebar, w wide and at most h high.
func (m *Model) verbSidebarLines(w, h int) []string {
	type line struct {
		text string
		head bool
	}
	var all []line
	at := 0
	head := func(mark, name, right string) {
		if mark != "" {
			mark += " "
		}
		room := max(1, w-ansi.StringWidth(mark)-ansi.StringWidth(right))
		all = append(all, line{mark + m.st.dim.Render(padRight(ansi.Truncate(name, room, "…"), room)) + right, true})
	}
	group, asana, github, grouped := "", false, false, m.sidebarGrouped()
	for i, s := range m.scopes {
		switch {
		case s.gh != nil:
			if !github {
				right := ""
				if why, ok := m.githubFreshness(); !ok && why != "" { // (when it was read is over the list: board 8-4)
					right = " " + m.st.errorText.Render(ansi.Truncate(why, max(1, w-12), "…"))
				}
				head(m.st.githubText.Render(markGitHub), "GitHub", right)
			}
			github = true
		case s.kind == scopeDeskActivity:
			head(m.st.localText.Render(markLocal), strings.TrimPrefix(deskSectionTitle(m.lang), markLocal+" "), "")
		case s.kind == scopeProject && !s.local:
			if !grouped && !asana && m.desk.on { // (one team: what tells them from the local ones)
				head("", deskAsanaHeading, "")
			}
			asana = true
			if grouped && s.group != group {
				head("", strings.TrimPrefix(s.group, markMyTasks+" "), "")
			}
			group = s.group
		}
		if i == m.scopeCursor {
			at = len(all)
		}
		all = append(all, line{text: m.verbSidebarRow(s, w, i == m.scopeCursor)})
	}

	heads := 0
	for i, l := range all {
		if l.head && i > 0 {
			heads++
		}
	}
	airy := len(all)+heads <= h
	lines, cursor := make([]string, 0, len(all)+heads), 0
	for i, l := range all {
		if airy && l.head && i > 0 {
			lines = append(lines, "")
		}
		if i == at {
			cursor = len(lines)
		}
		lines = append(lines, l.text)
	}
	return lines[clamp(cursor-h+1, 0, max(0, len(lines)-h)):]
}

// verbSidebarRow is the row of s: its mark and name, and on the right how many it has, that
// it was not fetched yet (◌), or why it cannot be.
func (m *Model) verbSidebarRow(s scope, w int, selected bool) string {
	mark, name, right, style := "", lineName(s.name), "", m.st.dim
	count := func(n int) {
		if n > 0 {
			right = fmt.Sprint(n)
		}
	}
	switch {
	case s.kind == scopeMyTasks:
		mark = markMyTasks
		count(s.tasks)
	case s.kind == scopeRecent:
		mark = markRecent
	case s.kind == scopeInbox:
		mark = markInbox
		count(s.tasks)
	case s.kind == scopeDeskActivity:
		mark = m.st.localText.Render(markLocal)
		style = m.st.localText // (not how many tasks, but what was not seen yet)
		count(m.deskUnread())
	case s.local || s.kind.deskOnly():
		mark = m.st.localText.Render(markLocal)
		count(s.open)
	case s.gh != nil:
		mark, name = m.st.githubText.Render(markGitHub), strings.TrimPrefix(githubName(s), markGitHub+" ")
		if s.gh.Closed {
			name = m.st.dim.Render(name)
		}
		if githubUnfetched(s) {
			right, style = githubMissingShort(m.lang, s.gh.Missing), m.st.errorText
		} else {
			count(s.open)
		}
	default:
		count(s.tasks)
		if !s.fetched {
			right = markUnfetched
		}
	}
	if mark != "" {
		mark += " "
	}
	right = style.Render(right)
	if s.kind == scopeProject && !s.local && s.gh == nil && s.open > 0 { // the local tasks placed in it
		right = strings.TrimSpace(m.st.localText.Render(fmt.Sprintf("%s%d", markLocal, s.open)) + " " + right)
	}
	gap := 0
	if ansi.StringWidth(right) > 0 {
		gap = 1
	}
	room := max(1, w-ansi.StringWidth(mark)-ansi.StringWidth(right)-gap)
	line := mark + padRight(ansi.Truncate(name, room, "…"), room) + strings.Repeat(" ", gap) + right
	if !selected {
		return line
	}
	return m.highlight(ansi.Strip(line), w, true, m.focus == paneSidebar)
}
