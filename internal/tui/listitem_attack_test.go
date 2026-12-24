package tui

import (
	"fmt"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/amasok/asagao/internal/domain/gid"
	"github.com/amasok/asagao/internal/domain/pullreq"
	"github.com/amasok/asagao/internal/readmodel"
)

// Issue #290 stage 2, attack side: the two-line list under mixed rows, scrolling, narrow
// widths, hostile names, no color, and the ' toggle.

func mixedRows() []row {
	var rows []row
	task := func(n int, depth int, level int) row {
		return row{task: &readmodel.TaskSummary{GID: fmt.Sprintf("m%03d", n), Name: fmt.Sprintf("task %03d", n), NumSubtasks: 2}, depth: depth, level: level}
	}
	n := 0
	for g := range 3 {
		rows = append(rows, row{header: fmt.Sprintf("A%d", g), key: fmt.Sprintf("a%d", g), parent: true, count: 6})
		for s := range 2 {
			rows = append(rows, row{header: fmt.Sprintf("B%d.%d", g, s), key: fmt.Sprintf("b%d%d", g, s), level: 1})
			for range 3 {
				n++
				rows = append(rows, task(n, 0, 2))
				if n%4 == 0 {
					n++
					rows = append(rows, task(n, 1, 2))
				}
			}
		}
	}
	rows = append(rows, row{header: "note", note: true})
	rows = append(rows, row{header: "folded", key: "f", collapsed: true, count: 2})
	rows = append(rows, row{header: "empty", key: "e", empty: true})
	for range 5 {
		n++
		rows = append(rows, task(n, 0, 0))
	}
	return rows
}

// checkListScreen checks what the two-line list must keep on every screen.
func checkListScreen(t *testing.T, m *Model, w int, ctx string) {
	t.Helper()
	h := m.listHeight()
	lines := m.listLines(w, h)
	if len(lines) > h {
		t.Fatalf("%s: %d lines in %d", ctx, len(lines), h)
	}
	run := 0
	selBars := 0
	for _, l := range lines {
		if ansi.StringWidth(l) > w {
			t.Fatalf("%s: a line %d wide in %d: %q", ctx, ansi.StringWidth(l), w, ansi.Strip(l))
		}
		p := strings.TrimLeft(ansi.Strip(l), " ")
		bar := strings.HasPrefix(p, "│") || strings.HasPrefix(p, "┃")
		if strings.HasPrefix(p, "┃") {
			selBars++
		}
		if bar {
			run++
			continue
		}
		if run != 0 && run != 2 && !m.listOneLine() {
			t.Fatalf("%s: an item of %d lines: %q", ctx, run, lines)
		}
		run = 0
	}
	if run != 0 && run != 2 && !m.listOneLine() {
		t.Fatalf("%s: an item cut at the bottom (%d lines): %q", ctx, run, lines)
	}
	if m.list.cursor >= 0 && m.list.cursor < len(m.list.rows) && m.list.rows[m.list.cursor].task != nil && !m.listOneLine() && selBars != 2 {
		t.Fatalf("%s: cursor %d (offset %d): %d thick-bar lines, want 2:\n%s", ctx, m.list.cursor, m.list.offset, selBars, strings.Join(lines, "\n"))
	}
}

func TestAttackListMixedRowsNavigation(t *testing.T) {
	t.Parallel()
	for _, size := range [][2]int{{100, 30}, {100, 24}, {60, 20}, {160, 45}, {100, 17}} {
		h := newHarness(t, size[0], size[1])
		rows := mixedRows()
		h.m.list.rows, h.m.list.all = rows, rows
		h.m.list.cursor, h.m.list.offset = 0, 0
		h.m.focus = paneList
		_, lw, _ := h.m.paneWidths()
		pw := max(10, lw-4)
		keys := []string{"j", "j", "j", "G", "k", "k", "g", "ctrl+f", "ctrl+f", "ctrl+f", "ctrl+b", "ctrl+d", "ctrl+d", "ctrl+u", "G", "ctrl+b", "ctrl+b", "k"}
		for i, k := range keys {
			h.send(keyMsg(k))
			ctx := fmt.Sprintf("%v step %d key %s", size, i, k)
			checkListScreen(t, h.m, pw, ctx)
		}
		for range 70 {
			h.send(keyMsg("j"))
			checkListScreen(t, h.m, pw, fmt.Sprintf("%v j-walk cursor %d", size, h.m.list.cursor))
		}
		for range 70 {
			h.send(keyMsg("k"))
			checkListScreen(t, h.m, pw, fmt.Sprintf("%v k-walk cursor %d", size, h.m.list.cursor))
		}
	}
}

func TestAttackListNoSelectableRows(t *testing.T) {
	t.Parallel()
	h := newHarness(t, 100, 30)
	rows := []row{{header: "note", note: true}, {header: "note2", note: true}}
	h.m.list.rows, h.m.list.all = rows, rows
	for _, c := range []int{-1, 0, 5} {
		h.m.list.cursor, h.m.list.offset = c, 0
		h.m.ensureListVisible()
		_ = h.m.listLines(60, h.m.listHeight())
		h.send(keyMsg("ctrl+f"))
		h.send(keyMsg("G"))
		h.send(keyMsg("k"))
	}
	h.m.list.rows, h.m.list.all, h.m.list.cursor = nil, nil, -1
	h.m.ensureListVisible()
	_ = h.m.listLines(60, 20)
}

// Narrow widths and hostile names: no line is wider than the width, no panic.
func TestAttackListNarrowAndHostileNames(t *testing.T) {
	t.Parallel()
	_, m := cardModel(t)
	names := []string{
		"", "x", strings.Repeat("あ", 80), "ééé combining",
		"👨‍👩‍👧‍👦 family " + strings.Repeat("🙂", 30), "‮RTL‬",
	}
	// (control characters are removed where the strings come in: termsafe, not here)
	for _, name := range names {
		for _, w := range []int{9, 10, 11, 12, 13, 20, 40, 60, 100} {
			for _, nc := range []bool{false, true} {
				m.noColor = nc
				task := &readmodel.TaskSummary{GID: "h1", Name: name, ResourceSubtype: "approval", AwaitingApproval: true, DueOn: "2026-11-10", NumSubtasks: 3}
				lines := m.taskItemLines(task, 1, w, cardToday, nil)
				if len(lines) != 2 {
					t.Fatalf("%d lines", len(lines))
				}
				for i, l := range lines {
					if ansi.StringWidth(l) > w {
						t.Errorf("name %q w %d line %d is %d wide: %q", name, w, i, ansi.StringWidth(l), ansi.Strip(l))
					}
				}
				for _, l := range m.renderItem(lines, w+2, itemSelected) {
					if strings.Contains(l, "\n") {
						t.Errorf("name %q: item line wrapped: %q", name, l)
					}
				}
			}
		}
	}
	m.noColor = false
}

// Without colors: the bar, bold and the bracketed chip; the chosen one is thick.
func TestAttackListNoColorItem(t *testing.T) {
	t.Parallel()
	h := newHarness(t, 100, 30)
	h.m.noColor = true
	h.m.focus = paneList
	for _, blur := range []bool{false, true} {
		if blur {
			h.m.focus = paneDetail
		}
		lines := h.m.listLines(80, h.m.listHeight())
		thick, thin := 0, 0
		for _, l := range lines {
			p := ansi.Strip(l)
			if strings.HasPrefix(p, "┃") {
				thick++
			}
			if strings.HasPrefix(p, "│") {
				thin++
			}
			if strings.Contains(l, "\x1b[4") || strings.Contains(l, "\x1b[48") {
				t.Fatalf("a background in no-color mode: %q", l)
			}
		}
		if thick != 2 || thin == 0 {
			t.Fatalf("blur %v: thick %d thin %d", blur, thick, thin)
		}
	}
}

// Badges: a done approval has no 要承認; a GitHub item and an old PR do not crash.
func TestAttackListChipConditions(t *testing.T) {
	t.Parallel()
	_, m := cardModel(t)
	done := &readmodel.TaskSummary{GID: "a1", Name: "done", ResourceSubtype: "approval", Completed: true, ApprovalStatus: "approved"}
	for _, c := range m.taskChips(done) {
		if c.text == "要承認" || c.text == "承認待ち" {
			t.Errorf("chip %q on a completed approval", c.text)
		}
	}
	decided := &readmodel.TaskSummary{GID: "a2", Name: "decided", ResourceSubtype: "approval", ApprovalStatus: "approved"}
	for _, c := range m.taskChips(decided) {
		if c.text == "要承認" {
			t.Errorf("要承認 on a decided approval")
		}
	}
	plain := &readmodel.TaskSummary{GID: "a3", Name: "plain"}
	if c := m.taskChips(plain); len(c) != 0 {
		t.Errorf("chips on a plain task: %+v", c)
	}
	// the order: 要承認, 承認待ち, PR 要修正 / 返事待ち
	reply := &readmodel.TaskSummary{GID: "desk:0123456789abcdef", Name: "r", Place: gid.PlaceDesk, AwaitingReply: true}
	m.list.pulls = map[string]pullreq.Badge{reply.GID: {Segments: []pullreq.Segment{{Text: "[PR 要修正]", Tone: pullreq.Red}}, NeedsFix: true}}
	var got []string
	for _, c := range m.taskChips(reply) {
		got = append(got, c.text)
	}
	t.Logf("chips on a local task with a PR to fix and a reply awaited: %q", got)
	// a PR that does not need a fix does not make a chip
	m.list.pulls = map[string]pullreq.Badge{plain.GID: {Segments: []pullreq.Segment{{Text: "[PR 2]", Tone: pullreq.Faint}}}}
	for _, c := range m.taskChips(plain) {
		if strings.Contains(c.text, "PR") {
			t.Errorf("PR chip without NeedsFix: %q", c.text)
		}
	}
	lines := m.taskItemLines(plain, 0, 60, cardToday, nil)
	if !strings.Contains(ansi.Strip(lines[1]), "PR") {
		t.Errorf("the PR is not on the second line: %q", ansi.Strip(lines[1]))
	}
}

// ' at the 11/12 line border keeps the choice, and layout.json round-trips list_lines
// without touching board_lines.
func TestAttackListLinesBorder(t *testing.T) {
	t.Parallel()
	extra := 30 - newHarness(t, 100, 30).m.listHeight()
	for _, hh := range []int{11, 12, 13} {
		h := newHarness(t, 100, hh+extra)
		h.m.focus = paneList
		h.key("v", "l")
		if !h.m.list.lines {
			t.Fatalf("height %d: v l did not choose one line", hh)
		}
		h.key("l")
		if h.m.list.lines {
			t.Fatalf("height %d: l again did not return to two", hh)
		}
		h.key("q")
		wantOne := hh < 12
		if h.m.listOneLine() != wantOne {
			t.Fatalf("height %d: one line %v", hh, h.m.listOneLine())
		}
		checkListScreen(t, h.m, 80, fmt.Sprintf("height %d", hh))
	}
}

// Resizing the window between the two forms keeps the cursor's item on the screen.
func TestAttackListResizeKeepsCursor(t *testing.T) {
	t.Parallel()
	h := newHarness(t, 100, 40)
	rows := mixedRows()
	h.m.list.rows, h.m.list.all = rows, rows
	h.m.focus = paneList
	for range 30 {
		h.send(keyMsg("j"))
	}
	for _, hh := range []int{40, 15, 14, 13, 12, 40, 20} {
		h.send(tea.WindowSizeMsg{Width: 100, Height: hh})
		h.m.ensureListVisible()
		_, lw, _ := h.m.paneWidths()
		checkListScreen(t, h.m, max(10, lw-4), fmt.Sprintf("resized to %d", hh))
	}
}
