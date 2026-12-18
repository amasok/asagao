package store

import (
	"context"
	"strings"
	"testing"

	"github.com/amasok/asagao/internal/domain/desk"
	"github.com/amasok/asagao/internal/domain/outbox"
	"github.com/amasok/asagao/internal/readmodel"
)

// Stage 4b of Issue #294 (design-fields.md 2・3 章, design.md 7 章 12c): the entries of
// projects, sections, tags, status updates, time and GitHub changed field by field: each
// is checked, sent as changed, and the cache shows it.

// objectBatch queues [1] p1's due date, [2] g1's name, [3] s1's name, [4] a section of p1,
// [5] a status of p1, [6] 30 minutes on t1; it returns the section's and the status's and
// the time entry's local gids.
func objectBatch(t *testing.T, s *Store) (section, status, entry string) {
	t.Helper()
	ctx := asBatch(testApprovalID, "理由")
	must(t, s.UpdateProjectLocal(ctx, "p1", map[string]any{"due_on": "2026-12-31"}, testNow))
	must(t, s.UpdateTagLocal(ctx, "g1", map[string]any{"name": "とても急ぎ"}, testNow))
	must(t, s.RenameSectionLocal(ctx, "s1", "新しい", testNow))
	section, err := s.CreateSectionLocal(ctx, "p1", "作る", "", "", testNow)
	must(t, err)
	status, err = s.CreateStatusLocal(ctx, "p1", "on_track", "題", "本文", "<body>本文</body>", UserRef{}, testNow)
	must(t, err)
	entry, err = s.AddTimeEntryLocal(ctx, "t1", 30, "2026-12-18", UserRef{GID: "me", Name: "me"}, testNow)
	must(t, err)
	must(t, s.FinishBatch(ctx, testApprovalID, [][]int{{1}, {2}, {3}, {4}, {5}, {6}}))
	sealed(t, s, testApprovalID)
	return section, status, entry
}

// 4b.4: each kind changed: the entry sends the new value, the cache shows it, the base of
// a field added is the value before.
func TestEditObjectEntries(t *testing.T) {
	s := fieldsStore(t)
	_, err := s.db.Exec("UPDATE projects SET owner_gid = 'u3', color = 'dark-red' WHERE gid = 'p1'")
	must(t, err)
	section, status, entry := objectBatch(t, s)
	for _, c := range []struct {
		seq int
		set map[string]any
	}{
		{1, map[string]any{"due_on": "2027-01-15", "owner": "u1"}},
		{2, map[string]any{"name": "急ぎ2", "color": "dark-blue"}},
		{3, map[string]any{"name": "改名"}},
		{4, map[string]any{"name": "作った"}},
		{5, map[string]any{"title": "新しい題", "status_type": "at_risk"}},
		{6, map[string]any{"duration_minutes": 45, "entered_on": "2026-12-17"}},
	} {
		if changed, err := editSet(s, c.seq, c.set); err != nil || changed {
			t.Fatalf("[%d] = %v %v", c.seq, changed, err)
		}
	}
	if p, b := entryOf(t, s, 1).Payload, entryOf(t, s, 1).Base; p["due_on"] != "2027-01-15" || p["owner"] != "u1" || b["owner"] != "u3" {
		t.Errorf("[1] payload %v base %v", p, b)
	}
	for q, want := range map[string]string{
		"SELECT due_on || '/' || owner_gid FROM projects WHERE gid = 'p1'":                           "2027-01-15/u1",
		"SELECT name || '/' || color FROM tags WHERE gid = 'g1'":                                     "急ぎ2/dark-blue",
		"SELECT name FROM sections WHERE gid = 's1'":                                                 "改名",
		"SELECT name FROM sections WHERE gid = '" + section + "'":                                    "作った",
		"SELECT title || '/' || status_type FROM status_updates WHERE gid = '" + status + "'":        "新しい題/at_risk",
		"SELECT duration_minutes || '/' || entered_on FROM time_entries WHERE gid = '" + entry + "'": "45/2026-12-17",
	} {
		if got := cacheStr(t, s, q); got != want {
			t.Errorf("%s = %q, want %q", q, got, want)
		}
	}
	if b := entryOf(t, s, 2).Base; b["color"] != "" { // (g1 had no color)
		t.Errorf("[2] base = %v", b)
	}
	// the owner put back: the base goes, the cache is the owner before
	if _, err := editSet(s, 1, nil, "owner"); err != nil {
		t.Fatal(err)
	}
	if b := entryOf(t, s, 1).Base; b["owner"] != nil {
		t.Errorf("[1] base = %v", b)
	}
	if got := cacheStr(t, s, "SELECT owner_gid FROM projects WHERE gid = 'p1'"); got != "u3" {
		t.Errorf("owner = %q", got)
	}
}

// The values the writes refuse are refused, and nothing changes.
func TestEditObjectEntriesRefusals(t *testing.T) {
	s := fieldsStore(t)
	objectBatch(t, s)
	before := dump(t, s)
	for _, c := range []struct {
		seq int
		set map[string]any
	}{
		{1, map[string]any{"start_on": "2027-02-01"}}, // after its due date
		{1, map[string]any{"owner": "uw"}},            // of another workspace
		{1, map[string]any{"color": "rainbow"}},
		{2, map[string]any{"name": " "}},
		{3, map[string]any{"name": ""}},
		{5, map[string]any{"status_type": "fine"}},
		{6, map[string]any{"duration_minutes": 0}},
		{6, map[string]any{"duration_minutes": 24*60 + 1}},
		{6, map[string]any{"entered_on": "12/17"}},
		{2, map[string]any{"workspace": "w2"}}, // not a field of it
	} {
		if _, err := editSet(s, c.seq, c.set); err == nil {
			t.Errorf("[%d] %v taken", c.seq, c.set)
		}
	}
	if _, err := editSet(s, 1, nil, "due_on"); err == nil {
		t.Error("an update of a project with nothing left taken")
	}
	if got := dump(t, s); got != before {
		t.Errorf("refusals changed something:\n%s", got)
	}
}

// low 2: a field added to an entry gets as its base what was before it, not what a later
// entry of the same approval made of it.
func TestEditAddedFieldBaseBeforeLaterEntry(t *testing.T) {
	s := fieldsStore(t)
	ctx := asBatch(testApprovalID, "理由")
	must(t, s.UpdateTaskLocal(ctx, "t1", map[string]any{"name": "一つ目"}, testNow))
	must(t, s.FinishBatch(ctx, testApprovalID, [][]int{{1}}))
	sealed(t, s, testApprovalID)
	// [2] another update of t1 in the same approval (the writes fold theirs into one: put
	// here as an approval put back or built otherwise would have it)
	for _, q := range []string{
		`INSERT INTO outbox(kind, task_gid, payload, base, base_modified_at, state, conflict, created_at, place, approval_id, approval_seq)
			VALUES('update_task', 't1', '{"due_on":"2027-01-01"}', '{"due_on":"2026-12-20"}', '', 'awaiting_approval', '{}', '', '', '` + testApprovalID + `', 2)`,
		"UPDATE approvals SET op_count = 2 WHERE id = '" + testApprovalID + "'",
		"UPDATE tasks SET due_on = '2027-01-01' WHERE gid = 't1'",
	} {
		_, err := s.db.Exec(q)
		must(t, err)
	}
	if _, err := editSet(s, 1, map[string]any{"due_on": "2026-12-25"}); err != nil {
		t.Fatal(err)
	}
	if b := entryOf(t, s, 1).Base; b["due_on"] != "2026-12-20" {
		t.Errorf("[1] base = %v, want the due date before the approval", b)
	}
	if b := entryOf(t, s, 2).Base; b["due_on"] != "2026-12-25" {
		t.Errorf("[2] base = %v, want [1]'s value", b)
	}
	if got := taskDue(t, s, "t1"); got != "2027-01-01" {
		t.Errorf("due = %q (the later entry's)", got)
	}
}

// low 1: a field the agent cleared (null), changed, is put back at null.
func TestEditPutBackAgentsNull(t *testing.T) {
	s := fieldsStore(t)
	ctx := asBatch(testApprovalID, "理由")
	must(t, s.UpdateTaskLocal(ctx, "t1", map[string]any{"name": "一つ目"}, testNow))
	must(t, s.FinishBatch(ctx, testApprovalID, [][]int{{1}}))
	sealed(t, s, testApprovalID)
	// (the agent's update clears the due date: null, as its payload may hold it)
	_, err := s.db.Exec(`UPDATE outbox SET payload = '{"name":"一つ目","due_on":null}', base = json_set(base, '$.due_on', '2026-12-20')
		WHERE approval_id = ?`, testApprovalID)
	must(t, err)
	due := taskDue(t, s, "t1")
	fp := shownNow(t, s)
	if _, err := editSet(s, 1, map[string]any{"due_on": "2026-12-26"}); err != nil {
		t.Fatal(err)
	}
	if _, err := editSet(s, 1, map[string]any{"due_on": nil}); err != nil {
		t.Fatalf("put back at null: %v", err)
	}
	if e := edits(t, s); e.ChangedEntry(1) {
		t.Errorf("edits = %+v", e.Entries["1"])
	}
	if shownNow(t, s) != fp {
		t.Error("fingerprint not back")
	}
	if got := taskDue(t, s, "t1"); got != due {
		t.Errorf("due = %q, want %q", got, due)
	}
}

// ghEditStore is a GitHub cache with project PVT_1 (Status: O_a, O_b, O_c; a number field),
// its item PVTI_1, repository amasok/asagao and the login U_1.
func ghEditStore(t *testing.T) *Store {
	t.Helper()
	st := openGH(t)
	projectWithStatus(t, st, "O_a", testNow)
	for _, q := range []string{
		`UPDATE gh_projects SET fields = '[{"id":"F_status","name":"Status","type":"single_select","options":[{"id":"O_a","name":"Todo"},{"id":"O_b","name":"Doing"},{"id":"O_c","name":"Done"}]},{"id":"F_num","name":"Points","type":"number"}]' WHERE id = 'gh:PVT_1'`,
		"INSERT INTO gh_pulls(id, repo, number) VALUES('gh:PR_1', 'amasok/asagao', 1)",
		"INSERT OR REPLACE INTO gh_state(key, value) VALUES('viewer_id', 'U_1')",
	} {
		_, err := st.db.Exec(q)
		must(t, err)
	}
	return st
}

func editApv(s *Store, id string, seq int, set map[string]any, remove ...string) (bool, error) {
	fp, err := s.ApprovalFingerprint(context.Background(), id, nil)
	if err != nil {
		return false, err
	}
	return s.EditApprovalEntry(tuiCtx(), readmodel.EditRequest{ID: id, Fingerprint: fp, Seq: seq, Set: set, Remove: remove, At: testNow})
}

// A GitHub field's value changed to another option of its definition: sent with its name,
// the item shows it; an option not defined is refused.
func TestEditGitHubFieldValue(t *testing.T) {
	st := ghEditStore(t)
	queueGitHubAs(t, st, apvA, statusWrite("O_b"))
	if _, err := editApv(st, apvA, 1, map[string]any{"value": "O_x"}); err == nil {
		t.Error("an option not defined taken")
	}
	if _, err := editApv(st, apvA, 1, map[string]any{"value": "O_c"}); err != nil {
		t.Fatal(err)
	}
	op := approvalOpsOf(t, st, apvA)[0]
	if op.Payload["value"] != "O_c" || op.Payload["display"] != "Done" {
		t.Errorf("payload = %v", op.Payload)
	}
	if got := itemOption(t, st, "gh:PVTI_1"); got != "O_c" {
		t.Errorf("item = %q", got)
	}
}

// 12c: a send's body changed: no marker is shown, one a person writes goes, the entry's
// own is put back last; the title and the repository change too; once the login changed,
// the entry cannot be changed.
func TestEditGitHubSendBody(t *testing.T) {
	st := ghEditStore(t)
	g := deskTaskToSend(t, st)
	_, err := st.QueueGitHubSend(asQueue(apvA, "send_to_github"), readmodel.GitHubSend{TaskGID: g, Project: "gh:PVT_1",
		Repo: "amasok/other", Viewer: "U_1", By: desk.ByTUI,
		Build: func(root readmodel.DeskTaskRow, _ []readmodel.DeskSubtask, marker string) (string, string, error) {
			body, err := outbox.GitHubBody(root.NotesMD, nil, "", marker)
			return root.Name, body, err
		}}, testNow)
	must(t, err)
	sealed(t, st, apvA)
	op := approvalOpsOf(t, st, apvA)[0]
	marker := outbox.FieldStr(op, "marker")
	if got := outbox.GitHubEditableBody(outbox.FieldStr(op, "body"), marker); got != "メモ" {
		t.Fatalf("body shown = %q", got)
	}
	if _, err := editApv(st, apvA, op.ApprovalSeq, map[string]any{"repo": "nobody/none"}); err == nil {
		t.Error("a repository not in the cache taken")
	}
	written := "新しい本文\n" + outbox.GitHubMarker("abcdefghijklmnopqrstuv")
	if _, err := editApv(st, apvA, op.ApprovalSeq, map[string]any{"body": written, "title": "新しい題", "repo": "amasok/asagao"}); err != nil {
		t.Fatal(err)
	}
	op = approvalOpsOf(t, st, apvA)[0]
	body := outbox.FieldStr(op, "body")
	if !outbox.HasGitHubMarker(body, marker) || strings.Count(body, "<!-- asagao:send:") != 1 || !strings.HasPrefix(body, "新しい本文") {
		t.Errorf("body = %q", body)
	}
	if err := outbox.CheckFields(op.Kind, op.Payload); err != nil {
		t.Errorf("payload: %v", err)
	}
	if got := cacheStr(t, st, "SELECT title || '/' || repo FROM gh_project_items WHERE id = ?", op.TaskGID); got != "新しい題/amasok/asagao" {
		t.Errorf("item = %q", got)
	}
	_, err = st.db.Exec("UPDATE gh_state SET value = 'U_2' WHERE key = 'viewer_id'")
	must(t, err)
	if _, err := editApv(st, apvA, op.ApprovalSeq, map[string]any{"title": "もう一度"}); err == nil {
		t.Error("changed after the login changed")
	}
}
