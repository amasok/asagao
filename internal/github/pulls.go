package github

import (
	"context"
	"encoding/json"
	"math"
	"net/http"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/amasok/asagao/internal/github/model"
	"github.com/amasok/asagao/internal/settings"
)

// The pull requests (design 4 章「1 つの PR で取る欄」): three fixed queries, every value
// a variable, each also asking the viewer and the rate limit.

// PageSize is how many pull requests one page holds; NodesPerQuery how many ids one
// query asks for.
const (
	PageSize      = 50
	NodesPerQuery = 100
)

// The bounds of what is kept of a pull request (design 5 章).
const (
	maxTitle  = 512      // characters
	maxBody   = 64 << 10 // bytes, read for the references only
	maxBranch = 255      // bytes
	maxSlug   = 100
)

const pullFields = `
fragment PR on PullRequest {
  id number title body headRefName isDraft state reviewDecision updatedAt authorAssociation
  author { login }
  repository { nameWithOwner }
  latestReviews(first: 20) { nodes { author { login } authorAssociation state submittedAt } }
  reviewRequests(first: 20) { nodes { requestedReviewer {
    __typename
    ... on User { login }
    ... on Bot { login }
    ... on Mannequin { login }
    ... on Team { slug organization { login } }
  } } }
  reviewThreads(first: 100) { totalCount nodes { isResolved } }
  commits(last: 1) { nodes { commit { statusCheckRollup { state } } } }
}`

const repoPullsQuery = `query RepoPulls($owner: String!, $name: String!, $after: String) {
  viewer { id login }
  rateLimit { remaining resetAt cost }
  repository(owner: $owner, name: $name) {
    pullRequests(first: 50, after: $after, orderBy: {field: UPDATED_AT, direction: DESC}) {
      pageInfo { hasNextPage endCursor }
      nodes { ...PR }
    }
  }
}` + pullFields

const searchPullsQuery = `query SearchPulls($q: String!, $after: String) {
  viewer { id login }
  rateLimit { remaining resetAt cost }
  search(type: ISSUE, query: $q, first: 50, after: $after) {
    pageInfo { hasNextPage endCursor }
    nodes { ... on PullRequest { ...PR } }
  }
}` + pullFields

const pullNodesQuery = `query PullNodes($ids: [ID!]!) {
  viewer { id login }
  rateLimit { remaining resetAt cost }
  nodes(ids: $ids) { ... on PullRequest { ...PR } }
}` + pullFields

const pullByNumberQuery = `query PullByNumber($owner: String!, $name: String!, $number: Int!) {
  viewer { id login }
  rateLimit { remaining resetAt cost }
  repository(owner: $owner, name: $name) { pullRequest(number: $number) { ...PR } }
}` + pullFields

// PullByNumber is pull request number of repository repo ("owner/name"), with the viewer
// and the rate limit. One GitHub does not show (no such repository or pull request, or not
// visible to this token: GitHub answers null with a NOT_FOUND error) is
// model.ErrPullNotFound, as is a repo or number not of its form (nothing is asked then: a
// number is GraphQL's Int, 32 bits).
func (c *Client) PullByNumber(ctx context.Context, repo string, number int) (model.Pull, model.Viewer, model.Rate, error) {
	owner, name, ok := strings.Cut(repo, "/")
	if !ok || !settings.ValidGitHubRepo(repo) || number <= 0 || number > math.MaxInt32 {
		return model.Pull{}, model.Viewer{}, model.Rate{}, model.ErrPullNotFound
	}
	r, err := c.Query(ctx, pullByNumberQuery, map[string]any{"owner": owner, "name": name, "number": number})
	if err != nil {
		return model.Pull{}, model.Viewer{}, model.Rate{}, err
	}
	var d struct {
		head
		Repository *struct {
			PullRequest *rawPull `json:"pullRequest"`
		} `json:"repository"`
	}
	if err := json.Unmarshal(r.Data, &d); err != nil {
		return model.Pull{}, model.Viewer{}, model.Rate{}, &APIError{Status: http.StatusOK, Message: "the answer is not of the expected form"}
	}
	if d.Repository == nil || d.Repository.PullRequest == nil || d.Repository.PullRequest.ID == "" {
		return model.Pull{}, d.viewer(), r.Rate, model.ErrPullNotFound
	}
	p, ok := d.Repository.PullRequest.pull()
	if !ok || p.Number != number || !strings.EqualFold(p.Repo, repo) {
		return model.Pull{}, d.viewer(), r.Rate, model.ErrPullNotFound
	}
	return p, d.viewer(), r.Rate, nil
}

// RepoPulls is one page of repository repo's ("owner/name") pull requests, the most recently
// updated first, after cursor after ("" the first page). A repository GitHub does not show
// is model.ErrRepoNotFound.
func (c *Client) RepoPulls(ctx context.Context, repo, after string) (model.Page, error) {
	owner, name, ok := strings.Cut(repo, "/")
	if !ok || !settings.ValidGitHubRepo(repo) {
		return model.Page{}, model.ErrRepoNotFound
	}
	vars := map[string]any{"owner": owner, "name": name, "after": nilIfEmpty(after)}
	r, err := c.Query(ctx, repoPullsQuery, vars)
	if err != nil {
		return model.Page{}, err
	}
	var d struct {
		head
		Repository *struct {
			PullRequests pullConn `json:"pullRequests"`
		} `json:"repository"`
	}
	if err := json.Unmarshal(r.Data, &d); err != nil {
		return model.Page{}, &APIError{Status: http.StatusOK, Message: "the answer is not of the expected form"}
	}
	if d.Repository == nil {
		return model.Page{}, model.ErrRepoNotFound
	}
	p := d.Repository.PullRequests.page()
	p.Viewer, p.Rate = d.viewer(), r.Rate
	return p, nil
}

// SearchPulls is one page of the pull requests the search q finds (q is passed as a
// variable: "is:pr involves:@me updated:>=…").
func (c *Client) SearchPulls(ctx context.Context, q, after string) (model.Page, error) {
	r, err := c.Query(ctx, searchPullsQuery, map[string]any{"q": q, "after": nilIfEmpty(after)})
	if err != nil {
		return model.Page{}, err
	}
	var d struct {
		head
		Search pullConn `json:"search"`
	}
	if err := json.Unmarshal(r.Data, &d); err != nil {
		return model.Page{}, &APIError{Status: http.StatusOK, Message: "the answer is not of the expected form"}
	}
	p := d.Search.page()
	p.Viewer, p.Rate = d.viewer(), r.Rate
	return p, nil
}

// PullNodes asks for the pull requests with the node ids ids (at most NodesPerQuery; the
// ones not of a node id's form are reported missing without asking). An id GitHub gives
// nothing for (null, NOT_FOUND, FORBIDDEN) is missing; the others come back.
func (c *Client) PullNodes(ctx context.Context, ids []string) (model.Nodes, error) {
	var out model.Nodes
	var ask []string
	for _, id := range ids {
		if ValidNodeID(id) && len(ask) < NodesPerQuery {
			ask = append(ask, id)
		} else {
			out.Missing = append(out.Missing, id)
		}
	}
	if len(ask) == 0 {
		return out, nil
	}
	r, err := c.Query(ctx, pullNodesQuery, map[string]any{"ids": ask})
	if err != nil {
		return model.Nodes{}, err
	}
	var d struct {
		head
		Nodes []*rawPull `json:"nodes"`
	}
	if err := json.Unmarshal(r.Data, &d); err != nil {
		return model.Nodes{}, &APIError{Status: http.StatusOK, Message: "the answer is not of the expected form"}
	}
	for i, id := range ask {
		if i >= len(d.Nodes) || d.Nodes[i] == nil || d.Nodes[i].ID == "" {
			out.Missing = append(out.Missing, id)
			continue
		}
		p, ok := d.Nodes[i].pull()
		if !ok || p.ID != id {
			out.Dropped++
			out.Missing = append(out.Missing, id)
			continue
		}
		out.Pulls = append(out.Pulls, p)
	}
	out.Viewer, out.Rate = d.viewer(), r.Rate
	return out, nil
}

func nilIfEmpty(s string) any {
	if s == "" {
		return nil
	}
	return s
}

// head is what every answer starts with.
type head struct {
	Viewer *struct {
		ID    string `json:"id"`
		Login string `json:"login"`
	} `json:"viewer"`
}

func (h head) viewer() model.Viewer {
	if h.Viewer == nil || !ValidNodeID(h.Viewer.ID) || !ValidLogin(h.Viewer.Login) {
		return model.Viewer{}
	}
	return model.Viewer{ID: h.Viewer.ID, Login: h.Viewer.Login}
}

type pullConn struct {
	PageInfo struct {
		HasNextPage bool   `json:"hasNextPage"`
		EndCursor   string `json:"endCursor"`
	} `json:"pageInfo"`
	Nodes []*rawPull `json:"nodes"`
}

func (c pullConn) page() model.Page {
	var p model.Page
	for _, n := range c.Nodes {
		if n == nil || n.ID == "" {
			continue // a search hit that is not a pull request
		}
		if pr, ok := n.pull(); ok {
			p.Pulls = append(p.Pulls, pr)
		} else {
			p.Dropped++
		}
	}
	p.HasNext = c.PageInfo.HasNextPage && len(c.PageInfo.EndCursor) <= 1024
	if p.HasNext {
		p.EndCursor = c.PageInfo.EndCursor
	}
	return p
}

type login struct {
	Login string `json:"login"`
}

type rawPull struct {
	ID                string    `json:"id"`
	Number            int       `json:"number"`
	Title             string    `json:"title"`
	Body              string    `json:"body"`
	HeadRefName       string    `json:"headRefName"`
	IsDraft           bool      `json:"isDraft"`
	State             string    `json:"state"`
	ReviewDecision    string    `json:"reviewDecision"`
	UpdatedAt         time.Time `json:"updatedAt"`
	AuthorAssociation string    `json:"authorAssociation"`
	Author            *login    `json:"author"`
	Repository        struct {
		NameWithOwner string `json:"nameWithOwner"`
	} `json:"repository"`
	LatestReviews struct {
		Nodes []*struct {
			Author            *login    `json:"author"`
			AuthorAssociation string    `json:"authorAssociation"`
			State             string    `json:"state"`
			SubmittedAt       time.Time `json:"submittedAt"`
		} `json:"nodes"`
	} `json:"latestReviews"`
	ReviewRequests struct {
		Nodes []*struct {
			RequestedReviewer *struct {
				Typename     string `json:"__typename"`
				Login        string `json:"login"`
				Slug         string `json:"slug"`
				Organization *login `json:"organization"`
			} `json:"requestedReviewer"`
		} `json:"nodes"`
	} `json:"reviewRequests"`
	ReviewThreads struct {
		TotalCount int `json:"totalCount"`
		Nodes      []*struct {
			IsResolved bool `json:"isResolved"`
		} `json:"nodes"`
	} `json:"reviewThreads"`
	Commits struct {
		Nodes []*struct {
			Commit struct {
				StatusCheckRollup *struct {
					State string `json:"state"`
				} `json:"statusCheckRollup"`
			} `json:"commit"`
		} `json:"nodes"`
	} `json:"commits"`
}

var slugRE = regexp.MustCompile(`^[A-Za-z0-9_.-]{1,100}$`)

// pull checks and maps the raw pull request: false when its id, repository or number is
// not of their form (it is not kept at all).
func (r *rawPull) pull() (model.Pull, bool) {
	repo := r.Repository.NameWithOwner
	if !ValidNodeID(r.ID) || !settings.ValidGitHubRepo(repo) || r.Number <= 0 || r.Number > 9_999_999_999 {
		return model.Pull{}, false
	}
	p := model.Pull{
		ID:                r.ID,
		Repo:              repo,
		Number:            r.Number,
		Title:             cutRunes(r.Title, maxTitle),
		Body:              cutBytes(r.Body, maxBody),
		Author:            loginOf(r.Author),
		AuthorAssociation: association(r.AuthorAssociation),
		HeadRef:           cutBytes(r.HeadRefName, maxBranch),
		ReviewDecision:    pick(r.ReviewDecision, map[string]string{"APPROVED": "approved", "CHANGES_REQUESTED": "changes_requested", "REVIEW_REQUIRED": "review_required"}),
		UpdatedAt:         r.UpdatedAt,
	}
	switch r.State {
	case "OPEN":
		p.State = model.StateOpen
		if r.IsDraft {
			p.State = model.StateDraft
		}
	case "MERGED":
		p.State = model.StateMerged
	case "CLOSED":
		p.State = model.StateClosed
	}
	for _, n := range r.LatestReviews.Nodes {
		if n == nil || len(p.Reviews) == 20 {
			continue
		}
		st := pick(n.State, map[string]string{"APPROVED": "approved", "CHANGES_REQUESTED": "changes_requested", "COMMENTED": "commented", "DISMISSED": "dismissed"})
		who := loginOf(n.Author)
		if st == "" || who == "" {
			continue
		}
		p.Reviews = append(p.Reviews, model.Review{Author: who, AuthorAssociation: association(n.AuthorAssociation), State: st, SubmittedAt: n.SubmittedAt})
	}
	for _, n := range r.ReviewRequests.Nodes {
		if n == nil || n.RequestedReviewer == nil || len(p.Requests) == 20 {
			continue
		}
		rr := n.RequestedReviewer
		switch rr.Typename {
		case "Team":
			if org := loginOf(rr.Organization); org != "" && slugRE.MatchString(rr.Slug) {
				p.Requests = append(p.Requests, model.Request{Team: org + "/" + rr.Slug})
			}
		default:
			if ValidLogin(rr.Login) {
				p.Requests = append(p.Requests, model.Request{Login: rr.Login})
			}
		}
	}
	for _, n := range r.ReviewThreads.Nodes {
		if n != nil && !n.IsResolved {
			p.Unresolved++
		}
	}
	if p.Unresolved >= 100 && r.ReviewThreads.TotalCount > 100 {
		p.Unresolved = model.UnresolvedMore
	}
	if len(r.Commits.Nodes) > 0 && r.Commits.Nodes[0] != nil && r.Commits.Nodes[0].Commit.StatusCheckRollup != nil {
		p.CI = pick(r.Commits.Nodes[0].Commit.StatusCheckRollup.State, map[string]string{
			"SUCCESS": "success", "FAILURE": "failure", "ERROR": "failure", "PENDING": "pending", "EXPECTED": "pending"})
	}
	return p, true
}

func loginOf(l *login) string {
	if l == nil || !ValidLogin(l.Login) {
		return ""
	}
	return l.Login
}

var associations = map[string]bool{"OWNER": true, "MEMBER": true, "COLLABORATOR": true, "CONTRIBUTOR": true,
	"FIRST_TIME_CONTRIBUTOR": true, "FIRST_TIMER": true, "MANNEQUIN": true, "NONE": true}

func association(s string) string {
	if associations[s] {
		return s
	}
	return ""
}

func pick(s string, m map[string]string) string { return m[s] }

// cutRunes cuts s to at most n characters.
func cutRunes(s string, n int) string {
	if utf8.RuneCountInString(s) <= n {
		return s
	}
	return string([]rune(s)[:n])
}

// cutBytes cuts s to at most n bytes, never inside a character.
func cutBytes(s string, n int) string {
	if len(s) <= n {
		return s
	}
	for n > 0 && !utf8.RuneStart(s[n]) {
		n--
	}
	return s[:n]
}
