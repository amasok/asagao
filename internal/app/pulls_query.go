package app

import (
	"context"
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/amasok/asagao/internal/domain/gid"
	"github.com/amasok/asagao/internal/domain/pullreq"
	ghmodel "github.com/amasok/asagao/internal/github/model"
	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/readmodel"
	"github.com/amasok/asagao/internal/settings"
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
	// PRFieldValues are the tasks' PR fields named (or of gid) field; KeptPulls which of the
	// pull requests GitHub's cache has, not missing, by pullreq.Key.ID (Issue #167).
	PRFieldValues(ctx context.Context, taskGIDs []string, field string) (map[string]readmodel.PRFieldValue, error)
	KeptPulls(ctx context.Context, keys []readmodel.PullSpec) (map[string]bool, error)
	// PullLinkIndex is every pair of a pull request and a task, of repos (lower case) when
	// given (Issue #266).
	PullLinkIndex(ctx context.Context, repos []string) ([]readmodel.PullLinkPair, error)
}

// MaxPullLinkRepos is the most repositories PullLinkIndex takes (Issue #266).
const MaxPullLinkRepos = 100

// The errors of PullLinkIndex's repositories: the entry points say them in their words
// (`--repo`, repos).
var (
	ErrPullLinkRepoForm  = i18n.Errorf(tPullLinkRepoForm)
	ErrPullLinkRepoCount = i18n.Errorf(tPullLinkRepoCount, MaxPullLinkRepos)
)

// PullLinkIndex is every pair of a pull request and a task in the cache (`pr links`,
// list_pull_request_links; Issue #266, design 4 章), removed ones too; with repos, only the
// pull requests of those (owner/name, case ignored). It reads only the cache, and none
// when GitHub is not in use. Repos of another form, or more than MaxPullLinkRepos, are an
// error before anything is read.
func (q Query) PullLinkIndex(ctx context.Context, repos []string) ([]readmodel.PullLinkPair, error) {
	if len(repos) > MaxPullLinkRepos {
		return nil, ErrPullLinkRepoCount
	}
	var want []string
	for _, r := range repos {
		if !pullreq.ValidRepo(r) {
			return nil, ErrPullLinkRepoForm
		}
		if r = strings.ToLower(r); !slices.Contains(want, r) {
			want = append(want, r)
		}
	}
	out := []readmodel.PullLinkPair{}
	if q.Pulls == nil {
		return out, nil
	}
	v, err := q.GitHubView(ctx)
	if err != nil || !v.InUse {
		return out, err
	}
	got, err := q.Pulls.PullLinkIndex(ctx, want)
	if err != nil || got == nil {
		return out, err
	}
	return got, nil
}

// TaskPullsView is a task's pull requests (its section in the TUI's detail, `task show`):
// none when GitHub is not in use (InUse false), even with links left from before a logout.
type TaskPullsView struct {
	GitHub readmodel.GitHubView
	Pulls  []readmodel.PullDetail
	// RemovedByAI are the links an agent removed by hand (shown apart).
	RemovedByAI []readmodel.PullSummary
	// FieldMismatch is where Pulls and the task's PR field differ (Issue #167); nil when
	// they do not, or are not compared.
	FieldMismatch *readmodel.PRFieldMismatch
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
	if gid.IsServer(taskGID) {
		// An addition: when the PR field cannot be read, the pull requests are shown all
		// the same, without it.
		if m, err := q.prFieldMismatches(ctx, []string{taskGID}, byTask); err == nil {
			v.FieldMismatch = m[taskGID]
		}
	}
	v.RemovedByAI, err = q.Pulls.PullsRemovedByAI(ctx, taskGID)
	return v, err
}

// FillPRFieldMismatch sets the PRFieldMismatch of the Asana tasks of tasks (Issue #167),
// when GitHub is in use: what only one side has of their linked pull requests and their
// PR field. The others, and those without a PR field or a difference, are left as they are.
func (q Query) FillPRFieldMismatch(ctx context.Context, tasks []readmodel.TaskSummary) error {
	if q.Pulls == nil || len(tasks) == 0 {
		return nil
	}
	var gids []string
	for _, t := range tasks {
		if gid.IsServer(t.GID) {
			gids = append(gids, t.GID)
		}
	}
	if len(gids) == 0 {
		return nil
	}
	v, err := q.GitHubView(ctx)
	if err != nil || !v.InUse {
		return err
	}
	m, err := q.prFieldMismatches(ctx, gids, nil)
	if err != nil {
		return err
	}
	for i := range tasks {
		if d, ok := m[tasks[i].GID]; ok {
			tasks[i].PRFieldMismatch = d
		}
	}
	return nil
}

// prFieldMismatches are the differences of the tasks taskGIDs (Asana's, GitHub in use)
// between their linked pull requests (byTask, read when nil) and their PR field: a task
// without one is not in the map. Proposal's 「片方にだけあるもの」:
//   - only linked: not closed without merging; none when the field was not read whole;
//     pullreq.FieldMaxPulls of them, and how many more.
//   - only in the field: those GitHub's cache has (not missing); none while a link is not
//     in the cache yet (the next sync tells).
func (q Query) prFieldMismatches(ctx context.Context, taskGIDs []string, byTask map[string][]readmodel.PullSummary) (map[string]*readmodel.PRFieldMismatch, error) {
	name := settings.GitHubConfig{PRField: q.PRField}.PRFieldName()
	fields, err := q.Pulls.PRFieldValues(ctx, taskGIDs, name)
	if err != nil || len(fields) == 0 {
		return nil, err
	}
	if byTask == nil {
		with := make([]string, 0, len(fields))
		for _, g := range taskGIDs {
			if _, ok := fields[g]; ok {
				with = append(with, g)
			}
		}
		if byTask, err = q.Pulls.TaskPulls(ctx, with); err != nil {
			return nil, err
		}
	}
	type compared struct {
		onlyLinked, onlyField []pullreq.Key
		truncated, pending    bool
		closed                map[string]bool
	}
	got := map[string]compared{}
	var specs []readmodel.PullSpec
	asked := map[string]bool{} // each pull request asked once, whatever the tasks
	for task, f := range fields {
		c := compared{closed: map[string]bool{}}
		var keys []pullreq.Key
		keys, c.truncated = pullreq.ParseField(f.Text)
		c.truncated = c.truncated || f.Cut
		var linked []pullreq.Key
		for _, p := range byTask[task] {
			if p.Repo == "" || p.Number <= 0 {
				c.pending = true // not in the cache yet
				continue
			}
			k := pullreq.Key{Repo: p.Repo, Number: p.Number}
			linked = append(linked, k)
			if p.State == pullreq.StateClosed {
				c.closed[k.ID()] = true
			}
		}
		c.onlyLinked, c.onlyField = pullreq.Diff(linked, keys)
		if !c.pending {
			for _, k := range c.onlyField {
				if id := k.ID(); !asked[id] {
					asked[id] = true
					specs = append(specs, readmodel.PullSpec{Repo: k.Repo, Number: k.Number})
				}
			}
		}
		got[task] = c
	}
	kept := map[string]bool{}
	if len(specs) > 0 {
		if kept, err = q.Pulls.KeptPulls(ctx, specs); err != nil {
			return nil, err
		}
	}
	out := map[string]*readmodel.PRFieldMismatch{}
	for task, c := range got {
		d := &readmodel.PRFieldMismatch{Field: fields[task].Field}
		if !c.truncated {
			for _, k := range c.onlyLinked {
				if c.closed[k.ID()] {
					continue
				}
				if len(d.OnlyLinked) == pullreq.FieldMaxPulls {
					d.MoreLinked++
					continue
				}
				d.OnlyLinked = append(d.OnlyLinked, k.URL())
			}
		}
		if !c.pending {
			for _, k := range c.onlyField {
				if kept[k.ID()] {
					d.OnlyInField = append(d.OnlyInField, k.URL())
				}
			}
		}
		if len(d.OnlyLinked) > 0 || len(d.OnlyInField) > 0 {
			out[task] = d
		}
	}
	return out, nil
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
// none is when GitHub is not in use. Their words are in l.
func (q Query) PullBadges(ctx context.Context, l i18n.Lang, taskGIDs []string, now time.Time) (map[string]pullreq.Badge, error) {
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
		if b, ok := pullreq.BadgeOf(l, in, now); ok {
			out[task] = b
		}
	}
	return out, nil
}

// ErrPullNotKept is a pull request asked for that asagao did not fetch (design 7 章: `pr
// show` and get_pull_request_reviews read only the cache's).
var ErrPullNotKept = i18n.Errorf(tPullNotKept)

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
