package store

import (
	"context"
	"errors"
	"slices"
	"testing"

	"github.com/amasok/asagao/internal/domain/approval"
	"github.com/amasok/asagao/internal/domain/task"
	"github.com/amasok/asagao/internal/readmodel"
)

// Stage 4a of Issue #294 (design-fields.md 2〜4・6 章, design.md 7 章 11・12・12a・12b・12d):
// the entries of tasks changed field by field, fields and entries added, removed and put
// back.

// fieldsStore is editStore with projects, sections, people, tags, a custom field and a
// custom type of workspace w1 (and of another one, w2).
func fieldsStore(t *testing.T) *Store {
	t.Helper()
	s := editStore(t)
	for _, q := range []string{
		// (newTestStore has p1 and p2 of w1, p1's sections s1 and s2, and the tag g1)
		"INSERT INTO projects(gid, workspace_gid, name) VALUES('px', 'w2', 'PX')",
		"INSERT INTO projects(gid, workspace_gid, name, archived) VALUES('pa', 'w1', 'しまった', 1)",
		"INSERT INTO sections(gid, project_gid, name, position) VALUES('s3', 'p2', 'S3', 0)",
		"INSERT OR REPLACE INTO task_memberships(task_gid, project_gid, section_gid) VALUES('t1', 'p1', 's1'), ('t2', 'p1', 's1')",
		"INSERT OR REPLACE INTO users(gid, name) VALUES('u1', '佐藤 花子'), ('uw', '外の人'), ('u3', '山田 太郎')",
		"INSERT OR REPLACE INTO project_members(project_gid, user_gid) VALUES('p1', 'u1'), ('p1', 'u3'), ('px', 'uw')",
		"INSERT OR REPLACE INTO tags(gid, name, workspace_gid) VALUES('g1', '急ぎ', 'w1'), ('g2', 'あとで', 'w1'), ('gx', '外', 'w2')",
		`INSERT INTO custom_fields(gid, name, type, enum_options) VALUES('cf1', '優先度', 'enum',
			'[{"gid":"o1","name":"高","enabled":true},{"gid":"o2","name":"低","enabled":true},{"gid":"o3","name":"古い","enabled":false}]')`,
		"INSERT INTO project_custom_fields(project_gid, field_gid) VALUES('p1', 'cf1')",
		"INSERT INTO custom_types(gid, name) VALUES('ct1', 'バグ')",
		"INSERT INTO custom_type_status_options(gid, custom_type_gid, name) VALUES('cs1', 'ct1', '開いている')",
		"INSERT INTO project_custom_types(project_gid, custom_type_gid) VALUES('p1', 'ct1')",
	} {
		if _, err := s.db.Exec(q); err != nil {
			t.Fatalf("%s: %v", q, err)
		}
	}
	return s
}

// fieldBatch queues [1] t1's assignee, [2] tag g1 on t1, [3] t1's priority o1.
func fieldBatch(t *testing.T, s *Store) {
	t.Helper()
	ctx := asBatch(testApprovalID, "理由")
	must(t, s.UpdateTaskLocal(ctx, "t1", map[string]any{"assignee": "u1"}, testNow))
	_, err := s.AddTagLocal(ctx, "t1", "g1", "", testNow)
	must(t, err)
	_, err = s.SetCustomFieldsLocal(ctx, "t1", []readmodel.FieldWrite{{FieldGID: "cf1", Value: "o1"}}, testNow)
	must(t, err)
	must(t, s.FinishBatch(ctx, testApprovalID, [][]int{{1}, {2}, {3}}))
	sealed(t, s, testApprovalID)
}

func editSet(s *Store, seq int, set map[string]any, remove ...string) (bool, error) {
	fp, err := s.ApprovalFingerprint(context.Background(), testApprovalID, nil)
	if err != nil {
		return false, err
	}
	return s.EditApprovalEntry(tuiCtx(), readmodel.EditRequest{ID: testApprovalID, Fingerprint: fp, Seq: seq,
		Set: set, Remove: remove, At: testNow})
}

func edits(t *testing.T, s *Store) approval.Edits {
	t.Helper()
	rec, err := s.GetApprovalRecord(context.Background(), testApprovalID)
	must(t, err)
	return rec.Edits
}

func taskTags(t *testing.T, s *Store, g string) []string {
	t.Helper()
	rows, err := s.db.Query("SELECT tag_gid FROM task_tags WHERE task_gid = ? ORDER BY tag_gid", g)
	must(t, err)
	out, err := scanStrings(rows)
	must(t, err)
	return out
}

func cacheStr(t *testing.T, s *Store, q string, args ...any) string {
	t.Helper()
	var v string
	if err := s.db.QueryRow(q, args...).Scan(&v); err != nil {
		t.Fatalf("%s: %v", q, err)
	}
	return v
}

// 11: the assignee, the tag and an option changed: the entries send them, their names are
// read again, the cache shows them, the agent's values are kept.
func TestEditFieldsOfTaskEntries(t *testing.T) {
	s := fieldsStore(t)
	fieldBatch(t, s)
	for _, c := range []struct {
		seq int
		set map[string]any
	}{{1, map[string]any{"assignee": "u3"}}, {2, map[string]any{"tag": "g2"}}, {3, map[string]any{"value": "o2"}}} {
		if changed, err := editSet(s, c.seq, c.set); err != nil || changed {
			t.Fatalf("[%d] = %v %v", c.seq, changed, err)
		}
	}
	if p := entryOf(t, s, 1).Payload; p["assignee"] != "u3" {
		t.Errorf("[1] = %v", p)
	}
	if p := entryOf(t, s, 2).Payload; p["tag"] != "g2" || p["tag_name"] != "あとで" {
		t.Errorf("[2] = %v", p)
	}
	if p := entryOf(t, s, 3).Payload; p["value"] != "o2" || p["display"] != "低" {
		t.Errorf("[3] = %v", p)
	}
	if got := cacheStr(t, s, "SELECT assignee_gid FROM tasks WHERE gid = 't1'"); got != "u3" {
		t.Errorf("assignee = %q", got)
	}
	if got := taskTags(t, s, "t1"); !slices.Equal(got, []string{"g2"}) {
		t.Errorf("tags = %v", got)
	}
	if got := cacheStr(t, s, "SELECT value FROM task_custom_fields WHERE task_gid = 't1' AND field_gid = 'cf1'"); got != `"o2"` {
		t.Errorf("cf1 = %s", got)
	}
	e := edits(t, s)
	if e.Entries["2"].AgentAfter["tag"] != "g1" || e.Entries["1"].AgentAfter["assignee"] != "u1" {
		t.Errorf("edits = %+v", e.Entries)
	}
}

// 11: values that are not valid are refused, and nothing is written.
func TestEditRefusesValuesNotValid(t *testing.T) {
	s := fieldsStore(t)
	fieldBatch(t, s)
	fp := shownNow(t, s)
	for _, c := range []struct {
		name string
		seq  int
		set  map[string]any
	}{
		{"an option the field lacks", 3, map[string]any{"value": "o9"}},
		{"a disabled option", 3, map[string]any{"value": "o3"}},
		{"a person of another workspace", 1, map[string]any{"assignee": "uw"}},
		{"a person not cached", 1, map[string]any{"assignee": "u9"}},
		{"a tag of another workspace", 2, map[string]any{"tag": "gx"}},
		{"a subtype not known", 1, map[string]any{"resource_subtype": "epic"}},
		{"an approval status on a task", 1, map[string]any{"approval_status": "approved"}},
		{"a custom type of no project of the task", 1, map[string]any{"custom_type": "ct9"}},
	} {
		if _, err := editSet(s, c.seq, c.set); err == nil {
			t.Errorf("%s: taken", c.name)
		}
	}
	if shownNow(t, s) != fp {
		t.Error("written")
	}
	if got := taskTags(t, s, "t1"); !slices.Equal(got, []string{"g1"}) {
		t.Errorf("tags = %v", got)
	}
}

// 11: a parent that is the task itself, that would make a cycle, or a task another unsent
// create makes (not this approval's) is refused.
func TestEditParentRefusals(t *testing.T) {
	s := fieldsStore(t)
	editBatch(t, s) // [2] t1 under the milestone [1], [3] t2 under it
	user, err := s.CreateTaskLocal(asTUI(context.Background()), NewTask{Name: "利用者の", WorkspaceGID: "w1"}, testNow)
	must(t, err)
	fp := shownNow(t, s)
	for _, c := range []struct {
		name   string
		parent string
	}{{"itself", "t1"}, {"another's local task", user}, {"a task not cached", "t404"}} {
		if _, err := editSet(s, 2, map[string]any{"parent": c.parent}); err == nil {
			t.Errorf("%s: taken", c.name)
		}
	}
	if shownNow(t, s) != fp {
		t.Fatal("written")
	}
	// t1 under t2 ([3] puts t2 under the milestone): t2 under t1 would be a cycle
	_, err = s.db.Exec("UPDATE outbox SET payload = json_set(payload, '$.parent', 't2') WHERE approval_id = ? AND approval_seq = 2", testApprovalID)
	must(t, err)
	_, err = s.db.Exec("UPDATE tasks SET parent_gid = 't2' WHERE gid = 't1'")
	must(t, err)
	if _, err := editSet(s, 3, map[string]any{"parent": "t1"}); err == nil {
		t.Error("a cycle taken")
	}
}

// 12: a parent changed to a task the approval creates goes out with that create.
func TestEditParentToCreatedGoesWithIt(t *testing.T) {
	s := fieldsStore(t)
	ctx := asBatch(testApprovalID, "理由")
	m, err := s.CreateTaskLocal(ctx, NewTask{Name: "v1.0", WorkspaceGID: "w1"}, testNow)
	must(t, err)
	n, err := s.CreateTaskLocal(ctx, NewTask{Name: "v2.0", WorkspaceGID: "w1"}, testNow)
	must(t, err)
	must(t, s.SetParentLocal(ctx, "t1", n, Position{}, testNow))
	must(t, s.FinishBatch(ctx, testApprovalID, [][]int{{1}, {2}, {3}}))
	sealed(t, s, testApprovalID)
	if rng := excludeRange(t, s, 1); !slices.Equal(rng.All, []int{1}) {
		t.Fatalf("before: %+v", rng)
	}
	if _, err := editSet(s, 3, map[string]any{"parent": m}); err != nil {
		t.Fatal(err)
	}
	if p := entryOf(t, s, 3).Payload; p["parent_name"] != "v1.0" {
		t.Errorf("[3] = %v", p)
	}
	if got := cacheStr(t, s, "SELECT parent_gid FROM tasks WHERE gid = 't1'"); got != m {
		t.Errorf("parent = %q", got)
	}
	if rng := excludeRange(t, s, 1); !slices.Equal(rng.All, []int{1, 3}) {
		t.Errorf("after, [1]: %+v", rng)
	}
	if rng := excludeRange(t, s, 2); !slices.Equal(rng.All, []int{2}) {
		t.Errorf("after, [2]: %+v", rng)
	}
}

// 12b: a create's project changed leaves its custom field, custom type and section to be
// chosen again; removing them (or choosing again) saves it.
func TestEditCreateProjectAsksToChooseAgain(t *testing.T) {
	s := fieldsStore(t)
	ctx := asBatch(testApprovalID, "理由")
	_, err := s.CreateTaskLocal(ctx, NewTask{Name: "新しい", ProjectGID: "p1", SectionGID: "s2",
		Fields: []task.FieldSet{{FieldGID: "cf1", Value: "o1"}}, Subtype: "custom", CustomType: "ct1"}, testNow)
	must(t, err)
	must(t, s.FinishBatch(ctx, testApprovalID, [][]int{{1, 2}}))
	sealed(t, s, testApprovalID)
	fp := shownNow(t, s)
	var re *approval.ReselectError
	_, err = editSet(s, 1, map[string]any{"project": "p2"})
	if !errors.As(err, &re) {
		t.Fatalf("err = %v", err)
	}
	for _, f := range []string{"section", "custom_fields.cf1"} {
		if !slices.Contains(re.Fields, f) {
			t.Errorf("fields = %v, no %s", re.Fields, f)
		}
	}
	if shownNow(t, s) != fp {
		t.Fatal("written")
	}
	if _, err := editSet(s, 1, map[string]any{"project": "p2", "section": "s3", "custom_fields": map[string]any{"cf1": nil}}); err != nil {
		t.Fatal(err)
	}
	p := entryOf(t, s, 1).Payload
	if p["project"] != "p2" || p["section"] != "s3" || p["custom_fields"] != nil {
		t.Errorf("[1] = %v", p)
	}
	g := entryOf(t, s, 1).TaskGID
	if got := cacheStr(t, s, "SELECT project_gid || '/' || section_gid FROM task_memberships WHERE task_gid = ?", g); got != "p2/s3" {
		t.Errorf("membership = %q", got)
	}
	if _, err := editSet(s, 1, map[string]any{"project": "pa"}); err == nil {
		t.Error("an archived project taken")
	}
	if _, err := editSet(s, 1, map[string]any{"project": "px"}); err == nil {
		t.Error("a project of another workspace taken")
	}
}

// 12a: a field added has the cache's before, is recorded as added, and has no agent value.
func TestEditAddField(t *testing.T) {
	s := fieldsStore(t)
	editBatch(t, s) // [4] t1's due date and description
	_, err := s.db.Exec("UPDATE tasks SET assignee_gid = 'u1' WHERE gid = 't1'")
	must(t, err)
	if _, err := editSet(s, 4, map[string]any{"assignee": "u3"}); err != nil {
		t.Fatal(err)
	}
	op := entryOf(t, s, 4)
	if op.Base["assignee"] != "u1" || op.Payload["assignee"] != "u3" {
		t.Errorf("base %v payload %v", op.Base, op.Payload)
	}
	e := edits(t, s)
	if !e.Added(4, "assignee") || e.Changed(4, "assignee") {
		t.Errorf("edits = %+v", e.Entries["4"])
	}
	if h := e.History[len(e.History)-1]; !slices.Equal(h.AddedFields, []string{"4:assignee"}) {
		t.Errorf("history = %+v", h)
	}
	if got := cacheStr(t, s, "SELECT assignee_gid FROM tasks WHERE gid = 't1'"); got != "u3" {
		t.Errorf("assignee = %q", got)
	}
	// removed again: gone from the record, the cache back
	if _, err := editSet(s, 4, nil, "assignee"); err != nil {
		t.Fatal(err)
	}
	if e := edits(t, s); e.Added(4, "assignee") || e.ChangedEntry(4) {
		t.Errorf("edits = %+v", e.Entries["4"])
	}
	if got := cacheStr(t, s, "SELECT assignee_gid FROM tasks WHERE gid = 't1'"); got != "u1" {
		t.Errorf("assignee = %q", got)
	}
}

// 12d: a due date removed is recorded as removed with the agent's value and the cache goes
// back to the base; put back, the record is gone and the fingerprint is as before.
func TestEditRemoveAndPutBack(t *testing.T) {
	s := fieldsStore(t)
	editBatch(t, s)
	fp := shownNow(t, s)
	if _, err := editSet(s, 4, nil, "due_on"); err != nil {
		t.Fatal(err)
	}
	e := edits(t, s)
	if !e.Removed(4, "due_on") || e.Entries["4"].AgentAfter["due_on"] != "2026-12-24" {
		t.Errorf("edits = %+v", e.Entries["4"])
	}
	if got := taskDue(t, s, "t1"); got != "2026-12-20" {
		t.Errorf("due = %q", got)
	}
	if _, ok := entryOf(t, s, 4).Payload["due_on"]; ok {
		t.Error("still sent")
	}
	if _, err := editSet(s, 4, map[string]any{"due_on": "2026-12-24"}); err != nil {
		t.Fatal(err)
	}
	if e := edits(t, s); e.ChangedEntry(4) {
		t.Errorf("edits = %+v", e.Entries["4"])
	}
	if shownNow(t, s) != fp {
		t.Error("fingerprint not back")
	}
	if got := taskDue(t, s, "t1"); got != "2026-12-24" {
		t.Errorf("due = %q", got)
	}
	// every field removed is refused (take it out instead)
	if _, err := editSet(s, 4, nil, "due_on", "notes", "html_notes"); err == nil {
		t.Error("an update with nothing taken")
	}
}

// A tag changed from T to T2: the cache has T2 and not T; one the user added to T2 later
// stops the change.
func TestEditTagStacked(t *testing.T) {
	s := fieldsStore(t)
	fieldBatch(t, s)
	_, err := s.AddTagLocal(asTUI(context.Background()), "t1", "g2", "", testNow)
	must(t, err)
	var st *approval.StackedError
	if _, err := editSet(s, 2, map[string]any{"tag": "g2"}); !errors.As(err, &st) {
		t.Errorf("err = %v", err)
	}
	if got := taskTags(t, s, "t1"); !slices.Equal(got, []string{"g1", "g2"}) {
		t.Errorf("tags = %v", got)
	}
}

// 12a: an entry added gets the next number and its base, is recorded with who added it,
// and goes when taken out (not kept as excluded); one for a task the approval does not
// change, and one past the limit, are refused.
func TestAddApprovalRows(t *testing.T) {
	s := fieldsStore(t)
	fieldBatch(t, s)
	add := func(rows ...readmodel.AddRow) (bool, error) {
		return s.AddApprovalRows(tuiCtx(), readmodel.AddRowsRequest{ID: testApprovalID, Fingerprint: shownNow(t, s), Rows: rows, At: testNow})
	}
	if _, err := add(readmodel.AddRow{Kind: "add_follower", Target: "t1", Fields: map[string]any{"user": "u3"}}); err != nil {
		t.Fatal(err)
	}
	op := entryOf(t, s, 4)
	if op.Kind != OpAddFollower || op.Payload["user_name"] != "山田 太郎" {
		t.Errorf("[4] = %+v", op)
	}
	e := edits(t, s)
	if !e.AddedRow(4) || e.AddedBy(4) != "user:tui" {
		t.Errorf("edits = %+v", e)
	}
	var n int
	must(t, s.db.QueryRow("SELECT count(*) FROM task_followers WHERE task_gid = 't1' AND user_gid = 'u3'").Scan(&n))
	if n != 1 {
		t.Error("not followed in the cache")
	}
	var na *approval.NotOfApprovalError
	if _, err := add(readmodel.AddRow{Kind: "add_tag", Target: "t2", Fields: map[string]any{"tag": "g2"}}); !errors.As(err, &na) {
		t.Errorf("t2 = %v", err)
	}
	var many []readmodel.AddRow
	for range approval.MaxEntries {
		many = append(many, readmodel.AddRow{Kind: "add_tag", Target: "t1", Fields: map[string]any{"tag": "g2"}})
	}
	if _, err := add(many...); !errors.Is(err, approval.ErrTooMany) {
		t.Errorf("many = %v", err)
	}
	if _, err := add(readmodel.AddRow{Kind: "delete_task", Target: "t1"}); err == nil {
		t.Error("a delete added")
	}
	// taken out: not kept, and the cache goes back
	if _, err := exclude(s, shownNow(t, s), excludeRange(t, s, 4)); err != nil {
		t.Fatal(err)
	}
	e = edits(t, s)
	if e.AddedRow(4) || len(e.Excluded) != 0 {
		t.Errorf("edits = %+v", e)
	}
	must(t, s.db.QueryRow("SELECT count(*) FROM task_followers WHERE task_gid = 't1' AND user_gid = 'u3'").Scan(&n))
	if n != 0 {
		t.Error("still followed")
	}
}

// Entries taken out together come back together, as they were: the task they create, the
// entries that name it, and the fingerprint.
func TestRestoreExcludedStep(t *testing.T) {
	s := fieldsStore(t)
	m := editBatch(t, s)
	fp := shownNow(t, s)
	if _, err := exclude(s, fp, excludeRange(t, s, 1)); err != nil {
		t.Fatal(err)
	}
	step := edits(t, s).Excluded[0].Step
	if _, err := s.RestoreApprovalEntries(tuiCtx(), readmodel.RestoreRequest{ID: testApprovalID, Fingerprint: shownNow(t, s), Step: step, At: testNow}); err != nil {
		t.Fatal(err)
	}
	if shownNow(t, s) != fp {
		t.Error("fingerprint not as before")
	}
	if got := cacheStr(t, s, "SELECT parent_gid FROM tasks WHERE gid = 't1'"); got != m {
		t.Errorf("t1's parent = %q", got)
	}
	if got := cacheStr(t, s, "SELECT name FROM tasks WHERE gid = ?", m); got != "v1.0" {
		t.Errorf("task = %q", got)
	}
	e := edits(t, s)
	if len(e.Excluded) != 0 {
		t.Errorf("excluded = %+v", e.Excluded)
	}
	var count int
	must(t, s.db.QueryRow("SELECT op_count FROM approvals WHERE id = ?", testApprovalID).Scan(&count))
	if count != 5 {
		t.Errorf("op_count = %d", count)
	}
	if _, err := s.RestoreApprovalEntries(tuiCtx(), readmodel.RestoreRequest{ID: testApprovalID, Fingerprint: shownNow(t, s), Step: step + 1, At: testNow}); err == nil {
		t.Error("a step not taken out put back")
	}
}

// A change added after the last one was taken out gets a number of its own: putting the
// one taken out back never gives two changes one number.
func TestAddedRowNumberAfterTakenOut(t *testing.T) {
	s := fieldsStore(t)
	fieldBatch(t, s)
	if _, err := exclude(s, shownNow(t, s), excludeRange(t, s, 3)); err != nil {
		t.Fatal(err)
	}
	step := edits(t, s).Excluded[0].Step
	if _, err := s.AddApprovalRows(tuiCtx(), readmodel.AddRowsRequest{ID: testApprovalID, Fingerprint: shownNow(t, s),
		Rows: []readmodel.AddRow{{Kind: "add_tag", Target: "t1", Fields: map[string]any{"tag": "g2"}}}, At: testNow}); err != nil {
		t.Fatal(err)
	}
	if op := entryOf(t, s, 4); op.Kind != OpAddTag {
		t.Fatalf("[4] = %+v", op)
	}
	if _, err := s.RestoreApprovalEntries(tuiCtx(), readmodel.RestoreRequest{ID: testApprovalID, Fingerprint: shownNow(t, s), Step: step, At: testNow}); err != nil {
		t.Fatal(err)
	}
	var n int
	must(t, s.db.QueryRow("SELECT count(*) FROM outbox WHERE approval_id = ? AND approval_seq = 3", testApprovalID).Scan(&n))
	if n != 1 {
		t.Errorf("[3] is there %d times", n)
	}
	if e := edits(t, s); e.AddedRow(3) || !e.AddedRow(4) {
		t.Errorf("added rows = %v", e.AddedRows)
	}
}
