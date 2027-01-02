package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/amasok/asagao/internal/domain/approval"
	"github.com/amasok/asagao/internal/domain/outbox"
	"github.com/amasok/asagao/internal/readmodel"
	"github.com/amasok/asagao/internal/termsafe"
)

// What the screens read of the approvals of the agents' writes (Issue #246 段 2b,
// design-tui.md): the list of the approvals, and the fields of a task an entry awaiting
// approval changes (marked ⏳; a human edit of one starts from Asana's value, 6 章).

// maxListedApprovals is how many approvals done or discarded a list with all adds.
const maxListedApprovals = 200

// approvalListCols are the columns listApprovals reads: the item, how many of its entries
// were sent (a failed one's) and its reason (only its first line is kept, for the TUI). Why
// one being sent waits is the note of its delete (Issue #341).
var approvalListCols = `id, scope, kind, summary, fingerprint, created_by, created_at,
	CASE WHEN building = 2 AND state = 'awaiting_approval' THEN 'build_failed' ELSE state END,
	CASE WHEN state = 'sending' THEN COALESCE((SELECT last_error FROM outbox WHERE approval_id = approvals.id
		AND kind = 'delete_task' AND ` + stateSQL("state", outbox.StateSet{OpPending}) + ` AND last_error <> '' ORDER BY approval_seq LIMIT 1), '') ELSE reason END,
	mismatch, sealed_at <> '',
	max(op_count, (SELECT count(*) FROM outbox WHERE approval_id = approvals.id)), rationale <> '', edited_by <> '',
	(SELECT count(*) FROM outbox WHERE approval_id = approvals.id AND ` + stateSQL("state", outbox.StateSet{outbox.StateSent}) + `), lane`

// readLane is an approval's lane as the store keeps it, read back: one that is not
// approval.ValidLane (the store written to directly) is read as no lane (Issue #303
// design.md 2.4), never shown.
func readLane(lane string) string {
	if !approval.ValidLane(lane) {
		return ""
	}
	return lane
}

// ListApprovals returns the approvals awaiting the user, being sent, held or failed, the
// oldest first; with all, also the last approvals done, discarded, taken back (abandoned)
// or whose batch failed to be built (state approval.StateBuildFailed), the newest first,
// up to 200. A batch's approval being built is never listed, nor one that failed to be
// without all: neither may be approved (Issue #294, design-batch.md 3 章).
func (s *Store) ListApprovals(ctx context.Context, all bool) ([]readmodel.ApprovalItem, error) {
	cols := approvalListCols
	items, err := s.listApprovals(ctx, `SELECT `+cols+` FROM approvals WHERE state IN (?, ?, ?, ?) AND building = 0 ORDER BY created_at, id`,
		approval.StateAwaiting, approval.StateSending, approval.StateHeld, approval.StateFailed)
	if err != nil {
		return nil, err
	}
	if err := describeApprovals(ctx, s.db, items); err != nil {
		return nil, err
	}
	if all {
		ended, err := s.listApprovals(ctx, `SELECT `+cols+` FROM approvals WHERE state IN (?, ?, ?) OR (building = 2 AND state = ?)
			ORDER BY created_at DESC, id DESC LIMIT ?`,
			approval.StateDone, approval.StateDiscarded, approval.StateAbandoned, approval.StateAwaiting, maxListedApprovals)
		if err != nil {
			return nil, err
		}
		items = append(items, ended...)
	}
	return items, s.nameScopes(ctx, items)
}

// ListBuildFailedApprovals returns the batches' approvals that failed to be built (state
// approval.StateBuildFailed), the oldest first: the TUI lists them for the user to see and
// discard (Issue #294, design-batch.md 3 章). They are never approved.
func (s *Store) ListBuildFailedApprovals(ctx context.Context) ([]readmodel.ApprovalItem, error) {
	items, err := s.listApprovals(ctx, `SELECT `+approvalListCols+` FROM approvals WHERE building = ? AND state = ? ORDER BY created_at, id`,
		approval.BuildFailed, approval.StateAwaiting)
	if err != nil {
		return nil, err
	}
	if err := describeApprovals(ctx, s.db, items); err != nil {
		return nil, err
	}
	return items, s.nameScopes(ctx, items)
}

// describeApprovals puts in items what each changes, for the TUI's list: the name Asana has
// of the first thing, how many others, its project and how many fields.
//
// It reads everything of all of them at once: the TUI reads the list again at every change,
// and the number of queries must not grow with the approvals.
func describeApprovals(ctx context.Context, q dbQuerier, items []readmodel.ApprovalItem) error {
	if len(items) == 0 {
		return nil
	}
	ids := make([]string, len(items))
	for i, it := range items {
		ids[i] = it.ID
	}
	js, err := json.Marshal(ids)
	if err != nil {
		return err
	}
	all, err := opsWhere(ctx, q, nil, "approval_id IN (SELECT value FROM json_each(?))", string(js))
	if err != nil {
		return err
	}
	byID := map[string][]Op{}
	for _, op := range all { // (in the order they were queued)
		byID[op.ApprovalID] = append(byID[op.ApprovalID], op)
	}
	var gids []string
	for _, ops := range byID {
		gids = append(gids, ops[0].TaskGID)
	}
	names, err := asanaNamesOf(ctx, q, gids)
	if err != nil {
		return err
	}
	for i := range items {
		it := &items[i]
		ops := byID[it.ID]
		targets := map[string]bool{}
		for _, op := range ops {
			targets[op.TaskGID] = true
			it.Places += placesOf(op)
		}
		if len(ops) == 0 {
			continue
		}
		it.Others = len(targets) - 1
		n := names[ops[0].TaskGID]
		it.Target, it.Where = n.name, n.where
	}
	return nil
}

// placesOf is how many fields op changes, as the TUI counts them (1 for what has none).
func placesOf(op Op) int {
	if op.Kind != OpUpdateTask && op.Kind != OpUpdateProject {
		return 1
	}
	keys := map[string]bool{}
	for k := range outbox.PayloadFields(op) {
		keys[approval.FieldKey(k)] = true
	}
	return max(1, len(keys))
}

// asanaName is the name Asana has of something and a project it is in.
type asanaName struct{ name, where string }

// asanaNamesOf are the names Asana has of gids (not one an entry awaiting approval gives it
// in the cache), each with a project it is in, cleaned with termsafe. Those Asana does not
// have are left out (the summary says they are made).
func asanaNamesOf(ctx context.Context, q dbQuerier, gids []string) (map[string]asanaName, error) {
	gids = slices.DeleteFunc(slices.Clone(gids), IsLocalGID)
	if len(gids) == 0 {
		return nil, nil
	}
	js, err := json.Marshal(gids)
	if err != nil {
		return nil, err
	}
	ops, err := opsWhere(ctx, q, nil, "task_gid IN (SELECT value FROM json_each(?)) AND approval_id <> '' AND state = ?",
		string(js), outbox.StateAwaitingApproval)
	if err != nil {
		return nil, err
	}
	awaited := map[string][]Op{}
	for _, op := range ops { // (in the order they were queued)
		awaited[op.TaskGID] = append(awaited[op.TaskGID], op)
	}
	rows, err := q.QueryContext(ctx, `SELECT DISTINCT g.value, COALESCE((SELECT name FROM tasks WHERE gid = g.value),
			(SELECT name FROM sections WHERE gid = g.value), (SELECT name FROM projects WHERE gid = g.value), ''),
		COALESCE((SELECT p.name FROM task_memberships m JOIN projects p ON p.gid = m.project_gid
			WHERE m.task_gid = g.value ORDER BY p.name LIMIT 1), '')
		FROM json_each(?) g`, string(js))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]asanaName{}
	for rows.Next() {
		var g string
		var n asanaName
		if err := rows.Scan(&g, &n.name, &n.where); err != nil {
			return nil, err
		}
		if f, ok := fieldsAwaited(awaited[g])["name"]; ok {
			n.name, _ = f.Base.(string)
		} else if was, ok := renameAwaited(awaited[g]); ok {
			n.name = was
		}
		out[g] = asanaName{name: termsafe.String(n.name), where: termsafe.String(n.where)}
	}
	return out, rows.Err()
}

// renameAwaited is the name something that is no task (a section: a task's is one of its
// fields, fieldsAwaited) had before the entries ops, awaiting approval, that rename it: the
// oldest one's base (ok false: none).
func renameAwaited(ops []Op) (name string, ok bool) {
	for _, op := range ops { // (in the order they were queued)
		if op.Kind == OpUpdateTask || op.Kind == OpSetCustomField {
			continue
		}
		if _, renames := outbox.PayloadFields(op)["name"]; !renames {
			continue
		}
		if n, ok := op.Base["name"].(string); ok {
			return n, true
		}
	}
	return "", false
}

// ApprovalOutside returns what is not approval id's but would go with it when it is
// discarded (entryClosureTx): other approvals' or the user's entries naming a task it
// creates, local subtasks of one, each named as the cache has it. What becomes of each
// (Fate) is found by discarding it and putting everything back.
func (s *Store) ApprovalOutside(ctx context.Context, id string) ([]readmodel.ApprovalOutside, error) {
	var outside []readmodel.ApprovalOutside
	err := s.tx(ctx, func(tx *sql.Tx) error {
		var err error
		if _, outside, err = entryClosureTx(ctx, tx, id, nil); err != nil || len(outside) == 0 {
			return err
		}
		ds, err := s.cancelApprovalOpsTx(discardingApproval(ctx), tx, id, time.Now())
		if err != nil {
			return err
		}
		off := map[string]int{} // by task, told once: with the first that names it
		for _, d := range ds {
			if d.NotKept() && !slices.ContainsFunc(outside, func(o readmodel.ApprovalOutside) bool { return o.GID == d.TaskGID && o.Op == string(d.Kind) }) {
				off[d.TaskGID]++
			}
		}
		for i := range outside {
			o := &outside[i]
			kind := OpCreateTask // (a local subtask)
			if o.Kind == readmodel.OutsideEntry {
				kind = Kind(o.Op)
			}
			if o.Fate = readmodel.FateOf(ds, kind, o.GID); o.Fate == readmodel.FateReturned {
				o.Off = off[o.GID]
				delete(off, o.GID)
			}
		}
		return errPutBack
	})
	if errors.Is(err, errPutBack) {
		err = nil
	}
	return outside, err
}

// nameScopes puts in items the cached name of their workspace.
func (s *Store) nameScopes(ctx context.Context, items []readmodel.ApprovalItem) error {
	var gids []string
	for _, it := range items {
		gids = append(gids, it.Scope)
	}
	names, err := s.ApprovalNames(ctx, gids)
	if err != nil {
		return err
	}
	for i := range items {
		items[i].ScopeName = names[items[i].Scope]
	}
	return nil
}

// ApprovalNames returns the cached names of the people and workspaces gids (an approval's
// entries name them by gid: an assignee, a mention, a workspace); a gid not cached is left
// out. The names are cleaned with termsafe (an agent may have put them in the cache).
//
// A create's custom fields (Issue #280) are named too: a gid of a custom field is its
// name, a gid of an option of one the option's name.
func (s *Store) ApprovalNames(ctx context.Context, gids []string) (map[string]string, error) {
	out := map[string]string{}
	var fieldNames map[string]string // custom fields and their options (read once, when needed)
	for _, g := range gids {
		if _, done := out[g]; done || g == "" {
			continue
		}
		var name sql.NullString
		err := s.db.QueryRowContext(ctx, `SELECT COALESCE((SELECT NULLIF(name, '') FROM users WHERE gid = ?1),
			(SELECT NULLIF(name, '') FROM workspaces WHERE gid = ?1))`, g).Scan(&name)
		if err != nil {
			return nil, err
		}
		if name.Valid {
			out[g] = termsafe.String(name.String)
			continue
		}
		if fieldNames == nil {
			defs, err := loadFieldDefs(ctx, s.db)
			if err != nil {
				return nil, err
			}
			fieldNames = map[string]string{}
			for _, d := range defs {
				for _, o := range d.Options {
					fieldNames[o.GID] = o.Name
				}
			}
			for fg, d := range defs { // (a field's own gid first)
				fieldNames[fg] = d.Name
			}
		}
		if n, ok := fieldNames[g]; ok && n != "" {
			out[g] = termsafe.String(n)
		}
	}
	return out, nil
}

// maxRefPeople is how many people an approval's screen names: an agent writes the mentions,
// and the screens compare each name with the texts and with the others.
const maxRefPeople = 500

// refPeople puts in out the names of the users people, and which of them are alike.
func (s *Store) refPeople(ctx context.Context, people []string, out *readmodel.ApprovalRefNames) error {
	asked := map[string]bool{}
	for _, g := range people {
		if len(asked) == maxRefPeople {
			break
		}
		if g != "" {
			asked[g] = true
		}
	}
	if len(asked) == 0 {
		return nil
	}
	type user struct{ gid, name string }
	var users []user // by name: the names that start with one come right after it
	rows, err := s.db.QueryContext(ctx, "SELECT gid, name FROM users")
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var g, n string
		if err := rows.Scan(&g, &n); err != nil {
			return err
		}
		n = termsafe.String(n)
		name := strings.Trim(n, " ")
		if name == "" {
			continue
		}
		users = append(users, user{g, name})
		if asked[g] {
			out.People[g] = n
		}
	}
	if err := rows.Err(); err != nil {
		return err
	}
	byName := func(u user, name string) int { return strings.Compare(u.name, name) }
	slices.SortFunc(users, func(a, b user) int { return byName(a, b.name) })
	for g, n := range out.People {
		name := strings.Trim(n, " ")
		at, _ := slices.BinarySearchFunc(users, name, byName) // (the first of that name)
		for _, u := range users[at:min(at+2, len(users))] {   // (one of the two may be g itself)
			if u.gid != g && strings.HasPrefix(u.name, name) {
				out.Alike[g] = true
			}
		}
	}
	return nil
}

// ApprovalRefNames returns the cached names of the users people (no workspace nor custom
// field that has such a gid) and, apart, those Asana has of the projects, sections and
// tasks places (asanaNamesOf: not one a change awaiting approval gives). What is not cached
// is left out; the names are cleaned with termsafe. Alike are those of people whose name
// another cached user has, or has one that starts with it. Only the first maxRefPeople of
// people are looked up: the others are left out too, and so shown by their gids.
func (s *Store) ApprovalRefNames(ctx context.Context, people, places []string) (readmodel.ApprovalRefNames, error) {
	out := readmodel.ApprovalRefNames{People: map[string]string{}, Places: map[string]string{}, Alike: map[string]bool{}}
	if err := s.refPeople(ctx, people, &out); err != nil {
		return out, err
	}
	found, err := asanaNamesOf(ctx, s.db, places)
	if err != nil {
		return out, err
	}
	for g, n := range found {
		if n.name != "" {
			out.Places[g] = n.name
		}
	}
	return out, nil
}

// GetApproval returns what the store keeps of approval id for the read path (ErrNotFound
// when there is none): its record and entries, what was read back, when it ended, and the
// name Asana has of each task its entries change.
func (s *Store) GetApproval(ctx context.Context, id string) (readmodel.ApprovalSource, error) {
	var src readmodel.ApprovalSource
	rec, err := s.GetApprovalRecord(ctx, id)
	if err != nil {
		return src, err
	}
	src.Record = rec
	if src.Results, src.Mismatch, err = s.ApprovalResults(ctx, id); err != nil {
		return src, err
	}
	if err := s.db.QueryRowContext(ctx, "SELECT finished_at FROM approvals WHERE id = ?", id).Scan(&src.FinishedAt); err != nil {
		return src, err
	}
	src.TaskNames = map[string]string{}
	for _, op := range rec.Ops {
		if _, done := src.TaskNames[op.TaskGID]; done || op.TaskGID == "" {
			continue
		}
		name, err := targetName(ctx, s.db, op)
		if err != nil {
			return src, err
		}
		fields, err := awaitingFields(ctx, s.db, op.TaskGID)
		if err != nil {
			return src, err
		}
		if f, ok := fields["name"]; ok { // the cache has an agent's name, not Asana's
			name, _ = f.Base.(string)
		}
		src.TaskNames[op.TaskGID] = name
	}
	return src, nil
}

func (s *Store) listApprovals(ctx context.Context, q string, args ...any) ([]readmodel.ApprovalItem, error) {
	rows, err := s.db.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var items []readmodel.ApprovalItem
	for rows.Next() {
		it := readmodel.ApprovalItem{Tool: readmodel.ApprovalTool}
		if err := rows.Scan(&it.ID, &it.Scope, &it.Kind, &it.Summary, &it.Fingerprint, &it.CreatedBy, &it.CreatedAt, &it.State,
			&it.Reason, &it.Mismatch, &it.Sealed, &it.Ops, &it.HasRationale, &it.Edited, &it.SentOps, &it.Lane); err != nil {
			return nil, err
		}
		it.Lane = readLane(it.Lane)
		if it.State != approval.StateHeld && it.State != approval.StateFailed && it.State != approval.StateSending {
			it.Reason = ""
		}
		items = append(items, it)
	}
	return items, rows.Err()
}

// awaitingFields returns the fields of task gid that an entry awaiting approval changes,
// by readmodel.AwaitingKey, with the base it was queued over: the oldest entry's, which is
// Asana's value before any of them (nil when there is none).
func awaitingFields(ctx context.Context, q dbQuerier, gid string) (map[string]readmodel.AwaitingField, error) {
	ops, err := opsWhere(ctx, q, nil, "task_gid = ? AND approval_id <> '' AND state = ? AND kind IN (?, ?)",
		gid, outbox.StateAwaitingApproval, OpUpdateTask, OpSetCustomField)
	if err != nil || len(ops) == 0 {
		return nil, err
	}
	return fieldsAwaited(ops), nil
}

// fieldsAwaited is awaitingFields of a task's entries awaiting approval, in the order they
// were queued.
func fieldsAwaited(ops []Op) map[string]readmodel.AwaitingField {
	out := map[string]readmodel.AwaitingField{}
	add := func(key string, f readmodel.AwaitingField) {
		if _, ok := out[key]; !ok { // (opsWhere is in the order they were queued)
			out[key] = f
		}
	}
	for _, op := range ops {
		switch op.Kind {
		case OpUpdateTask:
			for k := range outbox.PayloadFields(op) {
				add(k, readmodel.AwaitingField{ApprovalID: op.ApprovalID, Base: op.Base[k]})
			}
		case OpSetCustomField:
			p, err := outbox.BestEffortPayload[outbox.SetCustomField](op)
			if err != nil || p.Field == "" {
				continue
			}
			display, _ := op.Base["display"].(string)
			add(readmodel.AwaitingKey(p.Field), readmodel.AwaitingField{ApprovalID: op.ApprovalID,
				Base: normalizeCFValue(op.Base["value"]), Display: display})
		}
	}
	return out
}

// userBase is, for a write of the user (the TUI, the CLI with approval off) of task gid,
// the fields an entry awaiting approval changes, whose base the user's entry takes in place
// of the cache's value (an agent's, not in Asana): sent, it is checked against what Asana
// has (design-tui.md 6 章). nil for any other write.
func userBase(ctx context.Context, tx *sql.Tx, gid string) (map[string]readmodel.AwaitingField, error) {
	if mode, _, err := approvalModeOf(ctx); err != nil || mode != modeUser {
		return nil, err
	}
	return awaitingFields(ctx, tx, gid)
}
