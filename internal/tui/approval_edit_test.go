package tui

import (
	"context"
	"errors"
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

// 6・6a: e asks which change, the editor changes the due date alone, s saves it: the
// description is byte for byte the agent's, the screen is read again with ✎ and the
// agent's value, and the fingerprint says the change made it.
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
	h.key("enter")
	h.key("e")
	if v := h.m.apv.screen; v == nil || v.ask != "e" {
		t.Fatalf("e does not ask the number: %+v", v)
	}
	h.key("1", "enter")
	v := h.m.apv.screen
	if v.edit == nil || v.edit.seq != 1 {
		t.Fatalf("no list of fields: %+v", v.edit)
	}
	h.key("E")
	if v.edit.draft["due_on"] != "2026-12-26" || v.edit.draft["notes"] != v.edit.shown["notes"] {
		t.Fatalf("draft = %+v", v.edit.draft)
	}
	if s := h.screen(); !strings.Contains(s, "✎") {
		t.Errorf("the list does not mark the change:\n%s", s)
	}
	h.key("s")
	after := entryPayload(t, st, 1)
	if after["due_on"] != "2026-12-26" || after["html_notes"] != before["html_notes"] || after["notes"] != before["notes"] {
		t.Fatalf("payload = %+v", after)
	}
	v = h.m.apv.screen
	if v == nil || v.edit != nil || v.loading {
		t.Fatalf("not read again: %+v", v)
	}
	s := h.screen()
	for _, want := range []string{"✎", "2026-12-24", tApvFingerEdit.In(h.m.lang)[1:]} {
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

// u puts a field back as it was shown; esc leaves the draft unsaved.
func TestApprovalEditPutBackAndCancel(t *testing.T) {
	st := fixtureStore(t)
	twoChanges(t, st)
	h := storeHarness(t, st, 140, 50)
	h.openApprovals()
	h.key("enter", "e", "2", "enter")
	v := h.m.apv.screen
	if v.edit == nil || v.edit.fields[0] != "name" {
		t.Fatalf("edit = %+v", v.edit)
	}
	h.key("enter") // the line of the name
	if v.edit.input == nil {
		t.Fatal("enter does not open the line")
	}
	h.key("X", "enter")
	if v.edit.draft["name"] != "転居届を出す (AI)X" {
		t.Fatalf("draft = %q", v.edit.draft["name"])
	}
	h.key("u")
	if v.edit.draft["name"] != v.edit.shown["name"] {
		t.Errorf("u = %q", v.edit.draft["name"])
	}
	h.key("enter", "Y", "enter", "esc")
	if v.edit != nil || entryPayload(t, st, 2)["name"] != "転居届を出す (AI)" {
		t.Errorf("esc saved: %+v", entryPayload(t, st, 2))
	}
}

// 7: decided elsewhere while the draft is open (here discarded): s writes nothing, and the
// screen is read again without the draft.
func TestApprovalEditDecidedMeanwhile(t *testing.T) {
	st := fixtureStore(t)
	twoChanges(t, st)
	h := storeHarness(t, st, 140, 50)
	h.openApprovals()
	h.key("enter", "e", "2", "enter", "enter", "X", "enter")
	if v := h.m.apv.screen; v == nil || v.edit == nil || v.edit.draft["name"] != "転居届を出す (AI)X" {
		t.Fatalf("draft = %+v", v)
	}
	tui := audit.WithWho(context.Background(), audit.Who{By: "tui"})
	if err := st.DiscardApproval(tui, editApvID, testNow, false); err != nil {
		t.Fatal(err)
	}
	h.key("s")
	if v := h.m.apv.screen; v != nil && v.edit != nil {
		t.Errorf("the draft stays after a refusal: %+v", v.edit)
	}
	if !strings.Contains(h.m.status, errText(h.m.lang, approval.ErrNotReady)) {
		t.Errorf("status = %q", h.m.status)
	}
}

// 8: x asks which change, says it before y, and takes it out; what is left is shown again.
func TestApprovalExcludeAsksFirst(t *testing.T) {
	st := fixtureStore(t)
	twoChanges(t, st)
	h := storeHarness(t, st, 140, 50)
	h.openApprovals()
	h.key("enter", "x", "2", "enter")
	v := h.m.apv.screen
	if v.exclude == nil || !strings.Contains(h.screen(), "[2]") {
		t.Fatalf("x does not ask: %+v\n%s", v.exclude, h.screen())
	}
	h.key("n")
	if v.exclude != nil || len(entryPayload(t, st, 2)) == 0 {
		t.Fatal("n took it out")
	}
	h.key("x", "2", "enter", "y")
	if entryPayload(t, st, 2) != nil {
		t.Fatal("y did not take it out")
	}
	if s := h.screen(); !strings.Contains(s, "update_task") || !strings.Contains(s, "[2]") {
		t.Errorf("the screen does not name what was taken out:\n%s", s)
	}
	// the only change left: taking it out asks whether to discard the approval
	h.key("x")
	if v := h.m.apv.screen; v == nil || !v.excludeAll {
		t.Fatalf("taking all out does not ask to discard: %+v", v)
	}
	h.key("y")
	if got := approvalState(t, st, editApvID); got != approval.StateDiscarded {
		t.Errorf("state = %s", got)
	}
}

// On the list, e opens the screen of the approval under the cursor first.
func TestApprovalListEditOpensScreen(t *testing.T) {
	st := fixtureStore(t)
	twoChanges(t, st)
	h := storeHarness(t, st, 140, 50)
	h.openApprovals()
	h.key("e")
	v := h.m.apv.screen
	if v == nil || v.loading || v.ask != "e" {
		t.Fatalf("e on the list = %+v", v)
	}
}

// An entry that may have reached Asana is not offered to e nor x.
func TestApprovalEditRefusesMaybeSent(t *testing.T) {
	st := fixtureStore(t)
	agentCall(t, st, editApvID, func(ctx context.Context) error {
		return st.UpdateTaskLocal(ctx, "t1", map[string]any{"due_on": "2026-12-24"}, testNow)
	})
	h := storeHarness(t, st, 140, 50)
	h.openApprovals()
	h.key("enter")
	v := h.m.apv.screen
	v.sc.Entries[0].Op.Attempts = 1
	h.key("e")
	if v.edit != nil || v.ask != "" {
		t.Errorf("e on a maybe sent entry: %+v", v.edit)
	}
	h.key("x")
	if v.exclude != nil || v.busy {
		t.Errorf("x on a maybe sent entry")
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
