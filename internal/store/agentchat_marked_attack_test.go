package store

import (
	"context"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/amasok/asagao/internal/readmodel"
)

// A conversation kept before migration 49 (marked_gids) stays what it was: of its scope,
// with no marked tasks, and found as the latest of its target.
func TestMarkedMigrationKeepsConversations(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "store.db")
	idx := -1
	for i, m := range migrations {
		if strings.Contains(m, "ADD COLUMN marked_gids") {
			idx = i
		}
	}
	if idx < 0 {
		t.Fatal("no migration adds marked_gids")
	}
	newFile(t, path)
	st, err := Open(ctx, path)
	must(t, err)
	a, err := st.AddAgentChatTurn(ctx, chatTurn("", "前の質問"), time.Now())
	must(t, err)
	rollbackTo(t, st.db, idx)
	st.Close()

	st, err = Open(ctx, path)
	must(t, err)
	defer st.Close()
	ch, err := st.AgentChat(ctx, a.ChatID)
	must(t, err)
	in := chatTurn("", "q")
	if ch.Scope != in.Scope || len(ch.MarkedGIDs) != 0 || len(ch.TurnList) != 1 || ch.TurnList[0].Question != "前の質問" {
		t.Fatalf("after the migration: %+v", ch)
	}
	if id, err := st.LatestAgentChat(ctx, in.Scope, in.TargetGID); err != nil || id != a.ChatID {
		t.Fatalf("latest %q %v", id, err)
	}
	if cs, err := st.AgentChats(ctx, readmodel.AgentChatFilter{Scopes: []string{readmodel.AgentChatMarked}}); err != nil || len(cs) != 0 {
		t.Fatalf("taken for a marked one: %+v %v", cs, err)
	}
}
