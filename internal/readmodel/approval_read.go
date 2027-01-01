package readmodel

// What the read path of the approvals gives (Issue #246 段 3, design-read.md 2・3 章):
// `asagao approval list|show` and MCP's list_approvals and get_approval. It only reads the
// store: never Asana, never the key (approval.key).

// ApprovalSchemaVersion is the schema_version of ApprovalList and ApprovalShow.
const ApprovalSchemaVersion = 1

// ApprovalList is the approvals as `approval list --json` and list_approvals give them.
type ApprovalList struct {
	SchemaVersion int                `json:"schema_version"`
	ReadAt        string             `json:"read_at"`
	Approvals     []ApprovalListItem `json:"approvals"`
}

// ApprovalListItem is one approval of ApprovalList: with what its entries change, in short
// (Issue #338, openspec agent-info design.md 3 章). It is to tell the approvals apart: made
// when read, never kept, and no part of approving (the fingerprint and the signature are of
// the entries themselves).
type ApprovalListItem struct {
	ApprovalItem
	// TargetGIDs are the gids of all that its entries change, each once, in their order.
	TargetGIDs []string `json:"target_gids"`
	// Changes are its first entries, ChangesOmitted how many more it has.
	Changes        []ApprovalChange `json:"changes"`
	ChangesOmitted int              `json:"changes_omitted,omitempty"`
}

// ApprovalChange is one entry of an approval in a list.
type ApprovalChange struct {
	Seq       int    `json:"seq"`
	Op        string `json:"op"`
	TargetGID string `json:"target_gid"`
	// Fields are absent for a kind whose content a list does not give.
	Fields []ApprovalChangeField `json:"fields,omitempty"`
}

// ApprovalChangeField is one field an entry changes, its texts on one line and cut.
type ApprovalChangeField struct {
	Name string `json:"name"`
	// Before is nil (absent) when it is not known; null (a pointer to nil) is empty.
	Before *any `json:"before,omitempty"`
	After  any  `json:"after"`
	// Append are the texts an append adds, in order.
	Append []string `json:"append,omitempty"`
	// Cut names those of name, before, after and append that were cut.
	Cut []string `json:"cut,omitempty"`
}

// ApprovalListGIDs are the gids a list of approvals names from the cache: custom fields,
// sections, tasks and people.
type ApprovalListGIDs struct{ Fields, Sections, Tasks, People []string }

// ApprovalListNames are the names of ApprovalListGIDs by gid (Options: of the custom
// fields' options).
type ApprovalListNames struct{ Fields, Options, Sections, Tasks, People map[string]string }

// ApprovalShow is one approval as `approval show --json` and get_approval give it.
type ApprovalShow struct {
	SchemaVersion int            `json:"schema_version"`
	ReadAt        string         `json:"read_at"`
	Approval      ApprovalDetail `json:"approval"`
}

// ApprovalDetail is one approval with its entries, what was recorded when it was approved
// and the result of sending it.
type ApprovalDetail struct {
	ApprovalItem
	// Rationale is the reason its batch gave ("" for none), as the agent wrote it.
	Rationale string `json:"rationale,omitempty"`
	// EditedBy is what a person changed before approving it (nil while no one did); it
	// hides ApprovalItem's edited (a list's true or false).
	EditedBy *ApprovalEdited  `json:"edited,omitempty"`
	Ops      []ApprovalOpView `json:"ops"`
	// Recorded is what the approval recorded (nil until it is approved).
	Recorded *ApprovalRecorded `json:"recorded,omitempty"`
	// Result is how sending it ended (nil until it is done).
	Result *ApprovalOutcome `json:"result,omitempty"`
}

// ApprovalOpView is one entry of an approval: the fields it changes (before, after and
// what was read back), the text it writes, or every item of its payload.
type ApprovalOpView struct {
	Seq int `json:"seq"`
	// InputN is the number of the batch's write that made it (absent for an entry not of
	// a batch's write, or one a person added).
	InputN int `json:"input_n,omitempty"`
	// Groups are the groups of the batch's writes that made it (taken out together).
	Groups []string       `json:"groups,omitempty"`
	Op     string         `json:"op"`
	Place  string         `json:"place"`
	Target ApprovalTarget `json:"target"`
	// Fields are the fields an update changes (update_task, set_custom_field, update_project).
	Fields []ApprovalFieldView `json:"fields,omitempty"`
	// Body is the text a comment, a status update or a brief writes.
	Body *ApprovalBody `json:"body,omitempty"`
	// BodyBefore is the text a rewrite (update_story, a brief) replaces.
	BodyBefore *ApprovalBody `json:"body_before,omitempty"`
	// Items are every other item of the entry's payload (all of it for the other kinds).
	Items map[string]any `json:"payload,omitempty"`
	// Readback is what was read back of a text after it was sent.
	Readback map[string]any `json:"readback,omitempty"`
	// Names are the cached names of the people and workspaces the entry names by gid
	// (assignee, followers, mentions, workspace); a gid not cached is left out.
	Names map[string]string `json:"names,omitempty"`
	// PlaceNames are those of the projects, sections and tasks it names by gid: only for
	// the text of `approval show`, not part of the JSON (the CLI's and MCP's).
	PlaceNames map[string]string `json:"-"`
	// AgentAfter are the agent's values of what a person changed that is not among Fields
	// (a create's items, a comment's text), by the payload's key (absent when no one did).
	AgentAfter map[string]any `json:"agent_after,omitempty"`
	// AddedBy is who added the entry, when a person did (user:tui, user:web; Issue #294
	// design-fields.md 6.3): no agent wrote it.
	AddedBy string `json:"added_by,omitempty"`
	// AddedFields are the payload keys a person added to it that are not among Fields.
	AddedFields []string `json:"added_fields,omitempty"`
	// Local is what a create of a local-only task leaves on the desk or brings (Issue
	// #296): absent for the other entries.
	Local *ApprovalLocalView `json:"local,omitempty"`
}

// ApprovalLocalView is what a create of a local-only task does with its own assignee and
// prerequisites (Issue #296, openspec/changes/archive/2026-12-18-desk-assignee design-tui.md 7.6).
type ApprovalLocalView struct {
	// Assignee is its own assignee ("me", "agent"; "" for none): not sent to Asana.
	// AssigneeBy is who set it.
	Assignee   string `json:"assignee,omitempty"`
	AssigneeBy string `json:"assignee_by,omitempty"`
	// DependenciesSent are the prerequisites this approval makes Asana dependencies (its
	// add_dependency entries), DependenciesKept how many stay on the desk.
	DependenciesSent []ApprovalLocalDep `json:"dependencies_sent,omitempty"`
	DependenciesKept int                `json:"dependencies_kept,omitempty"`
}

// ApprovalLocalDep is a prerequisite an approval sends: the entry that creates it (0 when
// none of this approval does) and its name (one line, made visible, 80 characters at
// most), or its gid.
type ApprovalLocalDep struct {
	Seq  int    `json:"seq,omitempty"`
	Name string `json:"name"`
}

// ApprovalTarget is what an entry changes: its gid, and its name as Asana has it (not a
// change of the name awaiting approval).
type ApprovalTarget struct {
	GID  string `json:"gid"`
	Name string `json:"name"`
}

// ApprovalFieldView is one field an entry changes.
type ApprovalFieldView struct {
	Name   string `json:"name"`
	Before any    `json:"before"`
	After  any    `json:"after"`
	// Readback is the value read back after it was sent (absent before).
	Readback any `json:"readback,omitempty"`
	// AgentAfter is the agent's value of a field a person changed (absent when no one did).
	AgentAfter any `json:"agent_after,omitempty"`
	// AddedByHuman: a person added the field (the agent did not write it).
	AddedByHuman bool `json:"added_by_human,omitempty"`
	// RemovedByHuman: a person removed the field (it is not sent; AgentAfter is the agent's).
	RemovedByHuman bool `json:"removed_by_human,omitempty"`
}

// ApprovalEdited is what a person changed of an approval before approving it (Issue #294,
// design-edit.md 5 章): who last and when, each change, and the entries taken out.
type ApprovalEdited struct {
	By       string                 `json:"by"`
	At       string                 `json:"at"`
	History  []ApprovalEditStep     `json:"history"`
	Excluded []ApprovalExcludedView `json:"excluded"`
}

// ApprovalEditStep is one change by a person.
type ApprovalEditStep struct {
	By   string `json:"by"`
	At   string `json:"at"`
	Seqs []int  `json:"seqs"`
	// Added are the entries it added, AddedFields the fields ("seq:field").
	Added       []int    `json:"added,omitempty"`
	AddedFields []string `json:"added_fields,omitempty"`
}

// ApprovalExcludedView is an entry a person took out.
type ApprovalExcludedView struct {
	Seq    int            `json:"seq"`
	Op     string         `json:"op"`
	Target ApprovalTarget `json:"target"`
}

// ApprovalBody is a text an entry writes.
type ApprovalBody struct {
	Title    string `json:"title,omitempty"`
	Text     string `json:"text"`
	HTMLText string `json:"html_text,omitempty"`
}

// ApprovalRefNames are the cached names of what an approval's entries name by gid, apart by
// what they are: a person is never named as a project that happens to have the gid.
type ApprovalRefNames struct {
	People map[string]string // the cache's users only
	Places map[string]string // the projects, sections and tasks (the names Asana has)
	// Alike are those of People whose name another cached user has, or starts with.
	Alike map[string]bool
}

// Named are the people whose name alone means them.
func (r ApprovalRefNames) Named() map[string]string {
	out := map[string]string{}
	for g, n := range r.People {
		if !r.Alike[g] {
			out[g] = n
		}
	}
	return out
}

// ApprovalRecorded is what was recorded when the approval was approved. SignatureChecked
// is always false: the store can be written, so the read path does not check signatures
// and what it gives is no proof of an approval.
type ApprovalRecorded struct {
	ApprovedBy       string `json:"approved_by"`
	ApprovedAt       string `json:"approved_at"`
	Fingerprint      string `json:"fingerprint"`
	SignatureChecked bool   `json:"signature_checked"`
}

// ApprovalOutcome is how sending an approval ended.
type ApprovalOutcome struct {
	Mismatch   bool   `json:"mismatch"`
	FinishedAt string `json:"finished_at"`
}

// ApprovalSource is what the store keeps of one approval, for the read path to show:
// the record, what was read back of its entries, when it ended, and the name Asana has of
// each task its entries change (a change of the name awaiting approval is not taken).
type ApprovalSource struct {
	Record     ApprovalRecord
	Results    []ApprovalResult
	Mismatch   bool
	FinishedAt string
	TaskNames  map[string]string
}
