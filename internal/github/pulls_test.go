package github

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/amasok/asagao/internal/github/model"
	"github.com/amasok/asagao/internal/testsupport/fakegithub"
)

const prJSON = `{"id":"PR_1","number":131,"title":"決済にタイムアウト","body":"https://app.asana.com/0/1/1204567890123456",
 "headRefName":"eng-42","isDraft":false,"state":"OPEN","reviewDecision":"CHANGES_REQUESTED","updatedAt":"2026-12-02T09:00:00Z",
 "authorAssociation":"OWNER","author":{"login":"kosuke"},"repository":{"nameWithOwner":"amasok/asagao"},
 "latestReviews":{"nodes":[{"author":{"login":"bob"},"authorAssociation":"MEMBER","state":"CHANGES_REQUESTED","submittedAt":"2026-12-02T08:00:00Z"},
   {"author":{"login":"carol"},"authorAssociation":"NONE","state":"PENDING"},{"author":null,"state":"APPROVED"}]},
 "reviewRequests":{"nodes":[{"requestedReviewer":{"__typename":"User","login":"dave"}},
   {"requestedReviewer":{"__typename":"Team","slug":"backend","organization":{"login":"amasok"}}},
   {"requestedReviewer":{"__typename":"Team","slug":"bad slug","organization":{"login":"amasok"}}}]},
 "reviewThreads":{"totalCount":3,"nodes":[{"isResolved":false},{"isResolved":true},{"isResolved":false}]},
 "commits":{"nodes":[{"commit":{"statusCheckRollup":{"state":"ERROR"}}}]}}`

const head0 = `"viewer":{"id":"U_1","login":"kosuke"},"rateLimit":{"remaining":4000,"resetAt":"2026-12-02T10:00:00Z","cost":2}`

func TestRepoPulls(t *testing.T) {
	f := fakegithub.New(t)
	f.Answer("RepoPulls", `{`+head0+`,"repository":{"pullRequests":{"pageInfo":{"hasNextPage":true,"endCursor":"Y3Vy"},
	  "nodes":[`+prJSON+`,{"id":"bad id","number":1,"repository":{"nameWithOwner":"amasok/asagao"}},null]}}}`)
	c := newClient(t, f.URL+"/graphql", f.Client())
	p, err := c.RepoPulls(context.Background(), "amasok/asagao", "")
	if err != nil {
		t.Fatal(err)
	}
	if len(p.Pulls) != 1 || p.Dropped != 1 || !p.HasNext || p.EndCursor != "Y3Vy" || p.Viewer.ID != "U_1" || p.Rate.Remaining != 4000 {
		t.Fatalf("page = %+v", p)
	}
	pr := p.Pulls[0]
	want := model.Pull{ID: "PR_1", Repo: "amasok/asagao", Number: 131, Title: "決済にタイムアウト", Body: "https://app.asana.com/0/1/1204567890123456",
		Author: "kosuke", AuthorAssociation: "OWNER", HeadRef: "eng-42", State: "open", ReviewDecision: "changes_requested",
		Reviews:  []model.Review{{Author: "bob", AuthorAssociation: "MEMBER", State: "changes_requested", SubmittedAt: time.Date(2026, 12, 2, 8, 0, 0, 0, time.UTC)}},
		Requests: []model.Request{{Login: "dave"}, {Team: "amasok/backend"}}, Unresolved: 2, CI: "failure",
		UpdatedAt: time.Date(2026, 12, 2, 9, 0, 0, 0, time.UTC)}
	if pr.Title != want.Title || pr.State != want.State || pr.CI != want.CI || pr.Unresolved != 2 || len(pr.Reviews) != 1 ||
		pr.Reviews[0] != want.Reviews[0] || len(pr.Requests) != 2 || pr.Requests[1] != want.Requests[1] || !pr.UpdatedAt.Equal(want.UpdatedAt) {
		t.Errorf("pull = %+v\nwant %+v", pr, want)
	}
	q := f.Queries()[0]
	if q.Variables["owner"] != "amasok" || q.Variables["name"] != "asagao" || q.Variables["after"] != nil {
		t.Errorf("variables = %v", q.Variables)
	}
	if strings.Contains(q.Query, "amasok") || strings.Contains(q.Query, "mutation") {
		t.Error("a value is in the query document, or a mutation")
	}
}

func TestRepoPullsNotFound(t *testing.T) {
	f := fakegithub.New(t)
	f.Answer("RepoPulls", `{`+head0+`,"repository":null}`)
	c := newClient(t, f.URL+"/graphql", f.Client())
	if _, err := c.RepoPulls(context.Background(), "amasok/gone", ""); !errors.Is(err, model.ErrRepoNotFound) {
		t.Errorf("err = %v", err)
	}
	if _, err := c.RepoPulls(context.Background(), "a/b/c", ""); !errors.Is(err, model.ErrRepoNotFound) || len(f.Queries()) != 1 {
		t.Errorf("a malformed repository was asked: %v", err)
	}
}

// PullByNumber asks for one pull request by variables; one GitHub does not show (null with
// NOT_FOUND), or another than asked for, is ErrPullNotFound; a malformed one is not asked.
func TestPullByNumber(t *testing.T) {
	f := fakegithub.New(t)
	f.Answer("PullByNumber", `{`+head0+`,"repository":{"pullRequest":`+prJSON+`}}`)
	c := newClient(t, f.URL+"/graphql", f.Client())
	p, v, rate, err := c.PullByNumber(context.Background(), "amasok/asagao", 131)
	if err != nil || p.ID != "PR_1" || p.Number != 131 || v.Login != "kosuke" || rate.Remaining != 4000 {
		t.Fatalf("got %+v %+v %+v %v", p, v, rate, err)
	}
	q := f.Queries()[0]
	if q.Variables["owner"] != "amasok" || q.Variables["name"] != "asagao" || q.Variables["number"] != float64(131) || strings.Contains(q.Query, "131") {
		t.Errorf("query = %+v", q)
	}
	// Another number than asked for.
	if _, _, _, err := c.PullByNumber(context.Background(), "amasok/asagao", 7); !errors.Is(err, model.ErrPullNotFound) {
		t.Errorf("another pull request: %v", err)
	}
	for _, data := range []string{`{` + head0 + `,"repository":{"pullRequest":null}}`, `{` + head0 + `,"repository":null}`} {
		f.Answer("PullByNumber", data)
		if _, _, _, err := c.PullByNumber(context.Background(), "amasok/asagao", 9); !errors.Is(err, model.ErrPullNotFound) {
			t.Errorf("not found (%s): %v", data, err)
		}
	}
	n := len(f.Queries())
	for _, bad := range []struct {
		repo string
		num  int
	}{{"a/b/c", 1}, {"amasok/asagao", 0}, {"amasok/asagao", -1}, {"amasok/asagao", 1 << 31}} {
		if _, _, _, err := c.PullByNumber(context.Background(), bad.repo, bad.num); !errors.Is(err, model.ErrPullNotFound) {
			t.Errorf("%v: %v", bad, err)
		}
	}
	if len(f.Queries()) != n {
		t.Error("a malformed pull request was asked for")
	}
}

// The values are cut to their bounds; unknown enumerations become "".
func TestPullBounds(t *testing.T) {
	r := rawPull{ID: "PR_2", Number: 2, Title: strings.Repeat("あ", 600), Body: strings.Repeat("a", 70<<10),
		HeadRefName: strings.Repeat("b", 300), State: "WEIRD", ReviewDecision: "MAYBE", AuthorAssociation: "BOSS",
		Author: &login{Login: "x\x1b"}}
	r.Repository.NameWithOwner = "o/r"
	p, ok := r.pull()
	if !ok || len([]rune(p.Title)) != 512 || len(p.Body) != 64<<10 || len(p.HeadRef) != 255 ||
		p.State != "" || p.ReviewDecision != "" || p.AuthorAssociation != "" || p.Author != "" {
		t.Errorf("pull = %d %d %d %q %q %q %q", len([]rune(p.Title)), len(p.Body), len(p.HeadRef), p.State, p.ReviewDecision, p.AuthorAssociation, p.Author)
	}
	r.State, r.IsDraft = "OPEN", true
	if p, _ := r.pull(); p.State != "draft" {
		t.Errorf("draft = %q", p.State)
	}
	r.Repository.NameWithOwner = "o/.."
	if _, ok := r.pull(); ok {
		t.Error("a malformed repository was kept")
	}
}

// The ids GitHub gives nothing for are missing; the malformed ones are not asked.
func TestPullNodes(t *testing.T) {
	f := fakegithub.New(t)
	f.Answer("PullNodes", `{`+head0+`,"nodes":[`+prJSON+`,null]}`)
	c := newClient(t, f.URL+"/graphql", f.Client())
	n, err := c.PullNodes(context.Background(), []string{"PR_1", "PR_gone", "bad id"})
	if err != nil {
		t.Fatal(err)
	}
	if len(n.Pulls) != 1 || strings.Join(n.Missing, ",") != "bad id,PR_gone" {
		t.Errorf("nodes = %+v", n)
	}
	ids, _ := f.Queries()[0].Variables["ids"].([]any)
	if len(ids) != 2 {
		t.Errorf("asked %v", ids)
	}
}

func TestSearchPulls(t *testing.T) {
	f := fakegithub.New(t)
	f.Answer("SearchPulls", `{`+head0+`,"search":{"pageInfo":{"hasNextPage":false,"endCursor":"x"},"nodes":[{},`+prJSON+`]}}`)
	c := newClient(t, f.URL+"/graphql", f.Client())
	const query = "is:pr involves:@me sort:updated-desc updated:>=2026-11-02T09:00:00Z"
	p, err := c.SearchPulls(context.Background(), query, "")
	if err != nil || len(p.Pulls) != 1 || p.HasNext || p.EndCursor != "" {
		t.Fatalf("page = %+v, %v", p, err)
	}
	if q := f.Queries()[0].Variables["q"]; q != query || strings.Contains(f.Queries()[0].Query, "involves") {
		t.Errorf("q = %v (passed as a variable)", q)
	}
}
