package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/amasok/asagao/internal/asana"
	"github.com/amasok/asagao/internal/domain/outbox"
)

// Which states of an entry each lookup of the outbox takes (Issue #387,
// openspec/changes/outbox-core/design-state.md 1 章): for every place that chooses entries
// by their state, an entry of each state, and whether it is chosen. The lists below are
// written out, not taken from the code.

const (
	// what is applied again over what a pull stored
	inReapplied = "pending sending conflict awaiting_approval"
	// what has not reached its place
	inUndelivered = "pending sending conflict failed awaiting_approval"
	inWaiting     = "pending sending"
	inMarked      = "pending sending conflict failed"
	inOverlaid    = "pending sending conflict"
	inFoldable    = "pending conflict"
	inNotSending  = "pending conflict failed awaiting_approval sent"
	inPending     = "pending"
	inRewritable  = "pending failed"
	inAwaiting    = "awaiting_approval"
)

// stateCase is a place that chooses entries by state: an entry (id 50) of kind on task with
// payload and base (JSON; "": {}) is looked at by picked, which says whether it was chosen.
type stateCase struct {
	name     string
	kind     Kind
	task     string
	payload  string
	base     string
	approval string   // the entry's approval ("": the user's own entry)
	setup    []string // run before each state
	picked   func(t *testing.T, s *Store) bool
	want     string
}

const statesEntry = 50 // the id of the entry looked at

// inTx runs fn in a transaction of s.
func inTx(t *testing.T, s *Store, fn func(tx *sql.Tx) error) {
	t.Helper()
	must(t, s.tx(context.Background(), fn))
}

// again is picked for a reapply: whether, after it, sql counts something.
func again(reapply func(ctx context.Context, tx *sql.Tx) error, sql string) func(*testing.T, *Store) bool {
	return func(t *testing.T, s *Store) bool {
		t.Helper()
		reapplyTx(t, s, reapply)
		return count(t, s, sql) > 0
	}
}

// ofGID is a reapply of one task, project or item.
func ofGID(f func(ctx context.Context, tx *sql.Tx, gid string) error, gid string) func(context.Context, *sql.Tx) error {
	return func(ctx context.Context, tx *sql.Tx) error { return f(ctx, tx, gid) }
}

// found is picked for a lookup of one entry, made by the user or, with queueing, by a call
// whose writes wait for approval apvA.
func found(find func(ctx context.Context, tx *sql.Tx) (*Op, error)) func(*testing.T, *Store) bool {
	return foundBy(asTUI(context.Background()), find)
}

func foundBy(ctx context.Context, find func(ctx context.Context, tx *sql.Tx) (*Op, error)) func(*testing.T, *Store) bool {
	return func(t *testing.T, s *Store) (ok bool) {
		t.Helper()
		inTx(t, s, func(tx *sql.Tx) error {
			op, err := find(ctx, tx)
			ok = op != nil
			return err
		})
		return ok
	}
}

// listedOps is picked for a list of entries.
func listedOps(list func(s *Store, ctx context.Context) ([]Op, error)) func(*testing.T, *Store) bool {
	return func(t *testing.T, s *Store) bool {
		t.Helper()
		ops, err := list(s, context.Background())
		must(t, err)
		return hasEntry(ops, statesEntry)
	}
}

func hasEntry(ops []Op, id int64) bool {
	return slices.ContainsFunc(ops, func(op Op) bool { return op.ID == id })
}

// refused is picked for what is refused because of the entry.
func refused(do func(ctx context.Context, s *Store, tx *sql.Tx) error) func(*testing.T, *Store) bool {
	return func(t *testing.T, s *Store) (no bool) {
		t.Helper()
		inTx(t, s, func(tx *sql.Tx) error {
			no = do(context.Background(), s, tx) != nil
			return nil
		})
		return no
	}
}

// dropped is picked for a write that takes back the entry instead of queueing another.
func dropped(write func(ctx context.Context, s *Store) error) func(*testing.T, *Store) bool {
	return func(t *testing.T, s *Store) bool {
		t.Helper()
		must(t, write(asTUI(context.Background()), s))
		return count(t, s, "SELECT count(*) FROM outbox WHERE id = 50") == 0
	}
}

const (
	seedComment    = "INSERT OR REPLACE INTO stories(gid, task_gid, type, text) VALUES('9001', 't1', 'comment', 'asana')"
	seedAttachment = "INSERT OR REPLACE INTO attachments(gid, parent_gid, name) VALUES('9002', 't1', 'a')"
	seedEntry      = "INSERT OR REPLACE INTO time_entries(gid, task_gid, duration_minutes) VALUES('9003', 't1', 10)"
	seedNotice     = "INSERT OR REPLACE INTO notifications(gid, workspace_gid, is_read) VALUES('n1', 'w1', 0)"
	seedItem       = "INSERT OR REPLACE INTO gh_project_items(id, project_id, type, field_values) VALUES('gh:PVTI_9', 'gh:PVT_1', 'ISSUE', '{}')"
	seedField      = "INSERT OR REPLACE INTO custom_fields(gid, name, type) VALUES('cf9', 'f', 'text')"

	fieldSet    = `{"field":"cf9","field_name":"f","type":"text","value":"new","display":"new"}`
	statusSet   = `{"project":"gh:PVT_1","field":"F_status","type":"single_select","value":"O_new"}`
	storyEdit   = `{"story":"9001","text":"new","html_text":"<body>new</body>"}`
	entryEdit   = `{"entry":"9003","duration_minutes":25,"entered_on":"2026-11-01"}`
	settingOf   = `{"field":"cf9","field_name":"f","workspace":"w1"}`
	depOf       = `{"dependency":"t2","dependency_name":"x"}`
	outOfT1     = `{"parent":"t2","parent_name":"x"}`
	notePayload = `{"workspace":"w1","name":"n","read":true}`
)

// other is the SQL of another entry than the one looked at.
func other(id, kind, task, payload, state, approvalID string) string {
	return "INSERT INTO outbox(id, kind, task_gid, payload, base, base_modified_at, state, created_at, approval_id, approval_seq) VALUES(" +
		id + ", '" + kind + "', '" + task + "', '" + payload + `', '{"name":"old","parent":"t1"}', '', '` + state + "', '2026-11-01T00:00:00Z', '" + approvalID + "', 1)"
}

func stateCases() []stateCase {
	approvalRow := func(id string) string {
		return "INSERT OR REPLACE INTO approvals(id, created_by, created_at, sealed_at, op_count, state) VALUES('" + id +
			"', 'mcp:x', '2026-11-01T00:00:00Z', '2026-11-01T00:00:00Z', 1, 'sending')"
	}
	counts := func(which int, of func(s *Store, ctx context.Context) (int, int, int, error)) func(*testing.T, *Store) bool {
		return func(t *testing.T, s *Store) bool {
			p, c, f, err := of(s, context.Background())
			must(t, err)
			return []int{p, c, f}[which] == 1
		}
	}
	outboxCounts := func(s *Store, ctx context.Context) (int, int, int, error) { return s.OutboxCounts(ctx) }
	asanaCounts := func(s *Store, ctx context.Context) (int, int, int, error) { return s.AsanaOutboxCounts(ctx) }
	marked := func(get func(TaskSummary) bool) func(*testing.T, *Store) bool {
		return func(t *testing.T, s *Store) bool {
			ts, err := s.ListTasks(context.Background(), TaskFilter{GIDs: []string{"t1"}})
			must(t, err)
			return len(ts) == 1 && get(ts[0])
		}
	}
	queueing := asQueue(apvA, "update_task")
	return []stateCase{
		// --- applied again after a pull ---
		{name: "reapplyUpdates", kind: OpUpdateTask, task: "t1", payload: `{"name":"new"}`, setup: []string{"UPDATE tasks SET name = 'asana' WHERE gid = 't1'"},
			picked: again(ofGID(reapplyUpdates, "t1"), "SELECT count(*) FROM tasks WHERE gid = 't1' AND name = 'new'"), want: inReapplied},
		{name: "reapplySetParent", kind: OpSetParent, task: "t1a", payload: outOfT1, setup: []string{"UPDATE tasks SET parent_gid = 't1' WHERE gid = 't1a'"},
			picked: again(ofGID(reapplySetParent, "t1a"), "SELECT count(*) FROM tasks WHERE gid = 't1a' AND parent_gid = 't2'"), want: inReapplied},
		{name: "reapplySectionRenames", kind: OpRenameSection, task: "s1", payload: `{"name":"new"}`, setup: []string{"UPDATE sections SET name = 'asana' WHERE gid = 's1'"},
			picked: again(reapplySectionRenames, "SELECT count(*) FROM sections WHERE gid = 's1' AND name = 'new'"), want: inReapplied},
		{name: "reapplySectionOps, a create", kind: OpCreateSection, task: "local:s9", payload: `{"project":"p1","name":"new"}`,
			setup:  []string{"DELETE FROM sections WHERE gid = 'local:s9'"},
			picked: again(ofGID(reapplySectionOps, "p1"), "SELECT count(*) FROM sections WHERE gid = 'local:s9'"), want: inUndelivered},
		{name: "reapplySectionOps, a delete", kind: OpDeleteSection, task: "s9", payload: `{"project":"p1","name":"x","position":9}`,
			setup:  []string{"INSERT OR REPLACE INTO sections(gid, project_gid, name) VALUES('s9', 'p1', 'x')"},
			picked: again(ofGID(reapplySectionOps, "p1"), "SELECT count(*) = 0 FROM sections WHERE gid = 's9'"), want: inReapplied},
		{name: "reapplyFieldSettingOps", kind: OpAddFieldSetting, task: "p1", payload: settingOf, setup: []string{"DELETE FROM project_custom_fields"},
			picked: again(ofGID(reapplyFieldSettingOps, "p1"), "SELECT count(*) FROM project_custom_fields WHERE field_gid = 'cf9'"), want: inReapplied},
		{name: "reapplyStoryOps", kind: OpUpdateStory, task: "t1", payload: storyEdit, setup: []string{seedComment},
			picked: again(ofGID(reapplyStoryOps, "t1"), "SELECT count(*) FROM stories WHERE gid = '9001' AND text = 'new'"), want: inReapplied},
		{name: "reapplyAttachmentDeletes", kind: OpDeleteAttachment, task: "t1", payload: `{"attachment":"9002","name":"a"}`, setup: []string{seedAttachment},
			picked: again(ofGID(reapplyAttachmentDeletes, "t1"), "SELECT count(*) = 0 FROM attachments WHERE gid = '9002'"), want: inReapplied},
		{name: "reapplyTagOps", kind: OpAddTag, task: "t2", payload: `{"tag":"g1","tag_name":"x","workspace":"w1"}`, setup: []string{"DELETE FROM task_tags WHERE task_gid = 't2'"},
			picked: again(ofGID(reapplyTagOps, "t2"), "SELECT count(*) FROM task_tags WHERE task_gid = 't2'"), want: inReapplied},
		{name: "reapplyTimeEntryOps", kind: OpUpdateTimeEntry, task: "t1", payload: entryEdit, setup: []string{seedEntry},
			picked: again(ofGID(reapplyTimeEntryOps, "t1"), "SELECT count(*) FROM time_entries WHERE duration_minutes = 25"), want: inReapplied},
		{name: "reapplyProjectUpdates", kind: OpUpdateProject, task: "p1", payload: `{"notes":"new"}`, setup: []string{"UPDATE projects SET notes = 'asana' WHERE gid = 'p1'"},
			picked: again(reapplyProjectUpdates, "SELECT count(*) FROM projects WHERE gid = 'p1' AND notes = 'new'"), want: inReapplied},
		{name: "reapplyMoves", kind: OpMoveTask, task: "t1", payload: `{"project":"p1","section":"s2","section_name":"x"}`,
			setup:  []string{"UPDATE task_memberships SET section_gid = 's1' WHERE task_gid = 't1'"},
			picked: again(ofGID(reapplyMoves, "p1"), "SELECT count(*) FROM task_memberships WHERE task_gid = 't1' AND section_gid = 's2'"), want: inReapplied},
		{name: "reapplyParentMoves", kind: OpSetParent, task: "t3", payload: `{"parent":"t1","parent_name":"x","insert_after":"t1a"}`,
			setup:  []string{"UPDATE tasks SET parent_gid = 't1', subtask_position = NULL WHERE gid = 't3'", "UPDATE tasks SET parent_gid = 't1', subtask_position = 0 WHERE gid = 't1a'"},
			picked: again(ofGID(reapplyParentMoves, "t1"), "SELECT count(*) FROM tasks WHERE gid = 't3' AND subtask_position IS NOT NULL"), want: inReapplied},
		{name: "reapplyRelationOps", kind: OpAddFollower, task: "t1", payload: `{"user":"u9","user_name":"x"}`, setup: []string{"DELETE FROM task_followers"},
			picked: again(ofGID(reapplyRelationOps, "t1"), "SELECT count(*) FROM task_followers WHERE user_gid = 'u9'"), want: inReapplied},
		{name: "reapplyDependencyOps", kind: OpAddDependency, task: "t1", payload: depOf, setup: []string{"DELETE FROM task_dependencies"},
			picked: again(ofGID(reapplyDependencyOps, "t1"), "SELECT count(*) FROM task_dependencies"), want: inReapplied},
		{name: "reapplyNotificationMarks", kind: OpMarkNotification, task: "n1", payload: notePayload, setup: []string{seedNotice},
			picked: again(reapplyNotificationMarks, "SELECT count(*) FROM notifications WHERE is_read = 1"), want: inReapplied},
		{name: "reapplyBriefEdits", kind: OpUpdateBrief, task: "p1", payload: `{"title":"new"}`,
			setup:  []string{"INSERT OR REPLACE INTO project_overviews(project_gid, brief_state, brief_title) VALUES('p1', 'available', 'asana')"},
			picked: again(ofGID(reapplyBriefEdits, "p1"), "SELECT count(*) FROM project_overviews WHERE brief_title = 'new'"), want: inReapplied},
		{name: "reapplyTagEdits", kind: OpUpdateTag, task: "g1", payload: `{"name":"new"}`, setup: []string{"UPDATE tags SET name = 'asana' WHERE gid = 'g1'"},
			picked: again(func(ctx context.Context, tx *sql.Tx) error { return reapplyTagEdits(ctx, tx, "g1") }, "SELECT count(*) FROM tags WHERE name = 'new'"), want: inReapplied},
		{name: "reapplyCustomFieldOps", kind: OpSetCustomField, task: "t1", payload: fieldSet, setup: []string{"DELETE FROM task_custom_fields"},
			picked: again(ofGID(reapplyCustomFieldOps, "t1"), "SELECT count(*) FROM task_custom_fields WHERE display = 'new'"), want: inReapplied},
		{name: "reapplyMySectionMoves", kind: OpMoveMySection, task: "t1", payload: `{"section":"m2","section_name":"x","workspace":"w1"}`,
			setup:  []string{"UPDATE tasks SET assignee_section_gid = 'm1' WHERE gid = 't1'"},
			picked: again(ofGID(reapplyMySectionMoves, "t1"), "SELECT count(*) FROM tasks WHERE assignee_section_gid = 'm2'"), want: inReapplied},
		{name: "a task pulled in My Tasks", kind: OpMoveMySection, task: "t1", payload: `{"section":"m2","section_name":"x","workspace":"w1"}`,
			setup: []string{"UPDATE tasks SET assignee_section_gid = 'm1' WHERE gid = 't1'"},
			picked: again(func(ctx context.Context, tx *sql.Tx) error {
				var pulled asana.Task
				if err := json.Unmarshal([]byte(`{"gid":"t1","assignee_section":{"gid":"m1","name":"x"}}`), &pulled); err != nil {
					return err
				}
				return upsertAssigneeSection(ctx, tx, pulled, "w1")
			}, "SELECT count(*) FROM tasks WHERE assignee_section_gid = 'm2'"), want: inReapplied},
		{name: "reapplyGitHubFieldOps", kind: outbox.KindGitHubSetField, task: "gh:PVTI_9", payload: statusSet, setup: []string{seedItem},
			picked: again(ofGID(reapplyGitHubFieldOps, "gh:PVTI_9"), "SELECT count(*) FROM gh_project_items WHERE field_values LIKE '%O_new%'"), want: inReapplied},
		{name: "ListNotifications", kind: OpMarkNotification, task: "n1", payload: notePayload, setup: []string{seedNotice},
			picked: func(t *testing.T, s *Store) bool {
				ns, err := s.ListNotifications(context.Background(), NotificationFilter{})
				must(t, err)
				return ns[0].Pending
			}, want: inReapplied},
		{name: "PendingNotificationMarks, an older mark", kind: OpMarkNotification, task: "n1", payload: notePayload,
			setup: []string{other("60", "mark_notification", "n1", notePayload, "pending", "")},
			picked: func(t *testing.T, s *Store) bool { // it goes first: the later one is not sent along
				ops, err := s.PendingNotificationMarks(context.Background(), Op{ID: 70, Kind: OpMarkNotification, TaskGID: "n2",
					Payload: map[string]any{"workspace": "w1", "name": "n", "read": true}}, 10)
				must(t, err)
				return !hasEntry(ops, 60)
			}, want: inReapplied},
		{name: "GetTask, a comment edited", kind: OpUpdateStory, task: "t3", payload: `{"story":"c1","text":"new"}`,
			picked: func(t *testing.T, s *Store) bool {
				d, err := s.GetTask(context.Background(), "t3")
				must(t, err)
				return d.Stories[0].Pending
			}, want: inReapplied},

		// --- not in its place yet ---
		{name: "deletedTasks", kind: OpDeleteTask, task: "t2",
			picked: refused(func(ctx context.Context, _ *Store, tx *sql.Tx) error { return refuseDeleted(ctx, tx, "t2") }), want: inUndelivered},
		{name: "PlanDeleteTask", kind: OpUpdateTask, task: "t2", payload: `{"name":"new"}`,
			picked: func(t *testing.T, s *Store) bool {
				p, err := s.PlanDeleteTask(context.Background(), "t2")
				must(t, err)
				return p.Queued == 1
			}, want: inUndelivered},
		{name: "DeleteTaskLocal, deleted already", kind: OpDeleteTask, task: "t2",
			picked: func(t *testing.T, s *Store) bool {
				_, err := s.DeleteTaskLocal(asTUI(context.Background()), "t2", testNow)
				must(t, err)
				return count(t, s, "SELECT count(*) FROM outbox") == 1
			}, want: inUndelivered},
		{name: "localOptions", kind: OpCreateEnumOption, task: "local:o1", payload: `{"field":"cf9","field_name":"f","name":"o","workspace":"w1"}`,
			picked: func(t *testing.T, s *Store) (some bool) {
				inTx(t, s, func(tx *sql.Tx) error {
					os, err := localOptions(context.Background(), tx, "cf9")
					some = len(os) > 0
					return err
				})
				return some
			}, want: inUndelivered},
		{name: "FieldSettingQueued", kind: OpAddFieldSetting, task: "p1", payload: settingOf,
			picked: func(t *testing.T, s *Store) bool {
				q, err := s.FieldSettingQueued(context.Background(), "t2", "cf9")
				must(t, err)
				return q
			}, want: inUndelivered},
		{name: "ProjectFields", kind: OpAddFieldSetting, task: "p1", payload: settingOf,
			setup: []string{seedField, "INSERT OR REPLACE INTO project_custom_fields(project_gid, field_gid) VALUES('p1', 'cf9')"},
			picked: func(t *testing.T, s *Store) bool {
				fs, err := s.ProjectFields(context.Background(), "p1")
				must(t, err)
				return fs[0].Pending
			}, want: inUndelivered},
		{name: "TimeEntries", kind: OpUpdateTimeEntry, task: "t1", payload: entryEdit, setup: []string{seedEntry},
			picked: func(t *testing.T, s *Store) bool {
				es, err := s.TimeEntries(context.Background(), "t1")
				must(t, err)
				return es.Entries[0].Pending
			}, want: inUndelivered},
		{name: "ProjectOverview", kind: OpUpdateProject, task: "p1", payload: `{"notes":"new"}`,
			picked: func(t *testing.T, s *Store) bool {
				o, err := s.ProjectOverview(context.Background(), "p1")
				must(t, err)
				return o.Pending
			}, want: inUndelivered},
		{name: "ProjectOverview, its brief", kind: OpUpdateBrief, task: "p1", payload: `{"title":"new"}`,
			picked: func(t *testing.T, s *Store) bool {
				o, err := s.ProjectOverview(context.Background(), "p1")
				must(t, err)
				return o.BriefPending
			}, want: inUndelivered},
		{name: "placedSection", kind: OpDeleteSection, task: "s1", payload: `{"project":"p1","name":"x"}`,
			picked: func(t *testing.T, s *Store) (skipped bool) {
				must(t, s.deskTx(context.Background(), "tui", testNow, func(w *deskWrite) error {
					first, err := w.placedSection("p1", "")
					skipped = first != "s1"
					return err
				}))
				return skipped
			}, want: inUndelivered},
		{name: "checkNotDeleted", kind: OpDeleteSection, task: "s1", payload: `{"project":"p1","name":"x"}`,
			picked: func(t *testing.T, s *Store) (no bool) {
				must(t, s.deskTx(context.Background(), "tui", testNow, func(w *deskWrite) error {
					no = w.checkNotDeleted(OpDeleteSection, "s1", tSectionPendingDelete) != nil
					return nil
				}))
				return no
			}, want: inUndelivered},
		{name: "taskDependencies", kind: OpAddDependency, task: "t1", payload: depOf,
			setup: []string{"INSERT OR REPLACE INTO task_dependencies(task_gid, dependency_gid) VALUES('t1', 't2')"},
			picked: func(t *testing.T, s *Store) bool {
				ds, err := s.taskDependencies(context.Background(), "t1", false)
				must(t, err)
				return ds[0].Pending
			}, want: inUndelivered},
		{name: "readParentMoves", kind: OpSetParent, task: "t1a", payload: outOfT1,
			picked: func(t *testing.T, s *Store) (some bool) {
				inTx(t, s, func(tx *sql.Tx) error {
					m, err := readParentMoves(context.Background(), tx)
					some = err == nil && len(m.tasks) > 0
					return err
				})
				return some
			}, want: inUndelivered},
		{name: "dropSetParent, the delete of the old parent", kind: OpDeleteTask, task: "t1",
			setup: []string{"UPDATE tasks SET parent_gid = 't2' WHERE gid = 't1a'", other("60", "set_parent", "t1a", outOfT1, "pending", "")},
			picked: func(t *testing.T, s *Store) (withdrawn bool) { // (it cannot be, while it is being sent)
				err := s.tx(asTUI(context.Background()), func(tx *sql.Tx) error {
					op, err := getOpTx(context.Background(), tx, 60)
					if err != nil {
						return err
					}
					return dropSetParent(asTUI(context.Background()), tx, op)
				})
				return err != nil || count(t, s, "SELECT count(*) FROM outbox WHERE id = 50") == 0
			}, want: inUndelivered},
		{name: "checkQueuedDeletes", kind: OpDeleteTask, task: "t1",
			setup:  []string{"UPDATE tasks SET parent_gid = '777' WHERE gid = 't1a'", "DELETE FROM sync_state WHERE key LIKE '" + keyDeleteCheck + "%'"},
			picked: again(ofGID(checkQueuedDeletes, "t1a"), "SELECT count(*) FROM sync_state WHERE key LIKE '"+keyDeleteCheck+"%'"),
			want:   inUndelivered},
		{name: "UnsentOps", kind: OpUpdateTask, task: "t1", payload: `{"name":"new"}`,
			picked: listedOps((*Store).UnsentOps), want: inUndelivered},
		{name: "UnsentGitHubOps", kind: outbox.KindGitHubSetField, task: "gh:PVTI_9", payload: statusSet,
			picked: listedOps((*Store).UnsentGitHubOps), want: inUndelivered},
		{name: "waitsForTx, its own entry", kind: OpUpdateTask, task: "t1", payload: `{"name":"new"}`, approval: apvA,
			setup: []string{other("40", "update_task", "t1", `{"name":"x"}`, "awaiting_approval", apvB)},
			picked: func(t *testing.T, s *Store) bool {
				w, err := waitsForTx(context.Background(), s.db, apvA)
				must(t, err)
				return w != ""
			}, want: inUndelivered},
		{name: "waitsForTx, the earlier one", kind: OpUpdateTask, task: "t1", payload: `{"name":"new"}`, approval: apvB,
			setup: []string{other("60", "update_task", "t1", `{"name":"x"}`, "awaiting_approval", apvA)},
			picked: func(t *testing.T, s *Store) bool {
				w, err := waitsForTx(context.Background(), s.db, apvA)
				must(t, err)
				return w != ""
			}, want: inAwaiting},
		{name: "rebaseLaterTx, the next entry", kind: OpUpdateTask, task: "t1", payload: `{"name":"new"}`, approval: apvA,
			setup: []string{approvalRow(apvA), approvalRow(apvB), other("60", "update_task", "t1", `{"name":"x"}`, "awaiting_approval", apvB)},
			picked: func(t *testing.T, s *Store) bool { // the one after it keeps its base
				inTx(t, s, func(tx *sql.Tx) error {
					return rebaseLaterTx(context.Background(), tx, []Op{{ID: 1, Kind: OpUpdateTask, TaskGID: "t1", State: outbox.StatePending,
						Payload: map[string]any{"name": "y"}, Base: map[string]any{"name": "asana"}, ApprovalID: testApprovalID}})
				})
				return count(t, s, "SELECT count(*) FROM outbox WHERE id = 60 AND base LIKE '%old%'") == 1
			}, want: inUndelivered},
		{name: "stackedLaterTx", kind: OpUpdateTask, task: "t1", payload: `{"name":"new"}`, approval: apvB,
			picked: refused(func(ctx context.Context, _ *Store, tx *sql.Tx) error {
				return stackedLaterTx(ctx, tx, Op{ID: 1, Kind: OpUpdateTask, TaskGID: "t1", ApprovalID: apvA}, []string{"name"}, nil)
			}), want: inUndelivered},
		{name: "stackedLaterTx, a comment", kind: OpUpdateStory, task: "t1", payload: storyEdit, approval: apvB,
			picked: refused(func(ctx context.Context, _ *Store, tx *sql.Tx) error {
				return stackedLaterTx(ctx, tx, Op{ID: 1, Kind: OpUpdateStory, TaskGID: "t1", ApprovalID: apvA,
					Payload: map[string]any{"story": "9001"}}, []string{"text"}, nil)
			}), want: inUndelivered},
		{name: "laterStackedTx", kind: OpUpdateTask, task: "t1", payload: `{"name":"new"}`, approval: apvB,
			picked: refused(func(ctx context.Context, _ *Store, tx *sql.Tx) error {
				return laterStackedTx(ctx, tx, apvA, "t1", 0, []string{"name"})
			}), want: inUndelivered},
		{name: "checkTagTx", kind: OpAddTag, task: "t1", payload: `{"tag":"local:g9"}`, approval: apvB,
			setup: []string{"INSERT OR REPLACE INTO tags(gid, name) VALUES('local:g9', 'x')"},
			picked: refused(func(ctx context.Context, _ *Store, tx *sql.Tx) error {
				_, err := checkTagTx(ctx, tx, editedApproval{id: apvA}, "", "local:g9")
				return err
			}), want: inUndelivered},
		{name: "localOfOthersTx", kind: OpCreateTask, task: "local:9", payload: `{"workspace":"w1","name":"x"}`, approval: apvB,
			picked: refused(func(ctx context.Context, _ *Store, tx *sql.Tx) error {
				return localOfOthersTx(ctx, tx, editedApproval{id: apvA}, "local:9")
			}), want: inUndelivered},

		// --- counted ---
		{name: "OutboxCounts, pending", kind: OpUpdateTask, task: "t1", picked: counts(0, outboxCounts), want: inWaiting},
		{name: "OutboxCounts, conflict", kind: OpUpdateTask, task: "t1", picked: counts(1, outboxCounts), want: "conflict"},
		{name: "OutboxCounts, failed", kind: OpUpdateTask, task: "t1", picked: counts(2, outboxCounts), want: "failed"},
		{name: "AsanaOutboxCounts, pending", kind: OpUpdateTask, task: "t1", picked: counts(0, asanaCounts), want: inWaiting},
		{name: "AsanaOutboxCounts, conflict", kind: OpUpdateTask, task: "t1", picked: counts(1, asanaCounts), want: "conflict"},
		{name: "AsanaOutboxCounts, failed", kind: OpUpdateTask, task: "t1", picked: counts(2, asanaCounts), want: "failed"},
		{name: "GitHubOutboxRemaining", kind: outbox.KindGitHubSetField, task: "gh:PVTI_9", payload: statusSet,
			picked: func(t *testing.T, s *Store) bool {
				n, err := s.GitHubOutboxRemaining(context.Background())
				must(t, err)
				return n == 1
			}, want: inWaiting},
		{name: "ListApprovals, sent", kind: OpUpdateTask, task: "t1", approval: apvA, setup: []string{approvalRow(apvA)},
			picked: func(t *testing.T, s *Store) bool {
				as, err := s.ListApprovals(context.Background(), false)
				must(t, err)
				return as[0].SentOps == 1
			}, want: "sent"},
		{name: "ListApprovals, why a delete waits", kind: OpDeleteTask, task: "t1", approval: apvA, setup: []string{approvalRow(apvA)},
			picked: func(t *testing.T, s *Store) bool {
				as, err := s.ListApprovals(context.Background(), false)
				must(t, err)
				return as[0].Reason != ""
			}, want: inPending},
		{name: "SettleApprovals, the reason", kind: OpUpdateTask, task: "t1", approval: apvA, setup: []string{approvalRow(apvA)},
			picked: func(t *testing.T, s *Store) bool {
				_, err := s.SettleApprovals(context.Background(), testNow)
				must(t, err)
				return count(t, s, "SELECT count(*) FROM approvals WHERE state = 'failed' AND reason LIKE '%why%'") == 1
			}, want: "failed"},

		// --- marked and shown ---
		{name: "ListTasks, unsent", kind: OpUpdateTask, task: "t1", picked: marked(func(t TaskSummary) bool { return t.Pending }), want: inMarked},
		{name: "ListTasks, awaiting approval", kind: OpUpdateTask, task: "t1", picked: marked(func(t TaskSummary) bool { return t.AwaitingApproval }), want: inAwaiting},
		{name: "UnsentCustomFields", kind: OpSetCustomField, task: "t1", payload: fieldSet,
			picked: func(t *testing.T, s *Store) bool {
				fs, err := s.UnsentCustomFields(context.Background(), "t1")
				must(t, err)
				return fs["cf9"]
			}, want: inOverlaid},
		{name: "fieldUnsent", kind: OpSetCustomField, task: "t1", payload: fieldSet,
			picked: func(t *testing.T, s *Store) (unsent bool) {
				inTx(t, s, func(tx *sql.Tx) (err error) {
					unsent, err = fieldUnsent(context.Background(), tx, "t1", "cf9")
					return err
				})
				return unsent
			}, want: inOverlaid},
		{name: "githubQueuedValuesTx", kind: outbox.KindGitHubSetField, task: "gh:PVTI_9", payload: statusSet,
			picked: func(t *testing.T, s *Store) (shown bool) {
				inTx(t, s, func(tx *sql.Tx) error {
					o, err := githubQueuedValuesTx(context.Background(), tx, testNow.Format(time.RFC3339Nano))
					_, shown = o["gh:PVTI_9"]["F_status"]
					return err
				})
				return shown
			}, want: inOverlaid},

		// --- folded into, or taken back, by a later change ---
		{name: "findUpdateOp", kind: OpUpdateTask, task: "t1",
			picked: found(func(ctx context.Context, tx *sql.Tx) (*Op, error) { return findUpdateOp(ctx, tx, "t1") }), want: inFoldable},
		{name: "findUpdateOp, queueing", kind: OpUpdateTask, task: "t1", approval: apvA,
			picked: foundBy(queueing, func(ctx context.Context, tx *sql.Tx) (*Op, error) { return findUpdateOp(ctx, tx, "t1") }), want: inAwaiting},
		{name: "findBriefOp", kind: OpUpdateBrief, task: "p1",
			picked: found(func(ctx context.Context, tx *sql.Tx) (*Op, error) { return findBriefOp(ctx, tx, "p1") }), want: inFoldable},
		{name: "findCustomFieldOp", kind: OpSetCustomField, task: "t1", payload: fieldSet,
			picked: found(func(ctx context.Context, tx *sql.Tx) (*Op, error) { return findCustomFieldOp(ctx, tx, "t1", "cf9") }), want: inFoldable},
		{name: "findCustomFieldOp, queueing", kind: OpSetCustomField, task: "t1", payload: fieldSet, approval: apvA,
			picked: foundBy(queueing, func(ctx context.Context, tx *sql.Tx) (*Op, error) { return findCustomFieldOp(ctx, tx, "t1", "cf9") }), want: inAwaiting},
		{name: "findOp", kind: OpCreateTask, task: "t1",
			picked: found(func(ctx context.Context, tx *sql.Tx) (*Op, error) { return findOp(ctx, tx, OpCreateTask, "t1") }), want: inPending},
		{name: "findOp, queueing", kind: OpCreateTask, task: "t1", approval: apvA,
			picked: foundBy(queueing, func(ctx context.Context, tx *sql.Tx) (*Op, error) { return findOp(ctx, tx, OpCreateTask, "t1") }), want: inAwaiting},
		{name: "findMoveOp", kind: OpMoveTask, task: "t1", payload: `{"project":"p1","section":"s2"}`,
			picked: found(func(ctx context.Context, tx *sql.Tx) (*Op, error) { return findMoveOp(ctx, tx, "t1", "p1") }), want: inPending},
		{name: "unsentCreate", kind: OpAddComment, task: "t1", payload: `{"text":"x","story_gid":"local:c9"}`,
			picked: found(func(ctx context.Context, tx *sql.Tx) (*Op, error) {
				return unsentCreate(ctx, tx, OpAddComment, "local:c9")
			}), want: inRewritable},
		{name: "findStoryOp of a comment edited again", kind: OpUpdateStory, task: "t1", payload: storyEdit, base: `{"text":"asana","html_text":""}`,
			setup: []string{"INSERT OR REPLACE INTO stories(gid, task_gid, type, text, created_by_gid) VALUES('9001', 't1', 'comment', 'shown', 'me')"},
			picked: dropped(func(ctx context.Context, s *Store) error {
				return s.EditCommentLocal(ctx, "9001", "asana", "", testNow) // back to what Asana has
			}), want: inRewritable},
		{name: "findStoryOp of a time entry edited again", kind: OpUpdateTimeEntry, task: "t1", payload: entryEdit, base: `{"duration_minutes":10,"entered_on":"2026-11-02"}`,
			setup: []string{"INSERT OR REPLACE INTO time_entries(gid, task_gid, duration_minutes, entered_on, created_by_gid) VALUES('9003', 't1', 25, '2026-11-01', 'me')"},
			picked: dropped(func(ctx context.Context, s *Store) error {
				return s.UpdateTimeEntryLocal(ctx, "9003", 10, "2026-11-02", testNow)
			}), want: inRewritable},
		{name: "SetProjectFieldLocal, the opposite", kind: OpAddFieldSetting, task: "p1", payload: settingOf,
			setup: []string{seedField, "INSERT OR REPLACE INTO project_custom_fields(project_gid, field_gid) VALUES('p1', 'cf9')"},
			picked: dropped(func(ctx context.Context, s *Store) error {
				return s.SetProjectFieldLocal(ctx, "p1", "cf9", false, testNow)
			}), want: inRewritable},
		{name: "cancelUnsentTag", kind: OpAddTag, task: "t1", payload: `{"tag":"g1"}`,
			picked: func(t *testing.T, s *Store) (some bool) {
				inTx(t, s, func(tx *sql.Tx) error {
					n, err := cancelUnsentTag(asTUI(context.Background()), tx, OpAddTag, "t1", "g1")
					some = n > 0
					return err
				})
				return some
			}, want: inPending},
		{name: "SetFollowerLocal, the opposite", kind: OpAddFollower, task: "t1", payload: `{"user":"u9","user_name":"x"}`,
			picked: dropped(func(ctx context.Context, s *Store) error { return s.SetFollowerLocal(ctx, "t1", "u9", false, testNow) }), want: inPending},
		{name: "SetDependencyLocal, the opposite", kind: OpAddDependency, task: "t1", payload: depOf,
			setup: []string{"INSERT OR REPLACE INTO task_dependencies(task_gid, dependency_gid) VALUES('t1', 't2')"},
			picked: dropped(func(ctx context.Context, s *Store) error {
				return s.SetDependencyLocal(ctx, "t1", "t2", false, testNow)
			}), want: inPending},

		// --- sent, or dropped but not while it is sent ---
		{name: "PendingOps", kind: OpUpdateTask, task: "t1", picked: listedOps((*Store).PendingOps), want: inPending},
		{name: "PendingGitHubOps", kind: outbox.KindGitHubSetField, task: "gh:PVTI_9", payload: statusSet, picked: listedOps((*Store).PendingGitHubOps), want: inPending},
		{name: "DropNotificationMarks", kind: OpMarkNotification, task: "n1", payload: notePayload, setup: []string{seedNotice},
			picked: dropped(func(ctx context.Context, s *Store) error { _, err := s.DropNotificationMarks(ctx, 0); return err }), want: inNotSending},
		{name: "dropChangesOf", kind: OpUpdateStory, task: "t1", payload: storyEdit,
			picked: func(t *testing.T, s *Store) bool {
				inTx(t, s, func(tx *sql.Tx) error {
					return dropChangesOf(asTUI(context.Background()), tx, "9001", OpUpdateStory, OpDeleteStory)
				})
				return count(t, s, "SELECT count(*) FROM outbox") == 0
			}, want: inNotSending},
	}
}

func TestOutboxStates(t *testing.T) {
	for _, c := range stateCases() {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			ctx := context.Background()
			s := newTestStore(t)
			var got []string
			for _, state := range moveStates {
				for _, q := range append([]string{"DELETE FROM outbox"}, c.setup...) {
					if _, err := s.db.ExecContext(ctx, q); err != nil {
						t.Fatalf("%s: %v", q, err)
					}
				}
				place := placeAsana
				if strings.HasPrefix(string(c.kind), "github.") {
					place = outbox.PlaceGitHub
				}
				object := func(s string) string {
					if s == "" {
						return "{}"
					}
					return s
				}
				if _, err := s.db.ExecContext(ctx, `INSERT INTO outbox(id, kind, task_gid, payload, base, base_modified_at, state, last_error, created_at,
					place, approval_id, approval_seq) VALUES(?, ?, ?, ?, ?, '', ?, 'why', '2026-11-02T00:00:00Z', ?, ?, 1)`,
					statesEntry, c.kind, c.task, object(c.payload), object(c.base), state, place, c.approval); err != nil {
					t.Fatal(err)
				}
				if c.picked(t, s) {
					got = append(got, state)
				}
			}
			want := strings.Fields(c.want)
			slices.SortFunc(want, func(a, b string) int { return slices.Index(moveStates, a) - slices.Index(moveStates, b) })
			if !slices.Equal(got, want) {
				t.Errorf("takes %v, want %v", got, want)
			}
		})
	}
}
