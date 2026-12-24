//go:build unix

package clipboard

import (
	"context"
	"errors"
	"path/filepath"
	"testing"
	"time"
)

// A caller's cancel stops the command's group too, not only the command (Issue #289).
func TestAttackCancelStopsTheGroup(t *testing.T) {
	f := newFakeBin(t)
	file := filepath.Join(f.dir, "child.pid")
	forker(t, f, file, "sleep 30")
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	ended := make(chan error, 1)
	go func() {
		_, err := copyWith(ctx, "x", linuxSys(f))
		ended <- err
	}()
	pid := pidIn(t, file)
	cancel()
	err := <-ended
	var re *RunError
	if !errors.As(err, &re) || re.Timeout {
		t.Errorf("err = %#v after cancel", err)
	}
	mustEnd(t, pid)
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
	mustEnd(t, pidIn(t, file))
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
	mustServe(t, file)
}
