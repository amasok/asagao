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
	"github.com/amasok/asagao/internal/readmodel"
	"github.com/amasok/asagao/internal/settings"
)

// asks makes a request of another screen (its TUI) to watcher 1 about target, and is its id.
func (e *watchHarness) asks(scope app.AskScope, target, name, question string) string {
	e.t.Helper()
	in := app.NewAgentRequest{Watcher: watcherNo(1), Scope: scope, Task: target, TargetName: name, Question: question}
	if scope == app.AskScopeProject {
		in.Task, in.Project = "", target
	}
	r, _, err := e.m.deps.App.AgentRequests(func() time.Time { return e.now }).Create(context.Background(), in)
	e.must(err)
	return r.ID
}

// ends takes request id as watcher 1 and answers it, or gives it back for reason.
func (e *watchHarness) ends(id, answer, reason string) {
	e.t.Helper()
	_, err := e.agent().Take(context.Background(), id, watcherNo(1), app.TakeInput{AnswerWith: "a", ReadWith: "r"})
	e.must(err)
	if answer != "" {
		_, err = e.agent().Answer(context.Background(), id, watcherNo(1), answer)
	} else if reason != "" {
		err = e.agent().Return(context.Background(), id, watcherNo(1), reason)
	}
	e.must(err)
}

func (e *watchHarness) request(id string) agentwatch.Request {
	e.t.Helper()
	r, err := e.agent().Get(context.Background(), id)
	e.must(err)
	return r
}

// list opens the conversations (space g c).
func (e *watchHarness) list() {
	e.t.Helper()
	e.key("space", "g", "c")
	if !e.m.showing(overlayChatList) {
		e.t.Fatalf("the list is not open: %q\n%s", e.m.status, e.screen())
	}
}

// onRow puts the cursor on the row that says word.
func (e *watchHarness) onRow(word string) {
	e.t.Helper()
	e.key("g")
	for i := range e.m.chatList.rows() {
		a, _ := e.m.chatList.row(i)
		state, _ := e.m.askState(a.req)
		if a.req.ID != "" && strings.Contains(state, word) || a.req.ID == "" && strings.Contains(chatName(a.chat), word) {
			return
		}
		e.key("j")
	}
	e.t.Fatalf("no row %q:\n%s", word, e.screen())
}

// openRow is enter on a request that has not ended: its screen's clock is not waited for.
func (e *watchHarness) openRow() {
	e.t.Helper()
	a, _ := e.m.chatList.row(e.m.chatList.cursor)
	if cmd := e.m.openChatRow(a); cmd == nil {
		e.t.Fatal("the screen's clock does not start")
	}
}

// threeAsks are a request answered, one that waits and one given back, about three targets.
func threeAsks(e *watchHarness) (answered, waiting, returned string) {
	e.watches(1, "claude-code", "app", 3*time.Minute)
	e.watches(2, "codex", "app", 5*time.Minute)
	e.must(e.st.BeatWatcher(context.Background(), watcherNo(2), 0, true, e.now))
	returned = e.asks(app.AskScopeProject, seeWeb, "Web サイト改修", "次に何をすればいいか")
	e.ends(returned, "", "手が空いていません")
	waiting = e.asks(app.AskScopeTask, "top", "トップページの案を決める", "どこが遅れそうか")
	answered = e.asks(app.AskScopeTree, "login", "ログイン画面の文言を直す", "抜けている作業を挙げる")
	e.ends(answered, "3 つです。", "")
	e.after(2*time.Minute, 1)
	e.must(e.st.BeatWatcher(context.Background(), watcherNo(2), 0, true, e.now))
	e.tick()
	return answered, waiting, returned
}

// The list has who watches and the requests first, in each size and language.
func TestChatAskScreens(t *testing.T) {
	t.Parallel()
	eachSize(t, func(t *testing.T, l i18n.Lang, w int) {
		e := newWatch(t, l, settings.KeymapVerbs, w, true)
		e.list()
		e.widths("nobody")
		e.wantOnScreen(tAskNoWatcher.In(l))
		if e.m.chatList.nAll != 5 {
			t.Errorf("%d rows", e.m.chatList.nAll)
		}
		e.key("esc")
		threeAsks(e)
		e.list()
		e.widths("list")
		if n := e.m.chatList.nAll; n != 8 { // (the answer's conversation is one row)
			t.Errorf("%d rows, want 8", n)
		}
		s := e.screen()
		order := []string{"◉ AI claude-code  app  5 分前から", "答えた ", "待っている 2 分", "戻された ", "昨日 "}
		foot := []string{"d 消す", "d 取り消す", "d 一覧から消す"}
		if l == i18n.En {
			order = []string{"◉ AI claude-code  app  for 5m", "answered ", "waiting 2m", "given back ", "Yesterday "}
			foot = []string{"d delete", "d cancel", "d take off"}
		}
		at := -1
		for _, word := range order {
			i := strings.Index(s, word)
			if i <= at {
				t.Errorf("%q is not in its place:\n%s", word, s)
			}
			at = i
		}
		for _, word := range foot {
			if f := e.footer(); !strings.Contains(f, word) {
				t.Errorf("the keys: %q, want %q", f, word)
			}
			e.key("j")
		}
		e.wantOnScreen("ログイン画面の文言を直す", "Web サイト改修")
		if scope := strings.Contains(s, tChatsTree.In(l)); scope != (w == 120) {
			t.Errorf("the scopes are shown: %v\n%s", scope, s)
		}
		e.key("?")
		e.wantOnScreen(tCmdDropChat.In(l))
		e.widths("help")
	})
}

// Many watchers: as many as fit, and how many more.
func TestChatWatchLine(t *testing.T) {
	t.Parallel()
	e := newWatch(t, i18n.Ja, settings.KeymapVerbs, 80, true)
	for n := 1; n <= 5; n++ {
		e.watches(n, strings.Repeat("長い名前", 9), "a-very-long-lane-name", time.Minute)
	}
	e.list()
	e.wantOnScreen("見張り中  ◉ AI 長い", "ほか 4")
	for w := 10; w < 200; w++ {
		line := ansi.Strip(e.m.watchLine(w))
		if n := ansi.StringWidth(line); n > w {
			t.Errorf("%d in %d: %q", n, w, line)
		}
		if shown := strings.Count(line, markWatch); w > 80 && shown < 5 && !strings.Contains(line, fmt.Sprintf("ほか %d", 5-shown)) {
			t.Errorf("%d: %q", w, line)
		}
	}
}

// enter on one given back or expired opens the screen that waited, which counts as seen: the
// header and the list are rid of it, for good.
func TestChatAskOpenEnded(t *testing.T) {
	t.Parallel()
	e := newWatch(t, i18n.Ja, settings.KeymapVerbs, 120, true)
	_, waiting, returned := threeAsks(e)
	e.after(9*time.Minute, 1) // (the one waiting expires)
	e.wantOnScreen("答え 3")
	for _, c := range []struct{ row, id, say string }{{"戻された", returned, "手が空いていません"}, {"期限切れ", waiting, "受け取られませんでした"}} {
		e.list()
		e.onRow(c.row)
		e.key("enter")
		e.wantOnScreen(c.say, "@ 頼み直す")
		if e.request(c.id).SeenAt.IsZero() {
			t.Errorf("%s: not seen", c.row)
		}
		e.key("esc")
		if e.m.overlay != overlayNone {
			t.Errorf("%s: esc left %v", c.row, e.m.overlay)
		}
	}
	e.wantOnScreen("答え 1")
	e.list()
	if n := len(e.m.chatList.asks); n != 1 {
		t.Errorf("%d requests left in the list", n)
	}
	// asked again from there: the target and the question are its own
	e.key("esc")
	again := e.asks(app.AskScopeProject, seeWeb, "Web サイト改修", "次に何をすればいいか")
	e.ends(again, "", "できません")
	e.list()
	e.onRow("戻された")
	e.key("enter", "@")
	if e.m.askWin == nil || e.m.askWin.target.project != seeWeb || e.m.prompt.input.Value() != "次に何をすればいいか" || e.m.askWin.replaces != "" {
		t.Fatalf("not asked again:\n%s", e.screen())
	}
}

// enter on one that waits opens its screen again: the answer comes there, or is told once it
// is closed; d there cancels it.
func TestChatAskOpenWaiting(t *testing.T) {
	t.Parallel()
	e := newWatch(t, i18n.Ja, settings.KeymapVerbs, 120, true)
	_, waiting, _ := threeAsks(e)
	e.list()
	e.onRow("待っている")
	e.openRow()
	e.wantOnScreen("トップページの案を決める", "どこが遅れそうか", "受け取るのを待っています… 2 分", "esc 閉じて待つ")
	if !e.request(waiting).SeenAt.IsZero() {
		t.Error("seen before it ended")
	}
	e.ends(waiting, "遅れそうなのは 1 つです。", "")
	e.after(time.Second, 1)
	e.wantOnScreen("遅れそうなのは 1 つです。")
	if e.request(waiting).SeenAt.IsZero() {
		t.Error("shown, but not seen")
	}
	e.key("esc")

	told := e.asks(app.AskScopeTask, "speed", "ページの読み込みを速くする", "次は")
	e.list()
	e.onRow("待っている")
	e.openRow()
	e.key("esc")
	e.ends(told, "はい。", "")
	e.after(time.Second, 1)
	if !strings.Contains(e.m.status, "「ページの読み込みを速くする」に答えました") {
		t.Errorf("not told: %q", e.m.status)
	}

	gone := e.asks(app.AskScopeTask, "top", "トップページの案を決める", "次は")
	e.list()
	e.onRow("待っている")
	e.openRow()
	e.key("d")
	if e.request(gone).State != agentwatch.Cancelled || e.m.overlay != overlayNone {
		t.Errorf("d: %v, %v", e.request(gone).State, e.m.overlay)
	}
}

// enter on an answer opens the turn that answers, d deletes its conversation once asked;
// either way it counts as seen.
func TestChatAskAnswered(t *testing.T) {
	t.Parallel()
	e := newWatch(t, i18n.Ja, settings.KeymapVerbs, 120, true)
	id, _, _ := threeAsks(e)
	e.list()
	e.onRow("答えた")
	e.key("d")
	if e.m.waiting.ask == nil {
		t.Fatal("deleted without asking")
	}
	e.settle()
	e.key("n", "enter")
	e.wantOnScreen("3 つです。", "AI claude-code")
	if e.request(id).SeenAt.IsZero() {
		t.Error("not seen")
	}
	e.key("esc")

	id = e.asks(app.AskScopeTask, "speed", "ページの読み込みを速くする", "次は")
	e.ends(id, "はい。", "")
	e.list()
	e.onRow("答えた")
	e.key("d")
	e.settle()
	e.key("y")
	if r := e.request(id); r.SeenAt.IsZero() {
		t.Error("its conversation was deleted, and it still counts")
	} else if _, err := e.m.deps.App.AgentChats(e.m.deps.Now).Get(context.Background(), r.ChatID); err == nil {
		t.Error("not deleted")
	}
	for _, a := range e.m.chatList.asks {
		if a.req.ID == id {
			t.Error("still in the list")
		}
	}
}

// An answer whose conversation is gone says so, counts as seen and leaves the list, by enter
// and by d.
func TestChatAskConversationGone(t *testing.T) {
	t.Parallel()
	for _, key := range []string{"enter", "d"} {
		e := newWatch(t, i18n.Ja, settings.KeymapVerbs, 80, true)
		id, _, _ := threeAsks(e)
		e.must(e.st.DeleteAgentChat(context.Background(), e.request(id).ChatID))
		e.list()
		e.onRow("答えた")
		e.key(key)
		if want := map[string]string{"enter": "会話は消されています", "d": "一覧から消しました"}[key]; e.m.status != want {
			t.Errorf("%s says %q", key, e.m.status)
		}
		if !e.m.showing(overlayChatList) || e.request(id).SeenAt.IsZero() || len(e.m.chatList.asks) != 2 {
			t.Errorf("%s: %v, seen %v, %d left", key, e.m.overlay, e.request(id).SeenAt, len(e.m.chatList.asks))
		}
	}
}

// d cancels one that has not ended without asking, and takes one given back off the list; one
// that ended just before is not cancelled, and says how it ended.
func TestChatAskDrop(t *testing.T) {
	t.Parallel()
	e := newWatch(t, i18n.Ja, settings.KeymapVerbs, 120, true)
	_, waiting, returned := threeAsks(e)
	e.list()
	e.onRow("戻された")
	e.key("d")
	if e.request(returned).SeenAt.IsZero() || len(e.m.chatList.asks) != 2 {
		t.Errorf("the one given back: %+v, %d left", e.request(returned).SeenAt, len(e.m.chatList.asks))
	}
	e.onRow("待っている")
	e.key("d")
	if e.request(waiting).State != agentwatch.Cancelled || len(e.m.chatList.asks) != 1 || e.m.status != "取り消しました。もう始まった作業は止まりません" {
		t.Errorf("the one waiting: %v, %d left, %q", e.request(waiting).State, len(e.m.chatList.asks), e.m.status)
	}

	late := e.asks(app.AskScopeTask, "speed", "ページの読み込みを速くする", "次は")
	e.tick()
	e.onRow("待っている")
	e.ends(late, "はい。", "")
	e.key("d")
	if e.request(late).State != agentwatch.Answered || e.m.status != "取り消せませんでした。もう終わっています" {
		t.Errorf("%v %q", e.request(late).State, e.m.status)
	}
	if a, _ := e.m.chatList.row(e.m.chatList.cursor); a.req.ID != late || a.req.State != agentwatch.Answered {
		t.Errorf("the cursor is on %+v", a.req)
	}
}

// Two answers in a conversation deleted elsewhere are one row, which enter and d take off.
func TestChatAskDeletedTwoAnswers(t *testing.T) {
	t.Parallel()
	for _, key := range []string{"enter", "d"} {
		e := newWatch(t, i18n.Ja, settings.KeymapVerbs, 120, true)
		first, _, _ := threeAsks(e)
		chat := e.request(first).ChatID
		e.ends(e.follows("login", chat, "続き"), "はい。", "")
		e.must(e.st.DeleteAgentChat(context.Background(), chat))
		e.tick()
		e.list()
		n := e.m.chatList.rows()
		e.onRow("答えた")
		e.key(key)
		if got := e.m.chatList.rows(); got != n-1 {
			t.Errorf("%s: %q: %d rows, were %d", key, e.m.status, got, n)
		}
	}
}

// How a request ended is not told while the footer or a window asks something or something
// is moved, and is not lost.
func TestAskWatchNotToldWhileAsked(t *testing.T) {
	t.Parallel()
	for name, on := range map[string]func(m *Model){
		"proposals y/n":   func(m *Model) { m.openOverlay(overlayProposals); m.proposals.confirm = true },
		"approval edit":   func(m *Model) { m.openOverlay(overlayWaiting); m.apv.screen = &approvalView{edit: &apvEdit{}} },
		"approval number": func(m *Model) { m.openOverlay(overlayWaiting); m.apv.screen = &approvalView{ask: "e"} },
		"passkey y/n":     func(m *Model) { m.wk = &webKeys{ask: "?"} },
		"arrive y/n":      func(m *Model) { m.arrive.askFor = &arrival{} },
		"keys notice":     func(m *Model) { m.keysWin = true },
		"section move":    func(m *Model) { m.secMove = &sectionMove{} },
		"task move":       func(m *Model) { m.taskMove = &taskMove{} },
	} {
		e := ended(t)
		on(e.m)
		e.m.readAgentsNow()
		e.m.tellRequestEnd()
		if e.m.status != "" || len(e.m.agents.mine) != 1 {
			t.Errorf("%s: told meanwhile: %q, %d left to tell", name, e.m.status, len(e.m.agents.mine))
		}
	}
}

// The list follows what happens while it is open, the cursor on the same row; also under the
// help over it.
func TestChatAskFollows(t *testing.T) {
	t.Parallel()
	e := newWatch(t, i18n.Ja, settings.KeymapVerbs, 120, true)
	_, waiting, _ := threeAsks(e)
	e.list()
	e.onRow("戻された")
	row, _ := e.m.chatList.row(e.m.chatList.cursor)
	e.asks(app.AskScopeTask, "speed", "ページの読み込みを速くする", "次は")
	e.tick()
	if a, _ := e.m.chatList.row(e.m.chatList.cursor); len(e.m.chatList.asks) != 4 || a.req.ID != row.req.ID {
		t.Errorf("%d requests, the cursor on %+v", len(e.m.chatList.asks), a.req)
	}
	e.key("?")
	e.ends(waiting, "はい。", "")
	e.tick()
	e.key("esc")
	e.onRow("トップページ") // (an older conversation about it is still a row of its own)
	n := 0
	for _, a := range e.m.chatList.asks {
		if a.req.State == agentwatch.Answered {
			n++
		}
	}
	if n != 2 {
		t.Errorf("%d answered:\n%s", n, e.screen())
	}
}

// / looks in the requests too, and this target's tab has its own only.
func TestChatAskFindAndTab(t *testing.T) {
	t.Parallel()
	e := newWatch(t, i18n.Ja, settings.KeymapVerbs, 120, true)
	threeAsks(e)
	e.list()
	e.key("/")
	e.typeText("遅れそう")
	if v := &e.m.chatList; len(v.asks) != 1 || v.asks[0].req.TargetGID != "top" {
		t.Errorf("found %+v", v.asks)
	}
	e.key("esc", "esc")
	e.m.openChatList("login", false)
	e.key("tab")
	if v := &e.m.chatList; len(v.asks) != 1 || v.nTarget != 3 || v.rows() != 3 {
		t.Errorf("%d requests, %d of %d", len(v.asks), v.rows(), v.nTarget)
	}
}

// Requests going on with one conversation: the turn awaited is counted, and answers in one
// conversation are one row.
func TestChatAsks(t *testing.T) {
	t.Parallel()
	chats := []readmodel.AgentChatSummary{{ID: "c1", Turns: 2}, {ID: "c2", Turns: 3}, {ID: "c3", Turns: 1}}
	req := func(id string, st agentwatch.RequestState, chat string, seen time.Time) agentwatch.Request {
		return agentwatch.Request{ID: id, State: st, ChatID: chat, SeenAt: seen}
	}
	asks, rest := chatAsks([]agentwatch.Request{
		req("open", agentwatch.Taken, "c1", time.Time{}), req("new", agentwatch.Waiting, "", time.Time{}),
		req("a2", agentwatch.Answered, "c2", time.Time{}), req("a1", agentwatch.Answered, "c2", time.Time{}),
		req("gone", agentwatch.Answered, "cx", time.Time{}), req("seen", agentwatch.Answered, "c3", boardNow),
		req("cancelled", agentwatch.Cancelled, "c3", time.Time{}), req("back", agentwatch.Returned, "c3", time.Time{}),
	}, chats)
	got := ""
	for _, a := range asks {
		got += fmt.Sprintf("%s:%s:%d ", a.req.ID, a.chat.ID, a.turns)
	}
	if got != "open::3 new::1 a2:c2:3 gone::1 back::2 " {
		t.Errorf("%q", got)
	}
	if len(rest) != 2 || rest[0].ID != "c1" || rest[1].ID != "c3" {
		t.Errorf("%+v", rest)
	}
}

// The detail says under the name what was asked about the task, until it is seen.
func TestDetailAsked(t *testing.T) {
	t.Parallel()
	eachSize(t, func(t *testing.T, l i18n.Lang, w int) {
		e := newWatch(t, l, settings.KeymapVerbs, w, true)
		pick := func(ja, en string) string { return map[i18n.Lang]string{i18n.Ja: ja, i18n.En: en}[l] }
		// (beside the list of 120 columns the detail is 32 wide: as the list of the
		// conversations says it)
		said := func(ja, en, shortJa, shortEn string) {
			t.Helper()
			if w == 120 {
				ja, en = shortJa, shortEn
			}
			e.wantOnScreen(pick(ja, en))
		}
		e.watches(1, "claude-code", "app", 3*time.Minute)
		e.asks(app.AskScopeTask, "top", "別のタスク", "別の頼み")
		e.asks(app.AskScopeProject, seeWeb, "Web サイト改修", "全体")
		e.key("tab")
		e.tick()
		if s := strings.SplitN(e.screen(), "\n", 2)[1]; strings.Contains(s, "AI claude") {
			t.Errorf("one of others is said:\n%s", s)
		}
		id := e.asks(app.AskScopeTree, "login", "ログイン画面の文言を直す", "次は")
		e.after(2*time.Minute, 1)
		said("◉ AI claude-code に頼んでいます (2 分)", "◉ Asked AI claude-code (2m)", "◉ 待っている 2 分 AI claude-code", "◉ Asked AI claude-code (2m)")
		e.widths("asked")
		e.after(time.Minute) // (no beat: gone)
		said("AI claude-code に頼みましたが、いなくなりました", "Asked AI claude-code, which is gone", "いなくなった AI claude-code", "gone AI claude-code")
		e.beat(1)
		e.ends(id, "はい。", "")
		e.tick()
		at := e.now.Format("15:04")
		said("答え: AI claude-code が "+at+" に答えました  space g c で読む", "Answer: AI claude-code answered at "+at+"  space g c reads it",
			"答えた "+at+" AI claude-code", "answered "+at+" AI claude-code")
		e.widths("answered")
		e.openChat(t)
		e.key("esc")
		if s := e.screen(); strings.Contains(s, "AI claude-code") {
			t.Errorf("seen, and still said:\n%s", s)
		}
		id = e.asks(app.AskScopeTask, "login", "ログイン画面の文言を直す", "次は")
		e.ends(id, "", "できません")
		e.tick()
		said("戻されました: AI claude-code が "+at+" に戻しました", "Given back: AI claude-code, at "+at,
			"戻された "+at+" AI claude-code", "given back "+at+" AI claude-code")
		id = e.asks(app.AskScopeTask, "login", "ログイン画面の文言を直す", "次は") // (the newest one only)
		e.must(e.st.RefuseAgentRequest(context.Background(), id, watcherNo(1), "ありません", e.now))
		e.tick()
		said("戻されました: AI claude-code に渡せませんでした", "Given back: AI claude-code could not be given it",
			"戻された "+at+" AI claude-code", "given back "+at+" AI claude-code")
		if s := e.screen(); strings.Count(s, "AI claude") != 1 {
			t.Errorf("not one is said:\n%s", s)
		}
		e.asks(app.AskScopeTask, "login", "ログイン画面の文言を直す", "次は")
		e.after(11*time.Minute, 1)
		said("期限切れ: AI claude-code への頼みごと", "Expired: the request to AI claude-code", "期限切れ AI claude-code", "Expired AI claude-code")
		e.widths("expired")
		e.key("v", "f") // (over the whole screen: the name is in the header)
		e.wantOnScreen(pick("期限切れ: AI claude-code への頼みごと", "Expired: the request to AI claude-code"))
		e.widths("zoomed")
	})
}

// A TUI opened again has the requests of the one before: in the header, the list and the
// detail, though it does not tell of them in the footer.
func TestAskWatchReopened(t *testing.T) {
	t.Parallel()
	a := newWatch(t, i18n.Ja, settings.KeymapVerbs, 120, true)
	a.watches(1, "claude-code", "app", 3*time.Minute)
	a.key("@", "m")
	a.ask("enter")
	id := a.requests()[0].ID
	a.key("esc")

	b := &watchHarness{st: a.st, now: a.now}
	b.harness = verbsOn(t, a.st, i18n.Ja, settings.KeymapVerbs, 120, 34, Deps{Now: func() time.Time { return b.now }})
	b.m.status = ""
	b.tick()
	b.wantOnScreen("待っている 0 秒 AI claude-code")
	b.list()
	b.onRow("待っている")
	b.key("esc")
	b.ends(id, "はい。", "")
	b.after(time.Second, 1)
	if b.m.status != "" {
		t.Errorf("told %q", b.m.status)
	}
	b.wantOnScreen("答え 1", "答えた "+b.now.Format("15:04")+" AI claude-code")
	b.list()
	b.onRow("答えた")
	b.key("enter")
	b.wantOnScreen("はい。")
	b.key("esc")
	a.now = b.now
	a.tick()
	for name, e := range map[string]*watchHarness{"the first": a, "the second": b} {
		if s := e.screen(); strings.Contains(s, "答え 1 ") || strings.Contains(s, "答えた ") {
			t.Errorf("%s still has it:\n%s", name, s)
		}
	}
}

// The end of a request is not told while something is typed or asked, but after it.
func TestAskWatchTellsAfterTyping(t *testing.T) {
	t.Parallel()
	e := newWatch(t, i18n.Ja, settings.KeymapVerbs, 120, true)
	e.watches(1, "claude-code", "app", 3*time.Minute)
	e.key("@", "m")
	e.ask("enter")
	e.key("esc")
	e.list()
	e.key("/")
	e.take(1)
	e.answer(1, "はい。")
	e.m.status = ""
	e.after(time.Second, 1)
	if e.m.status != "" {
		t.Errorf("told while / is typed: %q", e.m.status)
	}
	e.key("esc")
	e.after(time.Second, 1)
	if !strings.Contains(e.m.status, "に答えました") {
		t.Errorf("not told after: %q", e.m.status)
	}
}

// Whatever an agent calls itself, and whatever was asked, the list and the detail keep their
// lines and columns, and drive no terminal.
func TestChatAskHostile(t *testing.T) {
	t.Parallel()
	for i, name := range []string{strings.Repeat("長い名前", 30), "a\x1b[31m\x07b\r\nc", "\u202eedoc\u2066x", "", "tui"} {
		for _, w := range []int{40, 80, 120} {
			e := newWatch(t, i18n.Ja, settings.KeymapVerbs, w, true)
			e.watches(1, name, "app", 3*time.Minute)
			id := e.asks(app.AskScopeTask, "login", name+strings.Repeat("あ", 300), strings.Repeat("問い", 200)+"\x1b[2J\u202e")
			check := func(where string) {
				t.Helper()
				e.widths(fmt.Sprint(where, i, w))
				if s := e.screen(); strings.ContainsAny(s, "\x1b\x07\r\u202e\u2066") {
					t.Errorf("%s %d: %q", where, i, s)
				}
			}
			e.key("tab")
			e.tick()
			check("detail")
			for _, width := range []int{20, 44, 200} {
				for _, s := range e.m.detailAsked(width) {
					if ansi.StringWidth(s) > width || width == 200 && ansi.StringWidth(s) > 60 {
						t.Errorf("the line in %d: %q", width, ansi.Strip(s))
					}
				}
			}
			e.list()
			check("list")
			e.onRow("待っている")
			e.openRow()
			check("waiting")
			e.key("esc")
			e.ends(id, "", "\x1b[2J\u202e"+strings.Repeat("理由", 200))
			e.m.status = ""
			e.tick()
			if n := ansi.StringWidth(e.m.status); n == 0 || n > 130 { // (the names in it are cut)
				t.Errorf("told in %d columns: %q", n, e.m.status)
			}
			e.list()
			check("returned")
		}
	}
}

// A watcher's name and lane are cut wherever they are shown.
func TestWatcherLabelCut(t *testing.T) {
	t.Parallel()
	long := strings.Repeat("x", 64)
	if n := ansi.StringWidth(watcherName("mcp:" + long)); n != watcherNameWidth {
		t.Errorf("the name is %d wide", n)
	}
	if n := ansi.StringWidth(watcherLabel("mcp:"+long, long)); n != watcherNameWidth+2+watcherLaneWidth {
		t.Errorf("the name and the lane are %d wide", n)
	}
}

// classic has none of it: neither in the list nor in the detail.
func TestChatAskClassic(t *testing.T) {
	t.Parallel()
	e := newWatch(t, i18n.Ja, settings.KeymapClassic, 120, true)
	shots := func() (out []string) {
		out = append(out, e.m.render())
		e.m.openChatList("", false)
		out = append(out, e.m.render())
		e.key("esc")
		return out
	}
	before := shots()
	e.watches(1, "claude-code", "app", time.Minute)
	id := e.asks(app.AskScopeTask, "login", "ログイン画面の文言を直す", "次は")
	e.asks(app.AskScopeTask, "top", "トップページの案を決める", "次は")
	e.must(e.st.RefuseAgentRequest(context.Background(), id, watcherNo(1), "ありません", e.now))
	e.tick()
	for i, s := range shots() {
		if s != before[i] {
			t.Errorf("screen %d changed:\n%s", i, ansi.Strip(s))
		}
	}
}

// The list in a low terminal keeps its rows.
func TestChatAskLow(t *testing.T) {
	t.Parallel()
	e := newWatch(t, i18n.Ja, settings.KeymapVerbs, 80, true)
	threeAsks(e)
	for h := 34; h >= 10; h-- {
		e.harness.send(tea.WindowSizeMsg{Width: 80, Height: h})
		e.list()
		s := e.screen()
		if !strings.Contains(s, "答えた") || len(strings.Split(s, "\n")) > h {
			t.Errorf("%d lines:\n%s", h, s)
		}
		e.key("esc")
	}
}

// TestDumpChatAsks writes these screens to the directory ASAGAO_DUMP_SCREENS, as
// TestDumpBoardScreens does the boards'.
func TestDumpChatAsks(t *testing.T) {
	dir := os.Getenv("ASAGAO_DUMP_SCREENS")
	if dir == "" {
		t.Skip("ASAGAO_DUMP_SCREENS is not set")
	}
	for _, w := range []int{80, 120} {
		e := newWatch(t, i18n.Ja, settings.KeymapVerbs, w, true)
		shot := func(name string) {
			e.must(os.WriteFile(filepath.Join(dir, fmt.Sprintf("%s-%d.txt", name, w)), []byte(e.screen()), 0o600))
		}
		threeAsks(e)
		e.key("tab")
		shot("detail-answered")
		e.list()
		shot("list")
		e.key("esc")
		e.asks(app.AskScopeTask, "login", "ログイン画面の文言を直す", "次は")
		e.after(2*time.Minute, 1)
		shot("detail-asked")
	}
}
