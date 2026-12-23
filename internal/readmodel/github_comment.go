package readmodel

import "github.com/amasok/asagao/internal/i18n"

// GitHubCommentTarget is the issue or the pull request a comment on a project's item goes
// to (Issue #327), all of it by the cache.
type GitHubCommentTarget struct {
	Item    string // "gh:PVTI_…"
	Content string // its issue or pull request, "gh:I_…" or "gh:PR_…"
	Type    string // issue or pull (github/model's)
	Repo    string // "owner/name"
	Number  int
	Title   string
}

// GitHubCommentWrite is a comment to queue on Item, an item of a project of Specs.
type GitHubCommentWrite struct {
	Item  string
	Specs []string // the projects of the settings ("owner/number")
	By    string   // who asked (tui, cli, cli:agent, mcp:<name>), set by the entry point
	// Build makes the body sent to t, ending with the marker of the random part given; an
	// error queues nothing. It runs in the transaction that queues it: what it checks (what a
	// dry run showed) is what is queued.
	Build func(t GitHubCommentTarget, marker string) (string, error)
}

// GitHubCommentQueued is a comment queued: its entry, and where it goes.
type GitHubCommentQueued struct {
	ID     int64
	Target GitHubCommentTarget
}

var (
	tGitHubDraftComment = i18n.New("下書きにはコメントを書けません。Issue にすると書けます",
		"a draft cannot be commented on; make it an issue first")
	tGitHubNotMadeYet = i18n.New("まだ GitHub に送っている途中です。送り終わってから書いてください",
		"it is still being sent to GitHub; comment once it is there")
)

// The refusals of a comment on an item.
var (
	ErrGitHubDraftComment = i18n.Errorf(tGitHubDraftComment)
	ErrGitHubNotMadeYet   = i18n.Errorf(tGitHubNotMadeYet)
)
