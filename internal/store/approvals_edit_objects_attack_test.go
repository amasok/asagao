package store

import (
	"strings"
	"testing"

	"github.com/amasok/asagao/internal/domain/desk"
	"github.com/amasok/asagao/internal/domain/outbox"
	"github.com/amasok/asagao/internal/readmodel"
)

// Attack tests of stage 4b of Issue #294: limits, forged markers, other workspaces and
// projects, refusals changing nothing, put-back restoring cache and fingerprint.

// dumpBack is dump without the approvals' edit records (their history stays after a
// put-back; the rest must be as it was).
func dumpBack(d string) string {
	lines := strings.Split(d, "\n")
	for i, l := range lines {
		if j := strings.Index(l, `{"input_n"`); j >= 0 {
			lines[i] = l[:j]
		}
	}
	return strings.Join(lines, "\n")
}

// diffDump is the lines of b that a does not have (and the other way), for a message.
func diffDump(a, b string) string {
	has := func(s string) map[string]bool {
		m := map[string]bool{}
		for _, l := range strings.Split(s, "\n") {
			m[l] = true
		}
		return m
	}
	ha, hb := has(a), has(b)
	var out []string
	for _, l := range strings.Split(a, "\n") {
		if !hb[l] {
			out = append(out, "- "+l)
		}
	}
	for _, l := range strings.Split(b, "\n") {
		if !ha[l] {
			out = append(out, "+ "+l)
		}
	}
	return strings.Join(out, "\n")
}

// Time: 1 and 1440 minutes go, others (0, -1, 1441, 1.5, a string) do not; nothing changes.
func TestAttackEditTimeBounds(t *testing.T) {
	s := fieldsStore(t)
	_, _, entry := objectBatch(t, s)
	for _, m := range []int{1, 1440} {
		if _, err := editSet(s, 6, map[string]any{"duration_minutes": m}); err != nil {
			t.Errorf("%d refused: %v", m, err)
		}
	}
	before := dump(t, s)
	for _, v := range []any{0, -1, 1441, 1.5, "30", nil, true, 1e12} {
		if _, err := editSet(s, 6, map[string]any{"duration_minutes": v}); err == nil {
			t.Errorf("duration %v (%T) taken", v, v)
		}
	}
	for _, v := range []any{"2026-13-01", "2026-12-18T00:00:00Z", "", "２０２６-12-18", 5, nil} {
		if _, err := editSet(s, 6, map[string]any{"entered_on": v}); err == nil {
			t.Errorf("entered_on %v taken", v)
		}
	}
	if got := dump(t, s); got != before {
		t.Errorf("refusals changed something")
	}
	if got := cacheStr(t, s, "SELECT duration_minutes FROM time_entries WHERE gid = ?", entry); got != "1440" {
		t.Errorf("cache = %q", got)
	}
}

// Names: the limit, control characters and newlines of a section's / tag's name.
func TestAttackEditNames(t *testing.T) {
	s := fieldsStore(t)
	objectBatch(t, s)
	before := dump(t, s)
	long := strings.Repeat("あ", desk.MaxNameLen+1)
	for _, c := range []struct {
		seq int
		set map[string]any
	}{
		{3, map[string]any{"name": long}},
		{4, map[string]any{"name": long}},
		{2, map[string]any{"name": long}},
		{3, map[string]any{"name": "\t \n"}},
		{3, map[string]any{"name": 5}},
		{3, map[string]any{"name": nil}},
	} {
		if _, err := editSet(s, c.seq, c.set); err == nil {
			t.Errorf("[%d] %.20v taken", c.seq, c.set)
		}
	}
	if got := dump(t, s); got != before {
		t.Error("refusals changed something")
	}
	max := strings.Repeat("あ", desk.MaxNameLen)
	if _, err := editSet(s, 3, map[string]any{"name": max}); err != nil {
		t.Errorf("name at the limit: %v", err)
	}
}

// A section's before / after: another project's section, itself, both, a local one of
// another approval, one that does not exist.
func TestAttackEditSectionPosition(t *testing.T) {
	s := fieldsStore(t)
	section, _, _ := objectBatch(t, s)
	before := dump(t, s)
	for _, set := range []map[string]any{
		{"before": "s3"},                // p2's
		{"after": "s3"},                 // p2's
		{"before": section},             // itself
		{"after": "nope"},               // none
		{"before": "s1", "after": "s2"}, // both
		{"before": 7},
	} {
		if _, err := editSet(s, 4, set); err == nil {
			t.Errorf("%v taken", set)
		}
	}
	if got := dump(t, s); got != before {
		t.Error("refusals changed something")
	}
	if _, err := editSet(s, 4, map[string]any{"before": "s2"}); err != nil {
		t.Fatalf("a section of its project: %v", err)
	}
	// the other approval's local section
	ctx := asBatch(apvB, "別")
	other, err := s.CreateSectionLocal(ctx, "p1", "別の", "", "", testNow)
	must(t, err)
	must(t, s.FinishBatch(ctx, apvB, [][]int{{1}}))
	sealed(t, s, apvB)
	if _, err := editSet(s, 4, map[string]any{"before": other}); err == nil {
		t.Error("another approval's local section taken as a position")
	}
}

// Project / tag fields: owner of another workspace, colors, names. Refusals change nothing,
// and an owner put back gives the fingerprint back.
func TestAttackEditProjectAndTag(t *testing.T) {
	s := fieldsStore(t)
	objectBatch(t, s)
	fp := shownNow(t, s)
	before := dump(t, s)
	for _, c := range []struct {
		seq int
		set map[string]any
	}{
		{1, map[string]any{"owner": "nobody"}},
		{1, map[string]any{"owner": 5}},
		{1, map[string]any{"name": strings.Repeat("あ", desk.MaxNameLen+1)}},
		{1, map[string]any{"name": ""}},
		{2, map[string]any{"color": "#ffffff"}},
		{2, map[string]any{"color": 5}},
	} {
		if _, err := editSet(s, c.seq, c.set); err == nil {
			t.Errorf("[%d] %v taken", c.seq, c.set)
		}
	}
	if got := dump(t, s); got != before {
		t.Error("refusals changed something")
	}
	if _, err := editSet(s, 1, map[string]any{"owner": "u1"}); err != nil {
		t.Fatal(err)
	}
	if shownNow(t, s) == fp {
		t.Error("fingerprint did not move")
	}
	if _, err := editSet(s, 1, nil, "owner"); err != nil {
		t.Fatal(err)
	}
	if shownNow(t, s) != fp {
		t.Error("fingerprint not back")
	}
	if got := dumpBack(dump(t, s)); got != dumpBack(before) {
		t.Errorf("put-back did not restore:\n%s", diffDump(dumpBack(before), got))
	}
}

// A project's dates are read as the write reads them (YYYY-MM-DD): "x" and 2026-02-30 are
// refused, and nothing changes.
func TestAttackEditProjectBadDate(t *testing.T) {
	for _, v := range []any{"x", "2026-02-30", "2026/12/31", "12-31", 20261231, true} {
		for _, k := range []string{"due_on", "start_on"} {
			s := fieldsStore(t) // (one taken must not hide the others)
			objectBatch(t, s)
			before := dump(t, s)
			if _, err := editSet(s, 1, map[string]any{k: v}); err == nil {
				t.Errorf("%s %v taken (the project shows %q)", k, v,
					cacheStr(t, s, "SELECT "+k+" FROM projects WHERE gid = 'p1'"))
			} else if got := dump(t, s); got != before {
				t.Errorf("%s %v refused but changed something", k, v)
			}
		}
	}
}

// Two entries of different kinds on the same project: editing one keeps the other's effect
// (a section created and renamed in one approval; a project updated in a later approval).
func TestAttackEditStackedSameThing(t *testing.T) {
	s := fieldsStore(t)
	ctx := asBatch(testApprovalID, "理由")
	sec, err := s.CreateSectionLocal(ctx, "p1", "新しい", "", "", testNow)
	must(t, err)
	must(t, s.RenameSectionLocal(ctx, sec, "改名", testNow))
	must(t, s.UpdateProjectLocal(ctx, "p1", map[string]any{"due_on": "2026-12-31"}, testNow))
	must(t, s.FinishBatch(ctx, testApprovalID, [][]int{{1}, {2}, {3}}))
	sealed(t, s, testApprovalID)
	// a later approval changes the same project's due date
	c2 := asBatch(apvB, "後")
	must(t, s.UpdateProjectLocal(c2, "p1", map[string]any{"start_on": "2026-12-01"}, testNow))
	must(t, s.FinishBatch(c2, apvB, [][]int{{1}}))
	sealed(t, s, apvB)
	if _, err := editSet(s, 3, map[string]any{"due_on": "2027-03-01"}); err != nil {
		t.Fatal(err)
	}
	if got := cacheStr(t, s, "SELECT due_on || '/' || start_on FROM projects WHERE gid = 'p1'"); got != "2027-03-01/2026-12-01" {
		t.Errorf("project = %q (the later approval's start lost?)", got)
	}
	if _, err := editSet(s, 1, map[string]any{"name": "作り直し"}); err != nil {
		t.Fatalf("[1]: %v", err)
	}
	if got := cacheStr(t, s, "SELECT name FROM sections WHERE gid = ?", sec); got != "改名" {
		t.Errorf("section = %q, the rename [2] was lost", got)
	}
	if _, err := editSet(s, 2, map[string]any{"name": "再改名"}); err != nil {
		t.Fatalf("[2]: %v", err)
	}
	if got := cacheStr(t, s, "SELECT name FROM sections WHERE gid = ?", sec); got != "再改名" {
		t.Errorf("section = %q", got)
	}
	// the due date put back: the later start stays
	if _, err := editSet(s, 3, nil, "due_on"); err == nil {
		// (with nothing left it must be refused; the approval stays)
		t.Log("due_on removed")
	}
	if got := cacheStr(t, s, "SELECT start_on FROM projects WHERE gid = 'p1'"); got != "2026-12-01" {
		t.Errorf("start = %q", got)
	}
}

// GitHub: title and body limits, forged markers.
func TestAttackEditGitHubSendLimits(t *testing.T) {
	st := ghEditStore(t)
	g := deskTaskToSend(t, st)
	_, err := st.QueueGitHubSend(asQueue(apvA, "send_to_github"), readmodel.GitHubSend{TaskGID: g, Project: "gh:PVT_1",
		Repo: "amasok/asagao", Viewer: "U_1", By: desk.ByTUI,
		Build: func(root readmodel.DeskTaskRow, _ []readmodel.DeskSubtask, marker string) (string, string, error) {
			body, err := outbox.GitHubBody(root.NotesMD, nil, "", marker)
			return root.Name, body, err
		}}, testNow)
	must(t, err)
	sealed(t, st, apvA)
	op := approvalOpsOf(t, st, apvA)[0]
	marker := outbox.FieldStr(op, "marker")
	seq := op.ApprovalSeq
	fp := func() string {
		f, err := st.ApprovalFingerprint(tuiCtx(), apvA, nil)
		must(t, err)
		return f
	}
	snap := func() string {
		return cacheStr(t, st, "SELECT payload FROM outbox WHERE approval_id = ?", apvA) + "|" +
			cacheStr(t, st, "SELECT title || '/' || repo FROM gh_project_items WHERE id = ?", op.TaskGID)
	}
	f0, s0 := fp(), snap()
	for name, set := range map[string]map[string]any{
		"title long":     {"title": strings.Repeat("あ", outbox.MaxGitHubTitle+1)},
		"title newline":  {"title": "a\nb"},
		"title empty":    {"title": " "},
		"title control":  {"title": "a\x00b"},
		"title number":   {"title": 5},
		"body huge":      {"body": strings.Repeat("あ", outbox.MaxGitHubBody)},
		"repo traversal": {"repo": "../etc/passwd"},
		"repo three":     {"repo": "amasok/asagao/x"},
		"repo other":     {"repo": "evil/asagao"},
		"repo number":    {"repo": 5},
		"marker forged":  {"marker": "abcdefghijklmnopqrstuv"},
		"item":           {"item": "gh:other"},
	} {
		if _, err := editApv(st, apvA, seq, set); err == nil {
			t.Errorf("%s taken", name)
		}
	}
	if fp() != f0 || snap() != s0 {
		t.Errorf("refusals changed something:\n%s\n%s", s0, snap())
	}
	// at the limit
	if _, err := editApv(st, apvA, seq, map[string]any{"title": strings.Repeat("あ", outbox.MaxGitHubTitle)}); err != nil {
		t.Errorf("title at the limit: %v", err)
	}
	// forged markers: several, in the middle, a different one, an unterminated one
	other := outbox.GitHubMarker("zzzzzzzzzzzzzzzzzzzzzz")
	for _, body := range []string{
		other + "\n本文\n" + other,
		"前\n" + other + "\n後",
		"前\n<!-- asagao:send:",
		"前\n" + marker + "\n中\n" + marker,
		"<!--asagao:send:" + marker[len("<!-- asagao:send:"):],
	} {
		if _, err := editApv(st, apvA, seq, map[string]any{"body": body}); err != nil {
			continue // refusing is fine
		}
		got := outbox.FieldStr(approvalOpsOf(t, st, apvA)[0], "body")
		if !outbox.HasGitHubMarker(got, marker) || strings.Count(got, "<!-- asagao:send:") != 1 {
			t.Errorf("body %q -> %q", body, got)
		}
	}
	// an empty body is the marker only; it is valid
	if _, err := editApv(st, apvA, seq, map[string]any{"body": ""}); err != nil {
		t.Errorf("empty body: %v", err)
	}
	if got := outbox.FieldStr(approvalOpsOf(t, st, apvA)[0], "body"); !outbox.HasGitHubMarker(got, marker) {
		t.Errorf("empty body lost the marker: %q", got)
	}
	// the body just under the limit goes; its last character the marker's
	room := outbox.MaxGitHubBody - len([]rune(outbox.GitHubMarker(marker))) - 2
	if _, err := editApv(st, apvA, seq, map[string]any{"body": strings.Repeat("a", room)}); err != nil {
		t.Errorf("body at the limit: %v", err)
	}
	if _, err := editApv(st, apvA, seq, map[string]any{"body": strings.Repeat("a", room+1)}); err == nil {
		t.Error("body one over the limit taken")
	}
}

// A GitHub entry of a login that is gone, or none: refused, nothing changes.
func TestAttackEditGitHubLogin(t *testing.T) {
	st := ghEditStore(t)
	queueGitHubAs(t, st, apvA, statusWrite("O_b"))
	f0, err := st.ApprovalFingerprint(tuiCtx(), apvA, nil)
	must(t, err)
	s0 := cacheStr(t, st, "SELECT payload FROM outbox WHERE approval_id = ?", apvA)
	i0 := itemOption(t, st, "gh:PVTI_1")
	for _, q := range []string{"UPDATE gh_state SET value = 'U_2' WHERE key = 'viewer_id'", "DELETE FROM gh_state WHERE key = 'viewer_id'"} {
		_, err := st.db.Exec(q)
		must(t, err)
		if _, err := editApv(st, apvA, 1, map[string]any{"value": "O_c"}); err == nil {
			t.Errorf("changed with %s", q)
		}
		if _, err := editApv(st, apvA, 1, map[string]any{"value": nil}); err == nil {
			t.Errorf("cleared with %s", q)
		}
	}
	_, err = st.db.Exec("INSERT OR REPLACE INTO gh_state(key, value) VALUES('viewer_id', 'U_1')")
	must(t, err)
	f1, err := st.ApprovalFingerprint(tuiCtx(), apvA, nil)
	must(t, err)
	if f1 != f0 || cacheStr(t, st, "SELECT payload FROM outbox WHERE approval_id = ?", apvA) != s0 || itemOption(t, st, "gh:PVTI_1") != i0 {
		t.Error("refusals changed something")
	}
}

// A GitHub field's value: another project's / type's option, wrong types, null clears and is
// put back; the item and the fingerprint follow.
func TestAttackEditGitHubValue(t *testing.T) {
	st := ghEditStore(t)
	queueGitHubAs(t, st, apvA, statusWrite("O_b"))
	// (the queued display "x" is the test's; an edit writes the option's name)
	_, err := editApv(st, apvA, 1, map[string]any{"value": "O_c"})
	must(t, err)
	_, err = editApv(st, apvA, 1, map[string]any{"value": "O_b"})
	must(t, err)
	f0, err := st.ApprovalFingerprint(tuiCtx(), apvA, nil)
	must(t, err)
	for _, v := range []any{"", 5, true, []any{"O_a"}, map[string]any{"a": 1}, "o_a", " O_a"} {
		if _, err := editApv(st, apvA, 1, map[string]any{"value": v}); err == nil {
			t.Errorf("value %v taken", v)
		}
	}
	if got := itemOption(t, st, "gh:PVTI_1"); got != "O_b" {
		t.Errorf("item = %q", got)
	}
	if _, err := editApv(st, apvA, 1, map[string]any{"value": nil}); err != nil {
		t.Fatalf("clear: %v", err)
	}
	if got := itemOption(t, st, "gh:PVTI_1"); got != "" {
		t.Errorf("cleared item = %q", got)
	}
	if _, err := editApv(st, apvA, 1, map[string]any{"value": "O_b"}); err != nil {
		t.Fatal(err)
	}
	f1, err := st.ApprovalFingerprint(tuiCtx(), apvA, nil)
	must(t, err)
	if f1 != f0 {
		t.Error("fingerprint not back after the same value")
	}
	if got := itemOption(t, st, "gh:PVTI_1"); got != "O_b" {
		t.Errorf("item = %q", got)
	}
	// a field not in the definition / another type
	_, err = st.db.Exec(`UPDATE outbox SET payload = json_set(payload, '$.type', 'number', '$.value', 3) WHERE approval_id = ?`, apvA)
	must(t, err)
	if _, err := editApv(st, apvA, 1, map[string]any{"value": 4}); err == nil {
		t.Error("a value whose type is not the definition's taken")
	}
}

// A My Tasks move: a section that does not exist or of another workspace.
func TestAttackEditMySection(t *testing.T) {
	s := fieldsStore(t)
	for _, q := range []string{
		"INSERT INTO my_task_sections(gid, workspace_gid, name, position) VALUES('m1', 'w1', '今日', 0), ('m2', 'w1', '後で', 1), ('mx', 'w2', '外', 0)",
		"UPDATE tasks SET assignee_section_gid = 'm1', assignee_gid = 'me' WHERE gid = 't1'",
	} {
		_, err := s.db.Exec(q)
		must(t, err)
	}
	must(t, s.SetSyncState(tuiCtx(), keyMeGID, "me"))
	ctx := asBatch(testApprovalID, "理由")
	must(t, s.MoveMySectionLocal(ctx, "t1", "m2", testNow))
	must(t, s.FinishBatch(ctx, testApprovalID, [][]int{{1}}))
	sealed(t, s, testApprovalID)
	fp := shownNow(t, s)
	before := dump(t, s)
	for _, v := range []any{"mx", "nope", "", 5, nil} {
		if _, err := editSet(s, 1, map[string]any{"section": v}); err == nil {
			t.Errorf("section %v taken", v)
		}
	}
	if got := dump(t, s); got != before {
		t.Error("refusals changed something")
	}
	if _, err := editSet(s, 1, map[string]any{"section": "m1"}); err != nil {
		t.Fatal(err)
	}
	if got := cacheStr(t, s, "SELECT assignee_section_gid FROM tasks WHERE gid = 't1'"); got != "m1" {
		t.Errorf("section = %q", got)
	}
	if _, err := editSet(s, 1, map[string]any{"section": "m2"}); err != nil {
		t.Fatal(err)
	}
	if shownNow(t, s) != fp {
		t.Error("fingerprint not back")
	}
	if got := dumpBack(dump(t, s)); got != dumpBack(before) {
		t.Errorf("put-back did not restore:\n%s", diffDump(dumpBack(before), got))
	}
}
