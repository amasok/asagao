//go:build unix

package clipboard

import (
	"context"
	"errors"
	"path/filepath"
	"syscall"
	"testing"
	"time"
)

// A caller's cancel stops the command's group too, not only the command (Issue #289).
func TestAttackCancelStopsTheGroup(t *testing.T) {
	f := newFakeBin(t)
	file := filepath.Join(f.dir, "child.pid")
	forker(t, f, file, "sleep 30")
	ctx, cancel := context.WithCancel(context.Background())
	go func() {
		pidIn(t, file)
		cancel()
	}()
	start := time.Now()
	_, err := copyWith(ctx, "x", linuxSys(f))
	if err == nil {
		t.Fatal("no error after cancel")
	}
	if d := time.Since(start); d > Timeout {
		t.Errorf("cancel took %v", d)
	}
	pid := pidIn(t, file)
	if alive(pid) {
		_ = syscall.Kill(pid, syscall.SIGKILL)
		t.Fatalf("the child %d runs on after the cancel", pid)
	}
}

// A command that ignores SIGTERM and holds the group is still stopped (SIGKILL), and the
// error says it was the time.
func TestAttackTimeoutIgnoresTerm(t *testing.T) {
	f := newFakeBin(t)
	file := filepath.Join(f.dir, "child.pid")
	forker(t, f, file, "trap '' TERM; while :; do sleep 1; done")
	start := time.Now()
	_, err := copyWith(context.Background(), "x", linuxSys(f))
	var re *RunError
	if !errors.As(err, &re) || !re.Timeout {
		t.Fatalf("err = %#v", err)
	}
	if d := time.Since(start); d > Timeout+WaitDelay+2*time.Second {
		t.Errorf("took %v", d)
	}
	pid := pidIn(t, file)
	if alive(pid) {
		_ = syscall.Kill(pid, syscall.SIGKILL)
		t.Fatalf("the child %d runs on", pid)
	}
}

// A command that fails by itself (not the time) leaves a forked child alone as well.
func TestAttackFailureKeepsTheChild(t *testing.T) {
	f := newFakeBin(t)
	file := filepath.Join(f.dir, "child.pid")
	forker(t, f, file, "cat >/dev/null; exit 3")
	_, err := copyWith(context.Background(), "x", linuxSys(f))
	var re *RunError
	if !errors.As(err, &re) || re.Timeout {
		t.Fatalf("err = %#v", err)
	}
	pid := pidIn(t, file)
	t.Cleanup(func() { _ = syscall.Kill(pid, syscall.SIGKILL) })
	time.Sleep(200 * time.Millisecond)
	if syscall.Kill(pid, 0) != nil {
		t.Errorf("the child %d was stopped after a plain failure", pid)
	}
}
