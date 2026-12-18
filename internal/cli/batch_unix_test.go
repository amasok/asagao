//go:build unix

package cli

import (
	"path/filepath"
	"syscall"
	"testing"
	"time"
)

// A FIFO given as --reason-file or --file is refused at once (never waited on).
func TestBatchRunRefusesFIFO(t *testing.T) {
	a := newApprovalCLI(t, reqCfg, 0o600, "agent")
	plan := writeFile(t, "plan.json", testBatchPlan)
	fifo := filepath.Join(t.TempDir(), "fifo")
	if err := syscall.Mkfifo(fifo, 0o600); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{{"--file", plan, "--reason-file", fifo}, {"--file", fifo}} {
		done := make(chan error, 1)
		go func() {
			_, err := a.run(append([]string{"batch", "run"}, args...)...)
			done <- err
		}()
		select {
		case err := <-done:
			if err == nil {
				t.Errorf("%q: a FIFO was taken", args)
			}
		case <-time.After(10 * time.Second):
			t.Fatalf("%q: waited on a FIFO", args)
		}
	}
	if c := a.calls(); len(c) != 0 {
		t.Fatalf("Asana got %q", c)
	}
}
