package tui

import (
	"context"
	"slices"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/amasok/asagao/internal/app"
	"github.com/amasok/asagao/internal/domain/desk"
	localgid "github.com/amasok/asagao/internal/domain/gid"
	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/readmodel"
	"github.com/amasok/asagao/internal/store"
	"github.com/amasok/asagao/internal/testsupport/storefile"
	"github.com/amasok/asagao/internal/ui/format"
	"github.com/amasok/asagao/internal/wire"
)

// The local-only data (the desk) in the TUI (design.md 4 章, tasks.md 6.1 and 6.2).

// deskWriter is another process writing the desk of st's file as by (an agent through MCP,
// the CLI): a connection of its own, at the time its clock says.
type deskWriter struct {
	t    *testing.T
	d    *app.Desk
	now  time.Time
	path string
}

// named is the name to make a row with for one named name, and what then gives it that
// name: a name with line breaks is not written any more, but a store may hold one.
func (w *deskWriter) named(name string) (string, func(table, g string)) {
	if !strings.ContainsAny(name, "\n\r") {
		return name, func(string, string) {}
	}
	return "x", func(table, g string) {
		w.t.Helper()
		storefile.SetName(w.t, w.path, table, g, name)
		storefile.Exec(w.t, w.path, "UPDATE desk_activity SET name = ? WHERE target_gid = ?", name, g)
	}
}

func (w *deskWriter) section(project, name string) string {
	w.t.Helper()
	as, set := w.named(name)
	g, err := w.d.CreateSection(context.Background(), project, as, store.Position{})
	if err != nil {
		w.t.Fatal(err)
	}
	set("desk_sections", g)
	return g
}

func newDeskWriter(t *testing.T, st *store.Store, by string, at time.Time) *deskWriter {
	t.Helper()
	other, err := openStore(t, context.Background(), st.Path())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { other.Close() })
	w := &deskWriter{t: t, now: at, path: st.Path()}
	w.d = wire.UseCases(other).WithDesk(by, t.TempDir()).Desk(func() time.Time { return w.now })
	return w
}

func (w *deskWriter) project(name string) string {
	w.t.Helper()
	as, set := w.named(name)
	g, err := w.d.CreateProject(context.Background(), desk.NewProject{Name: as})
	if err != nil {
		w.t.Fatal(err)
	}
	set("desk_projects", g)
	return g
}

func (w *deskWriter) task(nt desk.NewTask) string {
	w.t.Helper()
	as, set := w.named(nt.Name)
	nt.Name = as
	g, err := w.d.CreateTask(context.Background(), nt)
	if err != nil {
		w.t.Fatal(err)
	}
	set("desk_tasks", g)
	return g
}

func (w *deskWriter) complete(g string) {
	w.t.Helper()
	done := true
	if _, err := w.d.UpdateTask(context.Background(), g, desk.TaskChanges{Completed: &done}); err != nil {
		w.t.Fatal(err)
	}
}

// deskHarness is a harness over st whose TUI writes the desk as itself (desk.ByTUI), as
// cli gives it.
func deskHarness(t *testing.T, st *store.Store, w, h int) *harness {
	t.Helper()
	d := onStore(st, Deps{Now: func() time.Time { return testNow }})
	d.App = d.App.WithDesk(desk.ByTUI, t.TempDir())
	testStores.Store(d.App, st)
	hs := &harness{t: t, m: New(context.Background(), d)}
	hs.send(tea.WindowSizeMsg{Width: w, Height: h})
	hs.run(hs.m.Init())
	return hs
}

// sidebar is the sidebar's lines (its pane's inner column), from the screen.
func (h *harness) sidebar() []string {
	var out []string
	for _, l := range strings.Split(h.screen(), "\n") {
		if !strings.HasPrefix(l, "│") {
			continue
		}
		end := strings.Index(l[len("│"):], "│")
		if end < 0 {
			continue
		}
		out = append(out, strings.TrimSpace(l[len("│"):len("│")+end]))
	}
	return out
}

// openDeskProject opens the local project named name from the sidebar, in the list.
func (h *harness) openDeskProject(name string) {
	h.t.Helper()
	for i, s := range h.m.scopes {
		if s.local && s.name == name {
			h.m.focus = paneSidebar
			h.run(h.m.moveScope(i - h.m.scopeCursor))
			h.key("l")
			return
		}
	}
	h.t.Fatalf("no local project %q in the sidebar: %+v", name, h.m.scopes)
}

// tick is the 2-second read of the desk's revision.
func (h *harness) tick() { h.send(deskTickMsg{}) }

func TestDeskSidebarSectionAndAsanaHeading(t *testing.T) {
	t.Parallel()
	st := fixtureStore(t)
	ai := newDeskWriter(t, st, "mcp:claude-code", testNow.Add(-2*time.Minute))
	memo := ai.project("作業メモ")
	ai.task(desk.NewTask{ProjectGID: memo, Name: "再現テストを書く"})
	ai.task(desk.NewTask{ProjectGID: memo, Name: "直す"})
	ai.project("ブログ下書きのとても長い名前のプロジェクト")
	h := deskHarness(t, st, 140, 30)

	side := h.sidebar()
	index := func(s string) int {
		return slices.IndexFunc(side, func(l string) bool { return strings.HasPrefix(l, s) })
	}
	order := []string{"★ マイタスク", "◷ 最近の更新", "⌂ ローカル", "⌂ ローカルの動き", "⌂ 作業メモ", "⌂ ブログ", "Asana", "新居プロジェクト"}
	last := -1
	for _, s := range order {
		i := index(s)
		if i <= last {
			t.Fatalf("%q should come after %q in the sidebar:\n%s", s, order, strings.Join(side, "\n"))
		}
		last = i
	}
	// One team: only the Asana heading, no team heading.
	if index("チームなし") >= 0 {
		t.Errorf("a single team needs no heading of its own:\n%s", strings.Join(side, "\n"))
	}
	// The count is right-aligned; a long name is cut first.
	memoLine := side[index("⌂ 作業メモ")]
	if !strings.HasSuffix(memoLine, " 2") || ansi.StringWidth(memoLine) != sidebarWidth-4 {
		t.Errorf("the count of 作業メモ should be at the right: %q", memoLine)
	}
	long := side[index("⌂ ブログ")]
	if !strings.Contains(long, "…") {
		t.Errorf("a long local project's name should be cut: %q", long)
	}
	// ローカルの動き: the agent's changes not seen yet (2 projects, 2 tasks).
	if l := side[index("⌂ ローカルの動き")]; !strings.HasSuffix(l, " 4") {
		t.Errorf("ローカルの動き should count the 4 unseen changes by the agent: %q", l)
	}
}

// A local project's name with line breaks and a tab is on one line in the sidebar, and the
// lines below it stay where they were (Issue #275).
func TestDeskSidebarNameOnOneLine(t *testing.T) {
	t.Parallel()
	st := fixtureStore(t)
	ai := newDeskWriter(t, st, "mcp:claude-code", testNow.Add(-2*time.Minute))
	ai.project("一行目\n二行目\r\n三行目\tおわり")
	h := deskHarness(t, st, 140, 30)

	side := h.sidebar()
	at := slices.IndexFunc(side, func(l string) bool { return strings.HasPrefix(l, "⌂ 一行目") })
	if at < 0 {
		t.Fatalf("no line for the local project:\n%s", strings.Join(side, "\n"))
	}
	if l := side[at]; !strings.HasPrefix(l, "⌂ 一行目 二行目 三行目") {
		t.Errorf("the name should be on one line: %q", l)
	}
	if next := slices.IndexFunc(side[at+1:], func(l string) bool { return l != "" }); next < 0 || side[at+1+next] != "Asana" {
		t.Errorf("the Asana heading should follow the project's line:\n%s", strings.Join(side, "\n"))
	}
	for _, l := range side {
		if strings.HasPrefix(l, "二行目") || strings.HasPrefix(l, "三行目") {
			t.Errorf("a line of its own for a part of the name: %q", l)
		}
	}
}

func TestDeskSidebarWithoutLocalProjects(t *testing.T) {
	t.Parallel()
	h := deskHarness(t, fixtureStore(t), 140, 30)
	side := strings.Join(h.sidebar(), "\n")
	for _, want := range []string{"⌂ ローカル\n", "⌂ ローカルの動き", "Asana\n"} {
		if !strings.Contains(side+"\n", want) {
			t.Errorf("sidebar without local projects should have %q:\n%s", want, side)
		}
	}
	if strings.Contains(side, "⌂ ローカルの動き ") {
		t.Errorf("no unread count when there is nothing:\n%s", side)
	}
}

func TestDeskPaneTitleAndWhoChangedIt(t *testing.T) {
	t.Parallel()
	st := fixtureStore(t)
	ai := newDeskWriter(t, st, "mcp:claude-code", testNow.Add(-2*time.Minute))
	memo := ai.project("作業メモ")
	ai.task(desk.NewTask{ProjectGID: memo, Name: "AI が書いた手順", DueOn: "2026-11-13"})
	cli := newDeskWriter(t, st, desk.ByCLI, testNow.Add(-24*time.Hour))
	cli.task(desk.NewTask{ProjectGID: memo, Name: "CLI が書いた手順"})
	me := newDeskWriter(t, st, desk.ByTUI, testNow.Add(-time.Minute))
	me.task(desk.NewTask{ProjectGID: memo, Name: "自分で書いた手順"})
	h := deskHarness(t, st, 140, 30)
	h.openDeskProject("作業メモ")

	s := h.screen()
	head := func() string { return norm(strings.Split(h.screen(), "\n")[0]) }
	if !strings.Contains(norm(s), "⌂ 作業メモ 3 件") || !strings.HasPrefix(head(), "⌂ 作業メモ ローカル") {
		t.Fatalf("the list's title and the header should say it stays local:\n%s", s)
	}
	line := func(name string) string { return itemOf(t, s, "☐ "+name) } // (who is on the second line)
	if l := line("AI が書いた手順"); !strings.Contains(l, "AI·2分") || !strings.Contains(l, "今日") {
		t.Errorf("an agent's task shows AI and when: %q", l)
	}
	if l := line("CLI が書いた手順"); !strings.Contains(l, "CLI·昨日") {
		t.Errorf("the CLI's task shows CLI and when: %q", l)
	}
	if l := line("自分で書いた手順"); strings.Contains(l, "·1分") || strings.Contains(l, "自分·") {
		t.Errorf("the user's own change shows nothing: %q", l)
	}
	if strings.Contains(s, markPending) {
		t.Errorf("local-only tasks never show %s:\n%s", markPending, s)
	}

	// The board, the timeline and the calendar say it too.
	for _, view := range []string{"ボード", "タイムライン", "カレンダー"} {
		h.key("v", "v")
		if hd := head(); !strings.HasPrefix(hd, "⌂ 作業メモ ローカル") {
			t.Errorf("%s should say the project stays local: %q", view, hd)
		}
	}
	h.key("v", "v") // back to the list
	// Alone on a narrow screen, its mark.
	h.send(tea.WindowSizeMsg{Width: 80, Height: 30})
	if hd := head(); !strings.HasPrefix(hd, "⌂ 作業メモ") {
		t.Errorf("one pane on a narrow screen should say it too: %q", hd)
	}
}

func TestDeskWhoMovesToTheDetailWhenNarrow(t *testing.T) {
	t.Parallel()
	st := fixtureStore(t)
	ai := newDeskWriter(t, st, "mcp:claude-code", testNow.Add(-2*time.Minute))
	memo := ai.project("作業メモ")
	// (no assignee: its column would take the width this test is about; Issue #296)
	ai.task(desk.NewTask{ProjectGID: memo, Name: "手順", Assignee: desk.AssigneeNone})
	// (who on the right of the one-line form, by the width inside the item's bar (2); the
	// two-line form has room for it on the second line)
	h := deskHarness(t, st, 106, 30)
	h.m.list.lines = true
	h.openDeskProject("作業メモ")
	if _, lw, _ := h.m.paneWidths(); lw-6 < deskWhoMinWidth {
		t.Fatalf("the items should be %d wide inside: %d", deskWhoMinWidth, lw-6)
	}
	if s := h.screen(); !strings.Contains(s, "AI·2分") {
		t.Fatalf("a list 40 wide inside shows who:\n%s", s)
	}
	for range 3 {
		h.key("}") // the detail wider: the list less than 40 inside
	}
	if _, lw, _ := h.m.paneWidths(); lw-6 >= deskWhoMinWidth {
		t.Fatalf("the items should be narrower than %d inside: %d", deskWhoMinWidth, lw-6)
	}
	s := h.screen()
	if strings.Contains(s, "AI·") {
		t.Errorf("a list narrower than 40 inside leaves who out:\n%s", s)
	}
	h.key("tab")
	s = h.screen()
	for _, want := range []string{"⌂ ローカルだけ", "作った人", "変えた人", "AI claude"} {
		if !strings.Contains(s, want) {
			t.Errorf("the detail should show %q:\n%s", want, s)
		}
	}
}

func TestDeskDetailLeavesOutAsanaItems(t *testing.T) {
	t.Parallel()
	st := fixtureStore(t)
	ai := newDeskWriter(t, st, "mcp:claude-code", testNow.Add(-2*time.Minute))
	ai.task(desk.NewTask{Name: "手順", NotesMD: "説明です"})
	h := deskHarness(t, st, 140, 30)
	h.openDeskProject(desk.DefaultProjectName(i18n.Ja))
	h.key("tab") // into the detail: its empty items show too
	s := h.screen()
	if !strings.Contains(s, "⌂ ローカルだけ ・ Asana には出ません") || !strings.Contains(s, "期日") {
		t.Fatalf("the detail of a local-only task:\n%s", s)
	}
	// its own assignee and prerequisites (Issue #296), not Asana's
	if !strings.Contains(s, "担当") || !strings.Contains(s, "前提を足す (ローカルのタスク)") {
		t.Errorf("a local-only task's own assignee and prerequisites:\n%s", s)
	}
	for _, no := range []string{"タグ", "フォロワー", "添付ファイル", "いいね", "＋ プロジェクトに追加", "未取得"} {
		if strings.Contains(s, no) {
			t.Errorf("a local-only task's detail should not have %q:\n%s", no, s)
		}
	}
	// An Asana task still has them.
	h.openScopeOf("p1")
	h.key("tab")
	if s := h.screen(); !strings.Contains(s, "担当") || !strings.Contains(s, "タグ") || strings.Contains(s, "ローカルだけ") {
		t.Errorf("an Asana task's detail is as before:\n%s", s)
	}
}

// openScopeOf opens the project gid's scope in the list.
func (h *harness) openScopeOf(gid string) {
	h.t.Helper()
	for i, s := range h.m.scopes {
		if s.project == gid {
			h.m.focus = paneSidebar
			h.run(h.m.moveScope(i - h.m.scopeCursor))
			h.key("l")
			return
		}
	}
	h.t.Fatalf("no scope %s", gid)
}

func TestDeskSendingAndMaybeInAsana(t *testing.T) {
	t.Parallel()
	st := fixtureStore(t)
	me := newDeskWriter(t, st, desk.ByTUI, testNow.Add(-time.Hour))
	memo := me.project("作業メモ")
	sent := me.task(desk.NewTask{ProjectGID: memo, Name: "API の移行案"})
	if _, err := me.d.Send(context.Background(), app.DeskSendInput{GID: sent, Project: "p1"}, nil); err != nil {
		t.Fatal(err)
	}
	me.task(desk.NewTask{ProjectGID: memo, Name: "来週の発表"})
	h := deskHarness(t, st, 140, 30)
	h.openDeskProject("作業メモ")
	s := h.screen()
	if l := norm(itemOf(t, s, "⇡ API の移行案")); !strings.Contains(l, "⇡ API の移行案") || !strings.Contains(l, "→ 新居プロジェクト (上げています)") {
		t.Fatalf("a task being sent shows where it goes:\n%s", s)
	}
	// It can be selected; enter goes to the Asana task it is sent as.
	for h.selected() != sent {
		before := h.selected()
		h.key("j")
		if h.selected() == before {
			t.Fatalf("cannot select the task being sent:\n%s", h.screen())
		}
	}
	read, err := h.m.deps.App.Query().ReadTask(context.Background(), sent)
	if err != nil || read.Task == nil || read.Task.SendingTo == "" {
		t.Fatalf("read %s: %+v %v", sent, read, err)
	}
	h.key("enter")
	if g := h.m.detailGID(); g != read.Task.SendingTo || h.m.detail.task == nil || h.m.detail.task.Place.IsDesk() {
		t.Errorf("enter should open the Asana task %s, the detail is of %q", read.Task.SendingTo, g)
	}

	// A task that may be in Asana (the rows as the store gives them).
	h.key("esc")
	maybe := readmodel.TaskSummary{GID: "desk:00000000000000aa", Name: "見積もり", Place: localgid.PlaceDesk, MaybeInAsana: true,
		ChangedBy: desk.ByTUI, ChangedAt: testNow.Format(time.RFC3339Nano)}
	h.send(tasksLoadedMsg{seq: h.m.list.seq, rows: []row{{header: "未分類"}, {task: &maybe}}, scope: h.m.scopeKey()})
	if s := h.screen(); !strings.Contains(s, "見積もり") || !strings.Contains(s, "Asana にあるか確かめ中") {
		t.Errorf("a task that may be in Asana says so on its right:\n%s", s)
	}
	h.send(detailLoadedMsg{seq: h.m.detail.seq, gid: maybe.GID, d: &readmodel.TaskDetail{TaskSummary: maybe}})
	s = strings.Join(strings.Fields(ansi.Strip(h.m.renderDetail(200))), "")
	if !strings.Contains(s, "次の同期でAsanaにできているかを確かめています") || !strings.Contains(s, "「見積もり」のメモに移ります") {
		t.Errorf("the detail says why:\n%s", h.screen())
	}
}

func TestDeskSearchMarksLocalRows(t *testing.T) {
	t.Parallel()
	st := fixtureStore(t)
	ai := newDeskWriter(t, st, "mcp:claude-code", testNow.Add(-2*time.Minute))
	ai.task(desk.NewTask{Name: "ソファの寸法をメモ"})
	h := deskHarness(t, st, 140, 30)
	h.key("/")
	h.typeText("ソファ")
	h.key("enter")
	var local, asana string
	for _, l := range strings.Split(h.screen(), "\n") {
		switch {
		case strings.Contains(l, "ソファの寸法をメモ"):
			local = l
		case strings.Contains(l, "ソファを買う"):
			asana = l
		}
	}
	if !strings.Contains(local, "☐ ⌂ ソファの寸法をメモ") {
		t.Errorf("a local-only task in a search starts with ⌂: %q", local)
	}
	if asana == "" || strings.Contains(asana, "⌂") {
		t.Errorf("an Asana task has no ⌂: %q", asana)
	}
}

func TestDeskActivityList(t *testing.T) {
	t.Parallel()
	st := fixtureStore(t)
	ai := newDeskWriter(t, st, "mcp:claude-code", testNow.Add(-2*24*time.Hour))
	memo := ai.project("作業メモ")
	ai.now = testNow.Add(-time.Hour)
	done := ai.task(desk.NewTask{ProjectGID: memo, Name: "再現テストを書く"})
	ai.complete(done)
	ai.now = testNow.Add(-time.Minute)
	g := ai.task(desk.NewTask{ProjectGID: memo, Name: "直す"})
	h := deskHarness(t, st, 140, 30)
	if side := norm(strings.Join(h.sidebar(), "\n")); !strings.Contains(side, "⌂ ローカルの動き 4") {
		t.Fatalf("4 changes by the agent not seen yet:\n%s", side)
	}
	h.key("h", "j", "j") // My Tasks → 最近の更新 → ローカルの動き
	if h.m.currentScope().kind != scopeDeskActivity {
		t.Fatalf("not on ローカルの動き: %+v", h.m.currentScope())
	}
	s := h.screen()
	for _, w := range []string{"AI claude ・ 09:59 ・ 足した", "AI claude ・ 09:00 ・ 済みにした", "作業メモ"} {
		if !strings.Contains(s, w) {
			t.Errorf("ローカルの動き should have %q:\n%s", w, s)
		}
	}
	if strings.Index(s, "09:59") > strings.Index(s, "09:00 ・ 済みにした") {
		t.Errorf("newest first:\n%s", s)
	}
	// No task's operation here.
	h.key("l")
	for _, a := range h.m.available() {
		if a.group == groupTask || a.id == "filter" || a.id == "view" {
			t.Errorf("ローカルの動き should not offer %s", a.id)
		}
	}
	if f := h.footer(); strings.Contains(f, "完了") || strings.Contains(f, "追加") {
		t.Errorf("the footer offers a task's operation: %q", f)
	}
	before, _ := st.DeskCounts(context.Background())
	h.key("x", "a")
	if n, _ := st.DeskCounts(context.Background()); n != before || h.m.prompt.mode != promptNone {
		t.Errorf("x or a did something in ローカルの動き: %+v (before %+v), prompt %v", n, before, h.m.prompt.mode)
	}
	// enter on a task's row opens the task.
	h.key("g", "enter")
	if h.m.detailGID() != g || !h.m.zoom {
		t.Errorf("enter should open %s: %q (zoom %v)", g, h.m.detailGID(), h.m.zoom)
	}
}

func TestDeskRevReloadsAndTellsWhatAnAgentChanged(t *testing.T) {
	t.Parallel()
	st := fixtureStore(t)
	ai := newDeskWriter(t, st, "mcp:claude-code", testNow.Add(-time.Minute))
	memo := ai.project("作業メモ")
	first := ai.task(desk.NewTask{ProjectGID: memo, Name: "最初の手順"})
	h := deskHarness(t, st, 140, 30)
	h.openDeskProject("作業メモ")
	h.key("k") // (clears the footer)

	// Another process changes the desk: nothing shows until the revision is read.
	ai.task(desk.NewTask{ProjectGID: memo, Name: "AI が足した手順"})
	ai.complete(first)
	if s := h.screen(); strings.Contains(s, "AI が足した手順") {
		t.Fatalf("shown before the revision was read:\n%s", s)
	}
	h.tick()
	s := h.screen()
	if !strings.Contains(s, "AI が足した手順") || strings.Contains(s, "最初の手順") {
		t.Errorf("after the tick the list is read again (the completed one gone):\n%s", s)
	}
	if f := h.footer(); !strings.Contains(f, "AI がローカルのタスクを 2 件変えました") {
		t.Errorf("the footer should tell what the agent did: %q", f)
	}
	// It goes away after 5 seconds.
	h.m.deps.Now = func() time.Time { return testNow.Add(6 * time.Second) }
	h.tick()
	if f := h.footer(); strings.Contains(f, "変えました") {
		t.Errorf("the message should be gone after 5 seconds: %q", f)
	}
	h.m.deps.Now = func() time.Time { return testNow }
	// A tick with nothing new does nothing.
	h.tick()
	if f := h.footer(); strings.Contains(f, "変えました") {
		t.Errorf("told again: %q", f)
	}

	// The CLI is told as CLI; a message already in the footer is not replaced.
	cli := newDeskWriter(t, st, desk.ByCLI, testNow)
	cli.task(desk.NewTask{ProjectGID: memo, Name: "CLI の手順"})
	h.tick()
	if f := h.footer(); !strings.Contains(f, "CLI がローカルのタスクを 1 件変えました") {
		t.Errorf("the CLI's change: %q", f)
	}
	h.m.status = "ほかの知らせ"
	cli.task(desk.NewTask{ProjectGID: memo, Name: "CLI の手順 2"})
	h.tick()
	if h.m.status != "ほかの知らせ" {
		t.Errorf("a message in the footer should stay: %q", h.m.status)
	}

	// The detail of a local-only task is read again too.
	h.key("k")
	h.selectTaskNamed("AI が足した手順")
	g := h.selected()
	newName := "AI が書き直した手順"
	if _, err := ai.d.UpdateTask(context.Background(), g, desk.TaskChanges{Name: &newName}); err != nil {
		t.Fatal(err)
	}
	h.tick()
	if d := h.m.detail.task; d == nil || d.Name != newName {
		t.Errorf("the detail should be read again: %+v", d)
	}
}

// selectTaskNamed puts the list cursor on the task named name.
func (h *harness) selectTaskNamed(name string) {
	h.t.Helper()
	for i := 0; i < len(h.m.list.rows); i++ {
		if t := h.m.selectedTask(); t != nil && t.Name == name {
			return
		}
		h.key("j")
	}
	h.t.Fatalf("no task %q:\n%s", name, h.screen())
}

func TestDeskOwnChangeIsNotTold(t *testing.T) {
	t.Parallel()
	st := fixtureStore(t)
	ai := newDeskWriter(t, st, "mcp:claude-code", testNow.Add(-time.Minute))
	memo := ai.project("作業メモ")
	g := ai.task(desk.NewTask{ProjectGID: memo, Name: "手順"})
	h := deskHarness(t, st, 140, 30)
	h.openDeskProject("作業メモ")
	if h.selected() != g {
		t.Fatalf("not on %s: %q", g, h.selected())
	}
	before := h.m.desk.notified
	h.key("x")
	if n, _ := st.DeskCounts(context.Background()); n.OpenTasks != 0 {
		t.Fatalf("x should complete the local-only task: %+v", n)
	}
	h.key("k") // (clears the footer)
	h.tick()
	if f := h.footer(); strings.Contains(f, "変えました") {
		t.Errorf("the TUI's own change is not told: %q", f)
	}
	if h.m.desk.notified <= before {
		t.Errorf("the TUI's own change should be taken as seen")
	}
	if strings.Contains(h.screen(), "AI·") {
		t.Errorf("the user's change shows no AI:\n%s", h.screen())
	}
}

func TestDeskFirstProjectByAnAgentOffline(t *testing.T) {
	t.Parallel()
	st := fixtureStore(t)
	h := deskHarness(t, st, 140, 30) // offline: no syncer
	if side := strings.Join(h.sidebar(), "\n"); strings.Contains(side, "作業メモ") {
		t.Fatalf("nothing local yet:\n%s", side)
	}
	ai := newDeskWriter(t, st, "mcp:claude-code", testNow)
	ai.task(desk.NewTask{Name: "メモ"}) // makes 作業メモ
	h.tick()
	if side := strings.Join(h.sidebar(), "\n"); !strings.Contains(side, "⌂ 作業メモ") {
		t.Errorf("the project the agent made should show after the tick:\n%s", side)
	}
}

func TestDeskHeaderWhatIsLeftOut(t *testing.T) {
	t.Parallel()
	st := fixtureStore(t)
	ai := newDeskWriter(t, st, "mcp:claude-code", testNow.Add(-2*time.Minute))
	name := "作業メモのとても長い名前のプロジェクトで、画面の幅に収まらないくらいのもの"
	ai.project(name)
	h := deskHarness(t, st, 160, 30)
	h.openDeskProject(name)
	h.chooseFilter(filterAll)
	h.m.outbox.failed = 3
	header := func() string { return strings.Split(h.screen(), "\n")[0] }
	full := header()
	for _, want := range []string{"⌂ 作業メモのとても長い", "ローカル", "すべて", "! 待っているもの 3", "○ オフライン"} {
		if !strings.Contains(full, want) {
			t.Fatalf("header should have %q: %q", want, full)
		}
	}
	width := func(s string) int { return ansi.StringWidth(s) }
	// The scope's name goes first (the pane's title says it); the count, the sync's state and
	// the filter stay. On a narrow screen the name is cut, and the count is in short.
	gone := false
	for w := width(full); w >= 30; w-- {
		h.send(tea.WindowSizeMsg{Width: w, Height: 30})
		hd := header()
		if width(hd) > w {
			t.Fatalf("header wider than the screen (%d): %q", w, hd)
		}
		if h.m.narrow() {
			if !strings.Contains(hd, "⌂ 作業メ") || !strings.Contains(hd, "! 3") {
				t.Fatalf("narrow (%d): %q", w, hd)
			}
			continue
		}
		gone = gone || !strings.Contains(hd, "作業メモ")
		for _, k := range []string{"! 待っているもの 3", "すべて", "○ オフライン"} {
			if !strings.Contains(hd, k) {
				t.Fatalf("width %d: %q should stay: %q", w, k, hd)
			}
		}
	}
	if !gone {
		t.Error("the name is never left out")
	}
}

func TestDeskNoticeCountsByFrontEnd(t *testing.T) {
	t.Parallel()
	acts := []readmodel.DeskActivity{
		{ID: 6, By: desk.ByTUI, TargetGID: "a"},
		{ID: 5, By: "mcp:claude", TargetGID: "a"},
		{ID: 4, By: desk.ByCLIAgent, TargetGID: "b"},
		{ID: 3, By: "mcp:claude", TargetGID: "a"},
		{ID: 2, By: desk.ByCLI, TargetGID: "c"},
		{ID: 1, By: "mcp:claude", TargetGID: "z"},
	}
	if got := deskNotice(i18n.Ja, acts, 1); got != "AI がローカルのタスクを 2 件、CLI が 1 件変えました" {
		t.Errorf("deskNotice: %q", got)
	}
	if got := deskNotice(i18n.Ja, acts[:1], 0); got != "" {
		t.Errorf("the TUI's own change only: %q", got)
	}
	// what the user wrote from Chrome is Chrome's, not the sync's (Issue #436)
	chrome := []readmodel.DeskActivity{{ID: 2, By: desk.ByChrome, Action: string(desk.ActionAddComment), TargetGID: "a"}}
	if got := deskNotice(i18n.Ja, chrome, 0); got != "Chrome がローカルのタスクを 1 件変えました" {
		t.Errorf("chrome: %q", got)
	}
	if who, recent := deskWho(i18n.Ja, &readmodel.TaskSummary{ChangedBy: desk.ByChrome, ChangedAt: testNow.Add(-2 * time.Minute).Format(time.RFC3339Nano)}, testNow); who != "Chrome·2分" || recent {
		t.Errorf("deskWho: %q %v", who, recent)
	}
	if got := format.DeskActor(i18n.Ja, desk.ByChrome); got != "Chrome" || desk.IsAI(desk.ByChrome) || desk.AwaitsReply(desk.ByChrome) {
		t.Errorf("the name of chrome: %q", got)
	}
}

func TestDeskMarksAreDistinct(t *testing.T) {
	t.Parallel()
	seen := map[string]bool{}
	for _, m := range marks {
		if m == "" || seen[m] {
			t.Errorf("mark %q is empty or used twice", m)
		}
		seen[m] = true
	}
}
