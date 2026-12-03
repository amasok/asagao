package readmodel

import "errors"

// GitHubFieldWrite is a change of an item's field to queue (Issue #106, design 3 章): the
// item's field Field (a node id) of type Type set to Value (as the outbox keeps it: an
// option's or iteration's node id, a date, a float64, a text; nil clears it).
type GitHubFieldWrite struct {
	Item      string // "gh:PVTI_…"
	Project   string // "gh:PVT_…", the item's project
	Field     string
	FieldName string
	Type      string
	Value     any
	Display   string // the value as shown (the option's name, …)
	ItemName  string
	By        string // who asked (tui, cli:agent, mcp:<name>), set by the entry point
	Viewer    string // the GitHub account the change is for (its node id)
}

// GitHubFieldQueued says what queueing a GitHubFieldWrite did: the entry queued or changed
// (ID), or none because the value is the one GitHub has (Cancelled: an entry queued before
// was dropped; Unchanged: nothing was queued).
type GitHubFieldQueued struct {
	ID        int64 `json:"id,omitempty"`
	Cancelled bool  `json:"cancelled,omitempty"`
	Unchanged bool  `json:"unchanged,omitempty"`
	// What was asked, as shown (set by the use case): the item (its repository's name and
	// number, or a draft's title: Draft), the field's name, the value ("" cleared).
	Repo   string `json:"-"`
	Number int    `json:"-"`
	Draft  string `json:"-"`
	Field  string `json:"-"`
	Value  string `json:"-"`
}

// ErrGitHubItemGone is an item no longer kept in the project said (deleted, moved, or
// GitHub's cache emptied meanwhile).
var ErrGitHubItemGone = errors.New("the item is no longer in the project (sync, then try again)")
