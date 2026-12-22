package tui

import (
	tea "charm.land/bubbletea/v2"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/amasok/asagao/internal/domain/desk"
	"github.com/amasok/asagao/internal/domain/outbox"
	"github.com/amasok/asagao/internal/readmodel"
)

// Issue #244, attack side: the nine overlays, the board's rows, the chooser, the space menu.

// paneBodyRows is the number of lines a pane draws inside its border below its title: the
// lines "seen" there.
func paneBodyRows(screen string) int {
	n := 0
	for _, l := range strings.Split(screen, "\n") {
		if strings.HasPrefix(l, "│") {
			n++
		}
	}
	return n - 1
}

type pageOverlay struct {
	name    string
	half    int // how far ctrl+d / pgdown moved before (0: the same as ctrl+f's own rule, not checked)
	tail    int // lines the pane draws below the scrolling body (the approval screen)
	space   int // how far space moves (0: space is not the paging key there)
	setup   func(t *testing.T) *harness
	offset  func(h *harness) *int
	spaceOK bool
}

func longLines(n int) []string {
	out := make([]string, n)
	for i := range out {
		out[i] = fmt.Sprintf("行 %03d", i)
	}
	return out
}

func longText(n int) string { return strings.Join(longLines(n), "\n\n") }

func pageOverlays() []pageOverlay {
	return []pageOverlay{
		{name: "pulls", half: 10, space: 10,
			setup: func(t *testing.T) *harness {
				h := newHarness(t, 100, 24)
				h.m.pullView.title, h.m.pullView.lines = "PR", longLines(300)
				h.m.openOverlay(overlayPullReviews)
				return h
			},
			offset: func(h *harness) *int { return &h.m.pullView.offset }},
		{name: "ask", half: 10, space: 10,
			setup: func(t *testing.T) *harness {
				h := newHarness(t, 100, 24)
				h.m.askView = askScreen{phase: askAnswered, target: askTarget{task: "t1", taskName: "t"}, question: "q",
					turns: []askTurn{{seq: 1, question: "q", answer: longText(300)}}}
				h.m.openOverlay(overlayAsk)
				return h
			},
			offset: func(h *harness) *int { return &h.m.askView.offset }},
		{name: "overview", half: 10,
			setup: func(t *testing.T) *harness {
				h := projectHarness(t, fixtureStore(t), nil)
				h.menu("O")
				if !h.m.showing(overlayOverview) {
					t.Fatal("O did not open the overview")
				}
				h.m.overviewView.data = &readmodel.ProjectOverview{GID: h.m.currentProject(), Name: "p", Notes: longText(300), BriefState: readmodel.BriefNone}
				return h
			},
			offset: func(h *harness) *int { return &h.m.overviewView.offset }},
		{name: "statuses", half: 10,
			setup: func(t *testing.T) *harness {
				h := projectHarness(t, fixtureStore(t), nil)
				h.menu("U")
				if !h.m.showing(overlayStatuses) {
					t.Fatal("U did not open the statuses")
				}
				var ups []readmodel.StatusUpdateView
				for i := range 100 {
					ups = append(ups, readmodel.StatusUpdateView{GID: fmt.Sprint(i), StatusType: "on_track", Title: fmt.Sprint("t", i), Text: fmt.Sprintf("行 %03d", i), Author: "a", CreatedAt: "2026-12-01T00:00:00Z"})
				}
				h.m.statusView.updates = ups
				return h
			},
			offset: func(h *harness) *int { return &h.m.statusView.offset }},
		{name: "outbox",
			half: -1, // outboxHeight/2
			setup: func(t *testing.T) *harness {
				h := newHarness(t, 100, 24)
				h.key("!")
				if !h.m.showing(overlayWaiting) {
					t.Fatal("! did not open the outbox")
				}
				h.m.apv.items, h.m.apv.section = nil, sectionUnsent
				var ops []outbox.Op
				for i := range 200 {
					ops = append(ops, outbox.Op{ID: int64(i + 1), Kind: outbox.KindAddComment, TaskGID: "t1", TaskName: "t", State: outbox.StatePending, Payload: map[string]any{"text": fmt.Sprint("c", i)}})
				}
				h.m.outboxView.ops, h.m.outboxView.cursor = ops, 0
				return h
			},
			offset: func(h *harness) *int { return &h.m.outboxView.top }},
		{name: "approvals", // (not split: a terminal under 20 lines high, approvalsplit.go)
			half: -1,
			setup: func(t *testing.T) *harness {
				h := newHarness(t, 100, 19)
				h.key("!")
				var items []readmodel.ApprovalItem
				for i := range 200 {
					items = append(items, readmodel.ApprovalItem{ID: fmt.Sprintf("apv_%020d", i), Summary: "s", CreatedBy: "mcp:x", CreatedAt: "2026-12-01T00:00:00Z", State: "awaiting", Sealed: true})
				}
				h.m.apv.items, h.m.apv.section, h.m.apv.cursor = items, sectionApprovals, 0
				return h
			},
			offset: func(h *harness) *int { return &h.m.outboxView.top }},
		{name: "approval screen", half: -2, tail: 2, space: -1,
			setup: func(t *testing.T) *harness {
				h := newHarness(t, 100, 24)
				h.key("!")
				h.m.apv.screen = &approvalView{id: "apv_abcdefghijklmnopqrst", err: errors.New(strings.Join(longLines(300), " "))}
				return h
			},
			offset: func(h *harness) *int { return &h.m.apv.screen.top }},
		{name: "anchor", half: -3, tail: 1, // (height-3)/2; the line of the tabs
			setup: func(t *testing.T) *harness {
				h := newHarness(t, 100, 24)
				h.run(h.m.openAnchor("t1", "t"))
				h.m.anchorView = anchorScreen{gid: "t1", name: "t", loaded: true, found: true, full: "c1",
					data: readmodel.DeskAnchored{TaskGID: "t1", Comments: []readmodel.DeskCommentRow{{GID: "c1", TaskGID: "t1", TextMD: longText(200), CreatedBy: "mcp:x", CreatedAt: "2026-12-01T00:00:00Z"}}, CommentsTotal: 1}}
				return h
			},
			offset: func(h *harness) *int { return &h.m.anchorView.off }},
	}
}

// ctrl+d / pgdown move as before, ctrl+f moves the lines the pane draws, and one ctrl+b
// after ctrl+f past the end (and a redraw) comes back before the end.
func TestPageKeysOverlayTable(t *testing.T) {
	t.Parallel()
	for _, o := range pageOverlays() {
		t.Run(o.name, func(t *testing.T) {
			t.Parallel()
			h := o.setup(t)
			off := o.offset(h)
			scr := h.screen()
			seen := paneBodyRows(scr) - o.tail
			if seen < 3 {
				t.Fatalf("the pane draws %d lines:\n%s", seen, scr)
			}
			half := o.half
			switch half {
			case -1:
				half = max(1, h.m.outboxHeight()/2)
			case -2:
				half = max(1, h.m.approvalBodyHeight()/2)
			case -3:
				half = (h.m.height - 3) / 2
			}
			for _, k := range []string{"ctrl+d", "pgdown"} {
				*off = 0
				h.send(keyMsg(k))
				if *off != half {
					t.Errorf("%s: moved %d, want %d", k, *off, half)
				}
			}
			*off = 0
			h.send(keyMsg("ctrl+f"))
			if *off != seen {
				t.Errorf("ctrl+f moved %d, but the pane draws %d lines", *off, seen)
			}
			// a page later the first line drawn follows the last one drawn before
			if got := paneBodyRows(h.screen()) - o.tail; got != seen {
				t.Errorf("after ctrl+f the pane draws %d lines, want %d", got, seen)
			}
			h.send(keyMsg("ctrl+b"))
			if *off != 0 {
				t.Errorf("ctrl+b back: offset %d", *off)
			}
			h.send(keyMsg("ctrl+u"))
			if *off != 0 {
				t.Errorf("ctrl+u at the top: offset %d", *off)
			}
			// past the end
			for range 100 {
				h.send(keyMsg("ctrl+f"))
			}
			h.screen()
			end := *off
			if end <= 0 {
				t.Fatalf("offset %d at the end", end)
			}
			h.send(keyMsg("ctrl+b"))
			if *off >= end {
				t.Errorf("one ctrl+b after the end: offset %d (end %d)", *off, end)
			}
		})
	}
}

// space is still the paging key where it was (the ask, the pull request reviews, an
// approval's screen), and does what it did.
func TestPageKeysSpaceUnchanged(t *testing.T) {
	t.Parallel()
	for _, o := range pageOverlays() {
		if o.space == 0 {
			continue
		}
		t.Run(o.name, func(t *testing.T) {
			t.Parallel()
			h := o.setup(t)
			off := o.offset(h)
			h.screen()
			want := o.space
			if want < 0 {
				want = max(1, h.m.approvalBodyHeight()/2)
			}
			h.space()
			if *off != want {
				t.Errorf("space moved %d, want %d", *off, want)
			}
			if h.m.overlay == overlayMenu {
				t.Error("space opened the menu")
			}
		})
	}
}

// Goals: the cursor moves 10 on ctrl+d, a page on ctrl+f, and the selected row is drawn.
func TestPageKeysGoals(t *testing.T) {
	t.Parallel()
	h := goalsHarness(t, goalsStore(t), nil)
	h.key(" ", "Q")
	if !h.m.showing(overlayGoals) {
		t.Fatal("Q did not open the goals")
	}
	var goals []readmodel.GoalView
	for i := range 100 {
		goals = append(goals, readmodel.GoalView{GID: fmt.Sprint("g", i), Name: fmt.Sprintf("目標 %03d", i)})
	}
	h.m.goals.list = &readmodel.GoalList{Goals: goals}
	h.m.goals.cursor = 0
	for _, k := range []string{"ctrl+d", "pgdown"} {
		h.m.goals.cursor = 0
		h.send(keyMsg(k))
		if h.m.goals.cursor != 10 {
			t.Errorf("%s: cursor %d, want 10", k, h.m.goals.cursor)
		}
	}
	h.m.goals.cursor = 0
	h.send(keyMsg("ctrl+f"))
	if want := h.m.overlayHeight(); h.m.goals.cursor != want {
		t.Errorf("ctrl+f: cursor %d, want %d", h.m.goals.cursor, want)
	}
	if s := h.screen(); !strings.Contains(s, fmt.Sprintf("目標 %03d", h.m.goals.cursor)) {
		t.Errorf("the selected goal is not drawn:\n%s", s)
	}
	for range 20 {
		h.send(keyMsg("ctrl+f"))
	}
	if h.m.goals.cursor != 99 {
		t.Errorf("ctrl+f past the end: %d", h.m.goals.cursor)
	}
	h.send(keyMsg("ctrl+b"))
	if h.m.goals.cursor != 99-h.m.overlayHeight() {
		t.Errorf("ctrl+b: %d", h.m.goals.cursor)
	}
	for range 20 {
		h.send(keyMsg("ctrl+b"))
	}
	if h.m.goals.cursor != 0 {
		t.Errorf("ctrl+b past the top: %d", h.m.goals.cursor)
	}
}

// The board: the cards a column draws are boardRows, with a local project's line and
// without it, and on screens of several heights.
func TestPageKeysBoardRowsMatchDrawing(t *testing.T) {
	t.Parallel()
	count := func(s string) int { return strings.Count(s, "たくさん") }
	for _, local := range []bool{false, true} {
		for _, height := range []int{12, 16, 20, 30} {
			t.Run(fmt.Sprint("local=", local, " h=", height), func(t *testing.T) {
				t.Parallel()
				var h *harness
				if local {
					st := fixtureStore(t)
					ai := newDeskWriter(t, st, "mcp:x", testNow)
					memo := ai.project("作業メモ")
					for i := range 40 {
						ai.task(desk.NewTask{ProjectGID: memo, Name: fmt.Sprintf("たくさん %02d", i)})
					}
					h = deskHarness(t, st, 120, height)
					h.openDeskProject("作業メモ")
					if h.m.deskPaneTitle() == "" {
						t.Fatal("not a local project")
					}
				} else {
					h = projectHarness(t, manyTasksStore(t, 40), nil)
					h.send(tea.WindowSizeMsg{Width: 120, Height: height})
				}
				h.m.board.lines = true // counts lines (cards: TestCardPageKeys)
				h.key("v")
				if !h.m.boardActive() {
					t.Fatal("no board")
				}
				if !local {
					h.key("l")
				}
				cols := h.m.boardColumns()
				h.m.board.row = 0
				for i, c := range cols {
					if len(c.tasks) >= 30 {
						h.m.board.col = i
					}
				}
				before := 0 // cards above the first marked one
				if !local {
					before = 2
				}
				s := h.screen()
				if got, want := count(s), h.m.boardRows()-before; got != want {
					t.Errorf("the column draws %d cards, boardRows is %d:\n%s", got, want, s)
				}
				page := h.m.boardRows()
				h.send(keyMsg("ctrl+f"))
				if h.m.board.row != page {
					t.Errorf("ctrl+f: row %d, want %d", h.m.board.row, page)
				}
				if sel := h.m.boardSelected(); sel == nil || !strings.Contains(h.screen(), sel.Name) {
					t.Errorf("the selected card is not drawn:\n%s", h.screen())
				}
			})
		}
	}
}

// In the chooser, whatever the width and height make of its wrapped body, the selected
// item is drawn after each ctrl+f / ctrl+b, and the page is not more than the items drawn.
func TestPageKeysPickerSelectedDrawn(t *testing.T) {
	t.Parallel()
	for _, w := range []int{30, 45, 60, 100} {
		for _, hh := range []int{12, 16, 24} {
			t.Run(fmt.Sprint(w, "x", hh), func(t *testing.T) {
				t.Parallel()
				h := newHarness(t, w, hh)
				var items []pickerItem
				for i := range 60 {
					items = append(items, pickerItem{label: fmt.Sprintf("項目%02d", i), value: fmt.Sprint(i)})
				}
				h.m.picker = &picker{kind: pickDesk, desk: &deskChoice{kind: deskChoiceDelete}, title: "選ぶ",
					body: []string{strings.Repeat("長い説明 ", 25)}, items: items}
				keys := []string{"ctrl+f", "ctrl+f", "ctrl+d", "ctrl+f", "ctrl+b", "ctrl+u", "ctrl+b", "ctrl+f", "pgdown", "pgup"}
				for _, k := range keys {
					h.send(keyMsg(k))
					p := h.m.picker
					if want := fmt.Sprintf("項目%02d", p.cursor); !strings.Contains(h.screen(), want) {
						t.Fatalf("after %s the selected %s is not drawn:\n%s", k, want, h.screen())
					}
				}
			})
		}
	}
}

// enter and space still choose in the chooser, also after paging.
func TestPageKeysPickerStillChooses(t *testing.T) {
	t.Parallel()
	for _, k := range []string{"enter", "space"} {
		t.Run(k, func(t *testing.T) {
			t.Parallel()
			h := projectHarness(t, fixtureStore(t), nil)
			h.key("|")
			if h.m.picker == nil || h.m.picker.kind != pickGroupBy {
				t.Fatal("| did not open the chooser")
			}
			h.send(keyMsg("ctrl+f"))
			h.send(keyMsg("ctrl+b"))
			if h.m.picker == nil {
				t.Fatal("a paging key closed the chooser")
			}
			h.m.picker.cursor = nextChoosable(h.m.picker.items, 0, 1)
			if k == "space" {
				h.space()
			} else {
				h.send(keyMsg(k))
			}
			// enter chooses (and goes on to the second axis, #241); space does nothing in a
			// single-choice chooser (as before: it toggles only in the multi-select ones)
			chose := h.m.picker == nil || h.m.picker.kind != pickGroupBy
			if chose != (k == "enter") {
				t.Errorf("%s: chose = %v", k, chose)
			}
		})
	}
}

// The space menu turns its pages with ctrl+f / ctrl+b and stays open.
func TestPageKeysMenuCtrlF(t *testing.T) {
	t.Parallel()
	h := newHarness(t, 80, 12)
	h.space()
	if !h.m.showing(overlayMenu) {
		t.Fatal("space did not open the menu")
	}
	if _, _, n, _ := h.m.currentMenuPage(); n < 2 {
		t.Skip("the menu is one page here")
	}
	h.send(keyMsg("ctrl+f"))
	if !h.m.showing(overlayMenu) || h.m.menuPage != 1 {
		t.Fatalf("ctrl+f: open %v, page %d", h.m.showing(overlayMenu), h.m.menuPage)
	}
	h.send(keyMsg("ctrl+b"))
	if !h.m.showing(overlayMenu) || h.m.menuPage != 0 {
		t.Fatalf("ctrl+b: open %v, page %d", h.m.showing(overlayMenu), h.m.menuPage)
	}
}
