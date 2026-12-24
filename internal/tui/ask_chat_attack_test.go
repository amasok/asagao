package tui

import (
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/amasok/asagao/internal/agentask"
	"github.com/amasok/asagao/internal/app"
	"github.com/amasok/asagao/internal/domain/desk"
	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/readmodel"
)

// Attacks on the conversation's screen and the list (Issue #262, design-tui.md 1, 2, 4, 5).

func scopesOf(h *harness) []app.AskScope {
	h.t.Helper()
	var got []app.AskScope
	for range 4 {
		got = append(got, h.m.prompt.ask.scope)
		h.key("tab")
	}
	return got
}

func TestAttackTabOnADeskTaskInADeskProject(t *testing.T) {
	f := newFakeAsker()
	h, ai := agentHarness(t, askerOf(f))
	p := ai.project("作業メモ")
	ai.task(desk.NewTask{ProjectGID: p, Name: "手順"})
	h.tick()
	h.openDeskProject("作業メモ")
	h.m.focus = paneList
	h.selectTaskNamed("手順")
	h.key("@", "@")
	if h.m.prompt.mode != promptAsk {
		t.Fatalf("@ @ on a desk task did not open the prompt (%s)", h.m.status)
	}
	got := scopesOf(h)
	want := []app.AskScope{app.AskScopeTree, app.AskScopeTask, app.AskScopeProject, app.AskScopeTree}
	if fmt.Sprint(got) != fmt.Sprint(want) {
		t.Fatalf("tab went %v, want %v", got, want)
	}
}

// A desk task always has a project (the default 作業メモ), so a task with none is an Asana
// one: tab goes task, tree and back, never to the project.
func TestAttackTabOnATaskWithoutAProjectSkipsTheProject(t *testing.T) {
	f := newFakeAsker()
	h, _ := agentHarness(t, askerOf(f))
	h.m.focus = paneList
	tk := h.m.selectedTask()
	if tk == nil {
		t.Fatal("no task selected")
	}
	cp := *tk
	cp.Memberships = nil
	h.m.openAskWindow(askTaskTarget(cp, app.AskScopeProject), "")
	h.key("@")
	if h.m.prompt.ask.scope != app.AskScopeTask {
		t.Fatalf("a project scope without a project: %s", h.m.prompt.ask.scope)
	}
	got := scopesOf(h)
	want := []app.AskScope{app.AskScopeTask, app.AskScopeTree, app.AskScopeTask, app.AskScopeTree}
	if fmt.Sprint(got) != fmt.Sprint(want) {
		t.Fatalf("tab went %v, want %v", got, want)
	}
}

func TestAttackSidebarDeskProjectAsksTheProject(t *testing.T) {
	f := newFakeAsker()
	f.ans = agentask.Answer{Text: "P"}
	close(f.release)
	h, ai := agentHarness(t, askerOf(f))
	p := ai.project("作業メモ")
	ai.task(desk.NewTask{ProjectGID: p, Name: "手順"})
	h.tick()
	for i, s := range h.m.scopes {
		if s.local && s.name == "作業メモ" {
			h.m.focus = paneSidebar
			h.run(h.m.moveScope(i - h.m.scopeCursor))
		}
	}
	h.key("@", "@")
	if h.m.prompt.mode != promptAsk || h.m.prompt.ask.scope != app.AskScopeProject || h.m.prompt.ask.project != p {
		t.Fatalf("@ @ on a desk project in the sidebar: %+v (%s)", h.m.prompt.ask, h.m.status)
	}
	h.key("tab")
	if h.m.prompt.ask.scope != app.AskScopeProject {
		t.Fatalf("tab left the project scope: %s", h.m.prompt.ask.scope)
	}
	h.askNext("何が残っている")
	cs := h.chats(readmodel.AgentChatFilter{})
	if len(cs) != 1 || cs[0].Scope != "project" || cs[0].TargetGID != p {
		t.Fatalf("kept: %+v", cs)
	}
}

func TestAttackSidebarGitHubProjectAndOtherScopesDoNotAsk(t *testing.T) {
	f := newFakeAsker()
	h, _ := agentHarness(t, askerOf(f))
	h.m.scopes = append(h.m.scopes, scope{kind: scopeProject, name: "GH", project: "gh:amasok/1", gh: &readmodel.GitHubProjectInfo{}})
	h.m.focus = paneSidebar
	h.m.scopeCursor = len(h.m.scopes) - 1
	h.key("@")
	if h.m.askWin != nil || h.m.prompt.mode == promptAsk {
		t.Fatalf("a GitHub Project's window opened")
	}
	if !strings.Contains(h.m.status, "GitHub") {
		t.Errorf("status: %q", h.m.status)
	}
	// a scope that is not a project (My Tasks)
	h.m.status = ""
	h.m.scopeCursor = 0
	h.key("@")
	if h.m.askWin != nil || h.m.prompt.mode == promptAsk {
		t.Fatalf("the window opened on %v", h.m.currentScope().kind)
	}
	if f.calls() != 0 {
		t.Fatalf("the agent was asked")
	}
}

func TestAttackMovedWhenTheConversationIsDeletedWhileWaiting(t *testing.T) {
	f := newFakeAsker()
	h, _ := agentHarness(t, askerOf(f))
	h.askAndAnswer(f, "ソファを買う", agentask.Answer{Text: "FIRST"})
	old := h.chats(readmodel.AgentChatFilter{})[0].ID
	f.release = make(chan struct{})
	f.ans = agentask.Answer{Text: "SECOND"}
	h.askOn()
	ch := h.submit("and then")
	f.waitStarted(t)
	if err := h.m.deps.App.AgentChats(h.m.deps.Now).Delete(h.m.ctx, old); err != nil {
		t.Fatal(err)
	}
	close(f.release)
	h.deliver(ch)
	cs := h.chats(readmodel.AgentChatFilter{})
	if len(cs) != 1 || cs[0].ID == old || cs[0].Turns != 1 {
		t.Fatalf("the turn did not go to a new conversation: %+v", cs)
	}
	if !strings.Contains(h.m.status, "新しい会話") {
		t.Errorf("Moved is not told: %q", h.m.status)
	}
	if h.m.askView.chatID != cs[0].ID || len(h.m.askView.turns) != 1 || !strings.Contains(h.screen(), "SECOND") {
		t.Fatalf("the screen is not the new conversation: %+v\n%s", h.m.askView, h.screen())
	}
}

func TestAttackMovedWhenTheConversationFillsWhileWaiting(t *testing.T) {
	f := newFakeAsker()
	h, _ := agentHarness(t, askerOf(f))
	h.askAndAnswer(f, "ソファを買う", agentask.Answer{Text: "FIRST"})
	id := h.chats(readmodel.AgentChatFilter{})[0].ID
	f.release = make(chan struct{})
	f.ans = agentask.Answer{Text: "LAST"}
	h.askOn()
	ch := h.submit("and then")
	f.waitStarted(t)
	chats := h.m.deps.App.AgentChats(h.m.deps.Now)
	for i := 1; i < readmodel.MaxAgentChatTurns; i++ {
		if _, err := chats.Add(h.m.ctx, app.AgentChatTurn{ChatID: id, Scope: app.AskScopeTask, Target: "t1", TargetName: "x",
			Agent: "claude", Question: "q", Answer: "a"}); err != nil {
			t.Fatal(err)
		}
	}
	close(f.release)
	h.deliver(ch)
	got := 0
	for _, c := range h.chats(readmodel.AgentChatFilter{}) {
		got += c.Turns
		if c.Turns > readmodel.MaxAgentChatTurns {
			t.Fatalf("over the most turns: %+v", c)
		}
	}
	if got != readmodel.MaxAgentChatTurns+1 {
		t.Fatalf("a turn was lost or doubled: %d", got)
	}
	if h.m.askView.chatID == id || !strings.Contains(h.m.status, "新しい会話") {
		t.Errorf("not moved: chat %s status %q", h.m.askView.chatID, h.m.status)
	}
}

func TestAttackContinuingADeletedConversationIsNotAsked(t *testing.T) {
	f := newFakeAsker()
	h, _ := agentHarness(t, askerOf(f))
	h.askAndAnswer(f, "ソファを買う", agentask.Answer{Text: "FIRST"})
	if err := h.m.deps.App.AgentChats(h.m.deps.Now).Delete(h.m.ctx, h.chats(readmodel.AgentChatFilter{})[0].ID); err != nil {
		t.Fatal(err)
	}
	before := f.calls()
	h.askOn()
	h.askNext("and then")
	if f.calls() != before {
		// the agent was asked about a conversation that is gone: acceptable only if it was kept somewhere
		if cs := h.chats(readmodel.AgentChatFilter{}); len(cs) == 0 {
			t.Fatalf("answer lost: asked, and nothing kept")
		}
	}
}

func TestAttackKeepFailureShowsTheAnswerNotKept(t *testing.T) {
	f := newFakeAsker()
	h, _ := agentHarness(t, askerOf(f))
	h.askAndAnswer(f, "ソファを買う", agentask.Answer{Text: "FIRST"})
	f.release = make(chan struct{})
	f.ans = agentask.Answer{Text: "UNSAVED-ANSWER"}
	h.askOn()
	ch := h.submit("and then")
	f.waitStarted(t)
	h.m.deps.App.AgentChats(h.m.deps.Now).Store.(interface{ Close() error }).Close()
	close(f.release)
	h.deliver(ch)
	v := &h.m.askView
	last := v.turns[len(v.turns)-1]
	if last.notKept == nil || !strings.Contains(last.answer, "UNSAVED-ANSWER") {
		t.Fatalf("the unsaved answer is not shown as not kept: %+v", v.turns)
	}
	if v.kept() != 1 || v.full() {
		t.Errorf("kept = %d", v.kept())
	}
	if !strings.Contains(h.m.status, "保存できません") || !strings.Contains(h.screen(), "UNSAVED-ANSWER") {
		t.Errorf("not told: %q\n%s", h.m.status, h.screen())
	}
}

func TestAttackFailedTurnHasNoD(t *testing.T) {
	f := newFakeAsker()
	h, _ := agentHarness(t, askerOf(f))
	h.askAndAnswer(f, "ソファを買う", agentask.Answer{Text: "FIRST"})
	f.release = make(chan struct{})
	f.err = errors.New("boom")
	h.askOn()
	ch := h.submit("again")
	f.waitStarted(t)
	close(f.release)
	h.deliver(ch)
	h.key("m")
	if cs := h.threadCommentsOf("t1"); len(cs) != 0 {
		t.Fatalf("d put a failed turn: %+v", cs)
	}
	h.key("[") // the kept first turn's answer is now open: d puts that one
	h.key("m")
	if cs := h.threadCommentsOf("t1"); len(cs) != 1 || !strings.Contains(cs[0].TextMD, "FIRST") {
		t.Fatalf("d on the kept turn: %+v", cs)
	}
}

func TestAttackThirtiethTurnFillsTheConversation(t *testing.T) {
	f := newFakeAsker()
	f.ans = agentask.Answer{Text: "LAST"}
	close(f.release)
	h, _ := agentHarness(t, askerOf(f))
	h.seedChat("t1", "ソファを買う", readmodel.MaxAgentChatTurns-1)
	h.do("agent_chats")
	h.key("enter")
	if !strings.Contains(h.footer(), "@ 続けて聞く") {
		t.Fatalf("going on is not offered at 29 turns:\n%s", h.footer())
	}
	h.askOn()
	h.askNext("the 30th")
	if got := h.chats(readmodel.AgentChatFilter{}); len(got) != 1 || got[0].Turns != readmodel.MaxAgentChatTurns {
		t.Fatalf("%+v", got)
	}
	if strings.Contains(h.footer(), "続けて聞く") {
		t.Errorf("going on is offered at 30 turns:\n%s", h.footer())
	}
	h.key("@", askGoOnKey, "enter")
	if h.m.prompt.mode == promptAsk {
		t.Fatalf("a prompt opened on a full conversation")
	}
}

func TestAttackChatListEmpty(t *testing.T) {
	f := newFakeAsker()
	h, _ := agentHarness(t, askerOf(f))
	h.do("agent_chats")
	if !h.m.showing(overlayChatList) || !strings.Contains(h.screen(), "保存した会話はありません") {
		t.Fatalf("empty list:\n%s", h.screen())
	}
	h.key("enter", "d", "j", "G", "k", "g")
	if h.m.waiting.ask != nil || h.m.showing(overlayAsk) {
		t.Fatalf("enter/d acted on nothing: %+v", h.m.chatList)
	}
	h.m.status = ""
	foot := h.footer()
	if strings.Contains(foot, "enter") || strings.Contains(foot, "d 消す") {
		t.Errorf("an empty list offers enter/d:\n%s", foot)
	}
	h.key("d", "y")
	h.key("esc")
	if h.m.showing(overlayChatList) {
		t.Fatalf("esc did not close")
	}
}

func TestAttackChatListDeleteOtherThenEscGoesBackToTheConversation(t *testing.T) {
	f := newFakeAsker()
	h, _ := agentHarness(t, askerOf(f))
	h.seedChat("t2", "転居届を出す", 2)
	h.askAndAnswer(f, "ソファを買う", agentask.Answer{Text: "KEEP-ME"})
	h.key("tab") // all
	for i, it := range h.m.chatList.items {
		if it.TargetGID == "t2" {
			h.m.chatList.cursor = i
		}
	}
	h.key("d", "y")
	if len(h.chats(readmodel.AgentChatFilter{})) != 1 {
		t.Fatalf("not deleted")
	}
	h.key("esc")
	if !h.m.showing(overlayAsk) || !strings.Contains(h.screen(), "KEEP-ME") {
		t.Fatalf("esc did not go back:\n%s", h.screen())
	}
}

func TestAttackChatListDeleteLastRowClampsTheCursor(t *testing.T) {
	f := newFakeAsker()
	h, _ := agentHarness(t, askerOf(f))
	h.seedChat("t2", "a", 1)
	h.seedChat("t3", "b", 1)
	h.do("agent_chats")
	h.key("G", "d", "y")
	if len(h.m.chatList.items) != 1 || h.m.chatList.cursor != 0 {
		t.Fatalf("cursor: %+v", h.m.chatList)
	}
	h.key("d", "y", "d", "y", "enter")
	if len(h.m.chatList.items) != 0 || h.m.showing(overlayAsk) {
		t.Fatalf("%+v", h.m.chatList)
	}
}

func TestAttackChatListTerminalControlCharacters(t *testing.T) {
	f := newFakeAsker()
	h, _ := agentHarness(t, askerOf(f))
	evil := "evil\x1b]0;pwn\x07\x1b[2J\u009b31m\u202e名"
	chats := h.m.deps.App.AgentChats(h.m.deps.Now)
	if _, err := chats.Add(h.m.ctx, app.AgentChatTurn{Scope: app.AskScopeTask, Target: "t1", TargetName: evil,
		Agent: evil, Question: "Q" + evil, Answer: "A" + evil, Took: 0}); err != nil {
		t.Fatal(err)
	}
	h.do("agent_chats")
	check := func(what string) {
		t.Helper()
		raw := h.m.render()
		for _, bad := range []string{"\x07", "\x1b]", "\x1b[2J", "\u009b"} {
			if strings.Contains(raw, bad) {
				t.Errorf("%s: the screen carries %q", what, bad)
			}
		}
	}
	check("list")
	h.key("enter")
	check("conversation")
	h.key("tab")
	check("list from the conversation")
}

func TestAttackFootersEnglish(t *testing.T) {
	f := newFakeAsker()
	h, _ := agentHarness(t, askerOf(f))
	h.m.lang = i18n.En
	h.m.width = 200
	h.seedChat("t1", "ソファを買う", 1)
	h.do("agent_chats")
	if foot := h.footer(); !strings.Contains(foot, "enter open") || !strings.Contains(foot, "d delete") || !strings.Contains(foot, "esc close") || strings.Contains(foot, "tab") {
		t.Errorf("list (space window) footer:\n%s", foot)
	}
	h.key("d")
	if foot := h.footer(); !strings.Contains(foot, "y ") || !strings.Contains(foot, "esc Cancel") || strings.Contains(foot, "enter") {
		t.Errorf("confirm footer:\n%s", foot)
	}
	h.key("n", "enter", "tab")
	h.m.status = ""
	if foot := h.footer(); !strings.Contains(foot, "tab ") || !strings.Contains(foot, "enter open") {
		t.Errorf("list from the conversation footer:\n%s", foot)
	}
	h.key("esc")
	if foot := h.footer(); !strings.Contains(foot, "@ ask on") || !strings.Contains(foot, "tab all of them") {
		t.Errorf("back on the conversation:\n%s", foot)
	}
}
