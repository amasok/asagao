package store

import (
	"context"
	"database/sql"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/amasok/asagao/internal/domain/approval"
	"github.com/amasok/asagao/internal/domain/outbox"
	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/readmodel"
)

func TestRegisterEditorRefusesMistakes(t *testing.T) {
	whole := entryEditors[OpAddTag]
	incomplete := whole
	incomplete.apply = nil
	for _, tc := range []struct {
		name string
		e    entryEditor
		k    Kind
	}{
		{"twice", whole, OpAddTag},
		{"unknown kind", whole, "made_up"},
		{"incomplete", incomplete, OpDeleteTask},
	} {
		t.Run(tc.name, func(t *testing.T) {
			before := len(entryEditors)
			defer func() {
				if recover() == nil {
					t.Error("taken")
				}
				if len(entryEditors) != before {
					t.Errorf("editors changed: %d → %d", before, len(entryEditors))
				}
			}()
			registerEditor(tc.e, tc.k)
		})
	}
}

// Every editor makes the cache as it was: what it applies, its kind's undo takes back.
func TestEveryEditorAppliesWhatItsUndoTakesBack(t *testing.T) {
	type editorCase struct {
		op   Op
		prep []string
	}
	cases := []editorCase{
		{op: Op{Kind: OpUpdateTask, TaskGID: "t1", Payload: map[string]any{"name": "別", "due_on": "2026-12-28"},
			Base: map[string]any{"name": "ログイン画面を直す", "due_on": "2026-12-20"}}},
		{op: Op{Kind: OpCreateTask, TaskGID: "local:made", CreatedAt: formatTime(testNow), Payload: map[string]any{"name": "作る", "workspace": "w1",
			"parent": "t5", "project": "p1", "section": "s1", "custom_fields": map[string]any{"cf1": "o1"}}}},
		{op: Op{Kind: OpSetCustomField, TaskGID: "t1", Payload: map[string]any{"field": "cf1", "value": "o2", "display": "低"},
			Base: map[string]any{"value": "o1", "display": "高"}},
			prep: []string{`INSERT INTO task_custom_fields(task_gid, field_gid, position, value, display) VALUES('t1', 'cf1', 0, '"o1"', '高')`}},
		{op: Op{Kind: OpMoveTask, TaskGID: "t1", Payload: map[string]any{"project": "p1", "section": "s2", "insert_after": "t7"},
			Base: map[string]any{"section": "s1", "position": 0.0, "after": ""}}},
		{op: Op{Kind: OpSetParent, TaskGID: "t1", Payload: map[string]any{"parent": "t6"}, Base: map[string]any{"parent": ""}}},
		{op: Op{Kind: OpAddComment, TaskGID: "t1", CreatedAt: formatTime(testNow),
			Payload: map[string]any{"text": "入れました", "story_gid": "local:said"}}},
		{op: Op{Kind: OpUpdateStory, TaskGID: "t1", Payload: map[string]any{"story": "c9", "text": "二つ目", "html_text": "<body>二つ目</body>"},
			Base: map[string]any{"text": "元", "html_text": ""}}},
		// things that are not tasks, and GitHub's (段 4c)
		{op: Op{Kind: OpUpdateProject, TaskGID: "p1", Payload: map[string]any{"color": "dark-red", "due_on": "2026-12-28", "notes": "新"},
			Base: map[string]any{"color": "dark-blue", "due_on": "2026-12-20", "notes": "元"}},
			prep: []string{"UPDATE projects SET color = 'dark-blue', due_on = '2026-12-20', notes = '元' WHERE gid = 'p1'"}},
		{op: Op{Kind: OpUpdateTag, TaskGID: "g1", Payload: map[string]any{"name": "札", "color": "dark-red"},
			Base: map[string]any{"name": "急ぎ", "color": "dark-blue"}},
			prep: []string{"UPDATE tags SET color = 'dark-blue' WHERE gid = 'g1'"}},
		{op: Op{Kind: OpUpdateBrief, TaskGID: "p1", Payload: map[string]any{"title": "新", "text": "新しい", "html_text": "<body>新しい</body>"},
			Base: map[string]any{"state": BriefAvailable, "title": "元", "text": "前", "html_text": "<body>前</body>"}},
			prep: []string{"INSERT OR REPLACE INTO project_overviews(project_gid, brief_state, brief_title, brief_text, brief_html) VALUES('p1', '" +
				BriefAvailable + "', '元', '前', '<body>前</body>')"}},
		{op: Op{Kind: OpRenameSection, TaskGID: "s1", Payload: map[string]any{"name": "別の名"}, Base: map[string]any{"name": "元の名"}},
			prep: []string{"UPDATE sections SET name = '元の名' WHERE gid = 's1'"}},
		{op: Op{Kind: OpInsertSection, TaskGID: "s1", Payload: map[string]any{"project": "p1", "name": "S1", "after": "s2"},
			Base: map[string]any{"position": 0.0}}},
		{op: Op{Kind: OpCreateSection, TaskGID: "local:sec", Payload: map[string]any{"project": "p1", "name": "足す"}}},
		{op: Op{Kind: OpCreateEnumOption, TaskGID: "local:opt", Payload: map[string]any{"field": "cf1", "field_name": "優先度", "name": "中"}}},
		{op: Op{Kind: OpUpdateTimeEntry, TaskGID: "t1", Payload: map[string]any{"entry": "te1", "duration_minutes": 45.0, "entered_on": "2026-12-18"},
			Base: map[string]any{"duration_minutes": 30.0, "entered_on": "2026-12-17"}}},
		{op: Op{Kind: OpMoveMySection, TaskGID: "t1", Payload: map[string]any{"section": "m2", "workspace": "w1"}, Base: map[string]any{"section": "m1"}}},
		{op: Op{Kind: outbox.KindGitHubSetField, TaskGID: "gh:PVTI_9", Place: outbox.PlaceGitHub,
			Payload: map[string]any{"project": "gh:PVT_1", "field": "F_text", "type": outbox.FieldText, "value": "新"}, Base: map[string]any{"value": nil}},
			prep: []string{"INSERT INTO gh_project_items(id, project_id, type, field_values) VALUES('gh:PVTI_9', 'gh:PVT_1', 'ISSUE', '{}')"}},
	}
	// (made or said for good when taken out: neither added nor put back)
	refuses := []Kind{OpCreateStatus, OpAddTimeEntry, outbox.KindGitHubCreateDraft, outbox.KindGitHubCreateIssue,
		outbox.KindGitHubAddComment}
	for _, c := range relationRows() {
		cases = append(cases, editorCase{Op{Kind: Kind(c.kind), TaskGID: "t1", Payload: c.fields}, c.prep})
	}
	tried := map[Kind]bool{}
	for _, c := range cases {
		tried[c.op.Kind] = true
	}
	for k := range entryEditors {
		if tried[k] == slices.Contains(refuses, k) {
			t.Errorf("no case for %s, or it has one and refuses", k)
		}
	}
	for _, k := range refuses {
		if slices.Contains(restorable, k) || slices.Contains(approval.RowKinds, k) {
			t.Errorf("%s is added or put back", k)
		}
		s := revertStore(t)
		notEditableEntry(t, s, k, func(tx *sql.Tx, op Op) error { return applyEntryTx(context.Background(), tx, op) })
	}
	for _, c := range cases {
		t.Run(string(c.op.Kind), func(t *testing.T) {
			s := revertStore(t)
			execAll(t, s, c.prep)
			before, _ := dumpAll(t, s)
			must(t, s.tx(tuiCtx(), func(tx *sql.Tx) error {
				return entryEditors[c.op.Kind].apply(context.Background(), tx, c.op)
			}))
			if shown, _ := dumpAll(t, s); shown == before {
				t.Error("nothing applied")
			}
			must(t, s.tx(tuiCtx(), func(tx *sql.Tx) error {
				return undoers[c.op.Kind](context.Background(), tx, &c.op)
			}))
			if after, _ := dumpAll(t, s); after != before {
				t.Errorf("not as before:\n%s", diffDump(before, after))
			}
		})
	}
}

// notEditableEntry runs f on an entry of kind k, which must be refused as one that is not
// changed, and write nothing.
func notEditableEntry(t *testing.T, s *Store, k Kind, f func(*sql.Tx, Op) error) {
	t.Helper()
	cache, entries := dumpAll(t, s)
	var ne *approval.NotEditableError
	must(t, s.tx(tuiCtx(), func(tx *sql.Tx) error {
		op := Op{Kind: k, TaskGID: "t1", ApprovalSeq: 7, Payload: map[string]any{"name": "x"}, Base: map[string]any{}}
		if err := f(tx, op); !errors.As(err, &ne) || ne.Seq != 7 || ne.Kind != string(k) {
			t.Errorf("%s: err = %v", k, err)
		}
		return nil
	}))
	if c2, e2 := dumpAll(t, s); c2 != cache || e2 != entries {
		t.Errorf("%s wrote:\n%s", k, diffDump(cache+entries, c2+e2))
	}
}

// An entry of a kind without an editor (one of a newer version too) is refused wherever
// one is changed: never left unchecked, or the cache as it was.
func TestKindWithoutEditorIsRefused(t *testing.T) {
	s := revertStore(t)
	ctx := context.Background()
	for _, k := range append(outbox.AllKinds(), "made_up") {
		if _, ok := entryEditors[k]; ok {
			continue
		}
		touched := []string{"name"}
		notEditableEntry(t, s, k, func(tx *sql.Tx, op Op) error {
			next := op
			return checkEntryTx(ctx, tx, editedApproval{}, op, &next, touched)
		})
		notEditableEntry(t, s, k, func(tx *sql.Tx, op Op) error {
			next := op
			return refreshEntryTx(ctx, tx, editedApproval{}, op, &next, touched)
		})
		notEditableEntry(t, s, k, func(tx *sql.Tx, op Op) error { return applyEntryTx(ctx, tx, op) })
	}
}

type relationRow struct {
	kind   string
	fields map[string]any
	prep   []string // the links it needs
	undone []string // what makes it impossible
	says   string   // the name in the refusal
}

func relationRows() []relationRow {
	tag := "INSERT OR IGNORE INTO task_tags(task_gid, tag_gid) VALUES('t1', 'g2')"
	noTag := "DELETE FROM task_tags WHERE task_gid = 't1' AND tag_gid = 'g2'"
	follower := "INSERT OR IGNORE INTO task_followers(task_gid, user_gid) VALUES('t1', 'u3')"
	noFollower := "DELETE FROM task_followers WHERE task_gid = 't1' AND user_gid = 'u3'"
	// (without a place: undoing a removal does not give it back)
	member := "INSERT OR IGNORE INTO task_memberships(task_gid, project_gid, section_gid) VALUES('t1', 'p4', '')"
	noMember := "DELETE FROM task_memberships WHERE task_gid = 't1' AND project_gid = 'p4'"
	dep := "INSERT OR IGNORE INTO task_dependencies(task_gid, dependency_gid) VALUES('t1', 't7')"
	noDep := "DELETE FROM task_dependencies WHERE task_gid = 't1' AND dependency_gid = 't7'"
	return []relationRow{
		{"add_tag", map[string]any{"tag": "g2"}, []string{noTag}, []string{tag}, "あとで"},
		{"remove_tag", map[string]any{"tag": "g2"}, []string{tag}, []string{noTag}, "あとで"},
		{"add_follower", map[string]any{"user": "u3"}, []string{noFollower}, []string{follower}, "山田 太郎"},
		{"remove_follower", map[string]any{"user": "u3"}, []string{follower}, []string{noFollower}, "山田 太郎"},
		{"add_project", map[string]any{"project": "p4"}, []string{noMember}, []string{member}, "P4"},
		{"remove_project", map[string]any{"project": "p4"}, []string{member}, nil, ""}, // (refused before: not in it)
		{"add_dependency", map[string]any{"dependency": "t7"}, []string{noDep}, []string{dep}, "別"},
		{"remove_dependency", map[string]any{"dependency": "t7"}, []string{dep}, []string{noDep}, "別"},
	}
}

func execAll(t *testing.T, s *Store, qs []string) {
	t.Helper()
	for _, q := range qs {
		if _, err := s.db.Exec(q); err != nil {
			t.Fatalf("%s: %v", q, err)
		}
	}
}

// stackedOn runs f, which must be refused for the user's later change of field, and write
// nothing.
func stackedOn(t *testing.T, s *Store, field string, f func() error) {
	t.Helper()
	cache, entries := dumpAll(t, s)
	var st *approval.StackedError
	if err := f(); !errors.As(err, &st) || st.ID != "" || st.Field != field {
		t.Errorf("err = %v, want stacked on %s", err, field)
	}
	if c2, e2 := dumpAll(t, s); c2 != cache || e2 != entries {
		t.Errorf("wrote:\n%s", diffDump(cache+entries, c2+e2))
	}
}

// A project the approval adds the task to, in which the user then moves it: a move changes
// the same thing as the membership.
func TestEditMembershipStackedByLaterMove(t *testing.T) {
	s := revertStore(t)
	ctx := asBatch(testApprovalID, "理由")
	must(t, s.SetProjectLocal(ctx, "t1", "p3", "s6", true, testNow))
	oneEntry(t, s, ctx)
	must(t, s.MoveTaskLocal(asTUI(context.Background()), "t1", "p3", "s7", testNow))
	stackedOn(t, s, "project:p3", func() error {
		_, err := editSet(s, 1, map[string]any{"project": "p4", "section": ""})
		return err
	})
}

// A row that takes off a link the user added after the approval was queued is refused.
func TestAddRelationRowStackedByLater(t *testing.T) {
	user := asTUI(context.Background())
	for _, c := range []struct {
		kind, key, value, field string
		later                   func(s *Store) error
	}{
		{"remove_tag", "tag", "g2", "tag:g2", func(s *Store) error {
			_, err := s.AddTagLocal(user, "t1", "g2", "", testNow)
			return err
		}},
		{"remove_follower", "user", "u3", "follower:u3", func(s *Store) error { return s.SetFollowerLocal(user, "t1", "u3", true, testNow) }},
		{"remove_project", "project", "p4", "project:p4", func(s *Store) error { return s.SetProjectLocal(user, "t1", "p4", "", true, testNow) }},
		{"remove_dependency", "dependency", "t7", "dependency:t7", func(s *Store) error { return s.SetDependencyLocal(user, "t1", "t7", true, testNow) }},
	} {
		t.Run(c.kind, func(t *testing.T) {
			s := revertStore(t)
			commentBatch(t, s)
			must(t, c.later(s))
			stackedOn(t, s, c.field, func() error { return addRow(t, s, c.kind, map[string]any{c.key: c.value}) })
		})
	}
}

// A link the task has already is not added, one it does not have not removed: refused with
// the thing's name, and nothing is written.
func TestAddRelationRowRefusesWhatIsSoAlready(t *testing.T) {
	for _, c := range relationRows() {
		if c.undone == nil {
			continue
		}
		t.Run(c.kind, func(t *testing.T) {
			s := revertStore(t)
			fieldBatch(t, s)
			execAll(t, s, c.prep)
			execAll(t, s, c.undone)
			cache, entries := dumpAll(t, s)
			add := func() error {
				_, err := s.AddApprovalRows(tuiCtx(), readmodel.AddRowsRequest{ID: testApprovalID, Fingerprint: shownNow(t, s),
					Rows: []readmodel.AddRow{{Kind: c.kind, Target: "t1", Fields: c.fields}}, At: testNow})
				return err
			}
			want := tEditHas
			if strings.HasPrefix(c.kind, "remove_") {
				want = tEditHasNot
			}
			if err := add(); err == nil || i18n.Message(i18n.Ja, err) != want.F(i18n.Ja, c.says) {
				t.Errorf("err = %v", err)
			}
			if c2, e2 := dumpAll(t, s); c2 != cache || e2 != entries {
				t.Errorf("wrote:\n%s", diffDump(cache+entries, c2+e2))
			}
			execAll(t, s, c.prep)
			if err := add(); err != nil {
				t.Errorf("possible, but: %v", err)
			}
		})
	}
}
