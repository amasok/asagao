package store

import (
	"context"
	"slices"
	"testing"
	"time"

	"github.com/amasok/asagao/internal/asana"
	"github.com/amasok/asagao/internal/asana/model"
	"github.com/amasok/asagao/internal/domain/approval"
	"github.com/amasok/asagao/internal/domain/outbox"
)

// Issue #383: an approval that stopped part of the way (failed, held) keeps its entries
// that were sent, state sent. They are in Asana: a pull shows what Asana has now over
// them, and nothing says that they are still to be sent.

// sentThenFailed queues what write writes in approval apvA, with a change of t2's due date
// after it; the first are sent, the last is refused, and the approval fails.
func sentThenFailed(t *testing.T, s *Store, write func(ctx context.Context) error) {
	t.Helper()
	ctx := context.Background()
	q := asQueue(apvA, "batch")
	must(t, write(q))
	written := len(approvalOpsOf(t, s, apvA))
	if written == 0 {
		t.Fatal("nothing was queued")
	}
	must(t, s.UpdateTaskLocal(q, "t2", map[string]any{"due_on": "2026-12-31"}, testNow))
	sealed(t, s, apvA)
	approveAll(t, s, apvA)
	for _, op := range approvalOpsOf(t, s, apvA) {
		if op.ApprovalSeq <= written {
			must(t, s.CompleteApprovedOp(ctx, op.ID))
		}
	}
	must(t, s.FailApproval(ctx, apvA, "断られた"))
	for _, op := range approvalOpsOf(t, s, apvA) {
		want := outbox.StateAwaitingApproval
		if op.ApprovalSeq <= written {
			want = outbox.StateSent
		}
		if op.State != want {
			t.Fatalf("entry %d is %s, want %s", op.ApprovalSeq, op.State, want)
		}
	}
	if st, _, _, err := s.ApprovalState(ctx, apvA); err != nil || st != approval.StateFailed {
		t.Fatalf("approval = %s %v", st, err)
	}
}

func getTask(t *testing.T, s *Store, gid string) *TaskDetail {
	t.Helper()
	d, err := s.GetTask(context.Background(), gid)
	must(t, err)
	return d
}

// The fields of a task, its section, tags, followers, projects, parent, custom fields and
// dependencies: the pull's win over the ones sent, and the task is not pending.
func TestPullWinsOverSentEntriesOfTask(t *testing.T) {
	ref := func(g string) *asana.Ref { return &asana.Ref{GID: g} }
	p1 := asana.Membership{Project: ref("p1"), Section: ref("s1")}
	base := asana.Task{GID: "t1", Name: "ソファを買う", Memberships: []asana.Membership{p1}, Followers: []asana.Ref{}, Tags: []asana.Ref{}}
	for _, tc := range []struct {
		name  string
		setup func(s *Store) error
		write func(s *Store, ctx context.Context) error
		pull  func(*asana.Task)
		query string // what is read of the cache
		want  string
	}{
		{"name", nil, func(s *Store, ctx context.Context) error {
			return s.UpdateTaskLocal(ctx, "t1", map[string]any{"name": "エージェントの名前"}, testNow)
		}, func(k *asana.Task) { k.Name = "ほかの人の名前" }, "SELECT name FROM tasks WHERE gid = 't1'", "ほかの人の名前"},
		{"section", nil, func(s *Store, ctx context.Context) error {
			return s.MoveTaskLocal(ctx, "t1", "p1", "s2", testNow)
		}, nil, "SELECT section_gid FROM task_memberships WHERE task_gid = 't1' AND project_gid = 'p1'", "s1"},
		{"custom field", nil, func(s *Store, ctx context.Context) error {
			_, err := s.SetCustomFieldLocal(ctx, "t1", "cf9", "エージェント", testNow)
			return err
		}, func(k *asana.Task) {
			k.CustomFields = []asana.CustomField{{GID: "cf9", Name: "メモ", ResourceSubtype: CFText, TextValue: strp("ほかの人"), DisplayValue: strp("ほかの人")}}
		}, "SELECT value FROM task_custom_fields WHERE task_gid = 't1' AND field_gid = 'cf9'", `"ほかの人"`},
		{"tag", nil, func(s *Store, ctx context.Context) error {
			_, err := s.AddTagLocal(ctx, "t1", "g1", "買い物", testNow)
			return err
		}, nil, "SELECT count(*) FROM task_tags WHERE task_gid = 't1'", "0"},
		{"follower", nil, func(s *Store, ctx context.Context) error {
			return s.SetFollowerLocal(ctx, "t1", "u2", true, testNow)
		}, nil, "SELECT count(*) FROM task_followers WHERE task_gid = 't1'", "0"},
		{"project", nil, func(s *Store, ctx context.Context) error {
			return s.SetProjectLocal(ctx, "t1", "p2", "", true, testNow)
		}, nil, "SELECT count(*) FROM task_memberships WHERE task_gid = 't1' AND project_gid = 'p2'", "0"},
		{"parent", nil, func(s *Store, ctx context.Context) error {
			return s.SetParentLocal(ctx, "t1", "t3", Position{}, testNow)
		}, nil, "SELECT parent_gid FROM tasks WHERE gid = 't1'", ""},
		{"dependency", nil, func(s *Store, ctx context.Context) error {
			return s.SetDependencyLocal(ctx, "t1", "t3", true, testNow)
		}, func(k *asana.Task) { k.Dependencies = []asana.Ref{} }, "SELECT count(*) FROM task_dependencies WHERE task_gid = 't1'", "0"},
		{"my section", func(s *Store) error {
			_, err := s.db.Exec("INSERT INTO my_task_sections(gid, workspace_gid, name, position) VALUES('m1', 'w1', '今日', 0), ('m2', 'w1', 'あとで', 1)")
			if err == nil {
				_, err = s.db.Exec("UPDATE tasks SET workspace_gid = 'w1', assignee_gid = 'me' WHERE gid = 't1'")
			}
			return err
		}, func(s *Store, ctx context.Context) error {
			return s.MoveMySectionLocal(ctx, "t1", "m2", testNow)
		}, func(k *asana.Task) {
			k.Workspace, k.Assignee = ref("w1"), ref("me")
			k.AssigneeSection = model.OptionalRef{Set: true, Ref: ref("m1")}
		}, "SELECT assignee_section_gid FROM tasks WHERE gid = 't1'", "m1"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := textFieldStore(t)
			ctx := context.Background()
			if tc.setup != nil {
				must(t, tc.setup(s))
			}
			sentThenFailed(t, s, func(ctx context.Context) error { return tc.write(s, ctx) })
			if getTask(t, s, "t1").Pending {
				t.Error("t1 is shown as not sent")
			}
			pulled := base
			if tc.pull != nil {
				tc.pull(&pulled)
			}
			must(t, s.UpsertTasks(ctx, []asana.Task{pulled, {GID: "t2", Name: "別のタスク", DueOn: "2026-12-01"}}))
			var got string
			must(t, s.db.QueryRow(tc.query).Scan(&got))
			if got != tc.want {
				t.Errorf("the cache has %q after the pull, want Asana's %q", got, tc.want)
			}
			// what is not sent stays shown
			if d := getTask(t, s, "t2"); d.DueOn != "2026-12-31" || !d.AwaitingApproval {
				t.Errorf("t2 = due %s, awaiting %v", d.DueOn, d.AwaitingApproval)
			}
		})
	}
}

// A change of the user's own of the same field, not sent, still wins over the pull.
func TestUnsentAfterSentStaysShown(t *testing.T) {
	s := textFieldStore(t)
	ctx := context.Background()
	sentThenFailed(t, s, func(ctx context.Context) error {
		return s.UpdateTaskLocal(ctx, "t1", map[string]any{"name": "エージェントの名前"}, testNow)
	})
	must(t, s.UpdateTaskLocal(asTUI(ctx), "t1", map[string]any{"name": "自分の名前"}, testNow))
	must(t, s.UpsertTasks(ctx, []asana.Task{{GID: "t1", Name: "ほかの人の名前"}}))
	if d := getTask(t, s, "t1"); d.Name != "自分の名前" || !d.Pending {
		t.Fatalf("t1 = %q, pending %v", d.Name, d.Pending)
	}
}

// The comments, attachments, time entries and notifications of a sent change.
func TestPullWinsOverSentEntriesOnTask(t *testing.T) {
	s := textFieldStore(t)
	ctx := context.Background()
	me := &asana.Ref{GID: "me", Name: "Me"}
	stories := func(text string) []asana.Story {
		return []asana.Story{{GID: "c8", Type: "comment", Text: text, CreatedBy: me}, {GID: "c9", Type: "comment", Text: "残る", CreatedBy: me}}
	}
	entries := func(min int) []asana.TimeEntry {
		return []asana.TimeEntry{{GID: "e1", DurationMinutes: min, EnteredOn: "2026-11-01", CreatedBy: me},
			{GID: "e2", DurationMinutes: 5, EnteredOn: "2026-11-01", CreatedBy: me}}
	}
	notes := []asana.Notification{{GID: "n1", CreatedAt: testNow}}
	must(t, s.ReplaceStories(ctx, "t1", stories("元"), testNow))
	must(t, s.UpsertAttachment(ctx, "t1", attachmentFixture("77")))
	must(t, s.ReplaceTimeEntries(ctx, "t1", entries(10), testNow))
	must(t, s.ReplaceNotifications(ctx, "w1", notes))
	sentThenFailed(t, s, func(ctx context.Context) error {
		if err := s.EditCommentLocal(ctx, "c8", "エージェント", "", testNow); err != nil {
			return err
		}
		if err := s.DeleteCommentLocal(ctx, "c9", testNow); err != nil {
			return err
		}
		if err := s.DeleteAttachmentLocal(ctx, "77", testNow); err != nil {
			return err
		}
		if err := s.UpdateTimeEntryLocal(ctx, "e1", 30, "2026-11-01", testNow); err != nil {
			return err
		}
		if err := s.DeleteTimeEntryLocal(ctx, "e2", testNow); err != nil {
			return err
		}
		_, err := s.MarkNotificationsLocal(ctx, []string{"n1"}, true, testNow)
		return err
	})
	later := testNow.Add(time.Hour)
	must(t, s.ReplaceStories(ctx, "t1", stories("ほかで直した"), later))
	must(t, s.ReplaceAttachments(ctx, "t1", []asana.Attachment{attachmentFixture("77")}))
	must(t, s.ReplaceTimeEntries(ctx, "t1", entries(20), later))
	must(t, s.ReplaceNotifications(ctx, "w1", notes))

	d := getTask(t, s, "t1")
	if len(d.Stories) != 2 {
		t.Errorf("comments = %+v, want both of Asana's", d.Stories)
	}
	for _, st := range d.Stories {
		if st.Pending || st.GID == "c8" && st.Text != "ほかで直した" {
			t.Errorf("comment %s = %q, pending %v", st.GID, st.Text, st.Pending)
		}
	}
	if n := rowCount(t, s, "attachments WHERE gid = '77'"); n != 1 {
		t.Error("the attachment Asana has is not shown")
	}
	te, err := s.TimeEntries(ctx, "t1")
	must(t, err)
	if len(te.Entries) != 2 {
		t.Errorf("time entries = %+v", te.Entries)
	}
	for _, e := range te.Entries {
		if e.Pending || e.GID == "e1" && e.DurationMinutes != 20 {
			t.Errorf("time entry %s = %d min, pending %v", e.GID, e.DurationMinutes, e.Pending)
		}
	}
	ns, err := s.ListNotifications(ctx, NotificationFilter{})
	must(t, err)
	if len(ns) != 1 || ns[0].Read || ns[0].Pending {
		t.Errorf("notifications = %+v, want Asana's unread one, not pending", ns)
	}
}

// The projects, sections, tags and briefs of a sent change.
func TestPullWinsOverSentEntriesOfProject(t *testing.T) {
	s := textFieldStore(t)
	ctx := context.Background()
	must(t, s.UpsertTags(ctx, []asana.Tag{{GID: "g1", Name: "買い物"}, {GID: "g2", Name: "消す"}}))
	secs := []asana.Section{{GID: "s1", Name: "家具"}, {GID: "s2", Name: "手続き"}, {GID: "s3", Name: "空"}}
	must(t, s.ReplaceSections(ctx, "p1", secs))
	brief := &asana.ProjectBrief{GID: "b1", Title: "元", Text: "元"}
	must(t, s.SaveProjectOverview(ctx, "p1", nil, BriefAvailable, brief, testNow))
	sentThenFailed(t, s, func(ctx context.Context) error {
		if err := s.UpdateProjectLocal(ctx, "p1", map[string]any{"color": "dark-green"}, testNow); err != nil {
			return err
		}
		if err := s.RenameSectionLocal(ctx, "s1", "エージェント", testNow); err != nil {
			return err
		}
		if err := s.DeleteSectionLocal(ctx, "s3", testNow); err != nil {
			return err
		}
		if err := s.UpdateTagLocal(ctx, "g1", map[string]any{"name": "エージェント"}, testNow); err != nil {
			return err
		}
		if err := s.DeleteTagLocal(ctx, "g2", testNow); err != nil {
			return err
		}
		if err := s.SetProjectFieldLocal(ctx, "p1", "cf9", false, testNow); err != nil {
			return err
		}
		return s.UpdateProjectBriefLocal(ctx, "p1", BriefEdit{Title: "エージェント", Text: "本文", HTMLText: "<body>本文</body>"}, testNow)
	})
	must(t, s.UpsertProjects(ctx, "w1", []asana.Project{{GID: "p1", Name: "P", Color: "dark-blue"}}, "me"))
	secs[0].Name = "ほかの人"
	must(t, s.ReplaceSections(ctx, "p1", secs))
	must(t, s.UpsertTags(ctx, []asana.Tag{{GID: "g1", Name: "ほかの人"}, {GID: "g2", Name: "消す"}}))
	must(t, s.ReplaceProjectCustomFields(ctx, "p1", []asana.CustomFieldSetting{
		{CustomField: asana.CustomField{GID: "cf9", Name: "メモ", ResourceSubtype: CFText}}}))
	brief.Title = "ほかの人"
	must(t, s.SaveProjectOverview(ctx, "p1", nil, BriefAvailable, brief, testNow))

	o, err := s.ProjectOverview(ctx, "p1")
	must(t, err)
	if o.Color != "dark-blue" || o.Pending || o.Brief == nil || o.Brief.Title != "ほかの人" || o.BriefPending {
		t.Errorf("project = %q pending %v, brief %+v pending %v", o.Color, o.Pending, o.Brief, o.BriefPending)
	}
	for q, want := range map[string]string{
		"SELECT name FROM sections WHERE gid = 's1'":       "ほかの人",
		"SELECT count(*) FROM sections WHERE gid = 's3'":   "1",
		"SELECT name FROM tags WHERE gid = 'g1'":           "ほかの人",
		"SELECT count(*) FROM tags WHERE gid = 'g2'":       "1",
		"SELECT count(*) FROM project_custom_fields":       "1",
		"SELECT count(*) FROM sections WHERE gid = 's2'":   "1",
		"SELECT section_gid FROM task_memberships LIMIT 1": "s1",
	} {
		var got string
		must(t, s.db.QueryRow(q).Scan(&got))
		if got != want {
			t.Errorf("%s = %q, want %q", q, got, want)
		}
	}
	fields, err := s.ProjectFields(ctx, "p1")
	must(t, err)
	if len(fields) != 1 || fields[0].Pending || !fields[0].Attached {
		t.Errorf("fields = %+v", fields)
	}
}

// A task deleted by a sent entry and restored in Asana is shown again, and can be deleted
// again.
func TestTaskRestoredAfterSentDelete(t *testing.T) {
	s := textFieldStore(t)
	ctx := context.Background()
	q := asQueue(apvA, "batch")
	_, err := s.DeleteTaskLocal(q, "t1", testNow)
	must(t, err)
	must(t, s.UpdateTaskLocal(q, "t2", map[string]any{"due_on": "2026-12-31"}, testNow))
	sealed(t, s, apvA)
	approveAll(t, s, apvA)
	must(t, s.CompleteDelete(ctx, approvalOpsOf(t, s, apvA)[0].ID, "t1"))
	must(t, s.FailApproval(ctx, apvA, "断られた"))

	must(t, s.UpsertTasks(ctx, []asana.Task{{GID: "t1", Name: "戻した"}}))
	ts, err := s.ListTasks(ctx, TaskFilter{})
	must(t, err)
	if !slices.Contains(gids(ts), "t1") {
		t.Fatalf("tasks = %v: the restored task is hidden", gids(ts))
	}
	if _, err := s.DeleteTaskLocal(asTUI(ctx), "t1", testNow); err != nil {
		t.Fatal(err)
	}
	if h := humanOps(t, s); len(h) != 1 || h[0].Kind != OpDeleteTask {
		t.Fatalf("the user's entries = %+v, want the delete", h)
	}
}

// A field an approval added to the project is there once that entry is sent: the values set
// in it do not wait for the approval to end.
func TestSentFieldSettingIsNotWaitedFor(t *testing.T) {
	s := textFieldStore(t)
	ctx := context.Background()
	must(t, s.ReplaceProjectCustomFields(ctx, "p1", nil))
	_, err := s.db.Exec("INSERT INTO workspace_custom_fields(workspace_gid, field_gid, position) VALUES('w1', 'cf9', 0)")
	must(t, err)
	sentThenFailed(t, s, func(ctx context.Context) error {
		return s.SetProjectFieldLocal(ctx, "p1", "cf9", true, testNow)
	})
	if queued, err := s.FieldSettingQueued(ctx, "t1", "cf9"); err != nil || queued {
		t.Fatalf("queued = %v %v: the field is in Asana already", queued, err)
	}
}

// Asana's order of a section and of the subtasks wins over a place already sent.
func TestPullWinsOverSentOrder(t *testing.T) {
	s := textFieldStore(t)
	ctx := context.Background()
	in := []asana.Membership{{Project: &asana.Ref{GID: "p1"}, Section: &asana.Ref{GID: "s1"}}}
	tasks := []asana.Task{{GID: "a", Name: "a", Memberships: in}, {GID: "b", Name: "b", Memberships: in},
		{GID: "x", Name: "x", Parent: &asana.Ref{GID: "t3"}}, {GID: "y", Name: "y"}}
	must(t, s.UpsertTasks(ctx, tasks))
	must(t, s.SetSectionTaskOrder(ctx, "s1", []string{"a", "b"}))
	must(t, s.SetSubtaskOrder(ctx, "t3", []string{"x"}))
	sentThenFailed(t, s, func(ctx context.Context) error {
		if err := s.MoveTaskAtLocal(ctx, "b", "p1", "s1", Position{Before: "a"}, testNow); err != nil {
			return err
		}
		return s.SetParentLocal(ctx, "y", "t3", Position{Before: "x"}, testNow)
	})
	must(t, s.SetSectionTaskOrder(ctx, "s1", []string{"a", "b"}))
	must(t, s.SetSubtaskOrder(ctx, "t3", []string{"x", "y"}))
	for q, want := range map[string]string{
		"SELECT group_concat(task_gid) FROM (SELECT task_gid FROM task_memberships WHERE task_gid IN ('a', 'b') ORDER BY position)": "a,b",
		"SELECT group_concat(gid) FROM (SELECT gid FROM tasks WHERE gid IN ('x', 'y') ORDER BY subtask_position)":                   "x,y",
	} {
		var got string
		must(t, s.db.QueryRow(q).Scan(&got))
		if got != want {
			t.Errorf("order = %s, want Asana's %s", got, want)
		}
	}
}

// Two marks of one notification keep their order while the first is not sent only.
func TestSentMarkDoesNotHoldTheNext(t *testing.T) {
	s := textFieldStore(t)
	ctx := context.Background()
	must(t, s.ReplaceNotifications(ctx, "w1", []asana.Notification{{GID: "n1", CreatedAt: testNow}, {GID: "n2", CreatedAt: testNow}}))
	sentThenFailed(t, s, func(ctx context.Context) error {
		_, err := s.MarkNotificationsLocal(ctx, []string{"n1"}, true, testNow)
		return err
	})
	must(t, s.ReplaceNotifications(ctx, "w1", []asana.Notification{{GID: "n1", CreatedAt: testNow}, {GID: "n2", CreatedAt: testNow}}))
	_, err := s.MarkNotificationsLocal(asTUI(ctx), []string{"n1", "n2"}, true, testNow)
	must(t, err)
	h := humanOps(t, s)
	if len(h) != 2 {
		t.Fatalf("the user's entries = %+v", h)
	}
	i := slices.IndexFunc(h, func(op Op) bool { return op.TaskGID == "n2" })
	along, err := s.PendingNotificationMarks(ctx, h[i], 10)
	must(t, err)
	if len(along) != 1 || along[0].TaskGID != "n1" {
		t.Fatalf("sent along = %+v, want n1's", along)
	}
}
