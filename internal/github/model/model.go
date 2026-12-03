// Package model holds the types of what asagao reads from GitHub (Issue #104): the pull
// requests as the client (internal/github) gives them, already checked and cut to their
// bounds, and the client's errors. Types only, like asana/model: the GitHub provider
// (internal/ghsync) uses them without the client.
package model

import (
	"errors"
	"time"
)

// Pull is a pull request as asagao keeps it. Its strings are checked for their form
// (node id, repository, logins) and cut to their bounds; the enumerations are mapped to
// asagao's values ("" for a value it does not know).
type Pull struct {
	ID                string // the GraphQL node id (without "gh:")
	Repo              string // owner/name
	Number            int
	Title             string // at most 512 characters
	Body              string // the first 64 KiB, to read the references from (not kept)
	Author            string // the login ("" when it is not of a login's form, or a ghost)
	AuthorAssociation string // OWNER, MEMBER, COLLABORATOR, CONTRIBUTOR, FIRST_TIME_CONTRIBUTOR, FIRST_TIMER, MANNEQUIN, NONE or ""
	HeadRef           string // the branch, at most 255 bytes
	State             string // draft, open, merged, closed or ""
	ReviewDecision    string // approved, changes_requested, review_required or ""
	Reviews           []Review
	Requests          []Request
	Unresolved        int // unresolved review threads among the first 100; 101 means more than 100
	CI                string
	UpdatedAt         time.Time
}

// The states of a pull request.
const (
	StateDraft  = "draft"
	StateOpen   = "open"
	StateMerged = "merged"
	StateClosed = "closed"
)

// UnresolvedMore is Pull.Unresolved when more than 100 threads are unresolved.
const UnresolvedMore = 101

// Review is one reviewer's latest review.
type Review struct {
	Author            string    `json:"author"`
	AuthorAssociation string    `json:"author_association,omitempty"`
	State             string    `json:"state"` // approved, changes_requested, commented, dismissed
	SubmittedAt       time.Time `json:"submitted_at,omitzero"`
	// External: its author is an outsider (pullreq.IsExternal), set when read from the
	// cache (what is kept is never taken for it).
	External bool `json:"external"`
}

// Request is a review asked of a person (Login) or a team (Team, "org/slug").
type Request struct {
	Login string `json:"login,omitempty"`
	Team  string `json:"team,omitempty"`
}

// Details are a pull request's comments (design 4 章「詳細」): its review threads and each
// reviewer's latest review with its text, cut to their bounds (design 5 章). Omitted is how
// many threads were left out, the oldest first, to keep them within 256 KiB.
type Details struct {
	Threads []Thread     `json:"threads"`
	Reviews []ReviewBody `json:"reviews"`
	Omitted int          `json:"omitted,omitempty"`
}

// Thread is a review thread on a line of a file.
type Thread struct {
	Path     string    `json:"path"`
	Line     int       `json:"line,omitempty"`
	Resolved bool      `json:"resolved"`
	Outdated bool      `json:"outdated"`
	Comments []Comment `json:"comments"`
}

// Comment is one comment of a thread.
type Comment struct {
	Author            string    `json:"author"`
	AuthorAssociation string    `json:"author_association,omitempty"`
	Body              string    `json:"body"`
	CreatedAt         time.Time `json:"created_at,omitzero"`
	External          bool      `json:"external"` // as Review.External
}

// ReviewBody is a reviewer's latest review with its text.
type ReviewBody struct {
	Author            string    `json:"author"`
	AuthorAssociation string    `json:"author_association,omitempty"`
	State             string    `json:"state"`
	SubmittedAt       time.Time `json:"submitted_at,omitzero"`
	Body              string    `json:"body"`
	External          bool      `json:"external"` // as Review.External
}

// PullDetails is the answer for a pull request's details: the pull request (fetched again
// with them), its details, the viewer and the rate limit.
type PullDetails struct {
	Pull    Pull
	Details Details
	Viewer  Viewer
	Rate    Rate
}

// Viewer is the account of the token.
type Viewer struct {
	ID    string
	Login string
}

// Rate is what an answer said of the points left (zero when it said nothing).
type Rate struct {
	Remaining int
	Cost      int
	ResetAt   time.Time
	Known     bool
}

// Page is one page of pull requests (of a repository, or of a search), with the viewer and
// the rate limit the same answer gave. Dropped is how many came in a form asagao does not
// keep (a malformed id or repository).
type Page struct {
	Pulls     []Pull
	Dropped   int
	HasNext   bool
	EndCursor string
	Viewer    Viewer
	Rate      Rate
}

// Nodes is the answer for pull requests asked by id: the ones GitHub gave, and the ids it
// gave nothing for (gone, or not to be seen with this token: NOT_FOUND, FORBIDDEN, null).
type Nodes struct {
	Pulls   []Pull
	Missing []string
	Dropped int
	Viewer  Viewer
	Rate    Rate
}

// Project is a GitHub Project (v2) as asagao keeps it (Issue #105): its definition, with
// the fields of the types asagao knows.
type Project struct {
	Spec      string // "owner/number" as asked (the owner lowercased)
	ID        string // the node id (without "gh:")
	Owner     string // the owner's login as GitHub gave it
	OwnerKind string // user or org
	Number    int
	Title     string // at most 256 characters
	Closed    bool
	UpdatedAt time.Time
	Fields    []ProjectField
	// CanUpdate is viewerCanUpdate: the viewer may change the project's items (Issue #106).
	CanUpdate bool
}

// The kinds of a project's owner.
const (
	OwnerUser = "user"
	OwnerOrg  = "org"
)

// ProjectField is a field of a project of a type asagao keeps.
type ProjectField struct {
	ID         string        `json:"id"`
	Name       string        `json:"name"`
	Type       string        `json:"type"` // single_select, iteration, date, number, text
	Options    []FieldOption `json:"options,omitempty"`
	Iterations []Iteration   `json:"iterations,omitempty"`
}

// The types of the fields kept.
const (
	FieldSingleSelect = "single_select"
	FieldIteration    = "iteration"
	FieldDate         = "date"
	FieldNumber       = "number"
	FieldText         = "text"
)

// FieldOption is a choice of a single select field; Color is GitHub's (GRAY, BLUE, …) or "".
type FieldOption struct {
	ID    string `json:"id"`
	Name  string `json:"name"`
	Color string `json:"color,omitempty"`
}

// Iteration is an iteration of an iteration field: from Start (YYYY-MM-DD) for Days days.
type Iteration struct {
	ID        string `json:"id"`
	Title     string `json:"title"`
	Start     string `json:"start"`
	Days      int    `json:"days"`
	Completed bool   `json:"completed,omitempty"`
}

// The reasons a project is not fetched (ProjectsAnswer.Missing).
const (
	MissingNotFound = "not_found" // no such project, or not visible to this token
	MissingSSO      = "sso"       // the organization's SAML SSO has not authorized the token
	MissingScope    = "scope"     // the token may not read projects (read:project)
)

// ProjectsAnswer is the answer for the projects of the settings: those GitHub gave, and
// the reason of each one it did not (by spec).
type ProjectsAnswer struct {
	Projects []Project
	Missing  map[string]string
	Viewer   Viewer
	Rate     Rate
}

// ProjectItem is an item of a project: an issue, a pull request or a draft issue, with its
// content and its field values (checked for their form, not yet against the fields).
type ProjectItem struct {
	ID                string // the item's node id
	Type              string // issue, pull, draft
	ContentID         string // the content's node id
	Repo              string // owner/name ("" for a draft)
	Number            int
	Title             string
	State             string // issue: open, closed; pull: draft, open, merged, closed; draft: ""
	StateReason       string // completed, not_planned, duplicate or ""
	Author            string
	AuthorAssociation string
	Assignees         []string
	Labels            []Label
	Values            map[string]FieldValue // by the field's node id
	UpdatedAt         time.Time
	ContentUpdatedAt  time.Time
}

// The types of an item.
const (
	ItemIssue = "issue"
	ItemPull  = "pull"
	ItemDraft = "draft"
)

// Label is a label of an issue or a pull request.
type Label struct {
	Name  string `json:"name"`
	Color string `json:"color,omitempty"`
}

// FieldValue is an item's value of a field: one of its members is set.
type FieldValue struct {
	Option    string   `json:"option,omitempty"`
	Iteration string   `json:"iteration,omitempty"`
	Date      string   `json:"date,omitempty"`
	Number    *float64 `json:"number,omitempty"`
	Text      string   `json:"text,omitempty"`
}

// ItemPage is one page of a project's items. Hidden is how many are not to be seen with
// this token (REDACTED, or their content null); Dropped how many came in a form asagao
// does not keep. Archived items are skipped, counted nowhere.
type ItemPage struct {
	Items     []ProjectItem
	Hidden    int
	Dropped   int
	HasNext   bool
	EndCursor string
	Viewer    Viewer
	Rate      Rate
}

// ItemDetails are an item's details (Issue #105, design 2 章「詳細」): its content's body,
// its newest comments, and for an issue the pull requests that close it. Omitted is how
// many comments were left out (older than the newest 30, or beyond 256 KiB).
type ItemDetails struct {
	Body          string       `json:"body"`
	Comments      []Comment    `json:"comments"`
	CommentsTotal int          `json:"comments_total"`
	LinkedPulls   []LinkedPull `json:"linked_pulls"`
	Omitted       int          `json:"omitted,omitempty"`
}

// LinkedPull is a pull request that closes an issue.
type LinkedPull struct {
	ID     string `json:"id"`
	Repo   string `json:"repo"`
	Number int    `json:"number"`
	Title  string `json:"title"`
	State  string `json:"state"`
}

// ItemDetailsAnswer is the answer for an item's details.
type ItemDetailsAnswer struct {
	Details ItemDetails
	Viewer  Viewer
	Rate    Rate
}

var (
	// ErrItemNotFound is an item GitHub does not show to this token (or no such one).
	ErrItemNotFound = errors.New("github: the project item was not found (or is not visible to this token)")
	// ErrUnauthorized is a 401: the token is wrong, expired or revoked.
	ErrUnauthorized = errors.New("github: the token was refused (401)")
	// ErrRepoNotFound is a repository GitHub does not show to this token.
	ErrRepoNotFound = errors.New("github: the repository was not found (or is not visible to this token)")
	// ErrPullNotFound is a pull request GitHub does not show to this token (or no such one).
	ErrPullNotFound = errors.New("github: the pull request was not found (or is not visible to this token)")
)

// RateLimitedError is GitHub asking to wait (a secondary rate limit: 403/429 with
// Retry-After or x-ratelimit-reset, or a RATE_LIMITED error): nothing more is asked until
// Until.
type RateLimitedError struct{ Until time.Time }

func (e *RateLimitedError) Error() string {
	return "github: rate limited until " + e.Until.Format(time.RFC3339)
}
