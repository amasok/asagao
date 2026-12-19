//go:build unix

package cli

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	gosync "sync"
	"testing"
	"time"

	"github.com/amasok/asagao/internal/tui"
	"github.com/amasok/asagao/internal/tuictl"
)

// asagao open (Issue #297 tasks.md 4.3・4.5): against TUIs faked with tuictl.Listen in this
// process (the socket's other end is checked to be the TUI's pid: this process's).

// openEnv points the folders at private ones (the sockets' at a short one: 104 bytes) and
// returns the folder of the sockets and the store's mark.
func openEnv(t *testing.T) (dir, store string) {
	t.Helper()
	t.Setenv("XDG_DATA_HOME", t.TempDir())
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("ASAGAO_LANG", "ja")
	state, err := os.MkdirTemp("/tmp", "op")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(state) })
	t.Setenv("XDG_STATE_HOME", state)
	if dir, err = tuictl.Dir(); err != nil {
		t.Fatal(err)
	}
	return dir, tuictl.StoreMark(filepath.Join(os.Getenv("XDG_DATA_HOME"), "asagao", "store.db"))
}

// fakeTUI is a TUI's socket in this process: what it was handed, answered with state.
type fakeTUI struct {
	mu    gosync.Mutex
	got   []tuictl.Request
	state string
}

func (f *fakeTUI) requests() []tuictl.Request {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]tuictl.Request(nil), f.got...)
}

// runFakeTUI listens as a TUI named name ("" for none) of store, started in folder.
func runFakeTUI(t *testing.T, dir, store, name, folder string, accepts bool) *fakeTUI {
	t.Helper()
	f := &fakeTUI{state: tuictl.StateOpened}
	var lock *tuictl.NameLock
	if name != "" {
		l, _, err := tuictl.TryLockName(dir, name)
		if err != nil || l == nil {
			t.Fatalf("lock %s: %v", name, err)
		}
		lock = l
	}
	ln, err := tuictl.Listen(tuictl.Options{Dir: dir, Lock: lock,
		Info: tuictl.Info{PID: os.Getpid(), PPID: os.Getppid(), Name: name, Accepts: accepts, Store: store,
			StartedAt: time.Now().Add(-time.Hour).Truncate(time.Second), Folder: folder},
		Deliver: func(req tuictl.Request, _ time.Time, reply chan<- string) {
			f.mu.Lock()
			f.got = append(f.got, req)
			s := f.state
			f.mu.Unlock()
			reply <- s
		}})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		ln.Close()
		if lock != nil {
			lock.Release()
		}
	})
	return f
}

func TestOpenNotRunning(t *testing.T) {
	openEnv(t)
	_, errOut, code := runSplit(t, testWiring(), "open", "--task", "1203455468597469")
	if code != 3 || !strings.Contains(errOut, "動いている asagao の TUI がありません") {
		t.Fatalf("code %d %q", code, errOut)
	}
	out, _, code := runSplit(t, testWiring(), "open", "--task", "1203455468597469", "--json")
	var j openJSON
	if err := json.Unmarshal([]byte(out), &j); err != nil || code != 3 || j.Delivered || j.Reason != "not_running" || j.V != 1 {
		t.Fatalf("json %q code %d: %+v %v", out, code, j, err)
	}
	if _, _, code := runSplit(t, testWiring(), "open", "--task", "1203455468597469", "--to", "999999"); code != 3 {
		t.Errorf("--to of no pid: %d", code)
	}
}

func TestOpenArguments(t *testing.T) {
	openEnv(t)
	for _, args := range [][]string{
		{"open"},
		{"open", "--task", "1", "--approval", "apv_abcdefghijklmnopqrst"},
		{"open", "--approval", "apv_abcdefghijklmnopqrst#1"},
		{"open", "--approval", "x"},
		{"open", "--task", ""},
		{"open", "--task", "local:1"},
		{"open", "--view", "v"},
		{"open", "--task", "1", "--lane", "a", "--to", "5"},
		{"open", "--task", "1", "--lane", "a", "--folder", "/"},
		{"open", "--task", "1", "--lane", "a/b"},
		{"open", "--task", "1", "--lane", strings.Repeat("a", 65)},
		{"open", "--task", "1", "--to", "-1"},
		{"open", "--list", "--task", "1"},
	} {
		if _, errOut, code := runSplit(t, testWiring(), args...); code != 1 {
			t.Errorf("%v: code %d %q", args, code, errOut)
		}
	}
}

func TestOpenHandsTheRunningTUI(t *testing.T) {
	dir, store := openEnv(t)
	f := runFakeTUI(t, dir, store, "", "/", true)
	_, errOut, code := runSplit(t, testWiring(), "open", "--task", "https://app.asana.com/0/1210000000000001/1210000000000002")
	if code != 0 || !strings.Contains(errOut, "に開きました") {
		t.Fatalf("code %d %q", code, errOut)
	}
	got := f.requests()
	if len(got) != 1 || got[0].Task != "1210000000000002" || got[0].From != "cli" {
		t.Fatalf("handed %+v", got)
	}
	// held: 0, said so
	f.mu.Lock()
	f.state = tuictl.StateHeld
	f.mu.Unlock()
	out, _, code := runSplit(t, testWiring(), "open", "--approval", "apv_abcdefghijklmnopqrst", "--json")
	var j openJSON
	if err := json.Unmarshal([]byte(out), &j); err != nil || code != 0 || !j.Delivered || j.State != "held" ||
		j.ChosenBy != "only" || j.Candidates != 1 || j.TUI == nil || j.TUI.PID != os.Getpid() {
		t.Fatalf("held: %q %d %+v", out, code, j)
	}
	// even inside an agent (CLAUDECODE=1), the CLI says cli
	t.Setenv("CLAUDECODE", "1")
	runSplit(t, testWiring(), "open", "--project", "窓口")
	if got := f.requests(); got[len(got)-1].From != "cli" {
		t.Errorf("from %q", got[len(got)-1].From)
	}
}

func TestOpenRefusedOff(t *testing.T) {
	dir, store := openEnv(t)
	runFakeTUI(t, dir, store, "", "/", false)
	if _, errOut, code := runSplit(t, testWiring(), "open", "--task", "1203455468597469"); code != 2 {
		t.Fatalf("code %d %q", code, errOut)
	}
}

func TestOpenNamed(t *testing.T) {
	dir, store := openEnv(t)
	unnamed := runFakeTUI(t, dir, store, "", "/", true)
	named := runFakeTUI(t, dir, store, "prj-a", "/", true)
	if _, errOut, code := runSplit(t, testWiring(), "open", "--lane", "prj-a", "--task", "1203455468597469"); code != 0 ||
		!strings.Contains(errOut, "prj-a, pid") {
		t.Fatalf("code %d %q", code, errOut)
	}
	if len(named.requests()) != 1 || len(unnamed.requests()) != 0 {
		t.Fatalf("named %v unnamed %v", named.requests(), unnamed.requests())
	}
	// a name of another case, or none running: 3, handed to no other
	for _, n := range []string{"PRJ-A", "prj-b"} {
		if _, errOut, code := runSplit(t, testWiring(), "open", "--lane", n, "--task", "1203455468597469"); code != 3 ||
			!strings.Contains(errOut, "レーン "+n+" の asagao の TUI は動いていません") {
			t.Errorf("%s: code %d %q", n, code, errOut)
		}
	}
	if len(unnamed.requests()) != 0 || len(named.requests()) != 1 {
		t.Fatal("handed to another")
	}
	// an open without a name goes to the unnamed one, never the named
	runSplit(t, testWiring(), "open", "--task", "1203455468597469")
	if len(unnamed.requests()) != 1 || len(named.requests()) != 1 {
		t.Fatalf("unnamed open: named %d unnamed %d", len(named.requests()), len(unnamed.requests()))
	}
	// --list shows both, the JSON's shape
	out, _, code := runSplit(t, testWiring(), "open", "--list", "--json")
	var l struct {
		V    int           `json:"v"`
		TUIs []openTUIJSON `json:"tuis"`
	}
	if err := json.Unmarshal([]byte(out), &l); err != nil || code != 0 || l.V != 1 || len(l.TUIs) != 2 {
		t.Fatalf("list %q %d %+v", out, code, l)
	}
	out, _, _ = runSplit(t, testWiring(), "open", "--list")
	if !strings.Contains(out, "prj-a") || !strings.Contains(out, "▸ -") {
		t.Errorf("list:\n%s", out)
	}
}

// asagao --name of a name that runs: 4, the TUI not started.
func TestRootNameRunning(t *testing.T) {
	dir, store := openEnv(t)
	runFakeTUI(t, dir, store, "prj-a", "/", true)
	out, errOut, code := runSplit(t, testWiring(), "--lane", "prj-a", "--json")
	if code != exitLaneRunning || !strings.Contains(out, `"running": true`) || !strings.Contains(out, `"lane": "prj-a"`) {
		t.Fatalf("code %d out %q err %q", code, out, errOut)
	}
	if _, errOut, code := runSplit(t, testWiring(), "--lane", "a b"); code != 1 || !strings.Contains(errOut, "--lane") {
		t.Errorf("bad name: %d %q", code, errOut)
	}
}

// An open without a name (with --folder too) never reaches a named TUI: it goes to the
// one without a name, even when the named one started in the folder given. (Which of
// several unnamed TUIs --folder chooses is tuictl's Choose, tested there: this process can
// fake only one TUI without a name, its socket being tui/<pid>.sock.)
func TestOpenFolder(t *testing.T) {
	dir, store := openEnv(t)
	named := runFakeTUI(t, dir, store, "prj-x", "/", true)
	f := runFakeTUI(t, dir, store, "", tuictl.RealPath(t.TempDir()), true)
	if _, _, code := runSplit(t, testWiring(), "open", "--task", "1203455468597469", "--folder", "/"); code != 0 {
		t.Fatalf("code %d", code)
	}
	if len(f.requests()) != 1 || len(named.requests()) != 0 {
		t.Fatalf("handed to the unnamed %d, the named %d", len(f.requests()), len(named.requests()))
	}
	if _, _, code := runSplit(t, testWiring(), "open", "--task", "1203455468597469", "--to", "1"); code != 3 {
		t.Errorf("--to 1: %d", code)
	}
}

// The TUI's answers are the socket's states.
// asagao open --approvals [--approvals-lane] (Issue #303 design.md 6.1): the list of the
// approvals, filtered by a lane; alone.
func TestOpenApprovals(t *testing.T) {
	dir, store := openEnv(t)
	for _, args := range [][]string{
		{"open", "--approvals", "--task", "1"},
		{"open", "--approvals", "--project", "p"},
		{"open", "--approvals-lane", "a", "--view", "v"},
		{"open", "--approvals", "--approval", "apv_abcdefghijklmnopqrst"},
		{"open", "--approvals", "--list"},
		{"open", "--approvals-lane", "a/b"},
		{"open", "--approvals-lane", "a\x1b[31m"},
		{"open", "--approvals-lane", strings.Repeat("a", 65)},
		{"open", "--approvals-lane", ""},
	} {
		if _, errOut, code := runSplit(t, testWiring(), args...); code != 1 {
			t.Errorf("%v: code %d %q", args, code, errOut)
		}
	}
	f := runFakeTUI(t, dir, store, "", "/", true)
	if _, errOut, code := runSplit(t, testWiring(), "open", "--approvals"); code != 0 {
		t.Fatalf("code %d %q", code, errOut)
	}
	if _, errOut, code := runSplit(t, testWiring(), "open", "--approvals-lane", "prj-b"); code != 0 {
		t.Fatalf("code %d %q", code, errOut)
	}
	got := f.requests()
	if len(got) != 2 || !got[0].Approvals || got[0].ApprovalsLane != "" || !got[1].Approvals || got[1].ApprovalsLane != "prj-b" ||
		got[1].Task != "" || got[1].Approval != "" {
		t.Fatalf("handed %+v", got)
	}
	// a TUI before --approvals refuses what it does not know: start it again
	f.mu.Lock()
	f.state = tuictl.ErrBadTarget
	f.mu.Unlock()
	if _, errOut, code := runSplit(t, testWiring(), "open", "--approvals"); code != 2 || !strings.Contains(errOut, "新しい版で起動し直して") {
		t.Errorf("code %d %q", code, errOut)
	}
}

func TestOpenStatesAgree(t *testing.T) {
	if tui.OpenOpened != tuictl.StateOpened || tui.OpenHeld != tuictl.StateHeld || tui.OpenBadTarget != tuictl.ErrBadTarget {
		t.Fatal("the TUI's answers and the socket's states differ")
	}
}
