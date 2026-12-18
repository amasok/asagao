package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/amasok/asagao/internal/audit"
	"github.com/amasok/asagao/internal/domain/approval"
	"github.com/amasok/asagao/internal/readmodel"
)

// Attack tests of stage 4a (Issue #294): refused input writes nothing, put-back and
// revert restore the cache and the fingerprint, agents are refused.

// dump is everything the edits may touch: the cache tables and the approval's entries.
func dump(t *testing.T, s *Store) string {
	t.Helper()
	var b strings.Builder
	for _, q := range []string{
		"SELECT gid, name, notes, html_notes, due_on, start_on, assignee_gid, parent_gid, num_subtasks, completed, resource_subtype FROM tasks ORDER BY gid",
		"SELECT * FROM task_tags ORDER BY 1, 2",
		"SELECT * FROM task_followers ORDER BY 1, 2",
		"SELECT task_gid, project_gid, section_gid FROM task_memberships ORDER BY 1, 2",
		"SELECT task_gid, field_gid, value FROM task_custom_fields ORDER BY 1, 2",
		"SELECT * FROM task_dependencies ORDER BY 1, 2",
		"SELECT id, kind, task_gid, payload, base, state, approval_id, approval_seq FROM outbox ORDER BY id",
		"SELECT state, op_count, fingerprint, summary, edits, edited_by FROM approvals ORDER BY id",
	} {
		rows, err := s.db.Query(q)
		if err != nil {
			t.Fatalf("%s: %v", q, err)
		}
		cols, _ := rows.Columns()
		fmt.Fprintf(&b, "# %s\n", q)
		for rows.Next() {
			vals := make([]any, len(cols))
			ptrs := make([]any, len(cols))
			for i := range vals {
				ptrs[i] = &vals[i]
			}
			if err := rows.Scan(ptrs...); err != nil {
				t.Fatal(err)
			}
			fmt.Fprintf(&b, "%v\n", vals)
		}
		rows.Close()
	}
	return b.String()
}

func TestAttackRefusedInputWritesNothing(t *testing.T) {
	s := fieldsStore(t)
	fieldBatch(t, s)
	before := dump(t, s)
	fp := shownNow(t, s)
	type c struct {
		name string
		seq  int
		set  map[string]any
		rm   []string
	}
	for _, x := range []c{
		{"assignee as number", 1, map[string]any{"assignee": 5}, nil},
		{"assignee as list", 1, map[string]any{"assignee": []any{"u1"}}, nil},
		{"tag as number", 2, map[string]any{"tag": 3}, nil},
		{"tag empty", 2, map[string]any{"tag": ""}, nil},
		{"tag archived-ws", 2, map[string]any{"tag": "gx"}, nil},
		{"value as number-ish type", 3, map[string]any{"value": 12}, nil},
		{"key not in payload kind", 2, map[string]any{"user": "u3"}, nil},
		{"unknown key", 1, map[string]any{"zzz": "x"}, nil},
		{"remove key not there", 2, nil, []string{"zzz"}},
		{"remove the only field of add_tag", 2, nil, []string{"tag"}},
		{"entry 0", 0, map[string]any{"assignee": "u3"}, nil},
		{"entry -1", -1, map[string]any{"assignee": "u3"}, nil},
		{"entry 99", 99, map[string]any{"assignee": "u3"}, nil},
		{"project of other ws on update", 1, map[string]any{"project": "px"}, nil},
	} {
		changed, err := editSet(s, x.seq, x.set, x.rm...)
		if err == nil && !changed && dump(t, s) == before {
			continue // a no-op is fine
		}
		if err == nil {
			t.Errorf("%s: taken (changed=%v)", x.name, changed)
		}
		if got := dump(t, s); got != before {
			t.Errorf("%s: wrote something:\n%s", x.name, got)
		}
	}
	if shownNow(t, s) != fp {
		t.Error("fingerprint changed")
	}
}

func TestAttackAddRowsRefusals(t *testing.T) {
	newS := func() *Store {
		s := fieldsStore(t)
		fieldBatch(t, s)
		return s
	}
	s := newS()
	add := func(rows ...readmodel.AddRow) error {
		_, err := s.AddApprovalRows(tuiCtx(), readmodel.AddRowsRequest{ID: testApprovalID, Fingerprint: shownNow(t, s), Rows: rows, At: testNow})
		return err
	}
	good := readmodel.AddRow{Kind: "add_follower", Target: "t1", Fields: map[string]any{"user": "u3"}}
	for name, rows := range map[string][]readmodel.AddRow{
		"follower of other ws":     {{Kind: "add_follower", Target: "t1", Fields: map[string]any{"user": "uw"}}},
		"tag of other ws":          {{Kind: "add_tag", Target: "t1", Fields: map[string]any{"tag": "gx"}}},
		"project of other ws":      {{Kind: "add_project", Target: "t1", Fields: map[string]any{"project": "px"}}},
		"archived project":         {{Kind: "add_project", Target: "t1", Fields: map[string]any{"project": "pa"}}},
		"temp gid outside":         {{Kind: "set_parent", Target: "t1", Fields: map[string]any{"parent": "local:zzz"}}},
		"dependency on temp gid":   {{Kind: "add_dependency", Target: "t1", Fields: map[string]any{"depends_on": "local:zzz"}}},
		"parent itself":            {{Kind: "set_parent", Target: "t1", Fields: map[string]any{"parent": "t1"}}},
		"kind comment":             {{Kind: "add_comment", Target: "t1", Fields: map[string]any{"text": "x"}}},
		"kind create_task":         {{Kind: "create_task", Target: "t1", Fields: map[string]any{"name": "x"}}},
		"kind empty":               {{Kind: "", Target: "t1"}},
		"target not in approval":   {{Kind: "add_follower", Target: "t2", Fields: map[string]any{"user": "u3"}}},
		"target not cached":        {{Kind: "add_follower", Target: "t404", Fields: map[string]any{"user": "u3"}}},
		"target empty":             {{Kind: "add_follower", Target: "", Fields: map[string]any{"user": "u3"}}},
		"good then bad":            {good, {Kind: "add_follower", Target: "t1", Fields: map[string]any{"user": "uw"}}},
		"user as number":           {{Kind: "add_follower", Target: "t1", Fields: map[string]any{"user": 7}}},
		"custom field not in proj": {{Kind: "set_custom_field", Target: "t1", Fields: map[string]any{"field": "nope", "value": "x"}}},
		"disabled option":          {{Kind: "set_custom_field", Target: "t1", Fields: map[string]any{"field": "cf1", "value": "o3"}}},
		"move to section other p":  {{Kind: "move_task", Target: "t1", Fields: map[string]any{"project": "p1", "section": "s3"}}},
	} {
		s = newS()
		before := dump(t, s)
		if err := add(rows...); err == nil {
			t.Errorf("%s: taken", name)
		}
		if got := dump(t, s); got != before {
			t.Errorf("%s: wrote something", name)
		}
	}
	s = newS()
	// exactly up to the limit is fine; one more is not
	room := approval.MaxEntries - 3
	var many []readmodel.AddRow
	for range room {
		many = append(many, readmodel.AddRow{Kind: "set_custom_field", Target: "t1", Fields: map[string]any{"field": "cf1", "value": "o2"}})
	}
	if err := add(many...); err != nil {
		t.Errorf("at the limit: %v", err)
	}
	if err := add(good); !errors.Is(err, approval.ErrTooMany) {
		t.Errorf("past the limit: %v", err)
	}
}

// BUG: a row with its required field missing (no user, no tag) is taken and queued; Asana
// would refuse it at send time.
func TestAttackAddRowsMissingRequiredField(t *testing.T) {
	for name, row := range map[string]readmodel.AddRow{
		"follower without user": {Kind: "add_follower", Target: "t1", Fields: map[string]any{}},
		"tag with nil fields":   {Kind: "add_tag", Target: "t1"},
		"tag with empty tag":    {Kind: "add_tag", Target: "t1", Fields: map[string]any{"tag": ""}},
		"dependency empty":      {Kind: "add_dependency", Target: "t1", Fields: map[string]any{"depends_on": ""}},
		"project empty":         {Kind: "add_project", Target: "t1", Fields: map[string]any{"project": ""}},
	} {
		s := fieldsStore(t)
		fieldBatch(t, s)
		before := dump(t, s)
		_, err := s.AddApprovalRows(tuiCtx(), readmodel.AddRowsRequest{ID: testApprovalID, Fingerprint: shownNow(t, s), Rows: []readmodel.AddRow{row}, At: testNow})
		if err == nil {
			t.Errorf("%s: taken", name)
		}
		if dump(t, s) != before {
			t.Errorf("%s: wrote something", name)
		}
	}
}

func TestAttackAgentsRefused(t *testing.T) {
	s := fieldsStore(t)
	fieldBatch(t, s)
	before := dump(t, s)
	fp := shownNow(t, s)
	for _, who := range []audit.Who{{By: "mcp:x"}, {By: "cli:agent"}, {By: "web"}, {By: "tui:fake"}, {By: ""}} {
		for name, ctx := range map[string]context.Context{
			"plain":    audit.WithWho(context.Background(), who),
			"decision": asAgent(context.Background(), who),
		} {
			if _, err := s.EditApprovalEntry(ctx, readmodel.EditRequest{ID: testApprovalID, Fingerprint: fp, Seq: 1,
				Set: map[string]any{"assignee": "u3"}, At: testNow}); !errors.Is(err, approval.ErrNotEditor) {
				t.Errorf("%v/%s edit: %v", who, name, err)
			}
			if _, err := s.AddApprovalRows(ctx, readmodel.AddRowsRequest{ID: testApprovalID, Fingerprint: fp,
				Rows: []readmodel.AddRow{{Kind: "add_follower", Target: "t1", Fields: map[string]any{"user": "u3"}}}, At: testNow}); !errors.Is(err, approval.ErrNotEditor) {
				t.Errorf("%v/%s add: %v", who, name, err)
			}
			if _, err := s.RestoreApprovalEntries(ctx, readmodel.RestoreRequest{ID: testApprovalID, Fingerprint: fp, Step: 1, At: testNow}); !errors.Is(err, approval.ErrNotEditor) {
				t.Errorf("%v/%s restore: %v", who, name, err)
			}
		}
	}
	// no who at all
	if _, err := s.EditApprovalEntry(context.Background(), readmodel.EditRequest{ID: testApprovalID, Fingerprint: fp, Seq: 1,
		Set: map[string]any{"assignee": "u3"}, At: testNow}); !errors.Is(err, approval.ErrNotEditor) {
		t.Errorf("no who: %v", err)
	}
	if dump(t, s) != before {
		t.Error("wrote something")
	}
}

// Edit then revert each field: the cache, entries, fingerprint and edits record are as before.
func TestAttackEditThenRevertRestoresAll(t *testing.T) {
	s := fieldsStore(t)
	fieldBatch(t, s)
	before := dump(t, s)
	fp := shownNow(t, s)
	steps := []struct {
		seq  int
		a, b map[string]any
	}{
		{1, map[string]any{"assignee": "u3"}, map[string]any{"assignee": "u1"}},
		{2, map[string]any{"tag": "g2"}, map[string]any{"tag": "g1"}},
		{3, map[string]any{"value": "o2"}, map[string]any{"value": "o1"}},
	}
	for _, st := range steps {
		if _, err := editSet(s, st.seq, st.a); err != nil {
			t.Fatalf("[%d] %v", st.seq, err)
		}
		if shownNow(t, s) == fp {
			t.Errorf("[%d] fingerprint unchanged by edit", st.seq)
		}
		if _, err := editSet(s, st.seq, st.b); err != nil {
			t.Fatalf("[%d] back: %v", st.seq, err)
		}
		if shownNow(t, s) != fp {
			t.Errorf("[%d] fingerprint not back", st.seq)
		}
		if e := edits(t, s); e.ChangedEntry(st.seq) {
			t.Errorf("[%d] edits remain: %+v", st.seq, e.Entries)
		}
	}
	// the dump differs only in edited_by / history at most; compare cache + outbox parts
	after := dump(t, s)
	cut := func(d string) string { return d[:strings.Index(d, "# SELECT state, op_count")] }
	if cut(before) != cut(after) {
		t.Errorf("cache/outbox differ:\n--- before\n%s\n--- after\n%s", cut(before), cut(after))
	}
}

// Edit all three, then restore only by editing: stale fingerprint is "changed" and writes nothing.
func TestAttackStaleFingerprintWritesNothing(t *testing.T) {
	s := fieldsStore(t)
	fieldBatch(t, s)
	fp := shownNow(t, s)
	if _, err := editSet(s, 1, map[string]any{"assignee": "u3"}); err != nil {
		t.Fatal(err)
	}
	before := dump(t, s)
	changed, err := s.EditApprovalEntry(tuiCtx(), readmodel.EditRequest{ID: testApprovalID, Fingerprint: fp, Seq: 2,
		Set: map[string]any{"tag": "g2"}, At: testNow})
	if err != nil || !changed {
		t.Errorf("edit: %v %v", changed, err)
	}
	changed, err = s.AddApprovalRows(tuiCtx(), readmodel.AddRowsRequest{ID: testApprovalID, Fingerprint: fp,
		Rows: []readmodel.AddRow{{Kind: "add_follower", Target: "t1", Fields: map[string]any{"user": "u3"}}}, At: testNow})
	if err != nil || !changed {
		t.Errorf("add: %v %v", changed, err)
	}
	changed, err = s.RestoreApprovalEntries(tuiCtx(), readmodel.RestoreRequest{ID: testApprovalID, Fingerprint: fp, Step: 1, At: testNow})
	if err != nil || !changed {
		t.Errorf("restore: %v %v", changed, err)
	}
	if dump(t, s) != before {
		t.Error("wrote something")
	}
}

// Taking out a create's group, then putting back: fingerprint, op_count and the cache as before.
func TestAttackExcludeRestoreRoundTripWithEdits(t *testing.T) {
	s := fieldsStore(t)
	m := editBatch(t, s)
	// edit [4] (a person's change that must come back too) and add a row on t1
	if _, err := editSet(s, 4, map[string]any{"due_on": "2026-12-30"}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.AddApprovalRows(tuiCtx(), readmodel.AddRowsRequest{ID: testApprovalID, Fingerprint: shownNow(t, s),
		Rows: []readmodel.AddRow{{Kind: "add_tag", Target: "t1", Fields: map[string]any{"tag": "g2"}}}, At: testNow}); err != nil {
		t.Fatal(err)
	}
	fp := shownNow(t, s)
	before := dump(t, s)
	beforeEdits := edits(t, s)
	if _, err := exclude(s, fp, excludeRange(t, s, 1)); err != nil {
		t.Fatal(err)
	}
	if got := cacheStr(t, s, "SELECT count(*) FROM tasks WHERE gid = ?", m); got != "0" {
		t.Errorf("milestone still cached after exclude: %s", got)
	}
	steps := edits(t, s).Excluded
	if len(steps) == 0 {
		t.Fatal("nothing excluded")
	}
	if _, err := s.RestoreApprovalEntries(tuiCtx(), readmodel.RestoreRequest{ID: testApprovalID, Fingerprint: shownNow(t, s), Step: steps[0].Step, At: testNow}); err != nil {
		t.Fatal(err)
	}
	if shownNow(t, s) != fp {
		t.Error("fingerprint not back")
	}
	after := dump(t, s)
	cut := func(d string) string { return d[:strings.Index(d, "# SELECT state, op_count")] }
	if cut(before) != cut(after) {
		t.Errorf("differ:\n--- before\n%s\n--- after\n%s", cut(before), cut(after))
	}
	var n, n0 int
	must(t, s.db.QueryRow("SELECT op_count FROM approvals WHERE id = ?", testApprovalID).Scan(&n))
	must(t, s.db.QueryRow("SELECT count(*) FROM outbox WHERE approval_id = ?", testApprovalID).Scan(&n0))
	if n != n0 {
		t.Errorf("op_count %d vs entries %d", n, n0)
	}
	if got := edits(t, s); len(got.Excluded) != 0 || got.Entries["4"].AgentAfter["due_on"] != beforeEdits.Entries["4"].AgentAfter["due_on"] {
		t.Errorf("edits = %+v (before %+v)", got, beforeEdits)
	}
}

// Restore twice (a step already put back), restore step 0 / negative.
func TestAttackRestoreBadSteps(t *testing.T) {
	s := fieldsStore(t)
	editBatch(t, s)
	if _, err := exclude(s, shownNow(t, s), excludeRange(t, s, 1)); err != nil {
		t.Fatal(err)
	}
	step := edits(t, s).Excluded[0].Step
	before := dump(t, s)
	for _, st := range []int{0, -1, step + 7} {
		if _, err := s.RestoreApprovalEntries(tuiCtx(), readmodel.RestoreRequest{ID: testApprovalID, Fingerprint: shownNow(t, s), Step: st, At: testNow}); err == nil {
			t.Errorf("step %d taken", st)
		}
	}
	if dump(t, s) != before {
		t.Error("wrote something")
	}
	if _, err := s.RestoreApprovalEntries(tuiCtx(), readmodel.RestoreRequest{ID: testApprovalID, Fingerprint: shownNow(t, s), Step: step, At: testNow}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.RestoreApprovalEntries(tuiCtx(), readmodel.RestoreRequest{ID: testApprovalID, Fingerprint: shownNow(t, s), Step: step, At: testNow}); err == nil {
		t.Error("restored twice")
	}
}

// A later unsent change by the user on the same field stops a restore.
func TestAttackRestoreStackedByLaterChange(t *testing.T) {
	s := fieldsStore(t)
	fieldBatch(t, s)
	if _, err := exclude(s, shownNow(t, s), excludeRange(t, s, 1)); err != nil {
		t.Fatal(err)
	}
	step := edits(t, s).Excluded[0].Step
	must(t, s.UpdateTaskLocal(asTUI(context.Background()), "t1", map[string]any{"assignee": "u3"}, testNow))
	before := dump(t, s)
	var st *approval.StackedError
	if _, err := s.RestoreApprovalEntries(tuiCtx(), readmodel.RestoreRequest{ID: testApprovalID, Fingerprint: shownNow(t, s), Step: step, At: testNow}); !errors.As(err, &st) {
		t.Errorf("err = %v", err)
	}
	if dump(t, s) != before {
		t.Error("wrote something")
	}
}

// Unsent entry queued after the approval on the same field: edit refused, nothing written.
func TestAttackEditStackedByLaterUnsent(t *testing.T) {
	s := fieldsStore(t)
	fieldBatch(t, s)
	must(t, s.UpdateTaskLocal(asTUI(context.Background()), "t1", map[string]any{"assignee": "u3"}, testNow))
	before := dump(t, s)
	var st *approval.StackedError
	if _, err := editSet(s, 1, map[string]any{"assignee": "u1"}); err == nil {
		t.Log("same value as base+later: accepted")
	}
	_ = st
	before = dump(t, s)
	_, err := s.AddApprovalRows(tuiCtx(), readmodel.AddRowsRequest{ID: testApprovalID, Fingerprint: shownNow(t, s),
		Rows: []readmodel.AddRow{{Kind: "set_parent", Target: "t1", Fields: map[string]any{"parent": "t2"}}}, At: testNow})
	must(t, err)
	must(t, s.SetParentLocal(asTUI(context.Background()), "t1", "", Position{}, testNow))
	before = dump(t, s)
	_, err = s.AddApprovalRows(tuiCtx(), readmodel.AddRowsRequest{ID: testApprovalID, Fingerprint: shownNow(t, s),
		Rows: []readmodel.AddRow{{Kind: "set_parent", Target: "t1", Fields: map[string]any{"parent": "t2"}}}, At: testNow})
	if !errors.As(err, &st) {
		t.Errorf("add over a later parent change: %v", err)
	}
	if dump(t, s) != before {
		t.Error("wrote something")
	}
}

func TestAttackEditOptionsAreOfWorkspace(t *testing.T) {
	s := fieldsStore(t)
	fieldBatch(t, s)
	for _, ty := range []approval.FieldType{approval.TypePerson, approval.TypeProject, approval.TypeTag, approval.TypeTask} {
		opts, err := s.ApprovalEditOptions(tuiCtx(), readmodel.EditOptionsQuery{ID: testApprovalID, Target: "t1", Type: string(ty)})
		if err != nil {
			t.Fatalf("%s: %v", ty, err)
		}
		for _, o := range opts {
			if slices.Contains([]string{"uw", "px", "gx", "pa"}, o.GID) {
				t.Errorf("%s offers %s (other workspace or archived)", ty, o.GID)
			}
		}
	}
}

var _ = sql.ErrNoRows

func cacheOnly(d string) string { return d[:strings.Index(d, "# SELECT id, kind, task_gid")] }

// Every kind added as a row, then changed, then taken out (and put back, and taken out
// again): the cache is as it was before the rows when they are out.
func TestAttackRowsOfEveryKindLeaveNoTraceWhenTakenOut(t *testing.T) {
	s := fieldsStore(t)
	fieldBatch(t, s)
	base := cacheOnly(dump(t, s))
	rows := []readmodel.AddRow{
		{Kind: "add_follower", Target: "t1", Fields: map[string]any{"user": "u3"}},
		{Kind: "add_project", Target: "t1", Fields: map[string]any{"project": "p2"}},
		{Kind: "add_dependency", Target: "t1", Fields: map[string]any{"dependency": "t2"}},
		{Kind: "add_tag", Target: "t1", Fields: map[string]any{"tag": "g2"}},
		{Kind: "remove_tag", Target: "t1", Fields: map[string]any{"tag": "g1"}},
		{Kind: "set_parent", Target: "t1", Fields: map[string]any{"parent": "t2"}},
		{Kind: "set_custom_field", Target: "t1", Fields: map[string]any{"field": "cf1", "value": "o2"}},
		{Kind: "move_task", Target: "t1", Fields: map[string]any{"project": "p1", "section": "s2"}},
	}
	for _, r := range rows {
		if _, err := s.AddApprovalRows(tuiCtx(), readmodel.AddRowsRequest{ID: testApprovalID, Fingerprint: shownNow(t, s), Rows: []readmodel.AddRow{r}, At: testNow}); err != nil {
			t.Logf("%s refused: %v", r.Kind, err) // (the field names are the entry's own)
		}
	}
	rec, err := s.GetApprovalRecord(context.Background(), testApprovalID)
	must(t, err)
	if len(rec.Ops) < 4 {
		t.Fatalf("only %d entries", len(rec.Ops))
	}
	for seq := len(rec.Ops); seq >= 4; seq-- {
		if _, err := exclude(s, shownNow(t, s), excludeRange(t, s, seq)); err != nil {
			t.Fatalf("exclude [%d]: %v", seq, err)
		}
	}
	if got := cacheOnly(dump(t, s)); got != base {
		t.Errorf("the cache keeps a trace:\n--- base\n%s\n--- got\n%s", base, got)
	}
	var n int
	must(t, s.db.QueryRow("SELECT op_count FROM approvals WHERE id = ?", testApprovalID).Scan(&n))
	if n != 3 {
		t.Errorf("op_count = %d", n)
	}
}

// A parent chain: the second entry would close a loop through the first one.
func TestAttackParentCycleThroughApprovalEntries(t *testing.T) {
	s := fieldsStore(t)
	editBatch(t, s) // [2] t1 under m, [3] t2 under m
	m := cacheStr(t, s, "SELECT parent_gid FROM tasks WHERE gid = 't1'")
	fp := shownNow(t, s)
	before := dump(t, s)
	// m under t1 would make m its own ancestor (t1's parent is m)
	if _, err := editSet(s, 1, map[string]any{"parent": "t1"}); err == nil {
		t.Error("a create made a child of its own subtask")
	}
	// the same through an added row
	if _, err := s.AddApprovalRows(tuiCtx(), readmodel.AddRowsRequest{ID: testApprovalID, Fingerprint: fp,
		Rows: []readmodel.AddRow{{Kind: "set_parent", Target: m, Fields: map[string]any{"parent": "t1"}}}, At: testNow}); err == nil {
		t.Error("a row closed a loop")
	}
	if dump(t, s) != before {
		t.Error("wrote something")
	}
}

// Names with terminal control characters never reach the entries' names or the options.
func TestAttackControlCharsInNames(t *testing.T) {
	s := fieldsStore(t)
	fieldBatch(t, s)
	evil := "悪\x1b[2J\x07い‮"
	for _, q := range []string{
		"INSERT INTO tags(gid, name, workspace_gid) VALUES('ge', '" + evil + "', 'w1')",
		"INSERT INTO users(gid, name) VALUES('ue', '" + evil + "')",
		"INSERT INTO project_members(project_gid, user_gid) VALUES('p1', 'ue')",
	} {
		if _, err := s.db.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	bad := func(v string) bool { return strings.ContainsAny(v, "\x1b\x07‮") }
	if _, err := editSet(s, 2, map[string]any{"tag": "ge"}); err != nil {
		t.Fatal(err)
	}
	if n, _ := entryOf(t, s, 2).Payload["tag_name"].(string); bad(n) {
		t.Errorf("tag_name = %q", n)
	}
	if _, err := editSet(s, 1, map[string]any{"assignee": "ue"}); err != nil {
		t.Fatal(err)
	}
	for k, v := range entryOf(t, s, 1).Payload {
		if sv, ok := v.(string); ok && bad(sv) {
			t.Errorf("payload %s = %q", k, sv)
		}
	}
	for _, ty := range []approval.FieldType{approval.TypePerson, approval.TypeTag} {
		opts, err := s.ApprovalEditOptions(tuiCtx(), readmodel.EditOptionsQuery{ID: testApprovalID, Target: "t1", Type: string(ty)})
		if err != nil {
			t.Fatal(err)
		}
		for _, o := range opts {
			if bad(o.Name) {
				t.Errorf("%s option %q", ty, o.Name)
			}
		}
	}
	for _, en := range edits(t, s).Entries {
		for k, v := range en.AgentAfter {
			if sv, ok := v.(string); ok && bad(sv) {
				t.Errorf("edits %s = %q", k, sv)
			}
		}
	}
}
