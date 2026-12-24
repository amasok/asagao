package tui

import (
	"context"
	"slices"
	"strings"
	"testing"

	"github.com/amasok/asagao/internal/app"
	"github.com/amasok/asagao/internal/readmodel"
)

// A write is running, the user goes to another place and back; a read started on coming
// back (before the write landed) and arriving after it ended does not bring the old choice
// back (found by the tester).
func TestCardFieldsAwayAndBackDuringWrite(t *testing.T) {
	h, st := cardFieldHarness(t)
	m := h.m
	proj := m.scopeCursor
	other := -1
	for i, s := range m.scopes {
		if s.kind != scopeProject {
			other = i
			break
		}
	}
	if other < 0 {
		t.Fatal("no other scope")
	}
	m.focus = paneSidebar
	write := m.setCardFields("p1", cardChoice{items: fieldItems("102")}) // running, not landed
	h.run(m.moveScope(other - proj))                                     // away
	back := loadedMsgs(m.moveScope(proj - other))                        // back: reads the store before the write
	if len(back) == 0 {
		t.Fatal("no read on coming back")
	}
	h.run(write) // the write lands and ends
	if got := storedCardFields(t, st, "p1"); got != storedChoice(fieldItems("102")...) {
		t.Fatalf("stored %s", got)
	}
	for _, msg := range back {
		h.send(msg)
	}
	if m.currentProject() != "p1" {
		t.Fatalf("not back at p1: %q", m.currentProject())
	}
	if !slices.Equal(m.cardFields.items, fieldItems("102")) {
		t.Fatalf("the cards show %v, the store has [102]", m.cardFields)
	}
}

// With a saved search on the project's board, the stored choice stays shown, and changing
// one field keeps the others chosen (not "the important ones ± 1"; review M1).
func TestCardFieldsSavedSearchKeepsChoice(t *testing.T) {
	h, st := cardFieldHarness(t)
	if err := st.SetCardFields(context.Background(), "p1", `{"fields":["102","103"]}`); err != nil {
		t.Fatal(err)
	}
	h.run(h.m.loadTasks())
	h.m.list.saved = &readmodel.SavedSearch{Name: "s", Query: "ソファ"}
	h.run(h.m.loadTasks())
	if !slices.Equal(h.m.cardFields.items, withWords("102", "103")) {
		t.Fatalf("with a saved search: %v", h.m.cardFields)
	}
	h.key("v", "p")
	h.cursorToCardField("field:101")
	h.key("enter")
	if got := storedCardFields(t, st, "p1"); got != storedChoice(withWords("102", "103", "101")...) {
		t.Fatalf("stored %s", got)
	}
}

// The chooser arriving before the tasks' read shows (and changes) what is stored, not the
// important fields (review M1).
func TestCardFieldsChooserBeforeTasksRead(t *testing.T) {
	h, st := cardFieldHarness(t)
	if err := st.SetCardFields(context.Background(), "p1", `{"fields":["103"]}`); err != nil {
		t.Fatal(err)
	}
	h.m.cardFields, h.m.cardFieldsProject = cardChoice{}, "" // the tasks' read has not come yet
	h.key("v", "p")
	if got := h.checkedCardFields(); !slices.Equal(got, withWords("103")) {
		t.Fatalf("checked %v, want what is stored", got)
	}
	if !strings.Contains(h.m.picker.title, "選んだ項目 4") {
		t.Errorf("title %q", h.m.picker.title)
	}
	h.cursorToCardField("field:102")
	h.key("enter")
	if got := storedCardFields(t, st, "p1"); got != storedChoice(withWords("103", "102")...) {
		t.Fatalf("stored %s", got)
	}
}

// The title counts only the chosen fields the project has (review L3); a free plan's
// project says why there are none (L5); a GitHub Project not fetched says so in its words
// (L4).
func TestCardFieldsChooserTexts(t *testing.T) {
	h, st := cardFieldHarness(t)
	if err := st.SetCardFields(context.Background(), "p1", `{"fields":["999","102"]}`); err != nil {
		t.Fatal(err)
	}
	h.run(h.m.loadTasks())
	h.key("v", "p")
	if !strings.Contains(h.m.picker.title, "選んだ項目 4") {
		t.Errorf("title %q counts a field the project no longer has", h.m.picker.title)
	}
	h.m.picker = nil
	h.m.showCardFields(cardFieldsMsg{project: "p1", state: app.CardFieldsPlan})
	if labels := strings.Join(h.pickerLabels(), "\n"); !strings.Contains(labels, tFieldsPlan.In(h.m.lang)) {
		t.Errorf("plan: %s", labels)
	}
	g, _, _ := newGitHubHarness(t, 160, 40)
	g.openGitHubProject("amasok/1")
	g.m.showCardFields(cardFieldsMsg{project: g.m.currentProject(), state: app.CardFieldsNotFetched})
	if labels := strings.Join(g.pickerLabels(), "\n"); !strings.Contains(labels, "Project のフィールド") {
		t.Errorf("GitHub not fetched: %s", labels)
	}
}

// More fields than are read back cannot be chosen (review L2).
func TestCardFieldsAtMostMax(t *testing.T) {
	h, st := cardFieldHarness(t)
	var choices []readmodel.CardFieldChoice
	chosen := cardChoice{items: []string{}}
	for i := range maxCardFields + 1 {
		id := strings.Repeat("1", i+1)
		choices = append(choices, readmodel.CardFieldChoice{ID: id, Name: id, Type: readmodel.CFText})
		if i < maxCardFields {
			chosen.items = append(chosen.items, cardItemField+id)
		}
	}
	h.run(h.m.setCardFields("p1", chosen))
	h.m.showCardFields(cardFieldsMsg{project: "p1", choices: choices, state: app.CardFieldsListed, stored: chosen, gen: h.m.cardFieldsGen})
	h.cursorToCardField(cardItemField + choices[maxCardFields].ID)
	h.key("enter")
	if len(h.m.cardFields.items) != maxCardFields || !strings.Contains(h.m.status, "30") {
		t.Fatalf("%d chosen, status %q", len(h.m.cardFields.items), h.m.status)
	}
	if got := choiceFields(parseCardFields("p1", storedCardFields(t, st, "p1"))); len(got) != maxCardFields {
		t.Fatalf("stored %d", len(got))
	}
	// the words can still be shown, and a field taken off
	h.cursorToCardField("due")
	h.key("enter")
	if !slices.Contains(h.m.cardFields.items, "due") {
		t.Fatalf("due refused: %q", h.m.status)
	}
	h.cursorToCardField(cardItemField + choices[0].ID)
	h.key("enter")
	if len(h.m.cardFields.items) != maxCardFields {
		t.Fatalf("taking one off: %d", len(h.m.cardFields.items))
	}
}
