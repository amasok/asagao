package readmodel

import (
	"encoding/json"
	"strings"

	"github.com/amasok/asagao/internal/i18n"
)

// SendTargetOnGitHub reports whether the target of a desk task's send (its JSON, as the
// 'sent' row keeps it) is GitHub's: a task maybe sent there is looked for there.
func SendTargetOnGitHub(raw string) bool {
	var t struct {
		Project string `json:"project"`
	}
	return json.Unmarshal([]byte(raw), &t) == nil && strings.HasPrefix(t.Project, "gh:")
}

// DeskMaybeError is the refusal of sending row (maybe sent before) as it is asked:
// ErrDeskMaybeOnGitHub when it may be on GitHub, else ErrDeskMaybeInAsana.
func DeskMaybeError(row DeskTaskRow) error {
	if SendTargetOnGitHub(row.SendTarget) {
		return ErrDeskMaybeOnGitHub
	}
	return ErrDeskMaybeInAsana
}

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
	// Check, when set, is called in the store's transaction with what the send sends, before
	// anything is written (not for a task sent before, which sends nothing): an error refuses
	// the send (nothing is queued). A send an agent
	// confirmed with a dry run is let through only while it sends what the dry run showed.
	Check func(plan GitHubSendPlan) error
}

// GitHubSendPlan is what a send to GitHub sends, read as the send reads it (the dry run
// shows it; GitHubSend.Check sees it): the task, its subtasks in the order of the checklist,
// the comments that stay on the desk. Already: the task was sent before (the send gives
// that send back, sending nothing).
type GitHubSendPlan struct {
	Root     DeskTaskRow
	Subtasks []DeskSubtask
	Comments []DeskCommentRow
	Already  bool
	// Pulls is how many pull requests are shown linked to the task and its subtasks (each
	// once): a send to GitHub does not carry them (the dry run only; Issue #263).
	Pulls int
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
var ErrDeskMaybeOnGitHub = i18n.Errorf(tDeskMaybeOnGitHub)

// ErrGitHubProjectNotKept refuses a send to a project not kept in the cache.
var ErrGitHubProjectNotKept = i18n.Errorf(tGitHubProjectNotKept)
