package tui

import (
	"context"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"

	"github.com/amasok/asagao/internal/asana"
	"github.com/amasok/asagao/internal/domain/desk"
	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/settings"
	"github.com/amasok/asagao/internal/store"
)

const activityAsks = "パスワードの再設定の画面も「Sign in」にしてよいですか。"

// activityStore is what board 9-1 was designed on: the changes of two days. Of those by an
// agent, seven; the newest is a question on the Asana task login.
func activityStore(t *testing.T) *store.Store {
	t.Helper()
	ctx := context.Background()
	st := boardStoreOf(t, seeWeb)
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	must(st.UpsertTasks(ctx, []asana.Task{verbLogin(seeWeb)}))
	me := newDeskWriter(t, st, desk.ByTUI, boardAt(21, 10, 0))
	ai, gemini := newDeskWriter(t, st, "mcp:claude", boardAt(21, 12, 0)), newDeskWriter(t, st, "mcp:gemini", boardAt(21, 16, 5))
	memo := me.project("作業メモ")
	me.task(desk.NewTask{ProjectGID: memo, Name: "手順を書く"})
	gemini.task(desk.NewTask{ProjectGID: memo, Name: "検索の速さを測る"})
	old := me.task(desk.NewTask{ProjectGID: memo, Name: "古いメモ"})
	me.now = boardAt(21, 18, 20)
	_, err := me.d.DeleteTask(ctx, old)
	must(err)

	ai.now = boardAt(22, 13, 30)
	moving := ai.task(desk.NewTask{ProjectGID: memo, Name: "API の移行案", DueOn: "2026-12-20", NotesMD: "まず v1 を止める。"})
	ai.now = boardAt(22, 13, 40)
	due, notes := "2026-12-24", "まず一覧から移す。"
	_, err = ai.d.UpdateTask(ctx, moving, desk.TaskChanges{DueOn: &due, NotesMD: &notes})
	must(err)
	ai.now = boardAt(22, 13, 50)
	collected := ai.task(desk.NewTask{ParentGID: "login", Name: "使っている文言を集める"})
	ai.now = boardAt(22, 14, 2)
	ai.complete(collected)
	ai.now = boardAt(22, 14, 30)
	_, err = ai.d.AddComment(ctx, moving, "移行の順番を書きました。")
	must(err)
	ai.now = boardAt(22, 15, 1)
	_, err = ai.d.AddComment(ctx, "login", activityAsks)
	must(err)
	return st
}

func activityOver(t *testing.T, keymap string, w, height int) *harness {
	t.Helper()
	h := verbsOn(t, activityStore(t), i18n.Ja, keymap, w, height, Deps{})
	h.openScopeKind(scopeDeskActivity)
	h.m.focus = paneList
	h.m.status = ""
	return h
}

// activityBoards are the screens of ローカルの動き, as the design opens them.
var activityBoards = map[string]func(h *harness){
	"9-1-activity": func(*harness) {},
	"9-1-changed":  func(h *harness) { h.selectChange("API の移行案", "変えた") },
	"9-1-undo":     func(h *harness) { h.selectChange("API の移行案", "変えた"); h.key("e") },
	"9-1-later": func(h *harness) {
		due := "2026-12-28"
		h.changeActivityTask("API の移行案", desk.TaskChanges{DueOn: &due})
		h.selectChangeBy("API の移行案", "mcp:claude", desk.ActionUpdateTask)
	},
	"9-1-later-undo": func(h *harness) {
		due := "2026-12-28"
		h.changeActivityTask("API の移行案", desk.TaskChanges{DueOn: &due})
		h.selectChangeBy("API の移行案", "mcp:claude", desk.ActionUpdateTask)
		h.key("e")
	},
	"9-1-completed": func(h *harness) { h.selectChange("使っている文言を集める", "済みにした") },
	"9-1-deleted":   func(h *harness) { h.selectChange("古いメモ", "消した") },
	"9-1-restore":   func(h *harness) { h.deleteChanged("手順を書く"); h.key("e") },
	"9-1-filter":    func(h *harness) { h.key("f") },
	"9-1-one-line":  func(h *harness) { h.key("v", "l", "esc") },
	"9-1-help":      func(h *harness) { h.key("?") },
}

// selectChange puts the cursor on the newest change of the thing name that did did (in
// Japanese, whatever the language of the screen).
func (h *harness) selectChange(name, did string) {
	h.t.Helper()
	h.key("g")
	for range h.m.list.rows {
		if a := h.m.selectedDeskActivity(); a != nil && a.Name == name && actsDid[desk.Action(a.Action)].In(i18n.Ja) == did {
			return
		}
		h.key("j")
	}
	h.t.Fatalf("no change %s of %s:\n%s", did, name, h.screen())
}

func (h *harness) wantStatus(want string) {
	h.t.Helper()
	if h.m.status != want {
		h.t.Errorf("status %q, want %q", h.m.status, want)
	}
}

// Opening the changes does not mark them seen in verbs: x does, down from the cursor. In
// classic opening does, as before.
func TestActivitySeenOnlyWithX(t *testing.T) {
	t.Parallel()
	h := activityOver(t, settings.KeymapVerbs, 160, 40)
	if n := h.m.deskUnread(); n != 7 {
		t.Fatalf("opened: %d unseen, want 7", n)
	}
	h.wantOnScreen("見ていない変更 7", "▾ 今日  6", "▾ 昨日  5", "変わったところ", "返事待ち", "+ パスワードの再設定の画面も")
	h.key("esc", "j", "k", "l") // to the sidebar and back
	if n := h.m.deskUnread(); n != 7 {
		t.Fatalf("closed and opened again: %d unseen", n)
	}
	h.openScopeKind(scopeDeskActivity)
	h.m.focus = paneList
	h.key("g", "j", "j", "j", "j")
	if a := h.m.selectedDeskActivity(); a == nil || a.Name != "API の移行案" {
		t.Fatalf("the fifth is %+v", a)
	}
	h.key("x")
	if n := h.m.deskUnread(); n != 4 {
		t.Errorf("x on the fifth: %d unseen, want 4", n)
	}
	if got := strings.Count(h.screen(), "新しい"); got != 4 {
		t.Errorf("%d marked new:\n%s", got, h.screen())
	}
	h.key("j", "x")
	h.wantStatus("もう見たことにしてあります")
	if n := h.m.deskUnread(); n != 4 {
		t.Errorf("an older one brought it to %d", n)
	}

	c := activityOver(t, settings.KeymapClassic, 160, 40)
	if n := c.m.deskUnread(); n != 0 {
		t.Errorf("classic: %d unseen after opening", n)
	}
	if s := c.screen(); strings.Contains(s, "変わったところ") || strings.Contains(s, "▾ 今日") {
		t.Errorf("classic is drawn as verbs:\n%s", s)
	}
}

func (h *harness) wantOnScreen(want ...string) {
	h.t.Helper()
	s := h.screen()
	for _, x := range want {
		if !strings.Contains(s, x) {
			h.t.Errorf("no %q:\n%s", x, s)
		}
	}
}

// e puts back what was deleted, after asking; on any other change it changes nothing.
func TestActivityPutBack(t *testing.T) {
	t.Parallel()
	h := activityOver(t, settings.KeymapVerbs, 160, 40)
	rev, err := h.m.deps.App.Query().DeskRev(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	h.selectChange("API の移行案", "足した")
	h.wantOnScreen("+ 足した", "12/24 (木)", "まず一覧から移す。")
	h.key("e")
	h.wantStatus("戻せるのは、消したものと、変えた欄だけです")
	if h.m.picker != nil || strings.Contains(h.footer(), "元に戻す") || strings.Contains(h.footer(), "消したものを戻す") {
		t.Errorf("e is offered on what was added:\n%s", h.screen())
	}
	if now, _ := h.m.deps.App.Query().DeskRev(context.Background()); now != rev {
		t.Errorf("e wrote: %d, was %d", now, rev)
	}
	h.m.status = ""
	h.selectChange("古いメモ", "消した")
	if !strings.Contains(h.footer(), "e 消したものを戻す") {
		t.Errorf("footer: %s", h.footer())
	}
	h.key("enter")
	if h.m.picker != nil || h.m.zoom {
		t.Errorf("enter on what is gone opened something:\n%s", h.screen())
	}
	h.wantStatus("「古いメモ」はもうローカルにありません")
	h.deleteChanged("手順を書く")
	h.key("e")
	if h.m.picker == nil {
		t.Fatalf("e does not ask (%s)", h.m.status)
	}
	h.settle()
	h.key("j", "enter")
	h.selectChange("手順を書く", "戻した")
}

// deleteChanged deletes the local task the newest change of name is about, as this TUI
// does (what it keeps to put it back is where it looks for it), and selects that change.
func (h *harness) deleteChanged(name string) {
	h.t.Helper()
	h.selectChange(name, "足した")
	if _, err := h.m.deps.App.Desk(h.m.deps.Now).DeleteTask(context.Background(), h.m.selectedDeskActivity().TargetGID); err != nil {
		h.t.Fatal(err)
	}
	h.run(h.m.loadTasks())
	h.selectChange(name, "消した")
}

// c writes a reply on a comment, or on a task with a conversation, only.
func TestActivityReply(t *testing.T) {
	t.Parallel()
	h := activityOver(t, settings.KeymapVerbs, 160, 40)
	h.selectChange("ログイン画面の文言を直す", "発言を書いた")
	h.key("c")
	if h.m.prompt.mode != promptAnchorComment || h.m.prompt.anchorGID != "login" {
		t.Fatalf("c on a comment: mode %v on %q", h.m.prompt.mode, h.m.prompt.anchorGID)
	}
	h.typeText("はい。")
	h.key("enter")
	hung, err := h.m.deps.App.Query().Anchored(context.Background(), "login", 0)
	if err != nil || len(hung.Comments) != 2 || hung.Comments[1].TextMD != "はい。" {
		t.Fatalf("not written (%v, %s): %+v", err, h.m.status, hung.Comments)
	}
	h.selectChange("API の移行案", "変えた") // (it has a comment)
	h.key("c")
	if h.m.prompt.mode != promptComment {
		t.Fatalf("c on a task with a conversation: %v (%s)", h.m.prompt.mode, h.m.status)
	}
	h.key("esc")
	h.selectChange("検索の速さを測る", "足した")
	h.key("c")
	if h.m.prompt.mode != promptNone {
		t.Errorf("c on a task without one opened %v", h.m.prompt.mode)
	}
	h.wantStatus(tActsNoTalk.In(i18n.Ja))
}

// enter opens the task over the whole screen, and esc comes back to the change.
func TestActivityOpens(t *testing.T) {
	t.Parallel()
	h := activityOver(t, settings.KeymapVerbs, 160, 40)
	h.selectChange("ログイン画面の文言を直す", "発言を書いた")
	h.key("enter")
	if !h.m.localShown() || h.m.anchorView.gid != "login" {
		t.Fatalf("enter on a comment of an Asana task: tab %v", h.m.detail.tab)
	}
	h.key("esc")
	if a := h.m.selectedDeskActivity(); h.m.zoom || a == nil || a.TargetGID != "login" {
		t.Fatalf("esc goes to %+v:\n%s", a, h.screen())
	}
	h.selectChange("使っている文言を集める", "済みにした")
	h.key("enter")
	if d := h.m.detail.task; !h.m.zoom || d == nil || d.Name != "使っている文言を集める" {
		t.Fatalf("enter on a subtask: %+v", d)
	}
	h.run(h.m.loadTasks()) // (read again behind it)
	if d := h.m.detail.task; !h.m.zoom || d == nil || d.Name != "使っている文言を集める" {
		t.Fatalf("a reload closed it: %+v", d)
	}
	h.key("esc")
	if h.m.zoom || h.m.currentScope().kind != scopeDeskActivity {
		t.Error("esc does not come back")
	}
}

// f narrows by who and to the new ones; it is not remembered.
func TestActivityFilter(t *testing.T) {
	t.Parallel()
	h := activityOver(t, settings.KeymapVerbs, 160, 40)
	count := func() (n int) {
		for _, r := range h.m.list.rows {
			if r.act != nil {
				n++
			}
		}
		return n
	}
	if n := count(); n != 11 {
		t.Fatalf("%d changes", n)
	}
	h.key("f")
	h.wantOnScreen("だれが", "新しいものだけ")
	h.key("m")
	if n := count(); n != 4 || h.m.act != nil {
		t.Errorf("mine: %d (window %v)\n%s", n, h.m.act != nil, h.screen())
	}
	h.key("f", "i")
	if n := count(); n != 7 {
		t.Errorf("AI: %d", n)
	}
	h.key("f", "n", "esc", "g", "x")
	if n := count(); n != 0 {
		t.Errorf("only new after x on the newest: %d", n)
	}
	h.wantOnScreen("合う動きがありません")
	h.openScopeKind(scopeMyTasks)
	h.openScopeKind(scopeDeskActivity)
	if n := count(); n != 11 {
		t.Errorf("remembered: %d", n)
	}
}

// Nothing of a task works on a change, and the days are gone through with [ ].
func TestActivityOtherKeys(t *testing.T) {
	t.Parallel()
	h := activityOver(t, settings.KeymapVerbs, 160, 40)
	for _, k := range []string{"s", "m", "a", "@", "d"} {
		h.key("g", k)
		if h.m.act != nil || h.m.askWin != nil || h.m.picker != nil || h.m.prompt.mode != promptNone {
			t.Errorf("%s opened something:\n%s", k, h.screen())
			h.key("esc")
		}
	}
	h.key("g", "]")
	if r := h.m.headingRow(); r == nil || r.header != "昨日" {
		t.Errorf("] is on %+v", r)
	}
	h.key("v", "l", "esc")
	for _, line := range strings.Split(h.screen(), "\n") {
		if strings.Contains(line, "検索の速さを測る") && !strings.Contains(line, "AI gemini ・ 16:05 ・ 足した") {
			t.Errorf("not on one line: %s", line)
		}
	}
}

// What an agent wrote is drawn without its control characters, and within the panes.
func TestActivityEvilText(t *testing.T) {
	t.Parallel()
	st := activityStore(t)
	w := newDeskWriter(t, st, "mcp:evil\x1b[31m\nあなた", boardAt(22, 15, 3))
	if _, err := w.d.AddComment(context.Background(), "login", "一行目\x1b]52;c;aGk=\x07\u202e裏\n"+strings.Repeat("長い", 4000)); err != nil {
		t.Fatal(err)
	}
	w.task(desk.NewTask{Name: "x\x1b[2J" + strings.Repeat("長", 300)})
	for _, size := range [][2]int{{160, 40}, {90, 30}, {60, 24}} {
		h := verbsOn(t, st, i18n.Ja, settings.KeymapVerbs, size[0], size[1], Deps{})
		h.openScopeKind(scopeDeskActivity)
		h.m.focus = paneList
		for range 4 {
			h.key("j")
			s := h.m.render()
			if strings.Contains(s, "\x1b]52") || strings.Contains(s, "\u202e") || strings.Contains(s, "\x1b[2J") {
				t.Fatalf("%v: control characters are drawn", size)
			}
			lines := strings.Split(s, "\n")
			if len(lines) > size[1] {
				t.Fatalf("%v: %d lines", size, len(lines))
			}
			for _, l := range lines {
				if ansi.StringWidth(l) > size[0] {
					t.Fatalf("%v: a line of %d: %s", size, ansi.StringWidth(l), ansi.Strip(l))
				}
			}
		}
	}
}
