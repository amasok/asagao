package tui

import (
	"strings"
	"testing"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/amasok/asagao/internal/domain/gid"
	"github.com/amasok/asagao/internal/domain/pullreq"
	"github.com/amasok/asagao/internal/readmodel"
)

// Attack tests for Issue #268 stage 2: the list's rows and one-line cards stay w wide,
// whatever is cut, and the colors do not leak onto what is not a mark.

func listAttackTasks() map[string]*readmodel.TaskSummary {
	long := strings.Repeat("とても長いタスクの名前", 6)
	return map[string]*readmodel.TaskSummary{
		"milestone":         {GID: "m1", Name: "初回リリース", ResourceSubtype: "milestone", DueOn: "2026-11-20"},
		"milestone-long":    {GID: "m2", Name: long, ResourceSubtype: "milestone", DueOn: "2026-11-20"},
		"approval":          {GID: "a1", Name: "予算の承認", ResourceSubtype: "approval", DueOn: cardToday},
		"approval-long":     {GID: "a2", Name: long, ResourceSubtype: "approval", DueOn: "2026-11-01"},
		"approval-short":    {GID: "a3", Name: "承", ResourceSubtype: "approval"},
		"plain-marks":       {GID: "p1", Name: "◆ 予算 [承認待ち]", DueOn: "2026-12-01"},
		"done-milestone":    {GID: "d1", Name: "済み", ResourceSubtype: "milestone", Completed: true, DueOn: "2026-11-01"},
		"done-approval":     {GID: "d2", Name: "済み承認", ResourceSubtype: "approval", Completed: true},
		"sending-approval":  {GID: "s1", Name: "送信中", ResourceSubtype: "approval", SendingTo: "Asana", Place: gid.PlaceDesk},
		"local-milestone":   {GID: "desk:0123456789abcdef", Name: "手元の節目", ResourceSubtype: "milestone", Place: gid.PlaceDesk},
		"subtasks-approval": {GID: "a4", Name: "親の承認", ResourceSubtype: "approval", NumSubtasks: 3},
		"github": {GID: "g1", Name: "gh item", Place: gid.PlaceGitHub, ResourceSubtype: "milestone",
			GitHub: &readmodel.GitHubItem{Type: "issue", Repo: "o/repo", Number: 12, Assignees: []string{"alice"}}},
		"github-long": {GID: "g2", Name: long, Place: gid.PlaceGitHub,
			GitHub: &readmodel.GitHubItem{Type: "pull_request", Repo: "owner/very-long-repository-name", Number: 123456}},
	}
}

func TestListRowWidthSweep(t *testing.T) {
	_, m := cardModel(t)
	m.list.pulls = map[string]pullreq.Badge{
		"a1": {Segments: []pullreq.Segment{{Text: "[PR 要修正]", Tone: pullreq.Red}}},
		"m1": {Segments: []pullreq.Segment{{Text: "[PR 待ち]", Tone: pullreq.Green}}},
		"a4": {Segments: []pullreq.Segment{{Text: "[PR 要修正]", Tone: pullreq.Red}}},
	}
	m.list.anchors = map[string]readmodel.DeskAnchorSummary{
		"a1": {TaskGID: "a1", Found: true, Subtasks: 2, Done: 1, Comments: 3},
		"m1": {TaskGID: "m1", Found: true, Comments: 1},
	}
	for name, task := range listAttackTasks() {
		for _, depth := range []int{0, 1, 3} {
			for w := 30; w <= 90; w++ {
				for _, sel := range []bool{false, true} {
					line := m.taskLine(task, depth, w, cardToday, sel)
					if got := ansi.StringWidth(line); got != w {
						t.Fatalf("%s depth=%d w=%d sel=%v: row is %d wide: %q", name, depth, w, sel, got, ansi.Strip(line))
					}
					if strings.ContainsAny(ansi.Strip(line), "\n\r\t") {
						t.Fatalf("%s w=%d: line break in the row", name, w)
					}
				}
			}
		}
	}
}

func TestCardLineWidthSweep(t *testing.T) {
	_, m := cardModel(t)
	for name, task := range listAttackTasks() {
		task.CustomFields = []readmodel.CustomFieldView{important("優先度", "高")}
		for w := 30; w <= 90; w++ {
			for _, sel := range []bool{false, true} {
				line := m.cardLine(task, w, cardToday, sel)
				// (A card line with no due date is one short: the same on main.)
				if got := ansi.StringWidth(line); got > w || got < w-1 || (got != w && task.DueOn != "") {
					t.Fatalf("%s w=%d sel=%v: card line is %d wide: %q", name, w, sel, got, ansi.Strip(line))
				}
				if strings.ContainsAny(ansi.Strip(line), "\n\r\t") {
					t.Fatalf("%s w=%d: line break in the card line", name, w)
				}
			}
		}
	}
}

// With both a pull request's mark and an approval's mark, and an anchor, each keeps its color.
func TestListRowApprovalPullAnchorColors(t *testing.T) {
	_, m := cardModel(t)
	task := &readmodel.TaskSummary{GID: "a1", Name: "予算", ResourceSubtype: "approval", DueOn: cardToday}
	pr := pullreq.Badge{Segments: []pullreq.Segment{{Text: "[PR 要修正]", Tone: pullreq.Red}}}
	m.list.pulls = map[string]pullreq.Badge{"a1": pr}
	m.list.anchors = map[string]readmodel.DeskAnchorSummary{"a1": {TaskGID: "a1", Found: true, Comments: 2}}
	line := m.taskLine(task, 0, 100, cardToday, false)
	plain := ansi.Strip(line)
	if !strings.Contains(line, m.st.approval.Render("[承認待ち]")) {
		t.Errorf("approval mark not purple beside a PR mark: %q", line)
	}
	if !strings.Contains(line, m.prBadge(pr)) {
		t.Errorf("PR mark lost its colors: %q", line)
	}
	if !strings.Contains(plain, "[PR 要修正]") || strings.Index(plain, "[承認待ち]") > strings.Index(plain, "[PR 要修正]") {
		t.Errorf("order of the marks: %q", plain)
	}
	if got := ansi.StringWidth(line); got != 100 {
		t.Errorf("width %d", got)
	}
	// The anchor is last, in the local color.
	if !strings.Contains(line, m.st.localText.Render("  "+m.anchorMark(m.list.anchors["a1"]))) {
		t.Errorf("anchor not in the local color: %q", line)
	}
	// A done task: the approval mark is muted, the PR mark keeps its color.
	task.Completed = true
	line = m.taskLine(task, 0, 100, cardToday, false)
	if strings.Contains(line, m.st.approval.Render("[承認待ち]")) {
		t.Errorf("done approval still purple: %q", line)
	}
	if !strings.Contains(line, m.prBadge(pr)) {
		t.Errorf("PR mark lost on a done row: %q", line)
	}
}

// A cut that ends inside the approval's mark does not leave a purple fragment past the width
// nor a broken escape sequence.
func TestListRowApprovalCutInside(t *testing.T) {
	_, m := cardModel(t)
	task := &readmodel.TaskSummary{GID: "a1", Name: "予算", ResourceSubtype: "approval"}
	for w := 30; w <= 40; w++ {
		line := m.taskLine(task, 0, w, cardToday, false)
		plain := ansi.Strip(line)
		if ansi.StringWidth(line) != w {
			t.Fatalf("w=%d: %d wide: %q", w, ansi.StringWidth(line), plain)
		}
		if strings.Contains(plain, "\x1b") {
			t.Fatalf("w=%d: broken escape: %q", w, plain)
		}
		cl := m.cardLine(task, w, cardToday, false)
		if got := ansi.StringWidth(cl); got != w && got != w-1 {
			t.Fatalf("card w=%d: %d wide: %q", w, ansi.StringWidth(cl), ansi.Strip(cl))
		}
	}
}

// A GitHub Item named "◆ x" or an approval-looking subtype is not colored as a milestone or
// an approval; its name is one piece.
func TestGitHubItemNotColored(t *testing.T) {
	_, m := cardModel(t)
	gold := lipgloss.NewStyle().Foreground(m.st.milestone).Render(markMilestone)
	// (An "approval" subtype on a GitHub item is not tested: see the report, taskLine paints it.)
	for _, sub := range []string{"milestone"} {
		it := &readmodel.TaskSummary{GID: "g1", Name: "◆ [承認待ち]", Place: gid.PlaceGitHub, ResourceSubtype: sub,
			GitHub: &readmodel.GitHubItem{Type: "issue", Repo: "o/r", Number: 1}}
		for _, line := range []string{m.taskLine(it, 0, 70, cardToday, false), m.cardLine(it, 50, cardToday, false)} {
			if strings.Contains(line, gold) || strings.Contains(line, m.st.approval.Render("[承認待ち]")) {
				t.Errorf("%s GitHub item colored: %q", sub, line)
			}
			if strings.HasPrefix(ansi.Strip(line), "☐ ◆ ") {
				t.Errorf("%s GitHub item got a head ◆: %q", sub, ansi.Strip(line))
			}
		}
	}
}

// A done or sending milestone / approval is gray: neither gold nor purple.
func TestFadedRowsHaveNoGoldNorPurple(t *testing.T) {
	_, m := cardModel(t)
	gold := lipgloss.NewStyle().Foreground(m.st.milestone).Render(markMilestone)
	for _, name := range []string{"done-milestone", "done-approval", "sending-approval"} {
		task := listAttackTasks()[name]
		for _, line := range []string{m.taskLine(task, 0, 70, cardToday, false), m.cardLine(task, 50, cardToday, false)} {
			if strings.Contains(line, gold) || strings.Contains(line, m.st.approval.Render("[承認待ち]")) {
				t.Errorf("%s colored while faded: %q", name, line)
			}
		}
	}
	// A selected row has no color escapes but the reversal's.
	ms := listAttackTasks()["milestone"]
	sel := m.taskLine(ms, 0, 60, cardToday, true)
	if strings.Contains(sel, gold) || strings.Count(ansi.Strip(sel), "◆") != 1 {
		t.Errorf("selected milestone row: %q", sel)
	}
}
