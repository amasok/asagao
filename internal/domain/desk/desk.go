// Package desk holds the rules of the local-only (desk) projects, sections, tasks and
// comments of Issue #99: what may be written, who wrote it, and the names of what the
// activity log records. They stay on this computer and are never sent to Asana; the store
// keeps them in tables of their own (desk_*), apart from the cache.
package desk

import (
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/amasok/asagao/internal/domain/task"
)

// DefaultProjectName is the name of the local project that local-only tasks go to when
// no project is given ("作業メモ"). The store remembers it by gid, so renaming it does
// not make another one.
const DefaultProjectName = "作業メモ"

// FirstSectionName is the name of the section a new local project starts with: tasks of
// a project are always in one of its sections, as in Asana.
const FirstSectionName = "無題のセクション"

// Who wrote (created_by / changed_by, desk_activity.by): the front end, and for MCP the
// client's name ("mcp:claude-code"; "mcp" when it gave none).
const (
	ByTUI      = "tui"
	ByCLI      = "cli"
	ByCLIAgent = "cli:agent"
	ByMCP      = "mcp"
	mcpPrefix  = "mcp:"
)

// ByMCPClient is who an MCP client is, by the name it gave (ByMCP for none).
func ByMCPClient(name string) string {
	name = strings.TrimSpace(name)
	if name == "" {
		return ByMCP
	}
	return mcpPrefix + name
}

// ActorEnv is the environment variable that says who runs the CLI: "agent" makes it
// ByCLIAgent, "cli" (or "human") ByCLI whatever else is set.
const ActorEnv = "ASAGAO_ACTOR"

// AgentEnvs are the environment variables an agent sets in the commands it runs
// ("CLAUDECODE=1"): with one of them set (and not "0" or "false") the CLI is ByCLIAgent.
var AgentEnvs = []string{"CLAUDECODE", "GEMINI_CLI"}

// CLIActor is who the CLI writes as, by the environment getenv reads (os.Getenv; the
// caller reads it, so that this stays pure): ByCLIAgent when ActorEnv is "agent" or an
// agent's variable (AgentEnvs) is set, else ByCLI.
func CLIActor(getenv func(string) string) string {
	switch strings.ToLower(strings.TrimSpace(getenv(ActorEnv))) {
	case "agent", "ai":
		return ByCLIAgent
	case "cli", "human", "user":
		return ByCLI
	}
	for _, k := range AgentEnvs {
		switch strings.ToLower(strings.TrimSpace(getenv(k))) {
		case "", "0", "false", "no":
		default:
			return ByCLIAgent
		}
	}
	return ByCLI
}

// IsAI reports whether by is an agent (an MCP client, or the CLI run by one): the screens
// show those as "AI".
func IsAI(by string) bool {
	return by == ByCLIAgent || by == ByMCP || strings.HasPrefix(by, mcpPrefix)
}

// Action is what an activity row records.
type Action string

const (
	ActionCreateTask    Action = "create_task"
	ActionUpdateTask    Action = "update_task"
	ActionCompleteTask  Action = "complete_task"
	ActionReopenTask    Action = "reopen_task"
	ActionMoveTask      Action = "move_task"
	ActionSetParent     Action = "set_parent"
	ActionDeleteTask    Action = "delete_task"
	ActionAddComment    Action = "add_comment"
	ActionEditComment   Action = "edit_comment"
	ActionDeleteComment Action = "delete_comment"
	ActionCreateProject Action = "create_project"
	ActionUpdateProject Action = "update_project"
	ActionDeleteProject Action = "delete_project"
	ActionCreateSection Action = "create_section"
	ActionRenameSection Action = "rename_section"
	ActionMoveSection   Action = "move_section"
	ActionDeleteSection Action = "delete_section"
	// ActionRestore: something deleted was put back from backups/desk-deleted.jsonl.
	ActionRestore Action = "restore"
)

// TaskFields are the fields a local-only task has (as the MCP tools name them): what the
// errors for the others list as supported.
var TaskFields = []string{"name", "notes", "completed", "due_on", "start_on"}

// ProjectFields are the fields of a local-only project that can be changed.
var ProjectFields = []string{"name", "notes", "color", "archived"}

// ActivityKept is how many activity rows are kept (the newest ones).
const ActivityKept = 500

// NewTask is a local-only task to create. ProjectGID and SectionGID say where (the
// project's first section when SectionGID is ""), ParentGID makes it a subtask (in its
// parent's project); with none of them it goes to the default project (作業メモ).
// NotesMD is the description as Markdown.
type NewTask struct {
	ProjectGID string
	SectionGID string
	ParentGID  string
	Name       string
	NotesMD    string
	DueOn      string
	StartOn    string
	Completed  bool
}

// Check reports what is wrong with nt (its name, its dates).
func (nt NewTask) Check() error {
	if err := checkName(nt.Name); err != nil {
		return err
	}
	return checkDates(nt.StartOn, nt.DueOn, false)
}

// TaskChanges are the fields of a local-only task to change (nil: left as it is; "" clears
// a date). ReadChangedAt, if set, is the task's ChangedAt when the caller read it: when
// it changed since, the store still writes the changes and hands back what it overwrote.
type TaskChanges struct {
	Name      *string
	NotesMD   *string
	DueOn     *string
	StartOn   *string
	Completed *bool

	ReadChangedAt string
}

// Empty reports whether c changes nothing.
func (c TaskChanges) Empty() bool {
	return c.Name == nil && c.NotesMD == nil && c.DueOn == nil && c.StartOn == nil && c.Completed == nil
}

// Check reports what is wrong with c applied to a task whose dates are startOn and dueOn.
func (c TaskChanges) Check(startOn, dueOn string) error {
	if c.Name != nil {
		if err := checkName(*c.Name); err != nil {
			return err
		}
	}
	if c.StartOn != nil {
		startOn = *c.StartOn
	}
	cleared := false
	if c.DueOn != nil {
		dueOn = *c.DueOn
		cleared = *c.DueOn == ""
	}
	return checkDates(startOn, dueOn, cleared)
}

// NewProject is a local-only project to create.
type NewProject struct {
	Name    string
	NotesMD string
	Color   string
}

// Check reports what is wrong with p.
func (p NewProject) Check() error { return checkName(p.Name) }

// ProjectChanges are the fields of a local-only project to change (nil: as it is).
type ProjectChanges struct {
	Name     *string
	NotesMD  *string
	Color    *string
	Archived *bool
}

// Check reports what is wrong with c.
func (c ProjectChanges) Check() error {
	if c.Name != nil {
		return checkName(*c.Name)
	}
	return nil
}

// CheckSectionName reports what is wrong with a section's name.
func CheckSectionName(name string) error { return checkName(name) }

var errEmptyName = errors.New("名前が空です")

func checkName(name string) error {
	if strings.TrimSpace(name) == "" {
		return errEmptyName
	}
	return nil
}

// checkDates: each date is YYYY-MM-DD, and they follow Asana's rules (task.CheckDates), so
// that the task can be sent to Asana later as it is.
func checkDates(startOn, dueOn string, dueCleared bool) error {
	for _, d := range []struct{ name, v string }{{"start_on", startOn}, {"due_on", dueOn}} {
		if d.v == "" {
			continue
		}
		if _, err := time.Parse(time.DateOnly, d.v); err != nil {
			return fmt.Errorf("%s は YYYY-MM-DD で書いてください: %q", d.name, d.v)
		}
	}
	return task.CheckDates(startOn, dueOn, dueCleared)
}
