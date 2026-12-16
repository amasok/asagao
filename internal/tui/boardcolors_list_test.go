package tui

import (
	"strings"
	"testing"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/amasok/asagao/internal/domain/gid"
	"github.com/amasok/asagao/internal/readmodel"
	"github.com/amasok/asagao/internal/ui/format"
)

// Issue #268 design 6 章: the list's rows and the board's one-line cards are colored as the
// framed cards: a milestone's ◆ at the head of its name in gold, an approval's mark purple,
// the due date by dueStyle (ahead green).

func TestListRowColors(t *testing.T) {
	_, m := cardModel(t)
	gold := lipgloss.NewStyle().Foreground(m.st.milestone).Render(markMilestone)

	ms := &readmodel.TaskSummary{Name: "初回リリース", ResourceSubtype: "milestone", DueOn: "2026-11-20"}
	due := shortDue(m.lang, ms.DueOn, testNow)
	line := m.taskLine(ms, 0, 60, cardToday, false)
	plain := ansi.Strip(line)
	if !strings.HasPrefix(plain, "☐ ◆ 初回リリース") || strings.Contains(plain, "リリース ◆") {
		t.Errorf("milestone row: %q", plain)
	}
	if !strings.Contains(line, gold) {
		t.Errorf("milestone ◆ not gold: %q", line)
	}
	if !strings.Contains(line, m.st.due.Render(padLeft(due, 7))) {
		t.Errorf("due ahead not green: %q", line)
	}
	if sel := ansi.Strip(m.taskLine(ms, 0, 60, cardToday, true)); !strings.HasPrefix(sel, "☐ ◆ 初回リリース") || strings.Contains(sel, "リリース ◆") {
		t.Errorf("selected milestone row: %q", sel)
	}
	if got := ansi.StringWidth(plain); got != 60 {
		t.Errorf("milestone row width %d", got)
	}

	ap := &readmodel.TaskSummary{Name: "予算の承認", ResourceSubtype: "approval", DueOn: cardToday}
	mark := format.TaskBadges(m.lang, *ap)
	line = m.taskLine(ap, 0, 60, cardToday, false)
	if !strings.Contains(line, m.st.approval.Render(mark)) {
		t.Errorf("approval mark not purple: %q", line)
	}
	if !strings.Contains(line, m.st.today.Render(padLeft(shortDue(m.lang, cardToday, testNow), 7))) {
		t.Errorf("today not orange: %q", line)
	}

	// A plain task whose name holds the marks is not colored.
	plainTask := &readmodel.TaskSummary{Name: "◆ 予算 [承認待ち]"}
	line = m.taskLine(plainTask, 0, 60, cardToday, false)
	if strings.Contains(line, gold) || strings.Contains(line, m.st.approval.Render("[承認待ち]")) {
		t.Errorf("plain task's name colored: %q", line)
	}

	// A GitHub item's row is not colored as an approval (as its cards).
	gh := &readmodel.TaskSummary{Name: "◆ [承認待ち]", ResourceSubtype: "approval", Place: gid.PlaceGitHub,
		GitHub: &readmodel.GitHubItem{Type: "issue", Repo: "o/r", Number: 1}}
	if line := m.taskLine(gh, 0, 70, cardToday, false); strings.Contains(line, m.st.approval.Render(mark)) {
		t.Errorf("GitHub item's row colored as an approval: %q", line)
	}

	// A done task's due date and marks are muted.
	ap.Completed = true
	line = m.taskLine(ap, 0, 60, cardToday, false)
	if strings.Contains(line, m.st.approval.Render(mark)) || !strings.Contains(line, m.st.dim.Render(padLeft(shortDue(m.lang, cardToday, testNow), 7))) {
		t.Errorf("done approval row: %q", line)
	}
}

func TestCardLineColors(t *testing.T) {
	_, m := cardModel(t)
	gold := lipgloss.NewStyle().Foreground(m.st.milestone).Render(markMilestone)

	ms := &readmodel.TaskSummary{Name: "初回リリース", ResourceSubtype: "milestone", DueOn: "2026-11-20",
		CustomFields: []readmodel.CustomFieldView{important("優先度", "高")}}
	due := shortDue(m.lang, ms.DueOn, testNow)
	line := m.cardLine(ms, 40, cardToday, false)
	plain := ansi.Strip(line)
	if !strings.HasPrefix(plain, "☐ ◆ 初回リリース [高]") || strings.Contains(plain, "リリース ◆") {
		t.Errorf("milestone card line: %q", plain)
	}
	if !strings.Contains(line, gold) || !strings.Contains(line, m.st.due.Render(due)) || !strings.Contains(line, m.st.dim.Render(" [高]")) {
		t.Errorf("milestone card line colors: %q", line)
	}
	if got := ansi.StringWidth(plain); got != 40 {
		t.Errorf("card line width %d", got)
	}
	if sel := ansi.Strip(m.cardLine(ms, 40, cardToday, true)); !strings.HasPrefix(sel, "☐ ◆ 初回リリース") {
		t.Errorf("selected card line: %q", sel)
	}

	ap := &readmodel.TaskSummary{Name: "予算", ResourceSubtype: "approval", DueOn: "2026-11-10"}
	mark := format.TaskBadges(m.lang, *ap)
	line = m.cardLine(ap, 40, cardToday, false)
	if !strings.Contains(line, m.st.approval.Render(mark)) || !strings.Contains(line, m.st.overdue.Render(shortDue(m.lang, ap.DueOn, testNow))) {
		t.Errorf("approval card line: %q", line)
	}

	plainTask := &readmodel.TaskSummary{Name: "◆ 予算 [承認待ち]"}
	line = m.cardLine(plainTask, 40, cardToday, false)
	if strings.Contains(line, gold) || strings.Contains(line, m.st.approval.Render("[承認待ち]")) {
		t.Errorf("plain task's card line colored: %q", line)
	}

	ap.Completed = true
	line = m.cardLine(ap, 40, cardToday, false)
	if strings.Contains(line, m.st.approval.Render(mark)) || !strings.Contains(line, m.st.dim.Render(shortDue(m.lang, ap.DueOn, testNow))) {
		t.Errorf("done approval card line: %q", line)
	}
}
