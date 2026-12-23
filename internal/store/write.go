package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/amasok/asagao/internal/asana/model"
)

func (s *Store) UpsertUser(ctx context.Context, u model.User) error {
	if err := webWrite(ctx); err != nil {
		return err
	}
	_, err := s.db.ExecContext(ctx, `INSERT INTO users(gid, name, email) VALUES(?, ?, ?)
		ON CONFLICT(gid) DO UPDATE SET name = excluded.name, email = excluded.email`,
		u.GID, u.Name, u.Email)
	return err
}

func (s *Store) UpsertWorkspaces(ctx context.Context, ws []model.Workspace) error {
	return s.tx(ctx, func(tx *sql.Tx) error {
		for _, w := range ws {
			if _, err := tx.ExecContext(ctx, `INSERT INTO workspaces(gid, name, is_organization) VALUES(?, ?, ?)
				ON CONFLICT(gid) DO UPDATE SET name = excluded.name, is_organization = excluded.is_organization`,
				w.GID, w.Name, w.IsOrganization); err != nil {
				return err
			}
		}
		return nil
	})
}

// UpsertProjects stores projects of a workspace. meGID marks the projects the user is a member of.
func (s *Store) UpsertProjects(ctx context.Context, workspaceGID string, ps []model.Project, meGID string) error {
	return s.tx(ctx, func(tx *sql.Tx) error {
		for _, p := range ps {
			isMember := slices.ContainsFunc(p.Members, func(r model.Ref) bool { return r.GID == meGID })
			if p.Members != nil {
				if _, err := tx.ExecContext(ctx, "DELETE FROM project_members WHERE project_gid = ?", p.GID); err != nil {
					return err
				}
				for _, u := range p.Members {
					if _, err := tx.ExecContext(ctx, `INSERT INTO users(gid, name) VALUES(?, ?)
						ON CONFLICT(gid) DO UPDATE SET name = CASE WHEN excluded.name <> '' THEN excluded.name ELSE users.name END`, u.GID, u.Name); err != nil {
						return err
					}
					if _, err := tx.ExecContext(ctx, "INSERT OR IGNORE INTO project_members(project_gid, user_gid) VALUES(?, ?)", p.GID, u.GID); err != nil {
						return err
					}
				}
			}
			var teamGID, teamName, ownerGID string
			if p.Team != nil {
				teamGID, teamName = p.Team.GID, p.Team.Name
			}
			if p.Owner != nil {
				ownerGID = p.Owner.GID
				if _, err := tx.ExecContext(ctx, `INSERT INTO users(gid, name) VALUES(?, ?)
					ON CONFLICT(gid) DO UPDATE SET name = CASE WHEN excluded.name <> '' THEN excluded.name ELSE users.name END`, p.Owner.GID, p.Owner.Name); err != nil {
					return err
				}
			}
			if _, err := tx.ExecContext(ctx, `INSERT INTO projects
				(gid, workspace_gid, name, archived, color, notes, html_notes, owner_gid, start_on, due_on,
				 team_gid, team_name, is_member, permalink_url, modified_at)
				VALUES(?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
				ON CONFLICT(gid) DO UPDATE SET
					workspace_gid = excluded.workspace_gid, name = excluded.name, archived = excluded.archived,
					color = excluded.color, notes = excluded.notes, html_notes = excluded.html_notes,
					owner_gid = excluded.owner_gid, start_on = excluded.start_on, due_on = excluded.due_on,
					team_gid = excluded.team_gid, team_name = excluded.team_name, is_member = excluded.is_member,
					permalink_url = excluded.permalink_url, modified_at = excluded.modified_at`,
				p.GID, workspaceGID, p.Name, p.Archived, p.Color, p.Notes, p.HTMLNotes, ownerGID, p.StartOn, p.DueOn,
				teamGID, teamName, isMember, p.PermalinkURL, formatTime(p.ModifiedAt)); err != nil {
				return err
			}
		}
		return reapplyProjectUpdates(ctx, tx) // unsent local edits stay until they are sent
	})
}

// ReplaceSections replaces all sections of a project, keeping Asana's order.
func (s *Store) ReplaceSections(ctx context.Context, projectGID string, secs []model.Section) error {
	return s.tx(ctx, func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, "DELETE FROM sections WHERE project_gid = ?", projectGID); err != nil {
			return err
		}
		for i, sec := range secs {
			if _, err := tx.ExecContext(ctx, "INSERT INTO sections(gid, project_gid, name, position) VALUES(?, ?, ?, ?)",
				sec.GID, projectGID, sec.Name, i); err != nil {
				return err
			}
		}
		return reapplySectionOps(ctx, tx, projectGID)
	})
}

// Writing many tasks (a pull of a large project) holds the write lock for a while, and
// another process's write (TUI, MCP server) waits for it for at most busy_timeout, then
// fails as busy (#55). UpsertTasks writes them in transactions of about writeSlice at most
// and, between two of them, leaves the lock free for writeYield: longer than SQLite's busy
// handler sleeps between two tries (100ms at most), so a writer that waits gets it.
var (
	writeSlice = busyTimeout / 10
	writeYield = 150 * time.Millisecond
)

// SetTaskWriteSlicesForTest makes UpsertTasks write in transactions of about slice (0: one
// task each) with yield between them, until the returned function restores them. It is for
// tests of other packages that need a few tasks written in several transactions.
func SetTaskWriteSlicesForTest(slice, yield time.Duration) (restore func()) {
	oldSlice, oldYield := writeSlice, writeYield
	writeSlice, writeYield = slice, yield
	return func() { writeSlice, writeYield = oldSlice, oldYield }
}

// UpsertTasks stores tasks with their memberships, tags and assignee.
//
// Many tasks are written in several transactions (see writeSlice): if it fails or ctx is
// cancelled, the tasks before the failure are stored and the rest are not. Each task is
// stored whole or not at all, and storing the same tasks again gives the same result, so a
// pull that failed is simply done again; what a sync records of its progress (events
// tokens, the last sync, pruning by what it fetched) waits until all tasks are written.
func (s *Store) UpsertTasks(ctx context.Context, tasks []model.Task) error {
	return s.upsertTasks(ctx, tasks, nil)
}

// upsertTasks is UpsertTasks, recording the changes to my tasks as rec says (nil: none;
// UpsertPulledTasks) in the transaction of each task.
func (s *Store) upsertTasks(ctx context.Context, tasks []model.Task, rec *pullRecord) error {
	for len(tasks) > 0 {
		err := s.tx(ctx, func(tx *sql.Tx) error {
			start := time.Now()
			links := false // (whether the record looks for references, Issue #319 design 5.4)
			if rec != nil {
				var err error
				if links, err = anyLinksTx(ctx, tx); err != nil {
					return err
				}
			}
			for i, t := range tasks {
				if i > 0 && time.Since(start) >= writeSlice {
					tasks = tasks[i:]
					return nil
				}
				var err error
				if rec != nil {
					err = upsertPulledTaskTx(ctx, tx, t, rec, links)
				} else {
					err = upsertTaskTx(ctx, tx, t)
				}
				if err != nil {
					return err
				}
			}
			tasks = nil
			return nil
		})
		if err != nil {
			return err
		}
		if len(tasks) > 0 {
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-time.After(writeYield):
			}
		}
	}
	return nil
}

// upsertTaskTx stores one task and reapplies its unsent local edits, which win over what
// the server returned until they are pushed.
func upsertTaskTx(ctx context.Context, tx *sql.Tx, t model.Task) error {
	if err := upsertTask(ctx, tx, t); err != nil {
		return err
	}
	if err := reapplyUpdates(ctx, tx, t.GID); err != nil {
		return err
	}
	if err := reapplyTagOps(ctx, tx, t.GID); err != nil {
		return err
	}
	if err := reapplyRelationOps(ctx, tx, t.GID); err != nil {
		return err
	}
	if err := reapplyCustomFieldOps(ctx, tx, t.GID); err != nil {
		return err
	}
	if err := reapplySetParent(ctx, tx, t.GID); err != nil {
		return err
	}
	return reapplyDependencyOps(ctx, tx, t.GID)
}

func upsertTask(ctx context.Context, tx *sql.Tx, t model.Task) error {
	var assignee, workspace, parent string
	if t.Assignee != nil {
		assignee = t.Assignee.GID
		if _, err := tx.ExecContext(ctx, `INSERT INTO users(gid, name) VALUES(?, ?)
			ON CONFLICT(gid) DO UPDATE SET name = CASE WHEN excluded.name <> '' THEN excluded.name ELSE users.name END`,
			t.Assignee.GID, t.Assignee.Name); err != nil {
			return err
		}
	}
	if t.Workspace != nil {
		workspace = t.Workspace.GID
	}
	if t.Parent != nil {
		parent = t.Parent.GID
	}
	subtype := t.ResourceSubtype
	if subtype == "" {
		subtype = "default_task"
	}
	// A task whose columns are all as stored is not written (#223): writing name and notes
	// again runs the full-text trigger (tasks_fts_au) for nothing. Any column that differs
	// writes them all, as before; modified_at alone is not trusted, as Asana does not always
	// move it (a renamed section).
	if _, err := tx.ExecContext(ctx, `INSERT INTO tasks
		(gid, workspace_gid, name, notes, resource_subtype, completed, completed_at, assignee_gid,
		 due_on, due_at, start_on, parent_gid, num_subtasks, permalink_url, created_at, modified_at, html_notes)
		VALUES(?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(gid) DO UPDATE SET
			workspace_gid = excluded.workspace_gid, name = excluded.name, notes = excluded.notes,
			html_notes = excluded.html_notes,
			resource_subtype = excluded.resource_subtype, completed = excluded.completed,
			completed_at = excluded.completed_at, assignee_gid = excluded.assignee_gid,
			due_on = excluded.due_on, due_at = excluded.due_at, start_on = excluded.start_on,
			subtask_position = CASE WHEN tasks.parent_gid = excluded.parent_gid THEN tasks.subtask_position END,
			parent_gid = excluded.parent_gid, num_subtasks = excluded.num_subtasks,
			permalink_url = excluded.permalink_url, created_at = excluded.created_at,
			modified_at = excluded.modified_at
		WHERE tasks.workspace_gid IS NOT excluded.workspace_gid OR tasks.name IS NOT excluded.name
			OR tasks.notes IS NOT excluded.notes OR tasks.html_notes IS NOT excluded.html_notes
			OR tasks.resource_subtype IS NOT excluded.resource_subtype OR tasks.completed IS NOT excluded.completed
			OR tasks.completed_at IS NOT excluded.completed_at OR tasks.assignee_gid IS NOT excluded.assignee_gid
			OR tasks.due_on IS NOT excluded.due_on OR tasks.due_at IS NOT excluded.due_at
			OR tasks.start_on IS NOT excluded.start_on OR tasks.parent_gid IS NOT excluded.parent_gid
			OR tasks.num_subtasks IS NOT excluded.num_subtasks OR tasks.permalink_url IS NOT excluded.permalink_url
			OR tasks.created_at IS NOT excluded.created_at OR tasks.modified_at IS NOT excluded.modified_at`,
		t.GID, workspace, t.Name, t.Notes, subtype, t.Completed, formatTimePtr(t.CompletedAt), assignee,
		t.DueOn, formatTimePtr(t.DueAt), t.StartOn, parent, t.NumSubtasks, t.PermalinkURL,
		formatTime(t.CreatedAt), formatTime(t.ModifiedAt), t.HTMLNotes); err != nil {
		return err
	}

	// A task keeps its place in a section it stays in (#51); the listings of the order
	// (SetSectionTaskOrder, ...) bring Asana's.
	places, err := memberPlaces(ctx, tx, t.GID)
	if err != nil {
		return err
	}
	// The same projects in the same sections are left as they are (#223): writing them
	// again would give the same rows, places included.
	if !sameMemberships(places, t.Memberships) {
		if _, err := tx.ExecContext(ctx, "DELETE FROM task_memberships WHERE task_gid = ?", t.GID); err != nil {
			return err
		}
		for _, m := range t.Memberships {
			if m.Project == nil {
				continue
			}
			var section string
			if m.Section != nil {
				section = m.Section.GID
			}
			var position sql.NullInt64
			if p, ok := places[m.Project.GID]; ok && p.section == section {
				position = p.position
			}
			if _, err := tx.ExecContext(ctx, "INSERT OR REPLACE INTO task_memberships(task_gid, project_gid, section_gid, position) VALUES(?, ?, ?, ?)",
				t.GID, m.Project.GID, section, position); err != nil {
				return err
			}
		}
	}

	if _, err := tx.ExecContext(ctx, "UPDATE tasks SET liked = ?, num_likes = ? WHERE gid = ? AND (liked IS NOT ? OR num_likes IS NOT ?)",
		t.Liked, t.NumLikes, t.GID, t.Liked, t.NumLikes); err != nil {
		return err
	}
	if !t.Partial { // fetched without the optional fields: keep what is known
		if _, err := tx.ExecContext(ctx, "UPDATE tasks SET approval_status = ? WHERE gid = ? AND approval_status IS NOT ?", t.ApprovalStatus, t.GID, t.ApprovalStatus); err != nil {
			return err
		}
		if !t.NoCustomType { // fetched without its custom type: keep what is known
			if err := upsertTaskCustomType(ctx, tx, t); err != nil {
				return err
			}
		}
	}
	if err := upsertTaskDependencies(ctx, tx, t); err != nil {
		return err
	}
	if t.Followers != nil {
		if _, err := tx.ExecContext(ctx, "DELETE FROM task_followers WHERE task_gid = ?", t.GID); err != nil {
			return err
		}
		for _, f := range t.Followers {
			if _, err := tx.ExecContext(ctx, `INSERT INTO users(gid, name) VALUES(?, ?)
				ON CONFLICT(gid) DO UPDATE SET name = CASE WHEN excluded.name <> '' THEN excluded.name ELSE users.name END`,
				f.GID, f.Name); err != nil {
				return err
			}
			if _, err := tx.ExecContext(ctx, "INSERT OR IGNORE INTO task_followers(task_gid, user_gid) VALUES(?, ?)", t.GID, f.GID); err != nil {
				return err
			}
		}
	}
	if err := upsertTaskCustomFields(ctx, tx, t); err != nil {
		return err
	}
	if err := upsertAssigneeSection(ctx, tx, t, workspace); err != nil {
		return err
	}
	// The same tags are left as they are (#223).
	same, err := sameTaskTags(ctx, tx, t.GID, t.Tags)
	if err != nil {
		return err
	}
	if !same {
		if _, err := tx.ExecContext(ctx, "DELETE FROM task_tags WHERE task_gid = ?", t.GID); err != nil {
			return err
		}
	}
	tagWS := workspace
	if tagWS == "" {
		for _, m := range t.Memberships {
			if m.Project == nil {
				continue
			}
			if err := tx.QueryRowContext(ctx, "SELECT workspace_gid FROM projects WHERE gid = ?", m.Project.GID).Scan(&tagWS); err == nil && tagWS != "" {
				break
			}
		}
	}
	for _, tag := range t.Tags {
		if _, err := tx.ExecContext(ctx, `INSERT INTO tags(gid, name, workspace_gid) VALUES(?, ?, ?)
			ON CONFLICT(gid) DO UPDATE SET name = excluded.name,
				workspace_gid = CASE WHEN excluded.workspace_gid <> '' THEN excluded.workspace_gid ELSE tags.workspace_gid END`,
			tag.GID, tag.Name, tagWS); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, "INSERT OR IGNORE INTO task_tags(task_gid, tag_gid) VALUES(?, ?)", t.GID, tag.GID); err != nil {
			return err
		}
	}
	if len(t.Tags) > 0 {
		gids := make([]string, len(t.Tags))
		for i, tag := range t.Tags {
			gids[i] = tag.GID
		}
		return reapplyTagEdits(ctx, tx, gids...)
	}
	return nil
}

// memberPlace is a task's section of a project, and its place there.
type memberPlace struct {
	section  string
	position sql.NullInt64
}

// memberPlaces maps the projects of a task to its section and place there.
func memberPlaces(ctx context.Context, tx *sql.Tx, gid string) (map[string]memberPlace, error) {
	rows, err := tx.QueryContext(ctx, "SELECT project_gid, section_gid, position FROM task_memberships WHERE task_gid = ?", gid)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]memberPlace{}
	for rows.Next() {
		var project string
		var p memberPlace
		if err := rows.Scan(&project, &p.section, &p.position); err != nil {
			return nil, err
		}
		out[project] = p
	}
	return out, rows.Err()
}

// sameMemberships reports whether ms puts the task in the projects and sections of places,
// and no other (a project listed twice: the last one, as INSERT OR REPLACE keeps it).
func sameMemberships(places map[string]memberPlace, ms []model.Membership) bool {
	want := map[string]string{}
	for _, m := range ms {
		if m.Project == nil {
			continue
		}
		var section string
		if m.Section != nil {
			section = m.Section.GID
		}
		want[m.Project.GID] = section
	}
	if len(want) != len(places) {
		return false
	}
	for project, section := range want {
		if p, ok := places[project]; !ok || p.section != section {
			return false
		}
	}
	return true
}

// sameTaskTags reports whether the task has exactly the tags in tags.
func sameTaskTags(ctx context.Context, tx *sql.Tx, gid string, tags []model.Ref) (bool, error) {
	rows, err := tx.QueryContext(ctx, "SELECT tag_gid FROM task_tags WHERE task_gid = ?", gid)
	if err != nil {
		return false, err
	}
	defer rows.Close()
	have := map[string]bool{}
	for rows.Next() {
		var tag string
		if err := rows.Scan(&tag); err != nil {
			return false, err
		}
		have[tag] = true
	}
	if err := rows.Err(); err != nil {
		return false, err
	}
	want := map[string]bool{}
	for _, tag := range tags {
		want[tag.GID] = true
	}
	if len(want) != len(have) {
		return false, nil
	}
	for tag := range want {
		if !have[tag] {
			return false, nil
		}
	}
	return true, nil
}

func formatTime(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	return t.UTC().Format(time.RFC3339)
}

func formatTimePtr(t *time.Time) any {
	if t == nil || t.IsZero() {
		return nil
	}
	return t.UTC().Format(time.RFC3339)
}

// ReplaceStories replaces the stories (comments and activity) of a task and records the fetch
// time. fetchedAt is when the fetch started: the list may be older than what was stored
// meanwhile, so these stay (#40):
//
//   - comments posted offline ("local:" gids), until they are sent;
//   - stories created at or after fetchedAt that the list does not have: a comment sent
//     (ReplaceLocalStory) while the list was being read. The next fetch drops them if
//     they were deleted in Asana after all.
//
// Comments with an edit or a delete queued (update_story, delete_story) keep the local
// text or stay deleted until it is sent.
func (s *Store) ReplaceStories(ctx context.Context, taskGID string, stories []model.Story, fetchedAt time.Time) error {
	return s.tx(ctx, func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, `DELETE FROM stories WHERE task_gid = ? AND gid NOT LIKE 'local:%'
			AND NOT (created_at <> '' AND created_at >= ?)`, taskGID, formatTime(fetchedAt)); err != nil {
			return err
		}
		for _, st := range stories {
			var byGID, byName string
			if st.CreatedBy != nil {
				byGID, byName = st.CreatedBy.GID, st.CreatedBy.Name
			}
			// A story kept above may be in the list too (an upsert keeps the full-text index right).
			if _, err := tx.ExecContext(ctx, `INSERT INTO stories
				(gid, task_gid, type, resource_subtype, text, created_by_gid, created_by_name, created_at, html_text, reactions)
				VALUES(?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
				ON CONFLICT(gid) DO UPDATE SET task_gid = excluded.task_gid, type = excluded.type,
					resource_subtype = excluded.resource_subtype, text = excluded.text, created_by_gid = excluded.created_by_gid,
					created_by_name = excluded.created_by_name, created_at = excluded.created_at, html_text = excluded.html_text,
					reactions = excluded.reactions`,
				st.GID, taskGID, st.Type, st.ResourceSubtype, st.Text, byGID, byName, formatTime(st.CreatedAt), st.HTMLText,
				reactionsJSON(st.ReactionSummary)); err != nil {
				return err
			}
		}
		// Edits and deletes of comments not sent yet are what the user sees (#34).
		if err := reapplyStoryOps(ctx, tx, taskGID); err != nil {
			return err
		}
		_, err := tx.ExecContext(ctx, `INSERT INTO task_details(task_gid, fetched_at) VALUES(?, ?)
			ON CONFLICT(task_gid) DO UPDATE SET fetched_at = excluded.fetched_at`, taskGID, formatTime(fetchedAt))
		return err
	})
}

// ProjectTaskTree returns the gids of the cached tasks of a project, with their subtasks at
// every level: what a full sync keeps of a project it could not fetch (#222).
func (s *Store) ProjectTaskTree(ctx context.Context, projectGID string) ([]string, error) {
	rows, err := s.db.QueryContext(ctx, `WITH RECURSIVE tree(gid) AS (
			SELECT task_gid FROM task_memberships WHERE project_gid = ?
			UNION
			SELECT t.gid FROM tasks t JOIN tree ON t.parent_gid = tree.gid
		) SELECT gid FROM tree`, projectGID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var gids []string
	for rows.Next() {
		var g string
		if err := rows.Scan(&g); err != nil {
			return nil, err
		}
		gids = append(gids, g)
	}
	return gids, rows.Err()
}

// PruneTasks deletes tasks that a full sync did not return (deleted in Asana, moved out of
// synced projects, or completed before the retention window). Subtasks of kept tasks are kept.
// The WHERE clauses below are task.MayPrune and task.RememberRef, in one DELETE
// (TestPruneTasksFollowsTaskRules checks that they agree).
func (s *Store) PruneTasks(ctx context.Context, keep map[string]bool) (int64, error) {
	var deleted int64
	err := s.tx(ctx, func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, "CREATE TEMP TABLE IF NOT EXISTS keep_tasks(gid TEXT PRIMARY KEY)"); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, "DELETE FROM keep_tasks"); err != nil {
			return err
		}
		for gid := range keep {
			if _, err := tx.ExecContext(ctx, "INSERT OR IGNORE INTO keep_tasks(gid) VALUES(?)", gid); err != nil {
				return err
			}
		}
		// Tasks linked by a dependency stay known by name and state (task_refs).
		if _, err := tx.ExecContext(ctx, `INSERT OR REPLACE INTO task_refs(gid, name, completed, resource_subtype)
			SELECT gid, name, completed, resource_subtype FROM tasks
			WHERE gid NOT IN (SELECT gid FROM keep_tasks) AND gid NOT IN (SELECT task_gid FROM outbox)
			  AND (gid IN (SELECT dependency_gid FROM task_dependencies) OR gid IN (SELECT task_gid FROM task_dependencies))`); err != nil {
			return err
		}
		res, err := tx.ExecContext(ctx, `DELETE FROM tasks
			WHERE gid NOT IN (SELECT gid FROM keep_tasks)
			  AND gid NOT IN (SELECT task_gid FROM outbox)
			  AND (parent_gid = '' OR parent_gid NOT IN (SELECT gid FROM keep_tasks))`)
		if err != nil {
			return err
		}
		if deleted, err = res.RowsAffected(); err != nil {
			return fmt.Errorf("prune tasks: %w", err)
		}
		_, err = tx.ExecContext(ctx, "DROP TABLE keep_tasks")
		return err
	})
	return deleted, err
}

// DeleteGoneTasks removes tasks Asana says are deleted or no longer visible to us, with
// their subtasks. Like PruneTasks, a task with queued changes is kept (sending them finds
// out it is gone, see sync.dropGone), and tasks linked by a dependency stay known by name.
func (s *Store) DeleteGoneTasks(ctx context.Context, gids []string) (int64, error) {
	if len(gids) == 0 {
		return 0, nil
	}
	b, err := json.Marshal(gids)
	if err != nil {
		return 0, err
	}
	const sub = `WITH RECURSIVE sub(gid) AS (
			SELECT value FROM json_each(?1) UNION SELECT t.gid FROM tasks t JOIN sub ON t.parent_gid = sub.gid) `
	var deleted int64
	err = s.tx(ctx, func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, sub+`INSERT OR REPLACE INTO task_refs(gid, name, completed, resource_subtype)
			SELECT gid, name, completed, resource_subtype FROM tasks
			WHERE gid IN (SELECT gid FROM sub) AND gid NOT IN (SELECT task_gid FROM outbox)
			  AND (gid IN (SELECT dependency_gid FROM task_dependencies) OR gid IN (SELECT task_gid FROM task_dependencies))`, string(b)); err != nil {
			return err
		}
		// the tasks of mine that go are recorded (task_removed, Issue #279)
		goneGIDs, err := queryStrings(ctx, tx, sub+`SELECT gid FROM tasks
			WHERE gid IN (SELECT gid FROM sub) AND gid NOT IN (SELECT task_gid FROM outbox)`, string(b))
		if err != nil {
			return err
		}
		if err := noteRemoved(ctx, tx, goneGIDs); err != nil {
			return err
		}
		res, err := tx.ExecContext(ctx, sub+`DELETE FROM tasks
			WHERE gid IN (SELECT gid FROM sub) AND gid NOT IN (SELECT task_gid FROM outbox)`, string(b))
		if err != nil {
			return err
		}
		if deleted, err = res.RowsAffected(); err != nil {
			return fmt.Errorf("delete gone tasks: %w", err)
		}
		return nil
	})
	return deleted, err
}

// projectKeys lists, for each per-project key prefix, the SQL condition that tells a
// project's key from other keys with the same prefix ({gid} is the part after the prefix).
var projectKeys = []struct{ prefix, isProject string }{
	{keyCustomFields, "1"},
	{keyCustomTypes, "1"},
	{keyCustomFieldsRefused, "1"},
	{keyEvents, "1"},
	{keyProjectTasks, "1"},
	{keyProjectTasksSynced, "1"},
	{keyTaskOrder, "1"},
	{keyProjectFieldsLocked, "1"},
	// Asana gids are digits: a GitHub Project's ("gh:…") or a local project's ("desk:…") keys
	// are kept (they are not in projects; #260), as are "my" and "inbox".
	{keyGroupBy, "{gid} GLOB '[0-9]*'"},
	{keyCollapsed, "{gid} GLOB '[0-9]*'"},
	{keyCardFields, "{gid} GLOB '[0-9]*'"},
}

// PruneProjects deletes projects (and their sections) of a workspace that are no longer returned.
func (s *Store) PruneProjects(ctx context.Context, workspaceGID string, keep []model.Project) error {
	return s.tx(ctx, func(tx *sql.Tx) error {
		return pruneProjects(ctx, tx, workspaceGID, keep)
	})
}

func pruneProjects(ctx context.Context, tx *sql.Tx, workspaceGID string, keep []model.Project) error {
	rows, err := tx.QueryContext(ctx, "SELECT gid FROM projects WHERE workspace_gid = ?", workspaceGID)
	if err != nil {
		return err
	}
	var stale []string
	for rows.Next() {
		var gid string
		if err := rows.Scan(&gid); err != nil {
			rows.Close()
			return err
		}
		if !slices.ContainsFunc(keep, func(p model.Project) bool { return p.GID == gid }) {
			stale = append(stale, gid)
		}
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}
	for _, gid := range stale {
		for _, q := range []string{
			"DELETE FROM sections WHERE project_gid = ?",
			"DELETE FROM project_members WHERE project_gid = ?",
			"DELETE FROM status_updates WHERE project_gid = ?",
			"DELETE FROM project_custom_fields WHERE project_gid = ?",
			"DELETE FROM task_memberships WHERE project_gid = ?",
			"DELETE FROM project_favorites WHERE project_gid = ?",
			"DELETE FROM project_overviews WHERE project_gid = ?",
			"DELETE FROM projects WHERE gid = ?",
		} {
			if _, err := tx.ExecContext(ctx, q, gid); err != nil {
				return err
			}
		}
	}
	return pruneProjectKeys(ctx, tx)
}

// pruneProjectKeys deletes the per-project sync_state keys of projects no longer in the
// store, including those left behind by versions that did not delete them (the custom
// fields are fetched again, and a list's collapsed groups reset, if the project comes back).
func pruneProjectKeys(ctx context.Context, tx *sql.Tx) error {
	for _, k := range projectKeys {
		gidPart := "substr(key, " + strconv.Itoa(len(k.prefix)+1) + ")"
		cond := strings.ReplaceAll(k.isProject, "{gid}", gidPart)
		if _, err := tx.ExecContext(ctx, `DELETE FROM sync_state
			WHERE substr(key, 1, ?) = ? AND `+cond+` AND `+gidPart+` NOT IN (SELECT gid FROM projects)`,
			len(k.prefix), k.prefix); err != nil {
			return err
		}
	}
	return nil
}

// PruneWorkspaces deletes the workspaces (with their projects and the projects' keys) that
// are not in keep, the workspaces Asana returned. An empty keep is ignored: an account
// always has a workspace, so it would only mean a broken answer.
func (s *Store) PruneWorkspaces(ctx context.Context, keep []model.Workspace) error {
	if len(keep) == 0 {
		return nil
	}
	return s.tx(ctx, func(tx *sql.Tx) error {
		rows, err := tx.QueryContext(ctx, "SELECT gid FROM workspaces")
		if err != nil {
			return err
		}
		var stale []string
		for rows.Next() {
			var gid string
			if err := rows.Scan(&gid); err != nil {
				rows.Close()
				return err
			}
			if !slices.ContainsFunc(keep, func(w model.Workspace) bool { return w.GID == gid }) {
				stale = append(stale, gid)
			}
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return err
		}
		for _, gid := range stale {
			if err := pruneProjects(ctx, tx, gid, nil); err != nil {
				return err
			}
			for _, q := range []string{
				"DELETE FROM teams WHERE workspace_gid = ?",
				"DELETE FROM project_favorites WHERE workspace_gid = ?",
				"DELETE FROM sync_state WHERE key = '" + keyTeams + "' || ?",
				"DELETE FROM sync_state WHERE key = '" + keyMyTasks + "' || ?",
				"DELETE FROM goal_supports WHERE goal_gid IN (SELECT gid FROM goals WHERE workspace_gid = ?)",
				"DELETE FROM goals WHERE workspace_gid = ?",
				"DELETE FROM time_periods WHERE workspace_gid = ?",
				"UPDATE portfolios SET mine = 0 WHERE workspace_gid = ?",
				"DELETE FROM sync_state WHERE key IN ('" + keyGoals + "' || ?1, '" + keyPortfolios + "' || ?1, '" + keyUserTaskList + "' || ?1, '" + keyWorkspaceCustomFields + "' || ?1)",
				"DELETE FROM sync_state WHERE key GLOB '" + keyPlanUnavailable + "*:' || ?", // its 402s (planKey)
				"DELETE FROM workspaces WHERE gid = ?",
			} {
				if _, err := tx.ExecContext(ctx, q, gid); err != nil {
					return err
				}
			}
		}
		if len(stale) > 0 {
			return prunePortfolios(ctx, tx)
		}
		return nil
	})
}

// UpsertUsers stores workspace members.
func (s *Store) UpsertUsers(ctx context.Context, users []model.User) error {
	return s.tx(ctx, func(tx *sql.Tx) error {
		for _, u := range users {
			if _, err := tx.ExecContext(ctx, `INSERT INTO users(gid, name, email) VALUES(?, ?, ?)
				ON CONFLICT(gid) DO UPDATE SET name = excluded.name,
					email = CASE WHEN excluded.email <> '' THEN excluded.email ELSE users.email END`,
				u.GID, u.Name, u.Email); err != nil {
				return err
			}
		}
		return nil
	})
}

// AddUsers caches users found in Asana by name (typeahead, Issue #36) that the cache does
// not have yet. A user already cached is left as it is (the found record may lack the
// email). It returns how many were added.
func (s *Store) AddUsers(ctx context.Context, users []model.User) (int, error) {
	added := 0
	err := s.tx(ctx, func(tx *sql.Tx) error {
		added = 0
		for _, u := range users {
			if u.GID == "" {
				continue
			}
			res, err := tx.ExecContext(ctx, `INSERT INTO users(gid, name, email) VALUES(?, ?, ?)
				ON CONFLICT(gid) DO NOTHING`, u.GID, u.Name, u.Email)
			if err != nil {
				return err
			}
			if n, err := res.RowsAffected(); err != nil {
				return err
			} else if n > 0 {
				added++
			}
		}
		return nil
	})
	return added, err
}
