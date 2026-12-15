package readmodel

import (
	"errors"
	"time"

	ghmodel "github.com/amasok/asagao/internal/github/model"
	"github.com/amasok/asagao/internal/i18n"
)

// GitHubAccount is the account a GitHub token belongs to (its viewer, Issue #104).
type GitHubAccount struct {
	ID    string // the node id
	Login string
}

// ErrTokenRefused is a service refusing the token it was sent (401): wrong, expired or
// revoked. Of GitHub for now (#104).
var ErrTokenRefused = errors.New("the token was refused")

// WaitError is a service asking to wait until Until before asking again (a rate limit).
type WaitError struct{ Until time.Time }

func (e *WaitError) Error() string { return "rate limited until " + e.Until.Format(time.RFC3339) }

// ErrGitHubBusy is GitHub's cache held by another process's GitHub sync.
var ErrGitHubBusy = errors.New("another asagao is syncing GitHub; try again in a moment")

// ErrGitHubGeneration is a GitHub login or logout made since the provider connected: what it
// fetched with the token before is not written (design 5 章「動いているプロセス」).
var ErrGitHubGeneration = errors.New("the GitHub login changed since the connection was made")

// PullRef is a task reference read from a pull request (commitref.Ref, as kept).
type PullRef struct {
	TaskGID   string `json:"task_gid,omitempty"`
	CustomID  string `json:"custom_id,omitempty"`
	Candidate bool   `json:"candidate,omitempty"`
	// DeskID is a desk task's gid ("desk:…", Issue #263). The rows kept before have none.
	DeskID string `json:"desk_id,omitempty"`
}

// PulledPR is a pull request fetched, with the task references read from it.
type PulledPR struct {
	ghmodel.Pull
	Refs []PullRef
}

// GitHubSave is what one GitHub sync writes, in one transaction: the pull requests fetched
// (one without references is kept only when it is kept already or linked), the ids GitHub
// gave nothing for (missing), the provider's state (a "" value deletes the key), and the
// pull requests to forget (no active link, updated before PruneBefore). ResetFirst empties
// GitHub's cache first (another account).
type GitHubSave struct {
	Pulls       []PulledPR
	Missing     []string // node ids, without "gh:"
	State       map[string]string
	PruneBefore time.Time
	ResetFirst  bool
	// Projects is what the sync fetched of the Projects (v2) (Issue #105): nil when it did
	// not get to them (their rows are left as they are).
	Projects *GitHubProjectsSave
}

// PullSpec names one pull request: by its repository ("owner/name") and number, or by its
// node id (ID, "gh:…").
type PullSpec struct {
	Repo   string
	Number int
	ID     string
}

// FetchedPull is a pull request fetched from GitHub to link it by hand (design 3 章「手で結
// ぶ・外す」), with what says whether an agent may link it: the repository is a watched one
// (Watched), its author is the token's account (Mine). Generation is GitHub's login
// generation the provider fetched it at: it is written only at that generation.
type FetchedPull struct {
	Pull       PulledPR
	Watched    bool
	Mine       bool
	Generation int64
}

// ManualLink is a link made or removed by hand (item_links, origin 'manual'): pull request
// Pull ("gh:…") and Asana task Task, by Actor.
type ManualLink struct {
	Pull, Task, Actor string
	Remove            bool
	// Agent is an actor that is no person in the TUI (MCP, the CLI): what the TUI decided of
	// the pair stays (ErrPullUnlinkedInTUI, ErrPullLinkedInTUI).
	Agent bool
	// Max bounds the pull requests linked by hand to the task (0: none).
	Max int
	// Fetched, when set, is the pull request fetched for the link: written with it, at its
	// generation (else ErrGitHubGeneration, nothing written).
	Fetched *FetchedPull
}

// PullBrief is a pull request as the output of a link by hand names it (design 7 章 MCP
// link_pull_request): ID only when it is not in GitHub's cache. URL and External are the
// application's; Author, AuthorAssociation and Viewer (the token's login) are what it
// reads them from.
type PullBrief struct {
	ID                string `json:"id"`
	Repo              string `json:"repo,omitempty"`
	Number            int    `json:"number,omitempty"`
	Title             string `json:"title,omitempty"`
	URL               string `json:"url,omitempty"`
	External          bool   `json:"external"`
	Author            string `json:"-"`
	AuthorAssociation string `json:"-"`
	Viewer            string `json:"-"`
}

// The links by hand refused (design 3 章).
var (
	ErrPullLinkLimit     = i18n.Errorf(tPullLinkLimit)
	ErrPullUnlinkedInTUI = i18n.Errorf(tPullUnlinkedInTUI)
	ErrPullLinkedInTUI   = i18n.Errorf(tPullLinkedInTUI)
)

// PullRefs is a pull request whose references are not all resolved yet (refs_open).
type PullRefs struct {
	ID          string // "gh:" + node id
	Refs        []PullRef
	UpdatedAt   string
	RefsAskedAt string
	// Version is the row as it was read (its fetched_at): resolving writes only over it.
	Version string
}

// ProviderStatus is the state of a place other than Asana (MCP sync_status "providers").
type ProviderStatus struct {
	Place         string `json:"place"`
	LastSync      string `json:"last_sync"`
	Pulls         int    `json:"pulls"`
	Projects      int    `json:"projects,omitempty"` // the Projects (v2) kept (Issue #105)
	Items         int    `json:"items,omitempty"`
	Error         string `json:"error"`
	RateRemaining int    `json:"rate_remaining"`
	PausedUntil   string `json:"paused_until"`
}

// PlaceSyncResult is what the sync of a place other than Asana did (JSON "providers").
type PlaceSyncResult struct {
	Place string `json:"place"`
	// Skipped is why it did not sync: "recent" (synced less than a minute ago), "busy"
	// (another process is), "rate_limit" (paused until PausedUntil); "" when it did.
	Skipped       string    `json:"skipped"`
	Pulls         int       `json:"pulls"`
	Links         int       `json:"links"`
	Projects      int       `json:"projects,omitempty"` // the Projects (v2) fetched (Issue #105)
	Items         int       `json:"items,omitempty"`    // their items fetched
	Cost          int       `json:"cost"`
	RateRemaining int       `json:"rate_remaining"`
	PausedUntil   string    `json:"paused_until"`
	Warnings      []Warning `json:"warnings"`
	Error         string    `json:"error"`
	// Push is what was sent of the changes queued for the place (Issue #106); nil when
	// nothing was tried.
	Push *PushResult `json:"push,omitempty"`
	// LoginProblem says Error is a login problem (a refused token, a login gone): the TUI
	// says so once (design 7 章).
	LoginProblem bool `json:"-"`
}
