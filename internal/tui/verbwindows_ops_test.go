package tui

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/amasok/asagao/internal/app"
	asana "github.com/amasok/asagao/internal/asana/model"
	"github.com/amasok/asagao/internal/domain/desk"
	"github.com/amasok/asagao/internal/domain/outbox"
	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/settings"
)

// What the verbs of the second stage write (Issue #326, tasks.md 2.10): never to another
// task than the one asked about, nothing local to Asana, nothing deleted unasked.

// queued are the kinds in the outbox with their tasks, as "kind task", in order.
func (h *harness) queued() []string {
	out := []string{}
	for _, op := range h.ops() {
		out = append(out, string(op.Kind)+" "+op.TaskGID)
	}
	return out
}

func (h *harness) wantQueued(what string, want ...string) {
	h.t.Helper()
	got := h.queued()
	slices.Sort(got)
	slices.Sort(want)
	if !slices.Equal(got, want) {
		h.t.Errorf("%s: queued %q, want %q; status %q", what, got, want, h.m.status)
	}
}

func (h *harness) deskHas(gid string) bool {
	h.t.Helper()
	r, err := h.m.deps.App.Query().ReadTask(context.Background(), gid)
	return err == nil && r.Task != nil
}

func (h *harness) gidOf(name string) string {
	h.t.Helper()
	for _, r := range h.m.list.all {
		if r.task != nil && r.task.Name == name {
			return r.task.GID
		}
	}
	h.t.Fatalf("no %q in the list", name)
	return ""
}

// --- s ---

func TestSetWindowSetsTheDueDate(t *testing.T) {
	t.Parallel()
	h := verbsOver(t, verbStore(t), Deps{})
	h.key("s", "s", "down", "enter") // 明日
	h.wantQueued("s s", "update_task login")
	if h.m.act != nil || h.m.picker != nil {
		t.Error("the window stays open after the choice")
	}
	d, err := storeOf(h.m).GetTask(context.Background(), "login")
	if err != nil || d.DueOn != "2026-12-23" {
		t.Errorf("due %q %v", d.DueOn, err)
	}
}

// esc goes back one step: the value, the window, the list. q closes them all.
func TestSetWindowEscGoesBackOneStep(t *testing.T) {
	t.Parallel()
	h := verbsOver(t, verbStore(t), Deps{})
	h.key("s", "s")
	h.key("esc")
	if h.m.act == nil || h.m.picker != nil {
		t.Fatalf("the first esc: window %v, chooser %v", h.m.act, h.m.picker)
	}
	h.key("esc")
	if h.m.act != nil || h.m.focus != paneList {
		t.Fatalf("the second esc: window %v, focus %v", h.m.act, h.m.focus)
	}
	h.key("s", "s", "q")
	if h.m.act != nil || h.m.picker != nil {
		t.Error("q leaves something open")
	}
	h.wantQueued("esc and q")
}

// What the window is about stays, whatever the cursor of the list does under it.
func TestSetWindowKeepsItsTask(t *testing.T) {
	t.Parallel()
	h := verbsOver(t, verbStore(t), Deps{})
	h.key("s")
	h.m.selectInList("top") // (as a reload may)
	h.run(h.m.loadList())
	h.key("s", "down", "enter")
	h.wantQueued("s", "update_task login")

	// gone from the list: nothing is changed, and it says so
	h = verbsOver(t, verbStore(t), Deps{})
	h.key("s", "s")
	h.dropFromList("login")
	h.key("enter")
	h.wantQueued("gone")
	if h.m.act != nil || h.m.picker != nil {
		t.Error("the window about a task that is gone stays")
	}
}

func TestSetWindowRowsOfEach(t *testing.T) {
	t.Parallel()
	keys := func(h *harness) string {
		var out []string
		for _, r := range h.m.actRows() {
			if r.act != nil {
				out = append(out, r.key)
			}
		}
		return strings.Join(out, "")
	}
	h := verbsOver(t, verbStore(t), Deps{})
	h.key("s")
	if got := keys(h); got != "satbm123wlk" {
		t.Errorf("an Asana task: %s", got)
	}
	h.key("esc")
	h.openTask("API の移行案")
	h.key("s")
	if got := keys(h); !strings.HasPrefix(got, "sa") || strings.ContainsAny(got, "wl") {
		t.Errorf("a local task: %s", got)
	}
	h.key("esc")
	h.openGitHubProject("acme/1")
	h.key("s")
	if got := keys(h); got != "s12" {
		t.Errorf("a GitHub item: %s", got)
	}
	h.wantQueued("windows only")
}

// A local task's values never reach the outbox.
func TestSetWindowLocalStaysLocal(t *testing.T) {
	t.Parallel()
	h := verbsOver(t, verbStore(t), Deps{})
	for _, keys := range [][]string{{"s", "s", "down", "enter"}, {"s", "a", "down", "enter"}, {"s", "b", "enter"}, {"x"}} {
		h.openTask("API の移行案")
		h.key(keys...)
		h.key("esc", "esc")
	}
	h.wantQueued("a local task")
	h.openTask("仕様を確かめる")
	h.markRows(h.gidOf("仕様を確かめる"), h.gidOf("テストを足す"))
	h.key("s", "s", "down", "enter", "enter")
	h.wantQueued("two local tasks")
	r, err := h.m.deps.App.Query().ReadTask(context.Background(), h.gidOf("テストを足す"))
	if err != nil || r.Task.DueOn != "2026-12-23" {
		t.Errorf("not changed here: %q %v", h.m.status, err)
	}
}

// --- the confirmation of several ---

func TestAskWindowSendsWhatChanges(t *testing.T) {
	t.Parallel()
	h := verbsOver(t, verbStore(t), Deps{})
	h.markThree()
	h.key("s", "s", "down", "down", "enter") // 今週の金曜
	if h.m.bulkAsk == nil {
		t.Fatalf("not asked; status %q", h.m.status)
	}
	h.wantQueued("before the answer")
	h.key("esc")
	if h.m.bulkAsk != nil || h.m.picker == nil {
		t.Fatal("esc does not go back to the value")
	}
	h.key("enter", "enter")
	h.wantQueued("the one that changes", "update_task login")
	if n := len(h.m.list.marked); n != 0 {
		t.Errorf("%d marks left", n)
	}

	h.markThree()
	h.key("s", "s", "down", "down", "enter")
	if h.m.bulkAsk != nil || !strings.Contains(h.m.status, "3 件ともその値です") {
		t.Errorf("nothing changes: asked %v, status %q", h.m.bulkAsk != nil, h.m.status)
	}
}

// One marked task is asked about, and enter in the first 0.4 seconds is dropped.
func TestAskWindowOfOneSettles(t *testing.T) {
	t.Parallel()
	now := boardNow
	h := verbsOver(t, verbStore(t), Deps{Now: func() time.Time { return now }})
	h.markRows("login")
	h.key("x")
	now = now.Add(100 * time.Millisecond)
	h.key("enter", "y")
	h.wantQueued("after 0.1 s")
	if h.m.bulkAsk == nil {
		t.Fatal("the question is gone")
	}
	now = now.Add(time.Second)
	h.key("enter")
	h.wantQueued("after 1.1 s", "update_task login")
}

// --- d ---

func TestDeleteSettlesAndQueuesOnce(t *testing.T) {
	t.Parallel()
	now := boardNow
	h := verbsOver(t, verbStore(t), Deps{Now: func() time.Time { return now }})
	h.key("d")
	h.m.picker.cursor = 1
	now = now.Add(100 * time.Millisecond)
	h.key("enter")
	h.wantQueued("0.1 s after d")
	if h.m.picker == nil {
		t.Fatal("the question is gone")
	}
	now = now.Add(time.Second)
	h.key("enter")
	h.wantQueued("d", "delete_task login")
}

// answerDelete chooses 削除する.
func (h *harness) answerDelete() {
	h.t.Helper()
	if h.m.picker == nil || h.m.picker.kind != pickBulkDelete {
		h.t.Fatalf("not asked; status %q", h.m.status)
	}
	if h.m.picker.cursor != 0 {
		h.t.Error("the question does not start on やめる")
	}
	h.choose("削除する")
}

// 21 marked tasks: what is being sent to Asana is left out, and counted.
func TestDeleteTwentyOne(t *testing.T) {
	t.Parallel()
	ctx, st := context.Background(), verbStore(t)
	me := newDeskWriter(t, st, desk.ByTUI, boardNow.Add(-time.Hour))
	p := me.project("二十一")
	var all []string
	for i := range 21 {
		all = append(all, me.task(desk.NewTask{ProjectGID: p, Name: fmt.Sprintf("用事 %02d", i)}))
	}
	if _, err := me.d.Send(ctx, app.DeskSendInput{GID: all[3], Project: "web"}, nil); err != nil {
		t.Fatal(err)
	}
	h := verbsOver(t, st, Deps{})
	before := len(h.ops())
	h.openDeskProject("二十一")
	h.key("*", "d")
	if s := strings.Join(h.m.picker.body, "\n"); !strings.Contains(s, "⌂ 20 件を消します") || !strings.Contains(s, "上げている途中の 1 件は消しません") {
		t.Errorf("the question says:\n%s", s)
	}
	h.answerDelete()
	for i, g := range all {
		if h.deskHas(g) != (i == 3) {
			t.Errorf("%d: there %v", i, i != 3)
		}
	}
	if n := len(h.ops()); n != before {
		t.Errorf("%d entries queued for Asana by a delete of local tasks", n-before)
	}
}

// GitHub's items are never deleted.
func TestDeleteLeavesGitHub(t *testing.T) {
	t.Parallel()
	h := verbsOver(t, verbStore(t), Deps{})
	h.openGitHubProject("acme/1")
	h.key("*", "d")
	if h.m.picker != nil {
		t.Errorf("asked: %s", h.pickerText())
	}
	h.wantQueued("GitHub")
	if h.m.status == "" {
		t.Error("does not say why")
	}
}

// A task gone while asking is not deleted; the others are.
func TestDeleteSkipsWhatIsGone(t *testing.T) {
	t.Parallel()
	h := verbsOver(t, verbStore(t), Deps{})
	h.markThree()
	h.key("d")
	h.dropFromList("top")
	h.answerDelete()
	h.wantQueued("two left", "delete_task login", "delete_task form")
}

// referenceHarness opens ブログ下書き, which lists the Asana task phone.
func referenceHarness(t *testing.T) (*harness, *deskWriter) {
	t.Helper()
	st := verbStore(t)
	h := verbsOver(t, st, Deps{})
	h.openDeskProject("ブログ下書き")
	h.selectTaskNamed("スマートフォンで確かめる")
	return h, newDeskWriter(t, st, desk.ByCLI, boardNow)
}

// A reference is only taken off; when it is taken off while asking, Asana's task is still
// never deleted.
func TestDeleteReferenceNeverDeletesInAsana(t *testing.T) {
	t.Parallel()
	for _, gone := range []bool{false, true} {
		for _, marked := range []bool{false, true} {
			name := fmt.Sprintf("gone %v, marked %v", gone, marked)
			h, other := referenceHarness(t)
			project := h.m.currentScope().project
			if marked {
				h.markRows("phone")
			}
			h.key("d")
			if h.m.picker == nil {
				t.Fatalf("%s: not asked; status %q", name, h.m.status)
			}
			if gone {
				if _, _, err := other.d.UnlinkTasks(context.Background(), []string{"phone"}, project); err != nil {
					t.Fatal(err)
				}
			}
			h.m.picker.cursor = 1
			h.key("enter")
			h.wantQueued(name)
			if d, err := storeOf(h.m).GetTask(context.Background(), "phone"); err != nil || d.Name == "" {
				t.Errorf("%s: the Asana task is gone: %v", name, err)
			}
			h.run(h.m.loadList())
			if h.m.listed("phone") {
				t.Errorf("%s: still listed", name)
			}
		}
	}
}

// A parent and its subtask marked: the subtask goes with the parent, once.
func TestDeleteParentAndSubtask(t *testing.T) {
	t.Parallel()
	h := verbsOver(t, verbStore(t), Deps{})
	h.openMyTasks()
	h.markRows("login", "en")
	h.key("d")
	if s := strings.Join(h.m.picker.body, "\n"); !strings.Contains(s, "親と一緒に消えます") {
		t.Errorf("the question says:\n%s", s)
	}
	h.answerDelete()
	h.wantQueued("parent and subtask", "delete_task login")
}

// Nothing is deleted when the record of what is deleted cannot be written.
func TestDeleteWithoutARecord(t *testing.T) {
	t.Parallel()
	st := verbStore(t)
	h := verbsOver(t, st, Deps{})
	h.m.deps.App = h.m.deps.App.WithDesk(desk.ByTUI, "/dev/null/backups")
	testStores.Store(h.m.deps.App, st)
	h.openTask("テストを足す")
	a, b := h.gidOf("テストを足す"), h.gidOf("文書を直す")
	h.markRows(a, b)
	h.key("d")
	h.answerDelete()
	if !h.deskHas(a) || !h.deskHas(b) {
		t.Error("deleted without a record")
	}
	if len(h.m.list.marked) != 2 {
		t.Errorf("the marks of what failed are gone: %v", h.m.list.marked)
	}
}

// --- the headings ---

// A reload keeps the cursor on the heading; when the heading goes, never onto a task for x.
func TestHeadingKeptByAReload(t *testing.T) {
	t.Parallel()
	h := verbsOver(t, verbStore(t), Deps{})
	h.key("[")
	if r := h.m.headingRow(); r == nil || r.key != "doing" {
		t.Fatalf("[ goes to %+v", r)
	}
	h.run(h.m.loadList())
	if r := h.m.headingRow(); r == nil || r.key != "doing" {
		t.Fatalf("after a reload: %+v", r)
	}
	var rows []row
	for _, r := range h.m.list.all {
		if groupHeader(r) && r.key == "doing" {
			continue
		}
		rows = append(rows, r)
	}
	h.m.setRows(rows)
	if r := h.m.headingRow(); r == nil || r.key != "todo" {
		t.Errorf("the heading is gone: on %+v, task %q", r, h.selected())
	}
	// none left: on a task, and x right after is dropped
	h.m.deps.Now = func() time.Time { return boardNow }
	h.m.setRows(slices.DeleteFunc(slices.Clone(rows), groupHeader))
	if h.selected() == "" {
		t.Fatal("on nothing")
	}
	h.key("x")
	h.wantQueued("x meant for the heading")
	h.m.deps.Now = func() time.Time { return boardNow.Add(time.Second) }
	h.key("x")
	if len(h.ops()) != 1 {
		t.Errorf("x a second later: %v", h.queued())
	}
}

// x on a heading always asks, one task or many, and s and d never turn to a task.
func TestHeadingVerbs(t *testing.T) {
	t.Parallel()
	h := verbsOver(t, verbStore(t), Deps{})
	h.key("[", "x")
	if h.m.bulkAsk == nil || len(h.m.bulkAsk.tasks) != 3 {
		t.Fatalf("x on a heading: %+v", h.m.bulkAsk)
	}
	h.key("esc")
	for _, k := range []string{"s", "o", "c", "d"} {
		h.key(k)
		if h.m.act != nil || h.m.picker != nil || h.m.writing() {
			t.Errorf("%s on a heading with tasks opens something", k)
			h.key("esc")
		}
	}
	h.wantQueued("nothing answered")
	h.key("V")
	if n := len(h.m.list.marked); n != 3 {
		t.Errorf("V marks %d", n)
	}
}

// Moving a section five times queues it once, and esc queues nothing.
func TestHeadingMovedOnce(t *testing.T) {
	t.Parallel()
	st := verbStore(t)
	secs := []asana.Section{{GID: "doing", Name: "作業中"}, {GID: "todo", Name: "未着手"}}
	for i := range 5 {
		secs = append(secs, asana.Section{GID: fmt.Sprintf("s%d", i), Name: fmt.Sprintf("段 %d", i)})
	}
	if err := st.ReplaceSections(context.Background(), "web", secs); err != nil {
		t.Fatal(err)
	}
	h := verbsOver(t, st, Deps{})
	h.key("[", "m", "j", "j", "j", "j", "j", "esc")
	h.wantQueued("esc")
	if r := h.m.headingRow(); r == nil || r.key != "doing" || h.m.currentScope().sections[0].GID != "doing" {
		t.Errorf("esc does not put it back: %+v", r)
	}
	h.key("m", "j", "j", "j", "j", "j", "enter")
	if n := len(h.ops()); n != 1 {
		t.Errorf("%d entries: %v", n, h.queued())
	}
}

// --- m ---

func TestMoveWindow(t *testing.T) {
	t.Parallel()
	h := verbsOver(t, verbStore(t), Deps{})
	h.key("m", "m")
	h.choose("未着手")
	h.wantQueued("m m", "move_task login")

	h = verbsOver(t, verbStore(t), Deps{})
	h.key("m", "u")
	if !strings.Contains(h.m.status, "ローカルのタスクだけ") || h.m.act == nil {
		t.Errorf("u on an Asana task: %q", h.m.status)
	}

	// a local task to another local project: nothing for Asana
	h.key("esc")
	h.openTask("テストを足す")
	h.key("m", "p")
	h.choose("⌂ ブログ下書き")
	h.wantQueued("a local task to another project")
	h.openDeskProject("ブログ下書き")
	h.selectTaskNamed("テストを足す")
}

// The windows open where only some rows work: a GitHub item, a reference no longer found,
// a task being sent.
func TestWindowsOpenWithoutAllRows(t *testing.T) {
	t.Parallel()
	st := verbStore(t)
	h := verbsOver(t, st, Deps{})
	h.openGitHubProject("acme/1")
	for _, k := range []string{"s", "m", "o"} {
		h.key(k)
		if h.m.act == nil {
			t.Errorf("%s on a GitHub item: %q", k, h.m.status)
		}
		h.key("esc")
	}
	me := newDeskWriter(t, st, desk.ByTUI, boardNow)
	if _, err := me.d.Send(context.Background(), app.DeskSendInput{GID: func() string { h.openTask("テストを足す"); return h.selected() }(), Project: "web"}, nil); err != nil {
		t.Fatal(err)
	}
	h.run(h.m.loadList())
	h.selectTaskNamed("テストを足す")
	h.key("o")
	if h.m.act == nil {
		t.Errorf("o on a task being sent: %q", h.m.status)
	}
	h.key("esc", "s")
	if h.m.act != nil {
		t.Error("s opens on a task being sent")
	}
}

// 直してから上げる opens the editor and comes back to the question: it sends nothing.
func TestEditFirstSendsNothing(t *testing.T) {
	t.Parallel()
	h := verbsOver(t, verbStore(t), Deps{RunEditor: fakeEditor(t, func(s string) string {
		return strings.Replace(s, "API の移行案", "API を移す案", 1)
	})})
	h.openTask("API の移行案")
	h.key("m", "u")
	h.choose("Web サイト改修")
	h.choose("未着手")
	if s := h.screen(); !strings.Contains(s, "メンバー 3 人") || !strings.Contains(s, "会話 5 件はローカルに残ります") {
		t.Errorf("the question lacks who sees it or what stays:\n%s", s)
	}
	h.key("e")
	h.wantQueued("after the editor")
	if h.m.picker == nil || h.m.picker.desk == nil || h.m.picker.desk.kind != deskChoiceSend || !strings.Contains(h.screen(), "API を移す案") {
		t.Fatalf("the question does not come again; status %q\n%s", h.m.status, h.screen())
	}
	h.key("enter") // やめる
	h.wantQueued("やめる")
}

// --- o ---

func TestOutWindowCopiesInTheListsOrder(t *testing.T) {
	t.Parallel()
	f := &fakeCopy{name: "pbcopy"}
	h := verbsOver(t, verbStore(t), Deps{CopyText: f.copy})
	h.markRows("top", "login", "form")
	h.key("o", "u")
	want := "https://app.asana.com/0/web/login\nhttps://app.asana.com/0/web/top"
	if len(f.got) != 1 || f.got[0] != want {
		t.Errorf("copied %q; status %q", f.got, h.m.status)
	}
	h.key("o", "o")
	if !strings.Contains(h.m.status, "1 件ずつ") {
		t.Errorf("o o on three: %q", h.m.status)
	}
}

// --- the calendar ---

func TestCalendarMovesADay(t *testing.T) {
	t.Parallel()
	h := verbsOver(t, verbStore(t), Deps{})
	h.openCalendar()
	h.key("m") // 12/22: login alone
	if h.m.picker == nil {
		t.Fatalf("m on a day with one task: %q", h.m.status)
	}
	h.key("down", "enter")
	h.wantQueued("m on 12/22", "update_task login")
	for _, k := range []string{"s", "x", "d", "o"} {
		h.m.status = ""
		h.key(k)
		if h.m.act != nil || h.m.picker != nil || h.m.bulkAsk != nil || !strings.Contains(h.m.status, "enter で日の一覧") {
			t.Errorf("%s in the calendar: %q", k, h.m.status)
		}
	}
	if len(h.ops()) != 1 {
		t.Errorf("queued %v", h.queued())
	}
}

// openCalendar shows the list as the calendar, on today.
func (h *harness) openCalendar() {
	h.t.Helper()
	h.m.mode = viewCalendar
	h.run(h.m.loadCalendar())
	if h.m.keyContext() != ctxCalendar {
		h.t.Fatal("no calendar")
	}
}

// --- classic ---

// classic keeps s, m, d and o as they were: no window.
func TestClassicHasNoVerbWindows(t *testing.T) {
	t.Parallel()
	h := verbsOn(t, verbStore(t), i18n.Ja, settings.KeymapClassic, 160, 40, Deps{})
	for _, k := range []string{"s", "m", "d", "o", "[", "V", "x"} {
		h.key(k)
		if h.m.act != nil || h.m.secMove != nil {
			t.Errorf("classic: %s opens a window of verbs", k)
		}
		h.key("esc")
	}
	if n := h.countOf(outbox.KindDeleteTask); n != 0 {
		t.Errorf("classic: d deletes")
	}
}
