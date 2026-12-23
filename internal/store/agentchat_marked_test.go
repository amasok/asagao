package store

import (
	"context"
	"errors"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/amasok/asagao/internal/readmodel"
)

// The conversations about marked tasks (Issue #326, migration 49).
func TestAgentChatMarked(t *testing.T) {
	ctx := context.Background()
	s := openNew(t, filepath.Join(t.TempDir(), "store.db"))
	now := time.Date(2026, 12, 23, 9, 0, 0, 0, time.UTC)
	task, err := s.AddAgentChatTurn(ctx, chatTurn("", "タスク"), now)
	must(t, err)
	in := chatTurn("", "印")
	in.Scope, in.TargetGID, in.MarkedGIDs = readmodel.AgentChatMarked, "", []string{"t2", "t1", "t2"}
	marked, err := s.AddAgentChatTurn(ctx, in, now.Add(time.Minute))
	must(t, err)

	ch, err := s.AgentChat(ctx, marked.ChatID)
	must(t, err)
	if ch.Scope != readmodel.AgentChatMarked || ch.TargetGID != "marked:t1,t2" || !slices.Equal(ch.MarkedGIDs, []string{"t1", "t2"}) {
		t.Fatalf("chat %+v", ch.AgentChatSummary)
	}
	if ch, _ := s.AgentChat(ctx, task.ChatID); ch.Scope != "task" || ch.MarkedGIDs != nil {
		t.Errorf("a task's %+v", ch.AgentChatSummary)
	}
	for scope, want := range map[string]string{"task": task.ChatID, readmodel.AgentChatMarked: marked.ChatID} {
		cs, err := s.AgentChats(ctx, readmodel.AgentChatFilter{Scopes: []string{scope}})
		if err != nil || len(cs) != 1 || cs[0].ID != want {
			t.Errorf("scope %s: %+v %v", scope, cs, err)
		}
	}
	if id, _ := s.LatestAgentChat(ctx, "task", "marked:t1,t2"); id != "" {
		t.Errorf("the task scope finds %q", id)
	}
	if id, _ := s.LatestAgentChat(ctx, readmodel.AgentChatMarked, "marked:t1,t2"); id != marked.ChatID {
		t.Errorf("latest %q", id)
	}
	// the same tasks go on, whatever their order; others, and the task scope, do not
	in.ChatID, in.MarkedGIDs = marked.ChatID, []string{"t1", "t2"}
	if a, err := s.AddAgentChatTurn(ctx, in, now); err != nil || a.Seq != 2 {
		t.Errorf("second turn %+v %v", a, err)
	}
	in.MarkedGIDs = []string{"t1"}
	if _, err := s.AddAgentChatTurn(ctx, in, now); !errors.Is(err, ErrAgentChatOther) {
		t.Errorf("other tasks: %v", err)
	}
	other := chatTurn(marked.ChatID, "別")
	other.TargetGID = "marked:t1,t2"
	if _, err := s.AddAgentChatTurn(ctx, other, now); !errors.Is(err, ErrAgentChatOther) {
		t.Errorf("the task scope: %v", err)
	}
	in.ChatID, in.MarkedGIDs = "", nil
	if _, err := s.AddAgentChatTurn(ctx, in, now); err == nil {
		t.Error("no tasks: kept")
	}
}
