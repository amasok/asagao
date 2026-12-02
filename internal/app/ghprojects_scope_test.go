package app

import (
	"errors"
	"slices"
	"testing"
	"time"
)

// A scope reads the settings again once a minute (not more often), keeps the last projects
// when it cannot read them, and normalizes what it reads; a nil scope has none.
func TestGitHubScopeReload(t *testing.T) {
	now := time.Date(2026, 12, 3, 9, 0, 0, 0, time.UTC)
	read := []string{"amasok/1"}
	var readErr error
	reads := 0
	s := NewGitHubScope([]string{"Amasok/01", "amasok/2"}, []string{"Amasok/Asagao"}, func() ([]string, error) {
		reads++
		return read, readErr
	})
	s.now = func() time.Time { return now }
	s.readAt = now
	if got := s.Projects(); !slices.Equal(got, []string{"amasok/1", "amasok/2"}) || reads != 0 {
		t.Fatalf("at first %v (%d reads)", got, reads)
	}
	if got := s.Repos(); !slices.Equal(got, []string{"amasok/asagao"}) {
		t.Errorf("repos %v", got)
	}
	now = now.Add(59 * time.Second)
	if got := s.Projects(); len(got) != 2 || reads != 0 {
		t.Errorf("read again within a minute: %v (%d reads)", got, reads)
	}
	now = now.Add(time.Second)
	if got := s.Projects(); !slices.Equal(got, []string{"amasok/1"}) || reads != 1 {
		t.Errorf("after a minute: %v (%d reads)", got, reads)
	}
	readErr = errors.New("broken config")
	read = nil
	now = now.Add(time.Minute)
	if got := s.Projects(); !slices.Equal(got, []string{"amasok/1"}) || reads != 2 {
		t.Errorf("an unreadable config: %v (%d reads)", got, reads)
	}
	// the clock going back reads again
	readErr, read = nil, []string{"x/3"}
	now = now.Add(-time.Hour)
	if got := s.Projects(); !slices.Equal(got, []string{"x/3"}) {
		t.Errorf("the clock went back: %v", got)
	}
	var none *GitHubScope
	if none.Projects() != nil || none.Repos() != nil {
		t.Error("a nil scope has projects")
	}
	// what the caller gets is a copy
	got := s.Projects()
	got[0] = "changed/9"
	if s.Projects()[0] != "x/3" {
		t.Error("the scope's projects were changed through what it gave")
	}
}

// Details are stale when never fetched, five minutes old, from the future, or unreadable.
func TestGitHubItemDetailsStale(t *testing.T) {
	now := time.Date(2026, 12, 3, 9, 0, 0, 0, time.UTC)
	for at, want := range map[string]bool{
		"":        true,
		"garbage": true,
		now.Add(-4 * time.Minute).Format(time.RFC3339Nano): false,
		now.Add(-5 * time.Minute).Format(time.RFC3339Nano): true,
		now.Add(time.Minute).Format(time.RFC3339Nano):      true,
	} {
		if got := GitHubItemDetailsStale(at, now); got != want {
			t.Errorf("%q: %v, want %v", at, got, want)
		}
	}
}
