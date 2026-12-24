// Package poll looks again until something is so, for the tests that nothing can tell: what
// they wait for is in another process, in a file or in the store (ADR 0014). Where the test
// can be told (a channel, a WaitGroup, a fake that stops and is let go, testing/synctest),
// it waits for that instead.
//
// It is the only place where a test may sleep: internal/archtest stops the others.
package poll

import (
	"testing"
	"time"
)

const (
	// limit is how long Until looks. It only tells that a test fails, so it is long: a slow
	// machine does not reach it. A test must not count on it to show that something is quick.
	limit = 30 * time.Second
	// every is the time between two looks.
	every = 5 * time.Millisecond
)

// Until returns once ok is true, and fails the test, saying what it waited for, when it is
// not within 30 seconds. ok is called from the test's goroutine, so it may end the test
// itself. what is what ok waits for ("the row is written").
//
// It does not show that something does not happen: one look right after says as much. Send
// something that passes the same way after it, and see that nothing came before.
func Until(t testing.TB, what string, ok func() bool) {
	t.Helper()
	for end := time.Now().Add(limit); ; time.Sleep(every) {
		last := time.Now().After(end) // (before the look: the last one is made after the limit)
		if ok() {
			return
		}
		if last {
			t.Fatalf("not within %s: %s", limit, what)
		}
	}
}
