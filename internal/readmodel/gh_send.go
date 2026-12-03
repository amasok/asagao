package readmodel

import "errors"

// Sending a desk task to GitHub (Issue #106 段 3, design 8 章).

// GitHubSend is a desk task to send to GitHub (store.QueueGitHubSend): made as a draft of
// Project ("gh:PVT_…"), or with Repo ("owner/name") as an issue of it added to Project, with
// the fields Fields set on it once made (Item is set by the store: the placeholder).
// Build makes the title and the body from the task and its subtasks not sent (in the
// order of the desk, each with its depth under the task), ending with the marker's
// random part marker; it is called in the store's transaction.
type GitHubSend struct {
	TaskGID string
	Project string
	Repo    string
	Viewer  string
	By      string
	Fields  []GitHubFieldWrite
	// Due is the project's due date field, set to the task's due date when it has one.
	Due   *GitHubFieldWrite
	Build func(root DeskTaskRow, subs []DeskSubtask, marker string) (title, body string, err error)
}

// DeskSubtask is a subtask of a desk task sent to GitHub (a line of its checklist).
type DeskSubtask struct {
	DeskTaskRow
	Depth int // 0 for a subtask of the task, 1 for a subtask of one, …
}

// GitHubSendTarget is where a desk task was sent to GitHub, kept with its send (item_links'
// target): the project, the repository (an issue), the marker its body ended with, and
// GitHub's time when it was first sent. A send that came back without knowing (maybe) is
// looked for by them when it is sent again.
type GitHubSendTarget struct {
	Project  string `json:"project"`
	Repo     string `json:"repo,omitempty"`
	Marker   string `json:"marker"`
	ServerAt string `json:"server_at,omitempty"`
}

// ErrDeskMaybeOnGitHub refuses to send elsewhere a desk task that may be on GitHub already
// (an earlier send came back without knowing whether GitHub made it): it is looked for by
// sending it to the same project (and repository) again.
var ErrDeskMaybeOnGitHub = errors.New("GitHub にできているかもしれません。前と同じ Project (と リポジトリ) に送り直すと、GitHub を探して確かめます")

// ErrGitHubProjectNotKept refuses a send to a project not kept in the cache.
var ErrGitHubProjectNotKept = errors.New("GitHub と一度同期してから送ってください")
