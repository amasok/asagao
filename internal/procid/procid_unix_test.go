//go:build darwin || linux

package procid

import (
	"errors"
	"math"
	"os"
	"os/exec"
	"testing"
	"time"
)

func TestFindSelf(t *testing.T) {
	p, err := Find(os.Getpid())
	if err != nil || p.Gone() {
		t.Fatalf("%+v, %v", p, err)
	}
	again, err := Find(os.Getpid())
	if err != nil || again != p {
		t.Errorf("%+v then %+v, %v", p, again, err)
	}
	// the number was given to another process since
	p.start--
	if !p.Gone() {
		t.Error("one that started at another time is taken for it")
	}
}

func TestFindNone(t *testing.T) {
	if _, err := Find(math.MaxInt32); !errors.Is(err, ErrGone) {
		t.Errorf("no such process: %v", err)
	}
	for _, pid := range []int{0, -1, math.MinInt32} {
		if _, err := Find(pid); !errors.Is(err, ErrUnknown) {
			t.Errorf("%d: %v", pid, err)
		}
	}
}

// A child that was killed is gone before its parent waits for it (a zombie), and after.
func TestGoneChild(t *testing.T) {
	cmd := exec.Command("sleep", "60")
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	waited := false
	defer func() {
		if !waited {
			_ = cmd.Process.Kill()
			_ = cmd.Wait()
		}
	}()
	pid := cmd.Process.Pid
	p, err := Find(pid)
	if err != nil || p.Gone() {
		t.Fatalf("while it runs: %+v, %v", p, err)
	}
	if err := cmd.Process.Kill(); err != nil {
		t.Fatal(err)
	}
	for end := time.Now().Add(10 * time.Second); !p.Gone(); time.Sleep(5 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatal("a zombie is taken to run")
		}
	}
	if _, err := Find(pid); !errors.Is(err, ErrGone) {
		t.Errorf("a zombie: %v", err)
	}
	_ = cmd.Wait()
	waited = true
	if !p.Gone() {
		t.Error("after the parent waited for it")
	}
}
