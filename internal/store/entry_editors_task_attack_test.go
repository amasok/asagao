package store

import (
	"context"
	"testing"

	"github.com/amasok/asagao/internal/domain/approval"
	"github.com/amasok/asagao/internal/domain/outbox"
	"github.com/amasok/asagao/internal/domain/task"
	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/readmodel"
)

// The first entry changed while rows a person added change the same thing again: the last
// of them stays what is shown (reappliers, Issue #387 段 4b).
func TestEditBeforeLaterRowsOfTheSameThing(t *testing.T) {
	row := func(kind string, fields map[string]any) readmodel.AddRow {
		return readmodel.AddRow{Kind: kind, Target: "t1", Fields: fields}
	}
	for _, c := range []struct {
		name  string
		prep  []string
		queue func(*Store, context.Context) error
		rows  []readmodel.AddRow
		set   map[string]any
		shown string // what the cache holds of it
		want  string
	}{
		{"tag", []string{"DELETE FROM task_tags WHERE task_gid = 't1'"},
			func(s *Store, ctx context.Context) error {
				_, err := s.AddTagLocal(ctx, "t1", "g1", "", testNow)
				return err
			},
			[]readmodel.AddRow{row("remove_tag", map[string]any{"tag": "g1"}), row("add_tag", map[string]any{"tag": "g1"})},
			map[string]any{"tag": "g2"},
			"SELECT count(*) FROM task_tags WHERE task_gid = 't1' AND tag_gid = 'g1'", "1"},
		{"follower", nil,
			func(s *Store, ctx context.Context) error { return s.SetFollowerLocal(ctx, "t1", "u3", true, testNow) },
			[]readmodel.AddRow{row("remove_follower", map[string]any{"user": "u3"}), row("add_follower", map[string]any{"user": "u3"})},
			map[string]any{"user": "u1"},
			"SELECT count(*) FROM task_followers WHERE task_gid = 't1' AND user_gid = 'u3'", "1"},
		{"dependency", nil,
			func(s *Store, ctx context.Context) error { return s.SetDependencyLocal(ctx, "t1", "t3", true, testNow) },
			[]readmodel.AddRow{row("remove_dependency", map[string]any{"dependency": "t3"}), row("add_dependency", map[string]any{"dependency": "t3"})},
			map[string]any{"dependency": "t7"},
			"SELECT count(*) FROM task_dependencies WHERE task_gid = 't1' AND dependency_gid = 't3'", "1"},
		{"custom field", nil,
			func(s *Store, ctx context.Context) error {
				_, err := s.SetCustomFieldsLocal(ctx, "t1", []readmodel.FieldWrite{{FieldGID: "cf1", Value: "o1"}}, testNow)
				return err
			},
			[]readmodel.AddRow{row("set_custom_field", map[string]any{"field": "cf1", "value": "o2"})},
			map[string]any{"value": nil},
			"SELECT value FROM task_custom_fields WHERE task_gid = 't1' AND field_gid = 'cf1'", `"o2"`},
		{"parent", nil,
			func(s *Store, ctx context.Context) error {
				return s.SetParentLocal(ctx, "t1", "t5", Position{}, testNow)
			},
			[]readmodel.AddRow{row("set_parent", map[string]any{"parent": "t6"})},
			map[string]any{"parent": "t7"},
			"SELECT parent_gid FROM tasks WHERE gid = 't1'", "t6"},
	} {
		t.Run(c.name, func(t *testing.T) {
			s := revertStore(t)
			execAll(t, s, c.prep)
			ctx := asBatch(testApprovalID, "理由")
			must(t, c.queue(s, ctx))
			oneEntry(t, s, ctx)
			if changed, err := s.AddApprovalRows(tuiCtx(), readmodel.AddRowsRequest{ID: testApprovalID,
				Fingerprint: shownNow(t, s), Rows: c.rows, At: testNow}); err != nil || changed {
				t.Fatalf("add: %v %v", changed, err)
			}
			if got := cacheStr(t, s, c.shown); got != c.want {
				t.Fatalf("added: %q, want %q", got, c.want)
			}
			if changed, err := editSet(s, 1, c.set); err != nil || changed {
				t.Fatalf("edit: %v %v", changed, err)
			}
			if got := cacheStr(t, s, c.shown); got != c.want {
				t.Errorf("after the edit: %q, want %q", got, c.want)
			}
		})
	}
}

// A move changed to another project starts from where the task is there; one that stays in
// its project keeps where it started.
func TestEditMoveBase(t *testing.T) {
	for _, c := range []struct {
		name    string
		set     map[string]any
		section string // of the base
		same    bool   // the base is as before
	}{
		{"same project", map[string]any{"section": "s5"}, "s1", true},
		{"another project", map[string]any{"project": "p2", "section": "s4"}, "s3", false},
	} {
		t.Run(c.name, func(t *testing.T) {
			s := revertStore(t)
			ctx := asBatch(testApprovalID, "理由")
			queueErr(func(s *Store, ctx context.Context) error { return s.MoveTaskLocal(ctx, "t1", "p1", "s2", testNow) })(t, s, ctx)
			was := entryOf(t, s, 1).Base
			// (where it is in p1 now is not what the move started from)
			execAll(t, s, []string{"UPDATE task_memberships SET position = 9 WHERE task_gid = 't1' AND project_gid = 'p1'"})
			if _, err := editSet(s, 1, c.set); err != nil {
				t.Fatal(err)
			}
			base := entryOf(t, s, 1).Base
			if base["section"] != c.section || sameJSON(base, was) != c.same {
				t.Errorf("base = %v (was %v), want section %s", base, was, c.section)
			}
		})
	}
}

// No assignee is a value of its own: it is not looked for among the people.
func TestEditClearsAssignee(t *testing.T) {
	s := revertStore(t)
	queueTask(map[string]any{"assignee": "u1"})(t, s, asBatch(testApprovalID, "理由"))
	if _, err := editSet(s, 1, map[string]any{"assignee": ""}); err != nil {
		t.Fatal(err)
	}
	if got := cacheStr(t, s, "SELECT assignee_gid FROM tasks WHERE gid = 't1'"); got != "" {
		t.Errorf("assignee = %q", got)
	}
}

// A status of the custom type the task has already, the entry holding none.
func TestEditCustomStatusOfTheCachedType(t *testing.T) {
	s := revertStore(t)
	execAll(t, s, []string{"UPDATE tasks SET resource_subtype = 'custom', custom_type_gid = 'ct1' WHERE gid = 't1'"})
	queueTask(map[string]any{"name": "一"})(t, s, asBatch(testApprovalID, "理由"))
	if _, err := editSet(s, 1, map[string]any{"custom_type_status_option": "cs1b"}); err != nil {
		t.Fatal(err)
	}
}

// A project the task is not in is what a move is refused for, before its section is.
func TestEditMoveNamesTheProjectFirst(t *testing.T) {
	s := revertStore(t)
	queueErr(func(s *Store, ctx context.Context) error { return s.MoveTaskLocal(ctx, "t1", "p1", "s2", testNow) })(t, s, asBatch(testApprovalID, "理由"))
	cache, entries := dumpAll(t, s)
	_, err := editSet(s, 1, map[string]any{"project": "p3", "section": "s3"})
	refusedAs(t, s, "move", err, tEditNotMember.F(i18n.Ja, "p3"), cache, entries)
}

// A move that stays in its project keeps what it started from, even when the task it was
// after has left the section since.
func TestEditMoveKeepsBaseInItsProject(t *testing.T) {
	s := revertStore(t)
	queueErr(func(s *Store, ctx context.Context) error { return s.MoveTaskLocal(ctx, "ta", "p1", "s2", testNow) })(t, s, asBatch(testApprovalID, "理由"))
	was := entryOf(t, s, 1).Base
	after, _ := was["after"].(string)
	if after == "" {
		t.Fatalf("base = %v", was)
	}
	execAll(t, s, []string{"UPDATE task_memberships SET section_gid = 's5' WHERE project_gid = 'p1' AND task_gid = '" + after + "'"})
	if _, err := editSet(s, 1, map[string]any{"section": "s5"}); err != nil {
		t.Fatal(err)
	}
	if base := entryOf(t, s, 1).Base; !sameJSON(base, was) {
		t.Errorf("base = %v, was %v", base, was)
	}
}

// A create changed while a row a person added sets a field of the task it makes: the row's
// value stays shown.
func TestEditCreateBeforeLaterRow(t *testing.T) {
	s := revertStore(t)
	queueCreate(NewTask{ProjectGID: "p1", SectionGID: "s1", Fields: []task.FieldSet{{FieldGID: "cf1", Value: "o1"}}})(
		t, s, asBatch(testApprovalID, "理由"))
	g := entryOf(t, s, 1).TaskGID
	if changed, err := s.AddApprovalRows(tuiCtx(), readmodel.AddRowsRequest{ID: testApprovalID, Fingerprint: shownNow(t, s),
		Rows: []readmodel.AddRow{{Kind: "set_custom_field", Target: g, Fields: map[string]any{"field": "cf1", "value": "o2"}}},
		At:   testNow}); err != nil || changed {
		t.Fatalf("add: %v %v", changed, err)
	}
	if _, err := editSet(s, 1, map[string]any{"custom_fields": map[string]any{"cf1": nil}}); err != nil {
		t.Fatal(err)
	}
	if got := cacheStr(t, s, "SELECT value FROM task_custom_fields WHERE task_gid = ? AND field_gid = 'cf1'", g); got != `"o2"` {
		t.Errorf("value = %q", got)
	}
}

// A kind a person may change has an editor or is checked as a thing that is not a task,
// not both: else its values would be written unchecked and the cache left as it was.
func TestEveryKindWithFieldsHasAnEditor(t *testing.T) {
	docs := []string{"name", "notes", "title", "text", "body", "value", "project", "section", "parent", "tag", "user",
		"dependency", "insert_before", "before", "after", "status_type", "color", "owner", "duration_minutes", "due_on", "completed"}
	for _, k := range outbox.AllKinds() {
		fields := false
		for _, f := range docs {
			fields = fields || approval.HasField(k, f)
		}
		if _, ok := entryEditors[k]; fields && ok == isObjectKind(k) {
			t.Errorf("%s: editor %v, object kind %v", k, ok, isObjectKind(k))
		}
	}
}
