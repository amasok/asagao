package tui

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/amasok/asagao/internal/app"
	"github.com/amasok/asagao/internal/domain/agentwatch"
	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/settings"
	"github.com/amasok/asagao/internal/store"
	"github.com/amasok/asagao/internal/wire"
)

// watchHarness is the TUI over talkStore with a clock that is moved, and the agents that
// watch beside it.
type watchHarness struct {
	*harness
	st  *store.Store
	now time.Time
	f   *fakeAsker
}

func watcherNo(n int) string { return "w:" + strings.Repeat("0", 31) + string(rune('0'+n)) }

// newWatch opens the TUI in l, w×34, with [agent] when agent.
func newWatch(t *testing.T, l i18n.Lang, keymap string, w int, agent bool) *watchHarness {
	t.Helper()
	e := &watchHarness{st: talkStore(t), now: boardNow}
	d := Deps{Now: func() time.Time { return e.now }}
	if agent {
		d.Agent, e.f = talkAgent("claude の答えです。")
	}
	e.harness = verbsOn(t, e.st, l, keymap, w, 34, d)
	e.m.status = ""
	return e
}

func (e *watchHarness) must(err error) {
	e.t.Helper()
	if err != nil {
		e.t.Fatal(err)
	}
}

// watches records watcher n, waiting for ago; change it with with.
func (e *watchHarness) watches(n int, name, lane string, ago time.Duration, with ...func(*agentwatch.Watcher)) {
	e.t.Helper()
	w := agentwatch.Watcher{ID: watcherNo(n), By: "mcp:" + name, Lane: lane, Folder: "/x/asagao", Takes: true, Via: agentwatch.ViaMCP, Waiting: 1}
	for _, f := range with {
		f(&w)
	}
	e.must(e.st.PutWatcher(context.Background(), w, e.now.Add(-ago)))
	e.beat(n)
}

func (e *watchHarness) beat(n int) {
	e.t.Helper()
	ws, err := e.st.Watchers(context.Background())
	e.must(err)
	for _, w := range ws {
		if w.ID == watcherNo(n) {
			e.must(e.st.BeatWatcher(context.Background(), w.ID, 1, w.Takes, e.now))
		}
	}
}

// agent is the use cases as the agents have them.
func (e *watchHarness) agent() *app.AgentRequests {
	return wire.UseCases(e.st).WithDesk("mcp:claude-code", e.t.TempDir()).AgentRequests(func() time.Time { return e.now })
}

// requests are those kept, the newest first.
func (e *watchHarness) requests() []agentwatch.Request {
	e.t.Helper()
	rs, err := e.agent().List(context.Background())
	e.must(err)
	return rs
}

// ask presses key, which asks: until the request is made (or not), without the ticks of
// the waiting screen.
func (e *watchHarness) ask(key string) {
	e.t.Helper()
	ch := e.pressLater(key)
	deadline := time.After(commandHang)
	for {
		select {
		case msg := <-ch:
			switch msg.(type) {
			case askTickMsg:
				continue
			}
			e.harness.send(msg)
			switch msg.(type) {
			case requestMadeMsg, askDoneMsg:
				return
			}
		case <-deadline:
			e.t.Fatal("nothing was asked")
		}
	}
}

// after moves the clock by d, watcher 1 still there, and reads again.
func (e *watchHarness) after(d time.Duration, beats ...int) {
	e.t.Helper()
	e.now = e.now.Add(d)
	for _, n := range beats {
		e.beat(n)
	}
	e.tick()
}

func (e *watchHarness) take(n int) {
	e.t.Helper()
	_, err := e.agent().Take(context.Background(), e.requests()[0].ID, watcherNo(n), app.TakeInput{AnswerWith: "a", ReadWith: "r"})
	e.must(err)
}

func (e *watchHarness) answer(n int, text string) {
	e.t.Helper()
	_, err := e.agent().Answer(context.Background(), e.requests()[0].ID, watcherNo(n), text)
	e.must(err)
}

// widths fails unless every line of the screen is at most the terminal's width, and no id
// of a watcher is on it.
func (e *watchHarness) widths(name string) {
	e.t.Helper()
	s := e.screen()
	for _, line := range strings.Split(s, "\n") {
		if n := ansi.StringWidth(line); n > e.m.width {
			e.t.Errorf("%s: a line of %d in %d: %q", name, n, e.m.width, line)
		}
	}
	if strings.Contains(e.m.render(), strings.Repeat("0", 20)) || strings.Contains(s, "w:0") {
		e.t.Errorf("%s: a watcher's id is shown:\n%s", name, s)
	}
}

func eachSize(t *testing.T, do func(t *testing.T, l i18n.Lang, w int)) {
	for _, l := range []i18n.Lang{i18n.Ja, i18n.En} {
		for _, w := range []int{80, 120} {
			t.Run(fmt.Sprint(map[i18n.Lang]string{i18n.Ja: "ja", i18n.En: "en"}[l], w), func(t *testing.T) {
				t.Parallel()
				do(t, l, w)
			})
		}
	}
}

// Without a watcher the window is as it was, with one line more.
func TestAskWatchNobody(t *testing.T) {
	t.Parallel()
	e := newWatch(t, i18n.Ja, settings.KeymapVerbs, 80, true)
	e.key("@")
	e.wantOnScreen("claude に渡します。Asana には何も書きません", "見張っているエージェントはいません")
	if s := e.screen(); strings.Contains(s, "渡す先") || strings.Contains(s, markWatch) || strings.Contains(s, "答え ") {
		t.Errorf("a watcher is spoken of:\n%s", s)
	}
	e.key("t")
	if e.m.picker != nil || e.m.status == "" {
		t.Errorf("t does something: %q", e.m.status)
	}
}

// A logout elsewhere takes the request waited for: its screen closes and says so, and the
// same watcher can be asked again.
func TestAskWatchLogoutElsewhere(t *testing.T) {
	t.Parallel()
	e := newWatch(t, i18n.Ja, settings.KeymapVerbs, 120, true)
	e.watches(1, "claude-code", "app", 3*time.Minute)
	e.key("@", "m")
	e.ask("enter")
	if !e.m.askView.waitsForRequest() {
		t.Fatalf("not waiting:\n%s", e.screen())
	}
	e.must(e.st.DeleteAgentTalks(context.Background()))
	e.after(time.Second, 1)
	if e.m.showing(overlayAsk) || e.m.status == "" {
		t.Fatalf("still waits, or not told (%q):\n%s", e.m.status, e.screen())
	}
	e.key("@", "m")
	e.ask("enter")
	if len(e.requests()) != 1 || !e.m.askView.waitsForRequest() {
		t.Errorf("not asked again:\n%s", e.screen())
	}
}

// Without [agent], @ opens the window only while someone watches.
func TestAskWatchWithoutAgent(t *testing.T) {
	t.Parallel()
	e := newWatch(t, i18n.Ja, settings.KeymapVerbs, 80, false)
	e.key("@")
	if e.m.askWin != nil || !strings.Contains(e.m.status, "担当者は s a") {
		t.Fatalf("opened, or not told: %q", e.m.status)
	}
	e.watches(1, "claude-code", "app", 3*time.Minute)
	e.key("@")
	e.wantOnScreen("t  渡す先", "◉ AI claude-code  app  3 分前から")
}

// The window with one watcher and with many, the chooser, and the header, in each size.
func TestAskWatchScreens(t *testing.T) {
	t.Parallel()
	eachSize(t, func(t *testing.T, l i18n.Lang, w int) {
		e := newWatch(t, l, settings.KeymapVerbs, w, true)
		e.watches(1, "claude-code", "app", 3*time.Minute)
		e.tick()
		e.widths("header one")
		if s := e.screen(); !strings.Contains(s, map[bool]string{true: "◉ 1", false: map[i18n.Lang]string{i18n.Ja: "◉ 見張り 1", i18n.En: "◉ watching 1"}[l]}[w == 80]) {
			t.Errorf("the header:\n%s", s)
		}
		e.key("@")
		e.widths("window one")
		e.watches(2, "codex", "app", 5*time.Minute, func(w *agentwatch.Watcher) { w.Folder = "asagao" })
		e.must(e.st.BeatWatcher(context.Background(), watcherNo(2), 0, true, e.now))
		e.watches(3, "claude-code", "infra", 40*time.Second, func(w *agentwatch.Watcher) { w.Folder = "infra"; w.Projects = []string{"other"} })
		e.watches(4, "reader", "app", time.Hour, func(w *agentwatch.Watcher) { w.Takes, w.ReadOnly = false, true })
		e.watches(5, "local-only", "", time.Hour, func(w *agentwatch.Watcher) { w.Takes = false })
		e.tick()
		e.widths("window many")
		if l == i18n.Ja {
			e.wantOnScreen("t  渡す先", "◉ AI claude-code  app  3 分前から  ほか 2", "c  前の会話の続き", "この AI は道具を使えます。Asana に承認なしで書けます")
		} else {
			e.wantOnScreen("t  To", "◉ AI claude-code  app  for 3m  2 more", "This AI has tools. It can write to Asana without your approval")
		}
		e.key("t", "enter")
		e.widths("chooser")
		if l == i18n.Ja {
			e.wantOnScreen("╭ 渡す先 ─", "応対中", "40 秒前から ・ プロジェクトが違います", "読むだけなので渡せません", "頼みごとを待っていません",
				"新しく起動します ([agent])", "名前とレーンは、エージェントが名乗ったものです", "enter 選ぶ   esc 戻る")
		}
		at := -1
		for _, name := range []string{"3 分", "応対中", "40 秒", "読むだけ", "claude   ", "名前と"} { // the order
			if l != i18n.Ja {
				break
			}
			i := strings.Index(e.screen(), name)
			if i <= at && name != "claude   " {
				t.Errorf("%q is not in its place:\n%s", name, e.screen())
			}
			at = max(at, i)
		}
		if len(e.requests()) != 0 {
			t.Error("a request was made before enter")
		}
	})
}

// t and enter change whom it asks; the row and the line under it say so, and the request
// goes to that one. Its rows stay while it is open.
func TestAskWatchChoose(t *testing.T) {
	t.Parallel()
	e := newWatch(t, i18n.Ja, settings.KeymapVerbs, 120, true)
	e.watches(1, "claude-code", "app", time.Minute)
	e.watches(2, "codex", "app", 5*time.Minute)
	e.key("@", "t")
	if e.m.picker != nil {
		t.Fatal("t alone opened the chooser")
	}
	e.key("enter")
	e.watches(3, "gemini", "app", time.Second)
	e.tick()
	if len(e.m.picker.items) != 3 {
		t.Errorf("the rows changed: %+v", e.m.picker.items)
	}
	e.key("esc")
	if e.m.askWin == nil || e.m.picker != nil {
		t.Fatal("esc did not go back to the window")
	}
	e.key("enter")
	for e.m.picker.items[e.m.picker.cursor].hint != "5 分前から" {
		e.key("j")
	}
	e.key("enter")
	e.wantOnScreen("◉ AI codex  app  5 分前から  ほか 2")
	e.key("n") // (chosen: another row does not change it)
	e.ask("enter")
	rs := e.requests()
	if len(rs) != 1 || rs[0].Watcher != watcherNo(2) || rs[0].Question != "次に何をすればいいか" || rs[0].Scope != "tree" || rs[0].TargetGID != "login" {
		t.Fatalf("%+v", rs)
	}
	e.key("esc")
	// the one asked last is asked first
	e.key("@", "n")
	e.wantOnScreen("◉ AI codex")
	// the command of [agent] instead
	e.key("t", "enter", "G", "enter")
	e.wantOnScreen("claude に渡します。Asana には何も書きません")
	e.key("n")
	e.ask("enter")
	if e.f.calls() != 1 || len(e.requests()) != 1 {
		t.Errorf("%d asked of the command, %d requests", e.f.calls(), len(e.requests()))
	}
}

// One chosen that has gone meanwhile is said and not taken; one that goes before enter is
// refused, the question still typed.
func TestAskWatchGoneMeanwhile(t *testing.T) {
	t.Parallel()
	e := newWatch(t, i18n.Ja, settings.KeymapVerbs, 120, true)
	e.watches(1, "claude-code", "app", time.Minute)
	e.watches(2, "codex", "app", 5*time.Minute)
	e.key("@", "t", "enter", "j")
	e.must(e.st.EndWatcher(context.Background(), watcherNo(2), e.now))
	e.key("enter")
	if e.m.askWin.to.w.ID != watcherNo(1) || !strings.Contains(e.footer(), "見張りがいなくなりました。相手を選び直してください") {
		t.Fatalf("%+v %q", e.m.askWin.to.w.By, e.footer())
	}
	e.key("@")
	e.typeText("どれから")
	e.must(e.st.EndWatcher(context.Background(), watcherNo(1), e.now))
	e.ask("enter")
	if e.m.askWin == nil || e.m.prompt.input.Value() != "どれから" || len(e.requests()) != 0 || e.m.showing(overlayAsk) {
		t.Fatalf("typed %q, %d requests:\n%s", e.m.prompt.input.Value(), len(e.requests()), e.screen())
	}
	e.wantOnScreen("見張りがいなくなりました。相手を選び直してください", "いなくなりました")
	// what was typed is still there once another was chosen
	e.watches(3, "codex", "app", 0)
	e.tick()
	if e.m.askWin.to.w.ID != watcherNo(1) {
		t.Errorf("another took its place: %q", e.m.askWin.to.w.By)
	}
	e.key("esc", "t", "enter", "enter", "@")
	if e.m.prompt.input.Value() != "どれから" || e.m.askWin.to.w.ID != watcherNo(3) {
		t.Errorf("typed %q, to %q", e.m.prompt.input.Value(), e.m.askWin.to.w.By)
	}
}

// Without [agent] and with none that fits, nothing is asked until one is chosen.
func TestAskWatchMustChoose(t *testing.T) {
	t.Parallel()
	e := newWatch(t, i18n.Ja, settings.KeymapVerbs, 80, false)
	e.watches(1, "claude-code", "app", time.Minute, func(w *agentwatch.Watcher) { w.Projects = []string{"other"} })
	e.key("@")
	e.wantOnScreen("t  渡す先", "まだ選んでいません", "合う見張りがいません")
	e.key("n", "enter")
	if e.m.showing(overlayAsk) || len(e.requests()) != 0 {
		t.Fatal("it was asked")
	}
	e.widths("choose")
	e.key("esc", "t", "enter", "enter", "n")
	e.ask("enter")
	if len(e.requests()) != 1 {
		t.Errorf("%d requests", len(e.requests()))
	}
}

// The waiting screen as the request goes on, in each size.
func TestAskWatchWaiting(t *testing.T) {
	t.Parallel()
	eachSize(t, func(t *testing.T, l i18n.Lang, w int) {
		ja := l == i18n.Ja
		e := newWatch(t, l, settings.KeymapVerbs, w, true)
		show := func(name string, words ...string) {
			t.Helper()
			e.widths(name)
			if ja {
				e.wantOnScreen(words...)
			}
		}
		e.watches(1, "claude-code", "app", 3*time.Minute)
		e.key("@", "m")
		e.ask("enter")
		e.after(12*time.Second, 1)
		show("waiting", "エージェントに質問中", "このタスクと下: ログイン画面の文言を直す", "「抜けている作業を挙げる」", "渡した先  ◉ AI claude-code  app",
			"受け取るのを待っています… 12 秒 (10 分で期限切れ)", "esc 閉じて待つ   d 取り消す   @ 相手を替える")
		e.key("?")
		show("help", "見張りの答えを待つ画面", "相手を替えて頼み直す")
		e.key("esc")
		e.take(1)
		e.after(130*time.Second, 1)
		show("taken", "受け取りました。答えを待っています… 2 分 10 秒", "◉ AI claude-code")
		e.after(10*time.Minute, 1)
		show("long", "受け取ってから 12 分たちました。まだ答えがありません")
		e.after(time.Minute)
		show("lost", "✗ いなくなりました (最後の合図は 1 分前)。答えは届かないかもしれません", "渡した先  AI claude-code", "esc 閉じて待つ")
		e.beat(1)
		e.must(e.agent().Return(context.Background(), e.requests()[0].ID, watcherNo(1), "別のリポジトリの作業なので、\ninfra のエージェントに頼んでください"))
		e.after(time.Second, 1)
		show("returned", "戻されました", "AI claude-code の理由:", "「別のリポジトリの作業なので", "@ 頼み直す   esc 閉じる", "渡した先  AI claude-code")
		if strings.Contains(e.screen(), "答え 1") || e.requests()[0].SeenAt.IsZero() {
			t.Error("shown, but not seen")
		}
		e.key("d") // (nothing to cancel)
		if !e.m.showing(overlayAsk) || e.m.status != "" {
			t.Errorf("d did something: %q", e.m.status)
		}
		e.key("@")
		if e.m.prompt.input.Value() == "" || e.m.askWin.replaces != "" {
			t.Errorf("asked again: %q, replaces %q", e.m.prompt.input.Value(), e.m.askWin.replaces)
		}
		e.ask("enter")
		e.after(10*time.Minute, 1)
		show("expired", "受け取られませんでした", "受け取られないまま 10 分たったので、取り下げました")
		e.key("esc")
		if e.m.showing(overlayAsk) || e.m.status != "" {
			t.Errorf("closed: %q\n%s", e.m.status, e.screen())
		}
	})
}

// While the screen is open the answer takes its place, with who gave it.
func TestAskWatchAnswer(t *testing.T) {
	t.Parallel()
	eachSize(t, func(t *testing.T, l i18n.Lang, w int) {
		e := newWatch(t, l, settings.KeymapVerbs, w, true)
		e.watches(1, "claude-code", "app", 3*time.Minute)
		e.key("@", "c", "enter")
		e.typeText("ほかには")
		e.ask("enter")
		e.take(1)
		e.after(160*time.Second, 1)
		e.answer(1, talkAnswer)
		e.after(time.Second, 1)
		e.widths("answer")
		if e.m.askView.phase != askAnswered || len(e.m.askView.turns) < 2 || !strings.Contains(e.screen(), "AI claude-code") {
			t.Fatalf("no answer:\n%s", e.screen())
		}
		if l == i18n.Ja {
			e.wantOnScreen("AI claude-code ・ 2 分 40 秒", "@ 続けて聞く")
		}
		if e.requests()[0].SeenAt.IsZero() {
			t.Error("not seen")
		}
		e.key("[") // (the turn before is the command's)
		if s := e.screen(); !strings.Contains(s, "claude ") {
			t.Errorf("the turn before:\n%s", s)
		}
		// going on is with the same watcher
		e.watches(2, "codex", "app", time.Second)
		e.key("@")
		if e.m.askWin.to.w.ID != watcherNo(1) {
			t.Errorf("goes on with %q", e.m.askWin.to.w.By)
		}
	})
}

// Closed, the answer moves nothing: the footer tells for five seconds, the header until the
// conversation is opened.
func TestAskWatchClosedThenAnswered(t *testing.T) {
	t.Parallel()
	for _, w := range []int{80, 120} {
		e := newWatch(t, i18n.Ja, settings.KeymapVerbs, w, true)
		e.watches(1, "claude-code", "app", 3*time.Minute)
		e.key("@", "m")
		e.ask("enter")
		e.key("esc")
		if e.m.overlay != overlayNone || e.m.status != "答えが来たら知らせます (A で見られます)" {
			t.Fatalf("esc: %v %q", e.m.overlay, e.m.status)
		}
		e.take(1)
		e.answer(1, "答えです。")
		row := e.selected()
		e.after(time.Second, 1)
		if e.m.overlay != overlayNone || e.selected() != row {
			t.Fatal("the screen moved")
		}
		e.wantOnScreen("AI claude-code が「ログイン画面の文言を直す」に答えました (A)", "答え 1")
		e.widths("told")
		e.after(5*time.Second, 1)
		if e.m.status != "" {
			t.Errorf("still told: %q", e.m.status)
		}
		e.wantOnScreen("答え 1")
		e.openChat(t)
		if strings.Contains(e.screen(), "答え 1 ") || e.requests()[0].SeenAt.IsZero() {
			t.Errorf("opened, but not seen:\n%s", e.screen())
		}
	}
}

func (e *watchHarness) openChat(t *testing.T) {
	t.Helper()
	e.run(e.m.openChat(e.requests()[0].ChatID))
	if !e.m.showing(overlayAsk) {
		t.Fatalf("not opened: %q", e.m.status)
	}
}

// What another TUI asked is counted in the header, and not told in the footer.
func TestAskWatchOfAnotherTUI(t *testing.T) {
	t.Parallel()
	e := newWatch(t, i18n.Ja, settings.KeymapVerbs, 120, true)
	e.watches(1, "claude-code", "app", 3*time.Minute)
	other := e.m.deps.App.AgentRequests(func() time.Time { return e.now })
	if _, _, err := other.Create(context.Background(), app.NewAgentRequest{Watcher: watcherNo(1), Scope: app.AskScopeTask, Task: "login", TargetName: "x", Question: "q"}); err != nil {
		t.Fatal(err)
	}
	e.take(1)
	e.answer(1, "答えです。")
	e.tick()
	e.wantOnScreen("答え 1")
	if e.m.status != "" {
		t.Errorf("told %q", e.m.status)
	}
}

// The waiting screen's clock stops once the request has ended.
func TestAskWatchClockStops(t *testing.T) {
	t.Parallel()
	e := newWatch(t, i18n.Ja, settings.KeymapVerbs, 120, true)
	e.watches(1, "claude-code", "app", 3*time.Minute)
	e.key("@", "m")
	e.ask("enter")
	tick := askTickMsg{seq: e.m.askView.seq}
	if _, cmd := e.m.Update(tick); cmd == nil {
		t.Error("stopped while it waits")
	}
	e.take(1)
	e.must(e.agent().Return(context.Background(), e.requests()[0].ID, watcherNo(1), "できません"))
	e.after(time.Second, 1)
	if _, cmd := e.m.Update(tick); cmd != nil {
		t.Error("goes on once it was returned")
	}
}

// d cancels; a cancelled one is told nowhere.
func TestAskWatchCancel(t *testing.T) {
	t.Parallel()
	e := newWatch(t, i18n.Ja, settings.KeymapVerbs, 120, true)
	e.watches(1, "claude-code", "app", 3*time.Minute)
	e.key("@", "m")
	e.ask("enter")
	e.key("d")
	if e.m.showing(overlayAsk) || e.requests()[0].State != agentwatch.Cancelled {
		t.Fatalf("%+v", e.requests())
	}
	e.wantStatus("取り消しました。もう始まった作業は止まりません")
	e.m.status = ""
	e.after(time.Second, 1)
	if e.m.status != "" || strings.Contains(e.screen(), "答え 1") {
		t.Errorf("told %q", e.m.status)
	}
	// answered just before d: the answer is shown
	e.key("@", "m")
	e.ask("enter")
	e.take(1)
	e.answer(1, "答えです。")
	e.key("d")
	if e.m.askView.phase != askAnswered || !strings.Contains(e.screen(), "答えです。") {
		t.Errorf("no answer:\n%s", e.screen())
	}
}

// @ on the waiting screen writes the question again: esc leaves the request as it was, and
// asking cancels it, whoever is asked instead.
func TestAskWatchAskAnother(t *testing.T) {
	t.Parallel()
	for _, command := range []bool{false, true} {
		e := newWatch(t, i18n.Ja, settings.KeymapVerbs, 120, true)
		e.watches(1, "claude-code", "app", 3*time.Minute)
		e.watches(2, "codex", "app", 5*time.Minute)
		e.key("@", "m")
		e.ask("enter")
		first := e.requests()[0].ID
		e.key("@")
		if e.m.prompt.input.Value() != "抜けている作業を挙げる" {
			t.Fatalf("typed %q", e.m.prompt.input.Value())
		}
		e.key("esc", "esc")
		if e.m.askWin != nil || !e.m.askView.waitsForRequest() || e.requests()[0].State != agentwatch.Waiting {
			t.Fatalf("esc: %+v", e.requests())
		}
		e.key("@", "esc", "t", "enter")
		if command {
			e.key("G", "enter", "@")
			e.ask("enter")
			if rs := e.requests(); len(rs) != 1 || rs[0].State != agentwatch.Cancelled || e.f.calls() != 1 || e.m.askView.phase != askAnswered {
				t.Errorf("%+v, %d calls", rs, e.f.calls())
			}
			continue
		}
		e.key("j", "enter", "@")
		e.ask("enter")
		rs := e.requests()
		if len(rs) != 2 || rs[0].Watcher != watcherNo(2) || rs[0].State != agentwatch.Waiting || rs[1].ID != first || rs[1].State != agentwatch.Cancelled {
			t.Fatalf("%+v", rs)
		}
		if !e.m.askView.waitsForRequest() || e.m.askView.req.ID != rs[0].ID || e.m.askView.back != nil {
			t.Errorf("waits for %+v", e.m.askView.req)
		}
	}
}

// Answered while the window was open to ask another: that answer is shown, and nothing is
// asked.
func TestAskWatchAnsweredBefore(t *testing.T) {
	t.Parallel()
	for _, command := range []bool{false, true} {
		e := newWatch(t, i18n.Ja, settings.KeymapVerbs, 120, true)
		e.watches(1, "claude-code", "app", 3*time.Minute)
		e.key("@", "m")
		e.ask("enter")
		e.key("@")
		if command {
			e.key("esc", "t", "enter", "G", "enter", "@")
		}
		e.take(1)
		e.answer(1, "答えです。")
		e.after(time.Second, 1)
		if e.m.askWin == nil {
			t.Fatal("the window went")
		}
		e.ask("enter")
		if len(e.requests()) != 1 || command && e.f.calls() != 0 || e.m.askView.phase != askAnswered || !strings.Contains(e.screen(), "答えです。") {
			t.Errorf("%d requests:\n%s", len(e.requests()), e.screen())
		}
		e.wantStatus("前の頼みに、もう答えが届いています")
	}
}

// A conversation waits for one answer: going on with it meanwhile is refused, another
// question is not.
func TestAskWatchChatWaits(t *testing.T) {
	t.Parallel()
	e := newWatch(t, i18n.Ja, settings.KeymapVerbs, 120, true)
	e.watches(1, "claude-code", "app", 3*time.Minute)
	e.key("@", "c", "enter")
	e.typeText("ほかには")
	e.ask("enter")
	e.key("esc", "@", "c", "enter")
	e.typeText("それから")
	refused := func() {
		t.Helper()
		e.key("enter")
		if e.m.askWin == nil || e.m.prompt.input.Value() != "それから" || !strings.Contains(e.m.status, "前の頼みの答えを待っています") {
			t.Fatalf("typed %q, %q", e.m.prompt.input.Value(), e.m.status)
		}
	}
	refused()
	e.key("esc", "t", "enter", "G", "enter", "c", "enter") // (nor by the command)
	refused()
	if e.f.calls() != 0 || len(e.requests()) != 1 {
		t.Fatalf("%d calls, %d requests", e.f.calls(), len(e.requests()))
	}
	e.key("esc", "t", "enter", "g", "enter", "n")
	e.ask("enter")
	if len(e.requests()) != 2 {
		t.Errorf("%d requests", len(e.requests()))
	}
}

// replacing asks again from the waiting screen, whom choose picks (nil: the same), and
// gives the message of its end without handing it over.
func (e *watchHarness) replacing(choose func()) func() tea.Msg {
	e.t.Helper()
	e.key("@")
	if choose != nil {
		choose()
	}
	_, cmd := e.m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	batch, ok := cmd().(tea.BatchMsg)
	if !ok {
		e.t.Fatalf("not asked:\n%s", e.screen())
	}
	return batch[0]
}

// esc while the question that replaces another is still being made: its request is not left
// behind, the screen before comes back, and nothing opens by itself. madeFirst: the request
// was made before esc, else after (the call is cancelled by then).
func TestAskWatchStopWhileReplacing(t *testing.T) {
	t.Parallel()
	for _, madeFirst := range []bool{true, false} {
		for _, returned := range []bool{true, false} {
			t.Run(fmt.Sprint("made first ", madeFirst, " returned ", returned), func(t *testing.T) {
				t.Parallel()
				e := newWatch(t, i18n.Ja, settings.KeymapVerbs, 120, true)
				e.watches(1, "claude-code", "app", 3*time.Minute)
				e.key("@", "m")
				e.ask("enter")
				if returned {
					e.take(1)
					e.must(e.agent().Return(context.Background(), e.requests()[0].ID, watcherNo(1), "できません"))
					e.after(time.Second, 1)
				}
				old := e.requests()[0]
				make1 := e.replacing(nil)
				var made tea.Msg
				if madeFirst {
					made = make1()
				}
				e.key("esc")
				if !madeFirst {
					made = make1()
				}
				e.harness.send(made)
				e.tick()
				for _, r := range e.requests() {
					if r.ID != old.ID && r.State.Open() {
						t.Errorf("the new request is left %s", r.State)
					}
				}
				if e.m.askWin != nil || e.m.prompt.mode != promptNone || strings.Contains(e.screen(), "context canceled") {
					t.Errorf("a window or an error came up: %q", e.footer())
				}
				if id := e.m.askView.req.ID; id != "" && id != old.ID {
					t.Error("the old question's screen waits for the stopped one")
				}
				if !madeFirst && e.m.askView.req.ID != old.ID {
					t.Errorf("the screen before did not come back:\n%s", e.screen())
				}
				if madeFirst && !returned { // (the one before was given up for it: said)
					e.wantStatus("この頼みごとは取り消されました")
				}
			})
		}
	}
}

// The same with the command of [agent] asked in the request's place.
func TestAskWatchStopCommandWhileReplacing(t *testing.T) {
	t.Parallel()
	e := newWatch(t, i18n.Ja, settings.KeymapVerbs, 120, true)
	e.watches(1, "claude-code", "app", 3*time.Minute)
	e.key("@", "m")
	e.ask("enter")
	done := e.replacing(func() { e.key("esc", "t", "enter", "G", "enter", "@") })
	msg := done() // (it answered, and its message comes after esc)
	e.key("esc")
	e.harness.send(msg)
	if e.m.askView.phase == askAnswered || e.m.askWin != nil {
		t.Errorf("what was stopped is shown:\n%s", e.screen())
	}
	e.wantStatus("この頼みごとは取り消されました")
}

// The answer that takes the waiting screen's place is shown with the others of its
// conversation: all are seen.
func TestAskWatchAnswerSeesTheWholeChat(t *testing.T) {
	t.Parallel()
	e := newWatch(t, i18n.Ja, settings.KeymapVerbs, 120, true)
	e.watches(1, "claude-code", "app", 3*time.Minute)
	for _, q := range []string{"ほかには", "それから"} {
		e.key("@", "c", "enter")
		e.typeText(q)
		e.ask("enter")
		if q == "ほかには" {
			e.key("esc")
		}
		e.take(1)
		e.answer(1, q+"の答え")
		e.after(time.Second, 1)
	}
	if e.m.askView.phase != askAnswered {
		t.Fatalf("no answer:\n%s", e.screen())
	}
	for _, r := range e.requests() {
		if r.SeenAt.IsZero() {
			t.Errorf("%q is not seen", r.Question)
		}
	}
	if strings.Contains(e.screen(), "答え 1 ") {
		t.Errorf("still counted:\n%s", e.screen())
	}
}

// What was given back while the window was open to ask again is still told.
func TestAskWatchReturnedWhileAskingAgain(t *testing.T) {
	t.Parallel()
	e := newWatch(t, i18n.Ja, settings.KeymapVerbs, 120, true)
	e.watches(1, "claude-code", "app", 3*time.Minute)
	e.key("@", "m")
	e.ask("enter")
	e.key("@")
	e.take(1)
	e.must(e.agent().Return(context.Background(), e.requests()[0].ID, watcherNo(1), "できません"))
	e.after(time.Second, 1)
	e.ask("enter")
	e.wantOnScreen("AI claude-code が「ログイン画面の文言を直す」の頼みごとを戻しました")
}

// One asagao gave back, not the agent, does not say that the agent did.
func TestAskWatchNotGiven(t *testing.T) {
	t.Parallel()
	e := newWatch(t, i18n.Ja, settings.KeymapVerbs, 120, true)
	e.watches(1, "claude-code", "app", 3*time.Minute)
	e.key("@", "m")
	e.ask("enter")
	e.key("esc")
	e.must(e.st.RefuseAgentRequest(context.Background(), e.requests()[0].ID, watcherNo(1), "タスクがありません", e.now))
	e.after(time.Second, 1)
	e.wantStatus("「ログイン画面の文言を直す」の頼みごとは、渡せずに戻されました (A)")
}

// An expiry shown before it was read, then closed, is seen: not told again nor counted.
func TestAskWatchExpiredSeenAtOnce(t *testing.T) {
	t.Parallel()
	e := newWatch(t, i18n.Ja, settings.KeymapVerbs, 120, true)
	e.watches(1, "claude-code", "app", 3*time.Minute)
	e.key("@", "m")
	e.ask("enter")
	e.now = e.now.Add(agentwatch.WaitingFor + time.Second)
	e.wantOnScreen("受け取られませんでした")
	e.key("esc")
	e.after(time.Second, 1)
	if e.m.status != "" || strings.Contains(e.screen(), "答え 1") || e.requests()[0].SeenAt.IsZero() {
		t.Errorf("told %q:\n%s", e.m.status, e.screen())
	}
}

// Gone for less than a minute is said in seconds, not as heard of now.
func TestAskWatchLostSeconds(t *testing.T) {
	t.Parallel()
	e := newWatch(t, i18n.Ja, settings.KeymapVerbs, 120, true)
	e.watches(1, "claude-code", "app", 3*time.Minute)
	e.key("@", "m")
	e.ask("enter")
	e.after(40 * time.Second)
	e.wantOnScreen("いなくなりました (最後の合図は 40 秒前)")
}

// A question written anew, not asked since the one before was answered, is typed again by @.
func TestAskWatchDraftKept(t *testing.T) {
	t.Parallel()
	e := newWatch(t, i18n.Ja, settings.KeymapVerbs, 120, true)
	e.watches(1, "claude-code", "app", 3*time.Minute)
	e.key("@", "m")
	e.ask("enter")
	e.key("@")
	e.typeText("。期日も")
	e.take(1)
	e.answer(1, "答えです。")
	e.ask("enter")
	e.wantOnScreen("答えです。")
	e.key("@")
	if got := e.m.prompt.input.Value(); got != "抜けている作業を挙げる。期日も" {
		t.Errorf("typed %q", got)
	}
}

// esc while the request is being made leaves none behind.
func TestAskWatchStoppedWhileMade(t *testing.T) {
	t.Parallel()
	e := newWatch(t, i18n.Ja, settings.KeymapVerbs, 120, true)
	e.watches(1, "claude-code", "app", 3*time.Minute)
	e.key("@", "m")
	_, cmd := e.m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	batch := cmd().(tea.BatchMsg)
	made := batch[0]().(requestMadeMsg) // (made, and not told yet)
	e.wantOnScreen("Asana から詳細を取っています…", "esc やめる")
	e.widths("fetching")
	e.key("d", "@")
	if e.m.askWin != nil || !e.m.showing(overlayAsk) {
		t.Fatal("d or @ did something")
	}
	e.key("esc")
	if e.m.showing(overlayAsk) {
		t.Fatal("still waiting")
	}
	e.harness.send(made)
	if made.err != nil || e.requests()[0].State != agentwatch.Cancelled {
		t.Errorf("%v, %+v", made.err, e.requests())
	}
}

// What the agents say they are cannot break the screens nor pass for the user.
func TestAskWatchHostileNames(t *testing.T) {
	t.Parallel()
	for i, name := range []string{"tui", strings.Repeat("長い名前", 30), "a\x1b[31m\x07b\r\nc", "\u202eedoc\u2066x", "", "● 同期済み"} {
		e := newWatch(t, i18n.Ja, settings.KeymapVerbs, 80, true)
		e.watches(1, name, "app", 3*time.Minute, func(w *agentwatch.Watcher) { w.Folder = name })
		e.tick()
		e.key("@")
		check := func(where string) {
			t.Helper()
			e.widths(where + string(rune('0'+i)))
			if s := e.screen(); strings.ContainsAny(s, "\x1b\x07\r\u202e\u2066") {
				t.Errorf("%q in %s:\n%q", name, where, s)
			}
			e.wantOnScreen("◉ AI")
		}
		check("window")
		e.wantOnScreen("3 分前から")
		e.key("t", "enter")
		check("chooser")
		e.wantOnScreen("3 分前から")
		e.key("esc", "m")
		e.ask("enter")
		check("waiting")
		e.take(1)
		e.must(e.agent().Return(context.Background(), e.requests()[0].ID, watcherNo(1), "\x1b[2J\u202e"+strings.Repeat("理由", 200)))
		e.tick()
		e.widths("returned")
		if s := e.screen(); strings.ContainsAny(s, "\x1b\u202e") || !strings.Contains(s, "AI") {
			t.Errorf("the reason:\n%q", s)
		}
	}
}

// What the window says of the writes follows [write] approval, read again as it opens.
func TestAskWatchApproval(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", dir)
	e := newWatch(t, i18n.Ja, settings.KeymapVerbs, 80, true)
	e.watches(1, "claude-code", "app", 3*time.Minute)
	free, ok := "この AI は道具を使えます。Asana に承認なしで書けます", "この AI は道具を使えます。Asana への書き込みは、承認待ちに入ります"
	e.key("@")
	e.wantOnScreen(free)
	e.must(os.MkdirAll(filepath.Join(dir, "asagao"), 0o700))
	e.must(os.WriteFile(filepath.Join(dir, "asagao", "config.toml"), []byte("[write]\napproval = \"required\"\n"), 0o600))
	e.tick() // (while it is open too)
	e.wantOnScreen(ok)
	e.key("esc", "@")
	e.wantOnScreen(ok)
}

// The header gives up the watchers first, then the answers, before what waits.
func TestAgentsHeadNarrow(t *testing.T) {
	t.Parallel()
	e := newWatch(t, i18n.Ja, settings.KeymapVerbs, 120, true)
	e.watches(1, "claude-code", "app", 3*time.Minute)
	e.key("@", "m")
	e.ask("enter")
	e.key("esc")
	e.take(1)
	e.answer(1, "答えです。")
	e.tick()
	seen := map[string]bool{}
	for w := 120; w >= 24; w-- {
		e.harness.send(tea.WindowSizeMsg{Width: w, Height: 30})
		head := strings.SplitN(e.screen(), "\n", 2)[0]
		if ansi.StringWidth(head) > w {
			t.Errorf("%d: %q", w, head)
		}
		watch, answers, waits := strings.Contains(head, markWatch), strings.Contains(head, "答え 1"), strings.Contains(head, "! ")
		if watch && !answers || answers && !waits {
			t.Errorf("%d: %q", w, head)
		}
		seen[map[bool]string{true: "w", false: ""}[watch]+map[bool]string{true: "a", false: ""}[answers]] = true
	}
	if !seen["wa"] || !seen["a"] || !seen[""] {
		t.Errorf("not all steps seen: %v", seen)
	}
}
