package store

import (
	"context"
	"errors"
	"slices"
	"testing"

	"github.com/amasok/asagao/internal/domain/approval"
	"github.com/amasok/asagao/internal/domain/task"
	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/readmodel"
)

// The entries of a task's fields, custom fields, move, parent and comments (Issue #387 段
// 4b, openspec/changes/outbox-core design-edit.md 2 章): what is refused, what is shown and
// what comes back when one is taken out and put back.

// commentFirst queues [1], a comment on t2, so that what is queued next is not the only
// entry of the approval.
func commentFirst(t *testing.T, s *Store, ctx context.Context) {
	t.Helper()
	_, err := s.AddRichCommentLocal(ctx, "t2", "先に", "<body>先に</body>", UserRef{GID: "me", Name: "me"}, testNow)
	must(t, err)
}

// refusedAs checks that err says want and that nothing was written since cache and entries.
func refusedAs(t *testing.T, s *Store, name string, err error, want, cache, entries string) {
	t.Helper()
	if err == nil || i18n.Message(i18n.Ja, err) != want {
		t.Errorf("%s: err = %v, want %q", name, err, want)
	}
	if c2, e2 := dumpAll(t, s); c2 != cache || e2 != entries {
		t.Errorf("%s: wrote:\n%s", name, diffDump(cache+entries, c2+e2))
	}
}

func TestEditTaskEntryRefusals(t *testing.T) {
	type refusal struct {
		set  map[string]any
		says string
	}
	const later = "local:not-of-the-approval"
	for _, c := range []struct {
		name  string
		queue func(*testing.T, *Store, context.Context)
		tries []refusal
	}{
		{"update", queueTask(map[string]any{"name": "一つ目"}), []refusal{
			{map[string]any{"assignee": "uw"}, tEditNoPerson.F(i18n.Ja, "uw")},
			{map[string]any{"assignee": "nope"}, tEditNoPerson.F(i18n.Ja, "nope")},
			{map[string]any{"resource_subtype": "epic"}, tEditBadChoice.F(i18n.Ja, "resource_subtype", "epic")},
			{map[string]any{"resource_subtype": "custom"}, tEditBadChoice.F(i18n.Ja, "resource_subtype", "custom")},
			{map[string]any{"resource_subtype": "approval", "approval_status": "maybe"}, tEditBadChoice.F(i18n.Ja, "approval_status", "maybe")},
			{map[string]any{"resource_subtype": "custom", "custom_type": "ct9"}, tEditBadChoice.F(i18n.Ja, "custom_type", "ct9")},
			{map[string]any{"resource_subtype": "custom", "custom_type": "ct1", "custom_type_status_option": "cs2"},
				tEditBadChoice.F(i18n.Ja, "custom_type_status_option", "cs2")},
			{map[string]any{"custom_type_status_option": "cs1"}, tEditBadChoice.F(i18n.Ja, "custom_type_status_option", "cs1")},
		}},
		{"create", queueCreate(NewTask{ProjectGID: "p1", SectionGID: "s1"}), []refusal{
			{map[string]any{"assignee": "uw"}, tEditNoPerson.F(i18n.Ja, "uw")},
			{map[string]any{"project": "pa", "section": ""}, tEditNoProject.F(i18n.Ja, "pa")},
			{map[string]any{"project": "px", "section": ""}, tEditNoProject.F(i18n.Ja, "px")},
			{map[string]any{"project": ""}, tEditNoProject.F(i18n.Ja, "")},
			{map[string]any{"section": "s3"}, tEditNoSection.F(i18n.Ja, "s3")},
			{map[string]any{"resource_subtype": "custom", "custom_type": "ct9"}, tEditBadChoice.F(i18n.Ja, "custom_type", "ct9")},
			{map[string]any{"parent": "t404"}, tEditNoTask.F(i18n.Ja, "t404")},
			{map[string]any{"parent": later}, tEditOutside.F(i18n.Ja, later)},
		}},
		{"move", queueErr(func(s *Store, ctx context.Context) error { return s.MoveTaskLocal(ctx, "t1", "p1", "s2", testNow) }), []refusal{
			{map[string]any{"project": "pa", "section": ""}, tEditNoProject.F(i18n.Ja, "pa")},
			{map[string]any{"project": "p3", "section": "s6"}, tEditNotMember.F(i18n.Ja, "p3")},
			{map[string]any{"section": "s3"}, tEditNoSection.F(i18n.Ja, "s3")},
			{map[string]any{"insert_before": "t1"}, tEditSelf.F(i18n.Ja)},
			{map[string]any{"insert_before": "t2"}, tEditSibling.F(i18n.Ja, "t2")},
			{map[string]any{"insert_after": "t404"}, tEditNoTask.F(i18n.Ja, "t404")},
			{map[string]any{"insert_after": later}, tEditOutside.F(i18n.Ja, later)},
		}},
		{"parent", queueErr(func(s *Store, ctx context.Context) error {
			return s.SetParentLocal(ctx, "t1", "t5", Position{}, testNow)
		}), []refusal{
			{map[string]any{"parent": "t1"}, tEditSelf.F(i18n.Ja)},
			{map[string]any{"parent": "t404"}, tEditNoTask.F(i18n.Ja, "t404")},
			{map[string]any{"parent": later}, tEditOutside.F(i18n.Ja, later)},
			{map[string]any{"parent": "under"}, tEditCycle.F(i18n.Ja)},
			{map[string]any{"parent": "gone"}, tTaskDeleting.F(i18n.Ja, "gone")},
			{map[string]any{"insert_before": "t6"}, tEditSibling.F(i18n.Ja, "t6")},
			{map[string]any{"insert_after": "t1"}, tEditSelf.F(i18n.Ja)},
		}},
		{"custom field", queueErr(func(s *Store, ctx context.Context) error {
			_, err := s.SetCustomFieldsLocal(ctx, "t1", []readmodel.FieldWrite{{FieldGID: "cf1", Value: "o1"}}, testNow)
			return err
		}), []refusal{
			{map[string]any{"value": "o9"}, "カスタムフィールド「優先度」（enum）に設定できない値です: o9"},
			{map[string]any{"value": "o3"}, "「優先度」の選択肢「古い」は無効になっているので選べません"},
			{map[string]any{"value": 3.0}, "カスタムフィールド「優先度」（enum）に設定できない値です: 3"},
		}},
	} {
		t.Run(c.name, func(t *testing.T) {
			s := revertStore(t)
			execAll(t, s, []string{
				"INSERT INTO tasks(gid, workspace_gid, name) VALUES('gone', 'w1', '消える')",
				"INSERT INTO tasks(gid, workspace_gid, name, parent_gid) VALUES('under', 'w1', '下', 't1')",
				"INSERT INTO tasks(gid, workspace_gid, name) VALUES('" + later + "', 'w1', 'ほかの')",
			})
			c.queue(t, s, asBatch(testApprovalID, "理由"))
			_, err := s.DeleteTaskLocal(asTUI(context.Background()), "gone", testNow)
			must(t, err)
			cache, entries := dumpAll(t, s)
			for _, r := range c.tries {
				_, err := editSet(s, 1, r.set)
				refusedAs(t, s, c.name, err, r.says, cache, entries)
			}
		})
	}
}

// The names an entry shows are read again from its new values.
func TestEditTaskEntryNames(t *testing.T) {
	for _, c := range []struct {
		name  string
		queue func(s *Store, ctx context.Context) error
		set   map[string]any
		key   string
		want  string
	}{
		{"section", func(s *Store, ctx context.Context) error { return s.MoveTaskLocal(ctx, "t1", "p1", "s2", testNow) },
			map[string]any{"section": "s5"}, "section_name", "S5"},
		{"parent", func(s *Store, ctx context.Context) error {
			return s.SetParentLocal(ctx, "t1", "t5", Position{}, testNow)
		}, map[string]any{"parent": "t6"}, "parent_name", "親 6"},
		{"custom field", func(s *Store, ctx context.Context) error {
			_, err := s.SetCustomFieldsLocal(ctx, "t1", []readmodel.FieldWrite{{FieldGID: "cf1", Value: "o1"}}, testNow)
			return err
		}, map[string]any{"value": "o2"}, "display", "低"},
	} {
		t.Run(c.name, func(t *testing.T) {
			s := revertStore(t)
			ctx := asBatch(testApprovalID, "理由")
			must(t, c.queue(s, ctx))
			oneEntry(t, s, ctx)
			if _, err := editSet(s, 1, c.set); err != nil {
				t.Fatal(err)
			}
			if got := entryOf(t, s, 1).Payload[c.key]; got != c.want {
				t.Errorf("%s = %v, want %q", c.key, got, c.want)
			}
		})
	}
	// (a create holds no name of its parent: none is added, it would be sent)
	s := revertStore(t)
	queueCreate(NewTask{})(t, s, asBatch(testApprovalID, "理由"))
	if _, err := editSet(s, 1, map[string]any{"parent": "t5"}); err != nil {
		t.Fatal(err)
	}
	if p := entryOf(t, s, 1).Payload; p["parent"] != "t5" || p["parent_name"] != nil {
		t.Errorf("create = %v", p)
	}
}

// Every kind that is put back once taken out: the cache, the entries and the fingerprint
// are as before, but for what leaves says (what asagao does now, not what it should do).
func TestExcludeThenRestoreEveryKind(t *testing.T) {
	leaves := map[string]string{
		"update_task/fields held":    "tasks.completed_at 2026-11-13T09:00:00Z → <nil>", // (the entry holds no time)
		"create_task/completed held": "tasks.completed_at 2026-11-13T09:00:00Z → <nil>",
		"add_comment/queued":         "stories.created_by_name me → Me", // (read from the users again)
	}
	tried := map[Kind]bool{}
	for _, c := range append(revertCases(), revertCase{name: "a milestone with a custom field", kind: OpCreateTask,
		queue: queueCreate(NewTask{ProjectGID: "p1", SectionGID: "s1", Subtype: "milestone",
			Fields: []task.FieldSet{{FieldGID: "cf1", Value: "o1"}}})}) {
		if c.gh || c.row != nil || !slices.Contains(restorable, c.kind) {
			continue
		}
		tried[c.kind] = true
		t.Run(string(c.kind)+"/"+c.name, func(t *testing.T) {
			s := revertStore(t)
			execAll(t, s, c.prep)
			ctx := asBatch(testApprovalID, "理由")
			commentFirst(t, s, ctx)
			c.queue(t, s, ctx)
			usersLater(t, s)
			ops := approvalOpsOf(t, s, testApprovalID)
			was := ops[len(ops)-1]
			if was.Kind != c.kind {
				t.Fatalf("queued %s", was.Kind)
			}
			fp := shownNow(t, s)
			cache, entries := dumpAll(t, s)
			rng := excludeRange(t, s, was.ApprovalSeq)
			if changed, err := exclude(s, fp, rng); err != nil || changed {
				t.Fatalf("take out: %v %v", changed, err)
			}
			if c2, _ := dumpAll(t, s); c2 == cache {
				t.Error("still shown")
			}
			if changed, err := s.RestoreApprovalEntries(tuiCtx(), readmodel.RestoreRequest{ID: testApprovalID,
				Fingerprint: shownNow(t, s), Step: edits(t, s).Excluded[0].Step, At: testNow}); err != nil || changed {
				t.Fatalf("put back: %v %v", changed, err)
			}
			if shownNow(t, s) != fp {
				t.Error("the fingerprint is not as before")
			}
			c2, e2 := dumpAll(t, s)
			if got := leftBy(cache+entries, c2+e2); got != leaves[string(c.kind)+"/"+c.name] {
				t.Errorf("not as before: %q", got)
			}
		})
	}
	for _, k := range restorable {
		if !tried[k] {
			t.Errorf("no case takes out %s", k)
		}
	}
}

// What the user changed after the approval was queued is not changed under it: the field is
// named as it is compared.
func TestEditTaskEntryStackedByLater(t *testing.T) {
	user := asTUI(context.Background())
	for _, c := range []struct {
		name         string
		queue, later func(s *Store, ctx context.Context) error
		set          map[string]any
		field        string
	}{
		{"update", func(s *Store, ctx context.Context) error {
			return s.UpdateTaskLocal(ctx, "t1", map[string]any{"name": "一"}, testNow)
		}, func(s *Store, ctx context.Context) error {
			return s.UpdateTaskLocal(ctx, "t1", map[string]any{"name": "二"}, testNow)
		}, map[string]any{"name": "三"}, "name"},
		{"custom field", func(s *Store, ctx context.Context) error {
			_, err := s.SetCustomFieldsLocal(ctx, "t1", []readmodel.FieldWrite{{FieldGID: "cf1", Value: "o1"}}, testNow)
			return err
		}, func(s *Store, ctx context.Context) error {
			_, err := s.SetCustomFieldsLocal(ctx, "t1", []readmodel.FieldWrite{{FieldGID: "cf1", Value: "o2"}}, testNow)
			return err
		}, map[string]any{"value": nil}, readmodel.AwaitingKey("cf1")},
		{"move, moved", func(s *Store, ctx context.Context) error { return s.MoveTaskLocal(ctx, "t1", "p1", "s2", testNow) },
			func(s *Store, ctx context.Context) error { return s.MoveTaskLocal(ctx, "t1", "p1", "s5", testNow) },
			map[string]any{"section": "s1"}, "project:p1"},
		{"move, taken out of the project", func(s *Store, ctx context.Context) error { return s.MoveTaskLocal(ctx, "t1", "p1", "s2", testNow) },
			func(s *Store, ctx context.Context) error {
				return s.SetProjectLocal(ctx, "t1", "p1", "", false, testNow)
			},
			map[string]any{"section": "s5"}, "project:p1"},
		{"move, to where the task is moved later", func(s *Store, ctx context.Context) error {
			return s.MoveTaskLocal(ctx, "t1", "p1", "s2", testNow)
		}, func(s *Store, ctx context.Context) error { return s.MoveTaskLocal(ctx, "t1", "p2", "s4", testNow) },
			map[string]any{"project": "p2", "section": "s4"}, "project:p2"},
		{"parent", func(s *Store, ctx context.Context) error {
			return s.SetParentLocal(ctx, "t1", "t5", Position{}, testNow)
		}, func(s *Store, ctx context.Context) error {
			return s.SetParentLocal(ctx, "t1", "t6", Position{}, testNow)
		}, map[string]any{"parent": "t7"}, "parent"},
	} {
		t.Run(c.name, func(t *testing.T) {
			s := revertStore(t)
			ctx := asBatch(testApprovalID, "理由")
			must(t, c.queue(s, ctx))
			oneEntry(t, s, ctx)
			must(t, c.later(s, user))
			stackedOn(t, s, c.field, func() error { _, err := editSet(s, 1, c.set); return err })
		})
	}
}

// A comment the user edits (or deletes) after the approval's change of it is not changed
// under them; another comment of the task is no change of this one. (One the approval adds
// the user does not edit: it is refused there.)
func TestEditCommentEntryStackedByLater(t *testing.T) {
	user := asTUI(context.Background())
	me := UserRef{GID: "me", Name: "me"}
	set := map[string]any{"text": "三つ目", "html_text": "<body>三つ目</body>"}
	edit := func(s *Store, ctx context.Context) (string, error) {
		return "c9", s.EditCommentLocal(ctx, "c9", "二つ目", "<body>二つ目</body>", testNow)
	}
	add := func(s *Store, ctx context.Context) (string, error) {
		return s.AddRichCommentLocal(ctx, "t1", "入れました", "<body>入れました</body>", me, testNow)
	}
	for _, c := range []struct {
		name  string
		queue func(s *Store, ctx context.Context) (string, error)
		later func(s *Store, story string) error
		free  bool
	}{
		{"edited, edited", edit, func(s *Store, g string) error {
			return s.EditCommentLocal(user, g, "利用者", "<body>利用者</body>", testNow)
		}, false},
		{"edited, deleted", edit, func(s *Store, g string) error { return s.DeleteCommentLocal(user, g, testNow) }, false},
		{"edited, another edited", edit, func(s *Store, _ string) error {
			return s.EditCommentLocal(user, "c8", "利用者", "<body>利用者</body>", testNow)
		}, true},
		{"edited, another added", edit, func(s *Store, _ string) error {
			_, err := add(s, user)
			return err
		}, true},
	} {
		t.Run(c.name, func(t *testing.T) {
			s := revertStore(t)
			execAll(t, s, []string{`INSERT INTO stories(gid, task_gid, type, resource_subtype, text, created_by_gid, created_at)
				VALUES('c8', 't1', 'comment', 'comment_added', '別の', 'me', '2026-12-01T00:00:00Z')`})
			ctx := asBatch(testApprovalID, "理由")
			story, err := c.queue(s, ctx)
			must(t, err)
			oneEntry(t, s, ctx)
			must(t, c.later(s, story))
			if !c.free {
				stackedOn(t, s, "text", func() error { _, err := editSet(s, 1, set); return err })
				return
			}
			if changed, err := editSet(s, 1, set); err != nil || changed {
				t.Fatalf("edit: %v %v", changed, err)
			}
			if got := cacheStr(t, s, "SELECT text FROM stories WHERE gid = ?", story); got != "三つ目" {
				t.Errorf("text = %q", got)
			}
		})
	}
}

// A comment taken out is put back whatever other comments of the task are queued since: they
// change nothing of it.
func TestRestoreCommentBesideOthers(t *testing.T) {
	s := revertStore(t)
	ctx := asBatch(testApprovalID, "理由")
	commentFirst(t, s, ctx)
	_, err := s.AddRichCommentLocal(ctx, "t1", "入れました", "<body>入れました</body>", UserRef{GID: "me", Name: "me"}, testNow)
	must(t, err)
	oneEntry(t, s, ctx)
	if _, err := exclude(s, shownNow(t, s), excludeRange(t, s, 2)); err != nil {
		t.Fatal(err)
	}
	user := asTUI(context.Background())
	_, err = s.AddRichCommentLocal(user, "t1", "利用者", "<body>利用者</body>", UserRef{GID: "me", Name: "me"}, testNow)
	must(t, err)
	must(t, s.EditCommentLocal(user, "c9", "直した", "<body>直した</body>", testNow))
	_, err = s.RestoreApprovalEntries(tuiCtx(), readmodel.RestoreRequest{ID: testApprovalID,
		Fingerprint: shownNow(t, s), Step: edits(t, s).Excluded[0].Step, At: testNow})
	var st *approval.StackedError
	if errors.As(err, &st) || err != nil {
		t.Fatalf("err = %v", err)
	}
	if got := cacheStr(t, s, "SELECT group_concat(text, '/') FROM (SELECT text FROM stories WHERE task_gid = 't1' ORDER BY text)"); got != "入れました/利用者/直した" {
		t.Errorf("comments = %q", got)
	}
}
