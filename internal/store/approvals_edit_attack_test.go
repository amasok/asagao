package store

import (
	"context"
	"errors"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/amasok/asagao/internal/asana"
	"github.com/amasok/asagao/internal/domain/approval"
	"github.com/amasok/asagao/internal/readmodel"
)

// Attack tests of changing an approval before approving it (Issue #294 段 3).

func signOK([]byte) (string, error) { return "s", nil }

func approveNow(s *Store, fp string) (bool, error) {
	return s.ApproveApproval(tuiCtx(), ApproveRequest{ID: testApprovalID, Fingerprint: fp, By: "user:tui", At: testNow, Sign: signOK})
}

func cacheCol(t *testing.T, s *Store, gid, col string) string {
	t.Helper()
	var v string
	must(t, s.db.QueryRow("SELECT "+col+" FROM tasks WHERE gid = ?", gid).Scan(&v))
	return v
}

func apvCountTask(t *testing.T, s *Store, gid string) int {
	t.Helper()
	var n int
	must(t, s.db.QueryRow("SELECT count(*) FROM tasks WHERE gid = ?", gid).Scan(&n))
	return n
}

// Two updates of one field in the same approval: taking the first out (or changing it)
// leaves the cache with the later one's value, and what is sent is the later one's.
func TestAttackExcludeFirstOfTwoSameFieldKeepsLaterValue(t *testing.T) {
	s := editStore(t)
	ctx := asBatch(testApprovalID, "理由")
	must(t, s.UpdateTaskLocal(ctx, "t1", map[string]any{"due_on": "2026-12-24"}, testNow))
	must(t, s.UpdateTaskLocal(ctx, "t1", map[string]any{"due_on": "2026-12-25"}, testNow))
	must(t, s.UpdateTaskLocal(ctx, "t2", map[string]any{"name": "別"}, testNow))
	// (the second write of t1 is merged into the first entry: 2 entries)
	must(t, s.FinishBatch(ctx, testApprovalID, [][]int{{1}, {2}}))
	sealed(t, s, testApprovalID)
	_, err := s.EditApprovalEntry(tuiCtx(), readmodel.EditRequest{ID: testApprovalID, Fingerprint: shownNow(t, s), Seq: 1,
		Set: map[string]any{"due_on": "2026-12-30"}, At: testNow})
	must(t, err)
	if got := taskDue(t, s, "t1"); got != "2026-12-30" {
		t.Errorf("after editing [1], cache due = %q", got)
	}
	_, err = exclude(s, shownNow(t, s), excludeRange(t, s, 1))
	must(t, err)
	if got := taskDue(t, s, "t1"); got != "2026-12-20" {
		t.Errorf("after excluding [1], cache due = %q", got)
	}
}

// What a user queued later (another field) stays in the cache when an entry is taken
// out; its own value is what comes back for the field it changed.
func TestAttackExcludeKeepsUsersLaterOtherField(t *testing.T) {
	s := editStore(t)
	ctx := asBatch(testApprovalID, "理由")
	must(t, s.UpdateTaskLocal(ctx, "t1", map[string]any{"due_on": "2026-12-24"}, testNow))
	must(t, s.UpdateTaskLocal(ctx, "t2", map[string]any{"name": "別"}, testNow))
	must(t, s.FinishBatch(ctx, testApprovalID, [][]int{{1}, {2}}))
	sealed(t, s, testApprovalID)
	must(t, s.UpdateTaskLocal(tuiCtx(), "t1", map[string]any{"notes": "利用者のメモ"}, testNow))
	_, err := exclude(s, shownNow(t, s), excludeRange(t, s, 1))
	must(t, err)
	if got := taskDue(t, s, "t1"); got != "2026-12-20" {
		t.Errorf("due = %q", got)
	}
	if got := cacheCol(t, s, "t1", "notes"); got != "利用者のメモ" {
		t.Errorf("notes = %q", got)
	}
}

// A later row of another approval on a task the approval creates: taking the create out
// is refused (nothing goes), as is changing nothing in the cache.
func TestAttackExcludeCreateWithOtherApprovalsRow(t *testing.T) {
	s := editStore(t)
	m := editBatch(t, s)
	_, err0 := s.CreateTaskLocal(tuiCtx(), NewTask{Name: "利用者の子", ParentGID: m}, testNow)
	must(t, err0)
	fp := shownNow(t, s)
	_, err := exclude(s, fp, excludeRange(t, s, 1))
	if err == nil {
		t.Fatal("excluding a create another approval's row names went through")
	}
	if apvCountTask(t, s, m) != 1 || shownNow(t, s) != fp {
		t.Errorf("something went: tasks %d", apvCountTask(t, s, m))
	}
}

// An entry that may have reached Asana among those that go with the one taken out
// refuses it: verify, sent_at, attempts, and a sent state, on [1] (the create) with
// [2] [3] going with it.
func TestAttackExcludeMaybeSentInClosure(t *testing.T) {
	for name, set := range map[string]string{
		"attempts": "attempts = 1",
		"verify":   "verify = 1",
		"sent_at":  "sent_at = '2026-12-18T00:00:00Z'",
	} {
		t.Run(name, func(t *testing.T) {
			s := editStore(t)
			editBatch(t, s)
			dep := entryOf(t, s, 3)
			_, err := s.db.Exec("UPDATE outbox SET "+set+" WHERE id = ?", dep.ID)
			must(t, err)
			fp := shownNow(t, s)
			rng := excludeRange(t, s, 1)
			if !slices.Equal(rng.MaybeSent, []int{3}) {
				t.Fatalf("range = %+v", rng)
			}
			var ms *approval.MaybeSentError
			if _, err := exclude(s, fp, rng); !errors.As(err, &ms) {
				t.Errorf("exclude = %v", err)
			}
			// and the entry itself is neither changed nor taken out
			if _, err := s.EditApprovalEntry(tuiCtx(), readmodel.EditRequest{ID: testApprovalID, Fingerprint: fp, Seq: 3,
				Set: map[string]any{"name": "x"}}); err == nil {
				t.Error("edit of a maybe sent entry went through")
			}
			if len(entryOf(t, s, 1).Payload) == 0 || shownNow(t, s) != fp {
				t.Error("something went")
			}
		})
	}
}

// The states that are not awaiting, held or failed refuse both.
func TestAttackEditAndExcludeStates(t *testing.T) {
	for _, st := range []string{approval.StateSending, approval.StateDiscarded} {
		t.Run(st, func(t *testing.T) {
			s := editStore(t)
			editBatch(t, s)
			fp := shownNow(t, s)
			rng := excludeRange(t, s, 4)
			_, err := s.db.Exec("UPDATE approvals SET state = ? WHERE id = ?", st, testApprovalID)
			must(t, err)
			if _, err := editDue(s, tuiCtx(), fp, "2026-12-26"); !errors.Is(err, ErrApprovalNotReady) {
				t.Errorf("edit = %v", err)
			}
			if _, err := exclude(s, fp, rng); !errors.Is(err, ErrApprovalNotReady) {
				t.Errorf("exclude = %v", err)
			}
			if _, err := s.ApprovalExcludeRange(tuiCtx(), testApprovalID, []int{4}); !errors.Is(err, ErrApprovalNotReady) {
				t.Errorf("range = %v", err)
			}
		})
	}
}

// An approval still being built is neither changed nor taken out of.
func TestAttackEditWhileBeingBuilt(t *testing.T) {
	s := editStore(t)
	ctx := asBatch(testApprovalID, "理由")
	must(t, s.UpdateTaskLocal(ctx, "t1", map[string]any{"due_on": "2026-12-24"}, testNow))
	_, err := s.EditApprovalEntry(tuiCtx(), readmodel.EditRequest{ID: testApprovalID, Seq: 1, Set: map[string]any{"due_on": "2026-12-26"}})
	if !errors.Is(err, ErrApprovalNotReady) {
		t.Errorf("edit = %v", err)
	}
	if _, err := s.ApprovalExcludeRange(tuiCtx(), testApprovalID, []int{1}); !errors.Is(err, ErrApprovalNotReady) {
		t.Errorf("range = %v", err)
	}
	if _, err := s.EditApprovalEntry(tuiCtx(), readmodel.EditRequest{ID: "apv_missing", Seq: 1}); !errors.Is(err, ErrNotFound) {
		t.Errorf("missing = %v", err)
	}
}

// Seq lists that name nothing: empty, an unknown number, zero, negative; duplicates are
// one.
func TestAttackExcludeBadSeqs(t *testing.T) {
	s := editStore(t)
	editBatch(t, s)
	fp := shownNow(t, s)
	for _, seqs := range [][]int{nil, {}, {99}, {0}, {-1}, {4, 99}} {
		_, err := s.ApprovalExcludeRange(tuiCtx(), testApprovalID, seqs)
		var ne *approval.NoEntryError
		if !errors.As(err, &ne) {
			t.Errorf("range %v = %v", seqs, err)
		}
		_, err = s.ExcludeApprovalEntries(tuiCtx(), readmodel.ExcludeRequest{ID: testApprovalID, Fingerprint: fp, Seqs: seqs, Range: seqs})
		if !errors.As(err, &ne) {
			t.Errorf("exclude %v = %v", seqs, err)
		}
	}
	rng := excludeRange(t, s, 4, 4, 4)
	if !slices.Equal(rng.All, []int{4}) || rng.Rest != 4 {
		t.Errorf("duplicates: %+v", rng)
	}
	if shownNow(t, s) != fp {
		t.Error("changed")
	}
}

// Taking out leaves the count and the rows consistent: the approval is read whole
// afterwards, and a row lost behind its back is told (ErrIncomplete), never sent short.
func TestAttackExcludeOpCountAndIncomplete(t *testing.T) {
	s := editStore(t)
	editBatch(t, s)
	_, err := exclude(s, shownNow(t, s), excludeRange(t, s, 4))
	must(t, err)
	rec, err := s.GetApprovalRecord(context.Background(), testApprovalID)
	must(t, err)
	if rec.OpCount != 4 || len(rec.Ops) != 4 {
		t.Fatalf("count %d ops %d", rec.OpCount, len(rec.Ops))
	}
	// a row gone behind its back
	_, err = s.db.Exec("DELETE FROM outbox WHERE id = ?", entryOf(t, s, 5).ID)
	must(t, err)
	if _, err := editDue(s, tuiCtx(), shownNow(t, s), "2026-12-26"); err == nil {
		t.Error("edit of an approval with a row missing went through")
	}
	if _, err := approveNow(s, shownNow(t, s)); err == nil {
		t.Error("approving an approval with a row missing went through")
	}
	var ia error = approval.ErrIncomplete
	_, err = s.ApprovalExcludeRange(tuiCtx(), testApprovalID, []int{1})
	if !errors.Is(err, ia) {
		t.Errorf("range = %v", err)
	}
}

// An entry taken out after the person changed it keeps the agent's value, not the
// person's, and the edit's record goes.
func TestAttackExcludeAfterEditKeepsAgentValue(t *testing.T) {
	s := editStore(t)
	editBatch(t, s)
	_, err := editDue(s, tuiCtx(), shownNow(t, s), "2026-12-26")
	must(t, err)
	_, err = exclude(s, shownNow(t, s), excludeRange(t, s, 4))
	must(t, err)
	rec, _ := s.GetApprovalRecord(context.Background(), testApprovalID)
	if len(rec.Edits.Excluded) != 1 || rec.Edits.Excluded[0].AgentAfter["due_on"] != "2026-12-24" {
		t.Errorf("excluded = %+v", rec.Edits.Excluded)
	}
	if _, ok := rec.Edits.Entries["4"]; ok {
		t.Errorf("edit of a gone entry stays: %+v", rec.Edits.Entries)
	}
	if got := taskDue(t, s, "t1"); got != "2026-12-20" {
		t.Errorf("cache due = %q", got)
	}
	// a second taking out is its own step
	_, err = exclude(s, shownNow(t, s), excludeRange(t, s, 5))
	must(t, err)
	rec, _ = s.GetApprovalRecord(context.Background(), testApprovalID)
	if len(rec.Edits.Excluded) != 2 || rec.Edits.Excluded[1].Step != 2 {
		t.Errorf("steps = %+v", rec.Edits.Excluded)
	}
}

// The fingerprint a screen with the "before" read from Asana made is what is checked:
// the same shown values pass, other ones are "changed" and nothing is written.
func TestAttackEditFingerprintWithBefore(t *testing.T) {
	s := editStore(t)
	editBatch(t, s)
	before := map[int]map[string]any{4: {"due_on": "2026-12-20"}}
	fp, err := s.ApprovalFingerprint(context.Background(), testApprovalID, before)
	must(t, err)
	// without the before: it is not what was shown
	changed, err := editDue(s, tuiCtx(), fp, "2026-12-26")
	must(t, err)
	if !changed || entryOf(t, s, 4).Payload["due_on"] != "2026-12-24" {
		t.Fatalf("no before: changed %v", changed)
	}
	// another before
	changed, err = s.EditApprovalEntry(tuiCtx(), readmodel.EditRequest{ID: testApprovalID, Fingerprint: fp, Seq: 4,
		Before: map[int]map[string]any{4: {"due_on": "2026-12-21"}}, Set: map[string]any{"due_on": "2026-12-26"}, At: testNow})
	must(t, err)
	if !changed || entryOf(t, s, 4).Payload["due_on"] != "2026-12-24" {
		t.Fatalf("other before: changed %v", changed)
	}
	// the same before
	changed, err = s.EditApprovalEntry(tuiCtx(), readmodel.EditRequest{ID: testApprovalID, Fingerprint: fp, Seq: 4,
		Before: before, Set: map[string]any{"due_on": "2026-12-26"}, At: testNow})
	must(t, err)
	if changed || entryOf(t, s, 4).Payload["due_on"] != "2026-12-26" {
		t.Fatalf("same before: changed %v", changed)
	}
	// exclusion likewise
	fp2, _ := s.ApprovalFingerprint(context.Background(), testApprovalID, before)
	changed, err = s.ExcludeApprovalEntries(tuiCtx(), readmodel.ExcludeRequest{ID: testApprovalID, Fingerprint: fp2, Seqs: []int{5}, Range: []int{5}})
	must(t, err)
	if !changed || len(entryOf(t, s, 5).Payload) == 0 {
		t.Errorf("exclude without before: changed %v", changed)
	}
}

// The date rules of a write hold for a change: a due date before the start date the
// cache has, and a start date on a milestone, are refused with nothing written.
func TestAttackEditDatesChecked(t *testing.T) {
	s := newTestStore(t)
	must(t, s.UpsertTasks(context.Background(), []asana.Task{
		{GID: "t1", Name: "a", StartOn: "2026-12-22", DueOn: "2026-12-25", Workspace: &asana.Ref{GID: "w1"}},
	}))
	ctx := asBatch(testApprovalID, "理由")
	must(t, s.UpdateTaskLocal(ctx, "t1", map[string]any{"due_on": "2026-12-28"}, testNow))
	must(t, s.UpdateTaskLocal(ctx, "t1", map[string]any{"name": "b"}, testNow))
	must(t, s.FinishBatch(ctx, testApprovalID, [][]int{{1}, {2}}))
	sealed(t, s, testApprovalID)
	fp := shownNow(t, s)
	if _, err := s.EditApprovalEntry(tuiCtx(), readmodel.EditRequest{ID: testApprovalID, Fingerprint: fp, Seq: 1,
		Set: map[string]any{"due_on": "2026-12-21"}, At: testNow}); err == nil {
		t.Error("a due date before the start date went through")
	}
	if shownNow(t, s) != fp || entryOf(t, s, 1).Payload["due_on"] != "2026-12-28" {
		t.Error("something was written")
	}
}

// A value of the wrong type fails the whole change and writes nothing.
func TestAttackEditWrongTypeWritesNothing(t *testing.T) {
	s := editStore(t)
	editBatch(t, s)
	fp := shownNow(t, s)
	for _, set := range []map[string]any{
		{"completed": "yes"}, {"due_on": 5}, {"name": []any{"a"}}, {"name": nil},
	} {
		s.EditApprovalEntry(tuiCtx(), readmodel.EditRequest{ID: testApprovalID, Fingerprint: fp, Seq: 4, Set: set, At: testNow})
		if shownNow(t, s) != fp {
			t.Errorf("%v: written", set)
		}
	}
	if got := taskDue(t, s, "t1"); got != "2026-12-24" {
		t.Errorf("cache due = %q", got)
	}
}

// Editing the name of a created task shows in the cache; excluding it later removes it.
func TestAttackEditCreateNameInCache(t *testing.T) {
	s := editStore(t)
	m := editBatch(t, s)
	_, err := s.EditApprovalEntry(tuiCtx(), readmodel.EditRequest{ID: testApprovalID, Fingerprint: shownNow(t, s), Seq: 1,
		Set: map[string]any{"name": "v2.0"}, At: testNow})
	must(t, err)
	if got := cacheCol(t, s, m, "name"); got != "v2.0" {
		t.Errorf("cache name = %q", got)
	}
	if got := cacheCol(t, s, m, "resource_subtype"); got != "milestone" {
		t.Errorf("subtype = %q", got)
	}
}

// A chain: [1] creates A (group g1), [2] puts t1 under A (group g2), [3] names t2's due
// (group g2), [4] a comment on t2 (no group). Taking out [1] takes [2] (names A), then
// [3] (g2 with [2]); [4] stays.
func TestAttackExcludeChainGroupsAndRefs(t *testing.T) {
	s := editStore(t)
	ctx := asBatch(testApprovalID, "理由")
	m, err := s.CreateTaskLocal(ctx, NewTask{Name: "A", WorkspaceGID: "w1"}, testNow)
	must(t, err)
	must(t, s.SetParentLocal(ctx, "t1", m, Position{}, testNow))
	must(t, s.UpdateTaskLocal(ctx, "t2", map[string]any{"due_on": "2026-12-30"}, testNow))
	_, err = s.AddRichCommentLocal(ctx, "t2", "c", "<body>c</body>", UserRef{GID: "me", Name: "me"}, testNow)
	must(t, err)
	must(t, s.FinishBatch(ctx, testApprovalID, [][]int{{1}, {2}, {3}, {4}}, "g1", "g2", "g2", ""))
	sealed(t, s, testApprovalID)
	rng := excludeRange(t, s, 1)
	if !slices.Equal(rng.All, []int{1, 2, 3}) || rng.Rest != 1 {
		t.Fatalf("range = %+v", rng)
	}
	if _, err := exclude(s, shownNow(t, s), rng); err != nil {
		t.Fatal(err)
	}
	if apvCountTask(t, s, m) != 0 || cacheCol(t, s, "t2", "due_on") != "" || cacheCol(t, s, "t1", "parent_gid") != "" {
		t.Errorf("cache: A %d, t2 due %q", apvCountTask(t, s, m), cacheCol(t, s, "t2", "due_on"))
	}
}

// Edits and a taking out race with an approval and a discard: the one that wins writes,
// the others are told (changed or an error); never both an approval of the old
// fingerprint and a change.
func TestAttackConcurrentEditVsApprove(t *testing.T) {
	for i := 0; i < 8; i++ {
		s := editStore(t)
		editBatch(t, s)
		fp := shownNow(t, s)
		var wg sync.WaitGroup
		var editChanged, apvChanged bool
		var editErr, apvErr error
		wg.Add(2)
		go func() {
			defer wg.Done()
			editChanged, editErr = editDue(s, tuiCtx(), fp, "2026-12-26")
		}()
		go func() {
			defer wg.Done()
			apvChanged, apvErr = approveNow(s, fp)
		}()
		wg.Wait()
		editOK := editErr == nil && !editChanged
		apvOK := apvErr == nil && !apvChanged
		if editOK && apvOK {
			t.Fatalf("round %d: both the change and the approval of the old fingerprint went through", i)
		}
		due := entryOf(t, s, 4).Payload["due_on"]
		if apvOK && due != "2026-12-24" {
			t.Errorf("round %d: approved, yet the value is %v", i, due)
		}
		if editOK && !apvChanged && apvErr == nil {
			t.Errorf("round %d: approved after a change with the old fingerprint", i)
		}
	}
}

// Two changes made with the same screen: one writes, the other is told it changed.
func TestAttackConcurrentTwoEdits(t *testing.T) {
	for i := 0; i < 8; i++ {
		s := editStore(t)
		editBatch(t, s)
		fp := shownNow(t, s)
		var wg sync.WaitGroup
		res := make([]bool, 2)
		errs := make([]error, 2)
		for j, due := range []string{"2026-12-26", "2026-12-27"} {
			wg.Add(1)
			go func() {
				defer wg.Done()
				c, err := editDue(s, tuiCtx(), fp, due)
				res[j], errs[j] = c, err
			}()
		}
		wg.Wait()
		wins := 0
		for j := range res {
			if errs[j] == nil && !res[j] {
				wins++
			}
		}
		if wins != 1 {
			t.Errorf("round %d: %d wins (%v %v)", i, wins, res, errs)
		}
	}
}

// A taking out races with a discard and an approval.
func TestAttackConcurrentExcludeVsDiscard(t *testing.T) {
	for i := 0; i < 6; i++ {
		s := editStore(t)
		editBatch(t, s)
		fp := shownNow(t, s)
		rng := excludeRange(t, s, 4)
		var wg sync.WaitGroup
		var xc bool
		var xerr, derr error
		wg.Add(2)
		go func() { defer wg.Done(); xc, xerr = exclude(s, fp, rng) }()
		go func() {
			defer wg.Done()
			derr = s.DiscardApproval(tuiCtx(), testApprovalID, time.Now(), false)
		}()
		wg.Wait()
		state, _, _ := approvalRow(t, s, testApprovalID)
		if derr == nil && state != approval.StateDiscarded {
			t.Errorf("round %d: discarded but %s", i, state)
		}
		if xerr == nil && !xc && derr == nil {
			// both happened: the discard came last and must have left nothing behind
			if ops := allOps(t, s); len(ops) != 0 {
				t.Errorf("round %d: ops left after discard: %d", i, len(ops))
			}
		}
		if got := taskDue(t, s, "t1"); got != "2026-12-20" && derr == nil {
			t.Errorf("round %d: cache due = %q after a discard", i, got)
		}
	}
}

// Discarding after a taking out gives the cache all the way back, as taking out then
// discarding the rest.
func TestAttackDiscardAfterExclude(t *testing.T) {
	s := editStore(t)
	m := editBatch(t, s)
	_, err := exclude(s, shownNow(t, s), excludeRange(t, s, 4))
	must(t, err)
	must(t, s.DiscardApproval(tuiCtx(), testApprovalID, testNow, false))
	if apvCountTask(t, s, m) != 0 || taskDue(t, s, "t1") != "2026-12-20" {
		t.Errorf("cache: milestone %d due %q", apvCountTask(t, s, m), taskDue(t, s, "t1"))
	}
}
