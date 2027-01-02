package readmodel

import (
	"slices"
	"strings"

	"github.com/amasok/asagao/internal/domain/outbox"
	"github.com/amasok/asagao/internal/i18n"
)

// Discard is a local change dropped because its target was deleted in Asana, or because
// the user reset the local data (IsReset).
type Discard struct {
	ID       int64       `json:"id"`
	Kind     outbox.Kind `json:"kind"`
	TaskGID  string      `json:"task_gid,omitempty"`
	TaskName string      `json:"task_name,omitempty"`
	Summary  string      `json:"summary"` // what the change was, e.g. 「名前を「…」に変更」
	// Reason is why it was dropped: "reset" (DiscardReasonReset) for an unsent change
	// deleted by a reset, or else a message saying what Asana answered (e.g. that the task
	// was deleted there). The JSON output of the CLI and the MCP tools carries it as is.
	Reason      string `json:"reason,omitempty"`
	DiscardedAt string `json:"discarded_at"`
	// Payload is the dropped change as it was queued (e.g. the full comment text, the new
	// notes, the path of the attachment's local copy, which is kept), to recover it.
	Payload map[string]any `json:"payload,omitempty"`
	// Place is "github" for a change that was to go to GitHub (Issue #106), "" for Asana's.
	Place string `json:"place,omitempty"`
	// BeforeChanged is set, by the push that dropped it, for a custom field change written
	// with a confirm token whose value in Asana was no longer the one confirmed (Issue
	// #165). It is not stored: PendingDiscards leaves it false.
	BeforeChanged bool `json:"-"`
}

// DiscardReasonReset is the Reason of an unsent change deleted by a reset (which the user
// confirmed). It is stored in discarded_changes.reason, so it must not change; it is a
// code, not text to show, so that rewording the display does not lose it (Issue #82; the
// store's migration turned the Japanese text recorded before into it).
const DiscardReasonReset = "reset"

// DiscardReasonResetReturned is the Reason of a send of a local-only task (Issue #99)
// deleted by a reset: the task went back to the desk, it is not lost. It is a reset too
// (IsReset).
const DiscardReasonResetReturned = "reset_returned"

// DiscardReasonRejected is the Reason of a send of a local-only task that Asana refused
// (a 4xx other than 404) and never made: the task went back to the desk (Issue #99).
const DiscardReasonRejected = "rejected"

// DiscardReasonCancelled is the Reason of a send of a local-only task that was cancelled
// before it was made in Asana: the task went back to the desk, with what was made under it
// meanwhile (Issue #480).
const DiscardReasonCancelled = "cancelled"

// The Reasons of GitHub's changes not sent when GitHub's cache was emptied (Issue #106):
// a logout, or a sync finding another account behind the login.
const (
	DiscardReasonGitHubLoggedOut      = "github_logged_out"
	DiscardReasonGitHubAccountChanged = "github_account_changed"
)

// IsReset reports whether d was an unsent change deleted by a reset, rather than a change
// to something deleted in Asana.
func (d Discard) IsReset() bool {
	return d.Reason == DiscardReasonReset || d.Reason == DiscardReasonResetReturned
}

// DiscardReasonBeforeChanged starts, in l (the language it is stored in), the Reason of a
// custom field change written with a confirm token and dropped because Asana's value was
// no longer the one confirmed (Issue #165); the rest says which field and what Asana has.
func DiscardReasonBeforeChanged(l i18n.Lang) string { return tBeforeChanged.In(l) }

// ConfirmedBeforeChanged reports whether d was a confirmed custom field change dropped
// because Asana's value changed after it was confirmed (also when read back from the
// store, which does not keep BeforeChanged: the reason may be in either language).
func (d Discard) ConfirmedBeforeChanged() bool {
	if d.BeforeChanged {
		return true
	}
	if d.Kind != outbox.KindSetCustomField {
		return false
	}
	return strings.HasPrefix(d.Reason, DiscardReasonBeforeChanged(i18n.Ja)) ||
		strings.HasPrefix(d.Reason, DiscardReasonBeforeChanged(i18n.En))
}

// ReturnedToDesk reports whether d was a send of a local-only task that went back to the
// desk when it was dropped (reset, refused by Asana, or cancelled).
func (d Discard) ReturnedToDesk() bool {
	return d.Reason == DiscardReasonResetReturned || d.Reason == DiscardReasonRejected || d.Reason == DiscardReasonCancelled
}

// DiscardReasonDeletedInAsana is, in l (the language it is stored in), the Reason of a
// change dropped because what it changes was deleted in Asana; cause is what Asana
// answered.
func DiscardReasonDeletedInAsana(l i18n.Lang, cause string) string {
	return tDeletedInAsana.F(l, cause)
}

// DeletedInAsana reports whether d was dropped because what it changes was deleted in
// Asana (its reason is DiscardReasonDeletedInAsana's, in either language).
func (d Discard) DeletedInAsana() bool { return d.reasonIs(tDeletedInAsana) }

// DiscardReasonParentNotMade is, in l (the language it is stored in), the Reason of a move
// under a local-only task, or under one in it, that Asana refused to make: the moved task
// went back to where it was. parent is the name of the task it was moved under.
func DiscardReasonParentNotMade(l i18n.Lang, parent string) string {
	return tParentNotMade.F(l, parent)
}

// DiscardReasonMovedNotMade is, in l (the language it is stored in), the Reason of a move
// of a task made under a local-only task that Asana refused to make: it went back to the
// desk where it was made (Issue #472). task is its name.
func DiscardReasonMovedNotMade(l i18n.Lang, task string) string { return tMovedNotMade.F(l, task) }

// DiscardReasonNotKept is, in l (the language it is stored in), the Reason of something on
// a task that Asana refused to make and that went back to the desk, which cannot hold it
// (an attachment, a tag, another person as its assignee; Issue #472). task is its name.
func DiscardReasonNotKept(l i18n.Lang, task string) string { return tNotKept.F(l, task) }

// DiscardReasonParentCancelled, DiscardReasonMovedCancelled and DiscardReasonNotKeptCancelled
// are DiscardReasonParentNotMade, DiscardReasonMovedNotMade and DiscardReasonNotKept when
// the send was cancelled, not refused (Issue #480).
func DiscardReasonParentCancelled(l i18n.Lang, parent string) string {
	return tParentCancelled.F(l, parent)
}

func DiscardReasonMovedCancelled(l i18n.Lang, task string) string { return tMovedCancelled.F(l, task) }

func DiscardReasonNotKeptCancelled(l i18n.Lang, task string) string {
	return tNotKeptCancelled.F(l, task)
}

// NotKept reports whether d is something the desk could not hold of a task that went back
// to it (DiscardReasonNotKept, DiscardReasonNotKeptCancelled): the user adds it again, if
// it is needed.
func (d Discard) NotKept() bool { return d.reasonIs(tNotKept) || d.reasonIs(tNotKeptCancelled) }

// CancelPreview is what cancelling a change not sent would do (the store's PreviewCancel).
type CancelPreview struct {
	// Discards are what it would record: what goes back to the desk with a send.
	Discards []Discard
	// Gone: a change cancelled before it, of those asked about together, takes it along.
	Gone bool
	// Err is why it would be refused.
	Err error
}

// Fate is what becomes of a change when the send of a local-only task is cancelled.
type Fate int

const (
	FateGone     Fate = iota // it is dropped
	FateReturned             // it goes back to the desk, with its task
	FateNotKept              // its task goes back; the desk cannot hold (all of) it
)

// FateOf is what became of a change of kind to task g, when what was cancelled recorded ds.
func FateOf(ds []Discard, kind outbox.Kind, g string) Fate {
	fate := FateGone
	for _, d := range ds {
		switch {
		case d.TaskGID != g:
		case d.NotKept() && d.Kind == kind:
			return FateNotKept
		case d.Reason == DiscardReasonCancelled && kind != outbox.KindSetParent: // (a move is undone)
			fate = FateReturned
		}
	}
	return fate
}

// reasonIs reports whether d's reason is t's (with one %s, after its words), in either
// language.
func (d Discard) reasonIs(t i18n.Text) bool {
	for _, l := range []i18n.Lang{i18n.Ja, i18n.En} {
		prefix, _, _ := strings.Cut(t.In(l), "%s")
		if strings.HasPrefix(d.Reason, prefix) {
			return true
		}
	}
	return false
}

// withdrawnFields are the fields a withdrawal takes out of a task's or project's update
// (store's WithdrawStartOn, RecordStartOnIgnored, WithdrawMilestone, WithdrawCustomType):
// a start date, or the kind of task and its custom type and status.
var withdrawnFields = [][]string{
	{"start_on"},
	{"resource_subtype", "custom_type", "custom_type_status_option"},
}

// takenBackWhole reports whether a withdrawal of d leaves nothing of it. (A move under a
// task that is gone from Asana is not withdrawn: it is told with what was deleted there.)
func (d Discard) takenBackWhole() bool {
	return d.Kind == outbox.KindDeleteTask || d.Kind == outbox.KindSetParent &&
		slices.ContainsFunc([]i18n.Text{tParentNotMade, tMovedNotMade, tParentCancelled, tMovedCancelled}, d.reasonIs)
}

// WithdrawnWhole is Withdrawn for a change of which nothing is sent: a delete, or a move
// under another task.
func (d Discard) WithdrawnWhole() bool { return d.takenBackWhole() && d.Withdrawn() }

// Withdrawn reports whether d is a part of a change to Asana that was taken out of it,
// not sent or not kept by Asana, with its reason (a start date the plan or the due date
// does not allow, a change into a milestone that would drop the start date, a custom
// type Asana did not take; Issue #285): what it changes was not deleted, and the reason
// says why. It is what a withdrawal records: an update_task or update_project with only
// a start date, or only the kind of task and its custom type, dropped with a reason that
// is not a code, nor the deletion in Asana. A delete_task so dropped is one too: a subtask
// moved out of the task went back under it (Issue #341). So is a set_parent
// dropped with DiscardReasonParentNotMade or DiscardReasonMovedNotMade, or theirs of a
// cancelled send. What the desk could not hold (NotKept) is not.
func (d Discard) Withdrawn() bool {
	if d.Place == outbox.PlaceGitHub || d.Reason == "" || len(d.Payload) == 0 {
		return false
	}
	if d.Kind != outbox.KindUpdateTask && d.Kind != outbox.KindUpdateProject && !d.takenBackWhole() {
		return false
	}
	switch d.Reason {
	case DiscardReasonReset, DiscardReasonResetReturned, DiscardReasonRejected, DiscardReasonCancelled,
		DiscardReasonGitHubLoggedOut, DiscardReasonGitHubAccountChanged:
		return false
	}
	if d.DeletedInAsana() || d.NotKept() {
		return false
	}
	if d.takenBackWhole() {
		return true
	}
	for _, fields := range withdrawnFields {
		only := true
		for k := range d.Payload {
			if !slices.Contains(fields, k) {
				only = false
				break
			}
		}
		if only {
			return true
		}
	}
	return false
}
