package app

import (
	"context"
	"errors"
	"slices"
	"time"

	"github.com/amasok/asagao/internal/domain/pullreq"
	ghmodel "github.com/amasok/asagao/internal/github/model"
	"github.com/amasok/asagao/internal/readmodel"
)

// The pull requests linked to tasks, as the entry points show them (Issue #104, design 7
// 章): read from GitHub's cache only; what fetches them is the Remote.

// PullQueryStore is the part of the store the pull requests are read from (*store.Store).
type PullQueryStore interface {
	GitHubView(ctx context.Context) (readmodel.GitHubView, error)
	TaskPulls(ctx context.Context, taskGIDs []string) (map[string][]readmodel.PullSummary, error)
	PullsRemovedByAI(ctx context.Context, taskGID string) ([]readmodel.PullSummary, error)
	GitHubPullDetail(ctx context.Context, id string) (readmodel.PullDetail, error)
	GitHubPullOf(ctx context.Context, spec readmodel.PullSpec) (string, error)
}

// TaskPullsView is a task's pull requests (its section in the TUI's detail, `task show`):
// none when GitHub is not in use (InUse false), even with links left from before a logout.
type TaskPullsView struct {
	GitHub readmodel.GitHubView
	Pulls  []readmodel.PullDetail
	// RemovedByAI are the links an agent removed by hand (shown apart).
	RemovedByAI []readmodel.PullSummary
}

// GitHubView is the state of GitHub's provider (not in use without a store to read).
func (q Query) GitHubView(ctx context.Context) (readmodel.GitHubView, error) {
	if q.Pulls == nil {
		return readmodel.GitHubView{}, nil
	}
	v, err := q.Pulls.GitHubView(ctx)
	v.InUse = v.InUse || q.GitHubViaGH
	return v, err
}

// PullsOfTask is task taskGID's pull requests with their details (design 7 章), the most
// worth attention first.
func (q Query) PullsOfTask(ctx context.Context, taskGID string) (TaskPullsView, error) {
	var v TaskPullsView
	if q.Pulls == nil {
		return v, nil
	}
	var err error
	if v.GitHub, err = q.GitHubView(ctx); err != nil || !v.GitHub.InUse {
		return v, err
	}
	byTask, err := q.Pulls.TaskPulls(ctx, []string{taskGID})
	if err != nil {
		return v, err
	}
	for _, s := range byTask[taskGID] {
		d := readmodel.PullDetail{PullSummary: s}
		if !s.Pending && !s.Missing {
			full, err := q.Pulls.GitHubPullDetail(ctx, s.ID)
			if err == nil {
				d.Threads, d.ReviewBodies, d.Omitted, d.DetailsFetchedAt = full.Threads, full.ReviewBodies, full.Omitted, full.DetailsFetchedAt
			} else if !errors.Is(err, readmodel.ErrNotFound) {
				return v, err
			}
		}
		v.Pulls = append(v.Pulls, d)
	}
	SortPulls(v.Pulls)
	v.RemovedByAI, err = q.Pulls.PullsRemovedByAI(ctx, taskGID)
	return v, err
}

// SortPulls orders pull requests the most worth attention first (design 7 章,
// pullreq.Compare).
func SortPulls(ps []readmodel.PullDetail) {
	slices.SortStableFunc(ps, func(a, b readmodel.PullDetail) int {
		return pullreq.Compare(PullOf(a.PullSummary), PullOf(b.PullSummary))
	})
}

// PullOf is a pull request as its status is decided from it.
func PullOf(s readmodel.PullSummary) pullreq.Pull {
	p := pullreq.Pull{
		State: s.State, ReviewDecision: s.ReviewDecision, Requests: len(s.Requested), Unresolved: s.UnresolvedThreads,
		CI: s.CI, External: s.External, Missing: s.Missing, Pending: s.Pending,
	}
	for _, r := range s.Reviews {
		p.Reviews = append(p.Reviews, r.State)
	}
	p.UpdatedAt, _ = time.Parse(time.RFC3339, s.UpdatedAt)
	p.FetchedAt, _ = time.Parse(time.RFC3339Nano, s.FetchedAt)
	return p
}

// PullBadges are the marks of the pull requests of the tasks taskGIDs at now (a list's
// rows, design 7 章「印」), read in one query: a task without a mark is not in the map, and
// none is when GitHub is not in use.
func (q Query) PullBadges(ctx context.Context, taskGIDs []string, now time.Time) (map[string]pullreq.Badge, error) {
	out := map[string]pullreq.Badge{}
	if q.Pulls == nil || len(taskGIDs) == 0 {
		return out, nil
	}
	v, err := q.GitHubView(ctx)
	if err != nil || !v.InUse {
		return out, err
	}
	byTask, err := q.Pulls.TaskPulls(ctx, taskGIDs)
	if err != nil {
		return out, err
	}
	for task, ps := range byTask {
		in := make([]pullreq.Pull, len(ps))
		for i, s := range ps {
			in[i] = PullOf(s)
		}
		if b, ok := pullreq.BadgeOf(in, now); ok {
			out[task] = b
		}
	}
	return out, nil
}

// ErrPullNotKept is a pull request asked for that asagao did not fetch (design 7 章: `pr
// show` and get_pull_request_reviews read only the cache's).
var ErrPullNotKept = errors.New("この PR は asagao が取っていません。`asagao pr link` で結び付けてください")

// PullByID is pull request spec from GitHub's cache with its details: ErrPullNotKept when it
// is not kept.
func (q Query) PullByID(ctx context.Context, spec readmodel.PullSpec) (readmodel.PullDetail, error) {
	if q.Pulls == nil {
		return readmodel.PullDetail{}, ErrPullNotKept
	}
	id, err := q.Pulls.GitHubPullOf(ctx, spec)
	if errors.Is(err, readmodel.ErrNotFound) {
		return readmodel.PullDetail{}, ErrPullNotKept
	}
	if err != nil {
		return readmodel.PullDetail{}, err
	}
	d, err := q.Pulls.GitHubPullDetail(ctx, id)
	if errors.Is(err, readmodel.ErrNotFound) {
		return readmodel.PullDetail{}, ErrPullNotKept
	}
	return d, err
}

// PullReviews is a pull request's reviews as `pr show --json` and get_pull_request_reviews
// give them (design 7 章 MCP).
type PullReviews struct {
	ID                string               `json:"id"`
	Repo              string               `json:"repo"`
	Number            int                  `json:"number"`
	Title             string               `json:"title"`
	URL               string               `json:"url"`
	State             string               `json:"state"`
	ReviewDecision    string               `json:"review_decision"`
	CI                string               `json:"ci"`
	Author            string               `json:"author"`
	AuthorAssociation string               `json:"author_association"`
	Branch            string               `json:"branch"`
	External          bool                 `json:"external"`
	Requested         []ghmodel.Request    `json:"requested"`
	Reviews           []ghmodel.ReviewBody `json:"reviews"`
	Threads           []ghmodel.Thread     `json:"threads"`
	// UnresolvedThreads is the count GitHub gave (also when the details are not fetched).
	UnresolvedThreads int      `json:"unresolved_threads"`
	OmittedThreads    int      `json:"omitted_threads,omitempty"`
	Tasks             []string `json:"tasks"`
	DetailsFetchedAt  string   `json:"details_fetched_at"`
	FetchedAt         string   `json:"fetched_at"`
}

// ReviewsOf is d's reviews: the resolved threads only with includeResolved. Each reviewer's
// review comes with its text when the details were fetched, else without.
func ReviewsOf(d readmodel.PullDetail, includeResolved bool) PullReviews {
	out := PullReviews{
		ID: d.ID, Repo: d.Repo, Number: d.Number, Title: d.Title, URL: d.URL, State: d.State, ReviewDecision: d.ReviewDecision,
		CI: d.CI, Author: d.Author, AuthorAssociation: d.AuthorAssociation, Branch: d.Branch, External: d.External,
		Requested: d.Requested, UnresolvedThreads: d.UnresolvedThreads, OmittedThreads: d.Omitted, Tasks: d.Tasks,
		DetailsFetchedAt: d.DetailsFetchedAt, FetchedAt: d.FetchedAt, Reviews: []ghmodel.ReviewBody{}, Threads: []ghmodel.Thread{},
	}
	if out.Tasks == nil {
		out.Tasks = []string{}
	}
	if out.Requested == nil {
		out.Requested = []ghmodel.Request{}
	}
	if d.ReviewBodies != nil {
		out.Reviews = append(out.Reviews, d.ReviewBodies...)
	} else {
		for _, r := range d.Reviews {
			out.Reviews = append(out.Reviews, ghmodel.ReviewBody{Author: r.Author, AuthorAssociation: r.AuthorAssociation, State: r.State, SubmittedAt: r.SubmittedAt, External: r.External})
		}
	}
	for _, t := range d.Threads {
		if includeResolved || !t.Resolved {
			out.Threads = append(out.Threads, t)
		}
	}
	return out
}
