package tui

import (
	"errors"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/amasok/asagao/internal/domain/desk"
	localgid "github.com/amasok/asagao/internal/domain/gid"
	"github.com/amasok/asagao/internal/explain"
	"github.com/amasok/asagao/internal/i18n"
)

// o p 説明を開く (explain.go; openspec explain-command design.md 1.2 章, 10 章の 7).

// fakeExplain is [explain] of the tests: it runs nothing, and its commands end when the
// test says so.
type fakeExplain struct {
	mu   sync.Mutex
	gids []string
	runs []chan explain.Result
	err  error
	late chan time.Time // the clock of explain.Patience
	wait []time.Duration
}

func newFakeExplain() *fakeExplain { return &fakeExplain{late: make(chan time.Time)} }

func (f *fakeExplain) start(gid string) (*explain.Run, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.gids = append(f.gids, gid)
	if f.err != nil {
		return nil, f.err
	}
	done := make(chan explain.Result, 1)
	f.runs = append(f.runs, done)
	return &explain.Run{Done: done}, nil
}

func (f *fakeExplain) deps() ExplainDeps {
	return ExplainDeps{Start: f.start, Name: "my-explain", After: func(d time.Duration) <-chan time.Time {
		f.mu.Lock()
		defer f.mu.Unlock()
		f.wait = append(f.wait, d)
		return f.late
	}}
}

func (f *fakeExplain) asked() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.gids...)
}

// end ends command i as res.
func (f *fakeExplain) end(i int, res explain.Result) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.runs[i] <- res
}

// explainHarness is copyHarness with [explain] f (nil: none).
func explainHarness(t *testing.T, f *fakeExplain) *harness {
	t.Helper()
	d := Deps{}
	if f != nil {
		d.Explain = f.deps()
	}
	return copyHarness(t, d)
}

// take hands the next message of ch to the model, and gives what comes of it.
func (h *harness) take(ch chan tea.Msg) chan tea.Msg {
	h.t.Helper()
	select {
	case msg := <-ch:
		_, cmd := h.m.Update(msg)
		return h.spawn(cmd)
	case <-time.After(commandHang):
		h.t.Fatal("no message came")
	}
	return nil
}

// windowLine is the line of the window open that has label ("": none).
func (h *harness) windowLine(label string) string {
	for _, line := range strings.Split(h.screen(), "\n") {
		if strings.Contains(line, label) && strings.Contains(line, "│") {
			return line
		}
	}
	return ""
}

func TestExplainRowWithoutSettings(t *testing.T) {
	t.Parallel()
	for _, l := range []i18n.Lang{i18n.Ja, i18n.En} {
		h := copyHarness(t, Deps{Lang: l})
		h.key("o")
		if h.m.act == nil {
			t.Fatal("no window")
		}
		for _, r := range h.m.outRows() {
			if r.key == "p" {
				t.Errorf("a p row without [explain]: %+v", r)
			}
		}
		if s := h.screen(); strings.Contains(s, tWinExplain.In(l)) {
			t.Errorf("the row is shown:\n%s", s)
		}
		h.key("p")
		if strings.Contains(h.m.status, tWinExplain.In(l)) || h.m.explaining != 0 {
			t.Errorf("p did something: %q", h.m.status)
		}
		h.key("esc", "?")
		if s := h.screen(); strings.Contains(s, tWinExplain.In(l)) {
			t.Errorf("the help tells of it:\n%s", s)
		}
	}
}

func TestExplainRowOrderAndName(t *testing.T) {
	t.Parallel()
	h := explainHarness(t, newFakeExplain())
	h.key("o")
	var keys []string
	for _, r := range h.m.outRows() {
		keys = append(keys, r.key)
	}
	if got := strings.Join(keys, " "); got != "o u l g p i a" {
		t.Errorf("rows %q", got)
	}
	row := h.windowLine("説明を開く")
	if !strings.Contains(row, "p  説明を開く") || !strings.HasSuffix(strings.TrimRight(strings.TrimSpace(row), "│ "), "my-explain") {
		t.Errorf("row %q", row)
	}
	// in English
	f := newFakeExplain()
	en := copyHarness(t, Deps{Lang: i18n.En, Explain: f.deps()})
	en.key("o")
	if row := en.windowLine("Open the explanation"); !strings.Contains(row, "my-explain") {
		t.Errorf("row %q:\n%s", row, en.screen())
	}
	ch := en.pressLater("p")
	if en.m.status != "Opening the explanation…" {
		t.Errorf("status %q", en.m.status)
	}
	f.end(0, explain.Result{Err: errors.New("no page")})
	en.take(ch)
	if en.m.status != "The explanation cannot be opened: no page" {
		t.Errorf("status %q", en.m.status)
	}
}

// The row is shown and cannot be chosen: why.
func TestExplainRowRefused(t *testing.T) {
	t.Parallel()
	gh := func(h *harness) { h.m.selectedTask().GID = "gh:PVTI_abc" }
	for name, c := range map[string]struct {
		deps  func(f *fakeExplain) ExplainDeps
		setup func(h *harness)
		why   string
	}{
		"others can write": {deps: func(*fakeExplain) ExplainDeps { return ExplainDeps{Refused: true} }, why: "設定ファイルをほかの人が書けるので使いません"},
		"not sent yet":     {setup: func(h *harness) { h.m.selectedTask().GID = "local:abc" }, why: "まだ Asana に送っていないタスクです"},
		"github":           {setup: gh, why: "GitHub の Item には使えません"},
		"marked":           {setup: func(h *harness) { h.markRows("t2", "t3") }, why: "1 件ずつ"},
		"another form":     {setup: func(h *harness) { h.m.selectedTask().GID = "t1" }, why: "gid の形が正しくありません"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			f := newFakeExplain()
			d := f.deps()
			if c.deps != nil {
				d = c.deps(f)
			}
			h := copyHarness(t, Deps{Explain: d})
			if c.setup != nil {
				c.setup(h)
			}
			h.key("o")
			if h.m.act == nil {
				t.Fatalf("no window: %q", h.m.status)
			}
			row := h.windowLine("説明を開く")
			if !strings.Contains(row, c.why) {
				t.Errorf("row %q wants %q:\n%s", row, c.why, h.screen())
			}
			h.key("p")
			if got := f.asked(); len(got) != 0 {
				t.Errorf("ran for %q", got)
			}
			if want := "説明を開く: " + c.why; h.m.status != want {
				t.Errorf("status %q, want %q", h.m.status, want)
			}
		})
	}
}

func TestExplainOnTheListTask(t *testing.T) {
	t.Parallel()
	f := newFakeExplain()
	h := explainHarness(t, f)
	h.key("o")
	ch := h.pressLater("p")
	if got := f.asked(); len(got) != 1 || got[0] != copyTaskGID {
		t.Fatalf("ran for %q", got)
	}
	if h.m.act != nil || h.m.status != "説明を開いています…" {
		t.Fatalf("window %v, status %q", h.m.act != nil, h.m.status)
	}
	if len(f.wait) != 1 || f.wait[0] != explain.Patience {
		t.Errorf("waits %v", f.wait)
	}
	f.end(0, explain.Result{})
	h.take(ch)
	if h.m.status != "" || h.m.explaining != 0 {
		t.Errorf("after it ended with 0: status %q, %d waited for", h.m.status, h.m.explaining)
	}
}

// A local-only task is handed as it is.
func TestExplainOnALocalTask(t *testing.T) {
	t.Parallel()
	f := newFakeExplain()
	h := explainHarness(t, f)
	tk := h.m.selectedTask()
	tk.GID, tk.Place, tk.PermalinkURL = "desk:3f9a0c1e7b2d4a68", localgid.PlaceDesk, ""
	h.key("o")
	h.pressLater("p")
	if got := f.asked(); len(got) != 1 || got[0] != "desk:3f9a0c1e7b2d4a68" {
		t.Fatalf("ran for %q", got)
	}
}

func TestExplainFailures(t *testing.T) {
	t.Parallel()
	t.Run("ended other than with 0", func(t *testing.T) {
		t.Parallel()
		f := newFakeExplain()
		h := explainHarness(t, f)
		h.key("o")
		ch := h.pressLater("p")
		f.end(0, explain.Result{Err: errors.New("page for 1210512345678901 not found")})
		h.take(ch)
		if want := "説明を開けません: page for 1210512345678901 not found"; h.m.status != want {
			t.Errorf("status %q, want %q", h.m.status, want)
		}
	})
	// explain gives one line without controls; what is not is made harmless before the
	// screen all the same.
	t.Run("controls in the line", func(t *testing.T) {
		t.Parallel()
		f := newFakeExplain()
		h := explainHarness(t, f)
		h.key("o")
		ch := h.pressLater("p")
		f.end(0, explain.Result{Err: errors.New("no page\x1b[2J\nmore\x07\u202e")})
		h.take(ch)
		if !strings.HasPrefix(h.m.status, "説明を開けません: no page") || strings.ContainsAny(h.m.status, "\x1b\x07\n\u202e") {
			t.Errorf("status %q", h.m.status)
		}
		if s := h.m.render(); strings.Contains(s, "\x1b[2J") || strings.ContainsAny(s, "\x07\u202e") {
			t.Error("the command's controls reach the screen")
		}
	})
	t.Run("not started", func(t *testing.T) {
		t.Parallel()
		f := newFakeExplain()
		f.err = errors.New("my-explain が見つかりません")
		h := explainHarness(t, f)
		h.key("o", "p")
		if want := "説明を開けません: my-explain が見つかりません"; h.m.status != want || h.m.explaining != 0 {
			t.Errorf("status %q, want %q (%d waited for)", h.m.status, want, h.m.explaining)
		}
	})
	t.Run("four are running", func(t *testing.T) {
		t.Parallel()
		f := newFakeExplain()
		f.err = explain.ErrBusy
		h := explainHarness(t, f)
		h.key("o", "p")
		if want := "説明のコマンドが 4 個動いています。終わるのを待ってください"; h.m.status != want {
			t.Errorf("status %q, want %q", h.m.status, want)
		}
	})
}

// After explain.Patience the TUI says so and waits on: what the command says in the end is
// still told.
func TestExplainStillRunning(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		res  explain.Result
		want string
	}{
		"then fails": {explain.Result{Err: errors.New("my-explain が 3 で終わりました")}, "説明を開けません: my-explain が 3 で終わりました"},
		"then ends":  {explain.Result{}, ""},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			f := newFakeExplain()
			h := explainHarness(t, f)
			h.key("o")
			ch := h.pressLater("p")
			f.late <- time.Time{}
			ch = h.take(ch)
			if h.m.status != "説明のコマンドがまだ動いています (止めません)" {
				t.Fatalf("status %q", h.m.status)
			}
			if len(f.wait) != 1 { // (the second wait has no clock)
				t.Errorf("waits %v", f.wait)
			}
			f.end(0, c.res)
			h.take(ch)
			if h.m.status != c.want || h.m.explaining != 0 {
				t.Errorf("status %q, want %q", h.m.status, c.want)
			}
		})
	}
}

// A command that ended with 0 leaves what the status line says by now, and the line of
// another command still waited for.
func TestExplainSuccessLeavesOtherLines(t *testing.T) {
	t.Parallel()
	f := newFakeExplain()
	h := explainHarness(t, f)
	h.key("o")
	ch := h.pressLater("p")
	h.m.status = "コピーしました: x"
	f.end(0, explain.Result{})
	h.take(ch)
	if h.m.status != "コピーしました: x" {
		t.Errorf("status %q", h.m.status)
	}

	h.key("o")
	first := h.pressLater("p")
	h.key("o")
	second := h.pressLater("p")
	f.end(1, explain.Result{})
	h.take(first)
	if h.m.status != "説明を開いています…" {
		t.Errorf("one still waited for: status %q", h.m.status)
	}
	f.end(2, explain.Result{})
	h.take(second)
	if h.m.status != "" {
		t.Errorf("status %q", h.m.status)
	}
}

// A command that does not end does not keep the line of one started after it.
func TestExplainSuccessWhileAnotherStillRuns(t *testing.T) {
	t.Parallel()
	f := newFakeExplain()
	h := explainHarness(t, f)
	h.key("o")
	slow := h.pressLater("p")
	f.late <- time.Time{}
	slow = h.take(slow)
	if h.m.status != "説明のコマンドがまだ動いています (止めません)" {
		t.Fatalf("status %q", h.m.status)
	}
	h.key("o")
	quick := h.pressLater("p")
	if h.m.status != "説明を開いています…" {
		t.Fatalf("status %q", h.m.status)
	}
	f.end(1, explain.Result{})
	h.take(quick)
	if h.m.status != "" {
		t.Errorf("the second ended with 0: status %q", h.m.status)
	}
	// the first ends with 0 at last: what the line says by now is left
	h.m.status = "説明を開いています…"
	f.end(0, explain.Result{})
	h.take(slow)
	if h.m.status != "説明を開いています…" || h.m.explaining != 0 {
		t.Errorf("status %q, %d being opened", h.m.status, h.m.explaining)
	}
}

// On a subtask's row of the detail, the p row alone is about the subtask, as the cursor
// was when the window was opened.
func TestExplainOnADetailSubtask(t *testing.T) {
	t.Parallel()
	const sub = "1210500000000002"
	st := fixtureStore(t)
	addSubtasks(t, st)
	f := newFakeExplain()
	h := projectHarness(t, st, nil) // ソファを買う
	h.m.deps.Explain = f.deps()
	h.key("enter")
	h.cursorToSubtask("t1a")
	h.m.selectedSubtask().GID = sub
	h.key("o")
	row := h.windowLine("サブタスクの説明を開く")
	if !strings.Contains(row, "サイズを測る") || strings.Contains(row, "my-explain") {
		t.Fatalf("row %q:\n%s", row, h.screen())
	}
	if g := h.windowLine("gid をコピー"); !strings.Contains(g, "t1") || strings.Contains(g, sub) {
		t.Errorf("the gid row is about %q", g)
	}
	h.m.detail.cursor = 0 // (the cursor moving behind the window changes nothing)
	h.pressLater("p")
	if got := f.asked(); len(got) != 1 || got[0] != sub {
		t.Fatalf("ran for %q", got)
	}

	// off the subtasks' rows: the task shown
	h.key("g")
	if h.m.selectedSubtask() != nil {
		t.Fatal("the cursor is on a subtask")
	}
	h.m.detail.task.GID = "1210500000000001"
	h.key("o")
	if row := h.windowLine("説明を開く"); !strings.Contains(row, "my-explain") || strings.Contains(row, "サブタスクの説明") {
		t.Fatalf("row %q", row)
	}
	h.pressLater("p")
	if got := f.asked(); len(got) != 2 || got[1] != "1210500000000001" {
		t.Fatalf("ran for %q", got)
	}
}

// A local subtask of the ⌂ tab; on a comment's row there, the task shown.
func TestExplainOnALocalSubtaskOfTheTab(t *testing.T) {
	t.Parallel()
	st := fixtureStore(t)
	w := newDeskWriter(t, st, desk.ByTUI, testNow.Add(-time.Minute))
	sub := w.task(desk.NewTask{Name: "文言の一覧を作る", ParentGID: "t1"})
	if _, err := w.d.AddComment(t.Context(), "t1", "メモ"); err != nil {
		t.Fatal(err)
	}
	f := newFakeExplain()
	h := deskHarness(t, st, 160, 60)
	h.m.deps.Explain = f.deps()
	h.selectTaskNamed("ソファを買う")
	h.openLocal()
	h.m.anchorView.cursor = 0
	if s, _ := h.m.anchorItem(0); s == nil || s.GID != sub {
		t.Fatalf("the first item is not the subtask:\n%s", h.screen())
	}
	h.key("o")
	if row := h.windowLine("サブタスクの説明を開く"); !strings.Contains(row, "文言の一覧を作る") {
		t.Fatalf("row %q:\n%s", row, h.screen())
	}
	h.pressLater("p")
	if got := f.asked(); len(got) != 1 || got[0] != sub {
		t.Fatalf("ran for %q, want %s", got, sub)
	}

	h.m.anchorView.cursor = 1 // the comment
	if s, c := h.m.anchorItem(1); s != nil || c == nil {
		t.Fatal("the second item is not the comment")
	}
	h.key("o")
	if row := h.windowLine("サブタスクの説明を開く"); row != "" {
		t.Fatalf("on a comment: %q", row)
	}
	if row := h.windowLine("説明を開く"); !strings.Contains(row, "gid の形が正しくありません") { // (the fixture's "t1")
		t.Fatalf("row %q", row)
	}
}

// The sidebar's project has no row.
func TestExplainNotOnASidebarProject(t *testing.T) {
	t.Parallel()
	h := explainHarness(t, newFakeExplain())
	h.m.focus = paneSidebar
	for i, sc := range h.m.scopes {
		if sc.project == "p1" {
			h.m.scopeCursor = i
		}
	}
	h.key("o")
	if h.m.act == nil || len(h.m.act.tasks) != 0 {
		t.Fatalf("not the project's window (status %q)", h.m.status)
	}
	for _, r := range h.m.outRows() {
		if r.key == "p" {
			t.Errorf("a p row on a project: %+v", r)
		}
	}
}

// While the command runs, asagao may be ended from outside: nothing is lost, the command
// lives on.
func TestExplainDoesNotHoldTheQuit(t *testing.T) {
	t.Parallel()
	f := newFakeExplain()
	var past atomic.Int64 // (the keys below are long ago when the quit is asked for)
	h := copyHarness(t, Deps{Explain: f.deps(), Now: func() time.Time { return testNow.Add(time.Duration(past.Load())) }})
	l := closingLoop(t, h.m)
	l.send(keyMsg("o"))
	l.send(keyMsg("p"))
	past.Store(int64(time.Minute))
	if got := f.asked(); len(got) != 1 {
		t.Fatalf("ran for %q", got)
	}
	l.untilActivity(ActivityIdle)
	f.late <- time.Time{}
	l.until("it is said to be still running", func() bool { return h.m.status == tExplainStill.In(h.m.lang) })
	l.untilActivity(ActivityIdle)
	if why := l.askSettled(); why != "" {
		t.Errorf("the quit is refused while the command runs: %q", why)
	}
}
