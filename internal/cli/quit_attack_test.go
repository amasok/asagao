//go:build darwin || linux

package cli

import (
	"encoding/json"
	"io"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	gosync "sync"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"github.com/amasok/asagao/internal/testsupport/poll"
	"github.com/amasok/asagao/internal/tuictl"
)

// asagao quit against hostile sockets, sockets left behind, and the TUI itself under a
// crowd or stopped (openspec tui-quit design.md 2・3 章).

// hostileSock is a socket at path that answers each op with what answers gives for it.
func hostileSock(t *testing.T, path string, answers map[string]string) {
	t.Helper()
	ln, err := net.Listen("unix", path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ln.Close() })
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			go func() {
				defer c.Close()
				_ = c.SetDeadline(time.Now().Add(3 * time.Second))
				var req tuictl.Request
				if json.NewDecoder(io.LimitReader(c, 4<<10)).Decode(&req) == nil {
					_, _ = io.WriteString(c, answers[req.Op])
				}
			}()
		}
	}()
}

func TestAttackQuitAndListShowNoControlCharacters(t *testing.T) {
	const evil = `\u001b[2J\u001b]0;owned\u0007\u009b31m\r\n`
	dir, store := openEnv(t)
	in := tuictl.Info{PID: os.Getpid(), PPID: os.Getppid(), Accepts: true, Store: store,
		StartedAt: time.Now().Add(-time.Hour).Truncate(time.Second), Folder: "/"}
	in.LastInputAt = in.StartedAt
	info, err := json.Marshal(tuictl.Answer{Info: &in})
	if err != nil {
		t.Fatal(err)
	}
	hostileSock(t, filepath.Join(dir, strconv.Itoa(os.Getpid())+".sock"), map[string]string{
		"info":   string(info) + "\n",
		"status": `{"version":"` + evil + `","activity":"idle","note":"` + evil + `"}`,
		"quit":   `{"state":"kept","reason":"` + evil + `","error":"` + evil + `"}`,
	})
	for _, args := range [][]string{
		{"quit"}, {"quit", "--json"}, {"open", "--list"}, {"open", "--list", "--json"},
	} {
		out, errOut, code := runSplit(t, testWiring(), args...)
		all := out + errOut
		if strings.ContainsAny(all, "\x1b\x07\r\u009b") || strings.Contains(all, "owned") {
			t.Errorf("%v: %q", args, all)
		}
		if want := map[string]int{"quit": 2, "open": 0}[args[0]]; code != want {
			t.Errorf("%v: code %d %q", args, code, all)
		}
	}
}

// A <pid>.sock left behind whose pid is another process's now may be a TUI: the one that
// answers is not guessed to be the only one, and is ended only when named.
func TestAttackQuitSocketLeftBehind(t *testing.T) {
	dir, store := openEnv(t)
	var unnamed, named atomic.Int32
	quitTUI(t, dir, store, "", true, func(q *tuictl.QuitAsk) { unnamed.Add(1); q.Answer("writing") })
	quitTUI(t, dir, store, "prj-a", true, func(q *tuictl.QuitAsk) { named.Add(1); q.Answer("writing") })
	stale := filepath.Join(dir, strconv.Itoa(os.Getppid())+".sock") // (a process that runs)
	ln, err := net.ListenUnix("unix", &net.UnixAddr{Name: stale, Net: "unix"})
	if err != nil {
		t.Fatal(err)
	}
	ln.SetUnlinkOnClose(false)
	ln.Close()

	if _, errOut, code := runSplit(t, testWiring(), "quit"); code != 2 || !strings.Contains(errOut, "2 つ以上") {
		t.Errorf("code %d %q", code, errOut)
	}
	if unnamed.Load() != 0 || named.Load() != 0 {
		t.Errorf("asked %d %d", unnamed.Load(), named.Load())
	}
	// --lane asks that lane only; --to by the pid, that TUI only
	if _, _, code := runSplit(t, testWiring(), "quit", "--lane", "prj-a"); code != 2 || unnamed.Load() != 0 || named.Load() != 1 {
		t.Errorf("--lane: code %d, asked %d %d", code, unnamed.Load(), named.Load())
	}
	if _, _, code := runSplit(t, testWiring(), "quit", "--lane", "prj-b"); code != 3 || unnamed.Load() != 0 || named.Load() != 1 {
		t.Errorf("--lane of none: code %d, asked %d %d", code, unnamed.Load(), named.Load())
	}
	// (both say this process's pid: the one without a lane or the other, never both)
	if _, _, code := runSplit(t, testWiring(), "quit", "--to", strconv.Itoa(os.Getpid())); code != 2 || unnamed.Load()+named.Load() != 2 {
		t.Errorf("--to: code %d, asked %d %d", code, unnamed.Load(), named.Load())
	}
	if _, err := os.Lstat(stale); err != nil {
		t.Errorf("the socket of a running process was removed: %v", err)
	}
}

// runningStore is the store's mark as a TUI that runs says it: openEnv's is made before the
// data folder exists, and the folder's links are not followed then.
func runningStore() string {
	return tuictl.StoreMark(filepath.Join(os.Getenv("XDG_DATA_HOME"), "asagao", "store.db"))
}

// Many callers at once, more than the socket answers: the TUI ends once, each caller is
// told so, or that it could not be checked, never that it stays for what it was doing.
func TestAttackQuitTheTUIFromACrowd(t *testing.T) {
	dir, _ := openEnv(t)
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	r := startTUI(t, "--offline --lane prj-a")
	waitActivity(t, r, tuictl.ActivityIdle)
	store := runningStore()
	var closed atomic.Int32
	var wg gosync.WaitGroup
	for range 12 {
		wg.Go(func() {
			out, err := tuictl.QuitNamed(dir, "prj-a", store)
			switch {
			case err != nil:
				t.Error(err)
			case out.State == tuictl.StateClosed:
				closed.Add(1)
				lock, _, err := tuictl.TryLockName(dir, "prj-a")
				if err != nil || lock == nil {
					t.Errorf("closed, but the lane is not free: %v", err)
					return
				}
				lock.Release()
			case out.State == tuictl.StateNotRunning:
			case out.State != tuictl.StateKept || out.Reason != tuictl.ReasonNotAnswering:
				t.Errorf("%+v", out)
			}
		})
	}
	wg.Wait()
	if closed.Load() == 0 {
		t.Errorf("none was told it ended\n%q", r.output())
	}
	select {
	case <-r.end:
	case <-time.After(5 * time.Second):
		t.Fatal("the TUI still runs")
	}
	if code := r.cmd.ProcessState.ExitCode(); code != 0 {
		t.Errorf("exit code %d: %q", code, r.output())
	}
}

// A TUI stopped (SIGSTOP) is kept, and does not end for any of what was asked once it goes on.
func TestAttackQuitTheStoppedTUI(t *testing.T) {
	dir, _ := openEnv(t)
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	r := startTUI(t, "--offline")
	waitActivity(t, r, tuictl.ActivityIdle)
	list, silent, err := tuictl.ListQuit(dir, runningStore())
	if err != nil || len(list) != 1 || len(silent) != 0 {
		t.Fatalf("%v %v %v", list, silent, err)
	}
	wait := tuictl.QueueWait
	setFor(t, &tuictl.QueueWait, 200*time.Millisecond)
	setFor(t, &tuictl.QuitGrace, 100*time.Millisecond)
	if err := r.cmd.Process.Signal(syscall.SIGSTOP); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = r.cmd.Process.Signal(syscall.SIGCONT) })
	// It stops a moment after the signal was sent. Asked before that, it may decide to end in
	// time and stop before it says so: it would then end once it goes on.
	poll.Until(t, "the TUI does not answer", func() bool {
		_, silent, err := tuictl.ListQuit(dir, runningStore())
		return err == nil && len(silent) == 1
	})
	// (sent: the request waits in the socket)
	if out := tuictl.Quit(list[0]); out.State != tuictl.StateKept || out.Reason != tuictl.ReasonNotAnswering {
		t.Errorf("%+v", out)
	}
	if j, code := quitJSON(t); code != 2 || j.State != "kept" || j.Reason != "not_answering" || j.PID != r.cmd.Process.Pid {
		t.Errorf("code %d %+v", code, j)
	}
	if err := r.cmd.Process.Signal(syscall.SIGCONT); err != nil {
		t.Fatal(err)
	}
	// one more comes the same way after them, and finds it going on
	waitActivity(t, r, tuictl.ActivityIdle)
	r.press(t, "/")
	waitActivity(t, r, tuictl.ActivityWriting)
	tuictl.QueueWait = wait
	if j, code := quitJSON(t); code != 2 || j.State != "kept" || j.Reason != "writing" || j.PID != r.cmd.Process.Pid {
		t.Errorf("after it went on: code %d %+v\n%q", code, j, r.output())
	}
	select {
	case <-r.end:
		t.Fatalf("it ended after the callers were told it was kept: %q", r.output())
	default:
	}
}
