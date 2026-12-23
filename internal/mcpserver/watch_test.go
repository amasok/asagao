package mcpserver

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"slices"
	"strings"
	stdsync "sync"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/amasok/asagao/internal/app"
	"github.com/amasok/asagao/internal/domain/agentwatch"
	"github.com/amasok/asagao/internal/domain/desk"
	"github.com/amasok/asagao/internal/store"
	"github.com/amasok/asagao/internal/wire"
)

// wait_for_activity and the server as a watcher (Issue #361, openspec/changes/agent-watch
// design-wait.md).

// watchServer is a server that lists the group watch.
func watchServer(t *testing.T) (*Server, *store.Store) {
	t.Helper()
	st := seed(t)
	s := &Server{App: wire.UseCases(st), Tools: toolSet(t, "core,watch"), Lane: "app", TUIFolder: "/home/someone/asagao"}
	t.Cleanup(s.StopWatching)
	return s, st
}

// eventually fails the test when ok does not become true within 2 seconds.
func eventually(t *testing.T, what string, ok func() bool) {
	t.Helper()
	for end := time.Now().Add(2 * time.Second); !ok(); time.Sleep(5 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatalf("not within 2 seconds: %s", what)
		}
	}
}

func watcherOf(t *testing.T, st *store.Store) agentwatch.Watcher {
	t.Helper()
	ws, err := st.Watchers(context.Background())
	if err != nil || len(ws) > 1 {
		t.Fatalf("%+v, %v", ws, err)
	}
	if len(ws) == 0 {
		return agentwatch.Watcher{}
	}
	return ws[0]
}

// startWait calls wait_for_activity in the background; stop cancels the call.
func startWait(t *testing.T, cs *mcp.ClientSession, args map[string]any) (stop func(), done chan *mcp.CallToolResult) {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	done = make(chan *mcp.CallToolResult, 1)
	go func() {
		res, _ := cs.CallTool(ctx, &mcp.CallToolParams{Name: "wait_for_activity", Arguments: args})
		done <- res
	}()
	return cancel, done
}

func addRow(t *testing.T, s *Server, st *store.Store) {
	t.Helper()
	if _, err := s.App.WithDesk("tui", "").Desk(time.Now).CreateProject(context.Background(), desk.NewProject{Name: "SECRET-NAME"}); err != nil {
		t.Fatal(err)
	}
}

func TestWaitForActivity(t *testing.T) {
	s, st := watchServer(t)
	cs := connectAsEn(t, s, "claude-code")
	var out WaitForActivityOutput
	mustCall(t, cs, "wait_for_activity", map[string]any{"wait_sec": 0}, &out)
	if out.Status != app.WaitTimeout || out.Cursor == "" || watcherOf(t, st).ID != "" {
		t.Fatalf("only a look: %+v, watcher %+v", out, watcherOf(t, st))
	}
	rev, err := st.DeskRev(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	_, done := startWait(t, cs, map[string]any{"cursor": out.Cursor, "wait_sec": 60})
	eventually(t, "it watches", func() bool { return watcherOf(t, st).Waiting == 1 })
	w := watcherOf(t, st)
	if w.By != "mcp:claude-code" || w.Lane != "app" || w.Folder != "asagao" || w.Via != agentwatch.ViaMCP || w.Takes {
		t.Errorf("watcher %+v", w)
	}
	if now, _ := st.DeskRev(context.Background()); now != rev {
		t.Errorf("watching changed the desk's revision: %d, was %d", now, rev)
	}
	addRow(t, s, st)
	select {
	case res := <-done:
		b, _ := json.Marshal(res)
		if res.IsError || !strings.Contains(string(b), `"status":"activity"`) || strings.Contains(string(b), "SECRET-NAME") || strings.Contains(string(b), w.ID) {
			t.Errorf("%s", b)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the user's change did not wake it")
	}
	eventually(t, "it no longer waits", func() bool { return watcherOf(t, st).Waiting == 0 })
	// the next wait is the same watcher; the server's end forgets it
	mustCall(t, cs, "wait_for_activity", map[string]any{"cursor": out.Cursor, "wait_sec": 60}, &out)
	if len(out.Local.Items) == 0 {
		t.Errorf("%+v", out)
	}
	if got := watcherOf(t, st); got.ID != w.ID {
		t.Error("another watcher")
	}
	s.StopWatching()
	if got := watcherOf(t, st); got.ID != "" {
		t.Errorf("after the end: %+v", got)
	}
}

// A call that began and ended before it was recorded still leaves the agent at work.
func TestWaitForActivityShort(t *testing.T) {
	s, st := watchServer(t)
	cs := connectEn(t, s)
	addRow(t, s, st)
	mustCall(t, cs, "wait_for_activity", map[string]any{"cursor": "l0.a0"}, nil)
	eventually(t, "it is recorded", func() bool {
		w := watcherOf(t, st)
		return w.ID != "" && w.Waiting == 0 && agentwatch.StateOf(w, testNow) == agentwatch.Busy
	})
}

// A call cancelled and a connection closed end within 2 seconds.
func TestWaitForActivityEnds(t *testing.T) {
	s, st := watchServer(t)
	cs := connectEn(t, s)
	args := map[string]any{"wait_sec": 600}
	cancel, _ := startWait(t, cs, args)
	eventually(t, "it waits", func() bool { return watcherOf(t, st).Waiting == 1 })
	cancel()
	eventually(t, "cancelled", func() bool { return watcherOf(t, st).Waiting == 0 })

	// the client's process ends: its end of the pipes is closed
	s, st = watchServer(t)
	fromClient, toServer := io.Pipe()
	fromServer, toClient := io.Pipe()
	ran := make(chan struct{})
	go func() {
		defer close(ran)
		_ = s.New(context.Background()).Run(context.Background(), &mcp.IOTransport{Reader: fromClient, Writer: toClient})
	}()
	cs, err := mcp.NewClient(&mcp.Implementation{Name: "test", Version: "0"}, nil).Connect(context.Background(),
		&mcp.IOTransport{Reader: fromServer, Writer: toServer}, nil)
	if err != nil {
		t.Fatal(err)
	}
	startWait(t, cs, args)
	eventually(t, "it waits again", func() bool { return watcherOf(t, st).Waiting == 1 })
	toServer.Close()
	fromServer.Close()
	eventually(t, "closed", func() bool { return watcherOf(t, st).Waiting == 0 })
	select {
	case <-ran:
	case <-time.After(2 * time.Second):
		t.Error("the server still runs")
	}
}

func TestWaitForActivityAtOnce(t *testing.T) {
	s, st := watchServer(t)
	cs := connectEn(t, s)
	var stops []func()
	for range waitsAtOnce {
		stop, _ := startWait(t, cs, map[string]any{"wait_sec": 600})
		stops = append(stops, stop)
	}
	eventually(t, "4 wait", func() bool { return watcherOf(t, st).Waiting == waitsAtOnce })
	wantError(t, cs, "wait_for_activity", map[string]any{"wait_sec": 1}, "at most 4")
	stops[0]()
	eventually(t, "3 wait", func() bool { return watcherOf(t, st).Waiting == waitsAtOnce-1 })
	mustCall(t, cs, "wait_for_activity", map[string]any{"wait_sec": 1}, nil)
}

// The beat goes on while a call waits; a row deleted meanwhile is written again.
func TestWaitForActivityBeats(t *testing.T) {
	s, st := watchServer(t)
	s.beatEvery = 10 * time.Millisecond
	cs := connectEn(t, s)
	startWait(t, cs, map[string]any{"wait_sec": 600})
	eventually(t, "it waits", func() bool { return watcherOf(t, st).Waiting == 1 })
	if err := st.EndWatcher(context.Background(), watcherOf(t, st).ID, testNow); err != nil {
		t.Fatal(err)
	}
	eventually(t, "it is written again", func() bool { return watcherOf(t, st).Waiting == 1 })
}

func TestWaitForActivityRefuses(t *testing.T) {
	s, st := watchServer(t)
	cs := connectEn(t, s)
	for _, c := range []struct {
		args map[string]any
		want string
	}{
		{map[string]any{"wait_sec": -1}, "0 to 600"},
		{map[string]any{"wait_sec": 601}, "0 to 600"},
		{map[string]any{"cursor": "x"}, "cursor"},
		{map[string]any{"sources": []string{"github"}}, "requests"},
		{map[string]any{"projects": []string{"no such project"}}, "no such project"},
		{map[string]any{"lane": "a b"}, "lane"},
	} {
		wantError(t, cs, "wait_for_activity", c.args, c.want)
	}
	if watcherOf(t, st).ID != "" {
		t.Error("a refused call is recorded")
	}
	s, _ = watchServer(t)
	s.StoreMoved = func() error { return errors.New("the file was replaced") }
	wantError(t, connectEn(t, s), "wait_for_activity", map[string]any{"wait_sec": 60}, "the file was replaced")
}

func TestWaitForActivityReadOnly(t *testing.T) {
	s, st := watchServer(t)
	s.ReadOnly = true
	cs := connectEn(t, s)
	wantError(t, cs, "wait_for_activity", map[string]any{"sources": []string{"requests"}}, "read-only")
	addRow(t, s, st)
	var out WaitForActivityOutput
	mustCall(t, cs, "wait_for_activity", map[string]any{"cursor": "l0.a0"}, &out)
	if len(out.Local.Items) == 0 {
		t.Errorf("%+v", out)
	}
	eventually(t, "it is recorded", func() bool { return watcherOf(t, st).ID != "" })
	if watcherOf(t, st).Takes {
		t.Error("a read-only server takes requests")
	}
}

// The server takes requests only when both tools to do so can be called and a call waits
// for them.
func TestWatcherTakes(t *testing.T) {
	both := []string{"take_agent_request", "answer_agent_request"}
	for name, c := range map[string]struct {
		registered []string
		change     func(*Server)
		want       bool
	}{
		"both":         {both, nil, true},
		"one":          {both[:1], nil, false},
		"none":         {nil, nil, false},
		"read-only":    {both, func(s *Server) { s.ReadOnly = true }, false},
		"not allowed":  {both, func(s *Server) { s.AllowWrite = allowOf(t, "create_task") }, false},
		"not in tools": {both, func(s *Server) { s.Tools = toolSet(t, "core") }, false},
	} {
		s := &Server{registered: c.registered}
		if c.change != nil {
			c.change(s)
		}
		if got := s.takesRequests(); got != c.want {
			t.Errorf("%s: %v", name, got)
		}
	}

	s, st := watchServer(t)
	s.Tools = nil
	cs := connectEn(t, s)
	s.registered = append(slices.Clone(s.registered), both...)
	stop, _ := startWait(t, cs, map[string]any{"wait_sec": 600, "sources": []string{"local"}})
	eventually(t, "one waits", func() bool { return watcherOf(t, st).Waiting == 1 })
	if watcherOf(t, st).Takes {
		t.Error("it does not wait for requests")
	}
	startWait(t, cs, map[string]any{"wait_sec": 600})
	eventually(t, "the other takes them", func() bool { w := watcherOf(t, st); return w.Waiting == 2 && w.Takes })
	stop()
	eventually(t, "still", func() bool { w := watcherOf(t, st); return w.Waiting == 1 && w.Takes })
}

func allowOf(t *testing.T, tools ...string) *WriteAllow {
	t.Helper()
	a, err := ParseAllowWrite(tools)
	if err != nil {
		t.Fatal(err)
	}
	return a
}

// The end of the server while calls begin leaves no watcher and no panic (-race).
func TestStopWatchingWhileWaiting(t *testing.T) {
	s, st := watchServer(t)
	cs := connectEn(t, s)
	mustCall(t, cs, "wait_for_activity", map[string]any{"wait_sec": 1}, nil)
	var wg stdsync.WaitGroup
	for range 3 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			end, err := s.beginWait(agentwatch.Watcher{By: "mcp:test", Via: agentwatch.ViaMCP})
			if err == nil {
				end()
			}
		}()
	}
	s.StopWatching()
	wg.Wait()
	s.StopWatching()
	if w := watcherOf(t, st); w.ID != "" {
		t.Errorf("%+v", w)
	}
}

// The group is small enough to add (design-wait.md 1 章).
func TestWatchToolBudget(t *testing.T) {
	cs := connectEn(t, &Server{App: wire.UseCases(seed(t)), Tools: toolSet(t, "watch")})
	sizes, sum := measureTools(t, cs)
	n := utf8.RuneCountInString(groupInstructions["watch"])
	t.Logf("watch: %d tools, descriptions+schemas %d, paragraph %d", len(sizes), sum, n)
	if len(sizes) == 0 || sum > 3000 {
		t.Errorf("the group watch is %d characters, over 3000", sum)
	}
	if n > 500 {
		t.Errorf("its paragraph is %d characters, over 500", n)
	}
}
