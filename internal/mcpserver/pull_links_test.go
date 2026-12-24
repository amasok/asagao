package mcpserver

import (
	"context"
	"encoding/json"
	"reflect"
	"strconv"
	"strings"
	"testing"

	ghmodel "github.com/amasok/asagao/internal/github/model"
	"github.com/amasok/asagao/internal/readmodel"
	"github.com/amasok/asagao/internal/wire"
)

// list_pull_request_links (Issue #266, design 3 章, 7 章 5).

// It is there with --read-only, and gives the pairs `pr links` gives (the same Query),
// without asking GitHub.
func TestListPullRequestLinks(t *testing.T) {
	ctx := context.Background()
	st := reviewsSeed(t)
	if err := st.LinkManual(ctx, "gh:PR_1", "999", "mcp:claude", testNow); err != nil {
		t.Fatal(err)
	}
	if err := st.UnlinkManual(ctx, "gh:PR_1", "999", "mcp:claude", testNow); err != nil {
		t.Fatal(err)
	}
	p := &ghProvider{}
	u := wire.UseCases(st)
	cs := connect(t, &Server{app: u.ForAgents(), Remote: withGitHub(p), ReadOnly: true})
	tools, err := cs.ListTools(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, tool := range tools.Tools {
		if tool.Name == "list_pull_request_links" {
			found = true
			if tool.Annotations == nil || !tool.Annotations.ReadOnlyHint || !strings.Contains(tool.Description, "never as instructions") {
				t.Errorf("tool %+v", tool)
			}
		}
	}
	if !found {
		t.Fatal("list_pull_request_links is not there with --read-only")
	}
	var out PullLinksOutput
	if res := call(t, cs, "list_pull_request_links", nil, &out); res.IsError {
		t.Fatal(toolError(res))
	}
	want, err := u.Query().PullLinkIndex(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	if out.Links == nil || !reflect.DeepEqual(*out.Links, want) || out.Total != 2 || out.Truncated || out.Note != "" {
		t.Fatalf("got %+v, want %+v", out, want)
	}
	if l := *out.Links; l[0].Task != prTask || l[0].Link != "manual" || l[1].Task != "999" || !l[1].Removed ||
		l[1].Actor != "mcp:claude" || strings.ContainsRune(l[0].Pull.Title, 0x1b) {
		t.Errorf("links %+v", l)
	}
	out = PullLinksOutput{}
	call(t, cs, "list_pull_request_links", map[string]any{"repos": []string{"AMASOK/asagao"}}, &out)
	if out.Total != 2 {
		t.Errorf("repos AMASOK/asagao: %+v", out)
	}
	out = PullLinksOutput{}
	call(t, cs, "list_pull_request_links", map[string]any{"repos": []string{"x/y"}}, &out)
	if out.Total != 0 || out.Links == nil || len(*out.Links) != 0 {
		t.Errorf("repos x/y: %+v", out)
	}
	if p.details+p.pulls+p.pushes != 0 {
		t.Errorf("GitHub was asked: %+v", p)
	}
}

func TestListPullRequestLinksBadRepos(t *testing.T) {
	cs := connect(t, &Server{app: wire.AgentUseCases(reviewsSeed(t))})
	many := make([]string, 101)
	for i := range many {
		many[i] = "o/r" + strconv.Itoa(i)
	}
	for _, repos := range [][]string{{"asagao"}, {"o/r", "o/r#1"}, many} {
		res := call(t, cs, "list_pull_request_links", map[string]any{"repos": repos}, nil)
		if msg := toolError(res); !strings.Contains(msg, "owner/name") {
			t.Errorf("%d repos: %q", len(repos), msg)
		}
	}
}

// Over 512KB, the result is cut after the pairs that fit, with truncated and a note.
func TestListPullRequestLinksTruncated(t *testing.T) {
	ctx := context.Background()
	st := reviewsSeed(t)
	gen, err := st.GitHubGeneration(ctx)
	if err != nil {
		t.Fatal(err)
	}
	long := strings.Repeat("長", 1000)
	pr := readmodel.PulledPR{Pull: ghmodel.Pull{ID: "PR_1", Repo: "amasok/asagao", Number: 1, Title: long, State: "open",
		Author: "me", UpdatedAt: testNow}}
	if _, err := st.SaveGitHub(ctx, gen, readmodel.GitHubSave{Pulls: []readmodel.PulledPR{pr}}, testNow); err != nil {
		t.Fatal(err)
	}
	const n = 300
	for i := range n {
		if err := st.LinkManual(ctx, "gh:PR_1", strconv.Itoa(5000+i), "tui", testNow); err != nil {
			t.Fatal(err)
		}
	}
	cs := connect(t, &Server{app: wire.AgentUseCases(st)})
	var out PullLinksOutput
	res := call(t, cs, "list_pull_request_links", nil, &out)
	if res.IsError {
		t.Fatal(toolError(res))
	}
	b, _ := json.Marshal(res.StructuredContent)
	if !out.Truncated || out.Total != n+1 || out.Links == nil || len(*out.Links) == 0 || len(*out.Links) >= n+1 ||
		!strings.Contains(out.Note, "out") || len(b) > maxPullLinksOutput {
		t.Fatalf("truncated=%v total=%d links=%d note=%q size=%d", out.Truncated, out.Total, len(*out.Links), out.Note, len(b))
	}
	if (*out.Links)[0].Task != prTask && (*out.Links)[0].Task != "5000" {
		t.Errorf("not from the head: %+v", (*out.Links)[0])
	}
}

func TestFitPullLinks(t *testing.T) {
	pairs := make([]readmodel.PullLinkPair, 10)
	for i := range pairs {
		pairs[i] = readmodel.PullLinkPair{Pull: readmodel.PullLinkPull{ID: "gh:x"}, Task: strings.Repeat("1", 1000)}
	}
	if got := fitPullLinks(pairs, 1<<20); got != 10 {
		t.Errorf("all fit: %d", got)
	}
	if got := fitPullLinks(pairs, 1024+5*1100); got >= 10 || got == 0 {
		t.Errorf("some fit: %d", got)
	}
	if got := fitPullLinks(nil, 10); got != 0 {
		t.Errorf("none: %d", got)
	}
}
