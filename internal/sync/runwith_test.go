package sync

import (
	"context"
	"strings"
	"testing"

	"github.com/amasok/asagao/internal/readmodel"
)

// RunWith applies its options to that sync only: the Syncer's fields stay as they were.
func TestRunWithOptionsApplyToOneSync(t *testing.T) {
	e := setupLazy(t, lazyCfg)
	var msgs []string
	res, err := e.s.RunWith(context.Background(), readmodel.SyncOptions{DeferCompleted: true,
		Progress: func(f string, _ ...any) { msgs = append(msgs, f) }})
	if err != nil {
		t.Fatal(err)
	}
	if !res.CompletedPending {
		t.Error("DeferCompleted did not reach the sync")
	}
	if len(msgs) == 0 {
		t.Error("Progress did not reach the sync")
	}
	if e.s.DeferCompleted || e.s.Progress != nil || e.s.PullOnly {
		t.Errorf("the Syncer was changed: %+v", e.s)
	}
}

// A Syncer that only pulls stays so whatever a sync is asked (the read-only MCP server).
func TestRunWithKeepsTheSyncersPullOnly(t *testing.T) {
	e := setupLazy(t, lazyCfg)
	e.s.PullOnly = true
	if _, err := e.s.RunWith(context.Background(), readmodel.SyncOptions{PullOnly: false}); err != nil {
		t.Fatal(err)
	}
	for _, l := range e.fake.requests() {
		if strings.HasPrefix(l, "POST ") || strings.HasPrefix(l, "PUT ") || strings.HasPrefix(l, "DELETE ") {
			t.Fatalf("a pull-only Syncer wrote: %s", l)
		}
	}
}
