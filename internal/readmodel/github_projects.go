package readmodel

import (
	ghmodel "github.com/amasok/asagao/internal/github/model"
)

// GitHubProjectsSave is what one GitHub sync fetched of the Projects (v2) (Issue #105,
// design 3・4 章), written with the rest of the sync in its transaction.
type GitHubProjectsSave struct {
	// Specs are the projects of the settings now ("owner/number", the owner lowercased):
	// the rows of the others, and their items, go.
	Specs    []string
	Projects []GitHubProjectWrite
	// ForgetPasses starts every project's round of items again (asagao sync --full).
	ForgetPasses bool
}

// GitHubProjectWrite is what the sync did of one project.
type GitHubProjectWrite struct {
	Spec string
	// Missing is why GitHub did not give the project (ghmodel.Missing*): only that is
	// written, the rows kept stay.
	Missing string
	// Project is its definition fetched (nil: not fetched by this sync).
	Project *ghmodel.Project
	// Round says items were fetched: Items, in the round Pass (begun when the project's
	// updated_at was PassMark), up to Cursor (the next page; "" with Complete).
	Round    bool
	Items    []GitHubItemWrite
	Pass     string
	PassMark string
	Cursor   string
	// NewPass: the round began with this sync (Hidden counts afresh); Complete: it ended
	// (the items of other rounds go).
	NewPass  bool
	Complete bool
	Hidden   int // items not to be seen with this token, among those of this sync
}

// GitHubItemWrite is an item fetched, at its place in the project's round.
type GitHubItemWrite struct {
	Item     ghmodel.ProjectItem
	Position int
}

// GitHubProjectState is a project's round of items as kept: Seen is how many items the
// round Pass has fetched so far.
type GitHubProjectState struct {
	Spec       string
	ID         string // "gh:" + node id ("" when never fetched)
	Pass       string
	PassMark   string
	Cursor     string
	CompleteAt string
	Seen       int
}
