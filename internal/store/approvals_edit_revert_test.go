package store

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/amasok/asagao/internal/domain/approval"
	"github.com/amasok/asagao/internal/domain/desk"
	"github.com/amasok/asagao/internal/domain/outbox"
	"github.com/amasok/asagao/internal/readmodel"
)

// Every kind of entry a person changes, each of its fields changed and put back: the whole
// cache, the entries and the fingerprint are as before (Issue #387, openspec/changes/
// outbox-core design.md 3 章の 4). What is not put back is written in the case (leaves,
// refused): it is what asagao does now, not what it should do.

// revertEdit changes doc field field by set (payload keys, as EditRequest.Set).
type revertEdit struct {
	field string
	set   map[string]any
	// refused is a part of the error, for a change that is refused.
	refused string
	// leaves is what differs once put back ("- " before, "+ " after).
	leaves string
	// unseen: the cache does not show the field.
	unseen bool
}

// revertCase queues one entry of kind in approval testApprovalID (the last one, when it
// needs others).
type revertCase struct {
	name  string
	kind  Kind
	gh    bool // on ghEditStore (else revertStore)
	prep  []string
	queue func(t *testing.T, s *Store, ctx context.Context)
	// row is the entry added by a person instead, to an approval that comments on t1.
	row   *readmodel.AddRow
	edits []revertEdit
}

func revertStore(t *testing.T) *Store {
	t.Helper()
	s := fieldsStore(t)
	for _, q := range []string{
		"INSERT INTO projects(gid, workspace_gid, name) VALUES('p4', 'w1', 'P4'), ('p5', 'w1', 'P5')",
		"INSERT INTO sections(gid, project_gid, name, position) VALUES('s4', 'p2', 'S4', 1), ('s5', 'p1', 'S5', 2), ('s6', 'p3', 'S6', 0), ('s7', 'p3', 'S7', 1)",
		"INSERT INTO tasks(gid, workspace_gid, name) VALUES('t5', 'w1', '親 5'), ('t6', 'w1', '親 6'), ('t7', 'w1', '別')",
		"INSERT INTO tasks(gid, workspace_gid, name, parent_gid, subtask_position) VALUES('x1', 'w1', '子 1', 't5', 0), ('x2', 'w1', '子 2', 't5', 1)",
		"UPDATE tasks SET num_subtasks = 2 WHERE gid = 't5'",
		"INSERT INTO tasks(gid, workspace_gid, name, resource_subtype, approval_status) VALUES('ta', 'w1', '承認', 'approval', 'pending')",
		"INSERT INTO task_memberships(task_gid, project_gid, section_gid) VALUES('t1', 'p2', 's3'), ('ta', 'p1', 's1'), ('t7', 'p1', 's2')",
		"UPDATE task_memberships SET position = 0 WHERE task_gid IN ('t1', 't3')",
		"UPDATE task_memberships SET position = 1 WHERE task_gid IN ('t2', 't7')",
		"UPDATE task_memberships SET position = 2 WHERE task_gid = 'ta'",
		"INSERT INTO custom_types(gid, name) VALUES('ct2', '要望')",
		"INSERT INTO custom_type_status_options(gid, custom_type_gid, name) VALUES('cs1b', 'ct1', '直した'), ('cs2', 'ct2', '受けた')",
		"INSERT INTO project_custom_types(project_gid, custom_type_gid) VALUES('p1', 'ct2')",
		"INSERT INTO tags(gid, name, workspace_gid) VALUES('g3', '別の札', 'w1')",
		"INSERT INTO users(gid, name) VALUES('u4', '鈴木')",
		"INSERT INTO project_members(project_gid, user_gid) VALUES('p1', 'u4')",
		"INSERT INTO my_task_sections(gid, workspace_gid, name, position) VALUES('m1', 'w1', '今日', 0), ('m2', 'w1', '後で', 1), ('m3', 'w1', 'いつか', 2)",
		"UPDATE tasks SET assignee_section_gid = 'm1' WHERE gid = 't1'",
		"INSERT INTO time_entries(gid, task_gid, duration_minutes, entered_on) VALUES('te1', 't1', 30, '2026-12-17')",
		"INSERT INTO stories(gid, task_gid, type, resource_subtype, text, created_by_gid, created_at) VALUES('c9', 't1', 'comment', 'comment_added', '元', 'me', '2026-12-01T00:00:00Z')",
	} {
		if _, err := s.db.Exec(q); err != nil {
			t.Fatalf("%s: %v", q, err)
		}
	}
	return s
}

// oneEntry ends the batch of one entry.
func oneEntry(t *testing.T, s *Store, ctx context.Context) {
	t.Helper()
	must(t, s.FinishBatch(ctx, testApprovalID, [][]int{{1}}))
	sealed(t, s, testApprovalID)
}

func sendDraft(repo string) func(*testing.T, *Store, context.Context) {
	return func(t *testing.T, s *Store, _ context.Context) {
		t.Helper()
		g := deskTaskToSend(t, s)
		_, err := s.QueueGitHubSend(asQueue(testApprovalID, "send_to_github"), readmodel.GitHubSend{TaskGID: g, Project: "gh:PVT_1",
			Repo: repo, Viewer: "U_1", By: desk.ByTUI,
			Build: func(root readmodel.DeskTaskRow, _ []readmodel.DeskSubtask, marker string) (string, string, error) {
				body, err := outbox.GitHubBody(root.NotesMD, nil, "", marker)
				return root.Name, body, err
			}}, testNow)
		must(t, err)
		sealed(t, s, testApprovalID)
	}
}

func queueTask(changes map[string]any) func(*testing.T, *Store, context.Context) {
	return func(t *testing.T, s *Store, ctx context.Context) {
		t.Helper()
		must(t, s.UpdateTaskLocal(ctx, "t1", changes, testNow))
		oneEntry(t, s, ctx)
	}
}

func queueCreate(nt NewTask) func(*testing.T, *Store, context.Context) {
	return func(t *testing.T, s *Store, ctx context.Context) {
		t.Helper()
		nt.Name, nt.WorkspaceGID = "作る", "w1"
		_, err := s.CreateTaskLocal(ctx, nt, testNow)
		must(t, err)
		oneEntry(t, s, ctx)
	}
}

func queueErr(f func(s *Store, ctx context.Context) error) func(*testing.T, *Store, context.Context) {
	return func(t *testing.T, s *Store, ctx context.Context) {
		t.Helper()
		must(t, f(s, ctx))
		oneEntry(t, s, ctx)
	}
}

// taskEdits are the fields of a task's update or create, each added.
func taskEdits() []revertEdit {
	return []revertEdit{
		{field: "name", set: map[string]any{"name": "別の名前"}},
		{field: "notes", set: map[string]any{"notes": "別の説明", "html_notes": "<body>別の説明</body>"}},
		{field: "due_on", set: map[string]any{"due_on": "2026-12-28"}},
		{field: "start_on", set: map[string]any{"start_on": "2026-12-02", "due_on": "2026-12-29"}},
		{field: "completed", set: map[string]any{"completed": true}},
		{field: "liked", set: map[string]any{"liked": true}},
		{field: "assignee", set: map[string]any{"assignee": "u3"}},
		{field: "resource_subtype", set: map[string]any{"resource_subtype": "milestone"}},
		{field: "approval_status", set: map[string]any{"resource_subtype": "approval", "approval_status": "approved"},
			leaves: "tasks.completed 0 → 1"}, // (approved completes the task: not taken back)
		{field: "custom_type", set: map[string]any{"resource_subtype": "custom", "custom_type": "ct1"}},
		{field: "custom_type_status_option", set: map[string]any{"resource_subtype": "custom", "custom_type": "ct1", "custom_type_status_option": "cs1b"}},
	}
}

func revertCases() []revertCase {
	return []revertCase{
		{name: "fields added", kind: OpUpdateTask, queue: queueTask(map[string]any{"name": "一つ目"}), edits: taskEdits()},
		{name: "fields held", kind: OpUpdateTask, queue: queueTask(map[string]any{"name": "一つ目", "notes": "説明", "html_notes": "<body>説明</body>",
			"due_on": "2026-12-24", "start_on": "2026-12-01", "completed": true, "liked": true, "assignee": "u1"}), edits: []revertEdit{
			{field: "name", set: map[string]any{"name": "別の名前"}},
			{field: "notes", set: map[string]any{"notes": "別の説明", "html_notes": "<body>別の説明</body>"}},
			{field: "due_on", set: map[string]any{"due_on": "2026-12-28"}},
			{field: "start_on", set: map[string]any{"start_on": "2026-12-02"}},
			// (not completed clears the time, which completed again does not set)
			{field: "completed", set: map[string]any{"completed": false}, leaves: "tasks.completed_at 2026-11-13T09:00:00Z → <nil>"},
			{field: "liked", set: map[string]any{"liked": false}},
			{field: "assignee", set: map[string]any{"assignee": "u3"}},
		}},
		{name: "a custom type held", kind: OpUpdateTask, queue: queueTask(map[string]any{"resource_subtype": "custom", "custom_type": "ct1", "custom_type_status_option": "cs1"}),
			edits: []revertEdit{
				{field: "custom_type", set: map[string]any{"custom_type": "ct2", "custom_type_status_option": "cs2"}},
				{field: "custom_type_status_option", set: map[string]any{"custom_type_status_option": "cs1b"}},
			}},
		{name: "fields added", kind: OpCreateTask, queue: queueCreate(NewTask{ProjectGID: "p1", SectionGID: "s1"}), edits: append(taskEdits(),
			revertEdit{field: "custom_fields.cf1", set: map[string]any{"custom_fields": map[string]any{"cf1": "o2"}}})},
		{name: "a parent and a project added", kind: OpCreateTask, queue: queueCreate(NewTask{}), edits: []revertEdit{
			{field: "parent", set: map[string]any{"parent": "t5"}},
			{field: "project", set: map[string]any{"project": "p1"}},
		}},
		{name: "fields held", kind: OpCreateTask, queue: queueCreate(NewTask{ProjectGID: "p1", SectionGID: "s1", Notes: "説明", HTMLNotes: "<body>説明</body>",
			DueOn: "2026-12-24", StartOn: "2026-12-01", AssigneeGID: "u1"}), edits: []revertEdit{
			{field: "notes", set: map[string]any{"notes": "別の説明", "html_notes": "<body>別の説明</body>"}},
			{field: "due_on", set: map[string]any{"due_on": "2026-12-28"}},
			{field: "start_on", set: map[string]any{"start_on": "2026-12-02"}},
			{field: "assignee", set: map[string]any{"assignee": "u3"}},
			{field: "project", set: map[string]any{"project": "p2", "section": "s4"}},
			{field: "section", set: map[string]any{"section": "s2"}},
		}},
		{name: "a parent held", kind: OpCreateTask, queue: queueCreate(NewTask{ParentGID: "t5"}), edits: []revertEdit{
			{field: "parent", set: map[string]any{"parent": "t6"}},
		}},

		{name: "to a section", kind: OpMoveTask, queue: queueErr(func(s *Store, ctx context.Context) error {
			return s.MoveTaskLocal(ctx, "t1", "p1", "s2", testNow)
		}), edits: []revertEdit{
			{field: "project", set: map[string]any{"project": "p2", "section": "s4"}},
			{field: "section", set: map[string]any{"section": "s5"}},
			{field: "insert_before", set: map[string]any{"insert_before": "t7"}},
			{field: "insert_after", set: map[string]any{"insert_after": "t7"}},
		}},
		{name: "to a place", kind: OpMoveTask, queue: queueErr(func(s *Store, ctx context.Context) error {
			return s.MoveTaskAtLocal(ctx, "t1", "p1", "s2", Position{After: "t3"}, testNow)
		}), edits: []revertEdit{
			{field: "insert_after", set: map[string]any{"insert_after": "t7"}},
		}},
		{name: "under a task", kind: OpSetParent, queue: queueErr(func(s *Store, ctx context.Context) error {
			return s.SetParentLocal(ctx, "t1", "t5", Position{}, testNow)
		}), edits: []revertEdit{
			{field: "parent", set: map[string]any{"parent": "t6"}},
			// (the other subtasks keep the gap: their order is as before)
			{field: "insert_before", set: map[string]any{"insert_before": "x2"}, leaves: "tasks.subtask_position 1 → 2"},
			{field: "insert_after", set: map[string]any{"insert_after": "x1"}, leaves: "tasks.subtask_position 1 → 2"},
		}},
		{name: "a subtask", kind: OpSetParent, queue: queueErr(func(s *Store, ctx context.Context) error {
			return s.SetParentLocal(ctx, "x1", "t6", Position{}, testNow)
		}), edits: []revertEdit{
			{field: "parent", set: map[string]any{"parent": "t7"}},
		}},

		{name: "queued", kind: OpAddTag, queue: queueErr(func(s *Store, ctx context.Context) error {
			_, err := s.AddTagLocal(ctx, "t1", "g1", "", testNow)
			return err
		}), prep: []string{"DELETE FROM task_tags WHERE task_gid = 't1'"}, edits: []revertEdit{
			{field: "tag", set: map[string]any{"tag": "g2"}},
		}},
		{name: "queued", kind: OpRemoveTag, queue: queueErr(func(s *Store, ctx context.Context) error {
			return s.RemoveTagLocal(ctx, "t1", "g1", testNow)
		}), prep: []string{"INSERT OR IGNORE INTO task_tags(task_gid, tag_gid) VALUES('t1', 'g1'), ('t1', 'g2')"}, edits: []revertEdit{
			{field: "tag", set: map[string]any{"tag": "g2"}},
		}},
		{name: "queued", kind: OpAddFollower, queue: queueErr(func(s *Store, ctx context.Context) error {
			return s.SetFollowerLocal(ctx, "t1", "u1", true, testNow)
		}), edits: []revertEdit{
			{field: "user", set: map[string]any{"user": "u3"}},
		}},
		{name: "queued", kind: OpRemoveFollower, queue: queueErr(func(s *Store, ctx context.Context) error {
			return s.SetFollowerLocal(ctx, "t1", "u1", false, testNow)
		}), prep: []string{"INSERT INTO task_followers(task_gid, user_gid) VALUES('t1', 'u1'), ('t1', 'u3')"}, edits: []revertEdit{
			{field: "user", set: map[string]any{"user": "u3"}},
		}},
		{name: "queued", kind: OpAddProject, queue: queueErr(func(s *Store, ctx context.Context) error {
			return s.SetProjectLocal(ctx, "t1", "p3", "s6", true, testNow)
		}), edits: []revertEdit{
			{field: "project", set: map[string]any{"project": "p4", "section": ""}},
			{field: "section", set: map[string]any{"section": "s7"}},
		}},
		{name: "queued", kind: OpRemoveProject, queue: queueErr(func(s *Store, ctx context.Context) error {
			return s.SetProjectLocal(ctx, "t1", "p1", "", false, testNow)
		}), edits: []revertEdit{
			// (it holds the section the task was in, which a person has no field to choose)
			{field: "project", set: map[string]any{"project": "p2"}, refused: "section"},
		}},
		{name: "added", kind: OpRemoveProject, row: &readmodel.AddRow{Kind: "remove_project", Target: "t1", Fields: map[string]any{"project": "p1"}},
			edits: []revertEdit{
				// (an entry a person adds does not hold the section, nor any its place)
				{field: "project", set: map[string]any{"project": "p2"}, leaves: "task_memberships.section_gid s3 → ; task_memberships.position 0 → <nil>"},
			}},
		{name: "queued", kind: OpAddDependency, queue: queueErr(func(s *Store, ctx context.Context) error {
			return s.SetDependencyLocal(ctx, "t1", "t2", true, testNow)
		}), edits: []revertEdit{
			{field: "dependency", set: map[string]any{"dependency": "t3"}},
		}},
		{name: "queued", kind: OpRemoveDependency, queue: queueErr(func(s *Store, ctx context.Context) error {
			return s.SetDependencyLocal(ctx, "t1", "t2", false, testNow)
		}), prep: []string{"INSERT INTO task_dependencies(task_gid, dependency_gid) VALUES('t1', 't2'), ('t1', 't3')"}, edits: []revertEdit{
			{field: "dependency", set: map[string]any{"dependency": "t3"}},
		}},

		{name: "queued", kind: OpSetCustomField, queue: queueErr(func(s *Store, ctx context.Context) error {
			_, err := s.SetCustomFieldsLocal(ctx, "t1", []readmodel.FieldWrite{{FieldGID: "cf1", Value: "o1"}}, testNow)
			return err
		}), edits: []revertEdit{
			{field: "value", set: map[string]any{"value": "o2"}},
			{field: "value", set: map[string]any{"value": nil}},
		}},
		{name: "queued", kind: OpAddComment, queue: queueErr(func(s *Store, ctx context.Context) error {
			_, err := s.AddRichCommentLocal(ctx, "t1", "入れました", "<body>入れました</body>", UserRef{GID: "me", Name: "me"}, testNow)
			return err
		}), edits: []revertEdit{
			{field: "text", set: map[string]any{"text": "直しました", "html_text": "<body>直しました</body>"}},
		}},
		{name: "queued", kind: OpUpdateStory, queue: queueErr(func(s *Store, ctx context.Context) error {
			return s.EditCommentLocal(ctx, "c9", "二つ目", "<body>二つ目</body>", testNow)
		}), edits: []revertEdit{
			{field: "text", set: map[string]any{"text": "三つ目", "html_text": "<body>三つ目</body>"}},
		}},

		{name: "queued", kind: OpCreateStatus, queue: queueErr(func(s *Store, ctx context.Context) error {
			_, err := s.CreateStatusLocal(ctx, "p1", "on_track", "題", "本文", "<body>本文</body>", UserRef{}, testNow)
			return err
		}), edits: []revertEdit{
			{field: "title", set: map[string]any{"title": "別の題"}},
			{field: "text", set: map[string]any{"text": "別", "html_text": "<body>別</body>"}},
			{field: "status_type", set: map[string]any{"status_type": "at_risk"}},
		}},
		{name: "queued", kind: OpUpdateProject, queue: queueErr(func(s *Store, ctx context.Context) error {
			return s.UpdateProjectLocal(ctx, "p1", map[string]any{"due_on": "2026-12-31"}, testNow)
		}), edits: []revertEdit{
			{field: "notes", set: map[string]any{"notes": "別", "html_notes": "<body>別</body>"}},
			{field: "owner", set: map[string]any{"owner": "u1"}},
			{field: "start_on", set: map[string]any{"start_on": "2026-12-02"}},
			{field: "due_on", set: map[string]any{"due_on": "2027-01-15"}},
			{field: "color", set: map[string]any{"color": "dark-red"}},
		}},
		{name: "queued", kind: OpUpdateBrief, queue: queueErr(func(s *Store, ctx context.Context) error {
			return s.UpdateProjectBriefLocal(ctx, "p1", BriefEdit{Title: "題", Text: "本文", HTMLText: "<body>本文</body>"}, testNow)
		}), edits: []revertEdit{
			{field: "title", set: map[string]any{"title": "別の題"}},
			{field: "text", set: map[string]any{"text": "別", "html_text": "<body>別</body>"}},
		}},
		{name: "queued", kind: OpCreateSection, queue: queueErr(func(s *Store, ctx context.Context) error {
			_, err := s.CreateSectionLocal(ctx, "p1", "作る", "", "s1", testNow)
			return err
		}), edits: []revertEdit{
			{field: "name", set: map[string]any{"name": "別"}},
			{field: "before", set: map[string]any{"before": "s1"}},
			{field: "after", set: map[string]any{"after": "s2"}},
		}},
		{name: "queued", kind: OpRenameSection, queue: queueErr(func(s *Store, ctx context.Context) error {
			return s.RenameSectionLocal(ctx, "s1", "新しい", testNow)
		}), edits: []revertEdit{
			{field: "name", set: map[string]any{"name": "別"}},
		}},
		{name: "queued", kind: OpInsertSection, queue: queueErr(func(s *Store, ctx context.Context) error {
			return s.MoveSectionLocal(ctx, "s1", "", "s2", testNow)
		}), edits: []revertEdit{
			{field: "before", set: map[string]any{"before": "s2"}},
			{field: "after", set: map[string]any{"after": "s5"}},
		}},
		{name: "queued", kind: OpUpdateTag, queue: queueErr(func(s *Store, ctx context.Context) error {
			return s.UpdateTagLocal(ctx, "g1", map[string]any{"name": "とても急ぎ", "color": "dark-red"}, testNow)
		}), edits: []revertEdit{
			{field: "name", set: map[string]any{"name": "別"}},
			{field: "color", set: map[string]any{"color": "dark-blue"}},
		}},
		{name: "queued", kind: OpCreateEnumOption, queue: queueErr(func(s *Store, ctx context.Context) error {
			_, _, err := s.AddEnumOptionLocal(ctx, "cf1", "中", testNow)
			return err
		}), edits: []revertEdit{
			{field: "name", set: map[string]any{"name": "ふつう"}},
		}},
		{name: "queued", kind: OpMoveMySection, queue: queueErr(func(s *Store, ctx context.Context) error {
			return s.MoveMySectionLocal(ctx, "t1", "m2", testNow)
		}), prep: []string{"UPDATE tasks SET assignee_gid = 'me' WHERE gid = 't1'"}, edits: []revertEdit{
			{field: "section", set: map[string]any{"section": "m3"}},
		}},
		{name: "queued", kind: OpAddTimeEntry, queue: queueErr(func(s *Store, ctx context.Context) error {
			_, err := s.AddTimeEntryLocal(ctx, "t1", 30, "2026-12-18", UserRef{GID: "me", Name: "me"}, testNow)
			return err
		}), edits: []revertEdit{
			{field: "duration_minutes", set: map[string]any{"duration_minutes": 45}},
			{field: "entered_on", set: map[string]any{"entered_on": "2026-12-16"}},
		}},
		{name: "queued", kind: OpUpdateTimeEntry, queue: queueErr(func(s *Store, ctx context.Context) error {
			return s.UpdateTimeEntryLocal(ctx, "te1", 40, "2026-12-18", testNow)
		}), edits: []revertEdit{
			{field: "duration_minutes", set: map[string]any{"duration_minutes": 45}},
			{field: "entered_on", set: map[string]any{"entered_on": "2026-12-16"}},
		}},

		{name: "queued", kind: outbox.KindGitHubSetField, gh: true, queue: func(t *testing.T, s *Store, _ context.Context) {
			w := statusWrite("O_b")
			w.Display = "Doing"
			queueGitHubAs(t, s, testApprovalID, w)
		}, edits: []revertEdit{
			{field: "value", set: map[string]any{"value": "O_c"}},
		}},
		{name: "queued", kind: outbox.KindGitHubCreateDraft, gh: true, queue: sendDraft(""), edits: []revertEdit{
			{field: "title", set: map[string]any{"title": "別の題"}},
			{field: "body", set: map[string]any{"body": "別"}, unseen: true},
		}},
		{name: "queued", kind: outbox.KindGitHubCreateIssue, gh: true, prep: []string{"INSERT INTO gh_pulls(id, repo, number) VALUES('gh:PR_2', 'amasok/other', 2)"},
			queue: sendDraft("amasok/other"), edits: []revertEdit{
				{field: "title", set: map[string]any{"title": "別の題"}},
				{field: "body", set: map[string]any{"body": "別"}, unseen: true},
				{field: "repo", set: map[string]any{"repo": "amasok/asagao"}},
			}},
		{name: "queued", kind: outbox.KindGitHubAddComment, gh: true, prep: []string{"UPDATE gh_project_items SET repo = 'amasok/asagao', number = 1, content_id = 'gh:I_1' WHERE id = 'gh:PVTI_1'"},
			queue: func(t *testing.T, s *Store, _ context.Context) {
				_, err := s.QueueGitHubComment(asQueue(testApprovalID, "add_github_comment"), readmodel.GitHubCommentWrite{Item: "gh:PVTI_1",
					Specs: []string{"amasok/1"}, By: "mcp:x", Build: func(_ readmodel.GitHubCommentTarget, marker string) (string, error) {
						return outbox.GitHubCommentEdited("入れました", marker)
					}}, testNow)
				must(t, err)
				sealed(t, s, testApprovalID)
			}, edits: []revertEdit{
				{field: "body", set: map[string]any{"body": "別"}, unseen: true},
			}},
	}
}

// dumpAll is every table but those that say who changed an approval and when, and the
// store's own (the outbox last).
func dumpAll(t *testing.T, s *Store) (cache, entries string) {
	t.Helper()
	tables, err := queryStrings(context.Background(), s.db, `SELECT name FROM sqlite_master WHERE type = 'table'
		AND name NOT LIKE 'sqlite_%' AND sql NOT LIKE 'CREATE VIRTUAL%' AND name NOT LIKE '%fts%'
		AND name NOT IN ('approvals', 'asana_changes', 'asana_changes_meta', 'desk_activity') ORDER BY name`)
	must(t, err)
	if len(tables) < 40 || !slices.Contains(tables, "task_memberships") || !slices.Contains(tables, "outbox") {
		t.Fatalf("tables = %v", tables)
	}
	var b strings.Builder
	for _, table := range tables {
		var lines []string
		rows, err := s.db.Query("SELECT * FROM " + table)
		must(t, err)
		cols, err := rows.Columns()
		must(t, err)
		for rows.Next() {
			vals, ptrs := make([]any, len(cols)), make([]any, len(cols))
			for i := range vals {
				ptrs[i] = &vals[i]
			}
			must(t, rows.Scan(ptrs...))
			l := table + ":"
			for i, c := range cols {
				l += fmt.Sprintf(" %s=%v", c, vals[i])
			}
			if !strings.HasPrefix(l, "desk_meta: key=asana_rev ") { // (counts the writes)
				lines = append(lines, l)
			}
		}
		must(t, rows.Err())
		rows.Close()
		slices.Sort(lines)
		if table == "outbox" {
			entries = strings.Join(lines, "\n")
			continue
		}
		b.WriteString(strings.Join(lines, "\n") + "\n")
	}
	return b.String(), entries
}

// usersLater queues the user's own changes of t1 after the approval's: each stays shown.
func usersLater(t *testing.T, s *Store) {
	t.Helper()
	ctx := asTUI(context.Background())
	_, err := s.AddTagLocal(ctx, "t1", "g3", "", testNow)
	must(t, err)
	must(t, s.SetFollowerLocal(ctx, "t1", "u4", true, testNow))
	must(t, s.SetProjectLocal(ctx, "t1", "p5", "", true, testNow))
	must(t, s.SetDependencyLocal(ctx, "t1", "t7", true, testNow))
}

// putBack is the request that gives entry now the values of doc fields it had as was.
func putBack(was, now Op) (set map[string]any, remove []string) {
	set = map[string]any{}
	for _, f := range revertFields {
		if !approval.HasField(was.Kind, f) {
			continue
		}
		for _, k := range approval.PayloadKeys(f) {
			v, had := was.Payload[k]
			cur, has := now.Payload[k]
			switch {
			case had && (!has || !sameJSON(v, cur)):
				set[k] = v
			case !had && has:
				remove = append(remove, k)
			}
		}
	}
	if was.Kind == OpCreateTask && !sameJSON(was.Payload["custom_fields"], now.Payload["custom_fields"]) {
		set["custom_fields"] = map[string]any{"cf1": nil}
	}
	if body, ok := set["body"].(string); ok { // (as a person sees it: without its marker)
		set["body"] = outbox.GitHubEditableBody(body, outbox.FieldStr(was, "marker"))
	}
	for _, p := range [][2]string{{"before", "after"}, {"after", "before"}} { // (one put back takes the other out)
		if _, ok := set[p[0]]; ok {
			remove = slices.DeleteFunc(remove, func(k string) bool { return k == p[1] })
		}
	}
	return set, remove
}

// revertFields are the names of the doc fields of every kind (a create's custom fields aside).
var revertFields = []string{"name", "title", "notes", "text", "body", "due_on", "start_on", "entered_on", "completed", "liked",
	"assignee", "user", "owner", "color", "status_type", "duration_minutes", "repo", "project", "section", "parent", "dependency",
	"insert_before", "insert_after", "before", "after", "tag", "resource_subtype", "approval_status", "custom_type",
	"custom_type_status_option", "value"}

func TestEditThenRevertEveryKind(t *testing.T) {
	covered := map[string]bool{}
	for _, c := range revertCases() {
		for i, e := range c.edits {
			covered[string(c.kind)+" "+e.field] = true
			for _, later := range []bool{false, true} {
				if later && c.gh {
					continue
				}
				t.Run(fmt.Sprintf("%s/%s/%s_%d/later=%v", c.kind, c.name, e.field, i, later), func(t *testing.T) {
					revertOne(t, c, e, later)
				})
			}
		}
	}
	for _, k := range outbox.AllKinds() {
		for _, f := range append(slices.Clone(revertFields), "custom_fields.cf1") {
			if approval.HasField(k, f) && !covered[string(k)+" "+f] {
				t.Errorf("no case changes %s of %s", f, k)
			}
		}
	}
}

func revertOne(t *testing.T, c revertCase, e revertEdit, later bool) {
	var s *Store
	if c.gh {
		s = ghEditStore(t)
	} else {
		s = revertStore(t)
	}
	for _, q := range c.prep {
		if _, err := s.db.Exec(q); err != nil {
			t.Fatalf("%s: %v", q, err)
		}
	}
	ctx := asBatch(testApprovalID, "理由")
	if c.row != nil {
		_, err := s.AddRichCommentLocal(ctx, "t1", "入れました", "<body>入れました</body>", UserRef{GID: "me", Name: "me"}, testNow)
		must(t, err)
		oneEntry(t, s, ctx)
		if changed, err := s.AddApprovalRows(tuiCtx(), readmodel.AddRowsRequest{ID: testApprovalID, Fingerprint: shownNow(t, s),
			Rows: []readmodel.AddRow{*c.row}, At: testNow}); err != nil || changed {
			t.Fatalf("add: %v %v", changed, err)
		}
	} else {
		c.queue(t, s, ctx)
	}
	if later {
		usersLater(t, s)
	}
	ops := approvalOpsOf(t, s, testApprovalID)
	was := ops[len(ops)-1]
	if was.Kind != c.kind {
		t.Fatalf("queued %s", was.Kind)
	}
	fp := shownNow(t, s)
	cache, entries := dumpAll(t, s)

	changed, err := editSet(s, was.ApprovalSeq, e.set)
	if e.refused != "" {
		if err == nil || !strings.Contains(err.Error(), e.refused) {
			t.Fatalf("not refused: %v %v", changed, err)
		}
		if c2, e2 := dumpAll(t, s); c2 != cache || e2 != entries {
			t.Errorf("refused, but wrote:\n%s", diffDump(cache+entries, c2+e2))
		}
		return
	}
	if err != nil || changed {
		t.Fatalf("change: %v %v", changed, err)
	}
	now := entryOf(t, s, was.ApprovalSeq)
	if shownNow(t, s) == fp {
		t.Error("the fingerprint did not change")
	}
	if c2, _ := dumpAll(t, s); (c2 == cache) != e.unseen {
		t.Errorf("the cache shows the change: %v", c2 != cache)
	}

	set, remove := putBack(was, now)
	if changed, err := editSet(s, was.ApprovalSeq, set, remove...); err != nil || changed {
		t.Fatalf("put back %v, without %v: %v %v", set, remove, changed, err)
	}
	if shownNow(t, s) != fp {
		t.Error("the fingerprint is not as before")
	}
	if ed := edits(t, s); ed.ChangedEntry(was.ApprovalSeq) && c.row == nil {
		t.Errorf("still changed: %+v", ed.Entries)
	}
	cacheNow, entriesNow := dumpAll(t, s)
	if got := leftBy(cache+entries, cacheNow+entriesNow); got != e.leaves {
		t.Errorf("not as before: %q, want %q\n%s", got, e.leaves, diffDump(cache+entries, cacheNow+entriesNow))
	}
}

// leftBy is how dump b differs from a, the values alone when the rows are the same ones:
// "tasks.completed 0 → 1" ("; " between).
func leftBy(a, b string) string {
	var was, now, out []string
	for _, l := range strings.Split(diffDump(a, b), "\n") {
		if r, ok := strings.CutPrefix(l, "- "); ok {
			was = append(was, r)
		} else if r, ok := strings.CutPrefix(l, "+ "); ok {
			now = append(now, r)
		}
	}
	if len(was) != len(now) {
		return diffDump(a, b)
	}
	for i := range was {
		x, y := strings.Split(was[i], " "), strings.Split(now[i], " ")
		if len(x) != len(y) || x[0] != y[0] {
			return diffDump(a, b)
		}
		for j := range x {
			if x[j] != y[j] {
				_, to, _ := strings.Cut(y[j], "=")
				k, from, _ := strings.Cut(x[j], "=")
				out = append(out, fmt.Sprintf("%s.%s %s → %s", strings.TrimSuffix(x[0], ":"), k, from, to))
			}
		}
	}
	return strings.Join(out, "; ")
}
