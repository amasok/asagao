package store

import (
	"testing"
)

// Attack tests of the fixes of stage 4b (Issue #294): a project's dates and a section's
// position (one of before / after; an insert needs one, a create may have none).

func posBatch(t *testing.T) (*Store, string) {
	t.Helper()
	s := fieldsStore(t)
	ctx := asBatch(testApprovalID, "理由")
	must(t, s.MoveSectionLocal(ctx, "s1", "", "s2", testNow))
	made, err := s.CreateSectionLocal(ctx, "p1", "作る", "", "s1", testNow)
	must(t, err)
	must(t, s.FinishBatch(ctx, testApprovalID, [][]int{{1}, {2}}))
	sealed(t, s, testApprovalID)
	return s, made
}

func secOrder(t *testing.T, s *Store) string {
	t.Helper()
	return cacheStr(t, s, "SELECT group_concat(gid) FROM (SELECT gid FROM sections WHERE project_gid = 'p1' ORDER BY position, gid)")
}

// An insert (a move) needs exactly one position: none, empty, both and wrong types are
// refused and change nothing; removing its only one is refused.
func TestAttackEditInsertSectionNeedsOne(t *testing.T) {
	s, _ := posBatch(t)
	before := dump(t, s)
	for _, set := range []map[string]any{
		{"after": ""},
		{"before": "", "after": ""},
		{"before": "s2", "after": "s1"}, // (s1 is itself; after is s2 already: both differ)
		{"before": "s1"},                // itself
		{"before": "s3"},                // p2's
		{"after": "nope"},               // none
		{"before": 5},                   // a number
		{"before": nil},                 // not a value
		{"before": "s2", "x": 1},        // not a field
	} {
		if _, err := editSet(s, 1, set); err == nil {
			t.Errorf("%v taken", set)
		}
	}
	for _, rm := range []string{"after", "before"} {
		if _, err := editSet(s, 1, nil, rm); err == nil {
			t.Errorf("removed %s of a move", rm)
		}
	}
	if got := dump(t, s); got != before {
		t.Errorf("refusals changed something:\n%s", diffDump(before, got))
	}
}

// A position switched from after to before and back: the other goes each time, the order
// of the cache follows, and back at the first the entry and the fingerprint are as first.
func TestAttackEditSectionPositionSwitchBack(t *testing.T) {
	s, made := posBatch(t)
	fp := shownNow(t, s)
	order0 := secOrder(t, s)
	before := dumpBack(dump(t, s))
	if _, err := editSet(s, 1, map[string]any{"before": "s2"}); err != nil {
		t.Fatal(err)
	}
	if op := entryOf(t, s, 1); op.Payload["after"] != nil || op.Payload["before"] != "s2" {
		t.Errorf("payload = %v", op.Payload)
	}
	if secOrder(t, s) == order0 {
		t.Error("the order did not follow")
	}
	if _, err := editSet(s, 1, map[string]any{"after": "s2"}); err != nil {
		t.Fatal(err)
	}
	if op := entryOf(t, s, 1); op.Payload["before"] != nil || op.Payload["after"] != "s2" {
		t.Errorf("payload = %v", op.Payload)
	}
	if got := secOrder(t, s); got != order0 {
		t.Errorf("order = %s, want %s", got, order0)
	}
	if shownNow(t, s) != fp {
		t.Error("fingerprint not back")
	}
	if got := dumpBack(dump(t, s)); got != before {
		t.Errorf("not as first:\n%s", diffDump(before, got))
	}
	// the create after s1 is still after s1, whichever way [1] went
	if _, err := editSet(s, 1, map[string]any{"before": "s2"}); err != nil {
		t.Fatal(err)
	}
	if got := cacheStr(t, s, "SELECT count(*) FROM sections WHERE gid = ?", made); got != "1" {
		t.Errorf("the created section: %s", got)
	}
}

// A create's position: both set is refused; one set puts the other away; emptied (or
// removed) goes at the end, and the one before is set back by setting it again.
func TestAttackEditCreateSectionPosition(t *testing.T) {
	s, made := posBatch(t)
	before := dump(t, s)
	for _, set := range []map[string]any{
		{"before": "s2", "after": "s2"}, // (the create is after s1: both differ from it)
		{"before": "s3"},
		{"after": made}, // itself
		{"before": 3},
	} {
		if _, err := editSet(s, 2, set); err == nil {
			t.Errorf("%v taken", set)
		}
	}
	if got := dump(t, s); got != before {
		t.Errorf("refusals changed something:\n%s", diffDump(before, got))
	}
	for _, set := range []map[string]any{{"after": ""}, {"before": "", "after": ""}} {
		if _, err := editSet(s, 2, set); err != nil {
			t.Errorf("%v: %v", set, err)
			continue
		}
		if op := entryOf(t, s, 2); op.Payload["before"] != nil || op.Payload["after"] != nil {
			t.Errorf("%v: payload = %v", set, op.Payload)
		}
		if last := cacheStr(t, s, "SELECT gid FROM sections WHERE project_gid = 'p1' ORDER BY position DESC LIMIT 1"); last != made {
			t.Errorf("%v: last = %q", set, last)
		}
		if _, err := editSet(s, 2, map[string]any{"after": "s1"}); err != nil {
			t.Fatal(err)
		}
		if op := entryOf(t, s, 2); op.Payload["after"] != "s1" || op.Payload["before"] != nil {
			t.Errorf("%v: set again: payload = %v", set, op.Payload)
		}
	}
	// the position that is not there cannot be removed, and nothing changes
	if _, err := editSet(s, 2, nil, "before"); err == nil {
		t.Error("an absent position removed")
	}
	if op := entryOf(t, s, 2); op.Payload["after"] != "s1" {
		t.Errorf("payload = %v", op.Payload)
	}
}

// A project's dates: start after due refused (either one changed, the other the cache's or
// another entry's); a date cleared with "" goes; the one removed is not what the other is
// checked with; nothing changes on a refusal.
func TestAttackEditProjectDates(t *testing.T) {
	s := fieldsStore(t)
	ctx := asBatch(testApprovalID, "理由")
	must(t, s.UpdateProjectLocal(ctx, "p1", map[string]any{"start_on": "2026-12-10", "due_on": "2026-12-31"}, testNow))
	must(t, s.FinishBatch(ctx, testApprovalID, [][]int{{1}}))
	sealed(t, s, testApprovalID)
	before := dump(t, s)
	for _, set := range []map[string]any{
		{"start_on": "2027-01-01"},
		{"due_on": "2026-12-09"},
		{"start_on": "2026-12-20", "due_on": "2026-12-19"},
		{"start_on": "2026-12-32"},
		{"due_on": " 2026-12-31"},
		{"due_on": "2026-12-31T00:00:00Z"},
		{"start_on": 20261210},
		{"due_on": true},
	} {
		if _, err := editSet(s, 1, set); err == nil {
			t.Errorf("%v taken", set)
		}
	}
	if _, err := editSet(s, 1, map[string]any{"due_on": "2026-12-01"}, "start_on"); err != nil {
		t.Errorf("start removed, due before it: %v", err)
	}
	if _, err := editSet(s, 1, map[string]any{"start_on": ""}); err != nil {
		t.Errorf("start cleared: %v", err)
	}
	s2 := fieldsStore(t)
	must(t, s2.UpdateProjectLocal(asBatch(testApprovalID, "理由"), "p1", map[string]any{"start_on": "2026-12-10", "due_on": "2026-12-31"}, testNow))
	must(t, s2.FinishBatch(asBatch(testApprovalID, "理由"), testApprovalID, [][]int{{1}}))
	sealed(t, s2, testApprovalID)
	s2before := dump(t, s2)
	if _, err := editSet(s2, 1, map[string]any{"start_on": "2027-01-01"}); err == nil {
		t.Error("start after due taken")
	}
	if got := dump(t, s2); got != s2before {
		t.Errorf("a refusal changed something:\n%s", diffDump(s2before, got))
	}
	_ = before
}

// A project's date changed over another approval's entry (queued later, same project):
// the check reads the cache as that entry left it, and the later entry stays shown.
func TestAttackEditProjectDateAgainstLaterApproval(t *testing.T) {
	s := fieldsStore(t)
	ctx := asBatch(testApprovalID, "理由")
	must(t, s.UpdateProjectLocal(ctx, "p1", map[string]any{"due_on": "2026-12-31"}, testNow))
	must(t, s.FinishBatch(ctx, testApprovalID, [][]int{{1}}))
	sealed(t, s, testApprovalID)
	c2 := asBatch(apvB, "後")
	must(t, s.UpdateProjectLocal(c2, "p1", map[string]any{"start_on": "2026-12-20"}, testNow))
	must(t, s.FinishBatch(c2, apvB, [][]int{{1}}))
	sealed(t, s, apvB)
	// the later approval's start is in the cache: a due before it is refused
	if _, err := editSet(s, 1, map[string]any{"due_on": "2026-12-15"}); err == nil {
		t.Error("a due date before the later start taken")
	}
	if _, err := editSet(s, 1, map[string]any{"due_on": "2027-01-15"}); err != nil {
		t.Fatal(err)
	}
	if got := cacheStr(t, s, "SELECT start_on || '/' || due_on FROM projects WHERE gid = 'p1'"); got != "2026-12-20/2027-01-15" {
		t.Errorf("project = %q", got)
	}
}
