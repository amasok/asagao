package store

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"github.com/amasok/asagao/internal/domain/agentwatch"
)

// Migration 52 leaves the watcher and the request made to it as they were: it can still be
// taken after it.
func TestReadOnlyMigrationKeepsRequests(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "store.db")
	s := openNew(t, path)
	now := time.Now()
	must(t, s.PutWatcher(ctx, mcpWatcher(1), now))
	before, err := s.AddAgentRequest(ctx, askOf(1, ""), "", now)
	must(t, err)
	rollbackTo(t, s.db, 51)
	must(t, s.Close())
	s, err = Open(ctx, path)
	must(t, err)
	defer s.Close()
	after, err := s.AgentRequest(ctx, before.ID)
	must(t, err)
	if after.State != agentwatch.Waiting || after.Question != before.Question || after.Watcher != before.Watcher {
		t.Fatalf("%+v", after)
	}
	_, err = s.TakeAgentRequest(ctx, before.ID, watcherID(1), false, now)
	must(t, err)
}
