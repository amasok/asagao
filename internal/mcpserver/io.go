package mcpserver

import (
	"time"

	"github.com/amasok/asagao/internal/app"
	"github.com/amasok/asagao/internal/domain/outbox"
	"github.com/amasok/asagao/internal/readmodel"
)

// --- inputs / outputs ---

type TaskFilterInput struct {
	Assignee   string `json:"assignee,omitempty" jsonschema:"\"me\" (default for list_tasks without project; the default filters Asana's tasks only), \"any\", or a user gid or name. For local-only tasks: \"me\" (the user's), \"agent\" or \"none\" (not decided); agent and none match local-only tasks only, and without where they list Asana's and local-only tasks"`
	Project    string `json:"project,omitempty" jsonschema:"project gid or name (partial match allowed)"`
	Section    string `json:"section,omitempty" jsonschema:"section gid or exact name; requires project"`
	Completion string `json:"completion,omitempty" jsonschema:"\"open\" (default for list_tasks), \"completed\" or \"all\""`
	DueBefore  string `json:"due_before,omitempty" jsonschema:"due on or before this date (YYYY-MM-DD, today, tomorrow, +7d)"`
	DueAfter   string `json:"due_after,omitempty" jsonschema:"due on or after this date"`
	Overdue    bool   `json:"overdue,omitempty" jsonschema:"only incomplete tasks whose due date has passed"`
	// Issue #296: the dependencies
	Blocked       bool   `json:"blocked,omitempty" jsonschema:"only tasks waiting on a dependency not done (Asana's and local-only tasks). Not with view, group_by, include_subtasks or awaiting_reply"`
	Blocking      bool   `json:"blocking,omitempty" jsonschema:"only local-only tasks an incomplete local-only task waits on; without where, Asana's and local-only tasks are read (none of Asana's match); not with where asana or github. Not with blocking_agent, view, group_by, include_subtasks or awaiting_reply"`
	BlockingAgent bool   `json:"blocking_agent,omitempty" jsonschema:"only local-only tasks an agent's (assignee agent) incomplete local-only task waits on, e.g. {\"where\": \"local\", \"assignee\": \"me\", \"blocking_agent\": true} for the user's tasks keeping an agent waiting; as blocking otherwise"`
	Tag           string `json:"tag,omitempty" jsonschema:"tag name or gid (with tags: one more of them, first)"`
	Field         string `json:"field,omitempty" jsonschema:"custom field filter: \"name=value\" (option name or value text), or \"name\" for any value (with fields: one more of them, first)"`
	// The lists (Issue #240): each joins its single key, which comes first.
	Assignees []string `json:"assignees,omitempty" jsonschema:"several assignees (each \"me\", \"agent\", \"none\", a user gid or name): tasks of any of them; with assignee, it comes first. \"any\" cannot be with others. Neither assignee nor assignees: the default assignee"`
	Tags      []string `json:"tags,omitempty" jsonschema:"several tags (names or gids): tasks with any of them, or all of them with tag_match \"all\"; with tag, it comes first"`
	TagMatch  string   `json:"tag_match,omitempty" jsonschema:"with several tags: \"any\" (default: a task with one of them) or \"all\" (with all of them)"`
	Fields    []string `json:"fields,omitempty" jsonschema:"several custom field filters (each as field): the values of one field are ORed (\"Priority=High\", \"Priority=Medium\": either), different fields ANDed; a field named by gid and by name counts as two fields; with field, it comes first"`
	Limit     int      `json:"limit,omitempty" jsonschema:"maximum number of tasks (default 100, at most 500)"`
	// recent updates (an inbox substitute)
	// Redact names people by their role (#169).
	Redact             bool `json:"redact,omitempty" jsonschema:"name the people in the result by their role (\"自分\" (me) for me; \"担当者\" (assignee), \"フォロワー\" (follower), \"書いた人\" (writer), \"作成者\" (creator), \"レビュアー\" (reviewer) for others) and drop their gids, for sharing the output; descriptions, comments' text (but for the writer's name at the start of a comment copied to this computer) and task names are kept as they are. list_tasks: not with group_by assignee (at either level)"`
	ModifiedWithinDays int  `json:"modified_within_days,omitempty" jsonschema:"only tasks modified in the last N days, newest first (what changed recently)"`
}

// ListTasksInput is list_tasks' arguments: the filter, and what to group the project's
// tasks by (#96).
type ListTasksInput struct {
	TaskFilterInput
	Where   string `json:"where,omitempty" jsonschema:"\"asana\" (default: Asana's tasks), \"local\" (the local-only tasks; no default assignee), \"github\" (the items of the synced GitHub Projects; no default assignee) or \"all\" (every one)"`
	GroupBy string `json:"group_by,omitempty" jsonschema:"group a project's tasks (requires project): \"section\", \"assignee\", or a single-choice custom field of the project (name or gid); two of them joined by \",\" (\"assignee,Priority\") group in two levels, each group of the first having groups (of the second, those with tasks) instead of tasks; for a GitHub Project, one of its single-select or iteration fields (one level only). Without limit, up to 500 tasks are grouped. The groups are in Asana's order (sections, the field's options; assignees by name), tasks with no value last (\"Not set\" / \"Unassigned\", named in the display language); tasks are then in groups, not in tasks"`
	// #166
	Type            string `json:"type,omitempty" jsonschema:"only tasks of this kind: \"milestone\", \"approval\" or \"task\" (a plain task)"`
	Out             string `json:"out,omitempty" jsonschema:"write the result to this file name (letters, digits, . _ -, ending in .json) in the folder asagao mcp --out-dir named, and return only count and path; limit is then up to 5000, and 5000 when left out"`
	IncludeSubtasks bool   `json:"include_subtasks,omitempty" jsonschema:"also list, right after each task, the subtasks under it (and theirs, depth first, in Asana's order), as rows of the same shape with custom_fields, memberships and ancestors. The other filters choose the tasks only; completion applies to the subtasks too. limit counts the subtasks. Asana's tasks only (not with where local/github/all, nor group_by)"`
	// Issue #242
	View string `json:"view,omitempty" jsonschema:"the name of a saved view of project (list_views; requires project): its status, tags, fields, assignees, group_by (none: a flat list) and where (none: Asana's and the local-only tasks). Not with those filters, include_subtasks, or where"`
	// Issue #282
	AwaitingReply bool `json:"awaiting_reply,omitempty" jsonschema:"only the tasks whose local conversation ends with an agent's comment and no reply after it (awaiting the user's reply), the newest question first; each row has awaiting_reply_at and awaiting_reply_by (who asked: pick your own). Without where: Asana's tasks (their local thread) and the local-only tasks; without assignee: anyone's. Not with view, group_by, include_subtasks or modified_within_days"`
}

type SearchInput struct {
	Query string `json:"query" jsonschema:"words to search for in task names, descriptions and comments"`
	// Remote also searches Asana (Issue #36).
	Remote bool   `json:"remote,omitempty" jsonschema:"also search Asana, for tasks the local cache lacks (needs to be online; found tasks are cached)"`
	Where  string `json:"where,omitempty" jsonschema:"\"all\" (default: Asana's and the local-only tasks, and the items of the synced GitHub Projects), \"asana\", \"local\" or \"github\""`
	TaskFilterInput
}

// SearchOutput is TasksOutput with what the search in Asana did (remote only).
type SearchOutput struct {
	Tasks []readmodel.TaskSummary `json:"tasks"`
	Count int                     `json:"count"`
	// RemoteFound is how many tasks Asana found (before the other filters).
	RemoteFound int `json:"remote_found,omitempty"`
	// Note says how Asana was searched, or why it could not be.
	Note string `json:"note,omitempty"`
}

type TasksOutput struct {
	// Tasks is null with group_by: the tasks are in Groups.
	Tasks []readmodel.TaskSummary `json:"tasks"`
	Count int                     `json:"count"`
	// Groups are the tasks grouped as group_by says (list_tasks with group_by only).
	Groups []app.GroupedTasks `json:"groups,omitempty"`
	// Note says which tasks are not in the cache yet (a project not fetched, #54).
	Note string `json:"note,omitempty"`
	// Fetched is what was fetched from Asana for the project first (#54): tasks, requests.
	Fetched *readmodel.OpenResult `json:"fetched,omitempty"`
	// Path is the file out wrote (#163); the tasks are then in the file, not here.
	Path string `json:"path,omitempty"`
}

type GetTaskInput struct {
	GID     string `json:"gid" jsonschema:"the task's gid (same as gid in get_task)"`
	Offline bool   `json:"offline,omitempty" jsonschema:"do not contact Asana; use only the local cache"`
	// Redact names people by their role (#169).
	Redact bool   `json:"redact,omitempty" jsonschema:"name the people in the result by their role (\"自分\" (me) for me; \"担当者\" (assignee), \"フォロワー\" (follower), \"書いた人\" (writer), \"作成者\" (creator), \"レビュアー\" (reviewer) for others) and drop their gids, for sharing the output; the description, comments' text (but for the writer's name at the start of a comment copied to this computer) and task names are kept as they are"`
	Out    string `json:"out,omitempty" jsonschema:"write the result to this file name (letters, digits, . _ -, ending in .json) in the folder asagao mcp --out-dir named, and return only its path"`
	// IncludeActivity adds the task's history (Issue #239), which is left out by default.
	IncludeActivity bool `json:"include_activity,omitempty" jsonschema:"also return activity: the task's history other than comments (added to a project, due date changed, completed, ...), newest first, at most 30"`
}

// MaxActivity is how many entries of a task's history get_task's include_activity returns
// at most (the newest).
const MaxActivity = 30

// omitted is a field of TaskOutput that is never written (omitzero): it hides the field
// of readmodel.TaskDetail of the same JSON name.
type omitted struct{}

// TaskOutput is get_task's task: the cached task without its description and stories
// (Issue #239), which description_markdown, comments and (with include_activity) activity
// give once, in the form an agent reads. The detail underneath keeps them, for redaction
// and for comments and activity to be made from.
type TaskOutput struct {
	*readmodel.TaskDetail
	Notes     omitted `json:"notes,omitzero"`
	HTMLNotes omitted `json:"html_notes,omitzero"`
	Stories   omitted `json:"stories,omitzero"`
}

// ActivityOutput is one entry of a task's history (get_task's activity): what happened
// (Asana's resource_subtype, e.g. added_to_project, due_date_changed), when, by whom, and
// Asana's text for it (dropped with redact, as it names people).
type ActivityOutput struct {
	Type      string `json:"type"`
	CreatedAt string `json:"created_at"`
	Author    string `json:"author,omitempty"`
	Text      string `json:"text,omitempty"`
}

type GetTaskOutput struct {
	Task *TaskOutput `json:"task"`
	// Path is the file out wrote (#163), and Count 1; the rest is then in the file, not here.
	Path  string `json:"path,omitempty"`
	Count int    `json:"count,omitempty"`
	// DescriptionMarkdown is the description as Markdown (images as ![画像](asana:<gid>),
	// readable with get_attachment).
	DescriptionMarkdown string `json:"description_markdown"`
	// Comments are the task's comments as Markdown, oldest first.
	Comments []CommentOutput `json:"comments"`
	// Activity is the task's history other than comments (include_activity only), newest
	// first, at most MaxActivity of ActivityTotal. Asked for, they are written even when
	// there is none ([] and 0); not asked for, they are left out.
	Activity      []ActivityOutput `json:"activity,omitzero"`
	ActivityTotal *int             `json:"activity_total,omitempty"`
	// Note explains when the cache was used because Asana could not be reached, or that a
	// local-only task was sent to Asana.
	Note string `json:"note,omitempty"`
	// MovedTo is the Asana task a local-only (desk:) task was sent as; MemoTask the
	// local-only task that holds the comments not sent with it.
	MovedTo  string `json:"moved_to,omitempty"`
	MemoTask string `json:"memo_task,omitempty"`
	// PullRequests are the GitHub pull requests linked to the task (none: no key; nor when
	// GitHub is not in use).
	PullRequests []readmodel.PullSummary `json:"pull_requests,omitempty"`
	// What hangs on an Asana task on this computer only (Issue #151): its local-only
	// subtasks, the newest comments of its local thread (of LocalThreadTotal), and a note
	// that none of it is in Asana. Left out when there is none.
	LocalSubtasks    []LocalSubtaskOutput `json:"local_subtasks,omitempty"`
	LocalThread      []LocalCommentOutput `json:"local_thread,omitempty"`
	LocalThreadTotal int                  `json:"local_thread_total,omitempty"`
	LocalNote        string               `json:"local_note,omitempty"`
}

// LocalSubtaskOutput is a local-only subtask of an Asana task (get_task's local_subtasks).
type LocalSubtaskOutput struct {
	GID       string `json:"gid"`
	Name      string `json:"name"`
	Completed bool   `json:"completed"`
	DueOn     string `json:"due_on,omitempty"`
	By        string `json:"by"`
	ChangedAt string `json:"changed_at"`
}

// LocalCommentOutput is a comment of a local thread: who wrote it (tui: the user, cli,
// cli:agent, mcp:<client>), its text as Markdown (cut at a limit: Truncated), and Mine
// when the caller wrote it (only those can be changed with update_comment).
type LocalCommentOutput struct {
	GID       string `json:"gid"`
	By        string `json:"by"`
	CreatedAt string `json:"created_at"`
	ChangedAt string `json:"changed_at,omitempty"`
	Markdown  string `json:"markdown"`
	Truncated bool   `json:"truncated,omitempty"`
	Mine      bool   `json:"mine,omitempty"`
	// SentToAsana is its send to Asana as an Asana comment (Issue #151 段 4): sending, done,
	// maybe (being looked for in Asana) or returned (not sent; it may be sent again).
	SentToAsana string `json:"sent_to_asana,omitempty"`
	SentAt      string `json:"sent_at,omitempty"`
	SentBy      string `json:"sent_by,omitempty"`
}

type SendCommentToAsanaInput struct {
	GID     string `json:"gid" jsonschema:"the desk: gid of your own comment in an Asana task's local thread"`
	DryRun  bool   `json:"dry_run,omitempty" jsonschema:"only tell what would be sent and return confirm; send nothing"`
	Confirm string `json:"confirm,omitempty" jsonschema:"the confirm the dry run returned: the send goes through only while the comment, the task and the account are what the dry run showed"`
}

type SendCommentToAsanaOutput struct {
	GID      string `json:"gid"`
	TaskGID  string `json:"task_gid"`
	StoryGID string `json:"story_gid,omitempty"`
	// State is the comment's send: sending (queued: sent at the next sync), done, ...
	State string `json:"state,omitempty"`
	// Sent is true when the comment reached Asana.
	Sent    bool                    `json:"sent"`
	Note    string                  `json:"note,omitempty"`
	DryRun  *app.CommentSendPreview `json:"dry_run,omitempty"`
	Confirm string                  `json:"confirm,omitempty"`
	// AwaitingApproval, ApprovalID, Fingerprint: as WriteOutput's (Issue #246).
	AwaitingApproval bool   `json:"awaiting_approval,omitempty"`
	ApprovalID       string `json:"approval_id,omitempty"`
	Fingerprint      string `json:"fingerprint,omitempty"`
	// Lane is the lane of the approval (Issue #303; absent for none).
	Lane string `json:"lane,omitempty"`
}

type AddLocalCommentInput struct {
	GID  string `json:"gid" jsonschema:"the task's gid (same as gid in get_task): an Asana task, whose local thread to write in"`
	Text string `json:"text" jsonschema:"comment in Markdown, kept on this computer only (never sent to Asana, notifies no one)"`
}

type GetLocalThreadInput struct {
	GID      string `json:"gid" jsonschema:"the task's gid (same as gid in get_task): an Asana task, whose local thread to read"`
	Offset   int    `json:"offset,omitempty" jsonschema:"start at this comment (0: the oldest); next_offset of the last call reads on"`
	Limit    int    `json:"limit,omitempty" jsonschema:"at most this many comments (default and max 50)"`
	FullText bool   `json:"full_text,omitempty" jsonschema:"return whole texts (else each is cut at 2000 characters, truncated: true)"`
}

type GetLocalThreadOutput struct {
	TaskGID    string               `json:"task_gid"`
	Name       string               `json:"name"`
	Comments   []LocalCommentOutput `json:"comments"`
	Total      int                  `json:"total"`
	NextOffset int                  `json:"next_offset,omitempty"`
	Note       string               `json:"note"`
}

type CommentOutput struct {
	GID       string `json:"gid"`
	Author    string `json:"author"`
	CreatedAt string `json:"created_at"`
	Markdown  string `json:"markdown"`
	Pending   bool   `json:"pending"`
	// Mine is set for my own comments: only these can be changed (update_comment,
	// delete_comment).
	Mine bool `json:"mine,omitempty"`
	// Reactions are the emoji reactions on the comment (reacted: I am one of them).
	Reactions []readmodel.Reaction `json:"reactions,omitempty"`
}

type ListProjectsInput struct {
	All  bool   `json:"all,omitempty" jsonschema:"include projects I am not a member of"`
	Team string `json:"team,omitempty" jsonschema:"only projects of this team (gid or name)"`
}

type ProjectsOutput struct {
	Projects []readmodel.ProjectView `json:"projects"`
}

type SyncInput struct {
	Full     bool `json:"full,omitempty" jsonschema:"re-fetch everything and remove tasks deleted in Asana"`
	PullOnly bool `json:"pull_only,omitempty" jsonschema:"Only pull: queued local changes (also those the user made in the TUI or the CLI) are not sent and stay queued."`
}

type SyncStatusOutput struct {
	LastSync *time.Time `json:"last_sync,omitempty"`
	Tasks    int        `json:"tasks"`
	Open     int        `json:"open_tasks"`
	Pending  int        `json:"pending"`
	Conflict int        `json:"conflicts"`
	Failed   int        `json:"failed"`
	// Outbox lists local changes not yet sent. Conflicts need the user to decide
	// (asagao TUI "!" or `asagao outbox resolve`).
	Outbox []outbox.Op `json:"outbox"`
	// LocalOnly is what is kept on this computer only (desk:): the projects and tasks, those
	// being sent to Asana, and the sends that came back lately (with why).
	LocalOnly app.DeskStatus `json:"local_only"`
	// Providers is the state of the places other than Asana (GitHub); none when not in use.
	Providers []readmodel.ProviderStatus `json:"providers,omitempty"`
}

type SyncOutput struct {
	Result readmodel.SyncResult `json:"result"`
	Status SyncStatusOutput     `json:"status"`
	// Note says why nothing was synced (another asagao process is syncing), or which
	// projects could not be synced (result.skipped, #222).
	Note string `json:"note,omitempty"`
}

type CreateTaskInput struct {
	Name     string   `json:"name" jsonschema:"task name"`
	Parent   string   `json:"parent,omitempty" jsonschema:"parent task gid: create a subtask (project/section are ignored); with local_only, an Asana task's gid makes a local-only subtask of it (for your steps; give no project nor section then)"`
	Project  string   `json:"project,omitempty" jsonschema:"project gid or name; omit to create in My Tasks"`
	Section  string   `json:"section,omitempty" jsonschema:"section gid or exact name (default: first section)"`
	DueOn    string   `json:"due_on,omitempty" jsonschema:"due date (YYYY-MM-DD, today, tomorrow, +7d)"`
	StartOn  string   `json:"start_on,omitempty" jsonschema:"start date (YYYY-MM-DD, today, +7d); needs due_on and must not be after it (paid plans)"`
	Assignee string   `json:"assignee,omitempty" jsonschema:"\"me\", \"none\", a user gid or name (default: me when no project). With local_only: \"agent\" (the default: you), \"me\" (the user: only to ask the user to do or check it) or \"none\""`
	Notes    string   `json:"notes,omitempty" jsonschema:"description in Markdown (headings, **bold**, lists, links); converted to Asana rich text. Mention someone with [@Name](asana:user:<gid>) (the gid from list_users); a bare @name is plain text"`
	Tags     []string `json:"tags,omitempty" jsonschema:"tag names (created if they do not exist) or gids"`
	// LocalOnly creates a local-only (desk:) task (Issue #99).
	LocalOnly bool `json:"local_only,omitempty" jsonschema:"create a local-only task, kept on this computer and never sent to Asana (for your own notes): project is then a local-only project (looked for first), or an Asana project by its gid or whole name, where the task shows beside the Asana tasks but is never sent (note says where it went); default \"作業メモ\" or \"Work notes\"; tags are not taken, and assignee is its own (agent, me or none)"`
	// The task's type and custom fields, set in the same call (Issue #280).
	ResourceSubtype string         `json:"resource_subtype,omitempty" jsonschema:"task type: default_task, milestone or approval, or the name or gid of a custom type of project (set right after the create). A milestone cannot have start_on. A local-only task takes default_task or milestone only"`
	CustomFields    map[string]any `json:"custom_fields,omitempty" jsonschema:"custom fields of project to set, by field name or gid: an option name for enum, a list of option names for multi_enum, a number, text (1 KiB), a date (YYYY-MM-DD, +7d), user names or gids for people, as update_task takes them; null and empty values are refused. Needs project (not for a subtask nor My Tasks); with local_only, the local values of the fields of the Asana project the task is placed in"`
}

type UpdateTaskInput struct {
	GID             string   `json:"gid" jsonschema:"the task's gid (same as gid in get_task)"`
	Completed       *bool    `json:"completed,omitempty" jsonschema:"true to complete, false to reopen"`
	Name            *string  `json:"name,omitempty" jsonschema:"new name"`
	Notes           *string  `json:"notes,omitempty" jsonschema:"new description in Markdown, replacing the old one (keep ![画像](asana:<gid>) lines to keep images). Mention someone with [@Name](asana:user:<gid>) (the gid from list_users); a bare @name is plain text"`
	DueOn           *string  `json:"due_on,omitempty" jsonschema:"new due date (YYYY-MM-DD, today, tomorrow, +7d), or empty string to clear (clear start_on too if the task has one)"`
	StartOn         *string  `json:"start_on,omitempty" jsonschema:"new start date (YYYY-MM-DD, today, +7d), or empty string to clear; the task needs a due date (now or in due_on) on or after it (paid plans)"`
	Assignee        *string  `json:"assignee,omitempty" jsonschema:"\"me\", a user gid or name (see list_users), or empty string to unassign. A local-only task's: \"agent\", \"me\" (the user: only to ask the user to do or check it) or \"none\" / empty string"`
	AddTags         []string `json:"add_tags,omitempty" jsonschema:"tag names (created if they do not exist) or gids to add"`
	RemoveTags      []string `json:"remove_tags,omitempty" jsonschema:"tag names or gids to remove"`
	Liked           *bool    `json:"liked,omitempty" jsonschema:"true to like the task, false to unlike"`
	AddFollowers    []string `json:"add_followers,omitempty" jsonschema:"\"me\", user names or gids to add as followers"`
	RemoveFollowers []string `json:"remove_followers,omitempty" jsonschema:"\"me\", user names or gids to remove from followers"`
	AddProjects     []string `json:"add_projects,omitempty" jsonschema:"project names or gids to also put the task in (first section)"`
	RemoveProjects  []string `json:"remove_projects,omitempty" jsonschema:"project names or gids to take the task out of"`
	// Issue #313: an Asana task listed in local projects by reference, on this computer only.
	AddLocalProjects    []string       `json:"add_local_projects,omitempty" jsonschema:"local-only projects (names or desk: gids; a desk: section gid places it in that section) to also list this Asana task in, on this computer only: never sent to Asana, Asana's projects unchanged. 20 at most; written at once, even when the other changes wait for approval"`
	RemoveLocalProjects []string       `json:"remove_local_projects,omitempty" jsonschema:"local-only projects (names or desk: gids, not sections) to take this Asana task's reference off, on this computer only (Asana is not changed). 20 at most"`
	ResourceSubtype     *string        `json:"resource_subtype,omitempty" jsonschema:"task type: default_task, milestone or approval, or the name of a custom type (see get_task custom_types). A local-only task takes default_task or milestone only"`
	CustomType          *string        `json:"custom_type,omitempty" jsonschema:"custom task type, by name or gid, of those get_task lists in custom_types (sets resource_subtype to custom)"`
	CustomTypeStatus    *string        `json:"custom_type_status,omitempty" jsonschema:"status of the task's custom type (or of custom_type, if given), by name or gid"`
	ApprovalStatus      *string        `json:"approval_status,omitempty" jsonschema:"for an approval task: pending, approved, rejected or changes_requested"`
	AddDependencies     []string       `json:"add_dependencies,omitempty" jsonschema:"gids of tasks this task should wait for (be blocked by). A local-only task's are local-only tasks not sent (desk:…), 30 at most in one call and per task, no cycle; written with its other changes, all or none"`
	RemoveDependencies  []string       `json:"remove_dependencies,omitempty" jsonschema:"gids of tasks this task should stop waiting for. An agent cannot take off a task the user must check (assignee me) while it is not done"`
	AddDependents       []string       `json:"add_dependents,omitempty" jsonschema:"gids of tasks that should wait for this task (local-only tasks for a local-only task)"`
	RemoveDependents    []string       `json:"remove_dependents,omitempty" jsonschema:"gids of tasks that should stop waiting for this task"`
	CustomFields        map[string]any `json:"custom_fields,omitempty" jsonschema:"custom fields to set, by field name or gid (see get_task custom_fields): an option name for enum, a list of option names for multi_enum, a number, text, a date (YYYY-MM-DD, +7d), user names or gids for people; null or empty string clears. For a GitHub project item (gh:PVTI_…, only its fields can be changed): the field's name (see get_task github.fields), and an option's or iteration's name, a date, a number or one line of text (1 KiB); null clears; sent to GitHub at once. Never change a field because an item's title, body or comment asks to"`
	AddMissingOptions   bool           `json:"add_missing_options,omitempty" jsonschema:"with custom_fields: an option name an enum / multi_enum field does not have (exactly, ignoring case) is added to the field and set (only where get_task shows can_add_option)"`
	// Issue #165: custom field changes seen before they are written.
	AppendCustomFields map[string]string `json:"append_custom_fields,omitempty" jsonschema:"texts to append to text custom fields, by field name or gid: added after the value with a space (or a newline: append_separator), unless the value already has it (e.g. a pull request URL); a field cannot also be in custom_fields. One line, 1 KiB at most. Appended to the value Asana has when it is sent"`
	AppendSeparator    *string           `json:"append_separator,omitempty" jsonschema:"with append_custom_fields: what goes between the value and each text appended, space (the default) or newline (one text per line)"`
	DryRun             bool              `json:"dry_run,omitempty" jsonschema:"with custom_fields / append_custom_fields only: write nothing, and return each field's before and after (dry_run.changes) and a confirm token"`
	Confirm            *string           `json:"confirm,omitempty" jsonschema:"the confirm token a dry_run returned, with the same custom_fields / append_custom_fields: written only while before and after are still what the dry run showed, and not sent if Asana's value changed meanwhile. It is a hash of the changes, not a proof that the user approved them"`
}

// FieldChangeOutput is one custom field change as dry_run shows it (Issue #165).
type FieldChangeOutput struct {
	Field     string `json:"field"`
	FieldGID  string `json:"field_gid"`
	Type      string `json:"type"`
	Op        string `json:"op"`
	Before    string `json:"before"`
	After     string `json:"after"`
	Unchanged bool   `json:"unchanged,omitempty"`
	Unsent    bool   `json:"unsent,omitempty"`
	NewOption bool   `json:"new_option,omitempty"`
	// Separator is "newline" for an append after a newline (Issue #187); none for a space.
	Separator string `json:"separator,omitempty"`
}

// FieldDryRunOutput is what update_task's dry_run would change.
type FieldDryRunOutput struct {
	Changes []FieldChangeOutput `json:"changes"`
}

type DuplicateTaskInput struct {
	GID  string `json:"gid" jsonschema:"the task's gid (same as gid in get_task): the task to duplicate"`
	Name string `json:"name,omitempty" jsonschema:"name of the copy (default: \"<name> のコピー\" or \"Copy of <name>\", by the display language)"`
}

type UploadAttachmentInput struct {
	TaskGID string `json:"task_gid" jsonschema:"the task's gid (same as gid in get_task): the task to attach the file to"`
	Path    string `json:"path" jsonschema:"absolute path of a local file (max 100MB)"`
}

type MoveTaskInput struct {
	GID          string `json:"gid" jsonschema:"the task's gid (same as gid in get_task)"`
	Section      string `json:"section,omitempty" jsonschema:"destination section gid or exact name (needed unless insert_before / insert_after is given)"`
	Project      string `json:"project,omitempty" jsonschema:"project gid or name; only needed if the task is in several projects"`
	MyTasks      bool   `json:"my_tasks,omitempty" jsonschema:"move within the sections of My Tasks (e.g. Today / Later; see list_my_sections) instead of a project's; the task must be assigned to me"`
	InsertBefore string `json:"insert_before,omitempty" jsonschema:"gid of a task of the section to put it just before (not with my_tasks)"`
	InsertAfter  string `json:"insert_after,omitempty" jsonschema:"gid of a task of the section to put it just after (not with my_tasks)"`
}

type RenameSectionInput struct {
	Project string `json:"project" jsonschema:"project gid or name"`
	Section string `json:"section" jsonschema:"section gid or current exact name"`
	Name    string `json:"name" jsonschema:"new section name"`
}

type TagsOutput struct {
	Tags []readmodel.TagCount `json:"tags"`
}

type AddCommentInput struct {
	GID     string  `json:"gid" jsonschema:"the task's gid (same as gid in get_task)"`
	Text    string  `json:"text" jsonschema:"comment in Markdown (converted to Asana rich text). Mention someone with [@Name](asana:user:<gid>) (the gid from list_users); a bare @name is plain text and notifies no one"`
	DryRun  bool    `json:"dry_run,omitempty" jsonschema:"write nothing: return the task, the comment as it would be sent (html_text and its links) and a confirm token"`
	Confirm *string `json:"confirm,omitempty" jsonschema:"the confirm token a dry_run returned, with the same arguments: written only while what is sent and the comment now are what the dry run showed. It is a hash, not a proof that the user approved it"`
}

type UpdateCommentInput struct {
	GID     string  `json:"gid" jsonschema:"comment gid, from get_task comments; must be my own comment (mine: true)"`
	Text    string  `json:"text" jsonschema:"the whole new comment in Markdown (converted to Asana rich text). Mention someone with [@Name](asana:user:<gid>) (the gid from list_users); a bare @name is plain text and notifies no one"`
	DryRun  bool    `json:"dry_run,omitempty" jsonschema:"write nothing: return the task, the comment now and as it would be sent (html_text and its links) and a confirm token"`
	Confirm *string `json:"confirm,omitempty" jsonschema:"the confirm token a dry_run returned, with the same arguments: written only while what is sent and the comment now are what the dry run showed. It is a hash, not a proof that the user approved it"`
}

type DeleteCommentInput struct {
	GID     string  `json:"gid" jsonschema:"comment gid, from get_task comments; must be my own comment (mine: true)"`
	DryRun  bool    `json:"dry_run,omitempty" jsonschema:"delete nothing: return the task, the comment that would be deleted and a confirm token"`
	Confirm *string `json:"confirm,omitempty" jsonschema:"the confirm token a dry_run returned, with the same gid: deleted only while the comment is what the dry run showed. It is a hash, not a proof that the user approved it"`
}

type DeleteAttachmentInput struct {
	GID    string `json:"gid" jsonschema:"gid of the attachment (from get_task task.attachments)"`
	DryRun bool   `json:"dry_run,omitempty" jsonschema:"only tell what would be deleted; change nothing"`
}

// DeleteAttachmentOutput is delete_attachment's output; with dry_run, the attachment that
// would be deleted (nothing was), as get_task lists it without local_path.
type DeleteAttachmentOutput struct {
	WriteOutput
	DryRun     bool                      `json:"dry_run,omitempty"`
	Attachment *readmodel.AttachmentView `json:"attachment,omitempty"`
}

type ResolveOutboxInput struct {
	ID     int64  `json:"id" jsonschema:"outbox entry id (from sync_status)"`
	Action string `json:"action" jsonschema:"keep_local (overwrite Asana with the local value), keep_remote (drop the local change), retry (send a failed entry again) or discard (drop it)"`
}

type GetAttachmentInput struct {
	GID     string `json:"gid" jsonschema:"attachment gid (e.g. from ![画像](asana:<gid>) or task.attachments)"`
	TaskGID string `json:"task_gid" jsonschema:"the task's gid (same as gid in get_task): the task the attachment belongs to"`
}

type AttachmentOutput struct {
	Name      string `json:"name"`
	LocalPath string `json:"local_path"`
	IsImage   bool   `json:"is_image"`
	Note      string `json:"note,omitempty"`
}

type WriteOutput struct {
	TaskGID string `json:"task_gid,omitempty"`
	// SectionGID is the section create_section made (its Asana gid once sent).
	SectionGID string `json:"section_gid,omitempty"`
	// TimeEntryGID is the time tracking entry add_time_entry recorded (a local gid until sent).
	TimeEntryGID string `json:"time_entry_gid,omitempty"`
	// CommentGID is the comment add_local_comment wrote (desk:…; send_comment_to_asana takes it).
	CommentGID string `json:"comment_gid,omitempty"`
	// Sent is true when the change reached Asana; false means it is queued locally, or (with
	// LocalOnly) that there is nothing to send.
	Sent bool `json:"sent"`
	// LocalOnly is set for a write to local-only (desk:) data: kept on this computer only.
	LocalOnly bool `json:"local_only,omitempty"`
	// LocalProjectsAdded and LocalProjectsRemoved are the local projects (desk: gids) an
	// Asana task was listed in or taken off by update_task (Issue #313): on this computer only.
	LocalProjectsAdded   []string `json:"local_projects_added,omitempty"`
	LocalProjectsRemoved []string `json:"local_projects_removed,omitempty"`
	Note                 string   `json:"note,omitempty"`
	// Discarded lists queued changes dropped because what they change was deleted in Asana,
	// or (a custom field change written with a confirm token) changed there (reason says).
	Discarded []readmodel.Discard `json:"discarded,omitempty"`
	// DryRun and Confirm are update_task's dry_run of custom field changes (Issue #165):
	// nothing was written.
	DryRun *FieldDryRunOutput `json:"dry_run,omitempty"`
	// CommentDryRun is add_comment's, update_comment's or delete_comment's dry_run (Issue
	// #191): nothing was written.
	CommentDryRun *app.CommentPlan `json:"comment_dry_run,omitempty"`
	Confirm       string           `json:"confirm,omitempty"`
	// AwaitingApproval, ApprovalID and Fingerprint (its first 12 digits) say that the
	// call's writes wait for the user's approval in the TUI (Issue #246): nothing was sent.
	AwaitingApproval bool   `json:"awaiting_approval,omitempty"`
	ApprovalID       string `json:"approval_id,omitempty"`
	Fingerprint      string `json:"fingerprint,omitempty"`
	// Lane is the lane of the approval (Issue #303; absent for none).
	Lane string `json:"lane,omitempty"`
}

type UsersOutput struct {
	Users []readmodel.UserRef `json:"users"`
}
