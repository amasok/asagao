//go:build unix

package cli

import (
	"context"
	"path/filepath"
	"syscall"
	"testing"
	"time"
)

// A FIFO as --file is refused at once, not read (nobody writes to it).
func TestAttackAgentAnswerFIFO(t *testing.T) {
	e := newAgentWaitEnv(t)
	fifo := filepath.Join(t.TempDir(), "fifo")
	if err := syscall.Mkfifo(fifo, 0o600); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() {
		_, _, err := e.run(context.Background(), "answer", "req:0123456789abcdef", "--watcher", "w:00000000000000000000000000000001", "--file", fifo)
		done <- err
	}()
	select {
	case err := <-done:
		if err == nil {
			t.Error("accepted")
		}
	case <-time.After(5 * time.Second):
		t.Fatal("it reads the FIFO")
	}
}
