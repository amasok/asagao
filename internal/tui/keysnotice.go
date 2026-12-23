package tui

import (
	"slices"
	"strings"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/settings"
)

// Telling that the keys changed (Issue #326, openspec tui-verbs design.md 3.3): a window,
// once, for those who used asagao before verbs was the default, and a line at every start
// for those who went back to classic.

// ClassicEnds is the version that takes no [ui] keymap = "classic" any more (verbs has been
// the default since v0.20.0). The docs say it too.
const ClassicEnds = "v0.22.0"

var (
	tKeysNoticeTitle  = i18n.New("キーが変わりました", "The keys have changed")
	tKeysNoticeAll    = i18n.New(`全部は ? 。元に戻すには [ui] keymap = "classic"`, `All of them: ?   To go back: [ui] keymap = "classic"`)
	tKeysNoticeSet    = i18n.New("s s 期日 ・ s a 担当者 (前の @)", "s s due · s a assignee (was @)")
	tKeysNoticeMove   = i18n.New("m m セクション ・ m u 上げる (~)", "m m section · m u send up (~)")
	tKeysNoticeView   = i18n.New("v v 次の形", "v v next layout")
	tKeysNoticeDrop   = i18n.New("消す", "Delete")
	tKeysNoticeDelete = i18n.New("必ず確かめます", "always asks first")
	tKeysNoticeAsk    = i18n.New("渡すのは enter を押したときだけ", "nothing is sent until enter")
	tClassicEnds      = i18n.New("今までのキーは %s でなくなります（docs/tui.md）", "The classic keys go away in %s (docs/en/tui.md)")
)

// keysNoticeRows are the keys the window tells of: the key, its verb, and its commonest
// ways with the classic key of each.
var keysNoticeRows = []keysNoticeRow{
	{"s", "change", tWinSet, tKeysNoticeSet},
	{"m", "move_to", tWinMove, tKeysNoticeMove},
	{"v", "show_as", tShowTitle, tKeysNoticeView},
	{"d", "delete_task", tKeysNoticeDrop, tKeysNoticeDelete},
	{"@", "ask_agent", tAskWin, tKeysNoticeAsk},
}

type keysNoticeRow struct {
	key, id     string
	verb, notes i18n.Text
}

// keysNoticeShown are the rows true for this user: not those whose key [keys] gave to
// another action, or whose action [keys] gave another key.
func (m *Model) keysNoticeShown() []keysNoticeRow {
	acts := m.withBindings(m.actions())
	var out []keysNoticeRow
	for _, r := range keysNoticeRows {
		if slices.ContainsFunc(acts, func(a action) bool { return a.id == r.id && slices.Contains(a.shortcut, r.key) }) {
			out = append(out, r)
		}
	}
	return out
}

// ClassicNotice says when the keys of keymap go away ("" for verbs), in l.
func ClassicNotice(l i18n.Lang, keymap string) string {
	if keymap != settings.KeymapClassic {
		return ""
	}
	return tClassicEnds.F(l, ClassicEnds)
}

// keysUsedMsg is whether this computer's data is from before verbs was the default.
type keysUsedMsg struct {
	before bool
	err    error
}

// checkKeysNotice reads, when the notice was never shown nor settled, whether to show it.
func (m *Model) checkKeysNotice() tea.Cmd {
	if !m.verbs() || m.keysTold {
		return nil
	}
	q := m.deps.App.Query()
	return func() tea.Msg {
		st, err := q.Stats(m.ctx)
		if err != nil {
			return keysUsedMsg{err: err}
		}
		if st.FirstSync != nil { // (first synced by a version whose default is verbs)
			return keysUsedMsg{}
		}
		if st.LastSync != nil {
			return keysUsedMsg{before: true}
		}
		ps, err := q.DeskProjects(m.ctx)
		return keysUsedMsg{before: len(ps) > 0, err: err}
	}
}

// onKeysUsed opens the notice for those who used asagao before, and settles it at once for
// the others: they do not see it at a later start either.
func (m *Model) onKeysUsed(msg keysUsedMsg) tea.Cmd {
	switch {
	case msg.err != nil: // (asked again at the next start)
		return nil
	case msg.before:
		m.keysWin = true
		return nil
	}
	m.keysTold = true
	return m.saveLayout()
}

// handleKeysNotice: esc and enter close it for good; any other key does nothing.
func (m *Model) handleKeysNotice(key string) tea.Cmd {
	if key != "esc" && key != "enter" {
		return nil
	}
	m.keysWin, m.keysTold = false, true
	return m.saveLayout()
}

// renderKeysNotice draws the notice over back.
func (m *Model) renderKeysNotice(back string, bodyH int) string {
	l := m.lang
	r := m.windowSize(confirmWidth, bodyH)
	inner := max(1, r.w-4)
	rows := m.keysNoticeShown()
	verbW := 0
	for _, x := range rows {
		verbW = max(verbW, ansi.StringWidth(x.verb.In(l)))
	}
	beside := true // the notes fit on the lines of their keys
	for _, x := range rows {
		beside = beside && 3+verbW+2+ansi.StringWidth(x.notes.In(l)) <= inner
	}
	foot := strings.Split(wrapText(tKeysNoticeAll.In(l), inner, ""), "\n")
	closes := m.st.keyCap.Render("esc") + " " + m.st.dim.Render(tFootClose.In(l))
	foot = append(foot, strings.Repeat(" ", max(0, inner-ansi.StringWidth(closes)))+closes)
	room := r.maxH - 2 - len(foot)
	notesUnder := !beside && room >= 2*len(rows)
	var lines []string
	for _, x := range rows {
		s := m.st.keyCap.Render(x.key) + "  " + padRight(x.verb.In(l), verbW)
		if beside {
			s += "  " + m.st.dim.Render(x.notes.In(l))
		}
		lines = append(lines, s)
		if notesUnder {
			lines = append(lines, "   "+m.st.dim.Render(ansi.Truncate(x.notes.In(l), inner-3, "…")))
		}
	}
	lines = append(lines[:min(len(lines), max(0, room))], foot...) // (how to go back stays)
	h := 0
	if r.alone {
		h = r.maxH
	}
	return m.layWindow(back, m.box(tKeysNoticeTitle.In(l), "", lines, r.w, h, m.st.accent), r, bodyH)
}
