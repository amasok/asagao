package mcpserver

import (
	"context"
	"sync"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/amasok/asagao/internal/wire"
)

// concurrentCalls calls the tool n times at once with the same arguments and counts the
// calls that were not errors.
func concurrentCalls(t *testing.T, cs *mcp.ClientSession, name string, args map[string]any, n int) int {
	t.Helper()
	var wg sync.WaitGroup
	oks := make([]bool, n)
	start := make(chan struct{})
	for i := range n {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			res, err := cs.CallTool(context.Background(), &mcp.CallToolParams{Name: name, Arguments: args})
			oks[i] = err == nil && !res.IsError
		}()
	}
	close(start)
	wg.Wait()
	ok := 0
	for _, b := range oks {
		if b {
			ok++
		}
	}
	return ok
}

// Issue #194: the same confirm sent at once many times writes once.
func TestAttackAddCommentConfirmConcurrent(t *testing.T) {
	st := seed(t)
	cs := connectEn(t, &Server{app: wire.AgentUseCases(st)})
	var w WriteOutput
	mustCall(t, cs, "add_comment", map[string]any{"gid": "t1", "text": "同時", "dry_run": true}, &w)
	if ok := concurrentCalls(t, cs, "add_comment", map[string]any{"gid": "t1", "text": "同時", "confirm": w.Confirm}, 10); ok != 1 {
		t.Errorf("%d adds with one confirm, want 1", ok)
	}
	if n := opCount(t, st); n != 1 {
		t.Errorf("%d queued, want 1", n)
	}
}

// update_comment and delete_comment: the confirm is used up, also when the comment is put
// back to what it was (edited back by hand) and sent again.
func TestAttackUpdateDeleteCommentConfirmUsedOnce(t *testing.T) {
	st := seed(t)
	cs := connectEn(t, &Server{app: wire.AgentUseCases(st)})
	var added WriteOutput
	mustCall(t, cs, "add_comment", map[string]any{"gid": "t1", "text": "最初"}, &added)
	ctx := context.Background()
	d, err := st.GetTask(ctx, "t1")
	if err != nil {
		t.Fatal(err)
	}
	var gid string
	for _, s := range d.Stories {
		if s.Type == "comment" && s.CreatedBy != nil && s.CreatedBy.GID == "me" && s.Text == "最初" {
			gid = s.GID
		}
	}
	if gid == "" {
		t.Skip("the seeded task shows no comment of mine")
	}
	var w WriteOutput
	mustCall(t, cs, "update_comment", map[string]any{"gid": gid, "text": "直した", "dry_run": true}, &w)
	edit := map[string]any{"gid": gid, "text": "直した", "confirm": w.Confirm}
	if ok := concurrentCalls(t, cs, "update_comment", edit, 8); ok != 1 {
		t.Errorf("%d edits with one confirm, want 1", ok)
	}
	mustCall(t, cs, "update_comment", map[string]any{"gid": gid, "text": "最初"}, nil)
	wantError(t, cs, "update_comment", edit, "confirm does not match")

	var dw WriteOutput
	mustCall(t, cs, "delete_comment", map[string]any{"gid": gid, "dry_run": true}, &dw)
	del := map[string]any{"gid": gid, "confirm": dw.Confirm}
	if ok := concurrentCalls(t, cs, "delete_comment", del, 8); ok != 1 {
		t.Errorf("%d deletes with one confirm, want 1", ok)
	}
	if ok := concurrentCalls(t, cs, "delete_comment", del, 3); ok != 0 {
		t.Errorf("%d deletes of a deleted comment", ok)
	}
}
