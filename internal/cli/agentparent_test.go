package cli

import (
	"context"
	"fmt"
	"os"
	"strconv"
	"strings"
	"testing"
	"time"

	usecase "github.com/amasok/asagao/internal/app"
	"github.com/amasok/asagao/internal/domain/agentwatch"
	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/procid"
	"github.com/amasok/asagao/internal/store"
	"github.com/amasok/asagao/internal/wire"
)

// agent wait --parent (Issue #372, openspec/changes/archive/2026-12-24-agent-wait-parent design.md).

// agentPID is the agent's process in these tests: agentWaitEnv.find knows no other.
const agentPID = "7531"

// parentEnv is agentWaitEnv with an agent that ends when gone is set.
type parentEnv struct {
	*agentWaitEnv
	gone  bool
	finds int
}

func newParentEnv(t *testing.T) *parentEnv {
	e := &parentEnv{agentWaitEnv: newAgentWaitEnv(t)}
	e.find = func(pid int) (func() bool, error) {
		e.finds++
		switch {
		case pid == 99:
			return nil, procid.ErrUnknown
		case strconv.Itoa(pid) != agentPID || e.gone:
			return nil, procid.ErrGone
		}
		return func() bool { return e.gone }, nil
	}
	return e
}

func (e *parentEnv) goneAt(at int, also ...func()) {
	e.each = func(n int) {
		if n == at {
			e.gone = true
			for _, do := range also {
				do()
			}
		}
	}
}

// userAsks makes a request to watcher id as the user does in the TUI.
func (e *agentWaitEnv) userAsks(id string) error {
	e.t.Helper()
	var err error
	e.store(func(ctx context.Context, st *store.Store) error {
		_, _, err = wire.UseCases(st).WithDesk("tui", "").AgentRequests(func() time.Time { return e.now }).Create(ctx,
			usecase.NewAgentRequest{Watcher: id, Task: "t1", TargetName: "x", Scope: usecase.AskScopeTask, Question: "q"})
		return nil
	})
	return err
}

func (e *agentWaitEnv) list() agentList {
	e.t.Helper()
	out, _, err := e.run(context.Background(), "list", "--json")
	if err != nil {
		e.t.Fatal(err)
	}
	return decode[agentList](e.t, out)
}

func TestAgentWaitParentGone(t *testing.T) {
	e := newParentEnv(t)
	e.goneAt(3)
	out, errOut, err := e.run(context.Background(), "wait", "--json", "--parent", agentPID)
	if err != nil || e.slept != 3 {
		t.Fatalf("%v after %d", err, e.slept)
	}
	got := decode[agentWaited](t, out)
	if got.Status != usecase.WaitParentGone || got.Cursor == "" || !agentwatch.IsWatcherID(got.Watcher) {
		t.Errorf("%s", out)
	}
	if strings.Count(errOut, "\n") != 1 || !strings.Contains(errOut, agentPID) || !strings.Contains(errOut, "--parent") || strings.Contains(errOut, got.Watcher) {
		t.Errorf("standard error: %q", errOut)
	}
	if e.watcher().ID != "" || len(e.list().Watchers) != 0 {
		t.Error("it is still recorded")
	}
	// taken for the agent by mistake: going on without --parent loses nothing
	e.userWrites()
	e.each = nil
	again := e.wait("--cursor", got.Cursor, "--watcher", got.Watcher)
	if again.Status != usecase.WaitActivity || again.Watcher != got.Watcher || len(again.Local.Items) == 0 {
		t.Errorf("again: %+v", again)
	}
}

// The text says no "nothing happened", and a next command without the pid that ended.
func TestAgentWaitParentText(t *testing.T) {
	e := newParentEnv(t)
	out, errOut, err := e.run(context.Background(), "wait", "--wait", "2s", "--parent", agentPID)
	if err != nil || errOut != "" || !strings.Contains(out, "agent wait --wait 2s --parent "+agentPID+" --cursor ") {
		t.Errorf("the time is up: %q %q %v", out, errOut, err)
	}
	nothing := func(out string) bool {
		return strings.Contains(out, tAgentTimeout.In(i18n.Ja)) || strings.Contains(out, tAgentTimeout.In(i18n.En))
	}
	if !nothing(out) {
		t.Fatalf("%q", out)
	}
	e.slept = 0
	e.goneAt(1)
	out, errOut, err = e.run(context.Background(), "wait", "--parent", agentPID)
	if err != nil || errOut == "" || nothing(out) || strings.Contains(out, "--parent") || !strings.Contains(out, "asagao agent wait --cursor ") {
		t.Errorf("gone: %q %q %v", out, errOut, err)
	}
	// it ended with something new: that is told, and the agent is put away too
	e = newParentEnv(t)
	e.goneAt(1, e.userWrites)
	out, errOut, err = e.run(context.Background(), "wait", "--parent", agentPID)
	if err != nil || errOut != "" || strings.Contains(out, "--parent") || !strings.Contains(out, "--cursor l") {
		t.Errorf("with something new: %q %q %v", out, errOut, err)
	}
	if w := e.watcher(); w.ID != "" {
		t.Errorf("with something new: %+v", w)
	}
}

// The request made as the agent ends stays, is not taken, and comes to the watcher when it
// waits again; meanwhile it takes no other.
func TestAgentWaitParentGoneWithRequest(t *testing.T) {
	e := newParentEnv(t)
	id := usecase.NewWatcherID()
	e.goneAt(2, func() {
		if err := e.userAsks(id); err != nil {
			t.Fatal(err)
		}
	})
	got := decode[agentWaited](t, func() string {
		out, _, err := e.run(context.Background(), "wait", "--json", "--watcher", id, "--parent", agentPID)
		if err != nil {
			t.Fatal(err)
		}
		return out
	}())
	if got.Status != usecase.WaitActivity || len(got.Requests) != 1 {
		t.Fatalf("%+v", got)
	}
	if l := e.list(); len(l.Watchers) != 0 || len(l.Requests) != 1 || l.Requests[0].State != "waiting" {
		t.Errorf("%+v", l)
	}
	if err := e.userAsks(id); agentwatch.WhyOf(err) != agentwatch.WhyOf(agentwatch.ErrWatcherGone) {
		t.Errorf("another request: %v", err)
	}
	e.each = nil
	if again := e.wait("--watcher", id, "--cursor", got.Cursor); len(again.Requests) != 1 || again.Requests[0].ID != got.Requests[0].ID {
		t.Errorf("again: %+v", again)
	}
	if l := e.list(); len(l.Watchers) != 1 {
		t.Errorf("again: %+v", l)
	}
}

// Ctrl-C after the agent ended puts it away too, and one that runs is busy as ever.
func TestAgentWaitParentInterrupted(t *testing.T) {
	for _, gone := range []bool{false, true} {
		e := newParentEnv(t)
		ctx, cancel := context.WithCancel(context.Background())
		e.each = func(int) {
			e.gone = gone
			cancel()
		}
		out, errOut, err := e.run(ctx, "wait", "--json", "--parent", agentPID)
		if err != nil || out != "" || errOut != "" {
			t.Errorf("%q %q %v", out, errOut, err)
		}
		if put := e.watcher().ID == ""; put != gone {
			t.Errorf("gone %v: put away %v", gone, put)
		}
	}
}

func TestAgentWaitParentRefuses(t *testing.T) {
	e := newParentEnv(t)
	id := usecase.NewWatcherID()
	for _, args := range [][]string{
		{"--parent", ""}, {"--parent", "abc"}, {"--parent", "0x10"}, {"--parent", "+5"}, {"--parent", "-5"}, {"--parent", " 5"}, {"--parent", "5.0"},
		{"--parent", "2147483648"}, {"--parent", strings.Repeat("9", 100)}, {"--parent", "５"}, {"--parent"},
		{"--parent", "AUTO"}, {"--parent", "auto "}, {"--parent", "automatic"}, {"--parent", "auto,5"},
		// an empty $PPID: the next argument is taken for the value
		{"--parent", "--watcher", id}, {"--parent", "--watcher=" + id}, {"--json", "--parent", "--watcher", id}, {"--parent=", "--watcher", id},
		{"--parent", strconv.Itoa(os.Getpid())},
		{"--parent", "4242", "--watcher", id},
		{"--parent", "4242", "--wait", "0"},
	} {
		out, errOut, err := e.run(context.Background(), append([]string{"wait"}, args...)...)
		if err == nil || out != "" || strings.Contains(err.Error()+errOut, id) || !strings.Contains(err.Error(), "--parent") {
			t.Errorf("%v: %q %q %v", args, out, errOut, err)
		}
	}
	if e.slept != 0 || e.watcher().ID != "" {
		t.Error("it waited")
	}
	// another flag's error stays as it is
	if _, _, err := e.run(context.Background(), "wait", "--wait", "x"); err == nil || !strings.Contains(err.Error(), `"x"`) {
		t.Errorf("--wait x: %v", err)
	}
}

// One that cannot be watched is said on standard error, and the wait goes on as without it.
func TestAgentWaitParentUnknown(t *testing.T) {
	for _, pid := range []string{"0", "1", "99"} {
		e := newParentEnv(t)
		out, errOut, err := e.run(context.Background(), "wait", "--json", "--wait", "5s", "--parent", pid)
		if err != nil || strings.Count(errOut, "\n") != 1 || !strings.Contains(errOut, "pid "+pid) || e.slept != 5 {
			t.Errorf("%s: %q, %v after %d", pid, errOut, err, e.slept)
		}
		if got := decode[agentWaited](t, out); got.Status != usecase.WaitTimeout {
			t.Errorf("%s: %s", pid, out)
		}
		if w := e.watcher(); agentwatch.StateOf(w, e.now) != agentwatch.Busy {
			t.Errorf("%s: %+v", pid, w)
		}
		if want := map[string]int{"99": 1}[pid]; e.finds != want {
			t.Errorf("%s: looked for %d times", pid, e.finds)
		}
	}
}

// Only a look: the process is checked, and nothing is recorded.
func TestAgentWaitParentOnlyLook(t *testing.T) {
	e := newParentEnv(t)
	out, errOut, err := e.run(context.Background(), "wait", "--json", "--wait", "0", "--parent", agentPID)
	if err != nil || errOut != "" || decode[agentWaited](t, out).Status != usecase.WaitTimeout || e.watcher().ID != "" {
		t.Errorf("%q %q %v", out, errOut, err)
	}
}

// Once it ended it stays so, whatever is read of its number later.
func TestWaitParentStaysGone(t *testing.T) {
	answers := []bool{false, true, false}
	a := &app{watch: &watchHooks{find: func(int) (func() bool, error) {
		return func() bool { now := answers[0]; answers = answers[1:]; return now }, nil
	}}}
	a.watch.caller = func() (int, func() bool, error) {
		gone, err := a.watch.find(0)
		return 7531, gone, err
	}
	for _, p := range []parentPID{{pid: 7531, set: true}, {auto: true, set: true}} {
		answers = []bool{false, true, false}
		gone, err := a.waitParent(nil, &p)
		if err != nil {
			t.Fatal(err)
		}
		if got := fmt.Sprint(gone(), gone(), gone()); got != "false true true" {
			t.Errorf("%s: %s", p.String(), got)
		}
	}
}

// auto looks for the agent once, and goes on as with its pid.
func TestAgentWaitParentAuto(t *testing.T) {
	e := newParentEnv(t)
	looked := 0
	e.caller = func() (int, func() bool, error) {
		looked++
		pid, _ := strconv.Atoi(agentPID)
		return pid, func() bool { return e.gone }, nil
	}
	out, errOut, err := e.run(context.Background(), "wait", "--wait", "3s", "--parent", "auto")
	if err != nil || errOut != "" || looked != 1 || !strings.Contains(out, "agent wait --wait 3s --parent auto --cursor ") {
		t.Errorf("the time is up: %q %q %v, looked %d times", out, errOut, err, looked)
	}
	caller := e.caller
	e = newParentEnv(t) // (the first watcher is still busy)
	e.caller = caller
	e.goneAt(3)
	out, errOut, err = e.run(context.Background(), "wait", "--json", "--parent=auto")
	if err != nil || e.slept != 3 || decode[agentWaited](t, out).Status != usecase.WaitParentGone {
		t.Errorf("gone: %q, %v after %d", out, err, e.slept)
	}
	if strings.Count(errOut, "\n") != 1 || !strings.Contains(errOut, "pid "+agentPID) || e.watcher().ID != "" || e.finds != 0 {
		t.Errorf("gone: %q, %+v, %d", errOut, e.watcher(), e.finds)
	}
	e.slept, e.gone = 0, false
	e.goneAt(1)
	if out, _, err = e.run(context.Background(), "wait", "--parent", "auto"); err != nil || strings.Contains(out, "--parent") {
		t.Errorf("gone, as text: %q, %v", out, err)
	}
}

// One that is not found is said on standard error, and the wait goes on as without it.
func TestAgentWaitParentAutoNotFound(t *testing.T) {
	e := newParentEnv(t)
	e.caller = func() (int, func() bool, error) { return 0, nil, procid.ErrUnknown }
	out, errOut, err := e.run(context.Background(), "wait", "--json", "--wait", "5s", "--parent", "auto")
	if err != nil || strings.Count(errOut, "\n") != 1 || !strings.Contains(errOut, "--parent auto") || e.slept != 5 {
		t.Errorf("%q, %v after %d", errOut, err, e.slept)
	}
	if got := decode[agentWaited](t, out); got.Status != usecase.WaitTimeout {
		t.Errorf("%s", out)
	}
	if w := e.watcher(); agentwatch.StateOf(w, e.now) != agentwatch.Busy {
		t.Errorf("%+v", w)
	}
}
