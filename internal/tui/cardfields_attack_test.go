package tui

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/amasok/asagao/internal/app"
	"github.com/amasok/asagao/internal/asana"
	ghmodel "github.com/amasok/asagao/internal/github/model"
	"github.com/amasok/asagao/internal/readmodel"
	"github.com/amasok/asagao/internal/store"
)

// #259 attack: the limits of a stored choice, exactly at and past each.
func TestCardFieldsAttackParseLimits(t *testing.T) {
	t.Parallel()
	pad := func(raw string, n int) string { return raw + strings.Repeat(" ", n-len(raw)) }
	ids := func(n int) string {
		var s []string
		for i := 0; i < n; i++ {
			s = append(s, fmt.Sprintf(`"%d"`, 1000+i))
		}
		return `{"fields":[` + strings.Join(s, ",") + `]}`
	}
	for name, c := range map[string]struct {
		project, raw string
		want         []string
	}{
		"8 KB exactly is read":      {"p1", pad(`{"fields":["1"]}`, 8<<10), []string{"1"}},
		"8 KB + 1 is not":           {"p1", pad(`{"fields":["1"]}`, 8<<10+1), nil},
		"100 bytes id kept":         {"p1", `{"fields":["` + strings.Repeat("7", 100) + `"]}`, []string{strings.Repeat("7", 100)}},
		"101 bytes id dropped":      {"p1", `{"fields":["` + strings.Repeat("7", 101) + `"]}`, []string{}},
		"fullwidth digits dropped":  {"p1", `{"fields":["１２"]}`, []string{}},
		"newline dropped":           {"p1", `{"fields":["1\n2","3"]}`, []string{"3"}},
		"NUL dropped":               {"p1", `{"fields":["1\u00002"]}`, []string{}},
		"null element dropped":      {"p1", `{"fields":[null,"1"]}`, []string{"1"}},
		"number element is no JSON": {"p1", `{"fields":[1,2]}`, nil},
		"string, not array":         {"p1", `{"fields":"1"}`, nil},
		"object":                    {"p1", `{"fields":{"1":2}}`, nil},
		"trailing garbage":          {"p1", `{"fields":["1"]} x`, nil},
		"signed id dropped":         {"p1", `{"fields":["-1","+1","0x1","1.5"]}`, []string{}},
		"desk project: digits only": {"desk:x", `{"fields":["F_S","12"]}`, []string{"12"}},
		"github keeps case":         {"gh:PVT_1", `{"fields":["F_s","f_S","F_s"]}`, []string{"F_s", "f_S"}},
		"github path-ish dropped":   {"gh:PVT_1", `{"fields":["../x","a/b","a.b","a:b","é"]}`, []string{}},
		"30 ids kept":               {"p1", ids(30), nil}, // checked below
	} {
		parsed := parseCardFields(c.project, c.raw)
		got := choiceFields(parsed)
		if parsed.items != nil && !slices.Equal(parsed.items[:3], cardItemWords) {
			t.Errorf("%s: an older value lacks the three words: %v", name, parsed.items)
		}
		if name == "30 ids kept" {
			if len(got) != 30 || got[0] != "1000" || got[29] != "1029" {
				t.Errorf("%s: %d kept %v", name, len(got), got)
			}
			continue
		}
		if (got == nil) != (c.want == nil) || !slices.Equal(got, c.want) {
			t.Errorf("%s: parse = %#v, want %#v", name, got, c.want)
		}
	}
	// invalid ids and repeats do not count toward the 30
	var s []string
	for i := 0; i < 40; i++ {
		s = append(s, `"x"`, `"1"`, fmt.Sprintf(`"%d"`, 2000+i))
	}
	got := choiceFields(parseCardFields("p1", `{"fields":[`+strings.Join(s, ",")+`]}`))
	if len(got) != 30 || got[0] != "1" || got[1] != "2000" {
		t.Errorf("mixed: %d %v", len(got), got)
	}
}

// hostile reports control bytes a terminal would act on in a rendered screen.
func hostileBytes(s string) string {
	for _, bad := range []string{"\x1b]", "\x07", "\x00", "\x1bP", "\u009b", "\u009d"} {
		if strings.Contains(s, bad) {
			return fmt.Sprintf("%q", bad)
		}
	}
	return ""
}

// #259 attack: broken values in the store do not crash the board, in either card form, nor
// open the chooser into something broken.
func TestCardFieldsAttackBrokenStoredValues(t *testing.T) {
	t.Parallel()
	huge := `{"fields":["1"],"pad":"` + strings.Repeat("x", 1<<20) + `"}`
	deep := strings.Repeat("[", 10000) + strings.Repeat("]", 10000)
	for name, raw := range map[string]string{
		"garbage":    "\x00\x01\x02\xff\xfe",
		"esc":        "\x1b]52;c;AAAA\x07",
		"huge":       huge,
		"deep":       `{"fields":` + deep + `}`,
		"esc id":     `{"fields":["101\u001b]52;c;AAAA\u0007","102"]}`,
		"wrong type": `{"fields":[true,{"a":1},["x"]]}`,
		"null":       `null`,
		"empty obj":  `{}`,
		"dup keys":   `{"fields":["101"],"fields":["102"]}`,
		"bad utf8":   "{\"fields\":[\"10\xff1\"]}",
	} {
		h, st := cardFieldHarness(t)
		if err := st.SetCardFields(context.Background(), "p1", raw); err != nil {
			t.Fatal(err)
		}
		h.run(h.m.loadTasks())
		for _, lines := range []bool{false, true} {
			h.m.board.lines = lines
			if bad := hostileBytes(h.m.render()); bad != "" {
				t.Errorf("%s (lines=%v): rendered %s", name, lines, bad)
			}
		}
		h.key("v", "p")
		if h.m.picker == nil {
			t.Errorf("%s: no chooser: %s", name, h.m.status)
			continue
		}
		if bad := hostileBytes(h.m.render()); bad != "" {
			t.Errorf("%s: chooser rendered %s", name, bad)
		}
		for _, it := range h.m.picker.items {
			if it.value != "" && !strings.HasPrefix(it.value, "\x00") && !slices.Contains(withWords("101", "102", "103"), it.value) {
				t.Errorf("%s: odd item %q", name, it.value)
			}
		}
	}
}

// #259 attack: a field's name and value that carry terminal escapes do not reach the
// terminal, from the card, the one-line card or the chooser.
func TestCardFieldsAttackHostileNamesAndValues(t *testing.T) {
	t.Parallel()
	st, ctx := fixtureStore(t), context.Background()
	osc := "\x1b]52;c;AAAA\x07"
	f := asana.CustomField{GID: "201", Name: "名" + osc + "\n前", ResourceSubtype: store.CFText}
	g := asana.CustomField{GID: "202", Name: "枠", ResourceSubtype: store.CFEnum, EnumOptions: []asana.EnumOption{{GID: "1", Name: "値" + osc}}}
	if err := st.ReplaceProjectCustomFields(ctx, "p1", []asana.CustomFieldSetting{{CustomField: f}, {CustomField: g, IsImportant: true}}); err != nil {
		t.Fatal(err)
	}
	val := "値" + osc + "\r\n\x1b[2J次"
	ref := &asana.Ref{GID: "p1"}
	if err := st.UpsertTasks(ctx, []asana.Task{{GID: "t1", Name: "ソファを買う", Assignee: &asana.Ref{GID: "me"},
		Memberships: []asana.Membership{{Project: ref, Section: &asana.Ref{GID: "s1"}}},
		CustomFields: []asana.CustomField{
			{GID: "201", Name: f.Name, ResourceSubtype: store.CFText, TextValue: &val, DisplayValue: &val},
			{GID: "202", Name: "枠", ResourceSubtype: store.CFEnum, EnumValue: &asana.EnumOption{GID: "1", Name: "値" + osc}},
		}}}); err != nil {
		t.Fatal(err)
	}
	h := projectHarness(t, st, nil)
	h.key("v", "v")
	if err := st.SetCardFields(ctx, "p1", `{"fields":["201","202"]}`); err != nil {
		t.Fatal(err)
	}
	h.run(h.m.loadTasks())
	h.m.board.lines = false
	if got := h.taskByGID("t1").fields(); hostileBytes(got) != "" || strings.ContainsAny(got, "\r\n\x1b") {
		t.Errorf("card field text %q", got)
	}
	for _, lines := range []bool{false, true} {
		h.m.board.lines = lines
		if bad := hostileBytes(h.m.render()); bad != "" {
			t.Errorf("lines=%v rendered %s", lines, bad)
		}
	}
	h.key("v", "p")
	for _, l := range h.pickerLabels() {
		if strings.ContainsAny(l, "\x1b\x07\n\r") {
			t.Errorf("picker label %q", l)
		}
	}
	if bad := hostileBytes(h.m.render()); bad != "" {
		t.Errorf("chooser rendered %s", bad)
	}
}

// loadMsgs runs cmd (a batch or a command) and returns the tasksLoadedMsg it made, without
// delivering them.
func loadedMsgs(cmd tea.Cmd) []tasksLoadedMsg {
	var out []tasksLoadedMsg
	var walk func(tea.Cmd)
	walk = func(c tea.Cmd) {
		if c == nil {
			return
		}
		switch msg := c().(type) {
		case tea.BatchMsg:
			for _, sub := range msg {
				walk(sub)
			}
		case tasksLoadedMsg:
			out = append(out, msg)
		}
	}
	walk(cmd)
	return out
}

// #259 attack: a read of the tasks that began before a choice was made, arriving after it,
// does not bring the old choice back (the same scope).
func TestCardFieldsAttackOldReadAfterChoice(t *testing.T) {
	t.Parallel()
	h, st := cardFieldHarness(t)
	m := h.m
	old := loadedMsgs(m.loadList()) // read now: not chosen
	if len(old) != 1 {
		t.Fatalf("%d msgs", len(old))
	}
	h.run(m.setCardFields("p1", cardChoice{items: fieldItems("102")}))
	h.send(old[0])
	if !slices.Equal(m.cardFields.items, fieldItems("102")) {
		t.Fatalf("the old read brought back %v", m.cardFields)
	}
	if got := storedCardFields(t, st, "p1"); got != `{"columns":["field:102"],"fields":["102"]}` {
		t.Fatalf("stored %s", got)
	}
	// and the reset: an old read of "chosen" arriving after the reset
	old = loadedMsgs(m.loadList())
	h.run(m.setCardFields("p1", cardChoice{}))
	h.send(old[0])
	if m.cardFields.items != nil {
		t.Fatalf("the old read brought back %v after a reset", m.cardFields)
	}
}

// #259 attack: three quick changes then a reset: the last write is the reset.
func TestCardFieldsAttackChoiceThenResetWhileSaving(t *testing.T) {
	t.Parallel()
	h, st := cardFieldHarness(t)
	m := h.m
	w1 := m.setCardFields("p1", cardChoice{items: fieldItems("101")})
	m.setCardFields("p1", cardChoice{items: fieldItems("101", "102")})
	if m.setCardFields("p1", cardChoice{}) != nil {
		t.Fatal("second write started")
	}
	h.run(w1)
	if got := storedCardFields(t, st, "p1"); got != "" {
		t.Fatalf("stored %q, want the reset to be last", got)
	}
	if m.cardFields.items != nil || m.cardFieldsSaving != nil || m.cardFieldsQueued != nil {
		t.Fatalf("state %v %v %v", m.cardFields, m.cardFieldsSaving, m.cardFieldsQueued)
	}
}

// #259 attack: a saved message of a write that is not the running one is ignored.
func TestCardFieldsAttackForeignSavedMsg(t *testing.T) {
	t.Parallel()
	h, _ := cardFieldHarness(t)
	m := h.m
	w := m.setCardFields("p1", cardChoice{items: fieldItems("101")})
	gen := m.cardFieldsGen
	h.send(cardFieldsSavedMsg{w: &cardFieldsWrite{project: "p1"}})
	if m.cardFieldsSaving == nil || m.cardFieldsGen != gen {
		t.Fatal("a foreign saved message ended the write")
	}
	h.run(w)
	if m.cardFieldsSaving != nil {
		t.Fatal("write left running")
	}
}

// #259 attack: the write fails (the store is closed): the status says so, no write is left
// running, and the choice stays in the cards.
func TestCardFieldsAttackWriteError(t *testing.T) {
	t.Parallel()
	h, st := cardFieldHarness(t)
	m := h.m
	h.key("v", "p")
	if m.picker == nil {
		t.Fatal("no chooser")
	}
	if err := st.Close(); err != nil {
		t.Fatal(err)
	}
	h.cursorToCardField("field:102")
	h.key("enter")
	if m.cardFieldsSaving != nil || m.cardFieldsQueued != nil {
		t.Fatal("a failed write is left running")
	}
	if m.status == "" {
		t.Error("no status for a failed write")
	}
	if !slices.Equal(m.cardFields.items, withWords("101", "102")) {
		t.Errorf("cards %v", m.cardFields)
	}
	h.cursorToCardField(cardFieldsReset)
	h.key("enter") // a second failure does not hang or panic either
	if m.cardFieldsSaving != nil {
		t.Fatal("left running after the second")
	}
}

// #259 attack: redrawing the open chooser and the cursor: the cursor stays on its field when
// items are added above it (reset item), and a stored choice changing under it does not break.
func TestCardFieldsAttackChooserCursorAndRedraw(t *testing.T) {
	t.Parallel()
	h, _ := cardFieldHarness(t)
	h.key("v", "p")
	h.cursorToCardField("field:103")
	h.key("enter") // chosen: the reset item appears above
	p := h.m.picker
	if p.cursor < 0 || p.cursor >= len(p.items) || p.items[p.cursor].value != "field:103" {
		t.Fatalf("cursor on %d of %v", p.cursor, h.pickerLabels())
	}
	h.cursorToCardField(cardFieldsReset)
	h.key("enter") // the reset item goes away: the cursor lands on something choosable
	p = h.m.picker
	if p.cursor < 0 || p.cursor >= len(p.items) || p.items[p.cursor].disabled {
		t.Fatalf("cursor %d of %v", p.cursor, h.pickerLabels())
	}
	// a redraw with no items (no fields, nothing chosen) does not panic
	h.m.picker = &picker{kind: pickCardFields, project: "p1", cursor: 7}
	h.m.refreshCardFields(h.m.picker)
	if c := h.m.picker.cursor; c < 0 || c >= len(h.m.picker.items) {
		t.Fatalf("cursor %d of %d items", c, len(h.m.picker.items))
	}
	// the whole screen with the chooser open, at small sizes
	for _, sz := range [][2]int{{20, 5}, {40, 8}, {1, 1}} {
		h.send(tea.WindowSizeMsg{Width: sz[0], Height: sz[1]})
		_ = h.m.render()
	}
}

// #259 attack: a chooser read for another project is dropped even when it comes with an
// error, as a project moved to meanwhile must not show the other's choices; the reset and
// width items act on the chooser's own project only.
func TestCardFieldsAttackOtherProjectChooser(t *testing.T) {
	t.Parallel()
	h, st := cardFieldHarness(t)
	m := h.m
	h.key("v", "p")
	p := m.picker
	p.project = "p2" // the chooser belongs to a project we are not in
	h.m.pickCardField(p, pickerItem{value: "field:101"})
	if m.picker != nil {
		t.Error("the chooser of another project stays")
	}
	if got := storedCardFields(t, st, "p2"); got != "" {
		t.Errorf("wrote p2's choice: %q", got)
	}
	if got := storedCardFields(t, st, "p1"); got != "" {
		t.Errorf("wrote p1's choice: %q", got)
	}
}

// #259 attack: not chosen in this project, chosen in another: the other's choice never
// shows on this project's cards (cardFieldsProject mismatch).
func TestCardFieldsAttackChoiceIsPerProject(t *testing.T) {
	t.Parallel()
	h, _ := cardFieldHarness(t)
	m := h.m
	m.cardFields, m.cardFieldsProject = cardChoice{items: fieldItems("102")}, "p2"
	if got := h.taskByGID("t1").fields(); got != "[高]" {
		t.Fatalf("another project's choice showed: %q", got)
	}
	if _, ok := m.chosenCardFields(); ok {
		t.Fatal("chosen for p1")
	}
}

// #259 attack: the one-line card follows the choice, and so do the list's columns (#271).
func TestCardFieldsAttackListRowsFollow(t *testing.T) {
	t.Parallel()
	h, _ := cardFieldHarness(t)
	h.run(h.m.setCardFields("p1", cardChoice{items: []string{}}))
	h.m.board.lines = true
	if s := h.screen(); strings.Contains(s, "[高]") {
		t.Fatalf("one-line card keeps the mark with none chosen:\n%s", s)
	}
	h.run(h.m.setCardFields("p1", cardChoice{items: fieldItems("102")}))
	if s := h.screen(); strings.Contains(s, "[高]") || !strings.Contains(s, "見積:3") {
		t.Fatalf("one-line card with 見積 chosen:\n%s", s)
	}
	h.m.mode = viewList // back to the list
	if h.m.boardActive() {
		t.Fatal("board still active")
	}
	if s := h.screen(); strings.Contains(s, "[高]") || !strings.Contains(s, "見積:3") {
		t.Fatalf("list row does not follow the choice:\n%s", s)
	}
}

// githubDateHarness is the GitHub harness over a Project with a date field 期日 (the item's
// due date, shown on the card already), a date 開始 and a status.
func githubDateHarness(t *testing.T) (*harness, *store.Store) {
	t.Helper()
	ctx := context.Background()
	st := fixtureStore(t)
	gen, err := st.LoginGitHub(ctx)
	if err != nil {
		t.Fatal(err)
	}
	status := ghmodel.ProjectField{ID: "F_S", Name: "Status", Type: ghmodel.FieldSingleSelect, Options: []ghmodel.FieldOption{{ID: "O_T", Name: "Todo"}}}
	due := ghmodel.ProjectField{ID: "F_D", Name: "期日", Type: ghmodel.FieldDate}
	start := ghmodel.ProjectField{ID: "F_B", Name: "開始", Type: ghmodel.FieldDate}
	p := &ghmodel.Project{Spec: "amasok/1", ID: "PVT_1", Owner: "amasok", OwnerKind: ghmodel.OwnerUser, Number: 1,
		Title: "asagao", UpdatedAt: testNow, Fields: []ghmodel.ProjectField{status, due, start}}
	it := ghmodel.ProjectItem{ID: "PVTI_3", Type: ghmodel.ItemDraft, ContentID: "DI_3", Title: "設計を書く", Author: "me",
		Values: map[string]ghmodel.FieldValue{"F_S": {Option: "O_T"}, "F_D": {Date: "2026-11-20"}, "F_B": {Date: "2026-11-01"}}, UpdatedAt: testNow}
	w := readmodel.GitHubProjectWrite{Spec: "amasok/1", Project: p, Round: true, Pass: "p", PassMark: "m", NewPass: true, Complete: true,
		Items: []readmodel.GitHubItemWrite{{Item: it}}}
	state := map[string]string{"viewer_login": "me", "viewer_id": "U_me", "fetched_at": testNow.UTC().Format(time.RFC3339)}
	if _, err := st.SaveGitHub(ctx, gen, readmodel.GitHubSave{State: state, Projects: &readmodel.GitHubProjectsSave{
		Specs: []string{"amasok/1"}, Projects: []readmodel.GitHubProjectWrite{w}}}, testNow); err != nil {
		t.Fatal(err)
	}
	d := onStore(st, Deps{Now: func() time.Time { return testNow }})
	d.App = d.App.WithGitHubScope(app.NewGitHubScope([]string{"amasok/1"}, nil, nil))
	testStores.Store(d.App, st)
	m := New(ctx, d)
	h := &harness{t: t, m: m}
	h.send(windowSize(160, 40))
	h.run(m.Init())
	return h, st
}

// #259 attack: the due field is not offered (the card shows it already); another date is.
func TestCardFieldsAttackGitHubDueNotOffered(t *testing.T) {
	t.Parallel()
	h, _ := githubDateHarness(t)
	h.openGitHubProject("amasok/1")
	h.key("v", "v")
	h.m.board.lines = false
	h.key("v", "p")
	if h.m.picker == nil || h.m.picker.kind != pickCardFields {
		t.Fatalf("no chooser: %s", h.m.status)
	}
	if ids := h.uncheckedCardFields(); !slices.Equal(ids, fieldItems("F_S", "F_B")) {
		t.Fatalf("choices %v, want [F_S F_B]", ids)
	}
	h.cursorToCardField("field:F_B")
	h.key("enter")
	item := h.taskByGID("gh:PVTI_3")
	if got := item.fields(); !strings.Contains(got, "開始:2026-11-01") || strings.Contains(got, "期日") {
		t.Fatalf("card fields %q", got)
	}
}

// #259 attack: a stored choice of GitHub fields, from a hand-edited store, with the due field
// in it: nothing breaks and the other fields show.
func TestCardFieldsAttackGitHubStoredDueField(t *testing.T) {
	t.Parallel()
	h, st := githubDateHarness(t)
	if err := st.SetCardFields(context.Background(), "gh:PVT_1", `{"fields":["F_D","F_B","F_nope"]}`); err != nil {
		t.Fatal(err)
	}
	h.openGitHubProject("amasok/1")
	h.key("v", "v")
	h.m.board.lines = true
	if s := h.screen(); !strings.Contains(s, "開始:2026-11-01") {
		t.Errorf("one-line card lacks the field:\n%s", s)
	}
}

// #259 attack: a GitHub Project that is not fetched yet, or not in the store.
func TestCardFieldsAttackGitHubNotFetched(t *testing.T) {
	t.Parallel()
	h, _, _ := newGitHubHarness(t, 160, 40)
	h.m.showCardFields(cardFieldsMsg{project: h.m.currentProject(), state: app.CardFieldsNotFetched})
	if h.m.picker != nil {
		h.m.picker = nil
	}
	h.openGitHubProject("amasok/9") // a Project without permission: no fields in the store
	h.key("v", "v")
	h.key("v", "p")
	if h.m.picker != nil {
		for _, l := range h.pickerLabels() {
			if strings.ContainsAny(l, "\x1b") {
				t.Errorf("label %q", l)
			}
		}
	}
}

// #259 attack: states of the chooser: the plan item, not fetched and none are disabled
// (cannot be chosen) and name the reason.
func TestCardFieldsAttackStates(t *testing.T) {
	t.Parallel()
	for state, want := range map[app.CardFieldsState]string{
		app.CardFieldsPlan:       "プラン",
		app.CardFieldsNotFetched: "",
		app.CardFieldsNone:       "選べるフィールドがありません",
	} {
		h, _ := cardFieldHarness(t)
		h.m.showCardFields(cardFieldsMsg{project: "p1", state: state})
		p := h.m.picker
		if p == nil {
			t.Fatalf("state %v: no chooser", state)
		}
		var disabled int
		for _, it := range p.items {
			if it.disabled {
				disabled++
			}
		}
		if disabled == 0 {
			t.Errorf("state %v: no disabled item: %v", state, h.pickerLabels())
		}
		if want != "" && !strings.Contains(strings.Join(h.pickerLabels(), "\n"), want) {
			t.Errorf("state %v: labels %v lack %q", state, h.pickerLabels(), want)
		}
		p.cursor = slices.IndexFunc(p.items, func(it pickerItem) bool { return it.disabled })
		h.key("enter") // acting on a disabled item changes nothing
		if got := h.m.cardFields; got.items != nil {
			t.Errorf("state %v: enter chose %v", state, got)
		}
	}
}

// #259 attack (#271): the fields chosen at the chooser are only the ones the project has
// now, in the order shown, the new one last.
func TestCardFieldsAttackOrderAndGone(t *testing.T) {
	t.Parallel()
	h, st := cardFieldHarness(t)
	if err := st.SetCardFields(context.Background(), "p1", `{"fields":["103","999","101"]}`); err != nil {
		t.Fatal(err)
	}
	h.run(h.m.loadTasks())
	h.key("v", "p")
	h.cursorToCardField("field:102")
	h.key("enter")
	if got := storedCardFields(t, st, "p1"); got != storedChoice(withWords("103", "101", "102")...) {
		t.Fatalf("stored %s", got)
	}
}
