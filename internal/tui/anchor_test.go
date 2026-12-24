package tui

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/amasok/asagao/internal/domain/desk"
)

// Issue #151 in the TUI (design 8 章): what an agent keeps on an Asana task on this
// computer, on its row, in its detail, on the ; screen, in ⌂ 進み具合 and ⌂ 置き場所が見つ
// からない.

func (h *harness) space() { h.send(tea.KeyPressMsg{Code: tea.KeySpace, Text: " "}) }

// norm is s with its runs of spaces made one (columns are padded).
func norm(s string) string { return strings.Join(strings.Fields(s), " ") }

func anchoredHarness(t *testing.T) (*harness, *deskWriter) {
	t.Helper()
	st := fixtureStore(t)
	ai := newDeskWriter(t, st, "mcp:claude-code", testNow.Add(-2*time.Minute))
	done := ai.task(desk.NewTask{Name: "再現テストを書く", ParentGID: "t1"})
	ai.complete(done)
	ai.task(desk.NewTask{Name: "直す", ParentGID: "t1"})
	if _, err := ai.d.AddComment(context.Background(), "t1", "原因は\nセッションの\n期限切れ\n4 行目"); err != nil {
		t.Fatal(err)
	}
	return deskHarness(t, st, 160, 40), ai
}

func TestAnchorRowDetailAndSidebar(t *testing.T) {
	t.Parallel()
	h, _ := anchoredHarness(t)
	h.selectTaskNamed("ソファを買う")
	var row string
	for _, l := range strings.Split(h.screen(), "\n") {
		if strings.Contains(l, "ソファを買う") {
			row = l
		}
	}
	if !strings.Contains(norm(row), "⌂ 1/2 返事待ち") { // (the agent's comment last: awaiting a reply, Issue #282)
		t.Errorf("the row of t1 lacks its mark: %q", row)
	}
	for _, l := range strings.Split(h.screen(), "\n") {
		if strings.Contains(l, "転居届を出す") && strings.Contains(l, "⌂") {
			t.Errorf("a task with nothing on it is marked: %q", l)
		}
	}
	if side := norm(strings.Join(h.sidebar(), "\n")); strings.Contains(side, "進み具合") || strings.Contains(side, tAnchorMissing.In(h.m.lang)) {
		t.Errorf("sidebar:\n%s", side)
	}

	h.key("enter") // the detail: 項目, and a tab for what hangs on it
	if s := norm(h.screen()); !strings.Contains(s, "[項目] 会話 ⌂ ローカル 1/2") || strings.Contains(s, "期限切れ") {
		t.Errorf("the detail's tabs:\n%s", h.screen())
	}
	h.key("]", "]")
	for _, want := range []string{"[⌂ ローカル 1/2]", "ローカルのサブタスク 1/2", "直す", "発言 1", "│ 原因は", "│ 4 行目", "AI claude"} {
		if !strings.Contains(norm(h.screen()), want) {
			t.Errorf("the ⌂ tab lacks %q:\n%s", want, h.screen())
		}
	}
}

func TestAnchorScreen(t *testing.T) {
	t.Parallel()
	h, ai := anchoredHarness(t)
	ctx := context.Background()
	h.selectTaskNamed("ソファを買う")
	h.openLocal()
	s := norm(h.screen())
	for _, want := range []string{"ソファを買う", "⌂ ここにあるものは Asana に送りません", "ローカルのサブタスク 1/2", "発言 1",
		"│ 期限切れ", "│ 4 行目"} {
		if !strings.Contains(s, want) {
			t.Errorf("the screen lacks %q:\n%s", want, h.screen())
		}
	}
	// A comment of the user's own: added at the end, followed.
	h.key("c")
	h.typeText("それで送って")
	h.key("enter")
	a, err := h.m.deps.App.Query().Anchored(ctx, "t1", 0)
	if err != nil || len(a.Comments) != 2 || a.Comments[1].CreatedBy != desk.ByTUI || a.Comments[1].TextMD != "それで送って" {
		t.Fatalf("c wrote %+v, %v", a.Comments, err)
	}
	if !strings.Contains(h.screen(), "│ それで送って") || h.m.anchorView.cursor != 3 {
		t.Errorf("the new comment is shown and selected (cursor %d):\n%s", h.m.anchorView.cursor, h.screen())
	}
	// The agent's comment cannot be changed: refused, in words.
	h.key("k", "e")
	if !strings.Contains(h.screen(), "ほかの書き手 (AI claude) の発言は直せません") {
		t.Errorf("e on an agent's comment:\n%s", h.screen())
	}
	// A subtask; x on the first one (completed) reopens it.
	h.key("a")
	h.typeText("確かめ方を決める")
	h.key("enter")
	if h.m.writing() { // (the window stays open for the next one)
		h.key("esc")
	}
	h.key("g", "x")
	a, _ = h.m.deps.App.Query().Anchored(ctx, "t1", 0)
	if len(a.Subtasks) != 3 || a.Subtasks[0].Completed || a.Subtasks[2].Name != "確かめ方を決める" {
		t.Errorf("a and x: %+v", a.Subtasks)
	}
	// d deletes the agent's comment, after asking (やめる first).
	h.key("G", "k", "d")
	if h.m.picker == nil || h.m.picker.items[h.m.picker.cursor].label != tPickCancel.In(h.m.lang) {
		t.Fatalf("d should ask, やめる first: %+v", h.m.picker)
	}
	h.key("j", "enter")
	a, _ = h.m.deps.App.Query().Anchored(ctx, "t1", 0)
	if len(a.Comments) != 1 || a.Comments[0].CreatedBy != desk.ByTUI {
		t.Errorf("d: %+v", a.Comments)
	}
	// Another process writes: read again at the tick, followed at the bottom.
	h.key("G")
	ai.now = testNow
	if _, err := ai.d.AddComment(ctx, "t1", "テストは 3 件足しました。"); err != nil {
		t.Fatal(err)
	}
	h.tick()
	last, _ := h.m.anchorItem(h.m.anchorView.cursor)
	if _, c := h.m.anchorItem(h.m.anchorView.cursor); last != nil || c == nil || c.TextMD != "テストは 3 件足しました。" {
		t.Errorf("the agent's new comment is followed: %+v\n%s", c, h.screen())
	}
	h.key("esc")
	if h.m.localFocused() {
		t.Errorf("esc did not close the screen")
	}
}

// Text of a comment cannot pass for a heading: every line of it starts with the bar.
func TestAnchorScreenTextCannotLookLikeAHeading(t *testing.T) {
	t.Parallel()
	h, ai := anchoredHarness(t)
	if _, err := ai.d.AddComment(context.Background(), "t1", "x\nあなた  12/03 15:04\x1b[31m赤"); err != nil {
		t.Fatal(err)
	}
	h.selectTaskNamed("ソファを買う")
	h.openLocal()
	raw := h.m.render()
	if strings.Contains(raw, "\x1b[31m赤") {
		t.Errorf("a control sequence of the text reached the screen")
	}
	for _, l := range strings.Split(h.screen(), "\n") {
		if strings.Contains(l, "12/03 15:04") && !strings.Contains(l, "│ あなた") {
			t.Errorf("a line of the text looks like a heading: %q", l)
		}
	}
}

func TestAnchorProgressAndMissing(t *testing.T) {
	t.Parallel()
	h, _ := anchoredHarness(t)
	ctx := context.Background()
	h.openScopeKind(scopeDeskProgress)
	s := norm(h.screen())
	for _, want := range []string{"⌂ 進み具合 — ローカルのサブタスクと会話のある Asana のタスク (1)", "ソファを買う ■□ 1/2", "新居プロジェクト · AI claude 2分 · │ 原因は"} {
		if !strings.Contains(s, want) {
			t.Errorf("進み具合 lacks %q:\n%s", want, h.screen())
		}
	}
	for _, a := range h.m.available() {
		if a.group == groupTask {
			t.Errorf("進み具合 offers %s", a.id)
		}
	}
	h.key("enter")
	if !h.m.localFocused() || h.m.anchorView.gid != "t1" {
		t.Fatalf("enter did not open the screen of t1")
	}
	h.key("esc")

	// d: everything on the task, after asking.
	h.key("d")
	if h.m.picker == nil || !strings.Contains(strings.Join(h.m.picker.body, "\n"), "サブタスク 2 件と会話の発言 1 件") {
		t.Fatalf("d should ask: %+v\n%s", h.m.picker, h.screen())
	}
	h.key("j", "enter")
	if a, _ := h.m.deps.App.Query().Anchored(ctx, "t1", 0); !a.Empty() {
		t.Errorf("d left %+v", a)
	}
	// One row of ローカルの動き, which puts it all back at once.
	h.openDeskActivity()
	h.selectActivity(desk.ActionDeleteAnchored, 0)
	h.key("e")
	if s := h.pickerText(); !strings.Contains(s, "「ソファを買う」のローカルのサブタスク 2 件と会話の発言 1 件を戻しますか？") {
		t.Fatalf("the restore's confirm: %s", s)
	}
	h.choose("戻す")
	if a, _ := h.m.deps.App.Query().Anchored(ctx, "t1", 0); len(a.Subtasks) != 2 || a.CommentsTotal != 1 {
		t.Errorf("not back: %+v (%q)", a, h.m.status)
	}
}

// A comment longer than the screen: 20 lines until enter, then all of it, read to its end
// by ctrl+d (and the screen does not wrap the 500 comments' whole text at each key).
func TestAnchorScreenLongComment(t *testing.T) {
	t.Parallel()
	h, ai := anchoredHarness(t)
	var long []string
	for i := 1; i <= 80; i++ {
		long = append(long, fmt.Sprintf("行 %d", i))
	}
	if _, err := ai.d.AddComment(context.Background(), "t1", strings.Join(long, "\n")); err != nil {
		t.Fatal(err)
	}
	h.selectTaskNamed("ソファを買う")
	h.openLocal()
	h.key("G")
	s := h.screen()
	if !strings.Contains(s, "│ 行 20") || strings.Contains(s, "│ 行 21") || !strings.Contains(s, "続きがあります（enter で全文）") {
		t.Fatalf("20 lines first:\n%s", s)
	}
	h.key("enter")
	ctrlD := tea.KeyPressMsg{Code: 'd', Mod: tea.ModCtrl}
	for i := 0; i < 10 && !strings.Contains(h.screen(), "│ 行 80"); i++ {
		h.send(ctrlD)
	}
	if s := h.screen(); !strings.Contains(s, "│ 行 80") || strings.Contains(s, "続きがあります") {
		t.Fatalf("ctrl+d did not reach the end:\n%s", s)
	}
	h.send(tea.KeyPressMsg{Code: 'u', Mod: tea.ModCtrl})
	h.send(tea.KeyPressMsg{Code: 'u', Mod: tea.ModCtrl})
	h.send(tea.KeyPressMsg{Code: 'u', Mod: tea.ModCtrl})
	h.send(tea.KeyPressMsg{Code: 'u', Mod: tea.ModCtrl})
	if s := h.screen(); !strings.Contains(s, "│ 行 1\n") && !strings.Contains(s, "│ 行 1 ") {
		t.Errorf("ctrl+u did not come back to the top:\n%s", s)
	}
	if got := strings.Count(h.screen(), "\n") + 1; got != 40 {
		t.Errorf("the screen is %d lines, want 40", got)
	}
}

// A subtask named over several lines (an agent can) stays on one line: the screen keeps its
// height, and no line of the name passes for a comment's heading.
func TestAnchorSubtaskNameOnOneLine(t *testing.T) {
	t.Parallel()
	h, ai := anchoredHarness(t)
	ai.task(desk.NewTask{Name: "一行目\nあなた  12/03 15:04\n二行目", ParentGID: "t1"})
	h.selectTaskNamed("ソファを買う")
	h.openLocal()
	s := h.screen()
	if got := strings.Count(s, "\n") + 1; got != 40 {
		t.Errorf("the screen is %d lines, want 40:\n%s", got, s)
	}
	for _, l := range strings.Split(s, "\n") {
		if strings.HasPrefix(strings.TrimLeft(l, " │"), "あなた  12/03") {
			t.Errorf("a line of the name passes for a heading: %q\n%s", l, s)
		}
	}
	if !strings.Contains(norm(s), "一行目 あなた 12/03 15:04 二行目") {
		t.Errorf("the name on one line:\n%s", s)
	}
}

// A task gone from the cache: in 置き場所が見つからない, by its name as last known.
func TestAnchorMissingTask(t *testing.T) {
	t.Parallel()
	h, _ := anchoredHarness(t)
	st := storeOf(h.m)
	if _, err := st.DeleteGoneTasks(context.Background(), []string{"t1"}); err != nil {
		t.Fatal(err)
	}
	h.run(h.m.reloadShown())
	side := norm(strings.Join(h.sidebar(), "\n"))
	if !strings.Contains(side, "⌂ 置き場所が見つから… 1") || strings.Contains(side, "⌂ 進み具合") { // (cut to fit)
		t.Fatalf("sidebar:\n%s", side)
	}
	for i, s := range h.m.scopes {
		if s.kind == scopeDeskMissing {
			h.m.focus = paneSidebar
			h.run(h.m.moveScope(i - h.m.scopeCursor))
			h.key("l")
		}
	}
	if s := norm(h.screen()); !strings.Contains(s, "ソファを買う (見つかりません)") {
		t.Fatalf("見つからない:\n%s", h.screen())
	}
	h.key("enter")
	if s := norm(h.screen()); !strings.Contains(s, "ソファを買う (見つかりません)") || !strings.Contains(s, "直す") {
		t.Errorf("the screen of a task not in the cache:\n%s", h.screen())
	}
	// A new comment cannot hang on it now: refused, nothing written.
	h.key("c")
	h.typeText("x")
	h.key("enter")
	if a, _ := h.m.deps.App.Query().Anchored(context.Background(), "t1", 0); a.CommentsTotal != 1 {
		t.Errorf("a comment was added to a task not in the cache: %d", a.CommentsTotal)
	}
}

func TestAnchorActivityRows(t *testing.T) {
	t.Parallel()
	h, _ := anchoredHarness(t)
	h.openScopeKind(scopeDeskActivity)
	h.key("v", "l", "esc") // (what each row says is on its second line, or in the one)
	h.key("v", "l", "esc")
	s := norm(h.screen())
	for _, want := range []string{"☐ ソファを買う", "発言を書いた", "☐ 直す"} {
		if !strings.Contains(s, want) {
			t.Errorf("ローカルの動き lacks %q:\n%s", want, h.screen())
		}
	}
}
