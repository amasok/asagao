package tui

// The marks the screens put before or after things, in one place, so that docs/tui.md's
// list of them can be checked against what is drawn (design.md 8 章). A mark never stands
// for two things: ⌂ is "local-only, never sent", ↑ "not sent yet, will be".
const (
	markLocal     = "⌂" // local-only (desk): kept on this computer, never sent to Asana
	markGitHub    = "◇" // a Project of GitHub and its items (Issue #105): only read, never written
	markSending   = "⇡" // a local-only task being sent to Asana (until the sync creates it)
	markPending   = "↑" // a change not sent to Asana yet (the outbox)
	markAwaiting  = "⏳" // an agent's change awaiting the user's approval (approval.go)
	markReply     = "?" // a local conversation awaiting the user's reply: its last comment is an agent's (Issue #282)
	markConflict  = "⚠" // a change Asana has a newer version of
	markFailed    = "✗" // a change Asana refused
	markUnfetched = "◌" // a project whose tasks are not cached yet (lazy.go)
	markMyTasks   = "★" // My Tasks, and the favorites' heading
	markInbox     = "✉" // the inbox
	markRecent    = "◷" // recent changes (when the inbox cannot be shown)
	markDot       = "●" // an Asana color, an unread notification, a marked task, synced
	markOpen      = "☐" // an incomplete task
	markDone      = "☑" // a completed task
	markSubtasks  = "↳" // how many subtasks a task has (folded)
	markExpanded  = "▾" // how many subtasks a task has (shown under it)
	markFolded    = "▸" // a group (section) folded in the list, with its count
	markChild     = "└" // a subtask opened under its task in the list
	markParent    = "⊂" // the parent of a subtask listed on its own (My Tasks, search)
	markLink      = "⇢" // an Asana task listed in a local project by reference (Issue #313)
	markMoving    = "↕" // the task being moved up and down (Issue #330)
	markMilestone = "◆" // a milestone (also the timeline's)
	markLike      = "♥" // how many liked a task (the detail)
	markNoLike    = "♡" // no one liked it yet
	markSyncing   = "⟳" // syncing (the header)
	markOffline   = "○" // not reaching Asana (the header, with why)
	markWatch     = "◉" // an agent that watches (askwatch.go; Issue #361)
	// markPull begins the mark of a task's pull requests (pullreq.BadgeOf: "[PR 要修正 2]").
	markPull = "[PR"
)

// marks lists every mark above (for the check against docs/tui.md).
var marks = []string{markLocal, markGitHub, markSending, markPending, markAwaiting, markReply, markConflict, markFailed, markUnfetched, markMyTasks,
	markInbox, markRecent, markDot, markOpen, markDone, markSubtasks, markExpanded, markFolded, markChild, markParent, markLink,
	markMoving, markMilestone, markLike, markNoLike, markSyncing, markOffline, markWatch, markPull}
