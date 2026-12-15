package tui

import (
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/amasok/asagao/internal/agentask"
	"github.com/amasok/asagao/internal/app"
	"github.com/amasok/asagao/internal/readmodel"
)

// The conversation with the agent in the TUI (Issue #262, openspec/changes/archive/2026-12-15-agent-chat
// design-tui.md 5 章の段 5).

func (h *harness) chats(f readmodel.AgentChatFilter) []readmodel.AgentChatSummary {
	h.t.Helper()
	cs, err := h.m.deps.App.AgentChats(h.m.deps.Now).List(h.m.ctx, f)
	if err != nil {
		h.t.Fatal(err)
	}
	return cs
}

// askNext types question on the prompt open, sends it and delivers its answer (the fake
// agent answers at once: its release is closed).
func (h *harness) askNext(question string) {
	h.t.Helper()
	ch := h.submit(question)
	h.deliver(ch)
	if h.m.askView.phase != askAnswered {
		h.t.Fatalf("not answered: %+v", h.m.askView)
	}
}

func TestAskTabCyclesTheScopes(t *testing.T) {
	f := newFakeAsker()
	h, _ := agentHarness(t, askerOf(f))
	h.openAsk("ソファを買う")
	var got []app.AskScope
	for range 4 {
		got = append(got, h.m.prompt.ask.scope)
		h.key("tab")
	}
	want := []app.AskScope{app.AskScopeTask, app.AskScopeTree, app.AskScopeProject, app.AskScopeTask}
	if fmt.Sprint(got) != fmt.Sprint(want) {
		t.Fatalf("tab went %v, want %v", got, want)
	}
	h.key("tab") // the project (after task, tree)
	if p := h.m.prompt.input.Prompt; !strings.Contains(p, "プロジェクト ▸ 新居プロジェクト") || !strings.Contains(p, "件)") {
		t.Errorf("the prompt does not say the project and its count: %q", p)
	}
}

func TestAskTabSkipsTheProjectOfATaskWithNone(t *testing.T) {
	tn := askTaskTarget(readmodel.TaskSummary{GID: "t9", Name: "x"}, app.AskScopeTask)
	if got := tn.scopes(); fmt.Sprint(got) != fmt.Sprint([]app.AskScope{app.AskScopeTask, app.AskScopeTree}) {
		t.Fatalf("scopes of a task without a project: %v", got)
	}
}

func TestAskFromTheSidebarIsTheProjectFixed(t *testing.T) {
	f := newFakeAsker()
	f.ans = agentask.Answer{Text: "P"}
	close(f.release)
	h, _ := agentHarness(t, askerOf(f))
	h.m.focus = paneSidebar
	for i, s := range h.m.scopes {
		if s.project == "p1" {
			h.m.scopeCursor = i
		}
	}
	h.space()
	h.key(".")
	if h.m.prompt.mode != promptAsk || h.m.prompt.ask.scope != app.AskScopeProject || h.m.prompt.ask.project != "p1" {
		t.Fatalf("space . in the sidebar: %+v (%s)", h.m.prompt.ask, h.m.status)
	}
	h.key("tab")
	if h.m.prompt.ask.scope != app.AskScopeProject {
		t.Fatalf("tab switched the sidebar's project to %s", h.m.prompt.ask.scope)
	}
	h.askNext("what is missing")
	if !strings.Contains(f.lastText(), "新居プロジェクト") {
		t.Errorf("the project was not asked about:\n%s", f.lastText())
	}
	cs := h.chats(readmodel.AgentChatFilter{})
	if len(cs) != 1 || cs[0].Scope != "project" || cs[0].TargetGID != "p1" {
		t.Fatalf("kept: %+v", cs)
	}
	if strings.Contains(h.footer(), "d ") {
		t.Errorf("d is offered for a project:\n%s", h.footer())
	}
}

func TestAskOnPassesTheTurnsSoFar(t *testing.T) {
	f := newFakeAsker()
	h, _ := agentHarness(t, askerOf(f))
	h.askAndAnswer(f, "ソファを買う", agentask.Answer{Text: "FIRST-ANSWER"})
	if cs := h.chats(readmodel.AgentChatFilter{}); len(cs) != 1 || cs[0].Turns != 1 || cs[0].TargetGID != "t1" {
		t.Fatalf("the first turn was not kept: %+v", cs)
	}
	f.ans = agentask.Answer{Text: "SECOND-ANSWER"}
	h.key("a")
	if p := h.m.prompt.input.Prompt; !strings.Contains(p, "続けて聞く (2 回目)") {
		t.Fatalf("a: the prompt is %q", p)
	}
	h.key("tab") // (no effect going on)
	if h.m.prompt.ask.scope != app.AskScopeTask {
		t.Fatalf("tab switched the scope going on")
	}
	h.askNext("and then")
	text := f.lastText()
	if !strings.Contains(text, "FIRST-ANSWER") || !strings.Contains(text, "summarize") {
		t.Fatalf("the second question lacks the first turn:\n%s", text)
	}
	cs := h.chats(readmodel.AgentChatFilter{})
	if len(cs) != 1 || cs[0].Turns != 2 {
		t.Fatalf("the second turn did not go on in the conversation: %+v", cs)
	}
	s := h.screen()
	if !strings.Contains(s, "▸ 1 回目「summarize」") || !strings.Contains(s, "▾ 2 回目「and then」") || !strings.Contains(s, "SECOND-ANSWER") {
		t.Fatalf("the screen does not fold the older turn:\n%s", s)
	}
}

func TestAskBracketsOpenTurnsAndDPutsTheOpenOne(t *testing.T) {
	f := newFakeAsker()
	h, _ := agentHarness(t, askerOf(f))
	h.askAndAnswer(f, "ソファを買う", agentask.Answer{Text: "FIRST-ANSWER"})
	f.ans = agentask.Answer{Text: "SECOND-ANSWER"}
	h.key("a")
	h.askNext("and then")
	h.key("[")
	if h.m.askView.open != 0 || !strings.Contains(h.screen(), "FIRST-ANSWER") || strings.Contains(h.screen(), "SECOND-ANSWER") {
		t.Fatalf("[ did not open the first turn:\n%s", h.screen())
	}
	h.key("[") // (stays on the first)
	h.key("]", "[")
	h.key("d")
	cs := h.threadCommentsOf("t1")
	if len(cs) != 1 || !strings.Contains(cs[0].TextMD, "FIRST-ANSWER") {
		t.Fatalf("d did not put the open turn's answer: %+v", cs)
	}
}

func TestAskBracketThenDPutsTheSecondTurn(t *testing.T) {
	f := newFakeAsker()
	h, _ := agentHarness(t, askerOf(f))
	h.askAndAnswer(f, "ソファを買う", agentask.Answer{Text: "FIRST-ANSWER"})
	f.ans = agentask.Answer{Text: "SECOND-ANSWER"}
	h.key("a")
	h.askNext("and then")
	h.key("[", "]")
	if h.m.askView.open != 1 {
		t.Fatalf("] did not open the second turn: %d", h.m.askView.open)
	}
	h.key("d")
	cs := h.threadCommentsOf("t1")
	if len(cs) != 1 || !strings.Contains(cs[0].TextMD, "SECOND-ANSWER") {
		t.Fatalf("d did not put the second turn's answer: %+v", cs)
	}
}

// A conversation deleted, or filled, elsewhere while it is shown: a starts a new one (the
// question is not refused again and again), and says so (review M1).
func TestAskOnAConversationGoneOrFullElsewhereStartsANewOne(t *testing.T) {
	for _, c := range []string{"gone", "full"} {
		t.Run(c, func(t *testing.T) {
			f := newFakeAsker()
			h, _ := agentHarness(t, askerOf(f))
			h.askAndAnswer(f, "ソファを買う", agentask.Answer{Text: "FIRST-ANSWER"})
			old := h.m.askView.chatID
			chats := h.m.deps.App.AgentChats(h.m.deps.Now)
			if c == "gone" {
				if err := chats.Delete(h.m.ctx, old); err != nil {
					t.Fatal(err)
				}
			} else {
				for i := 1; i < readmodel.MaxAgentChatTurns; i++ {
					if _, err := chats.Add(h.m.ctx, app.AgentChatTurn{ChatID: old, Scope: app.AskScopeTask, Target: "t1",
						Question: "elsewhere", Answer: "x"}); err != nil {
						t.Fatal(err)
					}
				}
			}
			f.ans = agentask.Answer{Text: "SECOND-ANSWER"}
			h.key("a")
			h.askNext("and then")
			if tn := h.m.askView.openTurn(); tn == nil || tn.err != nil || tn.answer != "SECOND-ANSWER" {
				t.Fatalf("a was refused: %+v\n%s", tn, h.screen())
			}
			if h.m.askView.chatID == "" || h.m.askView.chatID == old || !strings.Contains(h.m.status, "新しい会話に保存しました") {
				t.Fatalf("not a new conversation (%s → %s): %q", old, h.m.askView.chatID, h.m.status)
			}
			if strings.Contains(f.lastText(), "FIRST-ANSWER") {
				t.Errorf("the old conversation was passed to the new one")
			}
			ch, err := chats.Get(h.m.ctx, h.m.askView.chatID)
			if err != nil || len(ch.TurnList) != 1 {
				t.Fatalf("the new conversation: %+v %v", ch, err)
			}
		})
	}
}

// Esc while asking on goes back to the conversation's kept turns (review L5).
func TestAskEscWhileAskingOnGoesBackToTheConversation(t *testing.T) {
	f := newFakeAsker()
	h, _ := agentHarness(t, askerOf(f))
	h.askAndAnswer(f, "ソファを買う", agentask.Answer{Text: "FIRST-ANSWER"})
	f.release = make(chan struct{}) // (the next question waits)
	h.key("a")
	ch := h.submit("and then")
	f.waitStarted(t)
	h.key("esc")
	if !h.m.showing(overlayAsk) || h.m.askView.phase != askAnswered || !strings.Contains(h.screen(), "FIRST-ANSWER") {
		t.Fatalf("esc did not go back to the conversation:\n%s", h.screen())
	}
	f.waitReturned(t)
	h.deliver(ch) // (the stopped question's result is dropped)
	if len(h.m.askView.turns) != 1 {
		t.Fatalf("turns: %+v", h.m.askView.turns)
	}
	if cs := h.chats(readmodel.AgentChatFilter{}); len(cs) != 1 || cs[0].Turns != 1 {
		t.Fatalf("the stopped turn was kept: %+v", cs)
	}
}

func TestAskFailedTurnIsNotKept(t *testing.T) {
	f := newFakeAsker()
	h, _ := agentHarness(t, askerOf(f))
	h.askAndAnswer(f, "ソファを買う", agentask.Answer{Text: "FIRST-ANSWER"})
	f.err = errors.New("agent exploded")
	h.key("a")
	h.askNext("and then")
	if !strings.Contains(h.screen(), "agent exploded") || !strings.Contains(h.footer(), "a もう一度聞く") {
		t.Fatalf("the failure is not shown in its turn:\n%s", h.screen())
	}
	if cs := h.chats(readmodel.AgentChatFilter{}); len(cs) != 1 || cs[0].Turns != 1 {
		t.Fatalf("the failed turn was kept: %+v", cs)
	}
	// a asks it again (the failed turn is not passed on)
	f.err = nil
	f.ans = agentask.Answer{Text: "AGAIN"}
	h.key("a")
	if v := h.m.prompt.input.Value(); v != "and then" {
		t.Errorf("a on the failed turn did not keep its question: %q", v)
	}
	h.askNext("")
	if strings.Contains(f.lastText(), "agent exploded") {
		t.Errorf("the failed turn was passed on")
	}
	if cs := h.chats(readmodel.AgentChatFilter{}); len(cs) != 1 || cs[0].Turns != 2 {
		t.Fatalf("asked again: %+v", cs)
	}
}

// seedChat keeps a conversation of n turns about task g.
func (h *harness) seedChat(g, name string, n int) string {
	h.t.Helper()
	chats := h.m.deps.App.AgentChats(h.m.deps.Now)
	id := ""
	for i := range n {
		added, err := chats.Add(h.m.ctx, app.AgentChatTurn{ChatID: id, Scope: app.AskScopeTask, Target: g, TargetName: name,
			Agent: "claude", Question: fmt.Sprintf("Q%d", i+1), Answer: fmt.Sprintf("A%d", i+1), Took: time.Second})
		if err != nil {
			h.t.Fatal(err)
		}
		id = added.ChatID
	}
	return id
}

func TestAskFullConversationHasNoA(t *testing.T) {
	f := newFakeAsker()
	h, _ := agentHarness(t, askerOf(f))
	h.seedChat("t1", "ソファを買う", readmodel.MaxAgentChatTurns)
	h.menu(",")
	if !h.m.showing(overlayChatList) {
		t.Fatalf("space , did not open the list:\n%s", h.screen())
	}
	h.key("enter")
	if !h.m.showing(overlayAsk) || len(h.m.askView.turns) != readmodel.MaxAgentChatTurns {
		t.Fatalf("enter did not open the conversation: %+v", h.m.askView)
	}
	if strings.Contains(h.footer(), "a 続けて聞く") {
		t.Errorf("a is offered on a full conversation:\n%s", h.footer())
	}
	h.key("a")
	if h.m.prompt.mode == promptAsk || !strings.Contains(h.m.status, "30 回まで") {
		t.Errorf("a on a full conversation: %q", h.m.status)
	}
	h.key("n")
	if h.m.prompt.mode != promptAsk || h.m.prompt.ask.chat != "" {
		t.Errorf("n did not open a new conversation's prompt: %+v", h.m.prompt.ask)
	}
}

func TestAskTargetStaysWhileWaiting(t *testing.T) {
	f := newFakeAsker()
	f.ans = agentask.Answer{Text: "X"}
	h, _ := agentHarness(t, askerOf(f))
	h.openAsk("ソファを買う")
	ch := h.submit("q")
	f.waitStarted(t)
	h.m.closeOverlay(overlayAsk) // (as if another screen took its place)
	before := h.selected()
	h.key("k")
	if h.selected() == before {
		t.Fatalf("the selection did not move:\n%s", h.screen())
	}
	close(f.release)
	h.deliver(ch)
	if h.m.askView.target.task != "t1" {
		t.Fatalf("the target became %s", h.m.askView.target.task)
	}
	if cs := h.chats(readmodel.AgentChatFilter{}); len(cs) != 1 || cs[0].TargetGID != "t1" {
		t.Fatalf("kept: %+v", cs)
	}
}

func TestChatListThisOneOrAllAndDelete(t *testing.T) {
	f := newFakeAsker()
	h, _ := agentHarness(t, askerOf(f))
	h.seedChat("t2", "転居届を出す", 2)
	h.askAndAnswer(f, "ソファを買う", agentask.Answer{Text: "X"})
	h.key("l")
	if !h.m.showing(overlayChatList) || len(h.m.chatList.items) != 1 || !strings.Contains(h.screen(), "この相手: 1 / 全部: 2") {
		t.Fatalf("l: not this one's conversations:\n%s", h.screen())
	}
	h.key("tab")
	if len(h.m.chatList.items) != 2 {
		t.Fatalf("tab: %d conversations", len(h.m.chatList.items))
	}
	h.key("tab")
	id := h.m.chatList.items[0].ID
	h.key("x")
	if !strings.Contains(h.screen(), "この会話 (1 回) を消しますか (y/n)") {
		t.Fatalf("x did not ask:\n%s", h.screen())
	}
	h.key("n")
	if len(h.chats(readmodel.AgentChatFilter{})) != 2 {
		t.Fatal("n deleted it")
	}
	h.key("x", "y")
	if cs := h.chats(readmodel.AgentChatFilter{}); len(cs) != 1 || cs[0].ID == id {
		t.Fatalf("y did not delete it: %+v", cs)
	}
	if cmd := h.m.openChat(id); cmd != nil || h.m.showing(overlayAsk) && h.m.askView.chatID == id {
		t.Fatalf("a deleted conversation opened")
	}
	h.key("esc")
	if h.m.showing(overlayChatList) || h.m.showing(overlayAsk) {
		t.Errorf("esc went back to a deleted conversation")
	}
}

func TestChatListFooterAndEnglish(t *testing.T) {
	f := newFakeAsker()
	h, _ := agentHarness(t, askerOf(f))
	h.seedChat("t1", "ソファを買う", 1)
	h.menu(",")
	foot := h.footer()
	for _, w := range []string{"enter 開く", "x 消す", "esc 閉じる"} {
		if !strings.Contains(foot, w) {
			t.Errorf("the footer lacks %q:\n%s", w, foot)
		}
	}
	if strings.Contains(foot, "tab") || strings.Contains(foot, "space メニュー") {
		t.Errorf("the menu's list offers tab or the task list's keys:\n%s", foot)
	}
	if !strings.Contains(h.screen(), "30 日使わない会話は消えます") {
		t.Errorf("the list does not say conversations go:\n%s", h.screen())
	}
}
