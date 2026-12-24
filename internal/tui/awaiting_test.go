package tui

import (
	"context"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/amasok/asagao/internal/domain/desk"
)

// Issue #282 in the TUI (design.md 4 章, 8 章 の 7): the local conversations awaiting the
// user's reply, on the rows, in the header's count, in the tab 返事待ち (!) and in the detail.

// awaitingHarness has a local-only task the agent asked about 2 minutes ago ("API の移行
// 案"), one it only made ("手順", no comment), and the thread of Asana task t1 the agent
// asked on 10 minutes ago (anchoredHarness's comment, moved back).
func awaitingHarness(t *testing.T, w int) (*harness, *deskWriter, string) {
	t.Helper()
	st := fixtureStore(t)
	ctx := context.Background()
	ai := newDeskWriter(t, st, "mcp:claude-code", testNow.Add(-time.Hour))
	if _, err := ai.d.AddComment(ctx, "t1", "遅延の閾値を 200px にしてよいですか?"); err != nil {
		t.Fatal(err)
	}
	memo := ai.project("作業メモ")
	asked := ai.task(desk.NewTask{ProjectGID: memo, Name: "API の移行案"})
	ai.task(desk.NewTask{ProjectGID: memo, Name: "手順"})
	ai.now = testNow.Add(-2 * time.Minute) // (a comment at the task's own time counts as copied)
	if _, err := ai.d.AddComment(ctx, asked, "移行は 2 段に分けますか?\nそれとも 1 回で"); err != nil {
		t.Fatal(err)
	}
	return deskHarness(t, st, w, 40), ai, asked
}

func screenRow(t *testing.T, s, name string) string {
	t.Helper()
	for _, l := range strings.Split(s, "\n") {
		if strings.Contains(l, name) {
			return l
		}
	}
	t.Fatalf("no row %q:\n%s", name, s)
	return ""
}

func TestAwaitingRowMarks(t *testing.T) {
	h, _, asked := awaitingHarness(t, 140)
	h.openDeskProject("作業メモ")
	today := testNow.Format(time.DateOnly)
	tk := listTask(h, asked)
	// The chip 返事待ち instead of ? (Issue #290 design.md 1.2): one line and two, with the
	// columns or not, on the screen.
	reply := "返事待ち"
	if line := ansi.Strip(h.m.taskLine(tk, 0, 120, today)); !strings.Contains(line, reply) || strings.Contains(line, "?") {
		t.Errorf("a local-only task awaiting a reply has the chip: %q", line)
	}
	if line := ansi.Strip(h.m.taskLine(listTask(h, h.taskGIDNamed("手順")), 0, 120, today)); strings.Contains(line, reply) {
		t.Errorf("a task without a question is not marked: %q", line)
	}
	if l := screenRow(t, h.screen(), "☐ API の移行案"); !strings.Contains(l, reply) || strings.Contains(l, "?") {
		t.Errorf("on the screen, the chip: %q", l)
	}
	cols := &listCols{items: []string{"due"}, widths: []int{7}, width: 9}
	if line := ansi.Strip(h.m.taskLineCols(tk, 0, 120, today, cols)); !strings.Contains(line, reply) {
		t.Errorf("with the columns, the chip: %q", line)
	}
	if lines := h.m.taskItemLines(tk, 0, 120, today, nil); !strings.Contains(ansi.Strip(lines[0]), reply) {
		t.Errorf("two lines: the chip on the first: %q", lines)
	}
	// Narrow: the chip goes after the name in words when the name would keep too little.
	if line := ansi.Strip(h.m.taskLine(tk, 0, 30, today)); !strings.Contains(line, "API の移行案") {
		t.Errorf("narrow: %q", line)
	}

	// An Asana task whose thread awaits: the same chip, after what hangs on it.
	h2, _ := anchoredHarness(t)
	if s := norm(itemOf(t, h2.screen(), "☐ ソファを買う")); !strings.Contains(s, "ソファを買う ⌂ 1/2 返事待ち") || !strings.Contains(s, "新居プロジェクト") {
		t.Errorf("the row of t1 lacks the chip:\n%s", h2.screen())
	}
}

// taskGIDNamed is the gid of the task of the list named name.
func (h *harness) taskGIDNamed(name string) string {
	h.t.Helper()
	for _, r := range h.m.list.all {
		if r.task != nil && r.task.Name == name {
			return r.task.GID
		}
	}
	h.t.Fatalf("no task %q", name)
	return ""
}

func TestAwaitingTab(t *testing.T) {
	h, _, asked := awaitingHarness(t, 160)
	if n := h.awaitingCount(); n != 2 {
		t.Fatalf("the header counts %d:\n%s", n, h.screen())
	}
	h.openTab(sectionReplies)
	s := norm(h.screen())
	for _, want := range []string{"[返事待ち 2]", "API の移行案", "AI claude", "⌂ 作業メモ", "│ 移行は 2 段に分けますか? それとも 1 回で",
		"ソファを買う", "新居プロジェクト の ⌂ 会話", "│ 遅延の閾値を 200px に"} {
		if !strings.Contains(s, want) {
			t.Errorf("返事待ち lacks %q:\n%s", want, h.screen())
		}
	}
	if strings.Index(s, "API の移行案") < strings.Index(s, "ソファを買う") {
		t.Errorf("the oldest question first:\n%s", h.screen())
	}
	// enter: the ⌂ tab of the Asana task; the local-only task's own conversation.
	h.openReply("t1")
	h.key("enter")
	if !h.m.localFocused() || h.m.anchorView.gid != "t1" || !strings.Contains(h.screen(), "返事待ち") {
		t.Fatalf("enter on a thread opens its ⌂ tab, which says that it awaits a reply:\n%s", h.screen())
	}
	h.key("esc")
	h.openReply(asked)
	h.key("enter")
	h.showTab(tabTalk)
	if got := h.m.detailGID(); got != asked || !strings.Contains(h.screen(), "返事待ち") {
		t.Errorf("enter on a local-only task opens its detail (%q):\n%s", got, h.screen())
	}
}

// The user's reply takes the task off the list and the count, the cursor staying in place;
// with none left the header says nothing waits, and the tab stays at 0.
func TestAwaitingReplyTakesItOff(t *testing.T) {
	st := fixtureStore(t)
	ctx := context.Background()
	ai := newDeskWriter(t, st, "mcp:claude-code", testNow.Add(-time.Hour))
	if _, err := ai.d.AddComment(ctx, "t1", "閾値は?"); err != nil {
		t.Fatal(err)
	}
	memo := ai.project("作業メモ")
	asked := ai.task(desk.NewTask{ProjectGID: memo, Name: "API の移行案"})
	ai.now = testNow.Add(-2 * time.Minute)
	if _, err := ai.d.AddComment(ctx, asked, "分けますか?"); err != nil {
		t.Fatal(err)
	}
	h := deskHarness(t, st, 160, 40)
	h.openTab(sectionReplies)
	if g := h.m.waitingGID(); g != "t1" {
		t.Fatalf("the first row is the oldest question: %q", g)
	}
	me := newDeskWriter(t, st, desk.ByTUI, testNow)
	if _, err := me.d.AddComment(ctx, "t1", "200px で"); err != nil {
		t.Fatal(err)
	}
	h.tick()
	h.run(h.m.reloadShown()) // (an open tab is read again after what is done in the TUI)
	if g := h.m.waitingGID(); g != asked {
		t.Errorf("the cursor goes to the next row: %q\n%s", g, h.screen())
	}
	h.key("esc")
	if n := h.awaitingCount(); n != 1 {
		t.Errorf("the count goes down: %d", n)
	}
	if _, err := me.d.AddComment(ctx, asked, "2 段で"); err != nil {
		t.Fatal(err)
	}
	h.tick()
	if n := h.awaitingCount(); n != 0 {
		t.Errorf("none left: %d", n)
	}
	h.openTab(sectionReplies)
	if s := norm(h.screen()); !strings.Contains(s, "[返事待ち 0]") || strings.Contains(s, "ソファを買う") {
		t.Errorf("none left:\n%s", s)
	}
}

// The detail of an Asana task whose thread awaits says so in its ⌂ tab.
func TestAwaitingThreadDetailHeading(t *testing.T) {
	h, _ := anchoredHarness(t)
	h.selectTaskNamed("ソファを買う")
	h.send(tea.WindowSizeMsg{Width: 160, Height: 70})
	h.openLocal()
	if s := norm(h.screen()); !strings.Contains(s, "AI claude 09:58 返事待ち") || !strings.Contains(h.footer(), "c 返事を書く") {
		t.Errorf("the detail's local thread says it awaits a reply:\n%s", s)
	}
}
