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
	State       approval.State
	Account     string
	Fingerprint string
	ApprovedBy  string
	ApprovedAt  time.Time
	OpCount     int
	SealedAt    string
	CreatedBy   string
	// Lane is its lane (Issue #303): "" for none, or approval.ValidLane.
	Lane      string
	CreatedAt string
	Kind      string
	Summary   string
	Reason    string
	Scope     string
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
// task or a section they make, …, Issue #294 design-batch.md 3 章): an entry of the outbox (Kind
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
	// Fate is what becomes of it when the approval is discarded (the store's
	// ApprovalOutside): it goes back to the desk with the local-only task it was made under.
	Fate Fate `json:"-"`
	// Off is how many things on a task that goes back the desk cannot hold (its assignee, its
	// kind), besides those of entries listed themselves.
	Off int `json:"-"`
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

// EditRequest is a person's change of entry Seq of approval ID (Issue #294,
// design-edit.md 3.1): the fingerprint shown and the before of each entry it was made
// with, and the fields changed with their new values (Set: keys of the entry's payload;
// one it lacks is added) and those removed (Remove: not sent). Who changes it is the
// store's to say (from the context).
type EditRequest struct {
	ID          string
	Fingerprint string
	Before      map[int]map[string]any
	Seq         int
	Set         map[string]any
	Remove      []string
	At          time.Time
}

// AddRow is an entry a person adds to an approval (design-fields.md 6 章): of Kind, for
// task Target (one the approval changes or creates), with Fields (its kind's payload,
// checked as its struct).
type AddRow struct {
	Kind   string
	Target string
	Fields map[string]any
}

// AddRowsRequest is a person's adding of entries Rows to approval ID, with what was shown.
type AddRowsRequest struct {
	ID          string
	Fingerprint string
	Before      map[int]map[string]any
	Rows        []AddRow
	At          time.Time
}

// RestoreRequest is a person's putting back of the entries of approval ID taken out at
// step Step (one taking out: its entries come back together), with what was shown.
type RestoreRequest struct {
	ID          string
	Fingerprint string
	Before      map[int]map[string]any
	Step        int
	At          time.Time
}

// EditOptionsQuery asks for the values a person may choose for a field of type Type
// (approval.FieldType, or "custom_field": the custom fields to add) of an entry of
// approval ID for task Target: the sections of Project, the custom types of Project (else
// the task's projects), the statuses of CustomType, the options of field FieldGID.
type EditOptionsQuery struct {
	ID, Target, Type              string
	Project, CustomType, FieldGID string
	// Workspace, when set (asagao web's, Issue #294 段 5), is the approval's workspace: only
	// its values are offered, and a Project, CustomType or FieldGID not of it gives none.
	Workspace string
}

// EditBatch is a person's changes of approval ID in asagao web (design-web-edit.md 2 章),
// made in one transaction against what was shown (Fingerprint, Before): Edits (their
// Seq, Set and Remove; the rest of each is the batch's), then Rows added, then entries
// Exclude taken out (Range: all that the person was told go with them). DryRun makes
// them and puts everything back (the preview).
type EditBatch struct {
	ID          string
	Fingerprint string
	Before      map[int]map[string]any
	Edits       []EditRequest
	Rows        []AddRow
	Exclude     []int
	Range       []int
	At          time.Time
	DryRun      bool
}

// EditBatchResult is what an EditBatch did (or, a DryRun, would do): Changed, what the
// approval holds changed since it was shown (nothing was done); the approval's entries
// before and after; what taking out Exclude takes with them.
type EditBatchResult struct {
	Changed       bool
	Before, After []outbox.Op
	Range         ExcludeRange
}

// EditOption is a value a person may choose for a field of an approval's entry (a person,
// a project, a section, a task, a tag, an option): its gid and name. Local is a task the
// approval creates (its number Seq).
type EditOption struct {
	GID   string `json:"gid"`
	Name  string `json:"name"`
	Local bool   `json:"local,omitempty"`
	Seq   int    `json:"seq,omitempty"`
}

// ExcludeRequest is a person's taking out of entries Seqs of approval ID (design-edit.md
// 3.2): the fingerprint shown and its before, and the entries the person was told go with
// them (Range: all of them, Seqs included; what goes must be no more than that).
type ExcludeRequest struct {
	ID          string
	Fingerprint string
	Before      map[int]map[string]any
	Seqs        []int
	Range       []int
	At          time.Time
}

// ExcludeRange is what taking entries Seqs of an approval out takes with them: Grouped are
// the entries of the same groups (Groups, their names), Dependent those that name what
// one of them makes (and so on, the groups of those too), each once and in order; All
// their union with Seqs. Outside is what is not the approval's but would go or change too
// (then nothing is taken out); MaybeSent the entries among them that may have reached Asana (then it
// is not either); Rest how many entries the approval keeps.
type ExcludeRange struct {
	Seqs, Grouped, Dependent, All []int
	Groups                        []string
	Outside                       []ApprovalOutside
	MaybeSent                     []int
	Rest                          int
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
