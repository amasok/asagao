package tui

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/amasok/asagao/internal/audit"
	"github.com/amasok/asagao/internal/domain/approval"
	"github.com/amasok/asagao/internal/domain/outbox"
	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/store"
)

// Changing an approval before approving it in the TUI (Issue #294 段 3, design-edit.md 1・2
// 章, design.md 7 章の 6・6a・8).

// editApvID is the approval of these tests: not tuiApvID, as discarding one leaves its ID
// among those the process's approval key refuses (to the tests after it).
const editApvID = "apv_eeeeeeeeeeeeeeeeeeee"

// twoChanges queues an approval of 2 changes: [1] t1's due date and description, [2] t2's
// name.
func twoChanges(t *testing.T, st *store.Store) {
	t.Helper()
	agentCall(t, st, editApvID, func(ctx context.Context) error {
		if err := st.UpdateTaskLocal(ctx, "t1", map[string]any{"due_on": "2026-12-24",
			"html_notes": "<body>AI の説明 &amp; <strong>太字</strong></body>", "notes": "AI の説明 & 太字"}, testNow); err != nil {
			return err
		}
		return st.UpdateTaskLocal(ctx, "t2", map[string]any{"name": "転居届を出す (AI)"}, testNow)
	})
}

func entryPayload(t *testing.T, st *store.Store, seq int) map[string]any {
	t.Helper()
	rec, err := st.GetApprovalRecord(context.Background(), editApvID)
	if err != nil {
		t.Fatal(err)
	}
	for _, op := range rec.Ops {
		if op.ApprovalSeq == seq {
			return op.Payload
		}
	}
	return nil
}

// tableRowOn puts the cursor of the table on the row of kind of change seq.
func (h *harness) tableRowOn(kind tableKind, seq int) {
	h.t.Helper()
	v := h.m.apv.screen
	if v == nil || v.table == nil {
		h.t.Fatalf("not in the table (%s):\n%s", h.m.status, h.screen())
	}
	rows := h.m.tableRows(v)
	i := slices.IndexFunc(rows, func(r tableRow) bool { return r.kind == kind && r.seq == seq })
	if i < 0 {
		h.t.Fatalf("no row %d of change %d:\n%s", kind, seq, h.screen())
	}
	v.table.tablePut(rows, i)
}

// 6・6a: e in the table opens the change in the editor, which changes the due date alone;
// it is saved: the description is byte for byte the agent's, the screen is read again with
// ✎ and the agent's value, and the fingerprint says the change made it.
func TestApprovalEditDueInEditor(t *testing.T) {
	st := fixtureStore(t)
	twoChanges(t, st)
	before := entryPayload(t, st, 1)
	h := storeHarness(t, st, 140, 50)
	h.m.deps.RunEditor = fakeEditor(t, func(s string) string {
		if !strings.Contains(s, "due_on: 2026-12-24") || !strings.Contains(s, "**太字**") {
			t.Errorf("file = %q", s)
		}
		return strings.Replace(s, "due_on: 2026-12-24", "due_on: 2026-12-26", 1)
	})
	h.openApprovals()
	h.key("e")
	h.tableRowOn(tableField, 1)
	h.key("e")
	after := entryPayload(t, st, 1)
	if after["due_on"] != "2026-12-26" || after["html_notes"] != before["html_notes"] || after["notes"] != before["notes"] {
		t.Fatalf("payload = %+v", after)
	}
	v := h.m.apv.screen
	if v == nil || v.edit != nil || v.phase == apvLoading {
		t.Fatalf("not read again: %+v", v)
	}
	if s := h.screen(); !strings.Contains(s, "12/26 (土)") || strings.Count(s, tApvYouChanged.In(h.m.lang)) != 1 {
		t.Errorf("the table does not mark the change alone:\n%s", s)
	}
	h.key("y") // what it sends, whole
	s := h.screen()
	for _, want := range []string{"✎", "12/26 (土)", "2026-12-24", tApvFingerEdit.In(h.m.lang)[1:]} {
		if !strings.Contains(s, want) {
			t.Errorf("screen lacks %q:\n%s", want, s)
		}
	}
	rec, _ := st.GetApprovalRecord(context.Background(), editApvID)
	if rec.EditedBy != string(approval.ByTUI) {
		t.Errorf("edited_by = %q", rec.EditedBy)
	}
	// (approving it sends the person's value: app's TestApprovalEditSendsThePersonsValue;
	// approving here would leave the process's approval key to the tests after it)
}

// A name typed is saved with enter; esc while it is typed saves nothing. (d puts a field back
// as the agent wrote it: TestApprovalTableLeavesOut.)
func TestApprovalEditPutBackAndCancel(t *testing.T) {
	st := fixtureStore(t)
	twoChanges(t, st)
	h := storeHarness(t, st, 140, 50)
	h.openApprovals()
	h.key("enter", "e") // (from the screen of the whole approval too)
	h.tableRowOn(tableField, 2)
	h.key("enter") // the line of the name
	if e := h.m.apv.screen.edit; e == nil || e.input == nil || e.fields[0] != "name" {
		t.Fatalf("enter does not open the line: %+v", e)
	}
	h.key("X", "enter")
	if n := entryPayload(t, st, 2)["name"]; n != "転居届を出す (AI)X" {
		t.Fatalf("saved %q", n)
	}
	h.key("x") // (the only field of the change: not left out alone)
	if n := entryPayload(t, st, 2)["name"]; n != "転居届を出す (AI)X" || !strings.Contains(h.m.status, "[2]") {
		t.Errorf("d = %q (%s)", n, h.m.status)
	}
	h.key("enter", "Y", "esc")
	if h.m.apv.screen.edit != nil || entryPayload(t, st, 2)["name"] != "転居届を出す (AI)X" {
		t.Errorf("esc saved: %+v", entryPayload(t, st, 2))
	}
}

// 7: decided elsewhere while a value is typed (here discarded): enter writes nothing, and
// the screen is read again without the draft.
func TestApprovalEditDecidedMeanwhile(t *testing.T) {
	st := fixtureStore(t)
	twoChanges(t, st)
	h := storeHarness(t, st, 140, 50)
	h.openApprovals()
	h.key("e")
	h.tableRowOn(tableField, 2)
	h.key("enter", "X")
	if v := h.m.apv.screen; v == nil || v.edit == nil || v.edit.input == nil || *v.edit.input != "転居届を出す (AI)X" {
		t.Fatalf("typed = %+v", v)
	}
	tui := audit.WithWho(context.Background(), audit.Who{By: "tui"})
	if err := st.DiscardApproval(tui, editApvID, testNow, false); err != nil {
		t.Fatal(err)
	}
	h.key("enter")
	if v := h.m.apv.screen; v != nil && v.edit != nil {
		t.Errorf("the draft stays after a refusal: %+v", v.edit)
	}
	if !strings.Contains(h.m.status, errText(h.m.lang, approval.ErrNotReady)) {
		t.Errorf("status = %q", h.m.status)
	}
}

// 8: x on the heading of a change names it before y, and takes it out; what is left is shown
// again.
func TestApprovalExcludeAsksFirst(t *testing.T) {
	st := fixtureStore(t)
	twoChanges(t, st)
	h := storeHarness(t, st, 140, 50)
	h.openApprovals()
	h.key("e")
	h.tableRowOn(tableHead, 2)
	h.key("x")
	if a := h.m.waiting.ask; a == nil || !strings.Contains(a.title, "[2]") {
		t.Fatalf("d does not ask: %+v\n%s", a, h.screen())
	}
	h.key("n")
	if h.m.waiting.ask != nil || len(entryPayload(t, st, 2)) == 0 {
		t.Fatal("n took it out")
	}
	h.key("x", "y")
	if entryPayload(t, st, 2) != nil {
		t.Fatal("y did not take it out")
	}
	if s := h.screen(); !strings.Contains(s, "[2] ") || !strings.Contains(s, tApvTakenOut.F(h.m.lang, "x")) {
		t.Errorf("the screen does not name what was taken out:\n%s", s)
	}
	// the only change left: taking it out asks whether to discard the approval
	h.tableRowOn(tableHead, 1)
	h.key("x")
	if a := h.m.waiting.ask; a == nil || a.title != askTitle(tApvExcludeAll.In(h.m.lang)) {
		t.Fatalf("taking all out does not ask to discard: %+v", a)
	}
	h.key("y")
	if got := approvalState(t, st, editApvID); got != approval.StateDiscarded {
		t.Errorf("state = %s", got)
	}
}

// On the list, e opens the table of the approval under the cursor.
func TestApprovalListEditOpensScreen(t *testing.T) {
	st := fixtureStore(t)
	twoChanges(t, st)
	h := storeHarness(t, st, 140, 50)
	h.openApprovals()
	h.key("e")
	v := h.m.apv.screen
	if v == nil || v.phase == apvLoading || v.id != editApvID || v.table == nil {
		t.Fatalf("e on the list = %+v", v)
	}
}

// An entry that may have reached Asana is not rewritten (enter, e) nor left out (d).
func TestApprovalEditRefusesMaybeSent(t *testing.T) {
	st := fixtureStore(t)
	agentCall(t, st, editApvID, func(ctx context.Context) error {
		return st.UpdateTaskLocal(ctx, "t1", map[string]any{"due_on": "2026-12-24"}, testNow)
	})
	h := storeHarness(t, st, 140, 50)
	h.openApprovals()
	h.key("e")
	v := h.m.apv.screen
	v.sc.Entries[0].Op.Attempts = 1
	for _, k := range []string{"enter", "e", "x"} {
		h.tableOn("due_on")
		h.m.status = ""
		h.key(k)
		if h.m.apv.screen != v || v.edit != nil || v.phase == apvWriting || h.m.waiting.ask != nil || h.m.status == "" {
			t.Errorf("%s on a maybe sent entry: %+v (%q)", k, v.edit, h.m.status)
		}
	}
	if p := entryPayload(t, st, 1); p["due_on"] != "2026-12-24" {
		t.Errorf("payload = %+v", p)
	}
}

// The file of a change: only the fields it has, none added nor removed, nothing below ---
// without a description; a comment's head is left out (in either language), its text's
// own # heading kept.
func TestApprovalDocParse(t *testing.T) {
	e := &apvEdit{seq: 3, kind: outbox.KindUpdateTask, fields: []string{"due_on"}, draft: map[string]string{"due_on": "2026-12-24"}}
	text := apvDocText(i18n.Ja, editApvID, e)
	doc, err := parseApvDoc(text, e)
	if err != nil || doc["due_on"] != "2026-12-24" {
		t.Fatalf("round trip = %v %v", doc, err)
	}
	for name, bad := range map[string]string{
		"added":   strings.Replace(text, "due_on: 2026-12-24", "due_on: 2026-12-24\nassignee: me", 1),
		"removed": strings.Replace(text, "due_on: 2026-12-24\n", "", 1),
		"body":    text + "説明を書いた\n",
		"no end":  strings.Replace(text, "---\n", "", 2),
	} {
		if _, err := parseApvDoc(bad, e); err == nil {
			t.Errorf("%s taken", name)
		}
	}
	c := &apvEdit{seq: 1, kind: outbox.KindAddComment, fields: []string{"text"}, draft: map[string]string{"text": "# 見出し\n本文"}}
	for _, l := range []i18n.Lang{i18n.Ja, i18n.En} {
		doc, err := parseApvDoc(apvDocText(l, editApvID, c), c)
		if err != nil || doc["text"] != "# 見出し\n本文" {
			t.Errorf("%v: comment = %q %v", l, doc["text"], err)
		}
	}
}

// A file bigger than 256 KiB is not read.
func TestApprovalDocTooBig(t *testing.T) {
	e := &apvEdit{seq: 1, kind: outbox.KindAddComment, fields: []string{"text"}, draft: map[string]string{"text": ""}}
	path, err := writeTemp("asagao-approval-*.md", strings.Repeat("a", maxApvDoc+1))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := readApvDoc(path, e); err == nil || errors.Is(err, nil) {
		t.Errorf("read = %v", err)
	}
}
