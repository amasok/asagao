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

	"github.com/amasok/asagao/internal/testsupport/poll"
)

// pidIn waits for the pid the fake command wrote to file.
func pidIn(t *testing.T, file string) int {
	t.Helper()
	pid := 0
	poll.Until(t, "a pid in "+file, func() bool {
		b, err := os.ReadFile(file)
		if err != nil || !strings.HasSuffix(string(b), "\n") {
			return false
		}
		if pid, err = strconv.Atoi(strings.TrimSpace(string(b))); err != nil {
			t.Fatal(err)
		}
		return true
	})
	return pid
}

// mustEnd waits until pid does not run any more (a zombie, not yet reaped by init, counts
// as gone only once reaped). The child of forker does not end by itself.
func mustEnd(t *testing.T, pid int) {
	t.Helper()
	poll.Until(t, "the child "+strconv.Itoa(pid)+" is stopped", func() bool { return syscall.Kill(pid, 0) != nil })
}

// forker is a fake xclip that forks a child writing its pid to file and waiting to be
// spoken to (mustServe), then ends with tail (the child holds none of the command's
// pipes). The child ends with the test.
func forker(t *testing.T, f fakeBin, file, tail string) {
	t.Helper()
	if err := syscall.Mkfifo(file+".in", 0o600); err != nil {
		t.Fatal(err)
	}
	in, err := os.OpenFile(file+".in", os.O_RDWR, 0) // (held open: the child's read waits, and ends with it)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { in.Close() })
	script := "#!/bin/sh\n(sh -c 'echo $$ > \"$0\"; read x < \"$0.in\" && echo \"$x\" > \"$0.out\"' '" + file + "' </dev/null >/dev/null 2>&1 &)\n" + tail + "\n"
	if err := os.WriteFile(filepath.Join(f.dir, "xclip"), []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
}

// mustServe speaks to the child of forker, which answers: a signal sent to it before would
// have stopped it first.
func mustServe(t *testing.T, file string) {
	t.Helper()
	pid := pidIn(t, file)
	in, err := os.OpenFile(file+".in", os.O_RDWR, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer in.Close()
	if _, err := in.WriteString("still there\n"); err != nil {
		t.Fatal(err)
	}
	poll.Until(t, "the child answers", func() bool {
		gone := syscall.Kill(pid, 0) != nil // (before the look: it ends once it answered)
		b, _ := os.ReadFile(file + ".out")
		if string(b) == "still there\n" {
			return true
		}
		if gone {
			t.Fatalf("the child %d was stopped", pid)
		}
		return false
	})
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
	mustEnd(t, pidIn(t, file))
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
	mustServe(t, file)
}
