package mcpserver

import (
	"context"
	stdsync "sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/amasok/asagao/internal/wire"
)

func toolNames(t *testing.T, cs *mcp.ClientSession) map[string]bool {
	t.Helper()
	res, err := cs.ListTools(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]bool{}
	for _, tl := range res.Tools {
		out[tl.Name] = true
	}
	return out
}

// A read-only server has neither tool; a calling of them is refused and writes nothing.
func TestPullLinkToolsReadOnly(t *testing.T) {
	st := seedPull(t)
	ro := toolNames(t, connect(t, &Server{app: wire.AgentUseCases(st), ReadOnly: true}))
	if ro["link_pull_request"] || ro["unlink_pull_request"] {
		t.Errorf("a read-only server has %v", ro)
	}
	rw := toolNames(t, connect(t, &Server{app: wire.AgentUseCases(st)}))
	if !rw["link_pull_request"] || !rw["unlink_pull_request"] {
		t.Errorf("a writing server lacks them: %v", rw)
	}
	cs := connect(t, &Server{app: wire.AgentUseCases(st), ReadOnly: true})
	res, err := cs.CallTool(context.Background(), &mcp.CallToolParams{Name: "link_pull_request",
		Arguments: map[string]any{"task": prTask, "pull_request": "amasok/asagao#1"}})
	if err == nil && !res.IsError {
		t.Error("called a tool a read-only server does not have")
	}
	if got, _ := st.GitHubLinkedTasks(context.Background(), "gh:PR_1"); len(got) != 0 {
		t.Errorf("linked: %v", got)
	}
}

// Calls at the same time: exactly the limit gets through, the rest are refused.
func TestCallWindowConcurrent(t *testing.T) {
	var w callWindow
	now := time.Date(2026, 12, 2, 9, 0, 0, 0, time.UTC)
	var ok atomic.Int32
	var wg stdsync.WaitGroup
	for range 200 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if w.take(now, linkCallsPerHour) {
				ok.Add(1)
			}
		}()
	}
	wg.Wait()
	if ok.Load() != linkCallsPerHour {
		t.Errorf("%d calls got through", ok.Load())
	}
}

// The hour is counted from each call: 59m59s is still inside, 60m is out; and the calls
// refused are not counted (a refusal does not push the window on).
func TestCallWindowEdges(t *testing.T) {
	var w callWindow
	t0 := time.Date(2026, 12, 2, 9, 0, 0, 0, time.UTC)
	if !w.take(t0, 1) {
		t.Fatal("first")
	}
	for i := range 10 {
		if w.take(t0.Add(time.Duration(i+1)*5*time.Minute), 1) {
			t.Fatalf("let through at +%d min", (i+1)*5)
		}
	}
	if w.take(t0.Add(time.Hour-time.Second), 1) {
		t.Error("59m59s")
	}
	if !w.take(t0.Add(time.Hour), 1) {
		t.Error("an hour after the only call, refused calls kept it counted")
	}
}

// The clock going back (a step of the system clock) must not forget the calls made: the
// limit is of calls in the last hour, and a call "from the future" is still a call.
func TestCallWindowClockStepBack(t *testing.T) {
	var w callWindow
	t0 := time.Date(2026, 12, 2, 9, 0, 0, 0, time.UTC)
	for range 3 {
		if !w.take(t0, 3) {
			t.Fatal("within the limit")
		}
	}
	if w.take(t0.Add(-time.Minute), 3) {
		t.Error("the limit was forgotten when the clock went back")
	}
}
