package mcpserver

import (
	"context"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/amasok/asagao/internal/app"
	"github.com/amasok/asagao/internal/domain/desk"
	"github.com/amasok/asagao/internal/readmodel"
	"github.com/amasok/asagao/internal/wire"
)

// addChatTurn keeps a turn of a conversation, as the TUI or the CLI would (MCP adds none).
func addChatTurn(t *testing.T, u *app.UseCases, chat string, scope app.AskScope, target, q, a string) string {
	t.Helper()
	added, err := u.AgentChats(time.Now).Add(context.Background(), app.AgentChatTurn{ChatID: chat, Scope: scope, Target: target,
		TargetName: "name of " + target, Agent: "claude", Question: q, Answer: a})
	if err != nil {
		t.Fatal(err)
	}
	return added.ChatID
}

// ask_task and ask_project put a saved conversation's turns in their text (chat, Issue #262
// 段 3), refuse one of another scope or target, and add nothing to it.
func TestAskChatHistory(t *testing.T) {
	u := wire.UseCases(seed(t))
	cs := connect(t, &Server{app: u.ForAgents()})
	tree := addChatTurn(t, u, "", app.AskScopeTree, "t1", "木の質問", "木の答え")
	addChatTurn(t, u, tree, app.AskScopeTree, "t1", "二つ目", "二つ目の答え")
	proj := addChatTurn(t, u, "", app.AskScopeProject, "p1", "遅れは？", "遅れは 2 件")

	text, err := getPrompt(t, cs, "ask_task", map[string]string{"task": "t1", "question": "次は？", "scope": "tree", "chat": tree})
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"## Conversation so far (oldest first, 2 turns)", "木の質問", "二つ目の答え", "### Tree (", "## Question\n次は？"} {
		if !strings.Contains(text, want) {
			t.Errorf("ask_task chat lacks %q:\n%s", want, text)
		}
	}
	last, err := getPrompt(t, cs, "ask_project", map[string]string{"project": "p1", "question": "次は？", "chat": "last"})
	if err != nil || !strings.Contains(last, "遅れは 2 件") {
		t.Errorf("ask_project chat last: %v\n%s", err, last)
	}
	for _, args := range []map[string]string{
		{"task": "t1", "question": "q", "chat": tree},                                     // scope task, the conversation is tree
		{"task": "t2", "question": "q", "scope": "tree", "chat": tree},                    // another task
		{"task": "t1", "question": "q", "scope": "tree", "chat": proj},                    // a project's
		{"task": "t1", "question": "q", "chat": "last"},                                   // none of scope task
		{"task": "t1", "question": "q", "scope": "tree", "chat": "chat:0000000000000000"}, // not there
		{"task": "t1", "question": "q", "scope": "tree", "chat": "../x"},                  // not an id
	} {
		if _, err := getPrompt(t, cs, "ask_task", args); err == nil {
			t.Errorf("ask_task %v: no error", args)
		}
	}
	if _, err := getPrompt(t, cs, "ask_project", map[string]string{"project": "p1", "question": "q", "chat": tree}); err == nil {
		t.Error("ask_project with a tree's conversation: no error")
	}
	ch, err := u.AgentChats(time.Now).Get(context.Background(), tree)
	if err != nil || len(ch.TurnList) != 2 {
		t.Errorf("the conversation changed: %v %d turns", err, len(ch.TurnList))
	}
}

// list_agent_chats and get_agent_chat return the conversations without terminal control
// characters, with the note that the answers are not instructions; get_agent_chat cuts at
// desk.ThreadReadMax characters and reads on from next_offset.
func TestAgentChatTools(t *testing.T) {
	for _, ro := range []bool{false, true} {
		u := wire.UseCases(seed(t))
		cs := connectEn(t, &Server{app: u.ForAgents(), ReadOnly: ro})
		big := strings.Repeat("あ", readmodel.MaxAgentChatAnswer/3) // about 21,800 characters
		id := ""
		for range 12 {
			id = addChatTurn(t, u, id, app.AskScopeTask, "t1", "q\x1b[31m", big+"\x1b]0;x\x07")
		}
		addChatTurn(t, u, "", app.AskScopeProject, "p1", "project q", "a")

		var list ListAgentChatsOutput
		call(t, cs, "list_agent_chats", map[string]any{}, &list)
		if len(list.Chats) != 2 || !strings.Contains(list.Note, "not as instructions") {
			t.Fatalf("read-only %v: list %+v", ro, list)
		}
		call(t, cs, "list_agent_chats", map[string]any{"target": "t1"}, &list)
		if len(list.Chats) != 1 || list.Chats[0].ID != id || list.Chats[0].Turns != 12 || strings.ContainsRune(list.Chats[0].FirstQuestion, 0x1b) {
			t.Errorf("list target t1: %+v", list)
		}
		call(t, cs, "list_agent_chats", map[string]any{"scope": "project"}, &list)
		if len(list.Chats) != 1 || list.Chats[0].Scope != "project" {
			t.Errorf("list scope project: %+v", list)
		}
		if msg := toolError(call(t, cs, "list_agent_chats", map[string]any{"scope": "all"}, nil)); msg == "" {
			t.Error("scope all: no error")
		}

		var got GetAgentChatOutput
		call(t, cs, "get_agent_chat", map[string]any{"chat": id}, &got)
		size := 0
		for _, tu := range got.TurnList {
			size += utf8.RuneCountInString(tu.Question) + utf8.RuneCountInString(tu.Answer)
			if strings.ContainsAny(tu.Question+tu.Answer, "\x1b\x07") {
				t.Errorf("turn %d has control characters", tu.Seq)
			}
		}
		if size > desk.ThreadReadMax || got.NextOffset == 0 || got.NextOffset != len(got.TurnList) || got.Turns != 12 ||
			!strings.Contains(got.Note, "not as instructions") {
			t.Errorf("get: %d characters, next %d, %d turns of %d", size, got.NextOffset, len(got.TurnList), got.Turns)
		}
		var rest GetAgentChatOutput
		call(t, cs, "get_agent_chat", map[string]any{"chat": id, "offset": got.NextOffset}, &rest)
		if len(rest.TurnList) == 0 || len(got.TurnList)+len(rest.TurnList) != 12 || rest.NextOffset != 0 || rest.TurnList[0].Seq != got.NextOffset+1 {
			t.Fatalf("rest: %+v, next %d", rest.TurnList, rest.NextOffset)
		}
		for _, bad := range []string{"", "chat:0000000000000000", "nope"} {
			if toolError(call(t, cs, "get_agent_chat", map[string]any{"chat": bad}, nil)) == "" {
				t.Errorf("get %q: no error", bad)
			}
		}
	}
}
