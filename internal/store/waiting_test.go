package store

import (
	"context"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/amasok/asagao/internal/testsupport/poll"
)

// What waits for a lock tells nobody, but looks at its context's Done each time it finds the
// lock held: that is how the tests know that it waits (ADR 0014).
const (
	// inLockMigrate waits for a lock file (migrateWithBackup, ResetGitHub).
	inLockMigrate = "/store.lockMigrate"
	// inWriteLock waits for SQLite's write lock: the driver's busy handler, under busy_timeout.
	inWriteLock = "modernc.org/sqlite.busyHandler"
	// inWriteYield leaves the write lock free between two transactions of UpsertTasks.
	inWriteYield = "/store.(*Store).upsertTasks"
)

// onWait is ctx that calls waits the first time the function in (the end of its name) begins
// to wait, from the goroutine that waits and before it does.
func onWait(ctx context.Context, in string, waits func()) context.Context {
	done := ctx.Done()
	if done == nil {
		done = make(chan struct{}) // (the driver does not look at a context that cannot end)
	}
	return waitingContext{ctx, done, in, sync.OnceFunc(waits)}
}

type waitingContext struct {
	context.Context
	done  <-chan struct{}
	in    string
	waits func()
}

func (c waitingContext) Done() <-chan struct{} {
	pc := make([]uintptr, 8)
	c.asked(pc[:runtime.Callers(2, pc)])
	return c.done
}

// asked calls waits when Done was called by the function in.
func (c waitingContext) asked(by []uintptr) {
	if f, _ := runtime.CallersFrames(by).Next(); strings.HasSuffix(f.Function, c.in) {
		c.waits()
	}
	if of, ok := c.Context.(waitingContext); ok { // (an onWait of an onWait)
		of.asked(by)
	}
}

// waitLimit is how long a test waits for what must come: it only tells that it fails.
const waitLimit = 30 * time.Second

// awaitWait waits until waiting is closed, by an onWait. done gives what the call returns:
// it must not return before it waits.
func awaitWait(t *testing.T, waiting <-chan struct{}, done <-chan error) {
	t.Helper()
	select {
	case <-waiting:
	case err := <-done:
		t.Fatalf("it did not wait for the lock: %v", err)
	case <-time.After(waitLimit):
		t.Fatal("it neither waits for the lock nor returns")
	}
}

// goroutinesIn is how many goroutines are in the function fn of this package now: for what
// waits in a system call, without a context (lockFile).
func goroutinesIn(fn string) int {
	buf := make([]byte, 1<<20)
	for {
		n := runtime.Stack(buf, true)
		if n < len(buf) {
			return strings.Count(string(buf[:n]), "/store."+fn+"(")
		}
		buf = make([]byte, 2*len(buf))
	}
}

// awaitWriteLock waits until another connection holds the write lock of the store at path,
// or done is closed (then false).
func awaitWriteLock(t *testing.T, path string, done <-chan struct{}) (held bool) {
	t.Helper()
	conn, err := otherProcess(t, path, 0).Conn(context.Background())
	must(t, err)
	defer conn.Close()
	poll.Until(t, filepath.Base(path)+" is being written, or the writer is done", func() bool {
		select {
		case <-done:
			return true
		default:
		}
		if _, err := conn.ExecContext(context.Background(), "BEGIN IMMEDIATE"); err != nil {
			if !isBusy(err) {
				t.Fatal(err)
			}
			held = true
			return true
		}
		_, err := conn.ExecContext(context.Background(), "ROLLBACK")
		must(t, err)
		return false
	})
	return held
}
