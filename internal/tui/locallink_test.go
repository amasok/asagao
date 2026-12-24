package tui

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/amasok/asagao/internal/asana/model"
	"github.com/amasok/asagao/internal/domain/desk"
	"github.com/amasok/asagao/internal/store"
)

// Asana tasks listed in local projects by reference, in the TUI (Issue #313, design-tests.md
// 16): the ⇢ rows in the local sections, m / space Z / x / ~ on them, and the Asana subtask
// opened under one.

// linkHarness is a TUI over the fixture with local project 窓口 (sections 今週 and あとで)
// holding a local task, and ソファを買う (t1, with subtasks) listed in あとで, 転居届を出す (t2)
// in 今週; the list of 窓口 is open.
func linkHarness(t *testing.T) (*harness, *store.Store, string, []string) {
	t.Helper()
	st := fixtureStore(t)
	addSubtasks(t, st)
	w := newDeskWriter(t, st, desk.ByCLI, testNow.Add(-time.Hour))
	p := w.project("窓口")
	if _, err := w.d.CreateSection(context.Background(), p, "今週", model.Position{}); err != nil {
		t.Fatal(err)
	}
	if _, err := w.d.CreateSection(context.Background(), p, "あとで", model.Position{}); err != nil {
		t.Fatal(err)
	}
	pr, err := st.DeskProject(context.Background(), p)
	if err != nil {
		t.Fatal(err)
	}
	var secs []string
	for _, s := range pr.Sections {
		secs = append(secs, s.GID)
	}
	w.task(desk.NewTask{ProjectGID: p, Name: "計測の手順を決める"})
	if _, err := w.d.LinkTasks(context.Background(), []string{"t2"}, p, "今週"); err != nil {
		t.Fatal(err)
	}
	if _, err := w.d.LinkTasks(context.Background(), []string{"t1"}, p, "あとで"); err != nil {
		t.Fatal(err)
	}
	h := deskHarness(t, st, 140, 40)
	h.openDeskProject("窓口")
	return h, st, p, secs
}

func opsCount(t *testing.T, st *store.Store) int {
	t.Helper()
	ops, err := st.ListOps(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	return len(ops)
}

func linkSectionOf(t *testing.T, st *store.Store, project, task string) string {
	t.Helper()
	ls, err := st.DeskLinksOf(context.Background(), project)
	if err != nil {
		t.Fatal(err)
	}
	for _, l := range ls {
		if l.TaskGID == task {
			return l.SectionGID
		}
	}
	return ""
}

func TestLocalLinkRowsInLocalSections(t *testing.T) {
	h, _, _, _ := linkHarness(t)
	s := h.screen()
	week, later := strings.Index(s, "今週"), strings.Index(s, "あとで")
	move, sofa := strings.Index(s, "⇢ ☐ 転居届を出す"), strings.Index(s, "⇢ ☐ ソファを買う")
	if week < 0 || later < 0 || move < 0 || sofa < 0 {
		t.Fatalf("rows or sections missing:\n%s", s)
	}
	if !(week < move && move < later && later < sofa) {
		t.Fatalf("references not grouped by their local sections:\n%s", s)
	}
	if !strings.Contains(s, "新居プロジェクト") {
		t.Errorf("no Asana project name by a reference:\n%s", s)
	}
}

func TestLocalLinkMoveChangesSectionOnly(t *testing.T) {
	h, st, p, secs := linkHarness(t)
	before := opsCount(t, st)
	h.selectTaskNamed("転居届を出す")
	h.key("m", "m")
	h.pickLabel("あとで")
	if got := linkSectionOf(t, st, p, "t2"); got != secs[len(secs)-1] {
		t.Fatalf("section %q, want あとで (%v); status %q", got, secs, h.m.status)
	}
	if n := opsCount(t, st); n != before {
		t.Fatalf("m on a reference queued %d entries for Asana", n-before)
	}
}

func TestLocalLinkSpaceZTakesItOff(t *testing.T) {
	h, st, p, _ := linkHarness(t)
	before := opsCount(t, st)
	h.selectTaskNamed("転居届を出す")
	h.key("d")
	if h.m.picker == nil || !strings.Contains(h.screen(), "この窓口から外しますか") {
		t.Fatalf("no confirmation to take it off:\n%s", h.screen())
	}
	if h.m.picker.cursor != 0 || h.m.picker.items[0].value != "" {
		t.Fatalf("the default is not やめる: %+v", h.m.picker.items)
	}
	h.pickLabel("外す")
	if got := linkSectionOf(t, st, p, "t2"); got != "" {
		t.Fatalf("still listed (status %q)", h.m.status)
	}
	if n := opsCount(t, st); n != before {
		t.Fatalf("space Z on a reference queued %d entries for Asana", n-before)
	}
	if _, err := st.GetTask(context.Background(), "t2"); err != nil {
		t.Fatalf("the Asana task is gone: %v", err)
	}
}

func TestLocalLinkCompleteGoesToAsana(t *testing.T) {
	h, st, _, _ := linkHarness(t)
	before := opsCount(t, st)
	h.selectTaskNamed("転居届を出す")
	h.key("x")
	if n := opsCount(t, st); n != before+1 {
		t.Fatalf("x queued %d entries, want 1 (status %q)", n-before, h.m.status)
	}
	h.chooseFilter(filterAll)
	if s := norm(itemOf(t, h.screen(), "☑ 転居届を出す")); !strings.Contains(s, "↑ 未送信") {
		t.Errorf("the reference does not say it is not sent:\n%s", s)
	}
}

func TestLocalLinkTildeHasNoMove(t *testing.T) {
	h, _, _, _ := linkHarness(t)
	h.selectTaskNamed("転居届を出す")
	h.key("m", "l")
	if h.m.picker == nil {
		t.Fatalf("~ opened nothing (status %q)", h.m.status)
	}
	var values []string
	for _, it := range h.m.picker.items {
		values = append(values, it.value)
		if it.value == deskMoveFromAsana {
			t.Fatalf("~ on a reference offers the move (a delete in Asana): %+v", h.m.picker.items)
		}
	}
	if !strings.Contains(strings.Join(values, ","), deskUnlinkHere) || !strings.Contains(strings.Join(values, ","), deskLinkTo) {
		t.Fatalf("~ lacks listing or taking off: %v", values)
	}
}

func TestLocalLinkOpenedSubtaskRefusesMoveAndDeletesInAsanaOnlyAsked(t *testing.T) {
	h, st, _, _ := linkHarness(t)
	before := opsCount(t, st)
	h.selectTaskNamed("ソファを買う")
	h.key("l") // open its subtasks
	h.selectTaskNamed("サイズを測る")
	h.key("m", "m")
	if h.m.picker != nil || !strings.Contains(h.m.status, "Asana のサブタスクは移せません") {
		t.Fatalf("m on an opened subtask: picker %v status %q", h.m.picker, h.m.status)
	}
	h.key("d")
	if s := h.screen(); !strings.Contains(s, "Asana から消します") {
		t.Fatalf("space Z on an opened subtask does not say it deletes in Asana:\n%s", s)
	}
	h.key("esc")
	if n := opsCount(t, st); n != before {
		t.Fatalf("queued %d entries", n-before)
	}
}

// Online (where the move is offered elsewhere), ~ on a reference and on an Asana subtask
// opened under one never offers it (design.md 5 章).
func TestLocalLinkTildeHasNoMoveOnline(t *testing.T) {
	h, st, _, _ := linkHarness(t)
	syncer, _ := fakeTaskAsana(t, st)
	goOnline(h.m, syncer)
	for _, name := range []string{"ソファを買う", "サイズを測る"} {
		h.selectTaskNamed("ソファを買う")
		if name != "ソファを買う" && !h.m.list.expanded["t1"] {
			h.key("l")
		}
		h.selectTaskNamed(name)
		h.key("m", "l")
		if h.m.picker == nil {
			t.Fatalf("%s: ~ opened nothing (status %q)", name, h.m.status)
		}
		for _, it := range h.m.picker.items {
			if it.value == deskMoveFromAsana {
				t.Fatalf("%s: ~ offers the move online: %+v", name, h.m.picker.items)
			}
		}
		h.key("esc")
	}
}

// A reference taken off while its detail is open: space Z there says so, and never opens
// Asana's delete.
func TestLocalLinkSpaceZAfterUnlinkInDetail(t *testing.T) {
	h, st, p, _ := linkHarness(t)
	h.selectTaskNamed("転居届を出す")
	h.key("enter")
	if _, _, err := h.m.deps.App.Desk(h.m.deps.Now).UnlinkTasks(context.Background(), []string{"t2"}, p); err != nil {
		t.Fatal(err)
	}
	before := opsCount(t, st)
	h.key("d")
	if s := h.screen(); strings.Contains(s, "Asana から消します") || (h.m.picker != nil && h.m.picker.kind == pickDeleteTask) {
		t.Fatalf("Asana's delete offered for a reference taken off:\n%s", s)
	}
	if !strings.Contains(h.m.status, "もうこの窓口に並べていません") {
		t.Errorf("status %q", h.m.status)
	}
	if n := opsCount(t, st); n != before {
		t.Fatalf("queued %d entries", n-before)
	}
}

// A search from a local project lists from everywhere: its keys are not the local
// project's.
func TestLocalLinkSearchIsNotTheLocalScreen(t *testing.T) {
	h, _, _, _ := linkHarness(t)
	h.m.search.query = "電気"
	if _, ok := h.m.localScope(); ok {
		t.Fatal("a search counts as the local project's screen")
	}
}

func TestLocalLinkListFromAsanaProject(t *testing.T) {
	h, st, p, secs := linkHarness(t)
	h.openProject("p1")
	h.selectTaskNamed("電気の契約")
	h.key("m", "l")
	h.pickLabel("⌂ ローカルのプロジェクトに並べる")
	h.pickLabel("⌂ 窓口")
	h.pickLabel("今週")
	if got := linkSectionOf(t, st, p, "t3"); got != secs[len(secs)-2] {
		t.Fatalf("t3 in %q, want 今週 (status %q)", got, h.m.status)
	}
	if !strings.Contains(h.m.status, "Asana には送りません") {
		t.Errorf("status %q", h.m.status)
	}
	h.selectTaskNamed("電気の契約")
	h.key("enter")
	if s := h.screen(); !strings.Contains(s, "窓口 / 今週") {
		t.Errorf("the detail does not show the local project:\n%s", s)
	}
}
