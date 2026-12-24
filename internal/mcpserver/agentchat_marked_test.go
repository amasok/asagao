package mcpserver

import (
	"context"
	"slices"
	"testing"
	"time"

	"github.com/amasok/asagao/internal/app"
	"github.com/amasok/asagao/internal/domain/agentchat"
	"github.com/amasok/asagao/internal/wire"
)

// A conversation about marked tasks (the TUI's, Issue #326) is read with its tasks, and
// neither asked for by a scope nor gone on with by ask_task.
func TestAgentChatMarkedIsRead(t *testing.T) {
	u := wire.UseCases(seed(t))
	gids := []string{"t2", "t1"}
	added, err := u.AgentChats(time.Now).Add(context.Background(), app.AgentChatTurn{Scope: app.AskScopeMarked, Marked: gids,
		Target: agentchat.MarkedTarget(gids), TargetName: "a / b", Question: "q", Answer: "a"})
	if err != nil {
		t.Fatal(err)
	}
	cs := connect(t, &Server{app: u.ForAgents()})
	var list ListAgentChatsOutput
	call(t, cs, "list_agent_chats", map[string]any{}, &list)
	if len(list.Chats) != 1 || list.Chats[0].Scope != "marked" || !slices.Equal(list.Chats[0].MarkedGIDs, []string{"t1", "t2"}) {
		t.Fatalf("list %+v", list.Chats)
	}
	call(t, cs, "list_agent_chats", map[string]any{"scope": "task"}, &list)
	if len(list.Chats) != 0 {
		t.Errorf("among the task ones: %+v", list.Chats)
	}
	var out ListAgentChatsOutput
	if r := call(t, cs, "list_agent_chats", map[string]any{"scope": "marked"}, &out); !r.IsError {
		t.Error("the scope marked was taken")
	}
	var got GetAgentChatOutput
	call(t, cs, "get_agent_chat", map[string]any{"chat": added.ChatID}, &got)
	if got.Scope != "marked" || len(got.MarkedGIDs) != 2 {
		t.Errorf("get %+v", got.AgentChatSummaryOutput)
	}
	if _, err := getPrompt(t, cs, "ask_task", map[string]string{"task": "t1", "question": "q", "chat": added.ChatID}); err == nil {
		t.Error("ask_task went on with it")
	}
}
