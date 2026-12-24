//go:build darwin || linux

package cli

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	gosync "sync"
	"syscall"
	"testing"
	"time"

	"golang.org/x/sys/unix"

	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/tuictl"
)

// asagao quit against the TUI itself, in a process and a terminal (a pty) of its own
// (openspec tui-quit design.md 6 章の 7). Its folders are the test's.

const tuiChildEnv = "ASAGAO_TEST_TUI_ARGS"

func TestTUIHelperProcess(t *testing.T) {
	v := os.Getenv(tuiChildEnv)
	if v == "" {
		t.Skip("the process of other tests")
	}
	os.Exit(run(testWiring(), strings.Fields(v), os.Stdout, os.Stderr))
}

// realTUI is a TUI's process and what it wrote to its terminal.
type realTUI struct {
	cmd *exec.Cmd
	pty *os.File
	end chan struct{} // closed when the process ended

	mu  gosync.Mutex
	out []byte
}

func (r *realTUI) output() string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return string(r.out)
}

func (r *realTUI) press(t *testing.T, keys string) {
	t.Helper()
	if _, err := r.pty.WriteString(keys); err != nil {
		t.Fatal(err)
	}
}

// startTUI starts asagao args in a terminal. It is killed when the test ends.
func startTUI(t *testing.T, args string) *realTUI {
	t.Helper()
	m, err := os.OpenFile("/dev/ptmx", os.O_RDWR|unix.O_NOCTTY, 0)
	if err != nil {
		t.Skip("no pty here:", err)
	}
	name, err := ptyName(m)
	if err != nil {
		t.Fatal(err)
	}
	tty, err := os.OpenFile(name, os.O_RDWR|unix.O_NOCTTY, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer tty.Close()
	if err := unix.IoctlSetWinsize(int(tty.Fd()), unix.TIOCSWINSZ, &unix.Winsize{Row: 30, Col: 100}); err != nil {
		t.Fatal(err)
	}
	r := &realTUI{pty: m, end: make(chan struct{})}
	r.cmd = exec.Command(os.Args[0], "-test.run=^TestTUIHelperProcess$", "-test.count=1")
	r.cmd.Env = append(os.Environ(), tuiChildEnv+"="+args, "TERM=xterm-256color")
	r.cmd.Stdin, r.cmd.Stdout, r.cmd.Stderr = tty, tty, tty
	r.cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true, Setctty: true}
	if err := r.cmd.Start(); err != nil {
		t.Fatal(err)
	}
	go func() {
		buf := make([]byte, 4096)
		for {
			n, err := m.Read(buf)
			r.mu.Lock()
			r.out = append(r.out, buf[:n]...)
			r.mu.Unlock()
			if err != nil {
				return
			}
		}
	}()
	go func() { _ = r.cmd.Wait(); close(r.end) }()
	t.Cleanup(func() { _ = r.cmd.Process.Kill(); <-r.end; m.Close() })
	return r
}

// waitActivity waits until asagao open --list says activity of the TUI r.
func waitActivity(t *testing.T, r *realTUI, activity string) {
	t.Helper()
	last := ""
	for end := time.Now().Add(20 * time.Second); time.Now().Before(end); time.Sleep(50 * time.Millisecond) {
		out, _, _ := runSplit(t, testWiring(), "open", "--list", "--json")
		var l struct{ TUIs []openTUIJSON }
		if err := json.Unmarshal([]byte(out), &l); err != nil {
			t.Fatalf("%q: %v", out, err)
		}
		last = out
		for _, x := range l.TUIs {
			if x.PID == r.cmd.Process.Pid && x.Activity == activity && x.Version == currentBuild().Version {
				return
			}
		}
	}
	t.Fatalf("not %s: %s\n%q", activity, last, r.output())
}

func quitJSON(t *testing.T, args ...string) (tuictl.QuitResult, int) {
	t.Helper()
	out, _, code := runSplit(t, testWiring(), append([]string{"quit", "--json"}, args...)...)
	var j tuictl.QuitResult
	if err := json.Unmarshal([]byte(out), &j); err != nil {
		t.Fatalf("%q: %v", out, err)
	}
	return j, code
}

func TestQuitTheTUIAndStartItAgain(t *testing.T) {
	openEnv(t)
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	first := startTUI(t, "--offline --lane prj-a")
	waitActivity(t, first, tuictl.ActivityIdle)
	j, code := quitJSON(t, "--lane", "prj-a")
	if code != 0 || j != (tuictl.QuitResult{V: 1, State: "closed", PID: first.cmd.Process.Pid, Lane: "prj-a"}) {
		t.Fatalf("code %d %+v\n%q", code, j, first.output())
	}
	second := startTUI(t, "--offline --lane prj-a") // (at once: not exit code 4)
	waitActivity(t, second, tuictl.ActivityIdle)
	<-first.end
	if code := first.cmd.ProcessState.ExitCode(); code != 0 {
		t.Errorf("the TUI's exit code %d", code)
	}
	for range 100 { // (the pty's reader may be behind)
		if strings.Contains(first.output(), tTUIEndedFromOutside.In(i18n.Ja)) {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if out := first.output(); !strings.HasSuffix(strings.TrimSpace(out), tTUIEndedFromOutside.In(i18n.Ja)) {
		t.Errorf("the terminal after: %q", out)
	}
}

func TestQuitTheTUIWhileWriting(t *testing.T) {
	openEnv(t)
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	r := startTUI(t, "--offline")
	waitActivity(t, r, tuictl.ActivityIdle)
	r.press(t, "/")
	waitActivity(t, r, tuictl.ActivityWriting)
	r.press(t, "himitsu")
	time.Sleep(2500 * time.Millisecond) // (drawn, and past recent_input)
	before := r.output()
	out, errOut, code := runSplit(t, testWiring(), "quit", "--json")
	var j tuictl.QuitResult
	if err := json.Unmarshal([]byte(out), &j); err != nil || code != 2 || j.State != "kept" || j.Reason != "writing" {
		t.Fatalf("code %d %q %v", code, out, err)
	}
	list, _, _ := runSplit(t, testWiring(), "open", "--list")
	if strings.Contains(out+errOut+list, "himitsu") {
		t.Error("what is written is said")
	}
	time.Sleep(300 * time.Millisecond)
	if after := r.output(); after != before {
		t.Errorf("the screen changed: %q", strings.TrimPrefix(after, before))
	}
	r.press(t, "\x1b")
	waitActivity(t, r, tuictl.ActivityIdle)
	if j, code := quitJSON(t); code != 2 || j.Reason != "recent_input" {
		t.Errorf("right after a key: %d %+v", code, j)
	}
	time.Sleep(2100 * time.Millisecond)
	if j, code := quitJSON(t, "--to", "999999"); code != 3 || j.State != "not_running" {
		t.Errorf("another pid: %d %+v", code, j)
	}
	if j, code := quitJSON(t); code != 0 || j.State != "closed" || j.Lane != "" {
		t.Errorf("idle: %d %+v", code, j)
	}
	if socks, _ := filepath.Glob(filepath.Join(os.Getenv("XDG_STATE_HOME"), "asagao", "tui", "*.sock")); len(socks) != 0 {
		t.Errorf("sockets left: %v", socks)
	}
}

// The user's own q says nothing after.
func TestQKeyEndsWithoutTheLine(t *testing.T) {
	openEnv(t)
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	r := startTUI(t, "--offline")
	waitActivity(t, r, tuictl.ActivityIdle)
	r.press(t, "q")
	select {
	case <-r.end:
	case <-time.After(10 * time.Second):
		t.Fatalf("q does not end it: %q", r.output())
	}
	time.Sleep(100 * time.Millisecond)
	if r.cmd.ProcessState.ExitCode() != 0 || strings.Contains(r.output(), "asagao quit") {
		t.Errorf("after q: %v %q", r.cmd.ProcessState, r.output())
	}
}
