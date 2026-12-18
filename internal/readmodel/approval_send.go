package readmodel

import (
	"strconv"
	"time"

	"github.com/amasok/asagao/internal/domain/approval"
	"github.com/amasok/asagao/internal/domain/outbox"
)

// ApprovalRecord is an approval of the agents' writes as approving and sending it read it
// (Issue #246, design.md 4 章, design-send.md 1.1).
type ApprovalRecord struct {
	ID          string
	State       string
	Account     string
	Fingerprint string
	ApprovedBy  string
	ApprovedAt  time.Time
	OpCount     int
	SealedAt    string
	CreatedBy   string
	CreatedAt   string
	Kind        string
	Summary     string
	Reason      string
	Scope       string
	// Building is whether it is a batch's being built or that failed to be
	// (approval.BuildBuilding, BuildFailed: never approved), or built (BuildDone).
	Building int
	// Rationale is the reason its batch gave ("" for none).
	Rationale string
	// EditedBy and EditedAt are who changed it last and when ("" while no one did); Edits
	// is what was changed, and which write of a batch made each entry.
	EditedBy, EditedAt string
	Edits              approval.Edits
	// Ops are its entries, in their order in it (with their copies and signatures).
	Ops []outbox.Op
}

// Checked is r as the check before sending reads it (approval.Check).
func (r ApprovalRecord) Checked() approval.Record {
	return approval.Record{ID: r.ID, State: r.State, Account: r.Account, Fingerprint: r.Fingerprint,
		ApprovedBy: r.ApprovedBy, ApprovedAt: r.ApprovedAt, OpCount: r.OpCount, Ops: r.Ops}
}

// ApprovalOutside is what is not of an approval but would go with some of its entries (a
// task they create, Issue #294 design-batch.md 3 章): an entry of the outbox (Kind
// "entry": another approval's, ApprovalID and Seq, or the user's, ApprovalID ""), or a
// local subtask (Kind "local_task") of a task the approval creates. Name is the cached
// name of its task ("" when there is none).
type ApprovalOutside struct {
	Kind       string `json:"kind"`
	GID        string `json:"gid"`
	Name       string `json:"name"`
	Op         string `json:"op,omitempty"`
	ApprovalID string `json:"approval_id,omitempty"`
	Seq        int    `json:"seq,omitempty"`
}

// Key tells o from another of what goes with an approval (the same thing named once).
func (o ApprovalOutside) Key() string {
	return o.Kind + "\x00" + o.GID + "\x00" + o.ApprovalID + "\x00" + strconv.Itoa(o.Seq) + "\x00" + o.Op
}

// BatchTask is what a batch checks of a cached task before it writes (Issue #294): its
// workspace, type, parent and dates.
type BatchTask struct {
	GID, WorkspaceGID, Subtype, ParentGID, DueOn, StartOn string
}

// The kinds of ApprovalOutside.
const (
	OutsideEntry     = "entry"
	OutsideLocalTask = "local_task"
)

// ApproveRequest is what the user approved of one approval: its ID, the fingerprint the
// screen showed and the before of each entry (seq → values) it was made with, who
// (approval.ApprovedBy's value) and when, and how to sign (the key's Sign).
type ApproveRequest struct {
	ID          string
	Fingerprint string
	Before      map[int]map[string]any
	By          string
	At          time.Time
	Sign        func(msg []byte) (string, error)
}

// ApprovalResult is what was read back after an entry of an approval was sent.
type ApprovalResult struct {
	Seq      int            `json:"seq"`
	After    map[string]any `json:"after"`
	Readback map[string]any `json:"readback"` // nil: not read
	Mismatch bool           `json:"mismatch"`
}

// ApprovalEntry is one entry of an approval as the approval's screen shows it: the entry,
// the before it is approved with (read from Asana again, or the cache's), and whether
// that before was read from Asana (BeforeRead) or the cache's (no reader for its kind,
// or Asana could not be read: Unread says why).
type ApprovalEntry struct {
	Op         outbox.Op
	Before     map[string]any
	BeforeRead bool
	Unread     string
}

// ApprovalScreen is what the approval's screen shows of one approval (app.Approvals.
// Prepare): the approval, its entries, and the fingerprint they make with the before
// shown. Approving it gives these back (app.Shown).
type ApprovalScreen struct {
	Approval    ApprovalRecord
	Entries     []ApprovalEntry
	Fingerprint string
	// Offline: Asana could not be read; every before is the cache's.
	Offline bool
}
