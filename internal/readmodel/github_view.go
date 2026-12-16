package readmodel

import (
	"time"

	ghmodel "github.com/amasok/asagao/internal/github/model"
)

// The pull requests as they are shown (Issue #104, design 7 章).

// PullSummary is a pull request linked to a task, as get_task's "pull_requests" and
// `task show --json` give it. A link whose pull request is not kept yet (linked by hand,
// fetched at the next sync) has its ID only, with Pending; one GitHub no longer shows has
// Missing. URL is built from the repository and the number, never GitHub's.
type PullSummary struct {
	ID                string            `json:"id"`
	Repo              string            `json:"repo,omitempty"`
	Number            int               `json:"number,omitempty"`
	Title             string            `json:"title,omitempty"`
	URL               string            `json:"url,omitempty"`
	State             string            `json:"state"`
	ReviewDecision    string            `json:"review_decision"`
	Author            string            `json:"author"`
	AuthorAssociation string            `json:"author_association"`
	Branch            string            `json:"branch,omitempty"`
	Reviews           []ghmodel.Review  `json:"reviews"`
	Requested         []ghmodel.Request `json:"requested"`
	UnresolvedThreads int               `json:"unresolved_threads"`
	CI                string            `json:"ci"`
	External          bool              `json:"external"`
	// Link is how it is linked: "manual" (by hand) or "text" (read from the pull request);
	// Actor who linked it by hand ("tui", "cli:agent", "mcp:<name>").
	Link      string `json:"link"`
	Actor     string `json:"actor"`
	Missing   bool   `json:"missing"`
	Pending   bool   `json:"pending,omitempty"`
	UpdatedAt string `json:"updated_at,omitempty"`
	FetchedAt string `json:"fetched_at"`
	// Task is the task it is linked to (a list's batch), Viewer the token's login.
	Task   string `json:"-"`
	Viewer string `json:"-"`
}

// PullLinkPair is one pair of a pull request and a task, as `pr links` and
// list_pull_request_links give it (Issue #266, design 2.1). Link is "manual" when it is
// linked (or removed) by hand, else "text"; Actor who did it by hand.
type PullLinkPair struct {
	Pull    PullLinkPull `json:"pull"`
	Task    string       `json:"task"`
	Link    string       `json:"link"`
	Actor   string       `json:"actor"`
	Removed bool         `json:"removed"`
}

// PullLinkPull is the part of a PullSummary a PullLinkPair has.
type PullLinkPull struct {
	ID       string `json:"id"`
	Repo     string `json:"repo,omitempty"`
	Number   int    `json:"number,omitempty"`
	Title    string `json:"title,omitempty"`
	URL      string `json:"url,omitempty"`
	State    string `json:"state"`
	Author   string `json:"author"`
	External bool   `json:"external"`
	Missing  bool   `json:"missing"`
	Pending  bool   `json:"pending,omitempty"`
}

// PullDetail is a pull request with its details (its comments), as `pr show` and
// get_pull_request_reviews give it. Threads is nil until the details were fetched.
type PullDetail struct {
	PullSummary
	Threads          []ghmodel.Thread     `json:"threads"`
	ReviewBodies     []ghmodel.ReviewBody `json:"-"`
	Omitted          int                  `json:"omitted_threads,omitempty"`
	DetailsFetchedAt string               `json:"details_fetched_at"`
	// Tasks are the tasks it is linked to (shown).
	Tasks []string `json:"tasks,omitempty"`
}

// GitHubView is the state of GitHub's provider as a pull request's section shows it
// (design 7 章「見出しの右」).
type GitHubView struct {
	// InUse: a GitHub login is recorded (the store), or gh's token is chosen in the
	// settings (app.Query, UseCases.WithGitHubViaGH): what connecting to GitHub asks too.
	InUse bool
	// SyncedAt is when a sync of GitHub last ended without an error; AskedAt when one last
	// ran (zero: never).
	SyncedAt, AskedAt time.Time
	// Error is the last sync's error ("" none); LoginProblem says it was the token's.
	Error        string
	LoginProblem bool
	PausedUntil  time.Time
}
