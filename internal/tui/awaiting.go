package tui

import (
	"context"
	"fmt"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/amasok/asagao/internal/app"
	"github.com/amasok/asagao/internal/domain/desk"
	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/readmodel"
	"github.com/amasok/asagao/internal/ui/format"
)

// The local conversations awaiting the user's reply (Issue #282, design 4 章): a local-only
// task, or an Asana task's local thread, whose last counted comment is an agent's. The
// sidebar's ⌂ 返事待ち lists them, the newest question first; the rows of the lists mark
// them with ? (view.go, anchor.go).

// awaitingItem is a row of 返事待ち: the task (local-only or Asana's) and the agent's
// comment it awaits a reply to.
type awaitingItem struct {
	task  readmodel.TaskSummary
	reply readmodel.AwaitingReply
}

// awaitingRows are the rows of 返事待ち: each task, the newest question first, with the
// head of the agent's comment under it; a note when there is none (in l).
func awaitingRows(ctx context.Context, l i18n.Lang, st *app.UseCases) ([]row, error) {
	q := st.Query()
	aw, err := q.AwaitingReplies(ctx)
	if err != nil {
		return nil, err
	}
	var rows []row
	if len(aw) > 0 {
		res, err := q.ListTasksNoted(ctx, app.TaskList{Filter: readmodel.TaskFilter{AwaitingReply: true}})
		if err != nil {
			return nil, err
		}
		by := make(map[string]readmodel.AwaitingReply, len(aw))
		for _, a := range aw {
			by[a.TaskGID] = a
		}
		for _, t := range res.Tasks {
			a, ok := by[t.GID]
			if !ok { // (answered between the two reads)
				continue
			}
			it := &awaitingItem{task: t, reply: a}
			rows = append(rows, row{awaiting: it})
			if a.Text != "" {
				rows = append(rows, row{awaiting: it, awaitingText: true})
			}
		}
	}
	if len(rows) == 0 {
		return []row{{header: tAwaitingNone.In(l), note: true}}, nil
	}
	return rows, nil
}

// awaitingListTitle is the title of 返事待ち ("" in another list).
func (m *Model) awaitingListTitle() string {
	if m.currentScope().kind != scopeDeskAwaiting {
		return ""
	}
	n := 0
	for _, r := range m.list.rows {
		if r.awaiting != nil && !r.awaitingText {
			n++
		}
	}
	return fmt.Sprintf("%s %s (%d)", markLocal, tAwaitingScope.In(m.lang), n)
}

// selectedAwaitingRow is the row of 返事待ち under the cursor.
func (m *Model) selectedAwaitingRow() *awaitingItem {
	if m.list.cursor < 0 || m.list.cursor >= len(m.list.rows) {
		return nil
	}
	if r := m.list.rows[m.list.cursor]; r.awaiting != nil && !r.awaitingText {
		return r.awaiting
	}
	return nil
}

// openAwaiting is enter on a row of 返事待ち: a local-only task's detail, or the ; screen
// (the local thread) of an Asana task.
func (m *Model) openAwaiting(a *awaitingItem) tea.Cmd {
	if a.task.Place.IsDesk() {
		return m.openTaskDetail(a.task.GID)
	}
	return m.openAnchor(a.task.GID, desk.OneLine(a.task.Name))
}

// awaitingWhere is what a row of 返事待ち shows after the name: the local-only task's
// project (⌂ 作業メモ), or the Asana task's project and ⌂ 会話.
func (m *Model) awaitingWhere(t readmodel.TaskSummary) string {
	project := ""
	switch {
	case t.ParentName != "":
		project = desk.OneLine(t.ParentName)
	case len(t.Memberships) > 0:
		project = desk.OneLine(t.Memberships[0].ProjectName)
	}
	if t.Place.IsDesk() {
		if project == "" {
			return markLocal
		}
		return markLocal + " " + project
	}
	thread := markLocal + " " + tAwaitingThread.In(m.lang)
	if project == "" {
		return thread
	}
	return project + " " + thread
}

// awaitingLines are the lines of a row of 返事待ち, w wide (openspec tui-charm design-3.md
// 2 章): the task and the chip 返事待ち; faint under it, who asked and when, where the task
// is and the head of the agent's comment (its own row, awaitingText, takes no line then).
// One line in the one-line form (awaitingLine).
func (m *Model) awaitingLines(r row, w int, oneLine bool) []string {
	if oneLine {
		return []string{m.awaitingLine(r, w)}
	}
	a := r.awaiting
	kind := chipWarn
	if m.verbs() {
		kind = chipAsked
	}
	chip := m.chip(tChipReply.In(m.lang), kind)
	cw := ansi.StringWidth(chip)
	name := ansi.Truncate(desk.OneLine(a.task.Name), max(1, w-cw-1), "…")
	first := name + strings.Repeat(" ", max(1, w-ansi.StringWidth(name)-cw)) + chip
	who := format.ThreadWho(m.lang, a.reply.By)
	if at, err := time.Parse(time.RFC3339Nano, a.reply.At); err == nil {
		who += " " + shortAgo(m.lang, at, m.deps.Now())
	}
	parts := []string{who, m.awaitingWhere(a.task)}
	if head := desk.OneLine(desk.CommentHead(a.reply.Text)); head != "" {
		parts = append(parts, desk.TextBar+" "+head)
	}
	return []string{first, m.st.dim.Render(ansi.Truncate(strings.Join(parts, " · "), w, "…"))}
}

// awaitingLine draws a row of 返事待ち on one line: ?, the task, where it is, who asked
// and when; or the line under it, the head of the agent's comment.
func (m *Model) awaitingLine(r row, w int) string {
	a := r.awaiting
	if r.awaitingText {
		head := desk.OneLine(desk.CommentHead(a.reply.Text))
		return "  " + m.st.dim.Render(ansi.Truncate(desk.TextBar+" "+head, max(1, w-2), "…"))
	}
	who := format.ThreadWho(m.lang, a.reply.By)
	if at, err := time.Parse(time.RFC3339Nano, a.reply.At); err == nil {
		who += "·" + shortAgo(m.lang, at, m.deps.Now())
	}
	right := ansi.Truncate(m.awaitingWhere(a.task)+"  "+who, max(1, w*2/3), "…")
	mark := markReply + " "
	nameW := max(4, w-ansi.StringWidth(mark)-ansi.StringWidth(right)-1)
	left := padRight(ansi.Truncate(desk.OneLine(a.task.Name), nameW, "…"), nameW)
	return m.st.localText.Render(markReply) + " " + left + " " + m.st.dim.Render(right)
}

// awaitsReply reports whether the local conversation of task g awaits the user's reply,
// as last read for the sidebar.
func (m *Model) awaitsReply(g string) bool {
	for _, a := range m.desk.awaiting {
		if a.TaskGID == g {
			return true
		}
	}
	return false
}

// awaitingAgo is "? AI·2分": a row's mark of a conversation awaiting the user's reply,
// with when the agent's last comment was written (at, RFC 3339).
func (m *Model) awaitingAgo(at string) string {
	text := markReply + " AI"
	if t, err := time.Parse(time.RFC3339Nano, at); err == nil {
		text += "·" + shortAgo(m.lang, t, m.deps.Now())
	}
	return text
}
