package store

import (
	"context"
	"errors"
	"reflect"
	"slices"
	"testing"

	"github.com/amasok/asagao/internal/asana"
	"github.com/amasok/asagao/internal/audit"
	"github.com/amasok/asagao/internal/domain/approval"
	"github.com/amasok/asagao/internal/readmodel"
)

// A person changes an approval before approving it (Issue #294 段 3, design-edit.md 3 章,
// design.md 7 章の 6〜9).

// editBatch queues a batch of 5 entries, sealed and built: [1] creates a milestone, [2]
// and [3] put t1 and t2 under it, [4] changes t1's due date (and its description), [5]
// comments on t1. groups are the writes' groups (in that order). It returns the
// milestone's local gid.
func editBatch(t *testing.T, s *Store, groups ...string) string {
	t.Helper()
	ctx := asBatch(testApprovalID, "理由")
	m, err := s.CreateTaskLocal(ctx, NewTask{Name: "v1.0", WorkspaceGID: "w1", Subtype: "milestone"}, testNow)
	must(t, err)
	must(t, s.SetParentLocal(ctx, "t1", m, Position{}, testNow))
	must(t, s.SetParentLocal(ctx, "t2", m, Position{}, testNow))
	must(t, s.UpdateTaskLocal(ctx, "t1", map[string]any{"due_on": "2026-12-24",
		"html_notes": "<body>AI の説明 &amp; <strong>太字</strong></body>", "notes": "AI の説明 & 太字"}, testNow))
	_, err = s.AddRichCommentLocal(ctx, "t1", "入れました", "<body>入れました</body>", UserRef{GID: "me", Name: "me"}, testNow)
	must(t, err)
	must(t, s.FinishBatch(ctx, testApprovalID, [][]int{{1}, {2}, {3}, {4}, {5}}, groups...))
	sealed(t, s, testApprovalID)
	return m
}

func editStore(t *testing.T) *Store {
	t.Helper()
	s := newTestStore(t)
	must(t, s.UpsertTasks(context.Background(), []asana.Task{
		{GID: "t1", Name: "ログイン画面を直す", DueOn: "2026-12-20", Workspace: &asana.Ref{GID: "w1"}},
		{GID: "t2", Name: "文言を直す", Workspace: &asana.Ref{GID: "w1"}},
	}))
	return s
}

// shownNow is the fingerprint the approval shows now (each before its base).
func shownNow(t *testing.T, s *Store) string {
	t.Helper()
	fp, err := s.ApprovalFingerprint(context.Background(), testApprovalID, nil)
	must(t, err)
	return fp
}

func entryOf(t *testing.T, s *Store, seq int) Op {
	t.Helper()
	rec, err := s.GetApprovalRecord(context.Background(), testApprovalID)
	must(t, err)
	for _, op := range rec.Ops {
		if op.ApprovalSeq == seq {
			return op
		}
	}
	t.Fatalf("no entry [%d]", seq)
	return Op{}
}

func editDue(s *Store, ctx context.Context, fp, due string) (bool, error) {
	return s.EditApprovalEntry(ctx, readmodel.EditRequest{ID: testApprovalID, Fingerprint: fp, Seq: 4,
		Set: map[string]any{"due_on": due}, At: testNow})
}

func taskDue(t *testing.T, s *Store, g string) string {
	t.Helper()
	var due string
	must(t, s.db.QueryRow("SELECT due_on FROM tasks WHERE gid = ?", g).Scan(&due))
	return due
}

// 6: changing the due date alone leaves the description byte for byte, keeps the agent's
// value of the due date only, shows it in the cache and changes the fingerprint.
func TestEditDueKeepsNotesByteForByte(t *testing.T) {
	s := editStore(t)
	editBatch(t, s)
	before := entryOf(t, s, 4)
	fp := shownNow(t, s)
	changed, err := editDue(s, tuiCtx(), fp, "2026-12-26")
	must(t, err)
	if changed {
		t.Fatal("changed")
	}
	after := entryOf(t, s, 4)
	if after.Payload["html_notes"] != before.Payload["html_notes"] || after.Payload["notes"] != before.Payload["notes"] {
		t.Errorf("notes changed: %q -> %q", before.Payload["html_notes"], after.Payload["html_notes"])
	}
	if after.Payload["due_on"] != "2026-12-26" {
		t.Errorf("due = %v", after.Payload["due_on"])
	}
	rec, err := s.GetApprovalRecord(context.Background(), testApprovalID)
	must(t, err)
	e := rec.Edits.Entries["4"]
	if len(e.AgentAfter) != 1 || e.AgentAfter["due_on"] != "2026-12-24" {
		t.Errorf("agent_after = %v", e.AgentAfter)
	}
	if rec.EditedBy != string(approval.ByTUI) || rec.EditedAt == "" || len(rec.Edits.History) != 1 ||
		!slices.Equal(rec.Edits.History[0].Seqs, []int{4}) {
		t.Errorf("edited = %q %q %+v", rec.EditedBy, rec.EditedAt, rec.Edits.History)
	}
	if rec.Fingerprint == fp || shownNow(t, s) == fp {
		t.Error("the fingerprint did not change")
	}
	if got := taskDue(t, s, "t1"); got != "2026-12-26" {
		t.Errorf("cache due = %q", got)
	}
	// a second change keeps the agent's first value
	_, err = editDue(s, tuiCtx(), shownNow(t, s), "2026-12-28")
	must(t, err)
	rec, _ = s.GetApprovalRecord(context.Background(), testApprovalID)
	if v := rec.Edits.Entries["4"].AgentAfter["due_on"]; v != "2026-12-24" || len(rec.Edits.History) != 2 {
		t.Errorf("second: agent %v, history %d", v, len(rec.Edits.History))
	}
	// the approval with the new fingerprint is approved with the person's value
	_, err = s.ApproveApproval(tuiCtx(), ApproveRequest{ID: testApprovalID, Fingerprint: shownNow(t, s), By: "user:tui",
		At: testNow, Sign: func([]byte) (string, error) { return "s", nil }})
	must(t, err)
	if v := entryOf(t, s, 4).Payload["due_on"]; v != "2026-12-28" {
		t.Errorf("approved due = %v", v)
	}
}

// A change that sets the values the entry has writes nothing.
func TestEditSameValueWritesNothing(t *testing.T) {
	s := editStore(t)
	editBatch(t, s)
	fp := shownNow(t, s)
	_, err := editDue(s, tuiCtx(), fp, "2026-12-24")
	must(t, err)
	rec, _ := s.GetApprovalRecord(context.Background(), testApprovalID)
	if rec.EditedBy != "" || rec.Edits.Edited() || shownNow(t, s) != fp {
		t.Errorf("written: %q %+v", rec.EditedBy, rec.Edits)
	}
}

// 9: only a human entry point changes or takes out (an agent's, asagao web's, the push's
// and no writer at all are refused), and nothing changes.
func TestEditAndExcludeRefuseOthers(t *testing.T) {
	s := editStore(t)
	editBatch(t, s)
	fp := shownNow(t, s)
	for name, ctx := range map[string]context.Context{
		"mcp":       asQueue("apv_zzzzzzzzzzzzzzzzzzzz", "update_task"),
		"cli":       audit.WithWho(context.Background(), audit.Who{By: "cli:agent"}),
		"web":       audit.WithWho(context.Background(), audit.Who{By: audit.ByWeb}),
		"internal":  audit.Internal(tuiCtx()),
		"managing":  approval.Managing(tuiCtx()),
		"no writer": context.Background(),
	} {
		if _, err := editDue(s, ctx, fp, "2026-12-26"); !errors.Is(err, approval.ErrNotEditor) {
			t.Errorf("%s edit = %v", name, err)
		}
		_, err := s.ExcludeApprovalEntries(ctx, readmodel.ExcludeRequest{ID: testApprovalID, Fingerprint: fp, Seqs: []int{4}, Range: []int{4}})
		if !errors.Is(err, approval.ErrNotEditor) {
			t.Errorf("%s exclude = %v", name, err)
		}
	}
	if shownNow(t, s) != fp {
		t.Error("changed")
	}
}

// What it holds changed since it was shown: nothing is written.
func TestEditChangedSinceShown(t *testing.T) {
	s := editStore(t)
	editBatch(t, s)
	changed, err := editDue(s, tuiCtx(), "stale", "2026-12-26")
	must(t, err)
	if !changed || entryOf(t, s, 4).Payload["due_on"] != "2026-12-24" {
		t.Errorf("changed = %v, due %v", changed, entryOf(t, s, 4).Payload["due_on"])
	}
	changed, err = s.ExcludeApprovalEntries(tuiCtx(), readmodel.ExcludeRequest{ID: testApprovalID, Fingerprint: "stale",
		Seqs: []int{4}, Range: []int{4}})
	must(t, err)
	if !changed || len(entryOf(t, s, 4).Payload) == 0 {
		t.Errorf("exclude changed = %v", changed)
	}
}

// 8a: an entry that may have reached Asana (attempts > 0) is neither changed nor taken out.
func TestEditAndExcludeRefuseMaybeSent(t *testing.T) {
	s := editStore(t)
	editBatch(t, s)
	op := entryOf(t, s, 4)
	_, err := s.db.Exec("UPDATE outbox SET attempts = 1 WHERE id = ?", op.ID)
	must(t, err)
	fp := shownNow(t, s)
	var ms *approval.MaybeSentError
	if _, err := editDue(s, tuiCtx(), fp, "2026-12-26"); !errors.As(err, &ms) || ms.Seq != 4 {
		t.Errorf("edit = %v", err)
	}
	if _, err := s.ExcludeApprovalEntries(tuiCtx(), readmodel.ExcludeRequest{ID: testApprovalID, Fingerprint: fp,
		Seqs: []int{4}, Range: []int{4}}); !errors.As(err, &ms) {
		t.Errorf("exclude = %v", err)
	}
	if entryOf(t, s, 4).Payload["due_on"] != "2026-12-24" {
		t.Error("changed")
	}
}

// 8b: the user's unsent change of the same field queued later refuses the change; a
// change of another field goes, and the user's later value stays in the cache.
func TestEditStackedOnUsersLaterChange(t *testing.T) {
	s := editStore(t)
	editBatch(t, s)
	must(t, s.UpdateTaskLocal(tuiCtx(), "t1", map[string]any{"due_on": "2027-01-05", "notes": "利用者の説明"}, testNow))
	fp := shownNow(t, s)
	var st *approval.StackedError
	if _, err := editDue(s, tuiCtx(), fp, "2026-12-26"); !errors.As(err, &st) || st.ID != "" || st.Field != "due_on" {
		t.Fatalf("edit = %v", err)
	}
	_, err := s.EditApprovalEntry(tuiCtx(), readmodel.EditRequest{ID: testApprovalID, Fingerprint: fp, Seq: 1,
		Set: map[string]any{"name": "v1.0 リリース"}, At: testNow})
	must(t, err)
	var notes, due string
	must(t, s.db.QueryRow("SELECT notes, due_on FROM tasks WHERE gid = 't1'").Scan(&notes, &due))
	if notes != "利用者の説明" || due != "2027-01-05" {
		t.Errorf("t1 = %q %q", notes, due)
	}
}

// 8b: changing a field the user's later change does not touch puts it in the cache under
// the user's: t1's due date is the person's change, its description stays the user's.
func TestEditKeepsUsersLaterChange(t *testing.T) {
	s := editStore(t)
	editBatch(t, s)
	must(t, s.UpdateTaskLocal(tuiCtx(), "t1", map[string]any{"notes": "利用者の説明"}, testNow))
	_, err := editDue(s, tuiCtx(), shownNow(t, s), "2026-12-26")
	must(t, err)
	var notes, due string
	must(t, s.db.QueryRow("SELECT notes, due_on FROM tasks WHERE gid = 't1'").Scan(&notes, &due))
	if notes != "利用者の説明" || due != "2026-12-26" {
		t.Errorf("t1 = %q %q", notes, due)
	}
}

// An approval decided meanwhile (approved on the web: sending) is not changed nor taken
// out of: refused as not ready, its entry as it was.
func TestEditRefusesDecided(t *testing.T) {
	s := editStore(t)
	editBatch(t, s)
	fp := shownNow(t, s)
	before := entryOf(t, s, 4)
	_, err := s.db.Exec("UPDATE approvals SET state = ? WHERE id = ?", approval.StateSending, testApprovalID)
	must(t, err)
	if _, err := editDue(s, tuiCtx(), fp, "2026-12-26"); !errors.Is(err, ErrApprovalNotReady) {
		t.Errorf("edit = %v", err)
	}
	if _, err := s.ExcludeApprovalEntries(tuiCtx(), readmodel.ExcludeRequest{ID: testApprovalID, Fingerprint: fp, Seqs: []int{5}, Range: []int{5}, At: testNow}); !errors.Is(err, ErrApprovalNotReady) {
		t.Errorf("exclude = %v", err)
	}
	if after := entryOf(t, s, 4); !reflect.DeepEqual(after.Payload, before.Payload) {
		t.Errorf("payload %v -> %v", before.Payload, after.Payload)
	}
}

// Another approval queued later on the same field refuses too, naming it.
func TestEditStackedOnLaterApproval(t *testing.T) {
	s := editStore(t)
	editBatch(t, s)
	must(t, s.UpdateTaskLocal(asQueue(apvB, "update_task"), "t1", map[string]any{"due_on": "2027-02-01"}, testNow))
	sealed(t, s, apvB)
	var st *approval.StackedError
	if _, err := editDue(s, tuiCtx(), shownNow(t, s), "2026-12-26"); !errors.As(err, &st) || st.ID != apvB {
		t.Fatalf("edit = %v", err)
	}
}

// A field the kind of an entry does not have is refused, and so is a value the cache does
// not know (a person not cached).
func TestEditRefusesFieldsAndKinds(t *testing.T) {
	s := editStore(t)
	editBatch(t, s)
	fp := shownNow(t, s)
	var ne *approval.NotEditableError
	if _, err := s.EditApprovalEntry(tuiCtx(), readmodel.EditRequest{ID: testApprovalID, Fingerprint: fp, Seq: 2,
		Set: map[string]any{"due_on": "2026-12-30"}}); !errors.As(err, &ne) {
		t.Errorf("set_parent's due_on = %v", err)
	}
	if _, err := s.EditApprovalEntry(tuiCtx(), readmodel.EditRequest{ID: testApprovalID, Fingerprint: fp, Seq: 4,
		Set: map[string]any{"assignee": "u9"}}); err == nil {
		t.Error("a person not cached was taken")
	}
	if _, err := s.EditApprovalEntry(tuiCtx(), readmodel.EditRequest{ID: testApprovalID, Fingerprint: fp, Seq: 9,
		Set: map[string]any{"name": "x"}}); err == nil {
		t.Error("no entry 9 taken")
	}
	if shownNow(t, s) != fp {
		t.Error("changed")
	}
}

// A comment's text is changed in the entry and the cached story.
func TestEditCommentText(t *testing.T) {
	s := editStore(t)
	editBatch(t, s)
	_, err := s.EditApprovalEntry(tuiCtx(), readmodel.EditRequest{ID: testApprovalID, Fingerprint: shownNow(t, s), Seq: 5,
		Set: map[string]any{"text": "直しました", "html_text": "<body>直しました</body>"}, At: testNow})
	must(t, err)
	op := entryOf(t, s, 5)
	story, _ := op.Payload["story_gid"].(string)
	var text string
	must(t, s.db.QueryRow("SELECT text FROM stories WHERE gid = ?", story).Scan(&text))
	if text != "直しました" {
		t.Errorf("story = %q", text)
	}
}

func excludeRange(t *testing.T, s *Store, seqs ...int) readmodel.ExcludeRange {
	t.Helper()
	rng, err := s.ApprovalExcludeRange(tuiCtx(), testApprovalID, seqs)
	must(t, err)
	return rng
}

func exclude(s *Store, fp string, rng readmodel.ExcludeRange) (bool, error) {
	return s.ExcludeApprovalEntries(tuiCtx(), readmodel.ExcludeRequest{ID: testApprovalID, Fingerprint: fp,
		Seqs: rng.Seqs, Range: rng.All, At: testNow})
}

// 8: taking the create out takes the entries that put tasks under it too; what is left
// is approved with its own fingerprint.
func TestExcludeCreateTakesWhatNamesIt(t *testing.T) {
	s := editStore(t)
	m := editBatch(t, s)
	rng := excludeRange(t, s, 1)
	if !slices.Equal(rng.All, []int{1, 2, 3}) || !slices.Equal(rng.Dependent, []int{2, 3}) || len(rng.Grouped) != 0 ||
		rng.Rest != 2 || len(rng.Outside) != 0 {
		t.Fatalf("range = %+v", rng)
	}
	changed, err := exclude(s, shownNow(t, s), rng)
	must(t, err)
	if changed {
		t.Fatal("changed")
	}
	rec, err := s.GetApprovalRecord(context.Background(), testApprovalID)
	must(t, err)
	if len(rec.Ops) != 2 || rec.OpCount != 2 {
		t.Fatalf("left %d (count %d)", len(rec.Ops), rec.OpCount)
	}
	if len(rec.Edits.Excluded) != 3 || rec.Edits.Excluded[0].Step != 1 || rec.Edits.Excluded[0].Kind != "create_task" ||
		rec.Edits.Excluded[0].AgentAfter["name"] != "v1.0" {
		t.Errorf("excluded = %+v", rec.Edits.Excluded)
	}
	var n int
	must(t, s.db.QueryRow("SELECT count(*) FROM tasks WHERE gid = ?", m).Scan(&n))
	var parent string
	must(t, s.db.QueryRow("SELECT parent_gid FROM tasks WHERE gid = 't1'").Scan(&parent))
	if n != 0 || parent != "" {
		t.Errorf("cache: milestone %d, t1's parent %q", n, parent)
	}
	_, err = s.ApproveApproval(tuiCtx(), ApproveRequest{ID: testApprovalID, Fingerprint: shownNow(t, s), By: "user:tui",
		At: testNow, Sign: func([]byte) (string, error) { return "s", nil }})
	must(t, err)
	if st, _, _ := approvalRow(t, s, testApprovalID); st != approval.StateSending {
		t.Errorf("state = %s", st)
	}
}

// 3.1a: an entry's group goes with it, and what names a task of the group too; the
// person is told which went by the group and which by naming it.
func TestExcludeGroupAndDependents(t *testing.T) {
	s := editStore(t)
	// [1] and [4] in v1; [2] [3] name [1]
	editBatch(t, s, "v1", "", "", "v1", "")
	rng := excludeRange(t, s, 4)
	if !slices.Equal(rng.All, []int{1, 2, 3, 4}) || !slices.Equal(rng.Grouped, []int{1}) ||
		!slices.Equal(rng.Dependent, []int{2, 3}) || !slices.Equal(rng.Groups, []string{"v1"}) || rng.Rest != 1 {
		t.Fatalf("range = %+v", rng)
	}
	_, err := exclude(s, shownNow(t, s), rng)
	must(t, err)
	rec, _ := s.GetApprovalRecord(context.Background(), testApprovalID)
	if len(rec.Ops) != 1 || rec.Ops[0].ApprovalSeq != 5 {
		t.Errorf("left = %+v", rec.Ops)
	}
	if h := rec.Edits.History; len(h) != 1 || !slices.Equal(h[0].Seqs, []int{1, 2, 3, 4}) {
		t.Errorf("history = %+v", h)
	}
}

// When more goes than the person was told (a group, an entry naming it), nothing is
// taken out.
func TestExcludeRangeNotShownIsChanged(t *testing.T) {
	s := editStore(t)
	editBatch(t, s)
	fp := shownNow(t, s)
	changed, err := s.ExcludeApprovalEntries(tuiCtx(), readmodel.ExcludeRequest{ID: testApprovalID, Fingerprint: fp,
		Seqs: []int{1}, Range: []int{1}, At: testNow})
	must(t, err)
	if !changed || shownNow(t, s) != fp {
		t.Errorf("changed = %v", changed)
	}
}

// 8: a local subtask the user added under a task it creates is not the approval's:
// taking it out is refused, names it, and nothing goes.
func TestExcludeRefusesOutside(t *testing.T) {
	s := editStore(t)
	m := editBatch(t, s)
	sub, err := s.CreateTaskLocal(tuiCtx(), NewTask{Name: "文言の確認", ParentGID: m}, testNow)
	must(t, err)
	rng := excludeRange(t, s, 1)
	if len(rng.Outside) == 0 {
		t.Fatalf("outside = %+v", rng)
	}
	fp := shownNow(t, s)
	_, err = exclude(s, fp, rng)
	var oe *approval.OutsideError
	if !errors.As(err, &oe) || len(oe.Names) == 0 {
		t.Fatalf("exclude = %v", err)
	}
	var n int
	must(t, s.db.QueryRow("SELECT count(*) FROM tasks WHERE gid IN (?, ?)", m, sub).Scan(&n))
	if n != 2 || shownNow(t, s) != fp {
		t.Errorf("something went: %d", n)
	}
}

// Taking every entry out is refused (the approval is discarded instead).
func TestExcludeAllRefused(t *testing.T) {
	s := editStore(t)
	editBatch(t, s)
	rng := excludeRange(t, s, 1, 4, 5)
	if rng.Rest != 0 {
		t.Fatalf("rest = %d", rng.Rest)
	}
	if _, err := exclude(s, shownNow(t, s), rng); !errors.Is(err, approval.ErrExcludeAll) {
		t.Errorf("exclude = %v", err)
	}
}

// An entry whose fields a later unsent entry changes too is not taken out.
func TestExcludeStackedRefused(t *testing.T) {
	s := editStore(t)
	editBatch(t, s)
	must(t, s.UpdateTaskLocal(tuiCtx(), "t1", map[string]any{"due_on": "2027-01-05"}, testNow))
	var st *approval.StackedError
	if _, err := exclude(s, shownNow(t, s), excludeRange(t, s, 4)); !errors.As(err, &st) {
		t.Errorf("exclude = %v", err)
	}
}

// Taking out the due date's entry gives the cache back the value before it.
func TestExcludeUpdateRestoresCache(t *testing.T) {
	s := editStore(t)
	editBatch(t, s)
	if got := taskDue(t, s, "t1"); got != "2026-12-24" {
		t.Fatalf("queued due = %q", got)
	}
	_, err := exclude(s, shownNow(t, s), excludeRange(t, s, 4))
	must(t, err)
	if got := taskDue(t, s, "t1"); got != "2026-12-20" {
		t.Errorf("due = %q", got)
	}
}
