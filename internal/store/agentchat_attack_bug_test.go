package store

import (
	"context"
	"path/filepath"
	"testing"
	"time"
)

// Two conversations made in one second, the older one gone on with last: it is the
// latest. (updated_at has a one-second resolution; a tie must not pick by creation.)
func TestAgentChatAttackLatestWithinOneSecond(t *testing.T) {
	ctx := context.Background()
	s := openNew(t, filepath.Join(t.TempDir(), "store.db"))
	now := time.Date(2026, 12, 15, 9, 0, 0, 0, time.UTC)
	a, err := s.AddAgentChatTurn(ctx, chatTurn("", "a"), now)
	must(t, err)
	_, err = s.AddAgentChatTurn(ctx, chatTurn("", "b"), now)
	must(t, err)
	_, err = s.AddAgentChatTurn(ctx, chatTurn(a.ChatID, "a2"), now.Add(500*time.Millisecond))
	must(t, err)
	id, err := s.LatestAgentChat(ctx, "task", "t1")
	must(t, err)
	if id != a.ChatID {
		t.Errorf("latest is the one made last, not the one gone on with last")
	}
}
