package tui

import (
	"bytes"
	"context"
	"fmt"
	"image"
	"image/png"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/amasok/asagao/internal/asana"
	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/readmodel"
	"github.com/amasok/asagao/internal/store"
)

var testNow = time.Date(2026, 11, 13, 10, 0, 0, 0, time.Local)

// isolateDirs points the XDG cache and data directories at temporary ones, so tests never
// write downloaded images (or anything else) into the real ~/.cache/asagao.
func isolateDirs(t *testing.T) {
	t.Helper()
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	t.Setenv("XDG_DATA_HOME", t.TempDir())
}

// newStore is an empty store of the test's own, with a folder of its own for the
// attachment files it may delete. It sets no environment variable, so that a test over it
// can be parallel (the XDG folders are the process's private ones, testguard). A test that
// downloads attachments gives Deps.CacheDir, or calls isolateDirs and is not parallel.
func newStore(t *testing.T) *store.Store {
	t.Helper()
	dir := t.TempDir()
	st, err := openStore(t, context.Background(), filepath.Join(dir, "store.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	st.SetAttachmentDir(filepath.Join(dir, "attachments"))
	return st
}

func fixtureStore(t *testing.T) *store.Store {
	t.Helper()
	ctx := context.Background()
	st := newStore(t)
	ref := func(gid, name string) *asana.Ref { return &asana.Ref{GID: gid, Name: name} }
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	must(st.SetMeGID(ctx, "me"))
	must(st.UpsertProjects(ctx, "w1", []asana.Project{{GID: "p1", Name: "新居プロジェクト", Members: []asana.Ref{{GID: "me"}}}}, "me"))
	must(st.SetProjectTaskState(ctx, "p1", readmodel.TasksAll)) // its tasks are synced (#54)
	must(st.ReplaceSections(ctx, "p1", []asana.Section{{GID: "s1", Name: "家具"}, {GID: "s2", Name: "手続き"}}))
	in := func(sec string) []asana.Membership {
		return []asana.Membership{{Project: ref("p1", ""), Section: ref(sec, "")}}
	}
	must(st.UpsertTasks(ctx, []asana.Task{
		{GID: "t1", Name: "ソファを買う", Notes: "リビング用", DueOn: "2026-11-20", Assignee: ref("me", "Me"), Memberships: in("s1")},
		{GID: "t2", Name: "転居届を出す", DueOn: "2026-11-10", Assignee: ref("me", "Me"), Memberships: in("s2")},
		{GID: "t3", Name: "電気の契約", DueOn: "2026-11-13", Assignee: ref("me", "Me"), Memberships: in("s2")},
		{GID: "t4", Name: "ガスの契約", Assignee: ref("u2", "Partner"), Memberships: in("s2")},
		{GID: "t5", Name: "年末調整", Completed: true, Assignee: ref("me", "Me")},
	}))
	return st
}

// harness drives the model synchronously: it runs returned commands and feeds their
// messages back, skipping timers (tea.Tick) so tests don't sleep.
type harness struct {
	t *testing.T
	m *Model
}

func newHarness(t *testing.T, w, h int) *harness {
	m := New(context.Background(), onStore(fixtureStore(t), Deps{Now: func() time.Time { return testNow }}))
	hs := &harness{t: t, m: m}
	hs.send(tea.WindowSizeMsg{Width: w, Height: h})
	hs.run(m.Init())
	return hs
}

// commandHang is how long a command may take before the harness calls it a hang. It is
// far above what one takes, for a loaded machine that runs the parallel tests with -race.
const commandHang = 20 * time.Second

func (h *harness) send(msg tea.Msg) {
	_, cmd := h.m.Update(msg)
	h.run(cmd)
}

func (h *harness) run(cmd tea.Cmd) {
	if cmd == nil {
		return
	}
	done := make(chan tea.Msg, 1)
	go func() { done <- cmd() }()
	select {
	case msg := <-done:
		switch msg := msg.(type) {
		case tea.BatchMsg:
			for _, c := range msg {
				h.run(c)
			}
		case nil:
		default:
			h.send(msg)
		}
	case <-time.After(commandHang):
		// Tests run without a syncer and without background sync, so no command should
		// be a timer; anything this slow is a hang.
		h.t.Fatalf("command did not return within %v", commandHang)
	}
}

func (h *harness) key(keys ...string) {
	for _, k := range keys {
		if h.m.deps.Now().Equal(testNow) { // (a clock that stands still: a question asked can be answered)
			h.settle()
		}
		var msg tea.KeyPressMsg
		switch k {
		case "tab":
			msg = tea.KeyPressMsg{Code: tea.KeyTab}
		case "enter":
			msg = tea.KeyPressMsg{Code: tea.KeyEnter}
		case "esc":
			msg = tea.KeyPressMsg{Code: tea.KeyEscape}
		default:
			r := []rune(k)[0]
			msg = tea.KeyPressMsg{Code: r, Text: k}
		}
		h.send(msg)
	}
}

func (h *harness) screen() string { return ansi.Strip(h.m.render()) }

func (h *harness) selected() string {
	if t := h.m.selectedTask(); t != nil {
		return t.GID
	}
	return ""
}

func TestMyTasksGroupedByDue(t *testing.T) {
	t.Parallel()
	h := newHarness(t, 140, 30)
	s := h.screen()
	for _, want := range []string{"マイタスク", "新居プロジェクト", "期限切れ", "転居届を出す", "今日", "電気の契約", "7 日以内", "ソファを買う"} {
		if !strings.Contains(s, want) {
			t.Errorf("screen missing %q:\n%s", want, s)
		}
	}
	for _, unwanted := range []string{"ガスの契約", "年末調整"} { // someone else's / completed
		if strings.Contains(s, unwanted) {
			t.Errorf("screen should not contain %q", unwanted)
		}
	}
	if h.selected() != "t2" {
		t.Fatalf("first task should be selected, got %q", h.selected())
	}
	if !strings.Contains(s, "詳細") || !strings.Contains(s, "11/10 (火)") {
		t.Errorf("detail pane not rendered:\n%s", s)
	}
}

func TestNavigation(t *testing.T) {
	t.Parallel()
	h := newHarness(t, 140, 30)
	h.key("j")
	if h.selected() != "t3" {
		t.Fatalf("after j: %q", h.selected())
	}
	h.key("G")
	if h.selected() != "t1" {
		t.Fatalf("after G: %q", h.selected())
	}
	if !strings.Contains(h.screen(), "リビング用") {
		t.Errorf("detail should show notes of t1")
	}
	h.key("g")
	if h.selected() != "t2" {
		t.Fatalf("after g: %q", h.selected())
	}

	// Switch to the project in the sidebar: tasks grouped by section, all assignees.
	h.key("h", "j", "j", "j", "j", "j", "enter")
	if h.m.focus != paneList {
		t.Fatalf("enter on sidebar should focus the list")
	}
	s := h.screen()
	for _, want := range []string{"家具", "手続き", "ガスの契約"} {
		if !strings.Contains(s, want) {
			t.Errorf("project view missing %q:\n%s", want, s)
		}
	}
	h.key("tab")
	if h.m.focus != paneDetail {
		t.Fatalf("tab should focus detail")
	}
}

func TestSearchAndFilter(t *testing.T) {
	t.Parallel()
	h := newHarness(t, 140, 30)
	h.key("/", "契", "約")
	s := h.screen()
	if !strings.Contains(s, "検索結果 (2)") || !strings.Contains(s, "ガスの契約") {
		t.Fatalf("search across all tasks expected:\n%s", s)
	}
	h.key("enter")
	if h.m.search.active || h.m.search.query != "契約" {
		t.Fatalf("enter should keep the query and leave the input")
	}
	h.key("esc")
	if h.m.search.query != "" || !strings.Contains(h.screen(), "期限切れ") {
		t.Fatalf("esc should clear the search")
	}

	h.chooseFilter(filterDueWeek)
	if s := h.screen(); strings.Contains(s, "ソファを買う") == false || !strings.Contains(s, "マイタスク  7 日以内") {
		t.Fatalf("due-within-week filter:\n%s", s)
	}
	h.chooseFilter(filterOverdue)
	if s := h.screen(); strings.Contains(s, "ソファを買う") || !strings.Contains(s, "転居届を出す") {
		t.Fatalf("overdue filter:\n%s", s)
	}
	h.chooseFilter(filterCompleted)
	if s := h.screen(); !strings.Contains(s, "年末調整") {
		t.Fatalf("completed filter:\n%s", s)
	}
}

func TestNarrowLayoutShowsOnePane(t *testing.T) {
	t.Parallel()
	h := newHarness(t, 60, 20)
	s := h.screen()
	if strings.Count(s, "╭") != 1 {
		t.Fatalf("narrow layout should show only the focused pane:\n%s", s)
	}
	h.key("enter")
	if s := h.screen(); !strings.Contains(s, "[項目]") {
		t.Fatalf("enter should open the detail pane:\n%s", s)
	}
	h.key("q")
	if h.m.focus != paneList {
		t.Fatalf("q in narrow mode should go back")
	}
}

func TestRenderFitsTerminal(t *testing.T) {
	t.Parallel()
	for _, size := range [][2]int{{140, 30}, {100, 24}, {60, 15}} {
		h := newHarness(t, size[0], size[1])
		lines := strings.Split(h.m.render(), "\n")
		if len(lines) != size[1] {
			t.Errorf("%dx%d: rendered %d lines", size[0], size[1], len(lines))
		}
		for i, l := range lines {
			if w := ansi.StringWidth(l); w > size[0] {
				t.Errorf("%dx%d: line %d is %d wide", size[0], size[1], i, w)
			}
		}
	}
}

func TestShortDue(t *testing.T) {
	t.Parallel()
	for in, want := range map[string]string{
		"": "", "2026-11-13": "今日", "2026-11-14": "明日", "2026-11-12": "昨日",
		"2026-11-17": "火曜", "2026-12-25": "12/25", "2027-01-05": "27/1/5",
	} {
		if got := shortDue(i18n.Ja, in, testNow); got != want {
			t.Errorf("shortDue(%q) = %q, want %q", in, got, want)
		}
	}
}

func (h *harness) typeText(s string) {
	for _, r := range s {
		if r == ' ' {
			h.send(tea.KeyPressMsg{Code: tea.KeySpace, Text: " "})
			continue
		}
		h.send(tea.KeyPressMsg{Code: r, Text: string(r)})
	}
}

func TestToggleCompleteOffline(t *testing.T) {
	t.Parallel()
	h := newHarness(t, 140, 30)
	h.key("x") // complete 転居届を出す (t2)
	s := h.screen()
	for _, r := range h.m.list.rows {
		if r.task != nil && r.task.GID == "t2" {
			t.Fatalf("completed task should leave the open-tasks list:\n%s", s)
		}
	}
	if h.m.outbox.pending != 1 {
		t.Fatalf("%d changes pending:\n%s", h.m.outbox.pending, s)
	}
	h.chooseFilter(filterCompleted)
	if !strings.Contains(itemOf(t, h.screen(), "┃ ☑ 転居届を出す"), "↑ 未送信") {
		t.Fatalf("completed task should be marked as unsent:\n%s", h.screen())
	}
	h.key("x") // reopen: reverts the change entirely
	if h.m.outbox.pending != 0 || strings.Contains(h.screen(), "↑ 未送信") {
		t.Fatalf("reverting should clear the pending change:\n%s", h.screen())
	}
}

func TestCreateTaskInProject(t *testing.T) {
	t.Parallel()
	h := newHarness(t, 140, 30)
	h.key("h", "j", "j", "j", "j", "j", "l") // project 新居プロジェクト, focus list (first task is in 家具)
	h.key("a")
	h.typeText("カーテンを買う due:明日")
	h.key("enter", "esc")
	s := h.screen()
	if !strings.Contains(itemOf(t, s, "☐ カーテンを買う"), "↑ 未送信") {
		t.Fatalf("created task should appear, marked unsent:\n%s", s)
	}
	if got := h.m.selectedTask(); got == nil || got.Name != "カーテンを買う" || got.DueOn != "2026-11-14" {
		t.Fatalf("new task should be selected with due date: %+v", got)
	}
	if ms := h.m.selectedTask().Memberships; len(ms) != 1 || ms[0].SectionName != "家具" {
		t.Fatalf("new task should go to the section of the selected task: %+v", ms)
	}
}

func TestCommentAndOutboxOverlay(t *testing.T) {
	t.Parallel()
	h := newHarness(t, 140, 30)
	h.key("c")
	h.typeText("区役所は9時から")
	h.key("enter")
	h.showTab(tabTalk)
	if s := h.screen(); !strings.Contains(s, "区役所は9時から") || !strings.Contains(s, "（未送信）") {
		t.Fatalf("comment should show in detail as unsent:\n%s", s)
	}
	h.key("!")
	s := h.screen()
	if !strings.Contains(s, "[未送信 1]") || !strings.Contains(s, "転居届を出す") || !strings.Contains(s, "コメント「区役所は9時から」") {
		t.Fatalf("outbox overlay:\n%s", s)
	}
	h.key("d", "y") // discard
	if s := h.screen(); !strings.Contains(s, "未送信の変更はありません") {
		t.Fatalf("discard should empty the outbox:\n%s", s)
	}
	h.key("esc")
	if s := h.screen(); strings.Contains(s, "区役所は9時から") {
		t.Fatalf("discarded comment should be gone:\n%s", s)
	}
}

func TestPromptEscCancels(t *testing.T) {
	t.Parallel()
	h := newHarness(t, 140, 30)
	h.key("a")
	h.typeText("書きかけ")
	h.key("esc", "esc") // (it asks once more)
	if h.m.prompt.mode != promptNone || strings.Contains(h.screen(), "書きかけ") {
		t.Fatal("esc should cancel without creating")
	}
}

func addFixtureExtras(t *testing.T, st *store.Store) {
	t.Helper()
	ctx := context.Background()
	ref := func(gid, name string) *asana.Ref { return &asana.Ref{GID: gid, Name: name} }
	in := func(sec string) []asana.Membership {
		return []asana.Membership{{Project: ref("p1", ""), Section: ref(sec, "")}}
	}
	if err := st.UpsertTasks(ctx, []asana.Task{
		{GID: "t1", Name: "ソファを買う", Notes: "リビング用", DueOn: "2026-11-20", Assignee: ref("me", "Me"), Memberships: in("s1"),
			Tags: []asana.Ref{{GID: "g1", Name: "買い物"}}},
		{GID: "t4", Name: "ガスの契約", Assignee: ref("u2", "Partner"), Memberships: in("s2"), Tags: []asana.Ref{{GID: "g2", Name: "手続き系"}}},
	}); err != nil {
		t.Fatal(err)
	}
	var stories []asana.Story
	for i := 1; i <= 5; i++ {
		stories = append(stories, asana.Story{GID: fmt.Sprintf("c%d", i), Type: "comment", Text: fmt.Sprintf("コメント%d番", i),
			CreatedBy: ref("u2", "Partner"), CreatedAt: testNow.Add(time.Duration(i) * time.Minute)})
	}
	if err := st.ReplaceStories(ctx, "t1", stories, testNow); err != nil {
		t.Fatal(err)
	}
}

func newHarnessWithExtras(t *testing.T, w, h int) *harness {
	st := fixtureStore(t)
	addFixtureExtras(t, st)
	m := New(context.Background(), onStore(st, Deps{Now: func() time.Time { return testNow }}))
	hs := &harness{t: t, m: m}
	hs.send(tea.WindowSizeMsg{Width: w, Height: h})
	hs.run(m.Init())
	return hs
}

func TestBoardViewAndCardMoves(t *testing.T) {
	t.Parallel()
	h := newHarnessWithExtras(t, 140, 30)
	h.key("v", "v") // My Tasks: list -> calendar (no board outside projects)
	if h.m.boardActive() || !h.m.calendarActive() {
		t.Fatal("v in My Tasks should switch to the calendar")
	}
	h.key("v", "v")                                    // back to the list
	h.key("h", "j", "j", "j", "j", "j", "l", "v", "v") // open the project, show the board
	if !h.m.boardActive() {
		t.Fatal("board should be active")
	}
	s := h.flat()
	for _, want := range []string{"ボード", "家具  1", "手続き  3", "ソファを買う", "ガスの契約"} {
		if !strings.Contains(s, want) {
			t.Fatalf("board missing %q:\n%s", want, s)
		}
	}
	if h.selected() != "t1" {
		t.Fatalf("selected %q", h.selected())
	}
	h.moveCardTo("手続き") // move ソファ
	if s := h.flat(); !strings.Contains(s, "家具  0") || !strings.Contains(s, "手続き  4") || h.m.outbox.pending != 1 {
		t.Fatalf("card should move to the next column:\n%s", s)
	}
	if h.selected() != "t1" || h.m.board.col != 1 {
		t.Fatalf("cursor should follow the moved card: %q col %d", h.selected(), h.m.board.col)
	}
	h.moveCardTo("家具") // and back: the move cancels out
	if s := h.flat(); !strings.Contains(s, "家具  1") || h.m.outbox.pending != 0 {
		t.Fatalf("moving back should cancel the move:\n%s", s)
	}
	h.key("l", "j")
	if h.selected() != "t3" { // 手続き: t2, t3, t4 by due date
		t.Fatalf("j in column should move down, got %q", h.selected())
	}
	h.key("enter")
	if !h.m.zoom || !strings.Contains(h.screen(), "[項目]") {
		t.Fatalf("enter on a card should open the zoomed detail:\n%s", h.screen())
	}
	h.key("esc", "v", "v") // board -> calendar -> list
	if h.m.boardActive() || h.selected() != "t3" {
		t.Fatalf("v should go back to the list keeping the selection, got %q", h.selected())
	}
}

// The comments' tab has every comment, beside the list and full screen.
func TestZoomShowsAllComments(t *testing.T) {
	t.Parallel()
	h := newHarnessWithExtras(t, 140, 40)
	h.key("G") // ソファを買う (t1)
	h.showTab(tabTalk)
	s := h.screen()
	if !strings.Contains(s, "コメント1番") || !strings.Contains(s, "コメント5番") {
		t.Fatalf("the side pane should show every comment:\n%s", s)
	}
	h.key("enter")
	s = h.screen()
	if !strings.Contains(s, "コメント1番") || !strings.Contains(s, "コメント5番") || strings.Contains(s, "★ マイタスク") {
		t.Fatalf("zoom should show every comment, full screen:\n%s", s)
	}
	h.key("esc")
	if h.m.zoom || h.m.focus != paneList {
		t.Fatal("esc should leave the full screen")
	}
}

func TestTagFilter(t *testing.T) {
	t.Parallel()
	h := newHarnessWithExtras(t, 140, 30)
	h.tagPicker()
	s := h.screen()
	if !strings.Contains(s, "タグで絞り込む") || !strings.Contains(s, "#買い物") || !strings.Contains(s, "#手続き系") {
		t.Fatalf("tag picker:\n%s", s)
	}
	h.key("enter") // the first tag (the cursor starts on it); the chooser stays open
	if h.m.picker == nil || len(h.m.list.tagFilters) != 1 {
		t.Fatalf("one tag chosen, chooser open: %v", h.m.list.tagFilters)
	}
	tag := h.m.list.tagFilters[0].name
	h.key("esc", "h", "j", "j", "j", "j", "j", "l") // project view shows all assignees
	var gids []string
	for _, r := range h.m.list.rows {
		if r.task != nil {
			gids = append(gids, r.task.GID)
		}
	}
	want := map[string]string{"買い物": "t1", "手続き系": "t4"}[tag]
	if len(gids) != 1 || gids[0] != want || !strings.Contains(h.screen(), "#"+tag) {
		t.Fatalf("tag %q: rows %v", tag, gids)
	}
	h.tagPicker()
	h.key("g", "enter") // "絞り込みを外す"
	if len(h.m.list.tagFilters) != 0 {
		t.Fatal("first picker item should clear the filter")
	}
}

func TestMoveWithSectionPicker(t *testing.T) {
	t.Parallel()
	h := newHarnessWithExtras(t, 140, 30)
	h.key("G") // ソファを買う in My Tasks (one project → picker allowed)
	h.key("m", "m")
	if s := h.screen(); !strings.Contains(s, "╭ 別のセクションへ ─") || !strings.Contains(s, "手続き") || !strings.Contains(s, "現在") {
		t.Fatalf("section picker:\n%s", s)
	}
	h.key("j", "enter")
	d, err := storeOf(h.m).GetTask(context.Background(), "t1")
	if err != nil || d.Memberships[0].SectionName != "手続き" || !d.Pending {
		t.Fatalf("task should move to 手続き: %+v %v", d.Memberships, err)
	}
}

func TestBoardAndZoomFitTerminal(t *testing.T) {
	t.Parallel()
	for _, size := range [][2]int{{140, 30}, {90, 20}} {
		h := newHarnessWithExtras(t, size[0], size[1])
		h.key("h", "j", "j", "j", "j", "j", "l", "v", "v")
		for _, step := range []string{"board", "zoom"} {
			if step == "zoom" {
				h.key("enter")
			}
			lines := strings.Split(h.m.render(), "\n")
			if len(lines) != size[1] {
				t.Errorf("%s %dx%d: %d lines", step, size[0], size[1], len(lines))
			}
			for i, l := range lines {
				if w := ansi.StringWidth(l); w > size[0] {
					t.Errorf("%s %dx%d: line %d is %d wide", step, size[0], size[1], i, w)
				}
			}
		}
	}
}

func projectHarness(t *testing.T, st *store.Store, viewImages func([]string) tea.Cmd) *harness {
	m := New(context.Background(), onStore(st, Deps{Now: func() time.Time { return testNow }, ViewImages: viewImages}))
	hs := &harness{t: t, m: m}
	hs.send(tea.WindowSizeMsg{Width: 140, Height: 30})
	hs.run(m.Init())
	hs.key("h")
	hs.openScopeOf("p1") // open 新居プロジェクト, focus the list
	return hs
}

func (h *harness) visibleGIDs() []string {
	var out []string
	for _, r := range h.m.list.rows {
		if r.task != nil {
			out = append(out, r.task.GID)
		}
	}
	return out
}

func TestCollapseSections(t *testing.T) {
	t.Parallel()
	st := fixtureStore(t)
	h := projectHarness(t, st, nil)
	if got := h.visibleGIDs(); len(got) != 4 { // 家具: t1, 手続き: t2 t3 t4
		t.Fatalf("visible %v", got)
	}
	h.key("-") // collapse 家具 (cursor on t1)
	s := h.screen()
	if !strings.Contains(s, "▸ 家具  1") || slices.Contains(h.visibleGIDs(), "t1") {
		t.Fatalf("家具 should be collapsed:\n%s", s)
	}
	if h.selected() != "" || h.m.list.rows[h.m.list.cursor].key != "s1" {
		t.Fatal("cursor should sit on the collapsed header")
	}
	h.key("j")
	if h.selected() != "t2" {
		t.Fatalf("j should move past the collapsed group, got %q", h.selected())
	}

	// The collapsed state survives a restart (it is stored in the local store).
	h2 := projectHarness(t, st, nil)
	if got := h2.visibleGIDs(); len(got) != 3 {
		t.Fatalf("collapsed state not restored: %v", got)
	}
	h2.key("g", "enter") // expand with enter on the header
	if got := h2.visibleGIDs(); len(got) != 4 {
		t.Fatalf("enter should expand: %v", got)
	}

	h2.key("_")
	if got := h2.visibleGIDs(); len(got) != 0 || !strings.Contains(h2.screen(), "▸ 手続き  3") {
		t.Fatalf("_ should collapse all:\n%s", h2.screen())
	}
	h2.key("=")
	if got := h2.visibleGIDs(); len(got) != 4 {
		t.Fatalf("= should expand all: %v", got)
	}
}

func TestRenameSectionFromListAndBoard(t *testing.T) {
	t.Parallel()
	st := fixtureStore(t)
	h := projectHarness(t, st, nil)
	h.key("j") // cursor in 手続き
	h.byName("rename_section")
	if h.m.prompt.input.Value() != "手続き" {
		t.Fatalf("prompt should be prefilled, got %q", h.m.prompt.input.Value())
	}
	h.typeText("（役所）")
	h.key("enter")
	if s := h.screen(); !strings.Contains(s, "▾ 手続き（役所）") || h.m.outbox.pending != 1 {
		t.Fatalf("renamed section:\n%s", s)
	}
	h.key("v", "v") // board opens on the selected task's column (手続き（役所）)
	h.byName("rename_section")
	if h.m.prompt.input.Value() != "手続き（役所）" {
		t.Fatalf("board rename should target the column, got %q", h.m.prompt.input.Value())
	}
	h.key("esc")
	h.key("!")
	if s := h.screen(); !strings.Contains(s, "セクション名を「手続き」から「手続き（役所）」に変更") {
		t.Fatalf("outbox:\n%s", s)
	}
}

func TestViewImages(t *testing.T) {
	t.Parallel()
	st := fixtureStore(t)
	ctx := context.Background()
	dir := t.TempDir()
	cached := filepath.Join(dir, "a1-plan.png")
	if err := os.WriteFile(cached, []byte("png"), 0o600); err != nil {
		t.Fatal(err)
	}
	_ = st.ReplaceAttachments(ctx, "t1", []asana.Attachment{{GID: "a1", Name: "plan.png", Size: 2048}, {GID: "a2", Name: "見積.pdf"}})
	_ = st.SetAttachmentPath(ctx, "a1", cached)
	_ = st.ReplaceStories(ctx, "t1", nil, testNow)

	var viewed []string
	h := projectHarness(t, st, func(paths []string) tea.Cmd { viewed = paths; return nil })
	h.key("enter")
	s := h.flat()
	for _, want := range []string{"添付 2", "plan.png  2 KB  ✓保存済み", "見積.pdf"} {
		if !strings.Contains(s, want) {
			t.Fatalf("detail missing %q:\n%s", want, s)
		}
	}
	h.key("esc", "o", "i") // offline: uses the cached file, skips the non-image
	if len(viewed) != 1 || viewed[0] != cached {
		t.Fatalf("viewed %v", viewed)
	}

	h.key("j", "o", "i") // t2 has no attachments
	if !strings.Contains(h.screen(), "添付ファイルはまだ取得していません") && !strings.Contains(h.screen(), "画像はありません") {
		t.Fatalf("status for no images:\n%s", h.screen())
	}
}

func TestInlineImagesInNotes(t *testing.T) {
	t.Parallel()
	st := fixtureStore(t)
	ctx := context.Background()
	notes := "めっちゃ見にくいな\n\nこれ\n\nhttps://app.asana.com/app/asana/-/get_asset?asset_id=1220507679870013\n\nこれ"
	if err := st.UpsertTasks(ctx, []asana.Task{{GID: "t1", Name: "ソファを買う", Notes: notes, DueOn: "2026-11-20",
		Assignee: &asana.Ref{GID: "me"}, Memberships: []asana.Membership{{Project: &asana.Ref{GID: "p1"}, Section: &asana.Ref{GID: "s1"}}}}}); err != nil {
		t.Fatal(err)
	}
	var viewed []string
	h := projectHarness(t, st, func(p []string) tea.Cmd { viewed = p; return nil })
	s := h.screen()
	if strings.Contains(s, "get_asset") || !strings.Contains(s, "[画像1]") {
		t.Fatalf("inline image link should be shown as [画像1]:\n%s", s)
	}
	h.key("o", "i") // offline and not cached: cannot fetch
	if len(viewed) != 0 || !strings.Contains(h.screen(), "オフラインのため画像を取得できません") {
		t.Fatalf("offline inline image:\n%s", h.screen())
	}
}

func TestMarkdownDescriptionAndComments(t *testing.T) {
	t.Parallel()
	st := fixtureStore(t)
	ctx := context.Background()
	if err := st.UpsertTasks(ctx, []asana.Task{{GID: "t1", Name: "ソファを買う", Notes: "plain", DueOn: "2026-11-20",
		HTMLNotes: "<body><h1>候補</h1><strong>予算</strong>は10万円\n<ul><li>ニトリ</li><li>無印</li></ul></body>",
		Assignee:  &asana.Ref{GID: "me"}, Memberships: []asana.Membership{{Project: &asana.Ref{GID: "p1"}, Section: &asana.Ref{GID: "s1"}}}}}); err != nil {
		t.Fatal(err)
	}
	_ = st.ReplaceStories(ctx, "t1", []asana.Story{{GID: "c1", Type: "comment", Text: "x",
		HTMLText: "<body><em>見に行った</em></body>", CreatedBy: &asana.Ref{GID: "u2", Name: "Partner"}}}, testNow)
	h := projectHarness(t, st, nil)
	s := h.screen()
	h.showTab(tabTalk)
	s += h.screen()
	for _, want := range []string{"候補", "予算は10万円", "• ニトリ", "• 無印", "見に行った"} {
		if !strings.Contains(s, want) {
			t.Fatalf("markdown detail missing %q:\n%s", want, s)
		}
	}
	for _, unwanted := range []string{"<strong>", "**予算**", "<li>", "plain"} {
		if strings.Contains(s, unwanted) {
			t.Fatalf("raw markup %q should not be shown:\n%s", unwanted, s)
		}
	}
}

func TestDetailWidthAndSidebar(t *testing.T) {
	t.Parallel()
	st := fixtureStore(t)
	h := projectHarness(t, st, nil)
	_, _, before := h.m.paneWidths()
	h.key("}", "}")
	_, lw, after := h.m.paneWidths()
	if after <= before || h.m.detailRatio != 60 {
		t.Fatalf("} should widen the detail: %d -> %d (ratio %d)", before, after, h.m.detailRatio)
	}
	h.key("}", "}", "}", "}")
	if _, lw, _ = h.m.paneWidths(); lw < minListWidth {
		t.Fatalf("list must stay usable, got %d", lw)
	}
	h.key("v", "b", "esc")
	if sw, _, _ := h.m.paneWidths(); sw != 0 || strings.Contains(h.screen(), "★ マイタスク") {
		t.Fatal("v b should hide the sidebar")
	}
	// Layout is remembered across restarts.
	m2 := New(context.Background(), onStore(st, Deps{Now: func() time.Time { return testNow }}))
	h2 := &harness{t: t, m: m2}
	h2.send(tea.WindowSizeMsg{Width: 140, Height: 30})
	h2.run(m2.Init())
	if !h2.m.hideSidebar || h2.m.detailRatio != 80 {
		t.Fatalf("layout not restored: hide=%v ratio=%d", h2.m.hideSidebar, h2.m.detailRatio)
	}
	h2.key("h") // from the list, h brings the sidebar back
	if h2.m.hideSidebar || h2.m.focus != paneSidebar {
		t.Fatal("h should show the sidebar again")
	}
	for _, size := range [][2]int{{140, 30}, {100, 24}} {
		h.send(tea.WindowSizeMsg{Width: size[0], Height: size[1]})
		for i, l := range strings.Split(h.m.render(), "\n") {
			if w := ansi.StringWidth(l); w > size[0] {
				t.Errorf("%v line %d is %d wide", size, i, w)
			}
		}
	}
}

func TestInlineImagePlaceholders(t *testing.T) {
	t.Parallel()
	st := fixtureStore(t)
	ctx := context.Background()
	dir := t.TempDir()
	img := image.NewRGBA(image.Rect(0, 0, 200, 100))
	var buf bytes.Buffer
	_ = png.Encode(&buf, img)
	path := filepath.Join(dir, "a9-photo.png")
	if err := os.WriteFile(path, buf.Bytes(), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := st.UpsertTasks(ctx, []asana.Task{{GID: "t1", Name: "ソファを買う", DueOn: "2026-11-20",
		HTMLNotes: `<body>上<img data-asana-gid="9">下</body>`,
		Assignee:  &asana.Ref{GID: "me"}, Memberships: []asana.Membership{{Project: &asana.Ref{GID: "p1"}, Section: &asana.Ref{GID: "s1"}}}}}); err != nil {
		t.Fatal(err)
	}
	_ = st.UpsertAttachment(ctx, "t1", asana.Attachment{GID: "9", Name: "photo.png"})
	_ = st.SetAttachmentPath(ctx, "9", path)

	m := New(context.Background(), onStore(st, Deps{Now: func() time.Time { return testNow }, InlineImages: true}))
	m.cache.cellW, m.cache.cellH = 10, 20
	h := &harness{t: t, m: m}
	h.send(tea.WindowSizeMsg{Width: 140, Height: 30})
	h.run(m.Init())
	h.key("h", "j", "j", "j", "j", "j", "l")

	out := h.m.render()
	if !strings.Contains(out, "\U0010EEEE") {
		t.Fatalf("detail should contain kitty placeholders:\n%s", ansi.Strip(out))
	}
	plain := ansi.Strip(out)
	if strings.Index(plain, "上") > strings.Index(plain, "\U0010EEEE") || strings.Index(plain, "\U0010EEEE") > strings.Index(plain, "下") {
		t.Fatal("image should be drawn between 上 and 下")
	}
	got := h.m.cache.inline["9"]
	if got == nil || got.sentCols != 20 || got.sentRows != 5 { // 200x100 px with 10x20 cells
		t.Fatalf("placement = %+v", got)
	}
	for i, l := range strings.Split(out, "\n") {
		if w := ansi.StringWidth(l); w > 140 {
			t.Errorf("line %d is %d wide", i, w)
		}
	}
}

func addSubtasks(t *testing.T, st *store.Store) {
	t.Helper()
	ctx := context.Background()
	ref := func(gid, name string) *asana.Ref { return &asana.Ref{GID: gid, Name: name} }
	if err := st.UpsertTasks(ctx, []asana.Task{
		{GID: "t1", Name: "ソファを買う", DueOn: "2026-11-20", Assignee: ref("me", "Me"), NumSubtasks: 2,
			Memberships: []asana.Membership{{Project: ref("p1", ""), Section: ref("s1", "")}}},
		{GID: "t1a", Name: "サイズを測る", Parent: ref("t1", ""), NumSubtasks: 1},
		{GID: "t1b", Name: "予算を決める", Parent: ref("t1", ""), Assignee: ref("me", "Me")},
		{GID: "t1a1", Name: "メジャーを買う", Parent: ref("t1a", "")},
	}); err != nil {
		t.Fatal(err)
	}
	_ = st.UpsertUsers(ctx, []asana.User{{GID: "me", Name: "Me"}, {GID: "u2", Name: "Partner"}})
}

func TestSubtaskTree(t *testing.T) {
	t.Parallel()
	st := fixtureStore(t)
	addSubtasks(t, st)
	h := projectHarness(t, st, nil) // cursor on ソファを買う (t1)
	// (the count is on the item's second line, Issue #290)
	if !strings.Contains(itemOf(t, h.screen(), "☐ ソファを買う"), "↳2") {
		t.Fatalf("subtask count:\n%s", h.screen())
	}
	h.key("l") // expand
	s := h.screen()
	if !strings.Contains(itemOf(t, s, "☐ ソファを買う"), "▾2") || !strings.Contains(itemOf(t, s, "└ ☐ サイズを測る"), "↳1") {
		t.Fatalf("expanded tree counts:\n%s", s)
	}
	for _, want := range []string{"└ ☐ サイズを測る", "└ ☐ 予算を決める"} {
		if !strings.Contains(s, want) {
			t.Fatalf("expanded tree missing %q:\n%s", want, s)
		}
	}
	if !strings.Contains(s, "▾ 家具  1") {
		t.Fatal("expanded subtasks should not change the task count")
	}
	h.key("j", "l") // into サイズを測る, expand it
	if !strings.Contains(h.screen(), "  └ ☐ メジャーを買う") {
		t.Fatalf("nested subtask:\n%s", h.screen())
	}
	h.key("j", "h") // on メジャーを買う: h jumps to its parent
	if h.selected() != "t1a" {
		t.Fatalf("h should move to the parent, got %q", h.selected())
	}
	h.key("h") // collapse t1a
	if slices.Contains(h.visibleGIDs(), "t1a1") {
		t.Fatal("h on an expanded task should collapse it")
	}
	h.key("x") // complete a subtask from the tree
	if d, _ := st.GetTask(context.Background(), "t1a"); !d.Completed || !d.Pending {
		t.Fatalf("subtask should be completed locally: %+v", d.TaskSummary)
	}
	h.key("v", "v") // board: subtasks are not cards
	if strings.Contains(h.screen(), "予算を決める") {
		t.Fatalf("board should not show subtasks as cards:\n%s", h.screen())
	}
}

func TestSubtaskShownWithParentInMyTasks(t *testing.T) {
	t.Parallel()
	st := fixtureStore(t)
	addSubtasks(t, st)
	m := New(context.Background(), onStore(st, Deps{Now: func() time.Time { return testNow }}))
	h := &harness{t: t, m: m}
	h.send(tea.WindowSizeMsg{Width: 160, Height: 30})
	h.run(m.Init())
	if !strings.Contains(itemOf(t, h.screen(), "☐ 予算を決める"), "⊂ ソファを買う") {
		t.Fatalf("subtask in My Tasks should show its parent:\n%s", h.screen())
	}
}

func TestCreateSubtask(t *testing.T) {
	t.Parallel()
	st := fixtureStore(t)
	addSubtasks(t, st)
	h := projectHarness(t, st, nil)
	h.key("a", "tab")
	if ls := h.addLines(); !strings.Contains(ls[0], "[サブタスク]") || !strings.Contains(ls[1], "「ソファを買う」") {
		t.Fatalf("prompt:\n%s", h.screen())
	}
	h.typeText("配送日を決める due:明日")
	h.key("enter", "esc")
	s := h.screen()
	if !strings.Contains(itemOf(t, s, "☐ ソファを買う"), "▾3") || !strings.Contains(itemOf(t, s, "└ ☐ 配送日を決める"), "↑ 未送信") {
		t.Fatalf("new subtask should appear under its expanded parent:\n%s", s)
	}
	if got := h.m.selectedTask(); got == nil || got.Name != "配送日を決める" || got.DueOn != "2026-11-14" || got.ParentGID != "t1" {
		t.Fatalf("new subtask should be selected: %+v", got)
	}
}

func TestChangeAssignee(t *testing.T) {
	t.Parallel()
	st := fixtureStore(t)
	addSubtasks(t, st)
	h := projectHarness(t, st, nil) // ソファを買う, assigned to Me
	h.key("s", "a")
	s := h.flat()
	for _, want := range []string{"項目を変える", "╭ 担当者 ─", "Me（自分）  現在", "Partner", "（未割り当て）"} {
		if !strings.Contains(s, want) {
			t.Fatalf("assignee picker missing %q:\n%s", want, s)
		}
	}
	h.key("j", "enter") // Partner
	d, _ := st.GetTask(context.Background(), "t1")
	if d.Assignee == nil || d.Assignee.GID != "u2" || !d.Pending {
		t.Fatalf("assignee should be Partner: %+v", d.Assignee)
	}
	h.key("s", "a", "G", "enter") // unassign
	if d, _ := st.GetTask(context.Background(), "t1"); d.Assignee != nil {
		t.Fatalf("should be unassigned: %+v", d.Assignee)
	}
}

func TestDetailSubtaskNavigation(t *testing.T) {
	t.Parallel()
	st := fixtureStore(t)
	addSubtasks(t, st)
	h := projectHarness(t, st, nil) // ソファを買う
	h.key("enter")
	if !h.m.zoom || !strings.Contains(h.screen(), "＋ サブタスクを追加") {
		t.Fatalf("enter in the list should open the detail full screen:\n%s", h.screen())
	}
	h.cursorToSubtask("t1b") // 予算を決める
	h.key("x")               // completes the selected subtask, not the parent
	if d, _ := st.GetTask(context.Background(), "t1b"); !d.Completed {
		t.Fatal("x should complete the selected subtask")
	}
	if d, _ := st.GetTask(context.Background(), "t1"); d.Completed {
		t.Fatal("parent must stay open")
	}
	h.cursorToSubtask("t1a")
	h.key("enter") // open サイズを測る
	s := h.screen()
	if !strings.Contains(s, "← backspace で戻る") || !strings.Contains(s, "サイズを測る") || !strings.Contains(s, "メジャーを買う") {
		t.Fatalf("subtask detail:\n%s", s)
	}
	h.key("a", "tab")
	h.typeText("巻き尺を借りる")
	h.key("enter", "esc")
	d, _ := st.GetTask(context.Background(), "t1a")
	if len(d.Subtasks) != 2 || !strings.Contains(h.screen(), "巻き尺を借りる") {
		t.Fatalf("a tab in the detail should add a subtask to the shown task:\n%s", h.screen())
	}
	if h.m.detailGID() != "t1a" {
		t.Fatalf("detail should stay on the subtask, got %q", h.m.detailGID())
	}
	h.key("backspace")
	if h.m.detailGID() != "t1" || h.m.selectedSubtask() == nil || h.m.selectedSubtask().GID != "t1a" {
		t.Fatalf("backspace should return to the parent with the subtask selected: %q %+v", h.m.detailGID(), h.m.selectedSubtask())
	}
	h.key("esc")
	if h.m.zoom {
		t.Fatal("esc should close the full screen detail")
	}
}

// chooseFilter picks a filter from the f chooser.
func (h *harness) chooseFilter(f filterMode) {
	h.t.Helper()
	h.key("f") // (its cursor is on the status)
	for range filterCount {
		if h.m.list.filter != f {
			h.key("right")
		}
	}
	if h.m.list.filter != f {
		h.t.Fatalf("the status %v is not reached (%s)", f, h.m.status)
	}
	h.key("esc")
}

// cursorToSubtask moves the detail cursor onto a subtask.
func (h *harness) cursorToSubtask(gid string) {
	h.t.Helper()
	h.key("g")
	for range 40 {
		if sub := h.m.selectedSubtask(); sub != nil && sub.GID == gid {
			return
		}
		h.key("j")
	}
	h.t.Fatalf("subtask %s not reachable in the detail", gid)
}

// fakeEditor replaces the file content when "run".
func fakeEditor(t *testing.T, edit func(string) string) func(string, func(error) tea.Msg) tea.Cmd {
	return func(path string, done func(error) tea.Msg) tea.Cmd {
		return func() tea.Msg {
			b, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(path, []byte(edit(string(b))), 0o600); err != nil {
				t.Fatal(err)
			}
			return done(nil)
		}
	}
}

func TestEditTaskInEditor(t *testing.T) {
	t.Parallel()
	st := fixtureStore(t)
	addSubtasks(t, st)
	ctx := context.Background()
	_ = st.UpsertTasks(ctx, []asana.Task{{GID: "t1", Name: "ソファを買う", DueOn: "2026-11-20", NumSubtasks: 2,
		HTMLNotes: "<body>候補は<strong>ニトリ</strong></body>", Assignee: &asana.Ref{GID: "me", Name: "Me"},
		Memberships: []asana.Membership{{Project: &asana.Ref{GID: "p1"}, Section: &asana.Ref{GID: "s1"}}}}})
	var seen string
	m := New(ctx, onStore(st, Deps{Now: func() time.Time { return testNow }, RunEditor: fakeEditor(t, func(s string) string {
		seen = s
		s = strings.Replace(s, "name: ソファを買う", "name: ソファを買う（3人掛け）", 1)
		s = strings.Replace(s, "due: 2026-11-20", "due: +7d", 1)
		s = strings.Replace(s, "\nassignee: me\n", "\nassignee: Partner\n", 1)
		s = strings.Replace(s, "section: 家具", "section: 手続き", 1)
		return s + "\n## 予算\n- 10万円まで\n"
	})}))
	h := &harness{t: t, m: m}
	h.send(tea.WindowSizeMsg{Width: 140, Height: 30})
	h.run(m.Init())
	h.key("h", "j", "j", "j", "j", "j", "l", "e")

	for _, want := range []string{"name: ソファを買う\n", "due: 2026-11-20\n", "assignee: me\n", "completed: false\n", "section: 家具\n", "候補は**ニトリ**"} {
		if !strings.Contains(seen, want) {
			t.Fatalf("editor file missing %q:\n%s", want, seen)
		}
	}
	d, _ := st.GetTask(ctx, "t1")
	// due: +7d from testNow (11/13) is 11/20, the same date, so the due date is unchanged.
	if d.DueOn != "2026-11-20" {
		t.Fatalf("due = %q", d.DueOn)
	}
	if d.Name != "ソファを買う（3人掛け）" || d.Assignee == nil || d.Assignee.GID != "u2" || d.Memberships[0].SectionName != "手続き" {
		t.Fatalf("task after edit: %+v assignee=%+v", d.TaskSummary, d.Assignee)
	}
	if !strings.Contains(d.HTMLNotes, "<strong>ニトリ</strong>") || !strings.Contains(d.HTMLNotes, "<h2>予算</h2>") || !strings.Contains(d.HTMLNotes, "<li>10万円まで</li>") {
		t.Fatalf("html_notes = %q", d.HTMLNotes)
	}
	ops, _ := st.ListOps(ctx)
	var kinds []store.Kind
	for _, op := range ops {
		kinds = append(kinds, op.Kind)
		if op.Kind == store.OpUpdateTask {
			if _, ok := op.Payload["html_notes"]; !ok {
				t.Fatalf("update should carry html_notes: %+v", op.Payload)
			}
		}
	}
	if !slices.Contains(kinds, store.OpUpdateTask) || !slices.Contains(kinds, store.OpMoveTask) {
		t.Fatalf("ops = %v", kinds)
	}
	if s := h.screen(); !strings.Contains(s, "予算") || !strings.Contains(s, "ソファを買う（3人掛け）") {
		t.Fatalf("detail should show the edited task:\n%s", s)
	}
}

func TestEditTaskErrorsAndNoChange(t *testing.T) {
	t.Parallel()
	st := fixtureStore(t)
	editFn := func(s string) string { return s }
	m := New(context.Background(), onStore(st, Deps{Now: func() time.Time { return testNow },
		RunEditor: func(path string, done func(error) tea.Msg) tea.Cmd { return fakeEditor(t, editFn)(path, done) }}))
	h := &harness{t: t, m: m}
	h.send(tea.WindowSizeMsg{Width: 140, Height: 30})
	h.run(m.Init())
	h.key("e")
	if !strings.Contains(h.screen(), "変更はありません") {
		t.Fatalf("unchanged file:\n%s", h.screen())
	}
	editFn = func(s string) string { return strings.Replace(s, "name: 転居届を出す", "name:", 1) }
	h.key("e")
	if s := h.screen(); !strings.Contains(s, "編集内容を読めませんでした") || !strings.Contains(s, "name（タスク名）が空です") {
		t.Fatalf("parse error should be reported:\n%s", s)
	}
}

func TestCommentInEditor(t *testing.T) {
	t.Parallel()
	st := fixtureStore(t)
	m := New(context.Background(), onStore(st, Deps{Now: func() time.Time { return testNow },
		RunEditor: fakeEditor(t, func(s string) string { return s + "**明日**行きます\n- 印鑑\n- 免許証\n" })}))
	h := &harness{t: t, m: m}
	h.send(tea.WindowSizeMsg{Width: 140, Height: 30})
	h.run(m.Init())
	h.key("c")
	h.send(tea.KeyPressMsg{Code: 'e', Mod: tea.ModCtrl})
	d, _ := st.GetTask(context.Background(), "t2")
	if len(d.Stories) != 1 || !strings.Contains(d.Stories[0].HTMLText, "<strong>明日</strong>") || !strings.Contains(d.Stories[0].Text, "明日行きます") {
		t.Fatalf("comment = %+v", d.Stories)
	}
	h.showTab(tabTalk)
	if s := h.screen(); !strings.Contains(s, "明日行きます") || !strings.Contains(s, "• 印鑑") {
		t.Fatalf("comment should render as markdown:\n%s", s)
	}
}

func TestWhichKeyMenu(t *testing.T) {
	t.Parallel()
	st := fixtureStore(t)
	addSubtasks(t, st)
	h := projectHarness(t, st, nil)
	h.key("space")
	s := h.screen()
	for _, want := range []string{"ほかの操作", "タスク", "プロジェクト", "行き先", "複製する", "メンバー", "今すぐ同期"} {
		if !strings.Contains(s, want) {
			t.Fatalf("menu missing %q:\n%s", want, s)
		}
	}
	h.key("t", "d") // space t d: duplicate
	if h.m.prompt.mode != promptDuplicate {
		t.Fatalf("space t d should ask the copy's name:\n%s", h.screen())
	}
	h.key("esc", "space", "esc")
	if h.m.showing(overlayMenu) || h.m.prompt.mode != promptNone {
		t.Fatal("esc should close the menu")
	}

	// In the sidebar there is no task: task actions are not offered.
	h.key("h", "space", "t", "d")
	if h.m.prompt.mode != promptNone || !h.m.showing(overlayMenu) {
		t.Fatalf("duplicate done in the sidebar:\n%s", h.screen())
	}
	h.key("esc", "esc", "space", "Z")
	if h.m.overlay != overlayMenu || h.m.prompt.mode != promptNone || h.m.picker != nil {
		t.Fatal("unknown menu key should do nothing")
	}
	h.key("esc")

	h.key("?")
	if s := h.screen(); !strings.Contains(s, "ヘルプ") || !strings.Contains(s, "この画面") {
		t.Fatalf("help:\n%s", s)
	}
}

func TestDetailFieldsAreChosenFromLists(t *testing.T) {
	t.Parallel()
	st := fixtureStore(t)
	addSubtasks(t, st)
	ctx := context.Background()
	h := projectHarness(t, st, nil) // ソファを買う, due 11/20, assignee Me
	h.key("enter")
	cursorTo := func(kind itemKind) {
		t.Helper()
		h.key("g")
		for range 20 {
			if it := h.m.currentItem(); it != nil && it.kind == kind {
				return
			}
			h.key("j")
		}
		t.Fatalf("item %d not reachable", kind)
	}

	cursorTo(itemDue)
	h.key("enter")
	if s := h.screen(); !strings.Contains(s, "明日") || !strings.Contains(s, "日付を入れる…") || !strings.Contains(s, "期日なし") {
		t.Fatalf("due chooser:\n%s", s)
	}
	h.key("g", "j", "enter") // 明日
	if d, _ := st.GetTask(ctx, "t1"); d.DueOn != "2026-11-14" {
		t.Fatalf("due = %q", d.DueOn)
	}
	cursorTo(itemDue)
	h.key("enter", "G", "k", "enter") // 日付を入力…
	h.m.prompt.input.SetValue("")
	h.typeText("2026-12-24")
	h.key("enter")
	if d, _ := st.GetTask(ctx, "t1"); d.DueOn != "2026-12-24" {
		t.Fatalf("typed due = %q", d.DueOn)
	}
	cursorTo(itemDue)
	h.key("enter", "G", "enter") // 期日なし
	if d, _ := st.GetTask(ctx, "t1"); d.DueOn != "" {
		t.Fatalf("due should be cleared: %q", d.DueOn)
	}

	cursorTo(itemAssignee)
	h.key("enter")
	if h.m.picker == nil || h.m.picker.kind != pickAssignee {
		t.Fatal("enter on 担当 should open the member chooser")
	}
	h.key("esc")

	cursorTo(itemCompleted)
	h.key("enter")
	if d, _ := st.GetTask(ctx, "t1"); !d.Completed {
		t.Fatal("enter on 状態 should toggle completion")
	}
}

func TestTagEditor(t *testing.T) {
	t.Parallel()
	st := fixtureStore(t)
	addSubtasks(t, st)
	ctx := context.Background()
	_ = st.UpsertWorkspaces(ctx, []asana.Workspace{{GID: "w1"}})
	_ = st.UpsertTasks(ctx, []asana.Task{{GID: "t1", Name: "ソファを買う", DueOn: "2026-11-20", NumSubtasks: 2, Workspace: &asana.Ref{GID: "w1"},
		Assignee: &asana.Ref{GID: "me"}, Tags: []asana.Ref{{GID: "g1", Name: "買い物"}},
		Memberships: []asana.Membership{{Project: &asana.Ref{GID: "p1"}, Section: &asana.Ref{GID: "s1"}}}}})
	_ = st.UpsertTags(ctx, []asana.Tag{{GID: "g2", Name: "急ぎ"}}) // a workspace tag no task uses yet
	h := projectHarness(t, st, nil)
	h.key("s", "t")
	s := h.screen()
	if !strings.Contains(s, "[✓] #買い物") || !strings.Contains(s, "[ ] #急ぎ") || !strings.Contains(s, "＋ 新しいタグを作る…") {
		t.Fatalf("tag chooser:\n%s", s)
	}
	h.key("g", "enter") // 急ぎ (sorted: 急ぎ, 買い物) — toggles on, chooser stays open
	if h.m.picker == nil || !strings.Contains(h.screen(), "[✓] #急ぎ") {
		t.Fatalf("toggle should keep the chooser open with the new state:\n%s", h.screen())
	}
	h.key("j", "space") // 買い物 off
	h.pickLabel("＋ 新しいタグを作る…")
	h.typeText("家具")
	h.key("enter")
	tags, _ := st.TaskTags(ctx, "t1")
	var names []string
	for _, tg := range tags {
		names = append(names, tg.Name)
	}
	if !slices.Equal(names, []string{"家具", "急ぎ"}) {
		t.Fatalf("tags = %v", names)
	}
	ops, _ := st.ListOps(ctx)
	var kinds []store.Kind
	for _, op := range ops {
		kinds = append(kinds, op.Kind)
	}
	if !slices.Equal(kinds, []store.Kind{store.OpAddTag, store.OpRemoveTag, store.OpAddTag}) {
		t.Fatalf("ops = %v", kinds)
	}
	// Toggling back cancels instead of queueing another change.
	h.key("q", "s", "t", "g", "enter")
	if ops, _ := st.ListOps(ctx); len(ops) != 2 {
		t.Fatalf("removing a just-added tag should cancel it: %d ops", len(ops))
	}
}

func TestEditFileUsesLocalImagePaths(t *testing.T) {
	t.Parallel()
	st := fixtureStore(t)
	ctx := context.Background()
	dir := t.TempDir()
	path := filepath.Join(dir, "attachments", "55-plan.png")
	_ = os.MkdirAll(filepath.Dir(path), 0o700)
	_ = os.WriteFile(path, []byte("png"), 0o600)
	_ = st.UpsertTasks(ctx, []asana.Task{{GID: "t2", Name: "転居届を出す", DueOn: "2026-11-10", Assignee: &asana.Ref{GID: "me"},
		HTMLNotes: `<body>図<img data-asana-gid="55"></body>`}})
	_ = st.UpsertAttachment(ctx, "t2", asana.Attachment{GID: "55", Name: "plan.png"})
	_ = st.SetAttachmentPath(ctx, "55", path)
	var seen string
	m := New(ctx, onStore(st, Deps{Now: func() time.Time { return testNow },
		RunEditor: fakeEditor(t, func(s string) string { seen = s; return s })}))
	h := &harness{t: t, m: m}
	h.send(tea.WindowSizeMsg{Width: 140, Height: 30})
	h.run(m.Init())
	h.key("e")
	if !strings.Contains(seen, "![画像]("+path+")") {
		t.Fatalf("editor file should reference the local image file:\n%s", seen)
	}
}

func TestCalendarView(t *testing.T) {
	t.Parallel()
	st := fixtureStore(t) // my tasks: t2 due 11/10, t3 due 11/13 (today), t1 due 11/20
	_ = st.UpsertWorkspaces(context.Background(), []asana.Workspace{{GID: "w1", Name: "WS"}})
	h := projectHarness(t, st, nil)
	h.key("h", "g", "l") // back to My Tasks
	h.key("v", "v")
	s := h.screen()
	for _, want := range []string{"カレンダー ・ 2026 年 11 月", "月 ", "日 ", "13", "電気の契約", "転居届を出す", "ソファを買う"} {
		if !strings.Contains(s, want) {
			t.Fatalf("calendar missing %q:\n%s", want, s)
		}
	}
	if strings.Contains(s, "ガスの契約") {
		t.Fatal("calendar should show only my tasks with a due date")
	}
	h.key("enter") // today: 電気の契約
	if h.m.picker == nil || h.m.picker.kind != pickDayTask || !strings.Contains(h.screen(), "電気の契約") {
		t.Fatalf("enter should list the day's tasks:\n%s", h.screen())
	}
	h.key("enter")
	if !h.m.zoom || h.m.detailGID() != "t3" || !strings.Contains(h.screen(), "電気の契約") {
		t.Fatalf("choosing a task should open its detail:\n%s", h.screen())
	}
	h.key("esc")
	if h.m.zoom || !h.m.calendarActive() {
		t.Fatal("esc should go back to the calendar")
	}
	h.key("j") // +7 days: 11/20
	if h.m.cal.day.Format(time.DateOnly) != "2026-11-20" {
		t.Fatalf("j should move a week, got %s", h.m.cal.day.Format(time.DateOnly))
	}
	h.key("a")
	h.typeText("内見")
	h.key("enter", "esc")
	if s := h.screen(); !strings.Contains(s, "内見") {
		t.Fatalf("a in the calendar should add a task on the selected day:\n%s", s)
	}
	h.key("]") // next month
	if s := h.screen(); !strings.Contains(s, "2026 年 12 月") || strings.Contains(s, "内見") {
		t.Fatalf("] should show December:\n%s", s)
	}
	h.key(".")
	if !strings.Contains(h.screen(), "2026 年 11 月") {
		t.Fatal(". should return to today")
	}
	h.key("v", "v")
	if h.m.calendarActive() {
		t.Fatal("v should go back to the list")
	}
}

func TestRecentUpdates(t *testing.T) {
	t.Parallel()
	st := fixtureStore(t)
	ctx := context.Background()
	ref := func(gid string) *asana.Ref { return &asana.Ref{GID: gid} }
	_ = st.UpsertTasks(ctx, []asana.Task{
		{GID: "t2", Name: "転居届を出す", Assignee: ref("me"), ModifiedAt: testNow.Add(-time.Hour)},
		{GID: "t5", Name: "年末調整", Completed: true, Assignee: ref("me"), ModifiedAt: testNow.Add(-26 * time.Hour)},
		{GID: "t3", Name: "電気の契約", Assignee: ref("u2"), ModifiedAt: testNow.AddDate(0, 0, -10)},
	})
	m := New(ctx, onStore(st, Deps{Now: func() time.Time { return testNow }}))
	h := &harness{t: t, m: m}
	h.send(tea.WindowSizeMsg{Width: 140, Height: 30})
	h.run(m.Init())
	h.key("h", "j", "l") // 最近の更新
	s := h.screen()
	for _, want := range []string{"最近の更新", "▾ 今日", "転居届を出す", "▾ 昨日", "年末調整"} {
		if !strings.Contains(s, want) {
			t.Fatalf("recent updates missing %q:\n%s", want, s)
		}
	}
	if strings.Contains(s, "電気の契約") {
		t.Fatal("tasks modified more than 7 days ago should not be listed")
	}
	if got := h.visibleGIDs(); len(got) != 2 || got[0] != "t2" {
		t.Fatalf("newest first: %v", got)
	}
}

func TestKeyBindingsAndTheme(t *testing.T) {
	t.Parallel()
	st := fixtureStore(t)
	m := New(context.Background(), onStore(st, Deps{Now: func() time.Time { return testNow },
		KeyBindings: map[string][]string{"complete": {"d"}}, Theme: "light", Accent: "#123456"}))
	h := &harness{t: t, m: m}
	h.send(tea.WindowSizeMsg{Width: 140, Height: 30})
	h.run(m.Init())
	h.key("x")
	if d, _ := st.GetTask(context.Background(), "t2"); d.Completed {
		t.Fatal("x should no longer complete after rebinding")
	}
	h.key("d")
	if d, _ := st.GetTask(context.Background(), "t2"); !d.Completed {
		t.Fatal("d should complete after rebinding complete = d")
	}
	h.key("?")
	if !strings.Contains(h.flat(), "d  済みにする") {
		t.Fatalf("help should show the rebound key:\n%s", h.screen())
	}
	h.send(tea.BackgroundColorMsg{})
	if m.dark {
		t.Fatal("theme = light must not follow the terminal background")
	}
	if fmt.Sprint(m.st.accent) == fmt.Sprint(newStyles(false, "").accent) {
		t.Fatal("accent override not applied")
	}
	if !slices.Contains(ActionIDs(), "complete") || !slices.Contains(ActionIDs(), "due") {
		t.Fatalf("ActionIDs = %v", ActionIDs())
	}
}

func TestDetailExtras(t *testing.T) {
	t.Parallel()
	st := fixtureStore(t)
	addSubtasks(t, st)
	ctx := context.Background()
	_ = st.UpsertProjects(ctx, "w1", []asana.Project{{GID: "p1", Name: "新居プロジェクト", Members: []asana.Ref{{GID: "me"}}}, {GID: "p2", Name: "家計", Members: []asana.Ref{{GID: "me"}}}}, "me")
	_ = st.ReplaceSections(ctx, "p2", []asana.Section{{GID: "s9", Name: "今月"}})
	m := New(ctx, onStore(st, Deps{Now: func() time.Time { return testNow }, CacheDir: t.TempDir()}))
	h := &harness{t: t, m: m}
	h.send(tea.WindowSizeMsg{Width: 140, Height: 40})
	h.run(m.Init())
	h.key("h", "j", "j", "j", "j", "j", "j", "l", "enter") // 新居プロジェクト (after 家計) / ソファを買う, full screen
	cursorTo := func(kind itemKind) {
		t.Helper()
		h.key("g")
		for range 40 {
			if it := h.m.currentItem(); it != nil && it.kind == kind {
				return
			}
			h.key("j")
		}
		t.Fatalf("item %d not reachable:\n%s", kind, h.screen())
	}
	cursorTo(itemLike)
	h.key("enter")
	if d, _ := st.GetTask(ctx, "t1"); !d.Liked || !strings.Contains(h.screen(), "♥ 1（いいね済み）") {
		t.Fatalf("like:\n%s", h.screen())
	}
	cursorTo(itemFollowers)
	h.key("enter", "j", "enter", "esc") // Partner
	if d, _ := st.GetTask(ctx, "t1"); len(d.Followers) != 1 || d.Followers[0].GID != "u2" {
		t.Fatalf("followers = %+v", d.Followers)
	}
	cursorTo(itemProjects)
	h.key("enter", "g", "enter", "esc") // 家計 (sorted first)
	if d, _ := st.GetTask(ctx, "t1"); len(d.Memberships) != 2 {
		t.Fatalf("memberships = %+v", d.Memberships)
	}
	if !strings.Contains(h.screen(), "家計 › 今月") || !strings.Contains(h.screen(), "新居プロジェクト › 家具") {
		t.Fatalf("second project line:\n%s", h.screen())
	}
	file := filepath.Join(t.TempDir(), "図面.png")
	_ = os.WriteFile(file, []byte("png"), 0o600)
	cursorTo(itemAddAttachment)
	h.key("enter")
	h.typeText(file)
	h.key("enter")
	if s := h.flat(); !strings.Contains(s, "添付 1") || !strings.Contains(s, "図面.png  3 B  ✓保存済み ↑") {
		t.Fatalf("attached file:\n%s", s)
	}
	h.key("space", "t", "d")
	h.key("enter") // accept "ソファを買う のコピー"
	tasks, _ := st.ListTasks(ctx, store.TaskFilter{Query: "のコピー"})
	if len(tasks) != 1 || tasks[0].Name != "ソファを買う のコピー" {
		t.Fatalf("duplicate = %+v", tasks)
	}
}

func TestProjectStatusInTUI(t *testing.T) {
	t.Parallel()
	st := fixtureStore(t)
	ctx := context.Background()
	_ = st.ReplaceStatusUpdates(ctx, "p1", []asana.StatusUpdate{{GID: "s0", StatusType: "off_track", Title: "先週",
		HTMLText: "<body><strong>見積</strong>待ち</body>", Author: &asana.Ref{Name: "Partner"}, CreatedAt: testNow.Add(-48 * time.Hour)}})
	m := New(ctx, onStore(st, Deps{Now: func() time.Time { return testNow },
		RunEditor: fakeEditor(t, func(s string) string {
			return strings.Replace(s, "status: off_track", "status: on_track", 1) + "家具の**手配**が終わった\n"
		})}))
	h := &harness{t: t, m: m}
	h.send(tea.WindowSizeMsg{Width: 140, Height: 30})
	h.run(m.Init())
	h.key("h", "j", "j", "j", "j", "j")
	if s := h.screen(); !strings.Contains(s, "遅れ") {
		t.Fatalf("the overview should show the latest status:\n%s", s)
	}
	h.key("space", "p", "l")
	s := h.screen()
	if !strings.Contains(s, "ステータス更新（新居プロジェクト）") || !strings.Contains(s, "[遅れ]  先週") || !strings.Contains(s, "見積待ち") {
		t.Fatalf("status view:\n%s", s)
	}
	h.key("W") // write a new one from the status view
	ups, _ := st.StatusUpdates(ctx, "p1")
	if len(ups) != 2 || ups[0].StatusType != "on_track" || !strings.Contains(ups[0].HTMLText, "<strong>手配</strong>") {
		t.Fatalf("new status = %+v", ups)
	}
	h.key("esc")
	if s := h.screen(); !strings.Contains(s, "順調") {
		t.Fatalf("the overview should show the new status:\n%s", s)
	}
	// Online-only actions explain themselves when offline.
	h.key("space", "p", "m")
	if !strings.Contains(h.screen(), "オフラインのためできません") {
		t.Fatalf("members offline:\n%s", h.screen())
	}
	h.byName("new_project")
	if h.m.prompt.mode != promptNone {
		t.Fatal("new project must not prompt while offline")
	}
}

// boardHarness opens the project board with an extra task t6 whose section is unknown, so
// the board has a third, gid-less "その他" column: 家具 (t1) | 手続き (t2 t3 t4) | その他 (t6).
func boardHarness(t *testing.T) (*harness, *store.Store) {
	t.Helper()
	st := fixtureStore(t)
	ref := func(gid string) *asana.Ref { return &asana.Ref{GID: gid} }
	if err := st.UpsertTasks(context.Background(), []asana.Task{
		{GID: "t6", Name: "行方不明のタスク", Assignee: ref("me"), Memberships: []asana.Membership{{Project: ref("p1"), Section: ref("s9")}}},
	}); err != nil {
		t.Fatal(err)
	}
	h := projectHarness(t, st, nil)
	h.key("v", "v")
	if !h.m.boardActive() {
		t.Fatal("board should be active")
	}
	return h, st
}

func pendingOps(t *testing.T, st *store.Store) int {
	t.Helper()
	n, _, _, err := st.OutboxCounts(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	return n
}

func TestBoardRightEdge(t *testing.T) {
	t.Parallel()
	h, st := boardHarness(t)
	if s := h.flat(); !strings.Contains(s, "その他  1") || !strings.Contains(s, "手続き  3") {
		t.Fatalf("board should have an その他 column:\n%s", s)
	}
	h.key("l", "j") // 手続き, second card
	if h.m.board.col != 1 || h.selected() != "t3" {
		t.Fatalf("col %d selected %q, want col 1 t3", h.m.board.col, h.selected())
	}

	// "その他" (no section gid) is no place to move to.
	h.key("m", "m")
	if slices.ContainsFunc(h.pickerLabels(), func(l string) bool { return strings.Contains(l, "その他") }) {
		t.Fatalf("その他 offered: %v", h.pickerLabels())
	}
	h.key("q")
	if h.m.board.col != 1 || h.selected() != "t3" || pendingOps(t, st) != 0 {
		t.Fatalf("closed: col %d selected %q pending %d", h.m.board.col, h.selected(), pendingOps(t, st))
	}

	// l to the last column, then l there does nothing.
	h.key("l")
	if h.m.board.col != 2 || h.selected() != "t6" {
		t.Fatalf("l should reach その他: col %d selected %q", h.m.board.col, h.selected())
	}
	h.key("l", "right")
	if h.m.board.col != 2 || h.selected() != "t6" {
		t.Fatalf("l on the last column should stay: col %d selected %q", h.m.board.col, h.selected())
	}

	// Out of その他 the card moves into a real section.
	h.moveCardTo("手続き")
	if h.m.board.col != 1 || h.selected() != "t6" || pendingOps(t, st) != 1 {
		t.Fatalf("m m should move the card to 手続き: col %d selected %q pending %d", h.m.board.col, h.selected(), pendingOps(t, st))
	}
	if s := h.flat(); !strings.Contains(s, "手続き  4") || strings.Contains(s, "その他") {
		t.Fatalf("その他 should disappear once empty:\n%s", s)
	}
}

func TestBoardLeftEdgeAndRows(t *testing.T) {
	t.Parallel()
	h, st := boardHarness(t)
	h.moveCardTo("家具") // where it is
	if h.m.board.col != 0 || h.selected() != "t1" || pendingOps(t, st) != 0 {
		t.Fatalf("a move to its own column should do nothing: col %d selected %q", h.m.board.col, h.selected())
	}
	h.key("l", "G")
	if h.selected() != "t4" {
		t.Fatalf("G should go to the last card, got %q", h.selected())
	}
	h.key("j") // past the end: stays
	if h.selected() != "t4" || h.m.board.row != 2 {
		t.Fatalf("j past the last card: row %d selected %q", h.m.board.row, h.selected())
	}
	h.key("h") // into 家具, which has one card: the row is clamped
	if h.m.board.col != 0 || h.m.board.row != 0 || h.selected() != "t1" {
		t.Fatalf("h into a shorter column: col %d row %d selected %q", h.m.board.col, h.m.board.row, h.selected())
	}
	h.key("k", "g")
	if h.selected() != "t1" || h.m.board.row != 0 {
		t.Fatalf("k/g at the top: row %d", h.m.board.row)
	}
	h.key("h") // h on the first column goes to the sidebar
	if h.m.focus != paneSidebar {
		t.Fatal("h on the first column should focus the sidebar")
	}
}

// After completing a card the cursor stays at the same place in the column.
func TestBoardCursorAfterComplete(t *testing.T) {
	t.Parallel()
	h, _ := boardHarness(t)
	h.key("l", "G") // 手続き: t2 t3 t4, on t4 (last)
	h.key("x")
	if h.m.board.col != 1 || h.selected() != "t3" {
		t.Fatalf("completing the last card should select the one above: col %d selected %q", h.m.board.col, h.selected())
	}
	h.key("g", "x") // complete t2 (first)
	if h.selected() != "t3" {
		t.Fatalf("completing the first card should select the next: %q", h.selected())
	}
}

// Completing a task removes it from the list; the cursor goes to the task that took its
// place (or the one above, if it was the last), not back to the top.
func TestListCursorAfterComplete(t *testing.T) {
	t.Parallel()
	h := newHarness(t, 140, 30) // My Tasks: 期限切れ t2 | 今日 t3 | 7日以内 t1
	if got := h.visibleGIDs(); !slices.Equal(got, []string{"t2", "t3", "t1"}) {
		t.Fatalf("fixture rows = %v", got)
	}
	h.key("j") // t3 (middle)
	h.key("x")
	if got := h.visibleGIDs(); !slices.Equal(got, []string{"t2", "t1"}) {
		t.Fatalf("rows after complete = %v", got)
	}
	if h.selected() != "t1" {
		t.Fatalf("completing the middle task should select the next one, got %q", h.selected())
	}
	h.key("x") // t1 (now last)
	if h.selected() != "t2" {
		t.Fatalf("completing the last task should select the one above, got %q", h.selected())
	}
	h.key("x") // t2 (only one)
	if len(h.visibleGIDs()) != 0 || h.selected() != "" {
		t.Fatalf("empty list should select nothing: %v %q", h.visibleGIDs(), h.selected())
	}
	if h.m.detail.task != nil {
		t.Fatal("detail should be cleared when nothing is selected")
	}
}

// Switching scope starts at the first task when the selected one is not in the new scope
// (the row position of the old scope means nothing there).
func TestListCursorAfterScopeChange(t *testing.T) {
	t.Parallel()
	h := projectHarness(t, fixtureStore(t), nil) // 家具 t1 | 手続き t2 t3 t4
	h.key("j", "j", "j")
	if h.selected() != "t4" {
		t.Fatalf("selected %q, want t4", h.selected())
	}
	h.key("h", "g", "l") // My Tasks: t2 t3 t1 (t4 is not mine)
	if got := h.visibleGIDs(); !slices.Equal(got, []string{"t2", "t3", "t1"}) || h.selected() != "t2" {
		t.Fatalf("selected %q in %v, want the first task t2", h.selected(), got)
	}
}

// Archiving the open project switches to My Tasks without going through moveScope (which
// resets the cursor): the old project's row position must not carry over.
func TestListCursorAfterArchiveToMyTasks(t *testing.T) {
	t.Parallel()
	h := projectHarness(t, fixtureStore(t), nil) // 家具 t1 | 手続き t2 t3 t4
	h.key("j", "j", "j")
	if h.selected() != "t4" || h.m.list.cursor != 5 {
		t.Fatalf("selected %q at row %d, want t4 at row 5", h.selected(), h.m.list.cursor)
	}
	h.send(projectDoneMsg{status: "アーカイブしました", toMyTasks: true})
	if h.m.scopeKey() != "my" {
		t.Fatalf("scope = %q, want My Tasks", h.m.scopeKey())
	}
	// My Tasks rows: 期限切れ t2 | 今日 t3 | 7日以内 t1; row 5 would be t1.
	if got := h.visibleGIDs(); !slices.Equal(got, []string{"t2", "t3", "t1"}) || h.selected() != "t2" {
		t.Fatalf("selected %q in %v, want the first task t2", h.selected(), got)
	}
}

// selectInListNear falls back to the closest selectable row: the first at or after near,
// else the last before it. (Lists built by queryRows always end with a selectable row, so
// the "before" case is only reachable through this helper.)
func TestSelectInListNear(t *testing.T) {
	t.Parallel()
	task := func(gid string) row { return row{task: &store.TaskSummary{GID: gid}} }
	hdr := row{key: "h"}
	m := &Model{}
	for _, tc := range []struct {
		name string
		rows []row
		gid  string
		near int
		want int
	}{
		{"listed gid wins", []row{hdr, task("a"), task("b")}, "b", 0, 2},
		{"at near", []row{hdr, task("a"), task("b")}, "x", 2, 2},
		{"after a header", []row{task("a"), hdr, task("b")}, "x", 1, 2},
		{"past the end is clamped", []row{hdr, task("a")}, "x", 9, 1},
		{"negative is clamped", []row{hdr, task("a")}, "x", -3, 1},
		{"nothing after: the one before", []row{task("a"), task("b"), hdr, hdr}, "x", 3, 1},
		{"collapsed header is selectable", []row{task("a"), {key: "c", collapsed: true}}, "x", 1, 1},
		{"no selectable rows", []row{hdr}, "x", 0, -1},
		{"empty list", nil, "x", 0, -1},
	} {
		m.list.rows = tc.rows
		m.selectInListNear(tc.gid, tc.near)
		if m.list.cursor != tc.want {
			t.Errorf("%s: cursor %d, want %d", tc.name, m.list.cursor, tc.want)
		}
	}
}

func TestCalendarMonthMoves(t *testing.T) {
	t.Parallel()
	st := fixtureStore(t)
	ref := func(gid string) *asana.Ref { return &asana.Ref{GID: gid, Name: "Me"} }
	if err := st.UpsertTasks(context.Background(), []asana.Task{
		{GID: "t7", Name: "年末の大掃除", DueOn: "2026-12-30", Assignee: ref("me")},
		{GID: "t8", Name: "初詣", DueOn: "2027-01-01", Assignee: ref("me")},
		{GID: "t9", Name: "衣替え", DueOn: "2026-10-31", Assignee: ref("me")},
	}); err != nil {
		t.Fatal(err)
	}
	h := projectHarness(t, st, nil)
	h.key("h", "g", "l", "v", "v") // My Tasks calendar
	day := func() string { return h.m.cal.day.Format(time.DateOnly) }
	month := func() string { return h.m.cal.month.Format("2006-01") }
	loaded := func(due string) bool { return len(h.m.cal.tasks[due]) > 0 }

	if month() != "2026-11" || !loaded("2026-11-13") {
		t.Fatalf("calendar should open on November: %s", month())
	}
	h.key("]")
	if day() != "2026-12-13" || month() != "2026-12" || !loaded("2026-12-30") || loaded("2026-11-13") {
		t.Fatalf("]: day %s month %s; December tasks should be loaded", day(), month())
	}
	// The grid shows whole weeks, so tasks just outside the month are loaded too.
	if !loaded("2027-01-01") {
		t.Fatal("December's grid should include 2027-01-01")
	}
	h.key("[", "[")
	if day() != "2026-10-13" || month() != "2026-10" || !loaded("2026-10-31") {
		t.Fatalf("[ [: day %s month %s", day(), month())
	}
	h.key("]")
	if day() != "2026-11-13" || month() != "2026-11" {
		t.Fatalf("]: day %s month %s", day(), month())
	}

	// Moving by days across a month boundary reloads too.
	h.m.cal.day = time.Date(2026, 11, 30, 10, 0, 0, 0, time.Local)
	h.key("l")
	if day() != "2026-12-01" || month() != "2026-12" {
		t.Fatalf("l on the 30th: day %s month %s", day(), month())
	}
	h.key("h")
	if day() != "2026-11-30" || month() != "2026-11" {
		t.Fatalf("h on the 1st: day %s month %s", day(), month())
	}
	h.key("k", "k", "k", "k", "k") // 5 weeks back: 2026-10-26
	if day() != "2026-10-26" || month() != "2026-10" {
		t.Fatalf("k x5: day %s month %s", day(), month())
	}

	// A new month keeps the day, but never runs past the month's last day.
	for _, tc := range []struct{ from, key, want string }{
		{"2026-10-31", "]", "2026-11-30"},
		{"2027-01-31", "]", "2027-02-28"},
		{"2028-01-31", "]", "2028-02-29"},
		{"2027-03-31", "[", "2027-02-28"},
		{"2026-12-31", "]", "2027-01-31"},
		{"2027-01-15", "[", "2026-12-15"},
	} {
		from, _ := time.ParseInLocation(time.DateOnly, tc.from, time.Local)
		h.m.cal.day = from
		h.key(tc.key)
		if day() != tc.want || month() != tc.want[:7] {
			t.Errorf("%s from %s: day %s month %s, want %s", tc.key, tc.from, day(), month(), tc.want)
		}
	}
}
