package tui

import (
	"context"
	"slices"
	"strings"
	"testing"

	"github.com/amasok/asagao/internal/asana"
	"github.com/amasok/asagao/internal/readmodel"
)

// Stage 4a of Issue #294 in the TUI (design-fields.md 5.1・6 章): a value chosen from a
// list, a field added (+) and removed (d), put back at the agent's value (u), a change added,
// and changes taken out put back (u on the approval's screen).

// pickTo moves the cursor of the list open to the line naming name.
func pickTo(t *testing.T, h *harness, name string) {
	t.Helper()
	e := h.m.apv.screen.edit
	if e == nil || e.pick == nil {
		t.Fatalf("no list open: %+v", e)
	}
	rows := e.pick.pickRows()
	i := slices.IndexFunc(rows, func(r readmodel.EditOption) bool { return strings.Contains(r.Name, name) })
	if i < 0 {
		t.Fatalf("%q not among %+v", name, rows)
	}
	e.pick.cursor = i
}

// 12a: + adds the assignee, chosen from the people of the workspace; s saves it, marked ＋
// as a person's.
func TestApprovalEditAddAssigneeChosen(t *testing.T) {
	st := fixtureStore(t)
	// (Partner, a member of the project: a person of the workspace)
	if err := st.UpsertProjects(context.Background(), "w1", []asana.Project{{GID: "p1", Name: "新居プロジェクト",
		Members: []asana.Ref{{GID: "me"}, {GID: "u2", Name: "Partner"}}}}, "me"); err != nil {
		t.Fatal(err)
	}
	twoChanges(t, st)
	h := storeHarness(t, st, 140, 50)
	h.openApprovals()
	h.key("enter", "e", "1", "enter", "+")
	pickTo(t, h, tApvPlusField.In(h.m.lang))
	pickTo(t, h, "担当")
	h.key("enter") // the field added: its list opens
	e := h.m.apv.screen.edit
	if e.pick == nil || e.pick.field != "assignee" {
		t.Fatalf("pick = %+v", e.pick)
	}
	pickTo(t, h, "Partner")
	h.key("enter")
	if e.draft["assignee"] != "u2" || !strings.Contains(h.screen(), "＋") {
		t.Fatalf("draft = %+v\n%s", e.draft, h.screen())
	}
	h.key("s")
	if p := entryPayload(t, st, 1); p["assignee"] != "u2" {
		t.Fatalf("payload = %+v", p)
	}
	if s := h.screen(); !strings.Contains(s, "＋") {
		t.Errorf("the screen does not mark the field added:\n%s", s)
	}
}

// 12d: d removes the due date (not sent), shown so; u on it puts the agent's value back.
func TestApprovalEditRemoveThenPutBack(t *testing.T) {
	st := fixtureStore(t)
	twoChanges(t, st)
	h := storeHarness(t, st, 140, 50)
	h.openApprovals()
	h.key("enter", "e", "1", "enter")
	e := h.m.apv.screen.edit
	e.cursor = slices.Index(e.fields, "due_on")
	h.key("d", "s")
	if _, ok := entryPayload(t, st, 1)["due_on"]; ok {
		t.Fatal("the due date is still sent")
	}
	if s := h.screen(); !strings.Contains(s, "2026-12-24") || !strings.Contains(s, "✎") {
		t.Errorf("the screen does not say it is not sent:\n%s", s)
	}
	h.key("e", "1", "enter")
	e = h.m.apv.screen.edit
	i := slices.Index(e.fields, "due_on")
	if i < 0 {
		t.Fatalf("the field removed is not listed: %v", e.fields)
	}
	e.cursor = i
	h.key("u", "s")
	if p := entryPayload(t, st, 1); p["due_on"] != "2026-12-24" {
		t.Fatalf("payload = %+v", p)
	}
	rec, _ := st.GetApprovalRecord(context.Background(), editApvID)
	if rec.Edits.ChangedEntry(1) {
		t.Errorf("edits = %+v", rec.Edits.Entries)
	}
}

// 12a: + adds a change (a tag on the task), saved at once, marked as a person's.
func TestApprovalEditAddTagRow(t *testing.T) {
	st := fixtureStore(t)
	if err := st.UpsertTags(context.Background(), []asana.Tag{{GID: "g7", Name: "急ぎ", Workspace: &asana.Ref{GID: "w1"}}}); err != nil {
		t.Fatal(err)
	}
	twoChanges(t, st)
	h := storeHarness(t, st, 140, 50)
	h.openApprovals()
	h.key("enter", "e", "1", "enter", "+")
	pickTo(t, h, tApvPlusRow.In(h.m.lang))
	h.key("enter")
	e := h.m.apv.screen.edit
	if e == nil || e.row == nil || e.pick == nil {
		t.Fatalf("no value asked: %+v", e)
	}
	pickTo(t, h, "急ぎ")
	h.key("enter")
	rec, err := st.GetApprovalRecord(context.Background(), editApvID)
	if err != nil {
		t.Fatal(err)
	}
	if !rec.Edits.AddedRow(3) || len(rec.Ops) != 3 || rec.Ops[2].Payload["tag"] != "g7" {
		t.Fatalf("ops = %+v edits = %+v", rec.Ops, rec.Edits)
	}
	if s := h.screen(); !strings.Contains(s, tApvAddedRow.In(h.m.lang)) {
		t.Errorf("the screen does not mark the change added:\n%s", s)
	}
}

// u on the approval's screen puts back what was taken out, all of it at once.
func TestApprovalRestoreTakenOut(t *testing.T) {
	st := fixtureStore(t)
	twoChanges(t, st)
	h := storeHarness(t, st, 140, 50)
	h.openApprovals()
	h.key("enter", "x", "2", "enter", "y")
	if p := entryPayload(t, st, 2); p != nil {
		t.Fatalf("not taken out: %+v", p)
	}
	h.key("u") // one taken out: no number asked
	if p := entryPayload(t, st, 2); p["name"] != "転居届を出す (AI)" {
		t.Fatalf("not put back: %+v", p)
	}
	rec, _ := st.GetApprovalRecord(context.Background(), editApvID)
	if len(rec.Edits.Excluded) != 0 {
		t.Errorf("excluded = %+v", rec.Edits.Excluded)
	}
	if !strings.Contains(h.m.status, "1") {
		t.Errorf("status = %q", h.m.status)
	}
}
