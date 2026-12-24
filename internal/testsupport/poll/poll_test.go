package poll

import (
	"fmt"
	"testing"
	"testing/synctest"
	"time"
)

// failing is a test that keeps what it fails with.
type failing struct {
	testing.TB
	said string
}

func (*failing) Helper() {}

func (f *failing) Fatalf(format string, args ...any) {
	f.said = fmt.Sprintf(format, args...)
	panic(f)
}

func until(f *failing, what string, ok func() bool) {
	defer func() {
		if p := recover(); p != nil && p != any(f) {
			panic(p)
		}
	}()
	Until(f, what, ok)
}

func TestUntil(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		start := time.Now()
		f, looks := &failing{}, 0
		until(f, "the third look", func() bool { looks++; return looks == 3 })
		if f.said != "" || looks != 3 || time.Since(start) != 2*every {
			t.Errorf("%d looks in %s, failed with %q", looks, time.Since(start), f.said)
		}
	})
}

// What is so at once is not waited for.
func TestUntilAtOnce(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		start := time.Now()
		until(&failing{TB: t}, "now", func() bool { return true })
		if d := time.Since(start); d != 0 {
			t.Errorf("waited %s", d)
		}
	})
}

// It fails at the limit, with what it waited for.
func TestUntilNever(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		start := time.Now()
		f := &failing{}
		until(f, "the row is written", func() bool { return false })
		if f.said != "not within 30s: the row is written" {
			t.Errorf("failed with %q", f.said)
		}
		if d := time.Since(start); d < limit || d > limit+2*every {
			t.Errorf("gave up after %s", d)
		}
	})
}

// A look that itself takes past the limit is not the last one: a machine that stood still
// does not fail a test whose condition is true by then.
func TestUntilSlowLook(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		f, looks := &failing{}, 0
		until(f, "the second look", func() bool {
			looks++
			time.Sleep(2 * limit) // (the bubble's clock)
			return looks == 2
		})
		if f.said != "" || looks != 2 {
			t.Errorf("%d looks, failed with %q", looks, f.said)
		}
	})
}
