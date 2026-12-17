package tui

import (
	"context"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/amasok/asagao/internal/app"
	"github.com/amasok/asagao/internal/asana"
	"github.com/amasok/asagao/internal/domain/desk"
	"github.com/amasok/asagao/internal/readmodel"
	"github.com/amasok/asagao/internal/store"
)

// Issue #151 段 2b (design 3 章): local-only tasks placed in an Asana project, in the
// TUI's list and board ("新居プロジェクト" p1, sections s1 家具 and s2 手続き).

// placedHarness has an agent's local-only task in 家具 (after ソファを買う, t1) and the
// user's in 手続き.
func placedHarness(t *testing.T) (*harness, *store.Store, string, string) {
	t.Helper()
	st := fixtureStore(t)
	ai := newDeskWriter(t, st, "mcp:claude-code", testNow.Add(-5*time.Minute))
	plan := ai.task(desk.NewTask{Name: "計測の手順を決める", ProjectGID: "p1", SectionGID: "s1"})
	mine := ai.task(desk.NewTask{Name: "前の比較表", ProjectGID: "p1", SectionGID: "s2"})
	h := deskHarness(t, st, 160, 40)
	h.openScopeOf("p1")
	return h, st, plan, mine
}

// lineOf is the screen's line with s in it ("" for none).
func (h *harness) lineOf(s string) string {
	for _, l := range strings.Split(h.screen(), "\n") {
		if strings.Contains(l, s) {
			return l
		}
	}
	return ""
}

func TestPlacedListedInAsanaProject(t *testing.T) {
	h, _, plan, mine := placedHarness(t)
	// After the Asana tasks of their sections, marked ⌂; counted apart.
	got := h.visibleGIDs()
	if i, j := slices.Index(got, "t1"), slices.Index(got, plan); i < 0 || j != i+1 {
		t.Errorf("家具: %v", got)
	}
	if i, j := slices.Index(got, "t4"), slices.Index(got, mine); i < 0 || j != i+1 {
		t.Errorf("手続き: %v", got)
	}
	if l := norm(itemOf(t, h.screen(), "計測の手順を決める")); !strings.Contains(l, "☐ ⌂ 計測の手順を決める") || !strings.Contains(l, "AI") {
		t.Errorf("the row: %q", l)
	}
	if l := h.lineOf("ソファを買う"); strings.Contains(l, "☐ ⌂") {
		t.Errorf("an Asana task's row: %q", l)
	}
	if !strings.Contains(h.screen(), "タスク (6 ⌂2)") {
		t.Errorf("the title:\n%s", h.screen())
	}
	if side := norm(strings.Join(h.sidebar(), "\n")); !strings.Contains(side, "新居プロジェクト ⌂2") {
		t.Errorf("sidebar:\n%s", side)
	}
	// The board: cards with ⌂, counts per column.
	h.key("v")
	if !h.m.boardActive() {
		t.Fatal("v did not show the board")
	}
	s := norm(h.screen())
	for _, want := range []string{"家具 (2 ⌂1)", "手続き (4 ⌂1)", "⌂ 計測の手順を決める"} {
		if !strings.Contains(s, want) {
			t.Errorf("the board lacks %q:\n%s", want, h.screen())
		}
	}
	if len(h.ops()) != 0 {
		t.Errorf("ops: %+v", h.ops())
	}
}

// A section gone from the project: its local-only tasks are in a group of their own, last,
// named as last known; the board's column takes no card.
func TestPlacedSectionNotFound(t *testing.T) {
	h, st, _, mine := placedHarness(t)
	ctx := context.Background()
	if err := st.ReplaceSections(ctx, "p1", []asana.Section{{GID: "s1", Name: "家具"}}); err != nil {
		t.Fatal(err)
	}
	h.run(h.m.loadScopes())
	h.run(h.m.loadTasks())
	headers := h.headers()
	if len(headers) == 0 || headers[len(headers)-1] != "⌂ セクションが見つかりません（元: 手続き）" {
		t.Fatalf("headers: %v", headers)
	}
	h.key("v")
	cols := h.m.boardColumns()
	last := cols[len(cols)-1]
	if !strings.HasPrefix(last.Name, "⌂ セクションが見つかりません") || len(last.tasks) != 1 || last.tasks[0].GID != mine || last.Settable {
		t.Fatalf("columns: %v", h.columns())
	}
	if got := h.columns(); !slices.Equal(got, []string{"家具 **", "その他 ***", "⌂ セクションが見つかりません（元: 手続き） *"}) {
		t.Errorf("columns: %v (Asana's tasks of the gone section are under その他, as before)", got)
	}
	// No card is moved there: L from the column before it stays.
	h.m.selectInBoard("t1")
	before := len(h.ops())
	h.key("L")
	if len(h.ops()) != before {
		t.Errorf("t1 was moved: %+v", h.ops())
	}
	// Its card can be moved out, to a section of the project.
	h.m.selectInBoard(mine)
	h.key("H")
	h.key("H")
	if r, err := st.DeskTaskRecord(ctx, mine); err != nil || r.SectionGID != "s1" {
		t.Errorf("moved out: %+v %v", r, err)
	}
}

// a in an Asana project: Asana every time, tab switches to the desk.
func TestPlacedAddWithTab(t *testing.T) {
	h, st, _, _ := placedHarness(t)
	ctx := context.Background()
	h.selectTaskNamed("ソファを買う") // (in 家具)
	h.key("a")
	if !strings.Contains(h.screen(), "Asana に追加 ▸") {
		t.Fatalf("a:\n%s", h.screen())
	}
	h.key("tab")
	if !strings.Contains(h.screen(), "⌂ ローカルに追加 ▸") {
		t.Fatalf("tab:\n%s", h.screen())
	}
	h.typeText("見積もりの下書き 明日")
	h.key("enter")
	tasks, err := st.DeskTasks(ctx, readmodel.TaskFilter{ProjectGID: "p1", SectionGID: "s1"})
	if err != nil {
		t.Fatal(err)
	}
	if len(tasks) != 2 || tasks[1].Name != "見積もりの下書き" || tasks[1].DueOn != testNow.AddDate(0, 0, 1).Format(time.DateOnly) {
		t.Fatalf("made: %+v", tasks)
	}
	if !strings.Contains(h.m.status, "ローカルに追加しました（Asana には送りません）") || len(h.ops()) != 0 {
		t.Errorf("status %q ops %+v", h.m.status, h.ops())
	}
	// Not remembered: Asana again.
	h.key("a")
	if s := h.screen(); !strings.Contains(s, "Asana に追加 ▸") || strings.Contains(s, "ローカルに追加 ▸") {
		t.Fatalf("a again:\n%s", s)
	}
	h.typeText("Asana のタスク")
	h.key("enter")
	if len(h.ops()) != 1 {
		t.Errorf("ops: %+v", h.ops())
	}

	// S on an Asana task: tab makes a local-only subtask of it.
	h.key("g")
	h.selectTaskNamed("ソファを買う")
	h.key("S")
	h.key("tab")
	h.typeText("採寸する")
	h.key("enter")
	a, err := st.DeskAnchored(ctx, "t1", 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(a.Subtasks) != 1 || a.Subtasks[0].Name != "採寸する" || len(h.ops()) != 1 {
		t.Errorf("anchored %+v ops %+v", a.Subtasks, h.ops())
	}
}

// Made offline (local:…, not sent yet): not a place. S on such an Asana task offers no
// switch; a / tab on a task of a section made offline places it in the first section.
func TestPlacedNotOnUnsent(t *testing.T) {
	h, st, _, _ := placedHarness(t)
	ctx := context.Background()
	sec, err := h.m.deps.App.Sections(func() time.Time { return testNow }).Create(ctx, "p1", "まだ送っていない", app.SectionPlace{})
	if err != nil {
		t.Fatal(err)
	}
	unsent, err := h.m.tasks(testNow).CreateHere(ctx, app.CreateHereInput{Name: "まだ送っていないタスク", Project: "p1", Section: sec.GID()})
	if err != nil {
		t.Fatal(err)
	}
	h.run(h.m.loadScopes())
	h.run(h.m.loadTasks())
	h.selectTaskNamed("まだ送っていないタスク")
	if h.selected() != unsent {
		t.Fatalf("selected %q", h.selected())
	}
	h.key("S")
	if s := h.screen(); strings.Contains(s, "▸") {
		t.Errorf("S on a task not sent yet offers the desk:\n%s", s)
	}
	h.key("esc")
	h.key("a")
	h.key("tab")
	h.typeText("置き場所の確認")
	h.key("enter")
	tasks, err := st.DeskTasks(ctx, readmodel.TaskFilter{ProjectGID: "p1"})
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, x := range tasks {
		if x.Name == "置き場所の確認" {
			found = true
			if r, _ := st.DeskTaskRecord(ctx, x.GID); r.SectionGID != "s1" {
				t.Errorf("placed in %q, want the first section", r.SectionGID)
			}
		}
	}
	if !found {
		t.Errorf("not made: %q", h.m.status)
	}
}

// In a local project there is no switch (its tasks are all local-only).
func TestPlacedNoSwitchInLocalProject(t *testing.T) {
	st := fixtureStore(t)
	ai := newDeskWriter(t, st, "mcp:claude-code", testNow)
	ai.project("メモ帳")
	h := deskHarness(t, st, 160, 40)
	h.openDeskProject("メモ帳")
	h.key("a")
	// (the head says local since Issue #269; no switch)
	if s := h.screen(); !strings.Contains(s, "⌂ ローカルに追加 ▸") || strings.Contains(s, "Asana に追加") {
		t.Errorf("a in a local project:\n%s", s)
	}
}

// H / L on the board move a local-only card to another section on the desk.
func TestPlacedBoardMove(t *testing.T) {
	h, st, plan, _ := placedHarness(t)
	h.key("v")
	h.m.selectInBoard(plan)
	h.key("L")
	if r, err := st.DeskTaskRecord(context.Background(), plan); err != nil || r.ProjectGID != "p1" || r.SectionGID != "s2" {
		t.Fatalf("moved: %+v %v", r, err)
	}
	if !strings.Contains(h.m.status, "ローカルのタスクを「手続き」に移しました（Asana には送りません）") || len(h.ops()) != 0 {
		t.Errorf("status %q ops %+v", h.m.status, h.ops())
	}
	if h.selected() != plan {
		t.Errorf("the cursor stays on the card: %q", h.selected())
	}
}
