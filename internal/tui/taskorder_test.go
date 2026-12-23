package tui

import (
	"context"
	"net/http"
	"slices"
	"strings"
	gosync "sync"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/amasok/asagao/internal/asana"
	"github.com/amasok/asagao/internal/asana/model"
	"github.com/amasok/asagao/internal/domain/desk"
	"github.com/amasok/asagao/internal/domain/outbox"
	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/readmodel"
	"github.com/amasok/asagao/internal/richtext"
	"github.com/amasok/asagao/internal/settings"
	"github.com/amasok/asagao/internal/store"
	"github.com/amasok/asagao/internal/sync"
	"github.com/amasok/asagao/internal/testsupport/fakeasana"
	"github.com/amasok/asagao/internal/wire"
)

// Issue #330: a task moved up and down in its section (openspec tui-leftovers
// design-330.md 5 章).

// orderStore is verbStore with 作業中 in the order login, top, done (completed), phone, last.
func orderStore(t *testing.T) *store.Store {
	t.Helper()
	ctx := context.Background()
	st := verbStore(t)
	in := func(gid, name string, done bool) model.Task {
		return model.Task{GID: gid, Name: name, Completed: done, CreatedAt: boardNow, ModifiedAt: boardNow,
			Memberships: []model.Membership{{Project: &model.Ref{GID: "web"}, Section: &model.Ref{GID: "doing"}}}}
	}
	if err := st.UpsertTasks(ctx, []model.Task{in("done", "済んだもの", true), in("last", "最後のもの", false)}); err != nil {
		t.Fatal(err)
	}
	setOrder(t, st, "login", "top", "done", "phone", "last")
	return st
}

// setOrder is the order of 作業中 as a sync brings it.
func setOrder(t *testing.T, st *store.Store, gids ...string) {
	t.Helper()
	if err := st.SetProjectTaskOrder(context.Background(), "web", append(gids, "form", "lazy", "404")); err != nil {
		t.Fatal(err)
	}
}

// inSection are the tasks shown in section, in order.
func (h *harness) inSection(section string) string {
	all, _ := sectionGIDs(h.m.list.all, section, orderNone)
	return strings.Join(all, " ")
}

func (h *harness) wantOrder(what, want string) {
	h.t.Helper()
	if got := h.inSection("doing"); got != want {
		h.t.Errorf("%s: %s, want %s (status %q)", what, got, want, h.m.status)
	}
}

// moveOp is the one move queued.
func (h *harness) moveOp() outbox.MoveTask {
	h.t.Helper()
	ops := h.ops()
	if len(ops) != 1 || ops[0].Kind != outbox.KindMoveTask {
		h.t.Fatalf("queued %v, want one move; status %q", h.queued(), h.m.status)
	}
	p, err := outbox.BestEffortPayload[outbox.MoveTask](ops[0])
	if err != nil {
		h.t.Fatal(err)
	}
	return p
}

func TestTaskOrderWritesOnce(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name, task    string
		keys          []string
		shown         string
		before, after string
	}{
		{"down three", "login", []string{"j", "j", "j"}, "top phone last login", "", "last"},
		{"past a completed one", "top", []string{"j"}, "login phone top last", "", "phone"},
		{"to the top", "phone", []string{"k", "k"}, "phone login top last", "login", ""},
		{"with the arrows", "login", []string{"j", "down", "up"}, "top login phone last", "", "top"},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			h := verbsOver(t, orderStore(t), Deps{})
			h.wantOrder("before", "login top phone last")
			h.m.selectInList(c.task)
			h.key("m")
			h.orderKeys(c.keys...)
			h.wantOrder("while it moves", c.shown)
			if h.selected() != c.task || len(h.ops()) != 0 {
				t.Errorf("while it moves: on %s, queued %v", h.selected(), h.queued())
			}
			if s := h.screen(); strings.Count(s, markMoving+" ") != 1 || !strings.Contains(h.footer(), "enter 決める") {
				t.Errorf("not shown as moving:\n%s", s)
			}
			enter := tea.KeyPressMsg{Code: tea.KeyEnter} // (held down: the second comes before the first was written)
			_, first := h.m.Update(enter)
			_, second := h.m.Update(enter)
			h.run(first)
			h.run(second)
			if p := h.moveOp(); p.InsertBefore != c.before || p.InsertAfter != c.after || p.Section != "doing" || p.Project != "web" {
				t.Errorf("wrote %+v", p)
			}
			h.wantOrder("read again", c.shown)
			if h.m.taskMove != nil || !strings.Contains(h.m.status, "動かしました") {
				t.Errorf("status %q", h.m.status)
			}
		})
	}
}

// orderKeys presses keys, the arrows too.
func (h *harness) orderKeys(keys ...string) {
	for _, k := range keys {
		switch k {
		case "down":
			h.send(tea.KeyPressMsg{Code: tea.KeyDown})
		case "up":
			h.send(tea.KeyPressMsg{Code: tea.KeyUp})
		default:
			h.key(k)
		}
	}
}

// The ends say so; esc, q and the place it was in write nothing.
func TestTaskOrderPutBack(t *testing.T) {
	t.Parallel()
	h := verbsOver(t, orderStore(t), Deps{})
	h.key("m", "k")
	if h.m.taskMove == nil || h.m.status != "いちばん上です" {
		t.Errorf("k at the top: %q", h.m.status)
	}
	h.key("j", "j", "j", "j")
	if h.m.status != "いちばん下です" {
		t.Errorf("j at the bottom: %q", h.m.status)
	}
	h.wantOrder("at the bottom", "top phone last login")
	h.key("x", "d", "s", "m", " ") // nothing else works meanwhile
	if h.m.taskMove == nil || h.m.act != nil || h.m.overlay != overlayNone {
		t.Fatal("another key ended the move")
	}
	h.key("esc")
	h.wantOrder("esc", "login top phone last")
	h.key("m", "j", "k", "enter")
	h.wantOrder("back where it was", "login top phone last")
	h.key("m", "j", "q")
	h.wantOrder("q", "login top phone last")
	if h.m.taskMove != nil || len(h.ops()) != 0 || h.selected() != "login" {
		t.Errorf("queued %v, on %s", h.queued(), h.selected())
	}
	// enter on the row starts with no step
	h.key("m")
	h.m.act.cursor = slices.IndexFunc(h.m.actRows(), func(r windowRow) bool { return r.key == orderKeys })
	h.key("enter")
	h.wantOrder("enter on the row", "login top phone last")
	if h.m.taskMove == nil {
		t.Error("enter on the row does not start")
	}
}

// Offline the move waits in the outbox; taken back there, the task is where it was.
func TestTaskOrderUndone(t *testing.T) {
	t.Parallel()
	st := orderStore(t)
	h := verbsOver(t, st, Deps{})
	h.key("m", "j", "j", "enter")
	h.wantOrder("moved", "top phone login last")
	h.moveOp()
	if err := st.DiscardOp(context.Background(), h.ops()[0].ID); err != nil {
		t.Fatal(err)
	}
	h.run(h.m.loadTasks())
	h.wantOrder("taken back", "login top phone last")
}

// A reload that changed the section ends the move with nothing written; one that did not
// lets it go on.
func TestTaskOrderReload(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	st := orderStore(t)
	h := verbsOver(t, st, Deps{})
	added := model.Task{GID: "new", Name: "増えたもの", CreatedAt: boardNow, ModifiedAt: boardNow,
		Memberships: []model.Membership{{Project: &model.Ref{GID: "web"}, Section: &model.Ref{GID: "todo"}}}}

	h.key("m", "j")
	if err := st.UpsertTasks(ctx, []model.Task{added}); err != nil { // (another section)
		t.Fatal(err)
	}
	h.run(h.m.loadTasks())
	h.run(h.m.reloadShown())
	h.wantOrder("reloaded unchanged", "top login phone last")
	if h.m.taskMove == nil || h.selected() != "login" {
		t.Fatalf("the move ended: %q", h.m.status)
	}
	h.key("j", "enter")
	if p := h.moveOp(); p.InsertAfter != "phone" {
		t.Errorf("wrote %+v", p)
	}

	for name, change := range map[string]func(st *store.Store) error{
		"a task more": func(st *store.Store) error {
			x := added
			x.Memberships = []model.Membership{{Project: &model.Ref{GID: "web"}, Section: &model.Ref{GID: "doing"}}}
			return st.UpsertTasks(ctx, []model.Task{x})
		},
		"another order": func(st *store.Store) error {
			return st.SetProjectTaskOrder(ctx, "web", []string{"login", "phone", "top", "last"})
		},
		"the task done": func(st *store.Store) error {
			return st.UpdateTaskLocal(ctx, "login", map[string]any{"completed": true}, boardNow)
		},
	} {
		for _, read := range []bool{true, false} { // read again before enter, or not yet
			st := orderStore(t)
			h := verbsOver(t, st, Deps{})
			h.key("m", "j")
			if err := change(st); err != nil {
				t.Fatal(err)
			}
			if read {
				h.run(h.m.loadTasks())
				if h.m.taskMove != nil {
					t.Errorf("%s: the move goes on", name)
				}
			} else {
				h.key("enter")
			}
			if h.m.status != "並びが変わったので、やめました" || h.countOf(outbox.KindMoveTask) != 0 {
				t.Errorf("%s (read %v): status %q, queued %v", name, read, h.m.status, h.queued())
			}
			if strings.HasPrefix(h.inSection("doing"), "top login") {
				t.Errorf("%s (read %v): the order chosen is still shown", name, read)
			}
		}
	}
}

// A task whose place is not known is listed last wherever Asana has it: nothing is put
// after it, neither one just made nor an old completed one.
func TestTaskOrderNotPastUnknown(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		filter filterMode
		order  []string
		make   bool
		shown  string
	}{
		"just made": {filterOpen, []string{"login", "top", "done", "phone", "last"}, true, "login top phone last local:"},
		"completed": {filterAll, []string{"login", "top", "phone", "last"}, false, "login top phone last done"},
	} {
		st := orderStore(t)
		setOrder(t, st, c.order...)
		if c.make {
			if _, err := st.CreateTaskLocal(context.Background(), store.NewTask{Name: "作ったばかり", ProjectGID: "web", SectionGID: "doing"}, boardNow); err != nil {
				t.Fatal(err)
			}
		}
		h := verbsOver(t, st, Deps{})
		h.m.list.filter = c.filter
		h.run(h.m.loadTasks())
		if got := h.inSection("doing"); !strings.HasPrefix(got, c.shown) {
			t.Fatalf("%s: listed %s", name, got)
		}
		h.m.selectInList("last")
		h.key("m", "j")
		if h.m.status != "場所の分からないタスクより下へは動かせません" {
			t.Errorf("%s: status %q", name, h.m.status)
		}
		h.key("enter")
		if n := h.countOf(outbox.KindMoveTask); n != 0 {
			t.Errorf("%s: %d moves", name, n)
		}
		h.key("m", "k", "enter") // (up among the known ones it goes)
		if n := h.countOf(outbox.KindMoveTask); n != 1 {
			t.Errorf("%s: k: %d moves, status %q", name, n, h.m.status)
		}
	}
}

// The place of a neighbor lost meanwhile ends the move, though the list looks the same.
func TestTaskOrderPlaceLost(t *testing.T) {
	t.Parallel()
	st := orderStore(t)
	h := verbsOver(t, st, Deps{})
	h.m.selectInList("phone")
	h.key("m", "j")
	setOrder(t, st, "login", "top", "phone")
	h.key("enter")
	if h.countOf(outbox.KindMoveTask) != 0 || h.m.status != "並びが変わったので、やめました" {
		t.Errorf("queued %v, status %q", h.queued(), h.m.status)
	}
}

// A list that could not be read ends the move; a write refused says why and shows the
// cache's order. While it moves, a place to open waits.
func TestTaskOrderFails(t *testing.T) {
	t.Parallel()
	h := verbsOver(t, orderStore(t), Deps{})
	h.key("m", "j")
	if !h.m.composing() {
		t.Error("a place to open would come in between")
	}
	h.send(tasksLoadedMsg{seq: h.m.list.seq, err: context.DeadlineExceeded})
	if h.m.taskMove != nil {
		t.Error("the move goes on without a list")
	}
	h.run(h.m.loadTasks())
	h.m.selectInList("login")
	h.key("m", "j")
	h.m.taskMove = nil // (as enter leaves it)
	h.send(taskOrderMsg{err: context.DeadlineExceeded})
	h.wantOrder("not written", "login top phone last")
	if !strings.Contains(h.m.status, context.DeadlineExceeded.Error()) {
		t.Errorf("status %q", h.m.status)
	}
}

// Every reason of design-330.md 3 章: the row is dim with it, and j does nothing but say it.
func TestTaskOrderWhy(t *testing.T) {
	t.Parallel()
	const narrowed = "絞り込みをやめると動かせます"
	for name, c := range map[string]struct {
		open func(h *harness)
		why  string
	}{
		"another grouping": {func(h *harness) { h.m.list.grouping = groupings{{Kind: groupAssignee}} }, "セクション分けのときだけ動かせます"},
		"two axes":         {func(h *harness) { h.m.list.grouping = groupings{{}, {Kind: groupAssignee}} }, "セクション分けのときだけ動かせます"},
		"two axes, the board": {func(h *harness) {
			h.m.list.grouping = groupings{{}, {Kind: groupAssignee}}
			h.key("v", "2")
		}, "セクション分けのときだけ動かせます"},
		"my tasks": {func(h *harness) { h.openMyTasks(); h.selectTaskNamed("ログイン画面の文言を直す") }, "マイタスクの順は Asana で変えてください"},
		"marked":   {func(h *harness) { h.markThree() }, "1 件ずつ"},
		"a search": {func(h *harness) { h.key("/"); h.typeText("文言"); h.key("enter") }, narrowed},
		"a filter": {func(h *harness) { h.m.list.filter = filterDueWeek; h.run(h.m.loadTasks()) }, narrowed},
		"where":    {func(h *harness) { h.m.list.where = whereAsana; h.run(h.m.loadTasks()) }, narrowed},
		"a tag": {func(h *harness) {
			h.m.list.tagFilters = []namedGID{{gid: "tag1", name: "文言"}}
			h.run(h.m.loadTasks())
		}, narrowed},
		"a field": {func(h *harness) {
			h.m.list.fieldFilters = []fieldFilter{{field: "cf-size", fieldName: "見積もり", value: "3"}}
			h.run(h.m.loadTasks())
		}, narrowed},
		"a local assignee": {func(h *harness) {
			h.openTask("仕様を確かめる")
			h.m.list.deskAssignee = "me"
			h.run(h.m.loadTasks())
		}, narrowed},
		"GitHub":    {func(h *harness) { h.openGitHubProject("acme/1") }, "ここでは動かせません"},
		"a subtask": {func(h *harness) { h.key("l"); h.selectTaskNamed("英語の画面") }, "ここでは動かせません"},
		"a reference": {func(h *harness) {
			h.openDeskProject("ブログ下書き")
			h.selectTaskNamed("スマートフォンで確かめる")
		}, "ここでは動かせません"},
		"not synced": {func(h *harness) {
			if _, err := storeOf(h.m).CreateTaskLocal(context.Background(), store.NewTask{Name: "作ったばかり", ProjectGID: "web", SectionGID: "doing"}, boardNow); err != nil {
				h.t.Fatal(err)
			}
			h.run(h.m.loadTasks())
			h.selectTaskNamed("作ったばかり")
		}, "同期すると動かせます"},
		"the timeline": {func(h *harness) { h.key("v", "3") }, "プロジェクトの一覧で動かせます"},
		"the detail":   {func(h *harness) { h.key("enter") }, "プロジェクトの一覧で動かせます"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			h := verbsOver(t, orderStore(t), Deps{})
			c.open(h)
			h.wantOrderWhy(c.why)
		})
	}
}

func (h *harness) wantOrderWhy(why string) {
	h.t.Helper()
	n := len(h.ops())
	h.key("m")
	if h.m.act == nil {
		h.t.Fatalf("no window: %q", h.m.status)
	}
	if s := h.screen(); !strings.Contains(s, why) {
		h.t.Errorf("the window lacks %q:\n%s", why, s)
	}
	for _, k := range []string{"j", "k"} {
		h.key(k)
		if h.m.taskMove != nil || h.m.act == nil || !strings.HasSuffix(h.m.status, why) {
			h.t.Errorf("%s: status %q, want %q", k, h.m.status, why)
		}
	}
	if len(h.ops()) != n {
		h.t.Errorf("queued %v", h.queued())
	}
}

// What waits (!) is not the project's list.
func TestTaskOrderWhyWaiting(t *testing.T) {
	t.Parallel()
	h := verbsOver(t, orderStore(t), Deps{})
	h.run(h.m.openWaitingAct(windowMove, *h.m.selectedTask()))
	h.key("j")
	if h.m.taskMove != nil || !strings.HasSuffix(h.m.status, "プロジェクトの一覧で動かせます") {
		t.Errorf("status %q", h.m.status)
	}
}

// A local-only task moves among the local ones, and nothing of it goes to Asana.
func TestTaskOrderLocal(t *testing.T) {
	t.Parallel()
	st := orderStore(t)
	h := verbsOver(t, st, Deps{})
	h.openTask("仕様を確かめる")
	h.key("m", "j", "j", "enter")
	if want := "テストを足す 文書を直す 仕様を確かめる"; h.names("やること") != want {
		t.Errorf("order %q, want %q (status %q)", h.names("やること"), want, h.m.status)
	}
	h.selectTaskNamedUp("仕様を確かめる")
	h.key("m", "k", "k", "enter")
	if want := "仕様を確かめる テストを足す 文書を直す"; h.names("やること") != want {
		t.Errorf("order %q, want %q (status %q)", h.names("やること"), want, h.m.status)
	}
	if len(h.ops()) != 0 {
		t.Errorf("queued %v", h.queued())
	}
}

// names are the names of the tasks under the heading named header.
func (h *harness) names(header string) string {
	i := slices.IndexFunc(h.m.list.all, func(r row) bool { return r.header == header })
	start, end := groupRows(h.m.list.all, i)
	var out []string
	for _, r := range h.m.list.all[start:end] {
		if r.depth == 0 {
			out = append(out, r.task.Name)
		}
	}
	return strings.Join(out, " ")
}

// selectTaskNamedUp selects the task named name wherever the cursor is.
func (h *harness) selectTaskNamedUp(name string) {
	h.t.Helper()
	h.m.selectInList(h.gidOf(name))
	if t := h.m.selectedTask(); t == nil || t.Name != name {
		h.t.Fatalf("no task %q", name)
	}
}

// Local-only tasks placed in an Asana project move among themselves, never past Asana's.
func TestTaskOrderPlaced(t *testing.T) {
	t.Parallel()
	st := orderStore(t)
	me := newDeskWriter(t, st, desk.ByTUI, boardNow.Add(-time.Hour))
	for _, name := range []string{"置いた 1", "置いた 2"} {
		me.task(desk.NewTask{Name: name, ProjectGID: "web", SectionGID: "doing"})
	}
	h := verbsOver(t, st, Deps{})
	asanas := "ログイン画面の文言を直す トップページの案を決める スマートフォンで確かめる 最後のもの "
	if got := h.names("作業中"); got != asanas+"置いた 1 置いた 2" {
		t.Fatalf("order %q", got)
	}
	h.selectTaskNamed("置いた 1")
	h.key("m", "k")
	if h.m.status != "いちばん上です" {
		t.Errorf("k past Asana's: %q", h.m.status)
	}
	h.key("j", "enter")
	if got := h.names("作業中"); got != asanas+"置いた 2 置いた 1" || len(h.ops()) != 0 {
		t.Errorf("order %q, queued %v, status %q", got, h.queued(), h.m.status)
	}
	h.m.selectInList("last")
	h.key("m", "j")
	if h.m.status != "いちばん下です" {
		t.Errorf("j past Asana's: %q", h.m.status)
	}
}

// Subtasks opened under a task go with it.
func TestTaskOrderWithSubtasks(t *testing.T) {
	t.Parallel()
	h := verbsOver(t, orderStore(t), Deps{})
	h.key("l")
	h.m.selectInList("login")
	h.key("m", "j")
	var got []string
	for _, r := range h.m.list.rows[:5] {
		if r.task != nil {
			got = append(got, r.task.GID)
		}
	}
	if want := []string{"top", "login", "en", "phone"}; !slices.Equal(got, want) {
		t.Errorf("rows %v, want %v", got, want)
	}
	h.run(h.m.loadTasks())
	if h.m.taskMove == nil || h.selected() != "login" {
		t.Errorf("after a reload: on %s, status %q", h.selected(), h.m.status)
	}
}

func TestTaskOrderBoard(t *testing.T) {
	t.Parallel()
	h := verbsOver(t, orderStore(t), Deps{})
	h.key("v", "2")
	if h.m.keyContext() != ctxBoard || h.m.boardSelected() == nil || h.m.boardSelected().GID != "login" {
		t.Fatalf("not on the card:\n%s", h.screen())
	}
	h.key("m", "j", "j")
	if s := h.m.boardSelected(); s == nil || s.GID != "login" || h.m.board.row != 2 || !strings.Contains(h.screen(), markMoving+" ログイン") {
		t.Errorf("the card does not move:\n%s", h.screen())
	}
	h.key("enter")
	if p := h.moveOp(); p.InsertAfter != "phone" {
		t.Errorf("wrote %+v", p)
	}
	h.wantOrder("the board", "top phone login last")
}

// The list of a project by its sections says it is in the manual order; My Tasks by due date.
func TestManualOrderSaid(t *testing.T) {
	t.Parallel()
	for l, want := range map[i18n.Lang]string{i18n.Ja: "手の並び順", i18n.En: "manual order"} {
		h := verbsOn(t, orderStore(t), l, settings.KeymapVerbs, 160, 40, Deps{})
		if !strings.Contains(h.screen(), want) {
			t.Errorf("no %q:\n%s", want, h.screen())
		}
		h.openMyTasks()
		if got := h.m.listRight(); !strings.Contains(got, tListByDue.In(l)) {
			t.Errorf("My Tasks: %q", got)
		}
	}
}

// Moved three down, Asana gets one addTask, after the task shown above it.
func TestTaskOrderSentOnce(t *testing.T) {
	t.Parallel()
	st := orderStore(t)
	h := verbsOver(t, st, Deps{})
	var mu gosync.Mutex
	var sent []map[string]any
	srv := fakeasana.New(t)
	srv.Me("sato", "佐藤 花子")
	srv.Handle("POST /sections/doing/addTask", func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		sent = append(sent, fakeasana.Body(r))
		fakeasana.WriteData(w, `{}`)
	})
	srv.Data("GET /sections/doing/tasks", `[{"gid":"top"},{"gid":"phone"},{"gid":"last"},{"gid":"login"}]`)
	srv.NotFound()
	api := asana.NewClient(srv.Client())
	api.BaseURL, api.MaxRetries = srv.URL, 0
	syncer := &sync.Syncer{API: api, Store: st, RichText: richtext.Converter{}, ApprovalKey: wire.ApprovalKey()}
	h.key("m", "j", "j", "j", "enter")
	for range 2 {
		if _, err := syncer.Push(context.Background()); err != nil {
			t.Fatal(err)
		}
	}
	mu.Lock()
	defer mu.Unlock()
	if len(sent) != 1 || sent[0]["task"] != "login" || sent[0]["insert_after"] != "last" || sent[0]["insert_before"] != nil {
		t.Errorf("Asana got %v", sent)
	}
	if n := len(h.ops()); n != 0 {
		t.Errorf("%d still queued", n)
	}
	h.run(h.m.loadTasks())
	h.wantOrder("sent", "top phone last login")
}

// The place of a task made here is not known until a sync; one with a place says so.
func TestOrderUnknownRead(t *testing.T) {
	t.Parallel()
	st := orderStore(t)
	ts, err := st.ListTasks(context.Background(), readmodel.TaskFilter{ProjectGID: "web"})
	if err != nil {
		t.Fatal(err)
	}
	for _, x := range ts {
		if x.Memberships[0].OrderUnknown {
			t.Errorf("%s: its place is not known", x.GID)
		}
	}
}
