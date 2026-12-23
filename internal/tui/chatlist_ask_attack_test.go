package tui

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/amasok/asagao/internal/app"
	"github.com/amasok/asagao/internal/domain/agentwatch"
	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/settings"
)

// under is the row the cursor of the list is on: its request's id and conversation's id.
func (e *watchHarness) under() (req, chat string) {
	a, _ := e.m.chatList.row(e.m.chatList.cursor)
	return a.req.ID, a.chat.ID
}

// follows asks watcher 1 a second question about target, in conversation chat.
func (e *watchHarness) follows(target, chat, question string) string {
	e.t.Helper()
	r, _, err := e.m.deps.App.AgentRequests(func() time.Time { return e.now }).Create(context.Background(),
		app.NewAgentRequest{Watcher: watcherNo(1), Scope: app.AskScopeTree, Task: target, TargetName: target, Question: question, ChatID: chat})
	e.must(err)
	return r.ID
}

// Sizes from narrow and low to wide: nothing goes past the terminal, the cursor's row stays
// drawn, no id and no control character is shown, with agents whose names, lanes and
// questions are hostile.
func TestChatAskAttackSizes(t *testing.T) {
	t.Parallel()
	for _, l := range []i18n.Lang{i18n.Ja, i18n.En} {
		t.Run(fmt.Sprint(l == i18n.Ja), func(t *testing.T) {
			t.Parallel()
			e := newWatch(t, l, settings.KeymapVerbs, 80, true)
			bad := "a\r\n\t\x1b]0;x\x07\u202e" + strings.Repeat("長", 40)
			lane := strings.Repeat("lane_", 12)
			e.watches(1, "claude-code", lane, 3*time.Minute)
			for n := 2; n <= 6; n++ {
				e.watches(n, bad, lane, time.Duration(n)*time.Minute)
			}
			var ids []string
			for i, target := range []string{"login", "top", "speed", "login", "top"} {
				ids = append(ids, e.asks(app.AskScopeTask, target, fmt.Sprintf("Z%d %s", i, bad), "1行目\n2行目\t"+bad))
			}
			e.ends(ids[0], "はい。", "")
			e.ends(ids[1], "", "理由")
			for _, w := range []int{40, 50, 60, 80, 120} {
				for _, h := range []int{8, 10, 14, 24, 34} {
					e.harness.send(tea.WindowSizeMsg{Width: w, Height: h})
					e.tick()
					e.list()
					for _, key := range []string{"g", "j", "j", "j", "j", "G", "k"} {
						e.key(key)
						where := fmt.Sprintf("%dx%d after %s at %d", w, h, key, e.m.chatList.cursor)
						e.widths(where)
						s := e.screen()
						if strings.ContainsAny(s, "\x07\r\t\u202e") || strings.Contains(e.m.render(), "\x1b]0;") {
							t.Errorf("%s: a control character: %q", where, s)
						}
						if n := len(strings.Split(s, "\n")); n > h {
							t.Errorf("%s: %d lines", where, n)
						}
						a, ok := e.m.chatList.row(e.m.chatList.cursor)
						if !ok {
							t.Fatalf("%s: no row", where)
						}
						word, _ := e.m.askState(a.req)
						if h >= 14 && a.req.ID != "" && !strings.Contains(s, word) {
							t.Errorf("%s: the state %q of the row is not drawn:\n%s", where, word, s)
						}
					}
					e.key("esc")
				}
			}
		})
	}
}

// The question of d stays about the conversation it was asked about, whatever comes to the
// list meanwhile.
func TestChatAskAttackConfirmWhileChanging(t *testing.T) {
	t.Parallel()
	e := newWatch(t, i18n.Ja, settings.KeymapVerbs, 120, true)
	answered, waiting, _ := threeAsks(e)
	chat := e.request(answered).ChatID
	e.list()
	e.onRow("答えた")
	e.key("d")
	if e.m.waiting.ask == nil {
		t.Fatal("not asked")
	}
	late := e.asks(app.AskScopeTask, "speed", "ページの読み込みを速くする", "次は")
	e.ends(waiting, "はい。", "")
	e.tick()
	e.settle()
	e.key("y")
	chats := e.m.deps.App.AgentChats(e.m.deps.Now)
	if _, err := chats.Get(context.Background(), chat); err == nil {
		t.Error("the conversation asked about is still there")
	}
	if _, err := chats.Get(context.Background(), e.request(waiting).ChatID); err != nil {
		t.Errorf("another conversation was deleted: %v", err)
	}
	if !e.request(waiting).SeenAt.IsZero() || e.request(late).State != agentwatch.Waiting {
		t.Errorf("others were touched: %+v %v", e.request(waiting).SeenAt, e.request(late).State)
	}
}

// A conversation with a follow-up awaited is two rows: d on the request's cancels it only,
// and the cursor on the conversation's row goes with it into the answer's row.
func TestChatAskAttackFollowUp(t *testing.T) {
	t.Parallel()
	e := newWatch(t, i18n.Ja, settings.KeymapVerbs, 120, true)
	first, _, _ := threeAsks(e)
	chat := e.request(first).ChatID
	e.list()
	e.onRow("答えた")
	e.key("d")
	e.settle()
	e.key("n", "enter", "esc") // (seen)
	next := e.follows("login", chat, "続き")
	e.tick()
	e.list()
	e.key("G")
	found := false
	for range e.m.chatList.rows() {
		if _, c := e.under(); c == chat {
			found = true
			break
		}
		e.key("k")
	}
	if !found {
		t.Fatalf("the conversation has no row of its own:\n%s", e.screen())
	}
	e.ends(next, "はい。", "")
	e.tick()
	if r, c := e.under(); r != next || c != chat {
		t.Errorf("the cursor is on %q %q:\n%s", r, c, e.screen())
	}
}

// The cursor stays on its request while / narrows the list and tab turns it, as requests
// come.
func TestChatAskAttackCursorFiltered(t *testing.T) {
	t.Parallel()
	e := newWatch(t, i18n.Ja, settings.KeymapVerbs, 120, true)
	_, _, returned := threeAsks(e)
	e.list()
	e.key("/")
	e.typeText("次に何を")
	e.asks(app.AskScopeTask, "speed", "ページの読み込みを速くする", "次に何をするか")
	e.tick()
	e.asks(app.AskScopeTask, "speed", "ページの読み込みを速くする", "別の話")
	e.tick()
	if r, _ := e.under(); r != returned {
		t.Fatalf("not on the one given back:\n%s", e.screen())
	}
	e.asks(app.AskScopeTask, "speed", "ページの読み込みを速くする", "次に何をまず")
	e.tick()
	if r, _ := e.under(); r != returned || e.m.chatList.rows() != 4 {
		t.Errorf("on %q, %d rows:\n%s", r, e.m.chatList.rows(), e.screen())
	}
}

// Rows going away from the list leave the cursor on a row.
func TestChatAskAttackRowsGo(t *testing.T) {
	t.Parallel()
	e := newWatch(t, i18n.Ja, settings.KeymapVerbs, 120, true)
	e.watches(1, "claude-code", "app", time.Minute)
	var ids []string
	for _, target := range []string{"login", "top", "speed"} {
		ids = append(ids, e.asks(app.AskScopeTask, target, target, "次は"))
	}
	e.tick()
	e.list()
	e.key("/")
	e.typeText("次は")
	e.key("enter", "G")
	for n, id := range ids {
		e.must(e.m.agentRequests().Cancel(context.Background(), id))
		e.tick()
		if left := len(ids) - n - 1; e.m.chatList.rows() != left || left > 0 && e.m.chatList.cursor >= left {
			t.Errorf("%d rows, the cursor %d", e.m.chatList.rows(), e.m.chatList.cursor)
		}
	}
	e.key("d", "enter", "j", "k", "G")
	if e.m.waiting.ask != nil || !e.m.showing(overlayChatList) || e.m.chatList.cursor != 0 {
		t.Errorf("an empty list did something:\n%s", e.screen())
	}
}

// A result seen on another screen leaves the open list at the next read.
func TestChatAskAttackSeenElsewhere(t *testing.T) {
	t.Parallel()
	e := newWatch(t, i18n.Ja, settings.KeymapVerbs, 120, true)
	_, _, returned := threeAsks(e)
	e.list()
	e.must(e.m.agentRequests().See(context.Background(), returned))
	e.tick()
	if len(e.m.chatList.asks) != 2 || strings.Contains(e.screen(), "戻された") {
		t.Errorf("%d requests:\n%s", len(e.m.chatList.asks), e.screen())
	}
}

// An answer of another day says its date, not a time that reads as today's.
func TestChatAskAttackOtherDay(t *testing.T) {
	t.Parallel()
	e := newWatch(t, i18n.Ja, settings.KeymapVerbs, 120, true)
	e.now = time.Date(2026, 12, 2, 23, 59, 0, 0, time.Local)
	e.watches(1, "claude-code", "app", time.Minute)
	answered := e.asks(app.AskScopeTask, "login", "login", "次は")
	back := e.asks(app.AskScopeTask, "top", "top", "次は")
	e.ends(answered, "はい。", "")
	e.ends(back, "", "無理")
	e.after(2*time.Minute, 1)
	e.list()
	s := e.screen()
	for _, want := range []string{"答えた 12/2", "戻された 12/2"} {
		if !strings.Contains(s, want) {
			t.Errorf("no %q:\n%s", want, s)
		}
	}
	for _, g := range []string{"login", "top"} {
		e.m.detail.task = nil
		r, err := e.m.deps.App.Query().ReadTask(context.Background(), g)
		e.must(err)
		e.m.detail.task = r.Task
		if line := ansi.Strip(strings.Join(e.m.detailAsked(100), "")); !strings.Contains(line, "12/2 23:59") {
			t.Errorf("%s: %q", g, line)
		}
	}
}

// The detail says it only for a request about the task itself, alone or with what is below:
// not about its project or marked tasks, and not one cancelled.
func TestChatAskAttackDetailScope(t *testing.T) {
	t.Parallel()
	e := newWatch(t, i18n.Ja, settings.KeymapVerbs, 120, true)
	r, err := e.m.deps.App.Query().ReadTask(context.Background(), "login")
	e.must(err)
	e.m.detail.task = r.Task
	req := func(scope app.AskScope, gid string, st agentwatch.RequestState) agentwatch.Request {
		return agentwatch.Request{ID: "r", Scope: string(scope), TargetGID: gid, State: st, WatcherBy: "mcp:codex", AskedAt: e.now,
			MarkedGIDs: []string{"login"}}
	}
	for name, c := range map[string]struct {
		r    agentwatch.Request
		said bool
	}{
		"task":      {req(app.AskScopeTask, "login", agentwatch.Waiting), true},
		"tree":      {req(app.AskScopeTree, "login", agentwatch.Taken), true},
		"project":   {req(app.AskScopeProject, "login", agentwatch.Waiting), false},
		"marked":    {req(app.AskScopeMarked, "login", agentwatch.Waiting), false},
		"other":     {req(app.AskScopeTask, "top", agentwatch.Waiting), false},
		"cancelled": {req(app.AskScopeTask, "login", agentwatch.Cancelled), false},
	} {
		e.m.agents.now.Requests = []agentwatch.Request{c.r}
		if got := e.m.detailAsked(100); (len(got) == 1) != c.said {
			t.Errorf("%s: %q", name, got)
		}
	}
}

// ended is a request made on this screen, closed, that has been answered and not told yet.
func ended(t *testing.T) *watchHarness {
	t.Helper()
	e := newWatch(t, i18n.Ja, settings.KeymapVerbs, 120, true)
	e.watches(1, "claude-code", "app", 3*time.Minute)
	e.key("@", "m")
	e.ask("enter")
	e.key("esc")
	e.take(1)
	e.answer(1, "はい。")
	e.m.status = ""
	return e
}

// The end of a request waits while something is asked or typed, and is told once it is done.
func TestChatAskAttackToldAfter(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct{ on, off func(m *Model) }{
		"delete asked": {func(m *Model) { m.waiting.ask = &waitAsk{} }, func(m *Model) { m.waiting.ask = nil }},
		"picker":       {func(m *Model) { m.picker = &picker{} }, func(m *Model) { m.picker = nil }},
		"bulk asked":   {func(m *Model) { m.bulkAsk = &bulkPlan{} }, func(m *Model) { m.bulkAsk = nil }},
		"act window":   {func(m *Model) { m.act = &actWindow{} }, func(m *Model) { m.act = nil }},
		"editor":       {func(m *Model) { m.editorOpen = true }, func(m *Model) { m.editorOpen = false }},
	} {
		e := ended(t)
		c.on(e.m)
		e.m.readAgentsNow()
		e.m.tellRequestEnd()
		if e.m.status != "" {
			t.Errorf("%s: told meanwhile: %q", name, e.m.status)
		}
		c.off(e.m)
		e.m.tellRequestEnd()
		if !strings.Contains(e.m.status, "に答えました") {
			t.Errorf("%s: not told after: %q", name, e.m.status)
		}
	}
}
