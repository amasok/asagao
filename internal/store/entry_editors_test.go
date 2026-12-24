package store

import (
	"context"
	"database/sql"
	"strings"
	"testing"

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
	for _, c := range relationRows() {
		t.Run(c.kind, func(t *testing.T) {
			s := revertStore(t)
			execAll(t, s, c.prep)
			before, _ := dumpAll(t, s)
			must(t, s.tx(tuiCtx(), func(tx *sql.Tx) error {
				op := Op{Kind: Kind(c.kind), TaskGID: "t1", Payload: c.fields}
				if err := entryEditors[op.Kind].apply(context.Background(), tx, op); err != nil {
					return err
				}
				return undoers[op.Kind](context.Background(), tx, &op)
			}))
			if after, _ := dumpAll(t, s); after != before {
				t.Errorf("not as before:\n%s", diffDump(before, after))
			}
		})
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
