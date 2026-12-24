package app

import (
	"context"
	"errors"
	"strings"
	stdsync "sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	ghmodel "github.com/amasok/asagao/internal/github/model"
	"github.com/amasok/asagao/internal/readmodel"
)

// ParsePullSpec: odd forms of a URL, a number, a repository are no pull request.
func TestParsePullSpecAttack(t *testing.T) {
	bad := []string{
		"https://u@github.com/o/r/pull/1", "https://u:p@github.com/o/r/pull/1", "HTTPS://github.com/o/r/pull/1", "https://GITHUB.com/o/r/pull/1", "https://github.com:443/o/r/pull/1",
		"https://github.com./o/r/pull/1", "https://github.com@evil.example/o/r/pull/1", "https://github.com:x@github.com/o/r/pull/1",
		"https://github.com\\@evil/o/r/pull/1", "https://github.com/o/r/pull/1\n\x00", "https://github.com/o/r/pull/1\x00",
		"https://github.com/o/r/pull/\x1b[2J1", "https://github.com/o%2Fr/x/pull/1", "https://github.com/o/r%2Fx/pull/1",
		"https://github.com//o/r/pull/1", "https://github.com/o/r/pull/%31%0a", "https://github.com/o/r/pull/١٢",
		"https://github.com/o/r/pull/1_0", "https://github.com/o/r/pull/+1", "https://github.com/o/r/pull/-1",
		"https://github.com/o/r/pull/0", "https://github.com/o/r/pull/00000000000", "https://github.com/o/r/pull/12345678901",
		"https://github.com/o/r/pulls/1", "https://github.com/o/r/Pull/1", "https://github.com/o/r/pull",
		"https://github.com/o/pull/1", "https://github.com/o/r/pull/1 x", "o/r#1\u0085x", "o/r#１",
		"o/r#1#2", "o/r##1", "o /r#1", "o/r #1", "o/ r#1", "/r#1", "o/#1", "o//r#1", "o/r/#1", "o/.#1", "o/..#1",
		"github.com/o/r/pull/1", "git@github.com:o/r#1", "gh:PR_1", "gh:PR_1#1", "\x00", "\x1b", "#", "o/r#",
	}
	for _, s := range bad {
		for _, withID := range []bool{false, true} {
			if s == "gh:PR_1" && withID {
				continue
			}
			if got, err := ParsePullSpec(s, withID); !errors.Is(err, ErrPullSpec) {
				t.Errorf("ParsePullSpec(%q, %v) = %+v, %v", s, withID, got, err)
			}
		}
	}
	// A leading zero, a long tail, a fragment and a query are fine; the number is plain.
	for s, want := range map[string]int{
		"https://github.com/o/r/pull/0001":                1,
		"https://github.com/o/r/pull/7/commits/abc?x=%0a": 7,
		"https://github.com/o/r/pull/7#issuecomment-1":    7,
		"https://github.com/o/r/pull/7/":                  7,
		"o/r#0000000007":                                  7,
		"https://github.com/o/r/pull/9999999999":          9999999999,
	} {
		if got, err := ParsePullSpec(s, false); err != nil || got.Number != want || got.Repo != "o/r" || got.ID != "" {
			t.Errorf("ParsePullSpec(%q) = %+v, %v", s, got, err)
		}
	}
	// "gh:" is an id only where the caller says so; with it, nothing else is read.
	if _, err := ParsePullSpec("gh:PR_1", false); !errors.Is(err, ErrPullSpec) {
		t.Errorf("an id for the CLI: %v", err)
	}
	for _, s := range []string{"gh:PR_1 ", " gh:PR_1"} {
		if got, err := ParsePullSpec(s, true); err != nil || got.ID != "gh:PR_1" || got.Repo != "" || got.Number != 0 {
			t.Errorf("%q: %+v, %v", s, got, err)
		}
	}
	for _, s := range []string{"gh:PR 1", "gh:PR\n1", "gh:PR\x001", "gh:PR_1\x1b", "gh:gh:PR_1", "gh:PR.1", "gh:PR%0a", "gh:日本", "gh:" + strings.Repeat("a", 101)} {
		if got, err := ParsePullSpec(s, true); !errors.Is(err, ErrPullSpec) {
			t.Errorf("ParsePullSpec(%q, true) = %+v, %v", s, got, err)
		}
	}
	if _, err := ParsePullSpec("gh:"+strings.Repeat("a", 100), true); err != nil {
		t.Errorf("a 100-character id: %v", err)
	}
}

// Whatever is accepted is of a clean form: a valid repository of printable ASCII, 1 <= n.
func FuzzParsePullSpec(f *testing.F) {
	for _, s := range []string{"https://github.com/o/r/pull/1", "o/r#1", "gh:PR_1", "https://github.com/o/r/pull/1/files?x#y", "o/r#0"} {
		f.Add(s, true)
		f.Add(s, false)
	}
	f.Fuzz(func(t *testing.T, s string, withID bool) {
		got, err := ParsePullSpec(s, withID)
		if err != nil {
			if !errors.Is(err, ErrPullSpec) {
				t.Fatalf("%q: %v", s, err)
			}
			return
		}
		if got.ID != "" {
			if !withID || got.Repo != "" || got.Number != 0 || !strings.HasPrefix(got.ID, "gh:") || !nodeID(strings.TrimPrefix(got.ID, "gh:")) {
				t.Fatalf("%q: %+v", s, got)
			}
			return
		}
		if got.Number <= 0 || got.Number > 9999999999 || !strings.Contains(got.Repo, "/") {
			t.Fatalf("%q: %+v", s, got)
		}
		for _, r := range got.Repo {
			if r < 0x21 || r > 0x7e {
				t.Fatalf("%q: repo %q", s, got.Repo)
			}
		}
	})
}

// What GitHub (or the network) says is never shown as it came: the error is a fixed
// sentence, whatever control characters the answer holds.
func TestManualLinkErrorsAreFixedSentences(t *testing.T) {
	evil := "\x1b[31mevil\x1b]0;x\x07\nsecond line"
	for _, err := range []error{
		errors.New(evil), readmodel.ErrTokenRefused, errors.Join(readmodel.ErrTokenRefused, errors.New(evil)),
		&ghmodel.RateLimitedError{Until: time.Now()}, errors.Join(ghmodel.ErrPullNotFound, errors.New(evil)),
	} {
		for _, by := range []string{"mcp:x", "tui"} {
			m, st := newLinks(by, &fakeFetcher{err: err})
			_, got := m.Link(context.Background(), linkTask, spec2)
			if got == nil || strings.ContainsAny(got.Error(), "\x1b\x07\n") || len(st.writes) != 0 {
				t.Errorf("%s %v: %q, %d writes", by, err, got, len(st.writes))
			}
		}
	}
}

// A context that is done reaches the caller as it is, and nothing is written.
func TestManualLinkCanceled(t *testing.T) {
	for _, e := range []error{context.Canceled, context.DeadlineExceeded} {
		m, st := newLinks("tui", &fakeFetcher{err: e})
		if _, err := m.Link(context.Background(), linkTask, spec2); !errors.Is(err, e) || len(st.writes) != 0 {
			t.Errorf("%v: %v, %d writes", e, err, len(st.writes))
		}
	}
}

// Every writer other than the TUI is an agent, whatever it is called: only the exact "tui"
// decides as a person.
func TestManualLinkActors(t *testing.T) {
	for by, want := range map[string]struct {
		actor string
		agent bool
	}{
		"tui": {"tui", false}, "": {"cli:agent", true}, "cli": {"cli:agent", true}, "human": {"human", true},
		"cli:agent": {"cli:agent", true}, "mcp": {"mcp", true}, "mcp:tui": {"mcp:tui", true},
		"TUI": {"TUI", true}, "tui ": {"tui ", true}, "tui\n": {"tui\n", true}, "agent": {"agent", true},
	} {
		m, st := newLinks(by, nil)
		if _, err := m.Link(context.Background(), linkTask, readmodel.PullSpec{Repo: "amasok/asagao", Number: 1}); err != nil {
			t.Fatal(err)
		}
		if w := st.writes[0]; w.Agent != want.agent || w.Actor != want.actor {
			t.Errorf("By %q wrote %+v, want %+v", by, w, want)
		}
	}
}

// An agent cannot use a pull request's id to get GitHub's answer for one it may not link:
// the id is fetched like the others, filtered, nothing of a refused one is kept, and "not
// shown" and "not allowed" are one sentence.
func TestManualLinkAgentByIDFiltered(t *testing.T) {
	for _, by := range []string{"mcp:x", "cli"} {
		m, st := newLinks(by, fetched(false, false))
		_, err := m.Link(context.Background(), linkTask, readmodel.PullSpec{ID: "gh:PR_private"})
		if !errors.Is(err, ErrPullNotLinkable) || len(st.writes) != 0 {
			t.Errorf("%s: %v, %d writes", by, err, len(st.writes))
		}
		m2, _ := newLinks(by, &fakeFetcher{err: ghmodel.ErrPullNotFound})
		_, err2 := m2.Link(context.Background(), linkTask, readmodel.PullSpec{ID: "gh:PR_private"})
		if err2 == nil || err == nil || err2.Error() != err.Error() {
			t.Errorf("%s: told apart: %v / %v", by, err, err2)
		}
	}
}

// The limit of a task is passed to the store for every writer, the TUI too.
func TestManualLinkMaxIsPassed(t *testing.T) {
	for _, by := range []string{"tui", "mcp:x", "cli"} {
		m, st := newLinks(by, nil)
		if _, err := m.Link(context.Background(), linkTask, readmodel.PullSpec{Repo: "amasok/asagao", Number: 1}); err != nil {
			t.Fatal(err)
		}
		if st.writes[0].Max != 20 {
			t.Errorf("%s: Max = %d", by, st.writes[0].Max)
		}
	}
}

// pullCounter is a provider that counts the asks, and answers once release is closed (nil:
// at once).
type pullCounter struct {
	fakeProvider
	asks    atomic.Int32
	release chan struct{}
}

func (p *pullCounter) Pull(context.Context, readmodel.PullSpec) (readmodel.FetchedPull, error) {
	p.asks.Add(1)
	if p.release != nil {
		<-p.release
	}
	return readmodel.FetchedPull{}, ghmodel.ErrPullNotFound
}

// A caller whose clock reading is a little older than the one that asked (FetchPull reads
// the time before it waits for the connection) is still told to wait: it does not make a
// second ask. Reproduces the flaky TestFetchPullConcurrentOneAsk.
func TestFetchPullEarlierReadingStillWaits(t *testing.T) {
	p := &pullCounter{}
	r := NewRemote(RemoteConfig{GitHub: func(context.Context) (Provider, error) { return p, nil }})
	now := time.Date(2026, 12, 2, 9, 0, 0, 0, time.UTC)
	s := readmodel.PullSpec{Repo: "o/r", Number: 1}
	if _, err := r.gh.pull(context.Background(), 0, s, now); !errors.Is(err, ghmodel.ErrPullNotFound) {
		t.Fatal(err)
	}
	if _, err := r.gh.pull(context.Background(), 0, s, now.Add(-time.Millisecond)); !errors.Is(err, ErrPullFetchedLately) {
		t.Errorf("an earlier reading: %v (asks %d)", err, p.asks.Load())
	}
}

// Many callers at the same time ask GitHub once for a pull request: while it has not
// answered, the others are told to wait.
func TestFetchPullConcurrentOneAsk(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		p := &pullCounter{release: make(chan struct{})}
		r := NewRemote(RemoteConfig{GitHub: func(context.Context) (Provider, error) { return p, nil }})
		var wg stdsync.WaitGroup
		var lately atomic.Int32
		for range 40 {
			wg.Add(1)
			go func() {
				defer wg.Done()
				_, err := r.FetchPull(context.Background(), readmodel.PullSpec{Repo: "o/r", Number: 1})
				if errors.Is(err, ErrPullFetchedLately) {
					lately.Add(1)
				}
			}()
		}
		synctest.Wait() // every caller was told, or waits for GitHub
		if p.asks.Load() != 1 || lately.Load() != 39 {
			t.Errorf("asks = %d, told to wait = %d", p.asks.Load(), lately.Load())
		}
		close(p.release)
		wg.Wait()
	})
}

// The repository's case does not make a second ask; a failed fetch counts as an ask (a
// failing GitHub is not hammered), but not making the connection does not.
func TestFetchPullIntervalSpellingsAndFailures(t *testing.T) {
	ctx := context.Background()
	p := &pullCounter{}
	var up atomic.Bool
	r := NewRemote(RemoteConfig{GitHub: func(context.Context) (Provider, error) {
		if !up.Load() {
			return nil, errors.New("offline")
		}
		return p, nil
	}})
	now := time.Date(2026, 12, 2, 9, 0, 0, 0, time.UTC)
	s := readmodel.PullSpec{Repo: "o/r", Number: 1}
	if _, err := r.gh.pull(ctx, 0, s, now); err == nil || errors.Is(err, ErrPullFetchedLately) {
		t.Fatalf("offline: %v", err)
	}
	up.Store(true)
	if _, err := r.gh.pull(ctx, 0, s, now.Add(time.Second)); !errors.Is(err, ghmodel.ErrPullNotFound) {
		t.Fatalf("after coming online: %v", err)
	}
	for _, repo := range []string{"o/r", "O/R", "o/R"} {
		if _, err := r.gh.pull(ctx, 0, readmodel.PullSpec{Repo: repo, Number: 1}, now.Add(2*time.Second)); !errors.Is(err, ErrPullFetchedLately) {
			t.Errorf("%s: %v", repo, err)
		}
	}
	if p.asks.Load() != 1 {
		t.Errorf("asks = %d", p.asks.Load())
	}
}
