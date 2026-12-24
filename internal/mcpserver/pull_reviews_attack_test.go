package mcpserver

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/amasok/asagao/internal/app"
	ghmodel "github.com/amasok/asagao/internal/github/model"
	"github.com/amasok/asagao/internal/readmodel"
	"github.com/amasok/asagao/internal/store"
	"github.com/amasok/asagao/internal/termsafe"
	"github.com/amasok/asagao/internal/wire"
)

const hostileText = "A\x1b[31mB\x1b]0;pwn\x07C\u009bD‮E⁦F\U000e0041G\r\nH\nI"

// keepPulls keeps n pull requests linked to prTask, each with the details d(i).
func keepPulls(t *testing.T, n int, mk func(i int) (ghmodel.Pull, ghmodel.Details)) *store.Store {
	t.Helper()
	ctx := context.Background()
	st := seedPull(t)
	gen, err := st.LoginGitHub(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for i := 1; i <= n; i++ {
		p, d := mk(i)
		pr := readmodel.PulledPR{Pull: p}
		// A pull request nothing links to is not kept: link it first.
		if err := st.LinkManual(ctx, "gh:"+p.ID, prTask, "tui", testNow); err != nil {
			t.Fatal(err)
		}
		if _, err := st.SaveGitHub(ctx, gen, readmodel.GitHubSave{Pulls: []readmodel.PulledPR{pr}, State: map[string]string{}}, testNow); err != nil {
			t.Fatal(err)
		}
		if err := st.SaveGitHubDetails(ctx, gen, pr, d, testNow.Add(-time.Hour)); err != nil {
			t.Fatal(err)
		}
	}
	return st
}

func unsafeIn(s string) bool {
	return !termsafe.Safe(strings.ReplaceAll(s, "\n", " ")) || strings.ContainsAny(s, "\r")
}

// Every string of get_task's pull_requests and of get_pull_request_reviews, offline (no
// GitHub to refresh from), is free of control characters, bidi marks and carriage returns.
func TestMCPPullTextsAreClean(t *testing.T) {
	st := keepPulls(t, 1, func(int) (ghmodel.Pull, ghmodel.Details) {
		return ghmodel.Pull{ID: "PR_9", Repo: "amasok/asagao", Number: 9, Title: hostileText, Author: hostileText, HeadRef: hostileText,
				State: "open", AuthorAssociation: "NONE", Requests: []ghmodel.Request{{Login: hostileText}},
				Reviews: []ghmodel.Review{{Author: hostileText, State: "approved"}}, UpdatedAt: testNow},
			ghmodel.Details{Threads: []ghmodel.Thread{{Path: hostileText, Line: 1, Comments: []ghmodel.Comment{{Author: hostileText, Body: hostileText, CreatedAt: testNow}}}},
				Reviews: []ghmodel.ReviewBody{{Author: hostileText, State: "approved", Body: hostileText}}}
	})
	cs := connect(t, &Server{app: wire.AgentUseCases(st)}) // no remote: offline
	for _, tc := range []struct {
		tool string
		args map[string]any
	}{
		{"get_task", map[string]any{"gid": prTask, "offline": true}},
		{"get_pull_request_reviews", map[string]any{"task": prTask, "include_resolved": true}},
		{"get_pull_request_reviews", map[string]any{"pull_request": "amasok/asagao#9"}},
	} {
		res := call(t, cs, tc.tool, tc.args, nil)
		if msg := toolError(res); msg != "" {
			t.Fatalf("%s: %s", tc.tool, msg)
		}
		b, _ := json.Marshal(res.StructuredContent)
		var strs []string
		var walk func(v any)
		walk = func(v any) {
			switch v := v.(type) {
			case string:
				strs = append(strs, v)
			case []any:
				for _, x := range v {
					walk(x)
				}
			case map[string]any:
				for _, x := range v {
					walk(x)
				}
			}
		}
		var v any
		_ = json.Unmarshal(b, &v)
		walk(v)
		hit := false
		for _, s := range strs {
			if unsafeIn(s) {
				t.Errorf("%s: unsafe string %q", tc.tool, s)
			}
			if strings.Contains(s, "pwn") {
				hit = true
			}
		}
		if !hit {
			t.Errorf("%s: the hostile pull request is not in the output (the test checks nothing): %s", tc.tool, b)
		}
		for _, c := range res.Content {
			if tx, ok := c.(interface{ GetText() string }); ok && unsafeIn(tx.GetText()) {
				t.Errorf("%s: unsafe text content", tc.tool)
			}
		}
	}
}

// Offline (nothing to refresh from) the reviews come from the cache, with a note.
func TestMCPReviewsOfflineGivesCacheAndNote(t *testing.T) {
	st := reviewsSeed(t)
	for name, srv := range map[string]*Server{
		"cannot connect": {app: wire.AgentUseCases(st), Remote: withGitHub(&ghProvider{err: errors.New("dial tcp: offline")})},
		"token refused":  {app: wire.AgentUseCases(st), Remote: app.NewRemote(app.RemoteConfig{GitHub: func(context.Context) (app.Provider, error) { return nil, errors.New("no token") }})},
	} {
		cs := connect(t, srv)
		var out PullReviewsOutput
		res := call(t, cs, "get_pull_request_reviews", map[string]any{"pull_request": "amasok/asagao#1"}, &out)
		if msg := toolError(res); msg != "" {
			t.Fatalf("%s: %s", name, msg)
		}
		if len(out.PullRequests) != 1 || len(out.PullRequests[0].Threads) != 1 || !strings.Contains(out.Note, "GitHub につながらない") {
			t.Errorf("%s: %+v", name, out)
		}
	}
}

// The output stays within 512 KiB for many big pull requests; the cap keeps the newest.
func TestMCPReviewsOutputWithinBound(t *testing.T) {
	body := strings.Repeat("あ", 5000) // 15 KB
	st := keepPulls(t, 6, func(i int) (ghmodel.Pull, ghmodel.Details) {
		var th []ghmodel.Thread
		for j := range 30 {
			th = append(th, ghmodel.Thread{Path: "f.go", Line: j + 1, Comments: []ghmodel.Comment{{Author: "bob", Body: body, CreatedAt: testNow.Add(time.Duration(j) * time.Minute)}}})
		}
		var rs []ghmodel.ReviewBody
		for j := range 20 {
			rs = append(rs, ghmodel.ReviewBody{Author: fmt.Sprintf("u%d", j), State: "commented", Body: strings.Repeat("い", 5000)})
		}
		return ghmodel.Pull{ID: fmt.Sprintf("PR_%d", 10+i), Repo: "amasok/asagao", Number: 10 + i, State: "open", UpdatedAt: testNow}, ghmodel.Details{Threads: th, Reviews: rs}
	})
	cs := connect(t, &Server{app: wire.AgentUseCases(st)})
	res := call(t, cs, "get_pull_request_reviews", map[string]any{"task": prTask, "include_resolved": true}, nil)
	if msg := toolError(res); msg != "" {
		t.Fatal(msg)
	}
	b, _ := json.Marshal(res.StructuredContent)
	if len(b) > maxReviewsOutput+4<<10 {
		t.Errorf("%d bytes of output, bound %d", len(b), maxReviewsOutput)
	}
	if !strings.Contains(string(b), "省きました") {
		t.Errorf("the note does not say threads were left out")
	}
}

// capReviews at its edges: exactly within the bound changes nothing; one byte over leaves out
// one thread; reviews alone over the bound lose their texts rather than the cap giving up.
func TestCapReviewsEdges(t *testing.T) {
	mk := func() PullReviewsOutput {
		return PullReviewsOutput{PullRequests: []app.PullReviews{{Threads: []ghmodel.Thread{
			{Path: "a", Comments: []ghmodel.Comment{{Body: "x", CreatedAt: testNow}}},
			{Path: "b", Comments: []ghmodel.Comment{{Body: "y", CreatedAt: testNow.Add(time.Hour)}}},
		}}}}
	}
	out := mk()
	b, _ := json.Marshal(out)
	if n := capReviews(&out, len(b)); n != 0 || len(out.PullRequests[0].Threads) != 2 {
		t.Errorf("at the bound: %d left out", n)
	}
	out = mk()
	if n := capReviews(&out, len(b)-1); n != 1 || len(out.PullRequests[0].Threads) != 1 || out.PullRequests[0].Threads[0].Path != "b" {
		t.Errorf("one over: %d left out, %+v", n, out.PullRequests[0].Threads)
	}
	var rs []ghmodel.ReviewBody
	for range 20 {
		rs = append(rs, ghmodel.ReviewBody{Author: "u", State: "commented", Body: strings.Repeat("z", 16<<10)})
	}
	big := PullReviewsOutput{PullRequests: []app.PullReviews{{Reviews: rs}}}
	capReviews(&big, 64<<10)
	if b, _ := json.Marshal(big); len(b) > 64<<10+2<<10 {
		t.Errorf("reviews alone: %d bytes after the cap", len(b))
	}
	empty := PullReviewsOutput{}
	if n := capReviews(&empty, 0); n != 0 {
		t.Errorf("empty output: %d", n)
	}
}

// The bound holds whatever takes the room (Issue #427): after the texts the oldest reviews
// go, then the last pull requests; a review is counted once, whether its text went before.
func TestCapReviewsWithoutTexts(t *testing.T) {
	mk := func(pulls, reviews int) PullReviewsOutput {
		out := PullReviewsOutput{PullRequests: []app.PullReviews{}}
		for i := range pulls {
			p := app.PullReviews{ID: fmt.Sprintf("PR_%d", i), Title: strings.Repeat("題", 80), Threads: []ghmodel.Thread{}, Reviews: []ghmodel.ReviewBody{}}
			for j := range reviews {
				p.Reviews = append(p.Reviews, ghmodel.ReviewBody{Author: fmt.Sprintf("u%d", j), State: "commented", Body: "b",
					SubmittedAt: testNow.Add(time.Duration(j) * time.Minute)})
			}
			out.PullRequests = append(out.PullRequests, p)
		}
		return out
	}
	size := func(out PullReviewsOutput) int {
		b, err := json.Marshal(out)
		if err != nil {
			t.Fatal(err)
		}
		return len(b)
	}

	out := mk(2, 100)
	bound := size(out) / 2
	n := capReviews(&out, bound)
	if got := size(out); got > bound {
		t.Errorf("reviews without texts: %d bytes, bound %d", got, bound)
	}
	kept := len(out.PullRequests[0].Reviews) + len(out.PullRequests[1].Reviews)
	if len(out.PullRequests) != 2 || kept == 0 || kept == 200 || n != 200 { // (every one lost its text, or went)
		t.Errorf("%d pull requests, %d reviews kept, %d counted", len(out.PullRequests), kept, n)
	}
	for _, p := range out.PullRequests {
		if l := len(p.Reviews); l == 0 || p.Reviews[l-1].Author != "u99" || p.Reviews[0].Author == "u0" {
			t.Errorf("not the oldest went: %+v", p.Reviews)
		}
	}

	out = mk(50, 3)
	bound = size(mk(10, 0))
	capReviews(&out, bound)
	if len(out.PullRequests) != 10 || out.PullRequests[0].ID != "PR_0" || size(out) > bound {
		t.Errorf("%d pull requests kept, %d bytes, bound %d", len(out.PullRequests), size(out), bound)
	}

	// every bound down to an empty answer
	whole := size(mk(3, 3))
	for bound := size(PullReviewsOutput{PullRequests: []app.PullReviews{}}); bound <= whole; bound++ {
		out := mk(3, 3)
		if capReviews(&out, bound); size(out) > bound {
			t.Fatalf("%d bytes, bound %d", size(out), bound)
		}
	}
}

// The whole answer, its note too, is within 512 KiB when the reviews alone are over it, and
// the note says how many pull requests went.
func TestMCPReviewsBoundWithManyReviews(t *testing.T) {
	st := keepPulls(t, 8, func(i int) (ghmodel.Pull, ghmodel.Details) {
		var rs []ghmodel.ReviewBody
		for j := range 40 {
			rs = append(rs, ghmodel.ReviewBody{Author: fmt.Sprintf("u%d-%s", j, strings.Repeat("a", 4000)), State: "commented"})
		}
		return ghmodel.Pull{ID: fmt.Sprintf("PR_%d", 10+i), Repo: "amasok/asagao", Number: 10 + i, State: "open", UpdatedAt: testNow,
			Title: strings.Repeat("t", 100<<10)}, ghmodel.Details{Reviews: rs}
	})
	cs := connect(t, &Server{app: wire.AgentUseCases(st)})
	var out PullReviewsOutput
	res := call(t, cs, "get_pull_request_reviews", map[string]any{"task": prTask}, &out)
	if msg := toolError(res); msg != "" {
		t.Fatal(msg)
	}
	b, _ := json.Marshal(res.StructuredContent)
	if len(b) > maxReviewsOutput {
		t.Errorf("%d bytes of output, bound %d", len(b), maxReviewsOutput)
	}
	if len(out.PullRequests) == 0 || len(out.PullRequests) >= 8 {
		t.Fatalf("%d pull requests", len(out.PullRequests))
	}
	if !strings.Contains(out.Note, "省きました") || !strings.Contains(out.Note, "PR は頭の") {
		t.Errorf("note %q", out.Note)
	}
}
