package tui

import (
	"github.com/amasok/asagao/internal/domain/pullreq"
	"github.com/amasok/asagao/internal/readmodel"
)

// listState is the state of the task list: its rows, the cursor, what narrows it and
// the tasks marked in it. The board and the timeline show the same rows.
type listState struct {
	rows   []row // the rows shown: all minus collapsed groups
	all    []row // every row
	cursor int   // index into rows; always on a task row when any exist
	// colsCache: the columns last made for all (listcols.go, Issue #271)
	colsCache *listColsCache
	offset    int
	top       bool // the cursor was put to the top, not on its heading, by what is listed (toTop)
	// lines draws one line per task (', list_lines, remembered as layoutState.ListLines);
	// false: two lines per task, the default (openspec tui-charm design-2.md 4 章)
	lines bool
	seq   int // drops stale task loads
	// scope is the scope whose tasks are in all (to tell a reload from a switch).
	scope string

	// collapsible groups (collapse.go): the keys of the groups collapsed, and the scope
	// they were loaded for
	collapsed      map[string]bool
	collapsedScope string
	expanded       map[string]bool   // tasks whose subtasks are shown under them (subtasks.go)
	marked         map[string]bool   // gids of the tasks marked (bulk.go)
	selectAfter    string            // gid to select after the next load (e.g. a created task)
	grouping       groupings         // what the project's rows are grouped by, one axis or two (grouping.go)
	dest           map[string]string // where the local-only tasks being sent go (desk.go)
	pulls          map[string]pullreq.Badge
	// anchors: what hangs on the Asana tasks of the list on this computer (anchor.go)
	anchors map[string]readmodel.DeskAnchorSummary

	// what narrows the list
	// (narrow.go: several of each, Issue #240; the tags and the assignees by gid)
	filter filterMode
	where  listWhere // whose tasks: only where they mix (whereApplies, Issue #270)
	// localWhere is where's of the local projects (their local tasks, the Asana ones listed
	// by reference; Issue #313), kept apart: Asana's "Asana だけ" does not empty them
	localWhere listWhere
	// deskAssignee and deskDeps narrow the local-only tasks by their own assignee ("me",
	// "agent", "none"; "" all) and their links ("blocked", "blocking", "blocking_agent"),
	// where local-only tasks are listed (deskFilterApplies, Issue #296)
	deskAssignee, deskDeps string
	tagFilters             []namedGID
	tagsAll                bool // the tags all on a task, not any of them
	fieldFilters           []fieldFilter
	assigneeFilters        []namedGID             // not used on My Tasks
	saved                  *readmodel.SavedSearch // the saved search shown (searches.go)
	viewCols               map[string]viewColumns // by project: what its chosen view shows (views.go, Issue #271)
}

// toTop puts the cursor on the first task once the list is read again with other tasks.
func (s *listState) toTop() { s.cursor, s.offset, s.top = 0, 0, true }
