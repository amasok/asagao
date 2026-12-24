package cli

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	usecase "github.com/amasok/asagao/internal/app"
	"github.com/amasok/asagao/internal/domain/agentwatch"
	"github.com/amasok/asagao/internal/domain/desk"
	"github.com/amasok/asagao/internal/store"
	"github.com/amasok/asagao/internal/wire"
)

// agent wait and agent list (Issue #361, openspec/changes/archive/2026-12-23-agent-watch design-wait.md).

type agentWaited struct {
	usecase.WaitResult
	Watcher string `json:"watcher"`
}

type agentWaitEnv struct {
	t     *testing.T
	path  string
	now   time.Time
	slept int
	// each is called after each wait of the command.
	each  func(n int)
	lane  string
	stdin string
	// find is the processes --parent finds (nil: the real ones).
	find func(pid int) (func() bool, error)
	// caller is the one --parent auto finds (nil: the real one).
	caller func() (int, func() bool, error)
}

func newAgentWaitEnv(t *testing.T) *agentWaitEnv {
	path := deskCLIEnv(t)
	t.Setenv(desk.ActorEnv, "agent")
	t.Setenv(envWatcherName, "")
	return &agentWaitEnv{t: t, path: path, now: time.Date(2026, 12, 23, 15, 0, 0, 0, time.UTC)}
}

func (e *agentWaitEnv) run(ctx context.Context, args ...string) (stdout, stderr string, err error) {
	e.t.Helper()
	a := &app{wiring: testWiring(), baseURL: unreachableAsana(e.t), watch: &watchHooks{
		now: func() time.Time { return e.now },
		wait: func(ctx context.Context, d time.Duration) error {
			e.now = e.now.Add(d)
			e.slept++
			if e.each != nil {
				e.each(e.slept)
			}
			return ctx.Err()
		},
		find:   e.find,
		caller: e.caller,
	}}
	cmd := newRoot(a)
	var out, errOut bytes.Buffer
	cmd.SetIn(strings.NewReader(e.stdin))
	cmd.SetOut(&out)
	cmd.SetErr(&errOut)
	cmd.SetArgs(append([]string{"agent"}, args...))
	err = cmd.ExecuteContext(ctx)
	return out.String(), errOut.String(), err
}

func (e *agentWaitEnv) wait(args ...string) agentWaited {
	e.t.Helper()
	out, errOut, err := e.run(context.Background(), append([]string{"wait", "--json"}, args...)...)
	if err != nil || errOut != "" {
		e.t.Fatalf("%v: %v %s", args, err, errOut)
	}
	return decode[agentWaited](e.t, out)
}

func (e *agentWaitEnv) store(do func(ctx context.Context, st *store.Store) error) {
	e.t.Helper()
	st, err := openStore(e.t, context.Background(), e.path)
	if err != nil {
		e.t.Fatal(err)
	}
	defer st.Close()
	if err := do(context.Background(), st); err != nil {
		e.t.Fatal(err)
	}
}

func (e *agentWaitEnv) watcher() (w agentwatch.Watcher) {
	e.t.Helper()
	e.store(func(ctx context.Context, st *store.Store) error {
		ws, err := st.Watchers(ctx)
		if len(ws) > 1 {
			e.t.Errorf("%d watchers", len(ws))
		}
		if len(ws) > 0 {
			w = ws[0]
		}
		return err
	})
	return w
}

// userWrites makes a local project as the user does in the TUI.
func (e *agentWaitEnv) userWrites() {
	e.t.Helper()
	e.store(func(ctx context.Context, st *store.Store) error {
		_, err := wire.UseCases(st).WithDesk("tui", "").Desk(time.Now).CreateProject(ctx, desk.NewProject{Name: "SECRET"})
		return err
	})
}

func TestAgentWait(t *testing.T) {
	e := newAgentWaitEnv(t)
	res := e.wait("--wait", "0")
	if res.Status != usecase.WaitTimeout || !agentwatch.IsWatcherID(res.Watcher) || e.slept != 0 || e.watcher().ID != "" {
		t.Fatalf("only a look: %+v", res)
	}
	e.each = func(n int) {
		switch n {
		case 25:
			if w := e.watcher(); w.ID != res.Watcher || w.Waiting != 1 || !w.Takes || w.By != "cli:agent" || w.Lane != "app" || w.Via != agentwatch.ViaCLI ||
				e.now.Sub(w.SeenAt) >= 2*agentwatch.BeatEvery || strings.Contains(w.Folder, "/") {
				t.Errorf("while it waits: %+v at %s", w, e.now)
			}
			e.userWrites()
		case 26:
			t.Error("the user's change did not wake it")
		}
	}
	got := e.wait("--cursor", res.Cursor, "--watcher", res.Watcher, "--lane", "app")
	if got.Status != usecase.WaitActivity || len(got.Local.Items) == 0 || got.Watcher != res.Watcher {
		t.Fatalf("%+v", got)
	}
	if w := e.watcher(); w.Waiting != 0 || agentwatch.StateOf(w, e.now) != agentwatch.Busy {
		t.Errorf("after it: %+v", w)
	}
	// the default is 10 minutes
	e.slept, e.each = 0, nil
	if got = e.wait("--cursor", got.Cursor); got.Status != usecase.WaitTimeout || e.slept != 600 {
		t.Errorf("%+v after %d", got, e.slept)
	}
}

// The text says the next command, which works as it is.
func TestAgentWaitText(t *testing.T) {
	e := newAgentWaitEnv(t)
	e.userWrites()
	next := func(out string) []string {
		t.Helper()
		_, cmd, ok := strings.Cut(out, "asagao agent ")
		if !ok || strings.Contains(out, "SECRET") {
			t.Fatalf("%q", out)
		}
		return strings.Fields(cmd)
	}
	out, _, err := e.run(context.Background(), "wait", "--cursor", "l0.a0", "--wait", "2s", "--source", "local", "--project", "新居", "--only-lane", "infra", "--include-agents", "--lane", "app")
	if err != nil {
		t.Fatal(err)
	}
	args := next(out)
	if got := strings.Join(args[:len(args)-3], " "); got != "wait --lane app --wait 2s --source local --project p1 --only-lane infra --include-agents --cursor" {
		t.Errorf("next: %s", got)
	}
	if !agentwatch.IsWatcherID(args[len(args)-1]) {
		t.Errorf("no watcher: %v", args)
	}
	out2, _, err := e.run(context.Background(), args...)
	if err != nil || strings.Join(next(out2), " ") != strings.Join(args, " ") {
		t.Errorf("%q, %v", out2, err)
	}
	// what is no lane is not used, nor said in the command
	out, _, err = e.run(context.Background(), "wait", "--cursor", "l0.a0", "--lane", "x; echo hi")
	if err != nil || strings.Contains(out, "echo") || strings.Contains(out, "--lane") {
		t.Errorf("%q, %v", out, err)
	}
	// from the environment: not said again
	t.Setenv(envWatcherName, args[len(args)-1])
	out, _, err = e.run(context.Background(), "wait", "--cursor", "l0.a0")
	if err != nil || strings.Contains(out, "w:") || !strings.Contains(out, "--cursor l1.a0") {
		t.Errorf("%q, %v", out, err)
	}
}

func TestAgentWaitRefuses(t *testing.T) {
	e := newAgentWaitEnv(t)
	for _, args := range [][]string{
		{"--wait", "-1s"}, {"--wait", "24h1s"}, {"--cursor", "x"}, {"--source", "github"}, {"--project", "no such"}, {"--only-lane", "a b"}, {"extra"},
		{"--watcher", "w:SECRET"},
	} {
		out, errOut, err := e.run(context.Background(), append([]string{"wait"}, args...)...)
		if err == nil || out != "" || strings.Contains(err.Error()+errOut, "SECRET") {
			t.Errorf("%v: %q %q %v", args, out, errOut, err)
		}
	}
	t.Setenv(envWatcherName, "w:SECRET")
	if _, _, err := e.run(context.Background(), "wait"); err == nil || strings.Contains(err.Error(), "SECRET") {
		t.Errorf("the environment's: %v", err)
	}
	if e.slept != 0 || e.watcher().ID != "" {
		t.Error("it waited")
	}
}

// A second wait with the id of one that waits is refused; after the first was killed the
// next one takes it over, and the count is right.
func TestAgentWaitSameWatcher(t *testing.T) {
	e := newAgentWaitEnv(t)
	id := usecase.NewWatcherID()
	put := func(seen time.Time) {
		e.store(func(ctx context.Context, st *store.Store) error {
			return st.PutWatcher(ctx, agentwatch.Watcher{ID: id, By: "cli:agent", Via: agentwatch.ViaCLI, Waiting: 1, Takes: true}, seen)
		})
	}
	put(e.now)
	_, _, err := e.run(context.Background(), "wait", "--watcher", id, "--wait", "1s")
	if err == nil || strings.Contains(err.Error(), id) || e.slept != 0 {
		t.Fatalf("a second wait: %v", err)
	}
	e.now = e.now.Add(time.Minute) // killed: not heard of since
	e.each = func(n int) {
		if w := e.watcher(); w.Waiting != 1 || w.Takes {
			t.Errorf("%+v", w)
		}
	}
	e.wait("--watcher", id, "--wait", "1s", "--source", "local")
	if w := e.watcher(); w.ID != id || w.Waiting != 0 {
		t.Errorf("%+v", w)
	}
}

// Ctrl-C and SIGTERM end it: no output, exit code 0, and it no longer watches.
func TestAgentWaitInterrupted(t *testing.T) {
	e := newAgentWaitEnv(t)
	ctx, cancel := context.WithCancel(context.Background())
	e.each = func(n int) {
		if n == 2 {
			cancel()
		}
	}
	out, errOut, err := e.run(ctx, "wait", "--json")
	if err != nil || out != "" || errOut != "" || e.slept != 2 {
		t.Errorf("%q %q %v", out, errOut, err)
	}
	if w := e.watcher(); w.ID == "" || w.Waiting != 0 {
		t.Errorf("%+v", w)
	}
}

// Another store in the place of the one it opened ends the wait.
func TestAgentWaitStoreMoved(t *testing.T) {
	e := newAgentWaitEnv(t)
	e.each = func(n int) {
		if n == 5 {
			if err := os.Rename(e.path, filepath.Join(t.TempDir(), "old.db")); err != nil {
				t.Fatal(err)
			}
		}
	}
	out, _, err := e.run(context.Background(), "wait")
	if err == nil || out != "" || e.slept > 61 {
		t.Errorf("%q, %v after %d", out, err, e.slept)
	}
}

func TestAgentList(t *testing.T) {
	e := newAgentWaitEnv(t)
	out, _, err := e.run(context.Background(), "list", "--json")
	if l := decode[agentList](t, out); err != nil || l.Watchers == nil || l.Requests == nil || len(l.Watchers)+len(l.Requests) != 0 {
		t.Fatalf("%s, %v", out, err)
	}
	id := usecase.NewWatcherID()
	e.store(func(ctx context.Context, st *store.Store) error {
		if err := st.PutWatcher(ctx, agentwatch.Watcher{ID: id, By: "mcp:claude-code\x1b[2J", Lane: "app", Folder: "/x/asagao", Via: agentwatch.ViaMCP, Waiting: 1, Takes: true}, e.now); err != nil {
			return err
		}
		_, _, err := wire.UseCases(st).WithDesk("tui", "").AgentRequests(func() time.Time { return e.now }).Create(ctx,
			usecase.NewAgentRequest{Watcher: id, Task: "t1", TargetName: "SECRET", Scope: usecase.AskScopeTask, Question: "SECRET?"})
		return err
	})
	out, _, err = e.run(context.Background(), "list", "--json")
	l := decode[agentList](t, out)
	if err != nil || len(l.Watchers) != 1 || len(l.Requests) != 1 {
		t.Fatalf("%s, %v", out, err)
	}
	if w := l.Watchers[0]; w.State != "watching" || !w.TakesRequests || w.Lane != "app" || w.Folder != "asagao" {
		t.Errorf("%+v", w)
	}
	if r := l.Requests[0]; r.State != "waiting" || r.TargetGID != "t1" || r.ToLane != "app" || r.Scope != "task" {
		t.Errorf("%+v", r)
	}
	text, _, err := e.run(context.Background(), "list")
	if err != nil || !strings.Contains(text, "◉ AI claude-code") {
		t.Errorf("%q, %v", text, err)
	}
	for _, s := range []string{out, text} {
		if strings.Contains(s, "SECRET") || strings.Contains(s, id) || strings.Contains(s, "\x1b") {
			t.Errorf("%q", s)
		}
	}
	e.now = e.now.Add(time.Hour)
	if out, _, err = e.run(context.Background(), "list"); err != nil || strings.Contains(out, "claude-code  app") {
		t.Errorf("gone: %q, %v", out, err)
	}
}
