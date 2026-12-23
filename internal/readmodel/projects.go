package readmodel

import (
	"time"

	"github.com/amasok/asagao/internal/domain/gid"
)

// States of project_tasks / my_tasks cache coverage. Stored, so they must not change.
const (
	// TasksWanted: the project was opened (or is a favorite) but its tasks are not fetched
	// yet; the next sync, or the open itself when online, fetches them.
	TasksWanted = "wanted"
	// TasksOpen: the incomplete tasks are fetched; the completed ones (sync.completed_days)
	// are fetched next.
	TasksOpen = "open"
	// TasksAll: the tasks are fetched as a sync keeps them (incomplete, and completed within
	// sync.completed_days).
	TasksAll = "all"
)

// States of a project's brief in the local cache (project_overviews.brief_state; "" is not
// fetched yet). Stored, so they must not change.
const (
	BriefNone        = "none"        // the project has no brief
	BriefUnavailable = "unavailable" // Asana does not give it (plan, preview API)
	BriefAvailable   = "available"
)

type SectionView struct {
	GID  string `json:"gid"`
	Name string `json:"name"`
}

// SectionOf is a section with its project: what deleting it would delete (a dry run).
type SectionOf struct {
	GID        string `json:"gid"`
	Name       string `json:"name"`
	ProjectGID string `json:"project_gid"`
	Project    string `json:"project"`
}

// ProjectRef is a cached project's name and workspace.
type ProjectRef struct{ GID, Name, WorkspaceGID string }

type ProjectView struct {
	GID          string `json:"gid"`
	Name         string `json:"name"`
	WorkspaceGID string `json:"workspace_gid"`
	TeamGID      string `json:"team_gid,omitempty"`
	TeamName     string `json:"team_name,omitempty"`
	// Favorite: the user marked the project a favorite in Asana. ListProjects lists the
	// favorites first (in the user's order), then by team.
	Favorite     bool          `json:"favorite,omitempty"`
	IsMember     bool          `json:"is_member"`
	Archived     bool          `json:"archived"`
	PermalinkURL string        `json:"permalink_url"`
	Sections     []SectionView `json:"sections"`
	// Status is the type of the latest status update ("" if none).
	Status string `json:"status,omitempty"`
	// Unfetched: the project's tasks are not in the cache, only the project (#54). They are
	// fetched when it is opened (or by the next sync, once it was opened).
	Unfetched bool `json:"unfetched,omitempty"`
	// TasksSyncedAt is when the project's tasks last matched Asana's (the start of that
	// fetch, by Asana's clock; Issue #339); nil when it is not known: not all fetched yet,
	// not fetched whole since the update, not Asana's project.
	TasksSyncedAt *time.Time `json:"tasks_synced_at,omitempty"`
	// Place is where the project is (as TaskSummary's): Asana's, or a local-only (desk:)
	// project (Issue #99), with who made and last changed it (as TaskSummary's) and how
	// many of its tasks are incomplete. JSON: "local_only".
	Place     gid.Place `json:"local_only,omitzero"`
	CreatedBy string    `json:"created_by,omitempty"`
	ChangedBy string    `json:"changed_by,omitempty"`
	ChangedAt string    `json:"changed_at,omitempty"`
	OpenTasks int       `json:"open_tasks,omitempty"`
	// Sent: a local-only project that was sent to Asana (its desk gid is only the mark of
	// that send now; Issue #284). Not in the JSON.
	Sent bool `json:"-"`
	// GitHub is, for a GitHub Project (Place gid.PlaceGitHub, Issue #105), its owner,
	// number, URL and state; nil for the other projects.
	GitHub *GitHubProjectInfo `json:"github,omitempty"`
}

// TeamView is a team (of the teams I am in, or of a cached project).
type TeamView struct {
	GID  string `json:"gid"`
	Name string `json:"name"`
}

// ProjectOverview is what the project overview shows: the project's fields, its
// progress and brief (fetched when the overview is opened online) and its latest status.
type ProjectOverview struct {
	GID          string   `json:"gid"`
	Name         string   `json:"name"`
	TeamName     string   `json:"team_name,omitempty"`
	Color        string   `json:"color,omitempty"`
	Notes        string   `json:"notes"`
	HTMLNotes    string   `json:"html_notes,omitempty"`
	Owner        *UserRef `json:"owner,omitempty"`
	StartOn      string   `json:"start_on,omitempty"`
	DueOn        string   `json:"due_on,omitempty"`
	PermalinkURL string   `json:"permalink_url"`
	Archived     bool     `json:"archived"`
	Favorite     bool     `json:"favorite,omitempty"`
	// Pending: changes to the fields are not sent yet.
	Pending bool `json:"pending,omitempty"`
	// Counts is nil until the overview was fetched from Asana.
	Counts *TaskCounts `json:"counts,omitempty"`
	// Brief is nil when the project has none, it was not fetched yet, or Asana does not
	// give it (the API is a preview and may need another plan).
	Brief *ProjectBrief `json:"brief,omitempty"`
	// BriefState is the brief's state in the cache (BriefNone, BriefUnavailable,
	// BriefAvailable; "" not fetched yet), with the local edits applied.
	BriefState string `json:"brief_state,omitempty"`
	// BriefPending: a change to the brief is not sent yet (#60).
	BriefPending bool              `json:"brief_pending,omitempty"`
	Status       *StatusUpdateView `json:"latest_status,omitempty"`
	// FetchedAt is when the counts and the brief were fetched ("" never).
	FetchedAt string `json:"fetched_at,omitempty"`
}

// TaskCounts is how many tasks (and milestones) a project has.
type TaskCounts struct {
	Tasks               int `json:"tasks"`
	CompletedTasks      int `json:"completed_tasks"`
	Milestones          int `json:"milestones"`
	CompletedMilestones int `json:"completed_milestones"`
}

// BriefEdit is a change to a project's brief (#60): Delete it, or make it Title with the
// rich text HTMLText (and its plain Text, to compare with Asana's).
type BriefEdit struct {
	Delete                bool
	Title, HTMLText, Text string
}

// ProjectBrief is a project's brief.
type ProjectBrief struct {
	Title    string `json:"title,omitempty"`
	Text     string `json:"text"`
	HTMLText string `json:"html_text,omitempty"`
}

type StatusUpdateView struct {
	GID        string `json:"gid"`
	StatusType string `json:"status_type"`
	Title      string `json:"title"`
	Text       string `json:"text"`
	HTMLText   string `json:"html_text,omitempty"`
	Author     string `json:"author"`
	CreatedAt  string `json:"created_at"`
	Pending    bool   `json:"pending"`
}

// Stats summarises what is in the store (for `sync status`).
type Stats struct {
	Workspaces int        `json:"workspaces"`
	Projects   int        `json:"projects"`
	Sections   int        `json:"sections"`
	Tasks      int        `json:"tasks"`
	OpenTasks  int        `json:"open_tasks"`
	LastSync   *time.Time `json:"last_sync,omitempty"`
	// FirstSync is when this data was first synced, nil when a version from before
	// [ui] keymap = "verbs" was the default did it (Issue #326: who is told the keys changed).
	FirstSync *time.Time `json:"-"`
	// Skipped is the projects the last sync skipped (Issue #339): empty when none, nil (left
	// out) when it is not known (no sync finished since the update).
	Skipped []SkippedProject `json:"skipped,omitzero"`
}
