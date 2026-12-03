package model

import "time"

// Sending desk tasks to GitHub (Issue #106 段 3, design 8 章).

// Made is what a create made: its node id (a draft's project item, an issue), an issue's
// number, and GitHub's time of the answer (zero when it gave none).
type Made struct {
	ID     string
	Number int
	Date   time.Time
}

// Repo is a repository as an issue is made in it.
type Repo struct {
	ID            string
	IssuesEnabled bool
	Date          time.Time
}

// Found is something made by a send, found again by its marker: a draft's project item, or
// an issue (with its number), and when GitHub made it.
type Found struct {
	ID        string
	Number    int
	CreatedAt time.Time
}

// FoundPage is one page of a look for a send's marker: what bore it, the cursor to go on
// from (More: there is more to look at), how many were looked at, the oldest creation time
// on the page (zero for none) and GitHub's time of the answer.
type FoundPage struct {
	Found  []Found
	Cursor string
	More   bool
	Seen   int
	Oldest time.Time
	Date   time.Time
}
