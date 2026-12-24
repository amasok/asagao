package mcpserver

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/amasok/asagao/internal/app"
	"github.com/amasok/asagao/internal/domain/gid"
	ghmodel "github.com/amasok/asagao/internal/github/model"
	"github.com/amasok/asagao/internal/readmodel"
	"github.com/amasok/asagao/internal/store"
	"github.com/amasok/asagao/internal/wire"
)

// ghProvider is GitHub's provider of a test: its details fail with err; Pull gives fetched.
type ghProvider struct {
	err     error
	fetched readmodel.FetchedPull
	details int
	pulls   int
	pushes  int
	pushRes readmodel.PushResult

	mu sync.Mutex // of the counts: the tools may call it at the same time
}

func (p *ghProvider) count(n *int) {
	p.mu.Lock()
	defer p.mu.Unlock()
	*n++
}

func (p *ghProvider) Place() gid.Place { return gid.PlaceGitHub }
func (p *ghProvider) Sync(context.Context, readmodel.SyncOptions) (readmodel.SyncResult, error) {
	return readmodel.SyncResult{}, nil
}
func (p *ghProvider) Details(context.Context, string) error {
	p.count(&p.details)
	return p.err
}
func (p *ghProvider) Push(context.Context) (readmodel.PushResult, error) {
	p.count(&p.pushes)
	return p.pushRes, p.err
}
func (p *ghProvider) PushOnly(context.Context, []int64) (readmodel.SendOnly, error) {
	return readmodel.SendOnly{}, p.err
}
func (p *ghProvider) Pull(context.Context, readmodel.PullSpec) (readmodel.FetchedPull, error) {
	p.count(&p.pulls)
	return p.fetched, nil
}

// reviewsSeed is seedPull with GitHub in use, PR_1 linked to prTask, with control
// characters in what GitHub sent, its details fetched two hours ago.
func reviewsSeed(t *testing.T) *store.Store {
	t.Helper()
	ctx := context.Background()
	st := seedPull(t)
	gen, err := st.LoginGitHub(ctx)
	if err != nil {
		t.Fatal(err)
	}
	pr := readmodel.PulledPR{Pull: ghmodel.Pull{ID: "PR_1", Repo: "amasok/asagao", Number: 1, Title: "直す\x1b[31m", State: "open",
		Author: "stranger\x07", AuthorAssociation: "NONE", Requests: []ghmodel.Request{{Login: "carol"}}, UpdatedAt: testNow}}
	det := ghmodel.Details{
		Threads: []ghmodel.Thread{
			{Path: "a.go", Line: 1, Comments: []ghmodel.Comment{{Author: "bob", Body: "古い\x1b]0;x\x07指摘", CreatedAt: testNow.Add(-2 * time.Hour)}}},
			{Path: "b.go", Line: 2, Resolved: true, Comments: []ghmodel.Comment{{Author: "bob", Body: "済み", CreatedAt: testNow.Add(-time.Hour)}}},
		},
		Reviews: []ghmodel.ReviewBody{{Author: "bob", State: "changes_requested", Body: "全体に\x1b[2J"}},
	}
	if err := st.LinkManual(ctx, "gh:PR_1", prTask, "tui", testNow); err != nil {
		t.Fatal(err)
	}
	if err := st.SaveGitHubDetails(ctx, gen, pr, det, testNow.Add(-2*time.Hour)); err != nil {
		t.Fatal(err)
	}
	return st
}

func withGitHub(p app.Provider) *app.Remote {
	return app.NewRemote(app.RemoteConfig{GitHub: func(context.Context) (app.Provider, error) { return p, nil }})
}

// get_task gives the linked pull requests only while GitHub is in use; their strings come
// without control characters, the URL is asagao's.
func TestGetTaskPullRequests(t *testing.T) {
	ctx := context.Background()
	st := seedPull(t)
	if err := st.LinkManual(ctx, "gh:PR_1", prTask, "tui", testNow); err != nil {
		t.Fatal(err)
	}
	cs := connect(t, &Server{app: wire.AgentUseCases(st)})
	var raw map[string]any
	call(t, cs, "get_task", map[string]any{"gid": prTask, "offline": true}, &raw)
	if _, ok := raw["pull_requests"]; ok {
		t.Errorf("pull_requests while GitHub is not in use: %v", raw["pull_requests"])
	}

	st = reviewsSeed(t)
	cs = connect(t, &Server{app: wire.AgentUseCases(st)})
	var out GetTaskOutput
	call(t, cs, "get_task", map[string]any{"gid": prTask, "offline": true}, &out)
	if len(out.PullRequests) != 1 {
		t.Fatalf("pull_requests = %+v", out.PullRequests)
	}
	p := out.PullRequests[0]
	if p.ID != "gh:PR_1" || p.URL != "https://github.com/amasok/asagao/pull/1" || !p.External || p.Link != "manual" || p.Actor != "tui" ||
		strings.ContainsAny(p.Title+p.Author, "\x1b\x07") || p.Requested[0].Login != "carol" {
		t.Errorf("pull request %+v", p)
	}
}

// get_pull_request_reviews takes one of task and pull_request; reads only the cache's pull
// requests (never asking GitHub for another); refreshes through GitHub's provider; returns
// the cache with a note when GitHub cannot be reached; leaves out the resolved threads
// unless asked; and lets no control character through.
func TestGetPullRequestReviews(t *testing.T) {
	st := reviewsSeed(t)
	gh := &ghProvider{err: errors.New("dial tcp: no route")}
	cs := connect(t, &Server{app: wire.AgentUseCases(st), Remote: withGitHub(gh), Now: func() time.Time { return testNow }})

	for _, args := range []map[string]any{{}, {"task": prTask, "pull_request": "amasok/asagao#1"}} {
		if msg := toolError(call(t, cs, "get_pull_request_reviews", args, nil)); msg == "" {
			t.Errorf("%v: no error", args)
		}
	}
	res := call(t, cs, "get_pull_request_reviews", map[string]any{"pull_request": "someone/private#5"}, nil)
	if msg := toolError(res); !strings.Contains(msg, "asagao が取っていません") || gh.details != 0 || gh.pulls != 0 {
		t.Errorf("not kept: %q, GitHub asked %d/%d", msg, gh.details, gh.pulls)
	}

	var out PullReviewsOutput
	res = call(t, cs, "get_pull_request_reviews", map[string]any{"task": prTask}, &out)
	if msg := toolError(res); msg != "" {
		t.Fatal(msg)
	}
	if gh.details != 1 || len(out.PullRequests) != 1 || !strings.Contains(out.Note, "GitHub につながらないので") || !strings.Contains(out.Note, "2 時間前") {
		t.Fatalf("out %+v, %d details", out, gh.details)
	}
	r := out.PullRequests[0]
	if len(r.Threads) != 1 || r.Threads[0].Path != "a.go" || len(r.Reviews) != 1 || r.Reviews[0].Body != "全体に[2J" ||
		r.Threads[0].Comments[0].Body != "古い]0;x指摘" || r.URL != "https://github.com/amasok/asagao/pull/1" || len(r.Tasks) != 1 {
		t.Errorf("reviews %+v", r)
	}
	gh.err = nil
	res = call(t, cs, "get_pull_request_reviews", map[string]any{"pull_request": "gh:PR_1", "include_resolved": true}, &out)
	if msg := toolError(res); msg != "" || len(out.PullRequests[0].Threads) != 2 || out.Note != "" {
		t.Errorf("all: %s %+v", msg, out)
	}
}

// The output stays within 512 KiB: the oldest threads go first, and the note says so.
func TestCapReviews(t *testing.T) {
	big := strings.Repeat("あ", 5000)
	var th []ghmodel.Thread
	for i := range 100 {
		th = append(th, ghmodel.Thread{Path: "f.go", Line: i + 1, Comments: []ghmodel.Comment{{Body: big, CreatedAt: testNow.Add(time.Duration(i) * time.Minute)}}})
	}
	out := PullReviewsOutput{PullRequests: []app.PullReviews{{Threads: th}, {Threads: th[:50]}}}
	n := capReviews(&out, 64<<10)
	kept := len(out.PullRequests[0].Threads) + len(out.PullRequests[1].Threads)
	if n == 0 || n+kept != 150 {
		t.Fatalf("%d left out, %d kept", n, kept)
	}
	for _, p := range out.PullRequests {
		for _, t0 := range p.Threads {
			if t0.Line <= 50 && len(out.PullRequests[0].Threads) > 50 {
				t.Errorf("an old thread kept before the newer: line %d", t0.Line)
			}
		}
	}
	if last := out.PullRequests[0].Threads; len(last) == 0 || last[len(last)-1].Line != 100 {
		t.Error("the newest thread was not kept")
	}
}

// link_pull_request refuses a pull request not in the cache, of no watched repository and
// not the user's, and keeps nothing of it (design 3 章「取ってこられる PR を絞る」).
func TestLinkPullRequestRefusesAnyPullRequest(t *testing.T) {
	ctx := context.Background()
	st := seedPull(t)
	gen, err := st.LoginGitHub(ctx)
	if err != nil {
		t.Fatal(err)
	}
	gh := &ghProvider{fetched: readmodel.FetchedPull{Generation: gen, Pull: readmodel.PulledPR{Pull: ghmodel.Pull{ID: "PR_x", Repo: "someone/private", Number: 5, State: "open"},
		Refs: []readmodel.PullRef{{TaskGID: prTask}}}}}
	cs := connect(t, &Server{app: wire.AgentUseCases(st), Remote: withGitHub(gh)})
	res := call(t, cs, "link_pull_request", map[string]any{"task": prTask, "pull_request": "someone/private#5"}, nil)
	if msg := toolError(res); !strings.Contains(msg, "結べません") || gh.pulls != 1 {
		t.Errorf("linked: %q (%d fetched)", msg, gh.pulls)
	}
	if _, err := st.GitHubPullOf(ctx, readmodel.PullSpec{Repo: "someone/private", Number: 5}); err == nil {
		t.Error("kept the pull request")
	}
}
