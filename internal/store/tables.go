package store

import (
	"context"
	"database/sql"
	"slices"
)

// tableOwner is whose data a table keeps.
type tableOwner string

const (
	ownerAsana    tableOwner = "asana"    // the cache of Asana, and what is on its way there
	ownerGitHub   tableOwner = "github"   // the cache of GitHub, and the links to it
	ownerDesk     tableOwner = "desk"     // the local-only data
	ownerWatch    tableOwner = "watch"    // the watching agents, and what was asked of them
	ownerApproval tableOwner = "approval" // the agents' changes waiting for the user
)

// tableReset is what a reset (ResetUpTo) does with a table.
type tableReset int

const (
	resetEmpties tableReset = iota + 1 // deletes every row
	resetSome                          // has its own steps in ResetUpTo (why says which rows go)
	resetKeeps
)

// tableEntry is one table of the schema.
type tableEntry struct {
	name  string
	owner tableOwner
	reset tableReset
	// project and workspace are the columns with the project and the workspace a row goes
	// with: pruneProjects and PruneWorkspaces delete the rows of one gone in Asana.
	project, workspace string
	// why a reset does not simply empty an Asana table (or empties another's), or why its
	// rows do not go with their project or workspace.
	why string
}

// tables lists every table of the schema (a test compares them): a new one says here whose
// it is and what a reset does with it. In the order a reset empties them, children first;
// deleting tasks and stories also clears the full-text indexes (triggers).
var tables = slices.Concat([]tableEntry{
	{name: "task_memberships", owner: ownerAsana, reset: resetEmpties, project: "project_gid"},
	{name: "task_tags", owner: ownerAsana, reset: resetEmpties},
	{name: "task_followers", owner: ownerAsana, reset: resetEmpties},
	{name: "task_details", owner: ownerAsana, reset: resetEmpties},
	{name: "attachments", owner: ownerAsana, reset: resetEmpties},
	{name: "stories", owner: ownerAsana, reset: resetEmpties},
	{name: "time_entries", owner: ownerAsana, reset: resetEmpties},
	{name: "task_custom_fields", owner: ownerAsana, reset: resetEmpties},
	{name: "project_custom_fields", owner: ownerAsana, reset: resetEmpties, project: "project_gid"},
	{name: "workspace_custom_fields", owner: ownerAsana, reset: resetEmpties, workspace: "workspace_gid"},
	{name: "custom_fields", owner: ownerAsana, reset: resetEmpties},
	{name: "project_custom_types", owner: ownerAsana, reset: resetEmpties, project: "project_gid"},
	{name: "custom_type_status_options", owner: ownerAsana, reset: resetEmpties},
	{name: "custom_types", owner: ownerAsana, reset: resetEmpties},
	{name: "task_dependencies", owner: ownerAsana, reset: resetEmpties},
	{name: "task_refs", owner: ownerAsana, reset: resetEmpties},
	{name: "tasks", owner: ownerAsana, reset: resetEmpties,
		why: "a task can be in other projects, or be mine: PruneTasks decides which go"},
	{name: "sections", owner: ownerAsana, reset: resetEmpties, project: "project_gid"},
	{name: "my_task_sections", owner: ownerAsana, reset: resetEmpties, workspace: "workspace_gid"},
	{name: "project_members", owner: ownerAsana, reset: resetEmpties, project: "project_gid"},
	{name: "project_favorites", owner: ownerAsana, reset: resetEmpties, project: "project_gid", workspace: "workspace_gid"},
	{name: "project_overviews", owner: ownerAsana, reset: resetEmpties, project: "project_gid"},
	{name: "status_updates", owner: ownerAsana, reset: resetEmpties, project: "project_gid"},
	{name: "projects", owner: ownerAsana, reset: resetEmpties, project: "gid",
		why: "PruneWorkspaces deletes a workspace's by pruneProjects, with their rows"},
	{name: "teams", owner: ownerAsana, reset: resetEmpties, workspace: "workspace_gid"},
	{name: "tags", owner: ownerAsana, reset: resetEmpties,
		why: "a task kept can still have a tag of the workspace gone"},
	{name: "users", owner: ownerAsana, reset: resetEmpties},
	{name: "notifications", owner: ownerAsana, reset: resetEmpties, workspace: "workspace_gid"},
	{name: "goal_supports", owner: ownerAsana, reset: resetEmpties}, // (PruneWorkspaces, by its goal)
	{name: "goals", owner: ownerAsana, reset: resetEmpties, workspace: "workspace_gid"},
	{name: "time_periods", owner: ownerAsana, reset: resetEmpties, workspace: "workspace_gid"},
	{name: "portfolio_items", owner: ownerAsana, reset: resetEmpties},
	{name: "portfolios", owner: ownerAsana, reset: resetEmpties,
		why: "one can be in a portfolio kept: prunePortfolios decides which go"},
	{name: "workspaces", owner: ownerAsana, reset: resetEmpties, workspace: "gid"},
	{name: "sync_state", owner: ownerAsana, reset: resetEmpties},

	// what is on its way out, of every place in one table
	{name: "discarded_changes", owner: ownerAsana, reset: resetSome,
		why: "place 'asana' only, before the unsent changes the reset drops are recorded in it"},
	{name: "outbox", owner: ownerAsana, reset: resetSome,
		why: "place 'asana' only, after each entry is recorded in discarded_changes; GitHub's changes stay"},
	{name: "asana_changes", owner: ownerAsana, reset: resetKeeps,
		why: "who reads the changes by seq goes on after a reset; setChangesAccountTx empties it for another account"},
	{name: "asana_changes_meta", owner: ownerAsana, reset: resetKeeps,
		why: "whose asana_changes are, to tell another account"},
	{name: "comment_confirms_used", owner: ownerAsana, reset: resetKeeps,
		why: "a confirm token writes once, also after a reset; it has no text, only a hash and a gid"},
	{name: "tasks_fts", owner: ownerAsana, reset: resetKeeps, why: "emptied by the triggers of tasks"},
	{name: "stories_fts", owner: ownerAsana, reset: resetKeeps, why: "emptied by the triggers of stories"},

	{name: "approvals", owner: ownerApproval, reset: resetSome,
		why: "dropEmptyApprovalsTx ends those left with no entry"},

	{name: "agent_chat_turns", owner: ownerWatch, reset: resetEmpties, why: "as agent_chats"},
	{name: "agent_chats", owner: ownerWatch, reset: resetEmpties,
		why: "the conversations with the agent sum up the old account's tasks (Issue #262)"},
	{name: "agent_requests", owner: ownerWatch, reset: resetEmpties,
		why: "what the user asked a watching agent does too (Issue #361)"},
	{name: "agent_watchers", owner: ownerWatch, reset: resetKeeps, why: "the agents go on watching"},
}, deskTables, gitHubTables, linkTables)

// emptyTablesTx deletes the rows of every table a reset empties.
func emptyTablesTx(ctx context.Context, tx *sql.Tx) error {
	return emptyTablesOfTx(ctx, tx, func(tableEntry) bool { return true })
}

// emptyTablesOfTx deletes the rows of the tables a reset empties that of names: all of them
// for a reset, the conversations' for a logout (DeleteAgentChats).
func emptyTablesOfTx(ctx context.Context, tx *sql.Tx, of func(tableEntry) bool) error {
	for _, e := range tables {
		if e.reset != resetEmpties || !of(e) {
			continue
		}
		if _, err := tx.ExecContext(ctx, "DELETE FROM "+e.name); err != nil {
			return err
		}
	}
	return nil
}

// deleteRowsOfTx deletes the rows whose column (column of the entry; "" = none) is gid.
func deleteRowsOfTx(ctx context.Context, tx *sql.Tx, column func(tableEntry) string, gid string) error {
	for _, e := range tables {
		c := column(e)
		if c == "" {
			continue
		}
		if _, err := tx.ExecContext(ctx, "DELETE FROM "+e.name+" WHERE "+c+" = ?", gid); err != nil {
			return err
		}
	}
	return nil
}
