package tui

import (
	"errors"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/amasok/asagao/internal/domain/desk"
	"github.com/amasok/asagao/internal/explain"
	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/readmodel"
	"github.com/amasok/asagao/internal/store"
)

const (
	explainParentGID = "1210500000000001"
	explainSubGID    = "1210500000000002"
)

// explainOnSubtask is the detail of ソファを買う with the cursor on its subtask サイズを測る,
// whose gid has the form of Asana's.
func explainOnSubtask(t *testing.T, f *fakeExplain) *harness {
	t.Helper()
	st := fixtureStore(t)
	addSubtasks(t, st)
	h := projectHarness(t, st, nil)
	h.m.deps.Explain = f.deps()
	h.key("enter")
	h.cursorToSubtask("t1a")
	h.m.detail.task.GID = explainParentGID
	h.m.selectedSubtask().GID = explainSubGID
	return h
}

func askedExactly(t *testing.T, f *fakeExplain, want string) {
	t.Helper()
	if got := f.asked(); len(got) != 1 || got[0] != want {
		t.Fatalf("ran for %q, want %q", got, want)
	}
}

// What the window was opened on is what p is about, whatever becomes of the subtask's place
// in the detail meanwhile.
func TestExplainAttackSubtaskIsRememberedByValue(t *testing.T) {
	t.Parallel()
	f := newFakeExplain()
	h := explainOnSubtask(t, f)
	h.key("o")
	sub := h.m.selectedSubtask()
	sub.GID, sub.Name = "1210599999999999", "ほかのもの" // (a sync put another in its place)
	if row := h.windowLine("サブタスクの説明を開く"); !strings.Contains(row, "サイズを測る") {
		t.Errorf("row %q", row)
	}
	h.pressLater("p")
	askedExactly(t, f, explainSubGID)
}

// A subtask that cannot be explained says why: the parent is not run in its place.
func TestExplainAttackRefusedSubtaskDoesNotFallBack(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		change func(s *readmodel.TaskSummary)
		why    string
	}{
		"not sent":            {func(s *readmodel.TaskSummary) { s.GID = "local:abc" }, "まだ Asana に送っていないタスクです"},
		"github gid":          {func(s *readmodel.TaskSummary) { s.GID = "gh:PVTI_x" }, "GitHub の Item には使えません"},
		"github item, digits": {func(s *readmodel.TaskSummary) { s.GitHub = &readmodel.GitHubItem{} }, "GitHub の Item には使えません"},
		"hostile gid":         {func(s *readmodel.TaskSummary) { s.GID = "--help" }, "gid の形が正しくありません"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			f := newFakeExplain()
			h := explainOnSubtask(t, f)
			c.change(h.m.selectedSubtask())
			h.key("o")
			if row := h.windowLine("サブタスクの説明を開く"); !strings.Contains(row, c.why) {
				t.Errorf("row %q wants %q:\n%s", row, c.why, h.screen())
			}
			h.key("p")
			if got := f.asked(); len(got) != 0 {
				t.Errorf("ran for %q", got)
			}
		})
	}
}

// The task's own GitHub mark refuses it, even with a gid of digits.
func TestExplainAttackGitHubMarkOnATask(t *testing.T) {
	t.Parallel()
	f := newFakeExplain()
	h := explainHarness(t, f)
	h.m.selectedTask().GitHub = &readmodel.GitHubItem{}
	h.key("o")
	if row := h.windowLine("説明を開く"); !strings.Contains(row, "GitHub の Item には使えません") {
		t.Errorf("row %q:\n%s", row, h.screen())
	}
	h.key("p")
	if got := f.asked(); len(got) != 0 {
		t.Errorf("ran for %q", got)
	}
}

// The detail's cursor stayed on a subtask, but the keys are the list's: the list's task.
func TestExplainAttackListFocusIgnoresTheDetailCursor(t *testing.T) {
	t.Parallel()
	f := newFakeExplain()
	h := explainOnSubtask(t, f)
	h.m.zoom, h.m.focus = false, paneList
	h.m.selectedTask().GID = explainParentGID
	h.key("o")
	if row := h.windowLine("サブタスクの説明を開く"); row != "" {
		t.Errorf("row %q", row)
	}
	h.pressLater("p")
	askedExactly(t, f, explainParentGID)
}

// A subtask opened as a row of the list is that row for every row of the window.
func TestExplainAttackExpandedSubtaskRow(t *testing.T) {
	t.Parallel()
	st := fixtureStore(t)
	addSubtasks(t, st)
	f := newFakeExplain()
	h := projectHarness(t, st, nil)
	h.m.deps.Explain = f.deps()
	h.key("l", "j")
	if h.selected() != "t1a" {
		t.Fatalf("not on the subtask's row: %q\n%s", h.selected(), h.screen())
	}
	h.m.selectedTask().GID = explainSubGID
	h.key("o")
	if row := h.windowLine("説明を開く"); !strings.Contains(row, "my-explain") || strings.Contains(row, "サブタスクの説明") {
		t.Errorf("row %q:\n%s", row, h.screen())
	}
	if row := h.windowLine("gid をコピー"); !strings.Contains(row, explainSubGID) {
		t.Errorf("the gid row %q", row)
	}
	h.pressLater("p")
	askedExactly(t, f, explainSubGID)
}

// On a pull request's row of the detail, o opens the pull request and p is the task's.
func TestExplainAttackOnAPullRequestRow(t *testing.T) {
	t.Parallel()
	st := fixtureStore(t)
	keepTUIPull(t, st)
	f := newFakeExplain()
	h := pullHarness(t, st)
	h.m.deps.Explain = f.deps()
	h.key("enter")
	if !h.reachItem(itemPull) {
		t.Fatalf("no pull request row:\n%s", h.screen())
	}
	h.m.detail.task.GID = explainParentGID
	h.key("o")
	if h.m.act == nil || h.m.act.pull == nil {
		t.Fatalf("not the pull request's window (%q)", h.m.status)
	}
	if row := h.windowLine("説明を開く"); !strings.Contains(row, "my-explain") || strings.Contains(row, "サブタスク") {
		t.Errorf("row %q:\n%s", row, h.screen())
	}
	h.pressLater("p")
	askedExactly(t, f, explainParentGID)
}

// The o window of a row of what waits has the same row, about that row's task.
func TestExplainAttackFromWhatWaits(t *testing.T) {
	t.Parallel()
	f := newFakeExplain()
	h, _ := waitingJa(t, 140, 40)
	h.m.deps.Explain = f.deps()
	h.openTab(sectionReplies)
	task := h.m.waitingTask()
	if task == nil {
		t.Fatalf("no reply awaited:\n%s", h.screen())
	}
	task.GID = explainParentGID
	h.key("o")
	if h.m.act == nil || !h.m.act.waiting {
		t.Fatalf("not the window of what waits (%q):\n%s", h.m.status, h.screen())
	}
	if row := h.windowLine("説明を開く"); !strings.Contains(row, "my-explain") {
		t.Fatalf("row %q:\n%s", row, h.screen())
	}
	h.pressLater("p")
	askedExactly(t, f, explainParentGID)
}

// The o window over the inbox's list.
func TestExplainAttackFromTheInbox(t *testing.T) {
	t.Parallel()
	f := newFakeExplain()
	h, _ := inboxHarness(t, store.InboxState{Status: store.InboxOK})
	h.m.deps.Explain = f.deps()
	h.key("h", "j", "l")
	if h.m.currentScope().kind != scopeInbox {
		t.Fatalf("not the inbox:\n%s", h.screen())
	}
	h.m.selectedTask().GID = explainParentGID
	h.key("o")
	if row := h.windowLine("説明を開く"); !strings.Contains(row, "my-explain") {
		t.Fatalf("row %q:\n%s", row, h.screen())
	}
	h.pressLater("p")
	askedExactly(t, f, explainParentGID)
}

// The ⌂ tab holds what was read for another task: its subtask is not handed out.
func TestExplainAttackStaleLocalTab(t *testing.T) {
	t.Parallel()
	st := fixtureStore(t)
	w := newDeskWriter(t, st, desk.ByTUI, testNow.Add(-time.Minute))
	sub := w.task(desk.NewTask{Name: "文言の一覧を作る", ParentGID: "t1"})
	f := newFakeExplain()
	h := deskHarness(t, st, 160, 60)
	h.m.deps.Explain = f.deps()
	h.selectTaskNamed("ソファを買う")
	h.openLocal()
	h.m.anchorView.cursor = 0
	if s, _ := h.m.anchorItem(0); s == nil || s.GID != sub {
		t.Fatalf("the first item is not the subtask:\n%s", h.screen())
	}
	h.m.anchorView.gid = "1210500000000077"
	h.m.detail.task.GID = explainParentGID
	h.key("o")
	if h.m.act == nil {
		t.Fatalf("no window: %q", h.m.status)
	}
	if h.m.act.sub != nil {
		t.Fatalf("another task's subtask: %+v", h.m.act.sub)
	}
	h.pressLater("p")
	askedExactly(t, f, explainParentGID)
}

// The command's line, long, wide and hostile: the screen keeps its size and takes no
// control.
func TestExplainAttackHostileLine(t *testing.T) {
	t.Parallel()
	hostile := []string{
		strings.Repeat("あ", 200) + "…",
		strings.Repeat("x", 100_000),
		"a\r\nb\nc\u2028d\u2029e\u0085f\tg",
		"\x1b]52;c;aGk=\x07\x1b[31mred\x1b[0m\u009b2J\b\b\b\x7f",
		"\u202etxt.exe\u2066\u2067\u2068\u2069\u200f",
		"see /tmp/" + strings.Repeat("d/", 300) + "asagao-comment-1.md now",
	}
	for _, size := range [][2]int{{140, 30}, {60, 15}, {40, 10}} {
		for i, s := range hostile {
			f := newFakeExplain()
			h := explainHarness(t, f)
			h.send(tea.WindowSizeMsg{Width: size[0], Height: size[1]})
			h.key("o")
			ch := h.pressLater("p")
			f.end(0, explain.Result{Err: errors.New(s)})
			h.take(ch)
			raw := h.m.render()
			lines := strings.Split(raw, "\n")
			if len(lines) != size[1] {
				t.Errorf("%v #%d: %d lines", size, i, len(lines))
			}
			for n, line := range lines {
				if w := ansi.StringWidth(line); w > size[0] {
					t.Errorf("%v #%d: line %d is %d wide", size, i, n, w)
				}
			}
			for _, bad := range []string{"\x1b]52", "\x07", "\u009b", "\b", "\x7f", "\r", "\u202e", "\u2066", "\u2067", "\u2068", "\u2069", "\u2028", "\u2029"} {
				if strings.Contains(raw, bad) {
					t.Errorf("%v #%d: %q reaches the screen", size, i, bad)
				}
			}
		}
	}
}

// A failure said is not taken away by another command that ends with 0.
func TestExplainAttackSuccessKeepsAFailure(t *testing.T) {
	t.Parallel()
	f := newFakeExplain()
	h := explainHarness(t, f)
	h.key("o")
	first := h.pressLater("p")
	h.key("o")
	second := h.pressLater("p")
	f.end(0, explain.Result{Err: errors.New("no page")})
	h.take(first)
	f.end(1, explain.Result{})
	h.take(second)
	if h.m.status != "説明を開けません: no page" || h.m.explaining != 0 {
		t.Errorf("status %q, %d waited for", h.m.status, h.m.explaining)
	}
}

// The fifth is not run, is not counted, and its line stays when the four end.
func TestExplainAttackBusyIsNotCounted(t *testing.T) {
	t.Parallel()
	f := newFakeExplain()
	h := explainHarness(t, f)
	chs := make([]func(), 0, explain.MaxRunning)
	for range explain.MaxRunning {
		h.key("o")
		ch := h.pressLater("p")
		chs = append(chs, func() { h.take(ch) })
	}
	f.mu.Lock()
	f.err = explain.ErrBusy
	f.mu.Unlock()
	h.key("o", "p")
	busy := "説明のコマンドが 4 個動いています。終わるのを待ってください"
	if h.m.status != busy || h.m.explaining != explain.MaxRunning {
		t.Fatalf("status %q, %d waited for", h.m.status, h.m.explaining)
	}
	for i, take := range chs {
		f.end(i, explain.Result{})
		take()
	}
	if h.m.status != busy || h.m.explaining != 0 {
		t.Errorf("status %q, %d waited for", h.m.status, h.m.explaining)
	}
}

// ErrBadGID of the runner is said as it is, not as a command that failed.
func TestExplainAttackBadGIDFromTheRunner(t *testing.T) {
	t.Parallel()
	f := newFakeExplain()
	f.err = explain.ErrBadGID
	h := explainHarness(t, f)
	h.key("o", "p")
	if want := i18n.Message(i18n.Ja, explain.ErrBadGID); h.m.status != want || h.m.explaining != 0 {
		t.Errorf("status %q, want %q", h.m.status, want)
	}
}

// A slow command and another started after it: the line of the second goes when it ends
// with 0 (the slow one is no longer one of those being opened), and nothing comes back.
func TestExplainAttackSlowThenAnother(t *testing.T) {
	t.Parallel()
	f := newFakeExplain()
	h := explainHarness(t, f)
	h.key("o")
	first := h.pressLater("p")
	f.late <- time.Time{}
	first = h.take(first)
	h.key("o")
	second := h.pressLater("p")
	f.end(1, explain.Result{})
	h.take(second)
	if h.m.status != "" || h.m.explaining != 0 {
		t.Errorf("after the second: status %q, %d being opened", h.m.status, h.m.explaining)
	}
	f.end(0, explain.Result{})
	h.take(first)
	if h.m.status != "" || h.m.explaining != 0 {
		t.Errorf("status %q, %d waited for", h.m.status, h.m.explaining)
	}
}
