package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"unicode/utf8"

	"github.com/amasok/asagao/internal/asana/model"
	"github.com/amasok/asagao/internal/domain/outbox"
	"github.com/amasok/asagao/internal/domain/task"
	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/readmodel"
	"github.com/amasok/asagao/internal/termsafe"
)

// ErrNotFound is readmodel.ErrNotFound.
var ErrNotFound = readmodel.ErrNotFound

// ErrNoSuchName is readmodel.ErrNoSuchName: ErrNotFound for a lookup by a name (#236).
var ErrNoSuchName = readmodel.ErrNoSuchName

// notFound reports a lookup's error: only a missing row (sql.ErrNoRows) is ErrNotFound;
// any other error (busy, I/O, a closed store, a cancelled context) is returned as it is,
// so that it is not shown as "not found" (#54). what names the thing looked up.
func notFound(err error, what string) error {
	if errors.Is(err, sql.ErrNoRows) {
		return fmt.Errorf("%s: %w", what, ErrNotFound)
	}
	return fmt.Errorf("%s: %w", what, err)
}

// ErrAmbiguous is readmodel.ErrAmbiguous.
var ErrAmbiguous = readmodel.ErrAmbiguous

// --- views (the JSON shapes returned by the CLI and MCP; keep them stable) ---

// UserRef is readmodel.UserRef (an alias, so that internal/app can use it without
// importing the store).
type UserRef = readmodel.UserRef

// The views below are readmodel's too (aliases, stage c2 of migration-plan.md), so that
// the read ports of internal/app can use them without importing the store.
type (
	MembershipView = readmodel.MembershipView
	TaskSummary    = readmodel.TaskSummary
	StoryView      = readmodel.StoryView
	TaskDetail     = readmodel.TaskDetail
	TaskRef        = readmodel.TaskRef
	SectionView    = readmodel.SectionView
	ProjectView    = readmodel.ProjectView
)

// --- tasks ---

// TaskFilter is readmodel.TaskFilter.
type TaskFilter = readmodel.TaskFilter

var taskColumns = `t.gid, t.name, t.resource_subtype, t.completed, COALESCE(t.completed_at, ''),
	t.due_on, COALESCE(t.due_at, ''), t.start_on, t.assignee_gid, COALESCE(u.name, ''),
	t.parent_gid, COALESCE((SELECT p.name FROM tasks p WHERE p.gid = t.parent_gid), ''),
	t.num_subtasks, t.permalink_url, t.modified_at,
	EXISTS (SELECT 1 FROM outbox o WHERE o.task_gid = t.gid AND ` + stateSQL("o.state", outbox.Marked) + `),
	EXISTS (SELECT 1 FROM outbox o WHERE o.task_gid = t.gid AND ` + stateSQL("o.state", outbox.StateSet{outbox.StateAwaitingApproval}) + `), t.liked, t.num_likes, t.approval_status,
	(SELECT count(*) FROM task_dependencies dp LEFT JOIN tasks bt ON bt.gid = dp.dependency_gid
		LEFT JOIN task_refs br ON br.gid = dp.dependency_gid
		WHERE dp.task_gid = t.gid AND COALESCE(bt.completed, br.completed) = 0),
	t.assignee_section_gid, COALESCE((SELECT ms.name FROM my_task_sections ms WHERE ms.gid = t.assignee_section_gid), ''),
	t.custom_type_gid, COALESCE((SELECT ct.name FROM custom_types ct WHERE ct.gid = t.custom_type_gid), ''),
	t.custom_type_status_gid, COALESCE(cs.name, ''), COALESCE(cs.color, ''), COALESCE(cs.completion_state, '')`

// customStatusJoin joins the status of a task's custom type, for taskColumns.
const customStatusJoin = " LEFT JOIN custom_type_status_options cs ON cs.gid = t.custom_type_status_gid"

func (s *Store) ListTasks(ctx context.Context, f TaskFilter) ([]TaskSummary, error) {
	if f.OnlyLocal() { // agent, none, blocking: no Asana task has them (Issue #296)
		return nil, nil
	}
	var where []string
	var args []any
	add := func(cond string, a ...any) { where = append(where, cond); args = append(args, a...) }
	if f.Blocked { // waiting on a dependency not done (Issue #296, design.md 5.2)
		add(`EXISTS (SELECT 1 FROM task_dependencies dp LEFT JOIN tasks bt ON bt.gid = dp.dependency_gid
			LEFT JOIN task_refs br ON br.gid = dp.dependency_gid
			WHERE dp.task_gid = t.gid AND COALESCE(bt.completed, br.completed) = 0)`)
	}

	if f.WorkspaceGID != "" {
		add("t.workspace_gid = ?", f.WorkspaceGID)
	}
	if len(f.AssigneeGIDs) > 0 {
		cond, a := inList("t.assignee_gid", f.AssigneeGIDs)
		add(cond, a...)
	}
	if f.ProjectGID != "" {
		add("EXISTS (SELECT 1 FROM task_memberships m WHERE m.task_gid = t.gid AND m.project_gid = ?)", f.ProjectGID)
	}
	if f.SectionGID != "" {
		add("EXISTS (SELECT 1 FROM task_memberships m WHERE m.task_gid = t.gid AND m.section_gid = ?)", f.SectionGID)
	}
	if f.ParentGID != "" {
		add("t.parent_gid = ?", f.ParentGID)
	}
	if len(f.ParentGIDs) > 0 {
		cond, a := inList("t.parent_gid", f.ParentGIDs)
		add(cond, a...)
	}
	if f.Subtype != "" {
		add("t.resource_subtype = ?", f.Subtype)
	}
	if f.Completed != nil {
		add("t.completed = ?", *f.Completed)
	}
	if f.DueBefore != "" {
		add("t.due_on <> '' AND t.due_on <= ?", f.DueBefore)
	}
	if f.ModifiedAfter != "" {
		add("t.modified_at >= ?", f.ModifiedAfter)
	}
	if f.DueAfter != "" {
		add("t.due_on <> '' AND t.due_on >= ?", f.DueAfter)
	}
	const tagCond = `EXISTS (SELECT 1 FROM task_tags tt JOIN tags g ON g.gid = tt.tag_gid
			WHERE tt.task_gid = t.gid AND (%s))`
	switch {
	case len(f.Tags) == 0:
	case f.TagsAll: // each of them (Issue #240)
		for _, tag := range f.Tags {
			add(fmt.Sprintf(tagCond, "g.gid = ? OR g.name = ?"), tag, tag)
		}
	default: // any of them
		gids, ga := inList("g.gid", f.Tags)
		names, na := inList("g.name", f.Tags)
		add(fmt.Sprintf(tagCond, gids+" OR "+names), append(ga, na...)...)
	}
	for _, m := range f.Fields { // each field, any of its values
		cond, a := fieldCondition(m.Field, m.Values)
		add(cond, a...)
	}
	for _, term := range strings.Fields(f.Query) {
		cond, a := searchCondition(term)
		add(cond, a...)
	}
	if f.GIDs != nil {
		if len(f.GIDs) == 0 {
			add("0")
		} else {
			a := make([]any, len(f.GIDs))
			for i, g := range f.GIDs {
				a[i] = g
			}
			add("t.gid IN ("+strings.TrimSuffix(strings.Repeat("?,", len(f.GIDs)), ",")+")", a...)
		}
	}

	add("t.gid NOT IN " + deletedTasks) // their delete is queued

	q := "SELECT " + taskColumns + " FROM tasks t LEFT JOIN users u ON u.gid = t.assignee_gid" + customStatusJoin
	// The tasks of a section, a project or a parent are in Asana's order (#51); those
	// whose place is not known come after, as before.
	var place, group string
	var orderArgs []any
	if !f.SortByModified {
		switch {
		case f.SectionGID != "":
			q += " LEFT JOIN task_memberships om ON om.task_gid = t.gid AND om.section_gid = ?"
			args = append([]any{f.SectionGID}, args...)
			place = "om.position"
		case f.ProjectGID != "":
			q += " LEFT JOIN task_memberships om ON om.task_gid = t.gid AND om.project_gid = ?" +
				" LEFT JOIN sections os ON os.gid = om.section_gid"
			args = append([]any{f.ProjectGID}, args...)
			// by section first, as soon as the project has a known place (a place counts
			// within its section only); otherwise all as before
			place, group = "om.position", `CASE WHEN EXISTS (SELECT 1 FROM task_memberships km
				WHERE km.project_gid = ? AND km.position IS NOT NULL) THEN os.position END, `
			orderArgs = []any{f.ProjectGID}
		case f.ParentGID != "" || len(f.ParentGIDs) > 0:
			place = "t.subtask_position"
		}
	}
	q += " WHERE " + strings.Join(where, " AND ")
	switch {
	case f.SortByModified:
		q += " ORDER BY t.modified_at DESC, t.name"
	case place != "":
		q += " ORDER BY " + group + place + " IS NULL, " + place + ", " + listOrder
		args = append(args, orderArgs...)
	default:
		q += " ORDER BY " + listOrder
	}
	if f.Limit > 0 {
		q += fmt.Sprintf(" LIMIT %d", f.Limit)
	}
	return s.queryTasks(ctx, q, args...)
}

// inList is "col IN (?, …)" for vals (not empty) and its arguments.
func inList(col string, vals []string) (string, []any) {
	a := make([]any, len(vals))
	for i, v := range vals {
		a[i] = v
	}
	return col + " IN (" + strings.TrimSuffix(strings.Repeat("?,", len(vals)), ",") + ")", a
}

// searchCondition matches one search term against task name/notes and comment text.
// Terms of 3+ characters use the trigram FTS index; shorter ones (common in Japanese,
// e.g. "新居") use LIKE, which the trigram tokenizer cannot serve.
// System stories ("… added this task to …", "… changed the due date …") are not
// shown as comments, so they are not searched either (#229); stories_fts still
// holds them, the condition leaves them out.
func searchCondition(term string) (string, []any) {
	if utf8.RuneCountInString(term) >= 3 {
		phrase := `"` + strings.ReplaceAll(term, `"`, `""`) + `"`
		return `(t.rowid IN (SELECT rowid FROM tasks_fts WHERE tasks_fts MATCH ?)
			OR t.gid IN (SELECT s.task_gid FROM stories s WHERE s.type <> 'system' AND s.rowid IN
				(SELECT rowid FROM stories_fts WHERE stories_fts MATCH ?)))`, []any{phrase, phrase}
	}
	like := "%" + strings.NewReplacer(`\`, `\\`, "%", `\%`, "_", `\_`).Replace(term) + "%"
	return `(t.name LIKE ? ESCAPE '\' OR t.notes LIKE ? ESCAPE '\'
		OR EXISTS (SELECT 1 FROM stories s WHERE s.task_gid = t.gid AND s.type <> 'system'
			AND s.text LIKE ? ESCAPE '\'))`,
		[]any{like, like, like}
}

func (s *Store) queryTasks(ctx context.Context, q string, args ...any) ([]TaskSummary, error) {
	rows, err := s.db.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	tasks := []TaskSummary{}
	for rows.Next() {
		var t TaskSummary
		var assigneeGID, assigneeName, mySection, mySectionName string
		var customType, customTypeName, customStatus, customStatusName, customStatusColor, customStatusState string
		if err := rows.Scan(&t.GID, &t.Name, &t.ResourceSubtype, &t.Completed, &t.CompletedAt,
			&t.DueOn, &t.DueAt, &t.StartOn, &assigneeGID, &assigneeName,
			&t.ParentGID, &t.ParentName, &t.NumSubtasks, &t.PermalinkURL, &t.ModifiedAt, &t.Pending, &t.AwaitingApproval, &t.Liked, &t.NumLikes,
			&t.ApprovalStatus, &t.OpenDependencies, &mySection, &mySectionName,
			&customType, &customTypeName, &customStatus, &customStatusName, &customStatusColor, &customStatusState); err != nil {
			return nil, err
		}
		if t.ResourceSubtype == task.SubtypeCustom && customType != "" {
			t.CustomType = &readmodel.CustomTypeRef{GID: customType, Name: customTypeName}
			if customStatus != "" {
				t.CustomTypeStatus = &readmodel.CustomTypeStatusView{GID: customStatus, Name: customStatusName, Color: customStatusColor,
					Complete: model.CustomTypeStatusOption{CompletionState: customStatusState}.IsComplete()}
			}
		}
		if mySection != "" && mySectionName != "" {
			t.MySection = &SectionView{GID: mySection, Name: mySectionName}
		}
		if assigneeGID != "" {
			t.Assignee = &UserRef{GID: assigneeGID, Name: assigneeName}
		}
		tasks = append(tasks, t)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return tasks, s.fillRelations(ctx, tasks)
}

// fillRelations loads memberships and tags for the given tasks in two queries per batch.
func (s *Store) fillRelations(ctx context.Context, tasks []TaskSummary) error {
	if len(tasks) == 0 {
		return nil
	}
	idx := make(map[string]*TaskSummary, len(tasks))
	ids := make([]any, len(tasks))
	for i := range tasks {
		tasks[i].Memberships = []MembershipView{}
		tasks[i].Tags = []string{}
		tasks[i].TagColors = []string{}
		idx[tasks[i].GID] = &tasks[i]
		ids[i] = tasks[i].GID
	}
	// in batches: SQLite limits the number of variables in a statement
	for len(ids) > 0 {
		n := min(len(ids), relationBatch)
		if err := s.fillRelationsBatch(ctx, idx, ids[:n]); err != nil {
			return err
		}
		ids = ids[n:]
	}
	return s.fillAncestors(ctx, tasks)
}

// fillAncestors sets the tasks' Ancestors from the cache (#168): one recursive query per
// batch of parents, which follows each parent up at most readmodel.MaxAncestors levels and
// never through a task twice.
func (s *Store) fillAncestors(ctx context.Context, tasks []TaskSummary) error {
	seen := map[string]bool{}
	var parents []any
	for _, t := range tasks {
		if t.ParentGID != "" && !seen[t.ParentGID] {
			seen[t.ParentGID] = true
			parents = append(parents, t.ParentGID)
		}
	}
	// chains[p] is p and its parents, nearest first; the last one's parent is "" at the root
	chains := map[string][]ancestorLink{}
	for len(parents) > 0 {
		n := min(len(parents), relationBatch)
		if err := s.ancestorChains(ctx, parents[:n], chains); err != nil {
			return err
		}
		parents = parents[n:]
	}
	for i := range tasks {
		t := &tasks[i]
		chain := chains[t.ParentGID]
		if t.ParentGID == "" || len(chain) == 0 {
			continue
		}
		partial := chain[len(chain)-1].parent != ""
		for j, l := range chain {
			if l.gid == t.GID { // a loop back to the task itself
				chain, partial = chain[:j], true
				break
			}
		}
		if len(chain) == 0 {
			continue
		}
		refs := make([]TaskRef, len(chain))
		for j, l := range chain {
			refs[len(chain)-1-j] = TaskRef{GID: l.gid, Name: l.name}
		}
		t.Ancestors, t.AncestorsPartial = refs, partial
	}
	return nil
}

type ancestorLink struct{ gid, name, parent string }

// SubtaskTree is what is under roots in the cache (#166), at most readmodel.MaxAncestors
// levels down, never through a task twice; deeper is set when there is more below that.
// The nodes are grouped by parent, each parent's in Asana's order. Tasks whose delete is
// queued are left out (and what is under them).
func (s *Store) SubtaskTree(ctx context.Context, roots []string) (nodes []readmodel.SubtaskNode, deeper bool, err error) {
	for len(roots) > 0 {
		n := min(len(roots), relationBatch)
		args := make([]any, 0, n+1)
		for _, r := range roots[:n] {
			args = append(args, r)
		}
		roots = roots[n:]
		in := "(" + strings.TrimSuffix(strings.Repeat("?,", n), ",") + ")"
		rows, err := s.db.QueryContext(ctx, `WITH RECURSIVE tree(gid, parent, depth, path) AS (
				SELECT t.gid, t.parent_gid, 1, ','||t.parent_gid||','||t.gid||',' FROM tasks t WHERE t.parent_gid IN `+in+`
				UNION ALL
				SELECT t.gid, t.parent_gid, tr.depth + 1, tr.path||t.gid||','
				FROM tree tr JOIN tasks t ON t.parent_gid = tr.gid
				WHERE tr.depth <= ? AND instr(tr.path, ','||t.gid||',') = 0
			)
			SELECT tr.gid, tr.parent, min(tr.depth) FROM tree tr JOIN tasks t ON t.gid = tr.gid
			WHERE t.gid NOT IN `+deletedTasks+`
			GROUP BY tr.gid
			ORDER BY tr.parent, t.subtask_position IS NULL, t.subtask_position, `+listOrder,
			append(args, readmodel.MaxAncestors)...)
		if err != nil {
			return nil, false, err
		}
		for rows.Next() {
			var nd readmodel.SubtaskNode
			if err := rows.Scan(&nd.GID, &nd.ParentGID, &nd.Depth); err != nil {
				rows.Close()
				return nil, false, err
			}
			if nd.Depth > readmodel.MaxAncestors {
				deeper = true
				continue
			}
			nodes = append(nodes, nd)
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return nil, false, err
		}
	}
	return nodes, deeper, nil
}

func (s *Store) ancestorChains(ctx context.Context, parents []any, chains map[string][]ancestorLink) error {
	in := "(" + strings.TrimSuffix(strings.Repeat("?,", len(parents)), ",") + ")"
	rows, err := s.db.QueryContext(ctx, `WITH RECURSIVE chain(start, gid, name, parent, depth, path) AS (
			SELECT t.gid, t.gid, t.name, t.parent_gid, 1, ','||t.gid||',' FROM tasks t WHERE t.gid IN `+in+`
			UNION ALL
			SELECT c.start, p.gid, p.name, p.parent_gid, c.depth + 1, c.path||p.gid||','
			FROM chain c JOIN tasks p ON p.gid = c.parent
			WHERE c.parent != '' AND c.depth < ? AND instr(c.path, ','||p.gid||',') = 0
		)
		SELECT start, gid, name, parent FROM chain ORDER BY start, depth`,
		append(append(make([]any, 0, len(parents)+1), parents...), readmodel.MaxAncestors)...) // parents is a window of the caller's slice: never append to it
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var start string
		var l ancestorLink
		if err := rows.Scan(&start, &l.gid, &l.name, &l.parent); err != nil {
			return err
		}
		chains[start] = append(chains[start], l)
	}
	return rows.Err()
}

// relationBatch is how many tasks fillRelations loads per query (well below SQLite's
// limit on variables, which is 999 in older builds).
const relationBatch = 500

func (s *Store) fillRelationsBatch(ctx context.Context, idx map[string]*TaskSummary, ids []any) error {
	in := "(" + strings.TrimSuffix(strings.Repeat("?,", len(ids)), ",") + ")"

	rows, err := s.db.QueryContext(ctx, `SELECT m.task_gid, m.project_gid, COALESCE(p.name, ''), m.section_gid, COALESCE(sec.name, ''), m.position IS NULL
		FROM task_memberships m
		LEFT JOIN projects p ON p.gid = m.project_gid
		LEFT JOIN sections sec ON sec.gid = m.section_gid
		WHERE m.task_gid IN `+in+` ORDER BY p.name`, ids...)
	if err != nil {
		return err
	}
	for rows.Next() {
		var taskGID string
		var m MembershipView
		if err := rows.Scan(&taskGID, &m.ProjectGID, &m.ProjectName, &m.SectionGID, &m.SectionName, &m.OrderUnknown); err != nil {
			rows.Close()
			return err
		}
		idx[taskGID].Memberships = append(idx[taskGID].Memberships, m)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}

	rows, err = s.db.QueryContext(ctx, `SELECT tt.task_gid, g.name, COALESCE(g.color, '') FROM task_tags tt JOIN tags g ON g.gid = tt.tag_gid
		WHERE tt.task_gid IN `+in+` ORDER BY g.name`, ids...)
	if err != nil {
		return err
	}
	for rows.Next() {
		var taskGID, name, color string
		if err := rows.Scan(&taskGID, &name, &color); err != nil {
			rows.Close()
			return err
		}
		idx[taskGID].Tags = append(idx[taskGID].Tags, name)
		idx[taskGID].TagColors = append(idx[taskGID].TagColors, color)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}
	return s.fillCustomFields(ctx, idx, in, ids)
}

// GetTask returns a task with notes, subtasks and stories from the store.
func (s *Store) GetTask(ctx context.Context, gid string) (*TaskDetail, error) {
	tasks, err := s.queryTasks(ctx, "SELECT "+taskColumns+" FROM tasks t LEFT JOIN users u ON u.gid = t.assignee_gid"+customStatusJoin+" WHERE t.gid = ?", gid)
	if err != nil {
		return nil, err
	}
	if len(tasks) == 0 {
		return nil, fmt.Errorf("task %q: %w", gid, ErrNotFound) // quoted: a space around the gid shows (#236)
	}
	d := &TaskDetail{TaskSummary: tasks[0], Subtasks: []TaskSummary{}, Stories: []StoryView{}}
	if d.Attachments, err = s.taskAttachments(ctx, gid); err != nil {
		return nil, err
	}
	if d.Followers, err = s.TaskFollowers(ctx, gid); err != nil {
		return nil, err
	}
	if d.AwaitingFields, err = awaitingFields(ctx, s.db, gid); err != nil {
		return nil, err
	}
	if d.CustomFields, err = s.taskCustomFields(ctx, gid); err != nil {
		return nil, err
	}
	var projects []string
	for _, m := range d.Memberships {
		projects = append(projects, m.ProjectGID)
	}
	if d.CustomTypes, err = s.CustomTypes(ctx, projects); err != nil {
		return nil, err
	}
	if d.Dependencies, err = s.taskDependencies(ctx, gid, false); err != nil {
		return nil, err
	}
	if d.Dependents, err = s.taskDependencies(ctx, gid, true); err != nil {
		return nil, err
	}
	if err := s.db.QueryRowContext(ctx, `SELECT t.notes, t.html_notes, t.created_at, COALESCE(d.fetched_at, '')
		FROM tasks t LEFT JOIN task_details d ON d.task_gid = t.gid WHERE t.gid = ?`, gid).
		Scan(&d.Notes, &d.HTMLNotes, &d.CreatedAt, &d.DetailsFetchedAt); err != nil {
		return nil, err
	}
	if d.ParentGID != "" {
		var name string
		err := s.db.QueryRowContext(ctx, "SELECT name FROM tasks WHERE gid = ?", d.ParentGID).Scan(&name)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return nil, err
		}
		d.Parent = &TaskRef{GID: d.ParentGID, Name: name}
	}
	if d.Subtasks, err = s.queryTasks(ctx, "SELECT "+taskColumns+
		" FROM tasks t LEFT JOIN users u ON u.gid = t.assignee_gid"+customStatusJoin+" WHERE t.parent_gid = ? AND t.gid NOT IN "+deletedTasks+
		" ORDER BY t.subtask_position IS NULL, t.subtask_position, "+subtaskOrder, gid); err != nil {
		return nil, err
	}

	// A comment whose edit is not sent yet is pending too (#34); a failed edit is not
	// applied (reapplyStoryOps), so its comment shows Asana's text and is not.
	edits, err := resolvedRefs(ctx, s.db, resultPrefixStory, "kind = ? AND "+stateSQL("state", outbox.Reapplied), OpUpdateStory)
	if err != nil {
		return nil, err
	}
	rows, err := s.db.QueryContext(ctx, `SELECT gid, type, resource_subtype, text, created_by_gid, created_by_name, created_at, html_text,
		reactions FROM stories WHERE task_gid = ? ORDER BY created_at`, gid)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var st StoryView
		var byGID, byName, reactions string
		if err := rows.Scan(&st.GID, &st.Type, &st.ResourceSubtype, &st.Text, &byGID, &byName, &st.CreatedAt, &st.HTMLText,
			&reactions); err != nil {
			return nil, err
		}
		edited := edits[st.GID]
		if byGID != "" {
			st.CreatedBy = &UserRef{GID: byGID, Name: byName}
		}
		if reactions != "" {
			// Emoji and names come from Asana: termsafe.Unmarshal drops control characters.
			if err := termsafe.Unmarshal([]byte(reactions), &st.Reactions); err != nil {
				return nil, fmt.Errorf("reactions of comment %s: %w", st.GID, err)
			}
		}
		st.Pending = IsLocalGID(st.GID) || edited
		d.Stories = append(d.Stories, st)
	}
	return d, rows.Err()
}

// --- projects ---

func (s *Store) ListProjects(ctx context.Context, memberOnly bool) ([]ProjectView, error) {
	// Favorites first, in the user's order; then by team (projects without a team last).
	q := `SELECT gid, name, projects.workspace_gid, team_gid, team_name, f.project_gid IS NOT NULL, is_member, archived, permalink_url,
		COALESCE((SELECT status_type FROM status_updates su WHERE su.project_gid = projects.gid ORDER BY created_at DESC LIMIT 1), ''),
		` + fetchedSQL + `,
		` + tasksSyncedSQL + `
		FROM projects LEFT JOIN project_favorites f ON f.project_gid = projects.gid WHERE archived = 0`
	if memberOnly {
		q += " AND is_member = 1"
	}
	q += " ORDER BY f.project_gid IS NULL, f.position, team_name = '', team_name, team_gid, name"
	rows, err := s.db.QueryContext(ctx, q)
	if err != nil {
		return nil, err
	}
	projects := []ProjectView{}
	for rows.Next() {
		var p ProjectView
		var fetched bool
		var synced string
		if err := rows.Scan(&p.GID, &p.Name, &p.WorkspaceGID, &p.TeamGID, &p.TeamName, &p.Favorite, &p.IsMember, &p.Archived, &p.PermalinkURL, &p.Status, &fetched, &synced); err != nil {
			rows.Close()
			return nil, err
		}
		p.Sections = []SectionView{}
		p.Unfetched = !fetched
		if at, _ := parseTasksSynced(synced); fetched && !at.IsZero() {
			p.TasksSyncedAt = &at
		}
		projects = append(projects, p)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	for i := range projects {
		secs, err := s.ProjectSections(ctx, projects[i].GID)
		if err != nil {
			return nil, err
		}
		projects[i].Sections = append(projects[i].Sections, secs...)
	}
	return projects, nil
}

// ProjectSections returns the sections of a project in Asana's order (archived projects
// too; none: empty).
func (s *Store) ProjectSections(ctx context.Context, projectGID string) ([]SectionView, error) {
	rows, err := s.db.QueryContext(ctx, "SELECT gid, name FROM sections WHERE project_gid = ? ORDER BY position", projectGID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	secs := []SectionView{}
	for rows.Next() {
		var sec SectionView
		if err := rows.Scan(&sec.GID, &sec.Name); err != nil {
			return nil, err
		}
		secs = append(secs, sec)
	}
	return secs, rows.Err()
}

// ResolveProject finds a project by gid, exact name, or unique partial name. A name that
// several projects have exactly is refused with ErrAmbiguous naming their gids (Issue
// #157): one of them is not picked.
func (s *Store) ResolveProject(ctx context.Context, arg string) (string, error) {
	var gid string
	err := s.db.QueryRowContext(ctx, "SELECT gid FROM projects WHERE gid = ?", arg).Scan(&gid)
	if err == nil {
		return gid, nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return "", err
	}
	same, err := s.projectsNamed(ctx, arg)
	if err != nil {
		return "", err
	}
	switch len(same) {
	case 1:
		return same[0], nil
	case 0:
	default:
		return "", i18n.Errorf(tProjectAmbiguous,
			arg, strings.Join(same, ", "), ErrAmbiguous)
	}
	like := "%" + strings.NewReplacer(`\`, `\\`, "%", `\%`, "_", `\_`).Replace(arg) + "%"
	rows, err := s.db.QueryContext(ctx, `SELECT gid, name FROM projects WHERE name LIKE ? ESCAPE '\' LIMIT 5`, like)
	if err != nil {
		return "", err
	}
	defer rows.Close()
	var gids, names []string
	for rows.Next() {
		var g, n string
		if err := rows.Scan(&g, &n); err != nil {
			return "", err
		}
		gids, names = append(gids, g), append(names, n)
	}
	switch len(gids) {
	case 0:
		return "", fmt.Errorf("project %q: %w", arg, ErrNoSuchName)
	case 1:
		return gids[0], nil
	}
	return "", fmt.Errorf("project %q matches %s: %w", arg, strings.Join(names, ", "), ErrAmbiguous)
}

// projectsNamed returns the gids of the projects named name exactly (at most 5).
func (s *Store) projectsNamed(ctx context.Context, name string) ([]string, error) {
	rows, err := s.db.QueryContext(ctx, "SELECT gid FROM projects WHERE name = ? ORDER BY gid LIMIT 5", name)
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

// ResolveSection finds a section of a project by gid or exact name. When none matches,
// the error names the project's sections (#236).
func (s *Store) ResolveSection(ctx context.Context, projectGID, arg string) (string, error) {
	var gid string
	err := s.db.QueryRowContext(ctx, "SELECT gid FROM sections WHERE project_gid = ? AND (gid = ? OR name = ?) LIMIT 1",
		projectGID, arg, arg).Scan(&gid)
	if !errors.Is(err, sql.ErrNoRows) {
		return gid, err
	}
	secs, err := s.ProjectSections(ctx, projectGID)
	if err != nil {
		return "", err
	}
	if len(secs) == 0 {
		return "", i18n.Errorf(tSectionNone, arg, ErrNoSuchName)
	}
	names := make([]string, 0, min(len(secs), maxNamesListed))
	for _, sec := range secs[:min(len(secs), maxNamesListed)] {
		names = append(names, fmt.Sprintf("%q", sec.Name))
	}
	if len(secs) > maxNamesListed {
		names = append(names, "…")
	}
	return "", i18n.Errorf(tSectionNotFound, arg, strings.Join(names, ", "), ErrNoSuchName)
}

// maxNamesListed is how many names an error lists at most (the rest is "…").
const maxNamesListed = 30

// ResolveMove finds the project and section for moving a task. project may be empty when the
// task is in exactly one project; section is a gid or exact name.
func (s *Store) ResolveMove(ctx context.Context, taskGID, project, section string) (projectGID, sectionGID string, err error) {
	if projectGID, err = s.resolveMoveProject(ctx, taskGID, project); err != nil {
		return "", "", err
	}
	sectionGID, err = s.ResolveSection(ctx, projectGID, section)
	return projectGID, sectionGID, err
}

// resolveMoveProject picks the project of task taskGID to move it in: project (a name or
// gid), or the only project the task is in.
func (s *Store) resolveMoveProject(ctx context.Context, taskGID, project string) (projectGID string, err error) {
	d, err := s.GetTask(ctx, taskGID)
	if err != nil {
		return "", err
	}
	switch {
	case project != "":
		return s.ResolveProject(ctx, project)
	case len(d.Memberships) == 1:
		return d.Memberships[0].ProjectGID, nil
	case len(d.Memberships) == 0:
		return "", i18n.Errorf(tTaskNoProject, taskGID)
	default:
		return "", i18n.Errorf(tTaskManyProjects, taskGID)
	}
}

// ListUsers returns known users (workspace members and people seen on tasks), me first.
func (s *Store) ListUsers(ctx context.Context) ([]UserRef, error) {
	me, err := s.SyncState(ctx, keyMeGID)
	if err != nil {
		return nil, err
	}
	rows, err := s.db.QueryContext(ctx, `SELECT gid, CASE WHEN name <> '' THEN name ELSE email END FROM users
		WHERE name <> '' OR email <> '' ORDER BY gid = ? DESC, name`, me)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	users := []UserRef{}
	for rows.Next() {
		var u UserRef
		if err := rows.Scan(&u.GID, &u.Name); err != nil {
			return nil, err
		}
		users = append(users, u)
	}
	return users, rows.Err()
}

// UserContact is readmodel.UserContact.
type UserContact = readmodel.UserContact

// ListUserContacts returns known users with their name and email, me first.
func (s *Store) ListUserContacts(ctx context.Context) ([]UserContact, error) {
	me, err := s.SyncState(ctx, keyMeGID)
	if err != nil {
		return nil, err
	}
	rows, err := s.db.QueryContext(ctx, `SELECT gid, name, email FROM users
		WHERE name <> '' OR email <> '' ORDER BY gid = ? DESC, name`, me)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	users := []UserContact{}
	for rows.Next() {
		var u UserContact
		if err := rows.Scan(&u.GID, &u.Name, &u.Email); err != nil {
			return nil, err
		}
		users = append(users, u)
	}
	return users, rows.Err()
}

// ResolveUser turns "me", "none"/"" (unassigned), a gid, or a unique (partial) name or
// email into a user gid ("" for unassigned). A numeric gid of a user not in the store yet
// is passed through as is.
func (s *Store) ResolveUser(ctx context.Context, arg string) (string, error) {
	switch arg {
	case "", "none":
		return "", nil
	case "me":
		return s.MeGID(ctx)
	}
	like := "%" + strings.NewReplacer(`\`, `\\`, "%", `\%`, "_", `\_`).Replace(arg) + "%"
	rows, err := s.db.QueryContext(ctx, `SELECT gid, name FROM users
		WHERE gid = ? OR name = ? OR email = ? OR name LIKE ? ESCAPE '\' OR email LIKE ? ESCAPE '\' LIMIT 5`,
		arg, arg, arg, like, like)
	if err != nil {
		return "", err
	}
	defer rows.Close()
	var gids, names []string
	for rows.Next() {
		var g, n string
		if err := rows.Scan(&g, &n); err != nil {
			return "", err
		}
		if g == arg || n == arg {
			return g, nil
		}
		gids, names = append(gids, g), append(names, n)
	}
	switch {
	case len(gids) == 0 && isGID(arg):
		return arg, nil
	case len(gids) == 0:
		return "", fmt.Errorf("user %q: %w", arg, ErrNoSuchName)
	case len(gids) == 1:
		return gids[0], nil
	}
	return "", fmt.Errorf("user %q matches %s: %w", arg, strings.Join(names, ", "), ErrAmbiguous)
}

// TagCount is readmodel.TagCount.
type TagCount = readmodel.TagCount

// ListTags returns the workspace tags (with how many tasks use them), ordered by name.
func (s *Store) ListTags(ctx context.Context) ([]TagCount, error) {
	return s.queryTags(ctx, "")
}

// GetTag returns one tag of the cache (with how many tasks use it).
func (s *Store) GetTag(ctx context.Context, gid string) (TagCount, error) {
	tags, err := s.queryTags(ctx, "WHERE g.gid = ?", gid)
	if err != nil {
		return TagCount{}, err
	}
	if len(tags) == 0 {
		return TagCount{}, fmt.Errorf("tag %s: %w", gid, ErrNotFound)
	}
	return tags[0], nil
}

func (s *Store) queryTags(ctx context.Context, where string, args ...any) ([]TagCount, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT g.gid, g.name, g.color, COALESCE(SUM(t.completed = 0), 0), COUNT(t.gid)
		FROM tags g LEFT JOIN task_tags tt ON tt.tag_gid = g.gid LEFT JOIN tasks t ON t.gid = tt.task_gid
		`+where+` GROUP BY g.gid ORDER BY g.name`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	tags := []TagCount{}
	for rows.Next() {
		var t TagCount
		if err := rows.Scan(&t.GID, &t.Name, &t.Color, &t.Open, &t.Total); err != nil {
			return nil, err
		}
		tags = append(tags, t)
	}
	return tags, rows.Err()
}

// MeGID returns the logged-in user's gid recorded by the last sync.
// Me returns the logged-in user recorded by the last sync.
func (s *Store) Me(ctx context.Context) (UserRef, error) {
	gid, err := s.MeGID(ctx)
	if err != nil {
		return UserRef{}, err
	}
	u := UserRef{GID: gid}
	err = s.db.QueryRowContext(ctx, "SELECT name FROM users WHERE gid = ?", gid).Scan(&u.Name)
	if errors.Is(err, sql.ErrNoRows) {
		err = nil
	}
	return u, err
}

// DefaultWorkspace returns the only (or first) workspace, for creating tasks outside a project.
func (s *Store) DefaultWorkspace(ctx context.Context) (string, error) {
	var gid string
	err := s.db.QueryRowContext(ctx, "SELECT gid FROM workspaces ORDER BY name LIMIT 1").Scan(&gid)
	if errors.Is(err, sql.ErrNoRows) {
		return "", i18n.Errorf(tNoWorkspaceYet)
	}
	return gid, err
}

// ProjectWorkspace returns the workspace of a cached project ("" if it is not cached).
func (s *Store) ProjectWorkspace(ctx context.Context, projectGID string) (string, error) {
	var gid string
	err := s.db.QueryRowContext(ctx, "SELECT workspace_gid FROM projects WHERE gid = ?", projectGID).Scan(&gid)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	return gid, err
}

// FirstSection returns the first section of a project ("" if it has none).
func (s *Store) FirstSection(ctx context.Context, projectGID string) (string, error) {
	return firstSection(ctx, s.db, projectGID)
}

func firstSection(ctx context.Context, q dbQuerier, projectGID string) (string, error) {
	var gid string
	err := q.QueryRowContext(ctx, "SELECT gid FROM sections WHERE project_gid = ? ORDER BY position LIMIT 1", projectGID).Scan(&gid)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	return gid, err
}

func (s *Store) MeGID(ctx context.Context) (string, error) {
	gid, err := s.SyncState(ctx, keyMeGID)
	if err == nil && gid == "" {
		return "", i18n.Errorf(tNoMe)
	}
	return gid, err
}

// isGID reports whether s looks like an Asana gid (digits only).
func isGID(s string) bool {
	return s != "" && strings.Trim(s, "0123456789") == ""
}
