package app

import (
	"errors"
	"slices"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// Many goroutines reading the scope while its clock runs fast (a reload every call) and
// the settings change under it: no race, never a half-read list, and a failing read keeps
// what was there.
func TestAttackGitHubScopeConcurrent(t *testing.T) {
	var tick atomic.Int64
	base := time.Date(2026, 12, 3, 9, 0, 0, 0, time.UTC)
	var reads atomic.Int32
	s := NewGitHubScope([]string{"amasok/1"}, []string{"a/b"}, func() ([]string, error) {
		n := reads.Add(1)
		switch n % 3 {
		case 0:
			return nil, errors.New("broken")
		case 1:
			return []string{"amasok/1", "amasok/2"}, nil
		}
		return []string{"amasok/3"}, nil
	})
	s.now = func() time.Time { return base.Add(time.Duration(tick.Add(1)) * 2 * GitHubScopeReload) }
	valid := [][]string{{"amasok/1"}, {"amasok/1", "amasok/2"}, {"amasok/3"}}
	var wg sync.WaitGroup
	for g := 0; g < 16; g++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := 0; i < 200; i++ {
				ps := s.Projects()
				ok := false
				for _, v := range valid {
					ok = ok || slices.Equal(ps, v)
				}
				if !ok {
					t.Errorf("a list nobody wrote: %v", ps)
					return
				}
				ps[0] = "changed/9" // a copy: never the scope's own
				_ = s.Repos()
			}
		}()
	}
	wg.Wait()
}

// A failed read is not retried at once: the next read waits a minute (the settings file is
// not read again for each call while it is broken).
func TestAttackGitHubScopeBrokenConfigNotHammered(t *testing.T) {
	now := time.Date(2026, 12, 3, 9, 0, 0, 0, time.UTC)
	reads := 0
	s := NewGitHubScope([]string{"amasok/1"}, nil, func() ([]string, error) { reads++; return nil, errors.New("broken") })
	s.now = func() time.Time { return now }
	s.readAt = now
	now = now.Add(time.Minute)
	for range 50 {
		if got := s.Projects(); !slices.Equal(got, []string{"amasok/1"}) {
			t.Fatalf("%v", got)
		}
	}
	if reads != 1 {
		t.Errorf("a broken config was read %d times in one minute", reads)
	}
	// a successful read of an empty list is a choice (no Projects), not an error
	s2 := NewGitHubScope([]string{"amasok/1"}, nil, func() ([]string, error) { return []string{}, nil })
	s2.now = func() time.Time { return now }
	s2.readAt = now.Add(-time.Hour)
	if got := s2.Projects(); len(got) != 0 {
		t.Errorf("the projects taken out of the settings are still shown: %v", got)
	}
	// hostile spec lines are normalized or dropped
	s3 := NewGitHubScope([]string{"../../x/1", "a/b/c", "a/0", "a/-1", "http://x/1", "ok/7", ""}, nil, nil)
	if got := s3.Projects(); !slices.Equal(got, []string{"ok/7"}) {
		t.Errorf("hostile specs kept: %v", got)
	}
}
