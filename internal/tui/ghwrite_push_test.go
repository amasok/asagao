package tui

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/amasok/asagao/internal/app"
	"github.com/amasok/asagao/internal/readmodel"
)

// pushingProvider is GitHub's provider whose sends answer results in turn (the last one
// again once they run out).
type pushingProvider struct {
	countingProvider
	mu      sync.Mutex
	results []readmodel.PushResult
	errs    []error
	pushes  int
}

func (p *pushingProvider) Push(context.Context) (readmodel.PushResult, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	i := min(p.pushes, len(p.results)-1)
	p.pushes++
	return p.results[i], p.errs[i]
}

func (p *pushingProvider) count() int {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.pushes
}

// pushingHarness is a writable GitHub Project's harness whose GitHub is p.
func pushingHarness(t *testing.T, p *pushingProvider) *harness {
	t.Helper()
	old := githubPushAgainAfter
	githubPushAgainAfter = time.Millisecond
	t.Cleanup(func() { githubPushAgainAfter = old })
	st, _ := githubSeedWith(t, true)
	remote := app.NewRemote(app.RemoteConfig{
		Connect: func(context.Context) (app.AsanaPort, error) { return nil, errors.New("asana is not used") },
		GitHub:  func(context.Context) (app.Provider, error) { return p, nil },
	})
	d := onStore(st, Deps{Now: func() time.Time { return testNow }, Remote: remote})
	d.App = d.App.WithGitHubScope(app.NewGitHubScope([]string{"amasok/1", "amasok/9"}, nil, nil))
	testStores.Store(d.App, st)
	m := New(context.Background(), d)
	h := &harness{t: t, m: m}
	h.send(windowSize(200, 60))
	h.run(m.Init())
	return h
}

// What a send leaves (a change queued after it read the outbox) is sent again at once,
// and the status says it went.
func TestGitHubPushSendsWhatWasLeft(t *testing.T) {
	p := &pushingProvider{
		results: []readmodel.PushResult{{Sent: 1, Remaining: 1}, {Sent: 1}},
		errs:    []error{nil, nil},
	}
	h := pushingHarness(t, p)
	h.openGitHubItemField("gh:PVTI_4", "Status")
	h.key("enter")
	h.choose("● Done")
	if n := p.count(); n != 2 {
		t.Errorf("%d sends, want 2 (the one left sent again)", n)
	}
	if h.m.status != "Status を Done にしました (GitHub に送りました)" {
		t.Errorf("said %q", h.m.status)
	}
}

// Another asagao sending: tried again a few times, then said as it is; while GitHub's sends
// are held, never tried again.
func TestGitHubPushBusyAndHeld(t *testing.T) {
	p := &pushingProvider{
		results: []readmodel.PushResult{{Busy: true}},
		errs:    []error{readmodel.ErrPushBusy},
	}
	h := pushingHarness(t, p)
	h.openGitHubItemField("gh:PVTI_4", "Status")
	h.key("enter")
	h.choose("● Done")
	if n := p.count(); n != 1+githubPushTries {
		t.Errorf("%d sends, want %d", n, 1+githubPushTries)
	}
	if !strings.Contains(h.m.status, "別の asagao") {
		t.Errorf("said %q", h.m.status)
	}

	p2 := &pushingProvider{
		results: []readmodel.PushResult{{Held: readmodel.HeldScope, Remaining: 1}},
		errs:    []error{nil},
	}
	h2 := pushingHarness(t, p2)
	h2.openGitHubItemField("gh:PVTI_4", "Status")
	h2.key("enter")
	h2.choose("● Done")
	if n := p2.count(); n != 1 {
		t.Errorf("%d sends while held, want 1", n)
	}
	if h2.m.githubHeld.held != readmodel.HeldScope {
		t.Errorf("held %+v", h2.m.githubHeld)
	}
	// another asagao's send says nothing of why it holds: what was known stays
	h2.m.noteGitHubPush(&readmodel.PushResult{Busy: true})
	if h2.m.githubHeld.held != readmodel.HeldScope {
		t.Errorf("a busy send forgot why GitHub's sends wait: %+v", h2.m.githubHeld)
	}
}

// A change queued while a send runs is sent when it ends, not left to the next sync.
func TestGitHubPushQueuedWhileSending(t *testing.T) {
	p := &pushingProvider{results: []readmodel.PushResult{{Sent: 1}}, errs: []error{nil}}
	h := pushingHarness(t, p)
	h.m.githubPush.running = true // a send of an earlier change runs
	h.openGitHubItemField("gh:PVTI_4", "Status")
	h.key("enter")
	h.choose("● Done")
	if n := p.count(); n != 0 {
		t.Fatalf("%d sends while one ran, want 0", n)
	}
	// the earlier send ends, having left the new change
	h.send(githubPushedMsg{said: "Status を Todo にしました", rep: app.PushReport{Result: &readmodel.PushResult{Sent: 1, Remaining: 1}}})
	if n := p.count(); n != 1 {
		t.Errorf("%d sends after the first ended, want 1", n)
	}
	if h.m.status != "Status を Done にしました (GitHub に送りました)" {
		t.Errorf("said %q", h.m.status)
	}
}

// H / L on a card of a Project only read: the cursor stays in its column.
func TestGitHubReadOnlyBoardCursorStays(t *testing.T) {
	h, _, _ := newGitHubHarnessWith(t, 200, 60, false)
	h.openGitHubProject("amasok/1")
	h.key("v")
	if !h.m.boardActive() {
		t.Fatalf("no board (%s)", h.m.status)
	}
	for h.m.boardSelected() == nil || h.m.boardSelected().GID != "gh:PVTI_2" { // a middle column
		h.key("l")
		if h.m.board.col > 5 {
			t.Fatal("no card PVTI_2")
		}
	}
	for _, k := range []string{"L", "H"} {
		before := h.m.board.col
		h.key(k)
		if h.m.board.col != before || h.m.status != tGitHubReadOnly.In(h.m.lang) {
			t.Errorf("%s: column %d → %d, said %q", k, before, h.m.board.col, h.m.status)
		}
	}
}
