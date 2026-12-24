package mcpserver

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"runtime"
	"slices"
	"strings"
	stdsync "sync"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/amasok/asagao/internal/app"
	"github.com/amasok/asagao/internal/domain/agentwatch"
	"github.com/amasok/asagao/internal/store"
	"github.com/amasok/asagao/internal/testsupport/poll"
	"github.com/amasok/asagao/internal/wire"
)

// Attacks on wait_for_activity (Issue #361): many calls at once, a full table of watchers,
// a store another process holds, the server's end while calls wait, a tool prefix.

// toldStore is a store that tells of the writes of the server as a watcher, and refuses them
// while refusal is set.
type toldStore struct {
	*store.Store
	// began rings before each write, putFailed after a PutWatcher that failed.
	began, putFailed bell

	mu      stdsync.Mutex
	refusal error
}

// toldServer is a watchServer on a toldStore.
func toldServer(t *testing.T) (*Server, *toldStore) {
	t.Helper()
	s, st := watchServer(t)
	told := &toldStore{Store: st}
	s.App = wire.UseCases(told)
	return s, told
}

func (s *toldStore) refuse(err error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.refusal = err
}

func (s *toldStore) write(do func() error) error {
	s.began.ring()
	s.mu.Lock()
	err := s.refusal
	s.mu.Unlock()
	if err != nil {
		return err
	}
	return do()
}

func (s *toldStore) PutWatcher(ctx context.Context, w agentwatch.Watcher, now time.Time) error {
	err := s.write(func() error { return s.Store.PutWatcher(ctx, w, now) })
	if err != nil {
		s.putFailed.ring()
	}
	return err
}

func (s *toldStore) BeatWatcher(ctx context.Context, id string, waiting int, takes bool, now time.Time) error {
	return s.write(func() error { return s.Store.BeatWatcher(ctx, id, waiting, takes, now) })
}

// bell tells whoever waits for the next time that something happens.
type bell struct {
	mu stdsync.Mutex
	c  chan struct{}
}

// next is closed when it happens the next time.
func (b *bell) next() <-chan struct{} {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.c == nil {
		b.c = make(chan struct{})
	}
	return b.c
}

func (b *bell) ring() {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.c != nil {
		close(b.c)
		b.c = nil
	}
}

// await waits for told to be closed.
func await(t *testing.T, what string, told <-chan struct{}) {
	t.Helper()
	select {
	case <-told:
	case <-time.After(30 * time.Second):
		t.Fatalf("not within 30s: %s", what)
	}
}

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
	poll.Until(t, "4 wait", func() bool { return watcherOf(t, st).Waiting == waitsAtOnce })
	cancel()
	poll.Until(t, "none waits", func() bool { return watcherOf(t, st).Waiting == 0 })
	poll.Until(t, "no goroutine waits", func() bool { return stacksOf("app.(*Activity).Wait(") == waiting })
	s.StopWatching()
	poll.Until(t, "nothing records", func() bool { return stacksOf("(*Server).recordWatching(") == recording })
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
			poll.Until(t, "they wait", func() bool { return watcherOf(t, st).Waiting > 0 })
		}
		wg.Add(1)
		go func() { defer wg.Done(); s.StopWatching() }()
		s.StopWatching()
		cancel()
		wg.Wait()
		s.StopWatching()
		// (CallTool returns when it is cancelled, before the server's side of it has ended)
		poll.Until(t, "the cancelled calls ended", func() bool {
			s.watch.mu.Lock()
			defer s.watch.mu.Unlock()
			return len(s.watch.waits) == 0
		})
		// a call that came after the end records nothing
		mustCall(t, cs, "wait_for_activity", map[string]any{"wait_sec": 1, "cursor": "l99.a0"}, nil)
		s.watch.mu.Lock()
		done := s.watch.done // (nil: no call waited before the end)
		s.watch.mu.Unlock()
		if done != nil {
			await(t, "nothing writes any more", done)
		}
		if w := watcherOf(t, st); w.ID != "" && w.Waiting > 0 && agentwatch.StateOf(w, testNow) == agentwatch.Watching {
			// (StopWatching returns after the first one only: the second may see the row)
			t.Errorf("round %d: %+v", i, w)
		}
	}
}

// With 64 watchers there the wait still works; once one is gone the next beat records it.
func TestAttackWaitWatchersFull(t *testing.T) {
	s, told := toldServer(t)
	st := told.Store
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
	for range 2 { // (the first may be the call's before)
		await(t, "the wait is refused a place", told.putFailed.next())
	}
	if mine() != nil {
		t.Fatal("recorded over the limit")
	}
	if err := st.EndWatcher(ctx, ids[0], testNow); err != nil {
		t.Fatal(err)
	}
	poll.Until(t, "recorded once there is room", func() bool { w := mine(); return w != nil && w.Waiting == 1 })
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
	s, told := toldServer(t)
	st := told.Store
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
	await(t, "the first write gives up", told.putFailed.next())
	if w := watcherOf(t, st); w.ID != "" {
		t.Fatalf("written under the lock: %+v", w)
	}
	unlock()
	poll.Until(t, "recorded after the lock", func() bool { return watcherOf(t, st).Waiting == 1 })

	unlock = lockStore(t, st.Path())
	defer unlock()
	await(t, "a beat is being written", told.began.next())
	start = time.Now()
	s.StopWatching()
	if d := time.Since(start); d > watchWriteFor+2*time.Second {
		t.Errorf("the server's end took %s", d)
	}
}

// What could not be written when a wait began (here what it is narrowed to) is written with
// a later beat, not only the beat.
func TestAttackWaitPutAgainAfterFailure(t *testing.T) {
	s, told := toldServer(t)
	st := told.Store
	s.beatEvery = 10 * time.Millisecond
	cs := connectEn(t, s)
	stop, _ := startWait(t, cs, map[string]any{"wait_sec": 600})
	poll.Until(t, "it waits", func() bool { return watcherOf(t, st).Waiting == 1 })
	stop()
	poll.Until(t, "it ended", func() bool { return watcherOf(t, st).Waiting == 0 })
	told.refuse(errors.New("the store is locked"))
	failed := told.putFailed.next()
	startWait(t, cs, map[string]any{"wait_sec": 600, "projects": []string{"p1"}})
	await(t, "the first write fails", failed)
	told.refuse(nil)
	poll.Until(t, "what it narrows to is written", func() bool {
		return slices.Equal(watcherOf(t, st).Projects, []string{"p1"})
	})
}

// With --tool-prefix a request is told with its note, which names the tool with it, and
// neither the answer nor an error says the server's watcher id.
func TestAttackWaitPrefixAndWatcherID(t *testing.T) {
	s, st := watchServer(t)
	prefix, err := ParseToolPrefix("zz_")
	if err != nil {
		t.Fatal(err)
	}
	s.ToolPrefix, s.Tools = prefix, nil
	cs := connectEn(t, s)
	call := func(args map[string]any) *mcp.CallToolResult {
		res, err := cs.CallTool(context.Background(), &mcp.CallToolParams{Name: "zz_wait_for_activity", Arguments: args})
		if err != nil {
			t.Fatal(err)
		}
		return res
	}
	call(map[string]any{"wait_sec": 1})
	id := s.watcherID()
	poll.Until(t, "it takes requests", func() bool { w := watcherOf(t, st); return w.ID == id && w.Takes })
	if _, _, err := s.App.WithDesk("tui", "").AgentRequests(func() time.Time { return testNow }).Create(context.Background(),
		app.NewAgentRequest{Watcher: id, Task: "t1", Scope: app.AskScopeTask, TargetName: "SECRET-NAME", Question: "SECRET?"}); err != nil {
		t.Fatal(err)
	}
	res := call(map[string]any{"wait_sec": 60, "lane": "x", "sources": []string{"requests", "requests"}})
	b, _ := json.Marshal(res)
	if res.IsError || !strings.Contains(string(b), "with zz_take_agent_request") || strings.Contains(string(b), "SECRET") || strings.Contains(string(b), id) {
		t.Errorf("%s", b)
	}
	for _, args := range []map[string]any{{"cursor": id}, {"lane": id}, {"sources": []string{id[:2]}}} {
		b, _ := json.Marshal(call(args))
		if strings.Contains(string(b), id) {
			t.Errorf("%v: %s", args, b)
		}
	}
}
