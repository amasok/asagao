package store

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/amasok/asagao/internal/domain/desk"
	"github.com/amasok/asagao/internal/readmodel"
)

// The limits of the Chrome extension's comments at their edges, and two processes on one
// store (Issue #436, chrome-inline design-write.md 2 章).

// A comment leaves the minute exactly a minute after it was written, and the hour exactly an
// hour after: not before, to the nanosecond.
func TestDeskChromeRateEdges(t *testing.T) {
	ctx := context.Background()
	for _, tc := range []struct {
		name  string
		n     int
		step  time.Duration // between two of the first n
		until time.Duration // after the first, when one more is taken again
	}{
		{"minute", desk.ChromeCommentsPerMinute, time.Second, time.Minute},
		{"hour", desk.ChromeCommentsPerHour, 30 * time.Second, time.Hour},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := openDeskStore(t)
			g := chromeTask(t, s)
			for i := range tc.n {
				_, err := s.DeskAddComment(ctx, g, "はい", desk.ByChrome, testNow.Add(time.Duration(i)*tc.step))
				must(t, err)
			}
			if _, err := s.DeskAddComment(ctx, g, "早い", desk.ByChrome, testNow.Add(tc.until-time.Nanosecond)); !errors.Is(err, desk.ErrChromeRate) {
				t.Errorf("a nanosecond before: %v", err)
			}
			if _, err := s.DeskAddComment(ctx, g, "よい", desk.ByChrome, testNow.Add(tc.until)); err != nil {
				t.Errorf("at %v: %v", tc.until, err)
			}
		})
	}
}

// Two stores on one file (two asagao started by Chrome at once) do not write past the limit,
// and none fails as busy.
func TestDeskChromeRateTwoProcesses(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "store.db")
	one := openNew(t, path)
	g := chromeTask(t, one)
	two, err := Open(ctx, path)
	must(t, err)
	t.Cleanup(func() { two.Close() })

	var wg sync.WaitGroup
	start := make(chan struct{})
	errs := make([]error, 4*desk.ChromeCommentsPerMinute)
	for i := range errs {
		s := []*Store{one, two}[i%2]
		wg.Go(func() {
			<-start
			_, errs[i] = s.DeskAddComment(ctx, g, fmt.Sprint("返事 ", i), desk.ByChrome, testNow)
		})
	}
	close(start)
	wg.Wait()
	wrote := 0
	for _, err := range errs {
		switch {
		case err == nil:
			wrote++
		case !errors.Is(err, desk.ErrChromeRate):
			t.Errorf("%v", err)
		}
	}
	mine, err := one.DeskCommentsMine(ctx, g, desk.ByChrome)
	must(t, err)
	if wrote != desk.ChromeCommentsPerMinute || mine.Count != desk.ChromeCommentsPerMinute {
		t.Errorf("wrote %d, the store has %d", wrote, mine.Count)
	}
}

// The same state given to two stores at once adds one comment: the comparison is in the
// write's transaction.
func TestDeskChromeSameStateTwoProcesses(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "store.db")
	one := openNew(t, path)
	g := chromeTask(t, one)
	two, err := Open(ctx, path)
	must(t, err)
	t.Cleanup(func() { two.Close() })

	var wg sync.WaitGroup
	start := make(chan struct{})
	errs := make([]error, 8)
	for i := range errs {
		s := []*Store{one, two}[i%2]
		wg.Go(func() {
			<-start
			_, errs[i] = s.DeskAddCommentExpect(ctx, g, "はい", desk.ByChrome, &readmodel.CommentsMine{}, testNow)
		})
	}
	close(start)
	wg.Wait()
	wrote := 0
	for _, err := range errs {
		switch {
		case err == nil:
			wrote++
		case !errors.Is(err, readmodel.ErrCommentChanged):
			t.Errorf("%v", err)
		}
	}
	mine, err := one.DeskCommentsMine(ctx, g, desk.ByChrome)
	must(t, err)
	if wrote != 1 || mine.Count != 1 {
		t.Errorf("wrote %d, the store has %d", wrote, mine.Count)
	}
}
