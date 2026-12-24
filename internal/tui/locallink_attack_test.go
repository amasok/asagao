package tui

import (
	"context"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/amasok/asagao/internal/asana/model"
	"github.com/amasok/asagao/internal/domain/desk"
	"github.com/amasok/asagao/internal/store"
)

// Attacks on references in local projects, in the TUI (Issue #313 段 3, design.md 5・6・9
// 章): no road from a reference (or an Asana subtask opened under one) to an Asana move or
// delete in the outbox, whatever the key and wherever it is pressed.

type linkAtk struct {
	h      *harness
	st     *store.Store
	p      string   // local project 窓口
	secs   []string // its sections: 今週, あとで
	local  string   // gid of the local task 計測の手順を決める (in 今週)
	before int      // outbox entries when the project was opened
}

// linkAttackHarness is linkHarness with the local task's gid, and with the tasks of
// missing (gids) gone from the cache (so their references are "not found").
func linkAttackHarness(t *testing.T, missing ...string) *linkAtk {
	t.Helper()
	st := fixtureStore(t)
	addSubtasks(t, st)
	w := newDeskWriter(t, st, desk.ByCLI, testNow.Add(-time.Hour))
	p := w.project("窓口")
	ctx := context.Background()
	for _, n := range []string{"今週", "あとで"} {
		if _, err := w.d.CreateSection(ctx, p, n, model.Position{}); err != nil {
			t.Fatal(err)
		}
	}
	pr, err := st.DeskProject(ctx, p)
	if err != nil {
		t.Fatal(err)
	}
	var secs []string
	for _, s := range pr.Sections {
		secs = append(secs, s.GID)
	}
	local := w.task(desk.NewTask{ProjectGID: p, Name: "計測の手順を決める", SectionGID: secs[0]})
	if _, err := w.d.LinkTasks(ctx, []string{"t2", "t3"}, p, "今週"); err != nil {
		t.Fatal(err)
	}
	if _, err := w.d.LinkTasks(ctx, []string{"t1"}, p, "あとで"); err != nil {
		t.Fatal(err)
	}
	if len(missing) > 0 {
		if _, err := st.DeleteGoneTasks(ctx, missing); err != nil {
			t.Fatal(err)
		}
	}
	h := deskHarness(t, st, 140, 40)
	h.openDeskProject("窓口")
	return &linkAtk{h: h, st: st, p: p, secs: secs, local: local, before: opsCount(t, st)}
}

func (a *linkAtk) noOutbox(t *testing.T, what string) {
	t.Helper()
	if n := opsCount(t, a.st); n != a.before {
		ops, _ := a.st.ListOps(context.Background())
		t.Fatalf("%s: %d entries queued for Asana: %+v (status %q)", what, n-a.before, ops, a.h.m.status)
	}
}

// goes through every confirmation still open (y / the first non-cancel item) so that a
// road to Asana would show up in the outbox.
func (a *linkAtk) confirmAnything() {
	h := a.h
	if h.m.picker != nil {
		if len(h.m.picker.items) > 1 {
			h.m.picker.cursor = len(h.m.picker.items) - 1
			h.key("enter")
		}
	}
	if h.m.picker != nil {
		h.key("esc")
	}
	h.key("y")
}

func TestLinkAttackMoveKeysQueueNothing(t *testing.T) {
	for _, name := range []string{"転居届を出す", "ソファを買う"} {
		a := linkAttackHarness(t)
		a.h.selectTaskNamed(name)
		a.h.key("m", "m")
		a.h.pickLabel("あとで")
		a.confirmAnything()
		a.noOutbox(t, "m on "+name)
	}
}

func TestLinkAttackMarkedMixedBulkMove(t *testing.T) {
	a := linkAttackHarness(t)
	h := a.h
	h.selectTaskNamed("ソファを買う")
	h.key("l") // opens サイズを測る, 予算を決める
	h.markRows(a.local, "t2", "t1", "t1a", "t1b")
	h.key("m", "m")
	h.pickLabel("あとで")
	if s := h.screen(); !strings.Contains(s, "移せ") {
		t.Errorf("the ask does not say the opened subtasks are left out:\n%s", s)
	}
	h.key("y")
	a.noOutbox(t, "bulk m with local, references and opened subtasks")
	if got := linkSectionOf(t, a.st, a.p, "t2"); got != a.secs[len(a.secs)-1] {
		t.Errorf("t2 in %q, want あとで (status %q)", got, h.m.status)
	}
	// the local task moved too
	pr, err := a.st.DeskProject(context.Background(), a.p)
	if err != nil {
		t.Fatal(err)
	}
	_ = pr
	// the opened subtasks are not listed anywhere
	for _, g := range []string{"t1a", "t1b"} {
		if got := linkSectionOf(t, a.st, a.p, g); got != "" {
			t.Errorf("subtask %s became a reference in %q", g, got)
		}
	}
	if _, err := a.st.GetTask(context.Background(), "t1a"); err != nil {
		t.Errorf("t1a: %v", err)
	}
}

func TestLinkAttackMarkedOnlySubtasksBulkMoveRefused(t *testing.T) {
	a := linkAttackHarness(t)
	h := a.h
	h.selectTaskNamed("ソファを買う")
	h.key("l")
	h.markRows("t1a", "t1b")
	h.key("m", "m")
	if h.m.picker != nil {
		h.pickLabel("あとで")
	}
	h.confirmAnythingNoPicker()
	a.noOutbox(t, "bulk m of opened subtasks only")
	for _, g := range []string{"t1a", "t1b"} {
		if got := linkSectionOf(t, a.st, a.p, g); got != "" {
			t.Errorf("subtask %s listed in %q", g, got)
		}
	}
}

func (h *harness) confirmAnythingNoPicker() {
	if h.m.picker != nil {
		h.key("esc")
	}
	h.key("y")
}

func TestLinkAttackSpaceZOnReferenceNeverDeletesInAsana(t *testing.T) {
	a := linkAttackHarness(t)
	h := a.h
	h.selectTaskNamed("転居届を出す")
	h.key("d")
	s := h.screen()
	if strings.Contains(s, "Asana から消します") || !strings.Contains(s, "外しますか") {
		t.Fatalf("not the take-off question:\n%s", s)
	}
	// the default, and Enter without moving the cursor, change nothing
	h.key("enter")
	if got := linkSectionOf(t, a.st, a.p, "t2"); got == "" {
		t.Fatal("the default (やめる) took it off")
	}
	a.noOutbox(t, "space Z default")
	// with a mark on the row too
	h.markRows("t2")
	h.key("d")
	if s := h.screen(); !strings.Contains(s, "「窓口」から外すだけです (Asana のタスクは変わりません)") {
		t.Fatalf("d with a reference marked:\n%s", s)
	}
	h.pickLabel("削除する")
	if got := linkSectionOf(t, a.st, a.p, "t2"); got != "" {
		t.Errorf("t2 still listed in %q", got)
	}
	a.noOutbox(t, "d (marked)")
	if _, err := a.st.GetTask(context.Background(), "t2"); err != nil {
		t.Fatalf("t2 gone: %v", err)
	}
}

func TestLinkAttackTildeOfReferenceHasNoMoveMarkedToo(t *testing.T) {
	a := linkAttackHarness(t)
	h := a.h
	h.markRows("t2", "t3", a.local)
	h.key("m", "l")
	if h.m.picker != nil {
		for _, it := range h.m.picker.items {
			if it.label == tDeskMove.In(h.m.lang) {
				t.Fatalf("~ with references marked offers the move: %+v", h.m.picker.items)
			}
		}
	}
	a.noOutbox(t, "~")
	h.key("esc")
}

func TestLinkAttackTildeOnOpenedSubtaskHasNoMove(t *testing.T) {
	a := linkAttackHarness(t)
	h := a.h
	h.selectTaskNamed("ソファを買う")
	h.key("l")
	h.selectTaskNamed("サイズを測る")
	h.key("m", "l")
	if h.m.picker == nil {
		t.Fatalf("~ opened nothing: %q", h.m.status)
	}
	for _, it := range h.m.picker.items {
		if it.label == tDeskMove.In(h.m.lang) {
			t.Fatalf("~ on an opened subtask offers the move: %+v", h.m.picker.items)
		}
	}
	a.noOutbox(t, "~ on a subtask")
}

func TestLinkAttackDetailOfReferenceHasNoAsanaMoveOrDelete(t *testing.T) {
	a := linkAttackHarness(t)
	h := a.h
	h.selectTaskNamed("転居届を出す")
	h.key("enter")
	if h.m.detail.task == nil {
		t.Fatalf("no detail:\n%s", h.screen())
	}
	// what m offers and d, from the detail
	for _, k := range [][]string{{"m", "m"}, {"m", "u"}, {"m", "l"}, {"d"}} {
		if h.m.detail.task == nil || h.m.focus != paneDetail { // (closed by the one before)
			h.selectTaskNamed("ソファを買う")
			h.key("enter")
		}
		h.key(k...)
		if h.m.picker != nil {
			for _, it := range h.m.picker.items {
				if it.label == tDeskMove.In(h.m.lang) {
					t.Fatalf("%v: the move is offered", k)
				}
			}
			if strings.Contains(h.screen(), "Asana から消します") {
				t.Fatalf("%v: asks to delete in Asana:\n%s", k, h.screen())
			}
			a.confirmAnything()
		}
		a.noOutbox(t, "detail "+strings.Join(k, ""))
	}
	if _, err := a.st.GetTask(context.Background(), "t2"); err != nil {
		t.Fatalf("t2 gone: %v", err)
	}
}

func TestLinkAttackOpenedSubtaskMoveAndDelete(t *testing.T) {
	a := linkAttackHarness(t)
	h := a.h
	h.selectTaskNamed("ソファを買う")
	h.key("l")
	h.selectTaskNamed("予算を決める")
	// m and the detail's m
	h.key("m", "m")
	if h.m.picker != nil || !strings.Contains(h.m.status, "Asana のサブタスクは移せません") {
		t.Fatalf("m: picker %v status %q", h.m.picker, h.m.status)
	}
	h.key("enter")
	h.key("m", "m")
	if h.m.picker != nil || !strings.Contains(h.m.status, "Asana のサブタスクは移せません") { // (design 5 章: refused up front)
		t.Fatalf("m in the subtask's detail: picker %v status %q", h.m.picker, h.m.status)
	}
	a.noOutbox(t, "subtask m")
	h.key("esc")
	// space Z says it is Asana's delete; answering やめる queues nothing
	h.selectTaskNamed("予算を決める")
	h.key("d")
	if !strings.Contains(h.screen(), "Asana から消します") {
		t.Fatalf("no words saying it deletes in Asana:\n%s", h.screen())
	}
	h.key("enter") // the default must be 'cancel'
	a.noOutbox(t, "space Z on a subtask, default answer")
}

func TestLinkAttackBoardHLQueueNothing(t *testing.T) {
	a := linkAttackHarness(t)
	h := a.h
	h.key("v", "v")
	if !h.m.boardActive() {
		t.Fatalf("no board:\n%s", h.screen())
	}
	moved := false
	for i := 0; i < 40 && !moved; i++ {
		if t0 := h.m.selectedTask(); t0 != nil && (t0.GID == "t2" || t0.GID == "t3") {
			moved = true
			break
		}
		h.key("j")
		if i%4 == 3 {
			h.key("l")
		}
	}
	if !moved {
		t.Skipf("could not put the cursor on a reference card:\n%s", h.screen())
	}
	g := h.m.selectedTask().GID
	before := linkSectionOf(t, a.st, a.p, g)
	h.moveCardTo("あとで")
	a.noOutbox(t, "board m m")
	if now := linkSectionOf(t, a.st, a.p, g); now == before || now != a.secs[len(a.secs)-1] {
		t.Errorf("%s in %q, was in %q: want あとで (status %q)", g, now, before, h.m.status)
	}
}

func TestLinkAttackMissingReference(t *testing.T) {
	a := linkAttackHarness(t, "t2")
	h := a.h
	s := h.screen()
	if !strings.Contains(s, "(Asana に見つかりません)") || !strings.Contains(s, "転居届を出す") {
		t.Fatalf("missing reference not shown:\n%s", s)
	}
	h.selectTaskNamed("転居届を出す")
	for _, k := range []string{"x", "e", "@", "c"} {
		h.m.status = ""
		h.key(k)
		if !strings.Contains(h.m.status, "見つかりません") {
			t.Errorf("%s on a missing reference: not refused with a reason (status %q)", k, h.m.status)
		}
		a.noOutbox(t, "key "+k+" on a missing reference")
		if h.m.picker != nil || h.m.prompt.mode != promptNone {
			t.Errorf("%s opened something on a missing reference (status %q)", k, h.m.status)
			h.key("esc")
		}
	}
	if !strings.Contains(h.m.status, "見つかりません") && !strings.Contains(h.m.status, "Asana") {
		t.Errorf("no word of why: %q", h.m.status)
	}
	// m moves its section (this computer only)
	h.key("m", "m")
	h.pickLabel("あとで")
	if got := linkSectionOf(t, a.st, a.p, "t2"); got != a.secs[len(a.secs)-1] {
		t.Errorf("m: t2 in %q (status %q)", got, h.m.status)
	}
	a.noOutbox(t, "m on a missing reference")
	// ~ offers only taking it off
	h.selectTaskNamed("転居届を出す")
	h.key("m", "l")
	if h.m.picker == nil {
		t.Fatalf("~: %q", h.m.status)
	}
	for _, it := range h.m.picker.items {
		if it.label == tDeskMove.In(h.m.lang) || it.label == tDeskCopyOnly.In(h.m.lang) || it.label == tLinkMenu.F(h.m.lang, markLocal) {
			t.Errorf("~ on a missing reference offers %q", it.label)
		}
	}
	h.key("q", "q")
	// d takes it off, asks first
	h.key("d")
	if h.m.picker == nil || strings.Contains(h.screen(), "Asana から消します") {
		t.Fatalf("space Z on a missing reference: picker %v\n%s", h.m.picker, h.screen())
	}
	h.pickLabel("外す")
	if got := linkSectionOf(t, a.st, a.p, "t2"); got != "" {
		t.Errorf("still listed in %q", got)
	}
	a.noOutbox(t, "space Z on a missing reference")
}

// A marked task that leaves the list while the local project, or its section, is chosen is
// not listed there; one task marked and gone lists nothing.
func TestLinkAttackMarkedAreThoseStillListed(t *testing.T) {
	for _, c := range []struct {
		name  string
		marks []string
		gone  func(h *harness)
		want  []string
	}{
		{"at the project", []string{"t1", "t3", "t4"}, func(h *harness) {
			h.dropFromList("t3")
			h.pickLabel("倉庫")
		}, []string{"t1", "t4"}},
		{"at the section", []string{"t1", "t3", "t4"}, func(h *harness) {
			h.pickLabel("倉庫")
			h.dropFromList("t3")
		}, []string{"t1", "t4"}},
		{"back at the project", []string{"t1", "t3", "t4"}, func(h *harness) {
			h.pickLabel("倉庫")
			h.dropFromList("t3")
			h.key("esc")
			h.pickLabel("倉庫")
		}, []string{"t1", "t4"}},
		{"the only one", []string{"t3"}, func(h *harness) {
			h.pickLabel("倉庫")
			h.dropFromList("t3")
		}, nil},
	} {
		_, st, _, _ := linkHarness(t)
		w := newDeskWriter(t, st, desk.ByCLI, testNow.Add(-time.Hour))
		p := w.project("倉庫")
		w.section(p, "棚")
		w.section(p, "床")
		h := deskHarness(t, st, 140, 50)
		h.openScopeOf("p1")
		h.markRows(c.marks...)
		if len(c.marks) > 1 {
			h.key("m", "l")
		} else { // (without the window of m, which would close with its only task)
			h.run(h.m.startLink(*h.m.actionTask()))
		}
		if h.m.picker == nil {
			t.Fatalf("%s: no chooser (%s)", c.name, h.m.status)
		}
		c.gone(h)
		h.pickLabel("棚")
		ls, err := st.DeskLinksOf(context.Background(), p)
		if err != nil {
			t.Fatal(err)
		}
		var got []string
		for _, l := range ls {
			got = append(got, l.TaskGID)
		}
		slices.Sort(got)
		if !slices.Equal(got, c.want) {
			t.Errorf("%s: listed %v, want %v (%s)", c.name, got, c.want, h.m.status)
		}
		if c.want == nil && h.m.status != tBulkGone.In(h.m.lang) {
			t.Errorf("%s: status %q", c.name, h.m.status)
		}
	}
}

// "List in a local project (N marked)" is for the marked ones: with all of them gone before
// it is chosen, the task the confirmation is of is not listed in their place.
func TestLinkAttackMarkedGoneBeforeListing(t *testing.T) {
	_, st, _, _ := linkHarness(t)
	h := deskHarness(t, st, 140, 50)
	h.openScopeOf("p1")
	h.markRows("t3")
	h.m.selectInList("t4")
	h.run(h.m.startDeskCopy())
	if h.m.picker == nil {
		t.Fatalf("no confirmation (%s)", h.m.status)
	}
	h.dropFromList("t3")
	h.pickLabel(tLinkMenuMarked.N(h.m.lang, 1, markLocal, 1))
	if h.m.picker != nil || h.m.status != tBulkGone.In(h.m.lang) {
		t.Errorf("chooser %+v, status %q", h.m.picker, h.m.status)
	}
}

// The same with all of them gone while the local projects are read: no chooser opens, whose
// choice would list nothing.
func TestLinkAttackMarkedGoneWhileReading(t *testing.T) {
	_, st, _, _ := linkHarness(t)
	newDeskWriter(t, st, desk.ByCLI, testNow.Add(-time.Hour)).project("倉庫")
	h := deskHarness(t, st, 140, 50)
	h.openScopeOf("p1")
	h.markRows("t3")
	read := h.m.startLink(*h.m.actionTask())
	h.dropFromList("t3")
	h.run(read)
	if h.m.picker != nil || h.m.status != tBulkGone.In(h.m.lang) {
		t.Errorf("chooser %+v, status %q", h.m.picker, h.m.status)
	}
}

func TestLinkAttackTildeOnlineNeverOffersMove(t *testing.T) {
	a := linkAttackHarness(t)
	h := a.h
	syncer, _ := fakeTaskAsana(t, a.st)
	goOnline(h.m, syncer)
	h.selectTaskNamed("転居届を出す")
	h.key("m", "l")
	if h.m.picker == nil {
		t.Fatalf("~: %q", h.m.status)
	}
	for _, it := range h.m.picker.items {
		if it.label == tDeskMove.In(h.m.lang) {
			t.Fatalf("online ~ on a reference offers the move: %+v", h.m.picker.items)
		}
	}
	h.key("esc")
	h.selectTaskNamed("ソファを買う")
	h.key("l")
	h.selectTaskNamed("サイズを測る")
	h.key("m", "l")
	if h.m.picker == nil {
		t.Fatalf("~ on a subtask: %q", h.m.status)
	}
	for _, it := range h.m.picker.items {
		if it.label == tDeskMove.In(h.m.lang) {
			t.Fatalf("online ~ on an opened subtask offers the move: %+v", h.m.picker.items)
		}
	}
}

func TestLinkAttackMissingReferenceEnterOffline(t *testing.T) {
	a := linkAttackHarness(t, "t2")
	h := a.h
	h.selectTaskNamed("転居届を出す")
	h.key("enter")
	if h.m.detail.task != nil && h.m.detail.task.GID == "t2" && h.m.detail.task.Name != "" && !h.m.detail.task.Missing {
		t.Fatalf("a task out of the cache opened a detail:\n%s", h.screen())
	}
	a.noOutbox(t, "enter on a missing reference")
}

func TestLinkAttackMissingDimmedKeysMarked(t *testing.T) {
	// a missing reference marked with others: bulk x must not send it anywhere
	a := linkAttackHarness(t, "t2")
	h := a.h
	h.markRows("t3", "t2")
	h.key("x")
	h.key("y")
	for _, op := range h.ops() {
		if op.TaskGID == "t2" {
			t.Fatalf("a bulk change reached the missing task: %+v", op)
		}
	}
}
