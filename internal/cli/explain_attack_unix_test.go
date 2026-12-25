//go:build unix

package cli

import (
	"os"
	"path/filepath"
	"syscall"
	"testing"
	"time"

	"github.com/amasok/asagao/internal/testsupport/poll"
)

// Ctrl-C and SIGTERM only stop the waiting: asagao explain returns without an error and
// says nothing, and the command goes on. (Without the handler the signal would end the
// test binary.)
func TestAttackExplainSignalStopsOnlyTheWaiting(t *testing.T) {
	for _, sig := range []syscall.Signal{syscall.SIGINT, syscall.SIGTERM} {
		t.Run(sig.String(), func(t *testing.T) {
			dir := t.TempDir()
			gate, marker := filepath.Join(dir, "gate"), filepath.Join(dir, "marker")
			if err := syscall.Mkfifo(gate, 0o600); err != nil {
				t.Fatal(err)
			}
			explainEnv(t, "read x < "+gate+"; echo went-on > "+marker)
			// asked for the clock once the signals are watched: the signal is sent then,
			// and the clock never fires
			after := func(time.Duration) <-chan time.Time {
				if err := syscall.Kill(os.Getpid(), sig); err != nil {
					t.Error(err)
				}
				return nil
			}
			out, errOut, err := runExplainCmd(t, after, "1")
			if err != nil || out != "" || errOut != "" {
				t.Fatalf("%v %q %q", err, out, errOut)
			}
			f, err := os.OpenFile(gate, os.O_WRONLY, 0)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := f.WriteString("\n"); err != nil {
				t.Fatal(err)
			}
			f.Close()
			poll.Until(t, "the command went on", func() bool {
				b, err := os.ReadFile(marker)
				return err == nil && string(b) == "went-on\n"
			})
		})
	}
}
