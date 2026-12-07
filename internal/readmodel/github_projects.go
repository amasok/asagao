package readmodel

import (
	ghmodel "github.com/amasok/asagao/internal/github/model"
)

// GitHubProjectsSave is what one GitHub sync fetched of the Projects (v2) (Issue #105,
// design 3・4 章), written with the rest of the sync in its transaction.
type GitHubProjectsSave struct {
	// Specs are the projects of the settings now ("owner/number", the owner lowercased):
	// the rows of the others, and their items, go.
	Specs    []string
	Projects []GitHubProjectWrite
	// ForgetPasses starts every project's round of items again (asagao sync --full).
	ForgetPasses bool
}

// GitHubProjectWrite is what the sync did of one project.
type GitHubProjectWrite struct {
	Spec string
	// Missing is why GitHub did not give the project (ghmodel.Missing*): only that is
	// written, the rows kept stay.
	Missing string
	// Project is its definition fetched (nil: not fetched by this sync).
	Project *ghmodel.Project
	// Round says items were fetched: Items, in the round Pass (begun when the project's
	// updated_at was PassMark), up to Cursor (the next page; "" with Complete).
	Round    bool
	Items    []GitHubItemWrite
	Pass     string
	PassMark string
	Cursor   string
	// NewPass: the round began with this sync (Hidden counts afresh); Complete: it ended
	// (the items of other rounds go).
	NewPass  bool
	Complete bool
	Hidden   int // items not to be seen with this token, among those of this sync
}

// GitHubItemWrite is an item fetched, at its place in the project's round.
type GitHubItemWrite struct {
	Item     ghmodel.ProjectItem
	Position int
}

// GitHubProjectState is a project's round of items as kept: Seen is how many items the
// round Pass has fetched so far.
type GitHubProjectState struct {
	Spec       string
	ID         string // "gh:" + node id ("" when never fetched)
	Pass       string
	PassMark   string
	Cursor     string
	CompleteAt string
	Seen       int
}

// The Projects (v2) as the reads show them (Issue #105, design 5・8 章).

// GitHubProjectRow is a project kept, as the store reads it back: its definition, why it
// is not fetched (Missing), and how many items it has (OpenItems: those not closed or
// merged).
type GitHubProjectRow struct {
	Spec       string
	ID         string // "gh:PVT_…" ("" when never fetched)
	Owner      string
	OwnerKind  string // user or org
	Number     int
	Title      string
	Closed     bool
	Fields     []ghmodel.ProjectField
	Hidden     int
	Missing    string
	UpdatedAt  string
	CompleteAt string
	FetchedAt  string
	Items      int
	OpenItems  int
	// CanUpdate: the viewer may change the project's items (Issue #106).
	CanUpdate bool
}

// GitHubItemRow is an item kept, as the store reads it back. Details is nil until its
// details were fetched.
type GitHubItemRow struct {
	ID        string // "gh:PVTI_…"
	ProjectID string // "gh:PVT_…"
	Position  int
	// Item is the item; its ID and ContentID are without "gh:".
	Item             ghmodel.ProjectItem
	FetchedAt        string
	Details          *ghmodel.ItemDetails
	DetailsFetchedAt string
}

// GitHubItem is the "github" key of an item's row (design 8 章): what the Asana fields of
// TaskSummary do not hold. Its texts were written by GitHub's users.
type GitHubItem struct {
	Type              string             `json:"type"` // issue, pull, draft
	Repo              string             `json:"repo"`
	Number            int                `json:"number"`
	State             string             `json:"state"`
	StateReason       string             `json:"state_reason"`
	Author            string             `json:"author"`
	AuthorAssociation string             `json:"author_association"`
	External          bool               `json:"external"`
	Assignees         []string           `json:"assignees"`
	Labels            []string           `json:"labels"`
	Project           GitHubProjectRef   `json:"project"`
	Fields            []GitHubFieldValue `json:"fields"`
	FetchedAt         string             `json:"fetched_at"`
	// Position is the item's place in the project (the project's own order).
	Position int `json:"-"`
	// The details, when an item is read alone (get_task, `task show`); nil in a list.
	*GitHubItemDetails
}

// GitHubProjectRef is the project an item is in.
type GitHubProjectRef struct {
	ID    string `json:"id"`
	Spec  string `json:"-"`
	Owner string `json:"owner"`
	// OwnerKind is the owner's kind (ghmodel.OwnerUser or OwnerOrg): a user's login is
	// redacted (Issue #183).
	OwnerKind string `json:"-"`
	Number    int    `json:"number"`
	Title     string `json:"title"`
}

// GitHubFieldValue is an item's value of a field of its project: Value as shown (the
// option's or iteration's name, the date, the number, the text), and an iteration's dates.
type GitHubFieldValue struct {
	Name  string `json:"name"`
	Type  string `json:"type"` // single_select, iteration, date, number, text
	Value string `json:"value"`
	Start string `json:"start,omitempty"`
	End   string `json:"end,omitempty"`
	// FieldID and OptionID (the option's or the iteration's) are what grouping reads;
	// Color is the option's (GitHub's name).
	FieldID  string `json:"-"`
	OptionID string `json:"-"`
	Color    string `json:"-"`
	// For an item read alone (get_task, Issue #106): every field of the project, a field
	// without a value too (Value ""), with its id and what it can be set to.
	ID         string                  `json:"id,omitempty"`
	Options    []GitHubOptionChoice    `json:"options,omitempty"`
	Iterations []GitHubIterationChoice `json:"iterations,omitempty"`
}

// GitHubOptionChoice is an option a single select field can be set to.
type GitHubOptionChoice struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

// GitHubIterationChoice is an iteration an iteration field can be set to (one completed
// too), from Start to End.
type GitHubIterationChoice struct {
	ID        string `json:"id"`
	Title     string `json:"title"`
	Start     string `json:"start,omitempty"`
	End       string `json:"end,omitempty"`
	Completed bool   `json:"completed,omitempty"`
}

// GitHubItemDetails are an item's details (get_task, `task show`): its body, its newest
// comments, and for an issue the pull requests that close it. All are empty until they
// were fetched (DetailsFetchedAt "").
type GitHubItemDetails struct {
	Body            string             `json:"body,omitempty"`
	Comments        []ghmodel.Comment  `json:"comments,omitempty"`
	CommentsTotal   int                `json:"comments_total,omitempty"`
	CommentsOmitted int                `json:"comments_omitted,omitempty"`
	LinkedPulls     []GitHubLinkedPull `json:"linked_pull_requests,omitempty"`
	// DetailsFetchedAt is when the details were fetched ("" never).
	DetailsFetchedAt string `json:"details_fetched_at,omitempty"`
	// CanUpdate: the item's fields can be changed from asagao (its project is synced and
	// the viewer may change it, Issue #106).
	CanUpdate *bool `json:"can_update,omitempty"`
}

// GitHubLinkedPull is a pull request that closes an item's issue, with the URL asagao
// builds.
type GitHubLinkedPull struct {
	ID     string `json:"id"`
	Repo   string `json:"repo"`
	Number int    `json:"number"`
	Title  string `json:"title"`
	State  string `json:"state"`
	URL    string `json:"url"`
}

// GitHubProjectInfo is the "github" key of a project of GitHub (list_projects,
// get_project): Missing says why it is not fetched (not_found, sso, scope).
type GitHubProjectInfo struct {
	Spec       string `json:"spec"`
	Owner      string `json:"owner"`
	Number     int    `json:"number"`
	URL        string `json:"url"`
	Closed     bool   `json:"closed"`
	Missing    string `json:"missing,omitempty"`
	Items      int    `json:"items"`
	OpenItems  int    `json:"open_items"`
	Hidden     int    `json:"hidden_items,omitempty"`
	FetchedAt  string `json:"fetched_at"`
	CompleteAt string `json:"complete_at,omitempty"`
	// Fields are the project's fields (get_project; nil in a list).
	Fields []GitHubFieldInfo `json:"fields,omitempty"`
	// CanUpdate: the viewer may change its items' fields, as last read (the TUI, #106).
	CanUpdate bool `json:"-"`
}

// GitHubFieldInfo is a field of a project: its options (single select) or iterations.
type GitHubFieldInfo struct {
	Name    string   `json:"name"`
	Type    string   `json:"type"`
	Options []string `json:"options,omitempty"`
}
