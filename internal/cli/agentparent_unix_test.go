//go:build darwin || linux

package cli

import (
	"context"
	"os/exec"
	"strconv"
	"testing"
	"time"

	usecase "github.com/amasok/asagao/internal/app"
)

// A real process: the wait goes on while it runs, and ends when it is killed.
func TestAgentWaitParentProcess(t *testing.T) {
	child := exec.Command("sleep", "60")
	if err := child.Start(); err != nil {
		t.Fatal(err)
	}
	killed := false
	kill := func() {
		if !killed {
			killed = true
			_ = child.Process.Kill()
			_ = child.Wait()
		}
	}
	defer kill()
	e := newAgentWaitEnv(t)
	e.each = func(n int) {
		if n == 5 {
			kill()
		}
	}
	out, _, err := e.run(context.Background(), "wait", "--json", "--wait", (time.Minute).String(), "--parent", strconv.Itoa(child.Process.Pid))
	if err != nil || decode[agentWaited](t, out).Status != usecase.WaitParentGone || e.slept != 5 {
		t.Errorf("%s, %v after %d", out, err, e.slept)
	}
	if w := e.watcher(); w.ID != "" {
		t.Errorf("%+v", w)
	}
}
