//go:build unix

package clipboard

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

// pidIn waits for the pid the fake command wrote to file.
func pidIn(t *testing.T, file string) int {
	t.Helper()
	for range 100 {
		if b, err := os.ReadFile(file); err == nil && strings.HasSuffix(string(b), "\n") {
			pid, err := strconv.Atoi(strings.TrimSpace(string(b)))
			if err != nil {
				t.Fatal(err)
			}
			return pid
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatalf("no pid in %s", file)
	return 0
}

// alive reports whether pid still runs (a zombie, not yet reaped by init, counts as gone
// only once reaped: wait a little for it).
func alive(pid int) bool {
	for range 50 {
		if syscall.Kill(pid, 0) != nil {
			return false
		}
		time.Sleep(20 * time.Millisecond)
	}
	return true
}

// forker is a fake xclip that forks a child writing its pid to file and sleeping, then
// ends with tail (the child holds none of the command's pipes).
func forker(t *testing.T, f fakeBin, file, tail string) {
	t.Helper()
	script := "#!/bin/sh\n(sh -c 'echo $$ > \"$0\"; exec sleep 30' '" + file + "' </dev/null >/dev/null 2>&1 &)\n" + tail + "\n"
	if err := os.WriteFile(filepath.Join(f.dir, "xclip"), []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
}

// When the time is up, the child the command forked is stopped with it (Issue #289).
func TestTimeoutStopsTheGroup(t *testing.T) {
	f := newFakeBin(t)
	file := filepath.Join(f.dir, "child.pid")
	forker(t, f, file, "sleep 30")
	_, err := copyWith(context.Background(), "x", linuxSys(f))
	var re *RunError
	if !errors.As(err, &re) || !re.Timeout {
		t.Fatalf("err = %#v", err)
	}
	pid := pidIn(t, file)
	if alive(pid) {
		_ = syscall.Kill(pid, syscall.SIGKILL)
		t.Fatalf("the child %d runs on after the time was up", pid)
	}
}

// When the command ends by itself, the child it left (the one serving the clipboard) is
// left alone.
func TestSuccessKeepsTheChild(t *testing.T) {
	f := newFakeBin(t)
	file := filepath.Join(f.dir, "child.pid")
	forker(t, f, file, "cat >/dev/null; exit 0")
	if _, err := copyWith(context.Background(), "x", linuxSys(f)); err != nil {
		t.Fatal(err)
	}
	pid := pidIn(t, file)
	t.Cleanup(func() { _ = syscall.Kill(pid, syscall.SIGKILL) })
	time.Sleep(200 * time.Millisecond)
	if syscall.Kill(pid, 0) != nil {
		t.Fatalf("the child %d was stopped after a copy that worked", pid)
	}
}
