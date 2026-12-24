package readmodel

import "github.com/amasok/asagao/internal/domain/approval"

// ApprovalItem is one approval of the agents' writes as a list shows it (Issue #246,
// design-read.md 2 章, the TUI's list of design-tui.md 2 章).
type ApprovalItem struct {
	Tool        string `json:"tool"`
	Scope       string `json:"scope"`
	ID          string `json:"id"`
	Kind        string `json:"kind"`
	Summary     string `json:"summary"`
	Fingerprint string `json:"fingerprint"`
	CreatedBy   string `json:"created_by"`
	// Lane is the lane the agent gave when it asked (Issue #303: "" for none, always in
	// the JSON): only a label to filter by, never checked, never who asked.
	Lane      string         `json:"lane"`
	CreatedAt string         `json:"created_at"`
	State     approval.State `json:"state"`
	// ScopeName is the name of the workspace Scope is in the cache ("" when it is not).
	ScopeName string `json:"scope_name,omitempty"`
	// Reason is why it is held or failed, or why a delete of one being sent waits (Issue
	// #341); "" in the other states.
	Reason string `json:"reason,omitempty"`
	// WebPath is its page in asagao web (/a/<ID>, #247) while the web may approve it
	// (awaiting approval, held, failed); "" in the other states.
	WebPath string `json:"web_path,omitempty"`
	// Mismatch: what was read back after it was sent differs from what was approved.
	Mismatch bool `json:"mismatch,omitempty"`
	// Ops is how many entries it has; HasRationale whether its batch gave a reason (the
	// reason itself is never in a list); Edited whether a person changed it before
	// approving it (Issue #294, design-edit.md 5 章).
	Ops          int  `json:"ops"`
	HasRationale bool `json:"has_rationale"`
	Edited       bool `json:"edited"`
	// Sealed: its call ended (one not sealed is still being written: not shown for approving).
	Sealed bool `json:"-"`
	// SentOps is how many of its entries were sent (a failed one shows "送った n/m", Issue
	// #294 design-batch.md 7 章).
	SentOps int `json:"-"`
	// What the TUI's list shows of it (Issue #326, board 6-1): the name Asana has of what
	// its first entry changes (never one an agent's change awaiting approval gives it; ""
	// when it is not cached), how many other things it changes, the project of the first and
	// how many fields it changes. Only for those not ended.
	Target string `json:"-"`
	Others int    `json:"-"`
	Where  string `json:"-"`
	Places int    `json:"-"`
}

// Choosable reports whether it may be shown to approve or discard (approval.Choosable).
func (it ApprovalItem) Choosable() bool { return approval.Choosable(it.State, it.Sealed) }

// ApprovalTool is ApprovalItem.Tool of asagao's approvals.
const ApprovalTool = "asagao"

// AwaitingField is a field of a task an entry awaiting approval changes (design-tui.md 1・6
// 章): the approval, and the field's value in Asana the entry was queued over (its base),
// which a human edit of the field starts from.
type AwaitingField struct {
	ApprovalID string
	Base       any
	// Display is a custom field's base as text ("" for the task's own fields).
	Display string
}

// AwaitingKey is the key of AwaitingFields for custom field gid (the task's own fields are
// keyed by their update_task name: name, notes, due_on, …).
func AwaitingKey(customFieldGID string) string { return "custom_field:" + customFieldGID }
