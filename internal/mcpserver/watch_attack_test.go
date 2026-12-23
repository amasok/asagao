package mcpserver

import (
	"context"
	"database/sql"
	"encoding/json"
	"runtime"
	"slices"
	"strings"
	stdsync "sync"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/amasok/asagao/internal/app"
	"github.com/amasok/asagao/internal/domain/agentwatch"
)

// Attacks on wait_for_activity (Issue #361): many calls at once, a full table of watchers,
// a store another process holds, the server's end while calls wait, a tool prefix.

func stacksOf(part string) int {
	buf := make([]byte, 1<<22)
	n := 0
	for _, g := range strings.Split(string(buf[:runtime.Stack(buf, true)]), "\n\n") {
		if strings.Contains(g, part) {
			n++
		}
	}
	return n
}

// Of many calls at once exactly 4 wait; cancelled, they leave no goroutine, and the server's
// end none either.
func TestAttackWaitManyAtOnce(t *testing.T) {
	s, st := watchServer(t)
	cs := connectEn(t, s)
	waiting, recording := stacksOf("app.(*Activity).Wait("), stacksOf("(*Server).recordWatching(")
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	const n = 16
	results := make(chan *mcp.CallToolResult, n)
	for range n {
		go func() {
			res, _ := cs.CallTool(ctx, &mcp.CallToolParams{Name: "wait_for_activity", Arguments: map[string]any{"wait_sec": 600}})
			results <- res
		}()
	}
	for range n - waitsAtOnce {
		select {
		case res := <-results:
			if res == nil || !res.IsError || !strings.Contains(toolError(res), "at most 4") {
				t.Fatalf("%+v", res)
			}
		case <-time.After(5 * time.Second):
			t.Fatal("more than 4 wait")
		}
	}
	eventually(t, "4 wait", func() bool { return watcherOf(t, st).Waiting == waitsAtOnce })
	cancel()
	eventually(t, "none waits", func() bool { return watcherOf(t, st).Waiting == 0 })
	eventually(t, "no goroutine waits", func() bool { return stacksOf("app.(*Activity).Wait(") == waiting })
	s.StopWatching()
	eventually(t, "nothing records", func() bool { return stacksOf("(*Server).recordWatching(") == recording })
}

// The server ends while calls begin, wait and are cancelled: no watcher is left (-race).
func TestAttackStopWatchingWithWaits(t *testing.T) {
	for i := range 10 {
		s, st := watchServer(t)
		s.beatEvery = time.Millisecond
		cs := connectEn(t, s)
		var wg stdsync.WaitGroup
		ctx, cancel := context.WithCancel(context.Background())
		for range 6 {
			wg.Add(1)
			go func() {
				defer wg.Done()
				_, _ = cs.CallTool(ctx, &mcp.CallToolParams{Name: "wait_for_activity", Arguments: map[string]any{"wait_sec": 600}})
			}()
		}
		if i%2 == 0 {
			eventually(t, "they wait", func() bool { return watcherOf(t, st).Waiting > 0 })
		}
		wg.Add(1)
		go func() { defer wg.Done(); s.StopWatching() }()
		s.StopWatching()
		cancel()
		wg.Wait()
		s.StopWatching()
		// a call that came after the end records nothing
		mustCall(t, cs, "wait_for_activity", map[string]any{"wait_sec": 1, "cursor": "l99.a0"}, nil)
		time.Sleep(20 * time.Millisecond)
		if w := watcherOf(t, st); w.ID != "" && w.Waiting > 0 && agentwatch.StateOf(w, testNow) == agentwatch.Watching {
			// (StopWatching returns after the first one only: the second may see the row)
			t.Errorf("round %d: %+v", i, w)
		}
	}
}

// With 64 watchers there the wait still works; once one is gone the next beat records it.
func TestAttackWaitWatchersFull(t *testing.T) {
	s, st := watchServer(t)
	s.beatEvery = 10 * time.Millisecond
	ctx := context.Background()
	var ids []string
	for range agentwatch.MaxWatchers {
		id := app.NewWatcherID()
		ids = append(ids, id)
		if err := st.PutWatcher(ctx, agentwatch.Watcher{ID: id, By: "mcp:other", Via: agentwatch.ViaMCP, Waiting: 1}, testNow); err != nil {
			t.Fatal(err)
		}
	}
	mine := func() *agentwatch.Watcher {
		ws, err := st.Watchers(ctx)
		if err != nil {
			t.Fatal(err)
		}
		if len(ws) > agentwatch.MaxWatchers {
			t.Fatalf("%d watchers", len(ws))
		}
		for _, w := range ws {
			if !slices.Contains(ids, w.ID) {
				return &w
			}
		}
		return nil
	}
	cs := connectEn(t, s)
	addRow(t, s, st)
	var out WaitForActivityOutput
	mustCall(t, cs, "wait_for_activity", map[string]any{"cursor": "l0.a0", "wait_sec": 60}, &out)
	if len(out.Local.Items) == 0 || mine() != nil {
		t.Fatalf("%+v, %+v", out, mine())
	}
	startWait(t, cs, map[string]any{"wait_sec": 600})
	time.Sleep(50 * time.Millisecond)
	if mine() != nil {
		t.Fatal("recorded over the limit")
	}
	if err := st.EndWatcher(ctx, ids[0], testNow); err != nil {
		t.Fatal(err)
	}
	eventually(t, "recorded once there is room", func() bool { w := mine(); return w != nil && w.Waiting == 1 })
}

// lockStore holds the store's write lock from another connection until the returned func.
func lockStore(t *testing.T, path string) (unlock func()) {
	t.Helper()
	db, err := sql.Open("sqlite", path+"?_pragma=busy_timeout(5000)&_txlock=immediate")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	tx, err := db.Begin()
	if err != nil {
		t.Fatal(err)
	}
	return func() { _ = tx.Rollback() }
}

// While another process holds the write lock, a wait ends on time and the server's end is
// not held for long; the record is made once the lock is gone.
func TestAttackWaitStoreLocked(t *testing.T) {
	s, st := watchServer(t)
	s.beatEvery = 10 * time.Millisecond
	cs := connectEn(t, s)
	mustCall(t, cs, "wait_for_activity", map[string]any{"wait_sec": 0}, nil)
	unlock := lockStore(t, st.Path())
	defer unlock()
	start := time.Now()
	var out WaitForActivityOutput
	mustCall(t, cs, "wait_for_activity", map[string]any{"wait_sec": 1}, &out)
	if d := time.Since(start); d > 2*time.Second || out.Status != app.WaitTimeout {
		t.Errorf("%s: %+v", d, out)
	}
	startWait(t, cs, map[string]any{"wait_sec": 600})
	time.Sleep(100 * time.Millisecond)
	if w := watcherOf(t, st); w.ID != "" {
		t.Fatalf("written under the lock: %+v", w)
	}
	unlock()
	eventually(t, "recorded after the lock", func() bool { return watcherOf(t, st).Waiting == 1 })

	unlock = lockStore(t, st.Path())
	defer unlock()
	time.Sleep(50 * time.Millisecond) // a beat is being written
	start = time.Now()
	s.StopWatching()
	if d := time.Since(start); d > watchWriteFor+2*time.Second {
		t.Errorf("the server's end took %s", d)
	}
}

// What could not be written when a wait began (here what it is narrowed to) is written with
// a later beat, not only the beat.
func TestAttackWaitPutAgainAfterFailure(t *testing.T) {
	s, st := watchServer(t)
	s.beatEvery = 10 * time.Millisecond
	cs := connectEn(t, s)
	stop, _ := startWait(t, cs, map[string]any{"wait_sec": 600})
	eventually(t, "it waits", func() bool { return watcherOf(t, st).Waiting == 1 })
	stop()
	eventually(t, "it ended", func() bool { return watcherOf(t, st).Waiting == 0 })
	unlock := lockStore(t, st.Path())
	defer unlock()
	startWait(t, cs, map[string]any{"wait_sec": 600, "projects": []string{"p1"}})
	// a beat may be under way when the call begins: both it and the first write give up
	time.Sleep(2*watchWriteFor + 500*time.Millisecond)
	unlock()
	eventually(t, "what it narrows to is written", func() bool {
		return slices.Equal(watcherOf(t, st).Projects, []string{"p1"})
	})
}

// With --tool-prefix a request is told with its note, and neither the answer nor an error
// says the server's watcher id. (take_agent_request is not a tool yet, so the prefix does
// not reach its name in the note.)
func TestAttackWaitPrefixAndWatcherID(t *testing.T) {
	s, st := watchServer(t)
	prefix, err := ParseToolPrefix("zz_")
	if err != nil {
		t.Fatal(err)
	}
	s.ToolPrefix, s.Tools = prefix, nil
	cs := connectEn(t, s)
	s.registered = append(slices.Clone(s.registered), "take_agent_request", "answer_agent_request")
	call := func(args map[string]any) *mcp.CallToolResult {
		res, err := cs.CallTool(context.Background(), &mcp.CallToolParams{Name: "zz_wait_for_activity", Arguments: args})
		if err != nil {
			t.Fatal(err)
		}
		return res
	}
	call(map[string]any{"wait_sec": 1})
	id := s.watcherID()
	eventually(t, "it takes requests", func() bool { w := watcherOf(t, st); return w.ID == id && w.Takes })
	if _, _, err := s.App.WithDesk("tui", "").AgentRequests(func() time.Time { return testNow }).Create(context.Background(),
		app.NewAgentRequest{Watcher: id, Task: "t1", Scope: app.AskScopeTask, TargetName: "SECRET-NAME", Question: "SECRET?"}); err != nil {
		t.Fatal(err)
	}
	res := call(map[string]any{"wait_sec": 60, "lane": "x", "sources": []string{"requests", "requests"}})
	b, _ := json.Marshal(res)
	if res.IsError || !strings.Contains(string(b), "take_agent_request") || strings.Contains(string(b), "SECRET") || strings.Contains(string(b), id) {
		t.Errorf("%s", b)
	}
	for _, args := range []map[string]any{{"cursor": id}, {"lane": id}, {"sources": []string{id[:2]}}} {
		b, _ := json.Marshal(call(args))
		if strings.Contains(string(b), id) {
			t.Errorf("%v: %s", args, b)
		}
	}
}
