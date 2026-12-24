//go:build darwin || linux

package cli

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	gosync "sync"
	"syscall"
	"testing"
	"time"

	"github.com/charmbracelet/x/ansi"
	"golang.org/x/sys/unix"

	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/testsupport/poll"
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
	// drained is closed when all it wrote was read, after it ended.
	drained chan struct{}

	mu  gosync.Mutex
	out []byte
}

func (r *realTUI) output() string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return string(r.out)
}

// last waits until it ended, and gives all that it wrote.
func (r *realTUI) last(t *testing.T) string {
	t.Helper()
	for what, c := range map[string]chan struct{}{"it ended": r.end, "its output was read": r.drained} {
		select {
		case <-c:
		case <-time.After(30 * time.Second):
			t.Fatalf("not within 30s: %s: %q", what, r.output())
		}
	}
	return r.output()
}

// waitText waits until text is drawn.
func (r *realTUI) waitText(t *testing.T, text string) {
	t.Helper()
	poll.Until(t, "drawn: "+text, func() bool { return strings.Contains(ansi.Strip(r.output()), text) })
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
	r := &realTUI{pty: m, end: make(chan struct{}), drained: make(chan struct{})}
	r.cmd = exec.Command(os.Args[0], "-test.run=^TestTUIHelperProcess$", "-test.count=1")
	r.cmd.Env = append(os.Environ(), tuiChildEnv+"="+args, "TERM=xterm-256color")
	r.cmd.Stdin, r.cmd.Stdout, r.cmd.Stderr = tty, tty, tty
	r.cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true, Setctty: true}
	if err := r.cmd.Start(); err != nil {
		t.Fatal(err)
	}
	go func() {
		defer close(r.drained) // (the terminal ends once no process has it open)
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
	defer func() {
		if t.Failed() {
			t.Logf("listed: %s\n%q", last, r.output())
		}
	}()
	poll.Until(t, "the TUI is "+activity, func() bool {
		out, _, _ := runSplit(t, testWiring(), "open", "--list", "--json")
		var l struct{ TUIs []openTUIJSON }
		if err := json.Unmarshal([]byte(out), &l); err != nil {
			t.Fatalf("%q: %v", out, err)
		}
		last = out
		return slices.ContainsFunc(l.TUIs, func(x openTUIJSON) bool {
			return x.PID == r.cmd.Process.Pid && x.Activity == activity && x.Version == currentBuild().Version
		})
	})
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
	out := first.last(t)
	if code := first.cmd.ProcessState.ExitCode(); code != 0 {
		t.Errorf("the TUI's exit code %d", code)
	}
	if !strings.HasSuffix(strings.TrimSpace(out), tTUIEndedFromOutside.In(i18n.Ja)) {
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
	r.waitText(t, "himitsu")
	// what a key draws is known from one before the quit
	r.press(t, "X")
	r.waitText(t, "himitsuX")
	r.press(t, "Y")
	r.waitText(t, "himitsuXY")
	out, errOut, code := runSplit(t, testWiring(), "quit", "--json")
	var j tuictl.QuitResult
	if err := json.Unmarshal([]byte(out), &j); err != nil || code != 2 || j.State != "kept" || j.Reason != "writing" {
		t.Fatalf("code %d %q %v", code, out, err)
	}
	list, _, _ := runSplit(t, testWiring(), "open", "--list")
	if strings.Contains(out+errOut+list, "himitsu") {
		t.Error("what is written is said")
	}
	// the next keys are drawn as the one before, with nothing in between (the second shows
	// all that was drawn with the first)
	r.press(t, "Z")
	r.waitText(t, "himitsuXYZ")
	r.press(t, "W")
	r.waitText(t, "himitsuXYZW")
	_, drawn, _ := strings.Cut(ansi.Strip(r.output()), "himitsuX")
	before, drawn, _ := strings.Cut(drawn, "himitsuXY")
	quit, drawn, _ := strings.Cut(drawn, "himitsuXYZ")
	next, _, _ := strings.Cut(drawn, "himitsuXYZW")
	key := strings.NewReplacer("X", "", "Y", "", "Z", "", " ", "")
	for _, after := range []string{quit, next} {
		if key.Replace(after) != key.Replace(before) {
			t.Errorf("the screen changed: %q, by a key alone %q", after, before)
		}
	}
	r.press(t, "\x1b")
	waitActivity(t, r, tuictl.ActivityIdle)
	if j, code := quitJSON(t); code != 2 || j.Reason != "recent_input" {
		t.Errorf("right after a key: %d %+v", code, j)
	}
	if j, code := quitJSON(t, "--to", "999999"); code != 3 || j.State != "not_running" {
		t.Errorf("another pid: %d %+v", code, j)
	}
	// a moment after the key it ends
	poll.Until(t, "the key is not recent", func() bool { j, code = quitJSON(t); return j.Reason != "recent_input" })
	if code != 0 || j.State != "closed" || j.Lane != "" {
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
	if out := r.last(t); r.cmd.ProcessState.ExitCode() != 0 || strings.Contains(out, "asagao quit") {
		t.Errorf("after q: %v %q", r.cmd.ProcessState, out)
	}
}
