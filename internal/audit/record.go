package audit

import (
	"time"

	"github.com/amasok/asagao/internal/i18n"
)

// Version is the form of the line ("v"). Adding fields keeps it; changing what one means
// raises it.
const Version = 1

// The kinds of line (event, design.md 2).
const (
	EventQueued  = "queued"
	EventResult  = "result"
	EventRefused = "refused"
)

// The results of a result line.
const (
	ResultSent      = "sent"
	ResultConflict  = "conflict"
	ResultFailed    = "failed"
	ResultDiscarded = "discarded"
)

// ToolUnknown is the tool of a write whose context carries no Who.
const ToolUnknown = "unknown"

// ToolPush is the tool of the result lines of a push (design-record.md 2.2), whichever
// entry point pushed.
const ToolPush = "push"

// ToolResolveOutbox is the tool of the lines of an outbox entry the user resolved, when
// the entry point says no tool of its own (the TUI's outbox view).
const ToolResolveOutbox = "resolve_outbox"

// EventApproved and ToolApprove are the line of an approval asagao web approved with a
// passkey (Issue #247, design.md 2.3): by web, tool approve, the approval's ID, the
// passkey's id (its first 8 hex digits) and the challenge's SHA-256 it signed. It is a
// record only: the send does not read it.
const (
	EventApproved = "approved"
	ToolApprove   = "approve"
)

// Codes of reason (design.md 2.5, design-record.md 2.2, 2.3): why an entry failed or was
// discarded, and why a tool refused a write.
const (
	ReasonSuperseded    = "superseded"
	ReasonRequeued      = "requeued"
	ReasonGone          = "gone"
	ReasonRejected      = "rejected"
	ReasonAmbiguous     = "ambiguous"
	ReasonBeforeChanged = "before_changed"
	ReasonWithdrawn     = "withdrawn"
	ReasonInboxReadOnly = "inbox_read_only"
	ReasonUserDiscarded = "user_discarded"
	ReasonReset         = "reset"
	// ReasonBatchAbandoned: an entry of a batch taken back, as one of its writes was
	// refused or it was left being built (Issue #294, design-batch.md 3 章).
	ReasonBatchAbandoned = "batch_abandoned"

	ReasonInvalidArgument = "invalid_argument"
	ReasonTooLarge        = "too_large"
	ReasonNotFound        = "not_found"
	ReasonAgentSendOff    = "agent_send_off"
	ReasonConfirmMismatch = "confirm_mismatch"
	ReasonPlan            = "plan"
	ReasonOffline         = "offline"
	ReasonNotAllowed      = "not_allowed"     // asagao mcp --allow-write does not allow it (Issue #188)
	ReasonPullOnly        = "pull_only"       // asagao mcp --pull-only sends nothing (Issue #272)
	ReasonToolNotListed   = "tool_not_listed" // asagao mcp --tools does not list it (Issue #314)
	ReasonOther           = "other"
)

// Record is one line before it is written (design.md 2.5). Log fills the version, the
// time and the process, and By, Tool and Call from the context when they are empty; every
// string is bounded (design.md 3, 4), escaped (design-file.md 6.2) and, in Reason, freed
// of secrets (6.3) when the line is made.
type Record struct {
	Event  string
	Result string
	By     string
	Tool   string
	Place  string
	Call   string
	// Attempts is the outbox's count of sends (result).
	Attempts int
	// Op and QueuedAt are the outbox entry's number and when it was first queued: the two
	// tell one entry (numbers start again after a reset).
	Op       int64
	QueuedAt time.Time
	// Cancels: the write removed the queued entry Op instead of adding one
	// (design-record.md 2.1).
	Cancels bool
	// PrevOp is the number the entry had before it was queued again (requeue).
	PrevOp  int64
	Target  *Target
	Changes []Field
	Item    *Item
	Reason  *Reason
	Note    string
	// Verified: the push found the entry already sent, and completed it (design-record.md
	// 2.2).
	Verified bool
	// Approval, Passkey and Challenge are an approved line's (EventApproved): the
	// approval's ID, the passkey's id (8 hex digits) and the challenge (hex).
	Approval  string
	Passkey   string
	Challenge string
}

// Target is what was written.
type Target struct {
	Kind string `json:"kind,omitempty"`
	GID  string `json:"gid,omitempty"`
	// LocalGID is the gid it had when queued (local:...), when it was sent under Asana's.
	LocalGID string `json:"local_gid,omitempty"`
	Name     string `json:"name,omitempty"`
}

// Item is what a write of a relation (a tag, a follower, a project, a dependency) added
// or removed (design-record.md 2.4).
type Item struct {
	GID  string `json:"gid,omitempty"`
	Name string `json:"name,omitempty"`
}

// Reason is why a write failed, was discarded or refused. Message is in English, whatever
// the language shown (design.md 8.6).
type Reason struct {
	Code    string `json:"code"`
	Message string `json:"message,omitempty"`
}

// ReasonOf is a Reason of code with err written in English.
func ReasonOf(code string, err error) *Reason {
	r := &Reason{Code: code}
	if err != nil {
		r.Message = i18n.Message(i18n.En, err)
	}
	return r
}

// Field is one field of a write, before and after (design-record.md 2.4): its name is the
// outbox payload's (name, due_on, notes, custom_fields.<gid>, ...). A write that makes
// something has no before, one that removes something no after. Long is long text (a
// description, a comment, a text custom field's value; design.md 3): it is written as
// [audit] text says. notes, html_notes, text, html_text and body are long text without
// it, and name and title are names (cut at MaxName characters).
type Field struct {
	Name      string
	Before    any
	After     any
	HasBefore bool
	HasAfter  bool
	Long      bool
}

// Changed is a field changed from before to after.
func Changed(name string, before, after any) Field {
	return Field{Name: name, Before: before, After: after, HasBefore: true, HasAfter: true}
}

// Created is a field of something made: no before.
func Created(name string, after any) Field {
	return Field{Name: name, After: after, HasAfter: true}
}

// Removed is a field of something removed: no after.
func Removed(name string, before any) Field {
	return Field{Name: name, Before: before, HasBefore: true}
}

// AsLong returns f marked as long text.
func (f Field) AsLong() Field {
	f.Long = true
	return f
}
