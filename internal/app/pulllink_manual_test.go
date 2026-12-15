package app

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	ghmodel "github.com/amasok/asagao/internal/github/model"
	"github.com/amasok/asagao/internal/readmodel"
)

func TestParsePullSpec(t *testing.T) {
	ok := map[string]readmodel.PullSpec{
		"https://github.com/amasok/asagao/pull/42":                 {Repo: "amasok/asagao", Number: 42},
		"https://github.com/amasok/asagao/pull/42/files?w=1#diff":  {Repo: "amasok/asagao", Number: 42},
		"  amasok/asagao#7 ":                                       {Repo: "amasok/asagao", Number: 7},
		"o/r#9999999999":                                           {Repo: "o/r", Number: 9999999999},
		"https://github.com/amasok/asagao.go/pull/1?x=https://e.x": {Repo: "amasok/asagao.go", Number: 1},
	}
	for s, want := range ok {
		if got, err := ParsePullSpec(s, false); err != nil || got != want {
			t.Errorf("ParsePullSpec(%q) = %+v, %v", s, got, err)
		}
	}
	bad := []string{"", "#1", "amasok/asagao", "amasok/asagao#", "amasok/asagao#0", "amasok/asagao#-1", "amasok/asagao#+1",
		"amasok/asagao#12345678901", "amasok/asagao#1 2", "a/b/c#1", "amasok/..#1", "amasok/asagao#1\x00", "amaso\nk/asagao#1",
		"http://github.com/amasok/asagao/pull/1", "https://github.com.evil/amasok/asagao/pull/1",
		"https://user@github.com/amasok/asagao/pull/1", "https://github.com/amasok/asagao/issues/1",
		"https://github.com/amasok/asagao/pull/x", "https://github.com/amasok/asagao/pull", "https://github.com/amasok%2Fx/asagao/pull/1",
		"gh:PR_1", "amasok/asagao#1\x1b[2J"}
	for _, s := range bad {
		if got, err := ParsePullSpec(s, false); !errors.Is(err, ErrPullSpec) {
			t.Errorf("ParsePullSpec(%q) = %+v, %v", s, got, err)
		}
	}
	if got, err := ParsePullSpec("gh:PR_kwDOabc-_=", true); err != nil || got.ID != "gh:PR_kwDOabc-_=" {
		t.Errorf("an id: %+v, %v", got, err)
	}
	for _, s := range []string{"gh:", "gh:PR 1", "gh:" + strings.Repeat("a", 101), "gh:PR/1"} {
		if _, err := ParsePullSpec(s, true); !errors.Is(err, ErrPullSpec) {
			t.Errorf("ParsePullSpec(%q, true) = %v", s, err)
		}
	}
}

// fakeLinkWriter is the store as linking by hand uses it.
type fakeLinkWriter struct {
	tasks  map[string]bool
	pulls  map[string]string // "repo#n" or the id → the id
	linked map[string]bool   // pull + " " + task
	writes []readmodel.ManualLink
	err    error
	// desk: the desk tasks, each with DeskLinkTarget's answer (nil: it can be linked).
	desk map[string]error
}

func (f *fakeLinkWriter) DeskLinkTarget(_ context.Context, g string) error {
	err, ok := f.desk[g]
	if !ok {
		return readmodel.ErrNotFound
	}
	return err
}

func (f *fakeLinkWriter) CachedTasks(_ context.Context, gids []string) (map[string]bool, error) {
	out := map[string]bool{}
	for _, g := range gids {
		out[g] = f.tasks[g]
	}
	return out, nil
}

func (f *fakeLinkWriter) GitHubPullOf(_ context.Context, s readmodel.PullSpec) (string, error) {
	k := s.ID
	if k == "" {
		k = pullKey(s)
	}
	if id, ok := f.pulls[k]; ok {
		return id, nil
	}
	return "", readmodel.ErrNotFound
}

func (f *fakeLinkWriter) PullLinked(_ context.Context, pull, task string) (bool, error) {
	return f.linked[pull+" "+task], nil
}

func (f *fakeLinkWriter) SetPullLink(_ context.Context, w readmodel.ManualLink, _ time.Time) error {
	if f.err != nil {
		return f.err
	}
	f.writes = append(f.writes, w)
	return nil
}

func (f *fakeLinkWriter) GitHubPullBrief(_ context.Context, id string) (readmodel.PullBrief, error) {
	if id == "gh:PR_f" {
		return readmodel.PullBrief{ID: id, Repo: "other/repo", Number: 2, Title: "t", Author: "eve", AuthorAssociation: "NONE", Viewer: "me"}, nil
	}
	return readmodel.PullBrief{ID: id}, nil
}

type fakeFetcher struct {
	got   readmodel.FetchedPull
	err   error
	calls int
}

func (f *fakeFetcher) FetchPull(context.Context, readmodel.PullSpec) (readmodel.FetchedPull, error) {
	f.calls++
	return f.got, f.err
}

const linkTask = "1204567890123456"

func newLinks(by string, fetch PullFetcher) (*ManualLinks, *fakeLinkWriter) {
	st := &fakeLinkWriter{tasks: map[string]bool{linkTask: true}, pulls: map[string]string{"amasok/asagao#1": "gh:PR_c"}, linked: map[string]bool{}}
	return &ManualLinks{Store: st, Fetch: fetch, By: by, Clock: func() time.Time { return time.Unix(0, 0) }}, st
}

var spec2 = readmodel.PullSpec{Repo: "other/repo", Number: 2}

func fetched(watched, mine bool) *fakeFetcher {
	return &fakeFetcher{got: readmodel.FetchedPull{Pull: readmodel.PulledPR{Pull: ghmodel.Pull{ID: "PR_f", Repo: "other/repo", Number: 2}},
		Watched: watched, Mine: mine, Generation: 3}}
}

// An agent (MCP, the CLI) links a pull request not in the cache only when it is of a
// watched repository or the user's; another is fetched but nothing of it is written.
func TestManualLinkAgentFilter(t *testing.T) {
	ctx := context.Background()
	for _, tc := range []struct {
		watched, mine, ok bool
	}{{true, false, true}, {false, true, true}, {false, false, false}} {
		for _, by := range []string{"mcp:x", "cli", "cli:agent", ""} {
			f := fetched(tc.watched, tc.mine)
			m, st := newLinks(by, f)
			res, err := m.Link(ctx, linkTask, spec2)
			if !tc.ok {
				if !errors.Is(err, ErrPullNotLinkable) || len(st.writes) != 0 {
					t.Errorf("%s %+v: %v, %d writes", by, tc, err, len(st.writes))
				}
				continue
			}
			if err != nil || len(st.writes) != 1 {
				t.Fatalf("%s %+v: %v", by, tc, err)
			}
			w := st.writes[0]
			if w.Pull != "gh:PR_f" || w.Fetched == nil || w.Fetched.Generation != 3 || !w.Agent || w.Max != MaxManualPulls || w.Actor == "tui" || w.Actor == "cli" || w.Actor == "" {
				t.Errorf("%s: wrote %+v", by, w)
			}
			want := readmodel.PullBrief{ID: "gh:PR_f", Repo: "other/repo", Number: 2, Title: "t", URL: "https://github.com/other/repo/pull/2",
				External: true, Author: "eve", AuthorAssociation: "NONE", Viewer: "me"}
			if res.Actor != w.Actor || res.Pull != want || res.State != "active" || res.Link != "manual" {
				t.Errorf("result %+v", res)
			}
		}
	}
	// The TUI links any pull request it can see.
	m, st := newLinks("tui", fetched(false, false))
	if _, err := m.Link(ctx, linkTask, spec2); err != nil || len(st.writes) != 1 || st.writes[0].Agent || st.writes[0].Actor != "tui" {
		t.Errorf("the TUI: %v, %+v", err, st.writes)
	}
}

// One in the cache is linked without GitHub (offline too).
func TestManualLinkCached(t *testing.T) {
	m, st := newLinks("mcp:x", nil)
	if _, err := m.Link(context.Background(), linkTask, readmodel.PullSpec{Repo: "Amasok/Asagao", Number: 1}); err != nil || len(st.writes) != 1 || st.writes[0].Pull != "gh:PR_c" || st.writes[0].Fetched != nil {
		t.Fatalf("%v, %+v", err, st.writes)
	}
}

// What cannot be fetched writes nothing; an agent is not told whether a pull request it may
// not see exists.
func TestManualLinkFetchFails(t *testing.T) {
	ctx := context.Background()
	for _, tc := range []struct {
		by    string
		fetch PullFetcher
		want  error
	}{
		{"mcp:x", nil, ErrGitHubUnreachable},
		{"mcp:x", &fakeFetcher{err: ghmodel.ErrPullNotFound}, ErrPullNotLinkable},
		{"tui", &fakeFetcher{err: ghmodel.ErrPullNotFound}, ErrPullNotOnGitHub},
		{"mcp:x", &fakeFetcher{err: ErrProviderNotSetUp}, ErrGitHubNotInUse},
		{"mcp:x", &fakeFetcher{err: ErrPullFetchedLately}, ErrPullFetchedLately},
		{"mcp:x", &fakeFetcher{err: readmodel.ErrGitHubGeneration}, ErrGitHubLoginMoved},
		{"mcp:x", &fakeFetcher{err: errors.New("dial tcp: refused")}, ErrGitHubUnreachable},
	} {
		m, st := newLinks(tc.by, tc.fetch)
		_, err := m.Link(ctx, linkTask, spec2)
		if !errors.Is(err, tc.want) || len(st.writes) != 0 {
			t.Errorf("%s %v: %v, %d writes", tc.by, tc.want, err, len(st.writes))
		}
	}
	for _, err := range []error{&ghmodel.RateLimitedError{Until: time.Now()}, readmodel.ErrTokenRefused} {
		m, st := newLinks("mcp:x", &fakeFetcher{err: err})
		if _, got := m.Link(ctx, linkTask, spec2); got == nil || !strings.HasPrefix(got.Error(), ErrGitHubUnreachable.Error()) || len(st.writes) != 0 {
			t.Errorf("%v: %v", err, got)
		}
	}
	// A login since the fetch: the store writes nothing.
	m, st := newLinks("mcp:x", fetched(true, true))
	st.err = readmodel.ErrGitHubGeneration
	if _, err := m.Link(ctx, linkTask, spec2); !errors.Is(err, ErrGitHubLoginMoved) {
		t.Errorf("generation: %v", err)
	}
}

// Only an Asana task in the cache takes a link.
func TestManualLinkTask(t *testing.T) {
	ctx := context.Background()
	for _, task := range []string{"desk:abc", "local:1", "gh:PR_1", "1999999999999999", "", "12x"} {
		f := fetched(true, true)
		m, st := newLinks("tui", f)
		if _, err := m.Link(ctx, task, spec2); !errors.Is(err, ErrLinkTask) || len(st.writes) != 0 || f.calls != 0 {
			t.Errorf("link %q: %v", task, err)
		}
		if _, err := m.Unlink(ctx, task, spec2); !errors.Is(err, ErrLinkTask) || len(st.writes) != 0 {
			t.Errorf("unlink %q: %v", task, err)
		}
	}
}

// Unlinking asks nothing of GitHub: a pull request in the cache, or by its id one the task
// has a link with.
func TestManualUnlink(t *testing.T) {
	ctx := context.Background()
	f := fetched(true, true)
	m, st := newLinks("mcp:x", f)
	res, err := m.Unlink(ctx, linkTask, readmodel.PullSpec{Repo: "amasok/asagao", Number: 1})
	if err != nil || len(st.writes) != 1 || !st.writes[0].Remove || !st.writes[0].Agent || res.State != "removed" {
		t.Fatalf("%v, %+v", err, st.writes)
	}
	if _, err := m.Unlink(ctx, linkTask, spec2); !errors.Is(err, ErrPullNoLink) {
		t.Errorf("not cached: %v", err)
	}
	if _, err := m.Unlink(ctx, linkTask, readmodel.PullSpec{ID: "gh:PR_gone"}); !errors.Is(err, ErrPullNoLink) {
		t.Errorf("an id without a link: %v", err)
	}
	st.linked["gh:PR_gone "+linkTask] = true
	if _, err := m.Unlink(ctx, linkTask, readmodel.PullSpec{ID: "gh:PR_gone"}); err != nil || st.writes[len(st.writes)-1].Pull != "gh:PR_gone" {
		t.Errorf("an id with a link: %v", err)
	}
	if f.calls != 0 {
		t.Errorf("unlinking asked GitHub %d times", f.calls)
	}
}

// pullProvider is a provider whose Pull counts the asks.
type pullProvider struct {
	fakeProvider
	asks int
}

func (p *pullProvider) Pull(context.Context, readmodel.PullSpec) (readmodel.FetchedPull, error) {
	p.asks++
	return readmodel.FetchedPull{}, ghmodel.ErrPullNotFound
}

// foundProvider is a provider whose Pull finds pull request PR_1 of amasok/asagao, #1.
type foundProvider struct {
	fakeProvider
	asks int
}

func (p *foundProvider) Pull(context.Context, readmodel.PullSpec) (readmodel.FetchedPull, error) {
	p.asks++
	return readmodel.FetchedPull{Pull: readmodel.PulledPR{Pull: ghmodel.Pull{ID: "PR_1", Repo: "amasok/asagao", Number: 1}}}, nil
}

// The Remote fetches one pull request once in PullFetchInterval, others meanwhile.
func TestFetchPullInterval(t *testing.T) {
	ctx := context.Background()
	p := &pullProvider{}
	r := NewRemote(RemoteConfig{GitHub: func(context.Context) (Provider, error) { return p, nil }})
	now := time.Date(2026, 12, 2, 9, 0, 0, 0, time.UTC)
	a := readmodel.PullSpec{Repo: "amasok/asagao", Number: 1}
	if _, err := r.gh.pull(ctx, 0, a, now); !errors.Is(err, ghmodel.ErrPullNotFound) {
		t.Fatal(err)
	}
	if _, err := r.gh.pull(ctx, 0, readmodel.PullSpec{Repo: "AMASOK/asagao", Number: 1}, now.Add(59*time.Second)); !errors.Is(err, ErrPullFetchedLately) {
		t.Errorf("again within the interval: %v", err)
	}
	if _, err := r.gh.pull(ctx, 0, readmodel.PullSpec{Repo: "amasok/asagao", Number: 2}, now.Add(time.Second)); !errors.Is(err, ghmodel.ErrPullNotFound) {
		t.Errorf("another: %v", err)
	}
	if _, err := r.gh.pull(ctx, 0, a, now.Add(PullFetchInterval)); !errors.Is(err, ghmodel.ErrPullNotFound) {
		t.Errorf("after the interval: %v", err)
	}
	if p.asks != 3 {
		t.Errorf("asks = %d", p.asks)
	}
	foundOnce := &foundProvider{}
	for _, c := range [][2]readmodel.PullSpec{
		{{Repo: "amasok/asagao", Number: 1}, {ID: "gh:PR_1"}},
		{{ID: "PR_1"}, {Repo: "Amasok/Asagao", Number: 1}},
	} {
		// A pull request fetched by its number is not fetched again by its id within the
		// interval, nor the other way.
		*foundOnce = foundProvider{}
		r := NewRemote(RemoteConfig{GitHub: func(context.Context) (Provider, error) { return foundOnce, nil }})
		if _, err := r.gh.pull(ctx, 0, c[0], now); err != nil {
			t.Fatal(err)
		}
		if _, err := r.gh.pull(ctx, 0, c[1], now.Add(time.Second)); !errors.Is(err, ErrPullFetchedLately) || foundOnce.asks != 1 {
			t.Errorf("%+v then %+v: %v, %d asks", c[0], c[1], err, foundOnce.asks)
		}
	}
	// GitHub not in use.
	if _, err := NewRemote(RemoteConfig{}).FetchPull(ctx, a); !errors.Is(err, ErrProviderNotSetUp) {
		t.Errorf("not in use: %v", err)
	}
}
