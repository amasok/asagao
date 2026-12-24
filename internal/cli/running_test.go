package cli

import (
	"runtime"
	"strings"
	"testing"

	"github.com/amasok/asagao/internal/testsupport/poll"
)

// What a test cannot be told of what runs in its own process, it reads off the goroutines:
// that something came to a point where it waits, or that something left behind has ended.

// running reports whether a goroutine is in a function whose name has fn in it. (That it was
// started by one does not count.)
func running(fn string) bool {
	buf := make([]byte, 1<<20)
	for {
		n := runtime.Stack(buf, true)
		if n < len(buf) {
			buf = buf[:n]
			break
		}
		buf = make([]byte, 2*len(buf))
	}
	for line := range strings.Lines(string(buf)) {
		if strings.Contains(line, fn) && !strings.HasPrefix(line, "\t") && !strings.HasPrefix(line, "created by ") {
			return true
		}
	}
	return false
}

// mustBeRunning fails the test unless fn runs now. It goes before waitEnded, so that a
// function that got another name is not taken for one that ended.
func mustBeRunning(t *testing.T, fn string) {
	t.Helper()
	if !running(fn) {
		t.Fatalf("%s does not run", fn)
	}
}

func waitEnded(t *testing.T, fn string) {
	t.Helper()
	poll.Until(t, fn+" ended", func() bool { return !running(fn) })
}

// waitForLockWait waits until something in this process waits for a lock of a store.
func waitForLockWait(t *testing.T) {
	t.Helper()
	poll.Until(t, "SQLite waits for the lock", func() bool { return running("sqlite3InvokeBusyHandler") })
}
