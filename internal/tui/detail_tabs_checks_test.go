package tui

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	asana "github.com/amasok/asagao/internal/asana/model"
	"github.com/amasok/asagao/internal/domain/desk"
	"github.com/amasok/asagao/internal/domain/pullreq"
	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/readmodel"
	"github.com/amasok/asagao/internal/settings"
)

// What the detail's tabs promise (Issue #326, openspec tui-verbs の design-4.md 1・2 章).

// allTabItems are the items of every tab of the task shown over the whole screen, and the
// text of the tabs, scrolled or not.
func (h *harness) allTabItems() (items map[string]bool, text string) {
	h.t.Helper()
	items = map[string]bool{}
	for _, tab := range h.m.detailTabs() {
		h.showTab(tab)
		if tab == tabLocal {
			text += strings.Join(h.m.localTabLines(150, 200), "\n") + "\n"
			continue
		}
		text += h.m.renderDetail(150) + "\n"
		for _, it := range h.m.detail.items {
			items[fmt.Sprintf("%d/%d", it.kind, it.sub)] = true
		}
	}
	return items, ansi.Strip(text)
}

// Nothing the detail had is lost: for each kind of task, what can be chosen in classic can
// be in verbs, in one of its tabs.
func TestNoDetailRowIsLost(t *testing.T) {
	t.Parallel()
	type read struct {
		items map[string]bool
		text  string
	}
	got := map[string]map[string]read{}
	for _, keymap := range []string{settings.KeymapClassic, settings.KeymapVerbs} {
		h, st := detailOn(t, i18n.Ja, keymap, 160, 40, Deps{})
		ctx := context.Background()
		if err := st.UpsertTasks(ctx, []asana.Task{
			{GID: "9001", Name: "承認してもらう", ResourceSubtype: "approval", ApprovalStatus: "pending", CreatedAt: boardNow, ModifiedAt: boardNow, NumLikes: 2,
				Memberships: []asana.Membership{{Project: &asana.Ref{GID: seeWeb}, Section: &asana.Ref{GID: "doing"}}}},
			{GID: "9002", Name: "出す日", ResourceSubtype: "milestone", DueOn: "2026-12-25", CreatedAt: boardNow, ModifiedAt: boardNow,
				Memberships: []asana.Membership{{Project: &asana.Ref{GID: seeWeb}, Section: &asana.Ref{GID: "doing"}}}},
		}); err != nil {
			t.Fatal(err)
		}
		h.run(h.m.reloadShown())
		got[keymap] = map[string]read{}
		one := func(name string, open func()) {
			open()
			if h.m.detail.task == nil {
				t.Fatalf("%s %s: no detail\n%s", keymap, name, h.screen())
			}
			h.m.zoom, h.m.focus = true, paneDetail
			h.m.refreshDetailView()
			items, text := h.allTabItems()
			got[keymap][name] = read{items, text}
			h.m.zoom, h.m.focus, h.m.detail.stack, h.m.detail.tab = false, paneList, nil, tabFields
			h.run(h.m.reloadShown())
		}
		for _, name := range []string{"トップページの案を決める", "承認してもらう", "出す日", "ログイン画面の文言を直す"} {
			one(name, func() {
				i := slices.IndexFunc(h.m.list.rows, func(r row) bool { return r.task != nil && r.task.Name == name })
				if i < 0 {
					t.Fatalf("%s: no task %s", keymap, name)
				}
				h.m.list.cursor = i
				h.run(h.m.reloadShown())
			})
		}
		one("subtask", func() { h.run(h.m.pushDetail("en")) })
		one("API の移行案", func() { h.openTask("API の移行案") })
		h.openGitHubProject("acme/1")
		one("item", func() {})
	}
	for name, was := range got[settings.KeymapClassic] {
		now := got[settings.KeymapVerbs][name]
		if len(was.items) < 2 || len(now.items) < 2 {
			t.Fatalf("%s: nothing to compare: %d, %d items", name, len(was.items), len(now.items))
		}
		for it := range was.items {
			if !now.items[it] {
				t.Errorf("%s: item %s of classic is in no tab of verbs", name, it)
			}
		}
	}
	for name, wants := range map[string][]string{
		"ログイン画面の文言を直す": {"佐藤 花子", "12/22 (火)", "12/21 (月)", "Web サイト改修 › 作業中", "#文言", "優先度", "見積もり", "担当チーム", "タスク", "フォロワー", "♡ なし", "未完了",
			"そろえる。", "o i で全画面表示", "英語の画面", "日本語の画面", "文言の一覧.png", "という声がありました", "別のタスクにするなら", "使っている文言を集める", "ヘルプの分は別に", "web#131"},
		"承認してもらう":  {"承認待ち", "♥ 2"},
		"出す日":      {"◆", "金曜", "12/25"},
		"API の移行案": {"作業メモ › 下書き", "AI claude", "新しい API に向ける", "2 段に分けますか?", "作った人", "変えた人"},
		"subtask":  {"ログイン画面の文言を直す", "親タスク"},
		"item":     {"Iteration 3", "enhancement", "@me", "https://github.com/acme/web/issues/142", "読むだけなら権利は要りません", "web#143"},
	} {
		text := got[settings.KeymapVerbs][name].text
		for _, want := range wants {
			if name == "出す日" && want == "金曜" {
				continue
			}
			if !strings.Contains(text, want) {
				t.Errorf("%s: no %q in any tab of verbs:\n%s", name, want, text)
			}
		}
	}
}

// Another task starts at 項目; the same task read again stays where it is.
func TestTabGoesBackToFields(t *testing.T) {
	t.Parallel()
	h, _ := detailJa(t, 160, 40)
	h.key("tab", "]")
	h.run(h.m.reloadShown())
	if h.m.shownTab() != tabTalk {
		t.Fatalf("read again: tab %d", h.m.shownTab())
	}
	h.key("esc", "j")
	if h.m.detail.task.GID != "top" || h.m.shownTab() != tabFields {
		t.Errorf("another task: %s, tab %d", h.m.detail.task.GID, h.m.shownTab())
	}
}

// [ and ] turn the tabs beside the list and over the whole screen, around the ends; tab too
// over the whole screen, and beside the list it goes to the next pane as it did.
func TestTabKeys(t *testing.T) {
	t.Parallel()
	for _, keymap := range []string{settings.KeymapVerbs, settings.KeymapClassic} {
		h, _ := detailOn(t, i18n.Ja, keymap, 160, 40, Deps{})
		at := func(when string, want detailTab) {
			t.Helper()
			if h.m.shownTab() != want {
				t.Errorf("%s: %s: tab %d, want %d", keymap, when, h.m.shownTab(), want)
			}
		}
		h.key("tab", "]")
		at("]", tabTalk)
		h.key("[", "[")
		at("[ [", tabPulls)
		h.key("]")
		at("around", tabFields)
		h.key("tab")
		if h.m.focus == paneDetail || h.m.shownTab() != tabFields {
			t.Errorf("%s: tab beside the list: pane %d, tab %d", keymap, h.m.focus, h.m.shownTab())
		}
		h.m.focus = paneList
		h.key("enter")
		if !h.m.zoom {
			t.Fatalf("%s: not over the whole screen", keymap)
		}
		h.key("tab")
		at("tab", tabTalk)
		h.send(tea.KeyPressMsg{Code: tea.KeyTab, Mod: tea.ModShift})
		at("shift+tab", tabFields)
	}
}

// Whatever writes on the ⌂ tab, by whatever way it is asked for, nothing is queued for Asana.
func TestLocalTabNeverQueues(t *testing.T) {
	t.Parallel()
	ways := map[string]func(h *harness, id string){
		"key": func(h *harness, id string) {
			h.key(map[string]string{"comment": "c", "add_task": "a", "complete": "x", "edit": "e", "delete_task": "d"}[id])
		},
		"action": func(h *harness, id string) { // (the user's [keys], or found by name with space)
			acts := h.m.actions()
			i := slices.IndexFunc(acts, func(a action) bool { return a.id == id })
			if i < 0 {
				h.t.Fatalf("no action %s", id)
			}
			h.run(h.m.runAction(acts[i]))
		},
	}
	for way, do := range ways {
		for _, fresh := range []bool{false, true} { // (the tab just turned to, and the ⌂ of another task read)
			st := detailStore(t)
			files, _ := seeDeps(t)
			h := verbsOn(t, st, i18n.Ja, settings.KeymapVerbs, 160, 40, Deps{Now: (&clock{at: boardNow}).now, Views: files.Views, Searches: files.Searches,
				RunEditor: fakeEditor(t, func(s string) string { return s + "\n手元で足した\n" })})
			h.key("enter")
			h.showTab(tabLocal)
			before := len(h.ops())
			for _, id := range []string{"comment", "comment_editor", "add_task", "add_subtask", "complete", "edit", "delete_task"} {
				if way == "key" && (id == "comment_editor" || id == "add_subtask") {
					continue
				}
				h.key("g") // (the first subtask)
				if fresh {
					h.m.anchorView = anchorScreen{gid: "lazy"}
				}
				do(h, id)
				if h.m.writing() || h.m.prompt.mode != promptNone {
					h.typeText("手元だけ")
					h.key("enter")
				}
				if h.m.picker != nil {
					h.settle()
					h.pickLabel("消す")
				}
				if h.m.act != nil {
					h.key("esc")
				}
				if n := len(h.ops()); n != before {
					t.Fatalf("%s %s (fresh %v): %d ops queued: %+v", way, id, fresh, n-before, h.ops())
				}
				if h.m.shownTab() != tabLocal {
					h.showTab(tabLocal)
				}
			}
			if !fresh {
				a, err := st.DeskAnchored(context.Background(), "login", 50)
				if err != nil || !slices.ContainsFunc(a.Comments, func(c readmodel.DeskCommentRow) bool { return strings.Contains(c.TextMD, "手元だけ") }) {
					t.Errorf("%s: nothing was written here: %+v, %v", way, a, err)
				}
			}
		}
	}
}

// d asks naming what it deletes: not the Asana task the tab is on.
func TestDeleteNamesTheSubtask(t *testing.T) {
	t.Parallel()
	h, st := detailJa(t, 160, 40)
	h.key("enter")
	h.showTab(tabLocal)
	h.key("g", "d")
	if p := h.m.picker; p == nil || p.title != "サブタスク「使っている文言を集める」を消しますか？" || p.items[p.cursor].label != "やめる" {
		t.Fatalf("asked %+v", p)
	}
	h.settle()
	h.key("enter") // (やめる)
	h.key("d")
	h.settle()
	h.pickLabel("消す")
	a, err := st.DeskAnchored(context.Background(), "login", 50)
	if err != nil || len(a.Subtasks) != 2 {
		t.Errorf("%d subtasks left, %v", len(a.Subtasks), err)
	}
}

// Someone else's comment is not rewritten nor deleted from 会話; one's own is.
func TestTalkTabKeepsWhoseItIs(t *testing.T) {
	t.Parallel()
	h, _ := detailJa(t, 160, 40)
	h.key("enter", "tab")
	before := len(h.ops())
	on := func(gid string) {
		t.Helper()
		for i := range h.m.detail.items {
			h.m.detail.cursor = i
			if it := h.m.currentItem(); it.kind == itemComment && h.m.detail.task.Stories[it.sub].GID == gid {
				return
			}
		}
		t.Fatalf("%s cannot be chosen:\n%s", gid, h.screen())
	}
	opened := func() bool { return h.m.picker != nil || h.m.writing() || h.m.act != nil }
	for gid, mine := range map[string]bool{"c1": true, "c2": false} { // (佐藤 花子 is me)
		for _, k := range []string{"e", "d"} {
			on(gid)
			h.key(k)
			if k == "e" && mine { // ($EDITOR, which the tests do not have)
				if h.m.status == tTalkNotYours.In(i18n.Ja) || h.m.status == tTalkChooseEdit.In(i18n.Ja) {
					t.Errorf("e on %s: status %q", gid, h.m.status)
				}
			} else if opened() != mine {
				t.Errorf("%s on %s: opened %v, status %q", k, gid, opened(), h.m.status)
			}
			if !mine && h.m.status == "" {
				t.Errorf("%s on %s: not said why", k, gid)
			}
			if opened() {
				h.key("esc")
			}
		}
	}
	if ops := h.ops()[before:]; len(ops) != 0 {
		t.Errorf("queued %+v", ops)
	}
}

// ; on another task's ⌂ and back: the tab it was pressed on.
func TestLocalTabGoesBackToItsTab(t *testing.T) {
	t.Parallel()
	h, _ := detailOn(t, i18n.Ja, settings.KeymapClassic, 160, 40, Deps{})
	h.key("enter")
	h.showTab(tabTalk)
	h.run(h.m.openAnchor("lazy", "画像の遅延読み込み"))
	if !h.m.localFocused() || h.m.detail.task.GID != "lazy" {
		t.Fatalf("not on the ⌂ of lazy:\n%s", h.screen())
	}
	h.key(";")
	if h.m.detail.task.GID != "login" || h.m.shownTab() != tabTalk {
		t.Errorf("back on %s, tab %d", h.m.detail.task.GID, h.m.shownTab())
	}
}

// Held beside the list on a task that left it, the detail follows the list again once the
// keys go back to the list.
func TestLocalTabHeldBesideTheList(t *testing.T) {
	t.Parallel()
	for _, leave := range []string{"esc", "tab"} {
		h, st := detailOn(t, i18n.Ja, settings.KeymapClassic, 160, 40, Deps{})
		h.key("tab", "]", "]")
		login := verbLogin(seeWeb)
		login.Completed, login.ModifiedAt = true, boardNow.Add(time.Minute)
		if err := st.UpsertTasks(context.Background(), []asana.Task{login}); err != nil {
			t.Fatal(err)
		}
		h.run(h.m.reloadShown())
		h.run(h.m.reloadShown()) // (and again: still held)
		if !h.m.localFocused() || h.m.detail.task.GID != "login" {
			t.Fatalf("not held:\n%s", h.screen())
		}
		h.key(leave)
		if s := h.m.selectedTask(); h.m.inDetail() || s == nil || s.GID == "login" || h.m.detail.task.GID != s.GID {
			t.Errorf("%s: the list is on %+v, the detail on %s", leave, s, h.m.detail.task.GID)
		}
	}
}

// A place another process opens (asagao open) is moved to from the ⌂ tab, held on a task that
// left the list or not.
func TestLocalTabLetsGoForAPlaceToOpen(t *testing.T) {
	t.Parallel()
	for _, w := range []struct {
		name, keymap string
		keys         []string
	}{
		{"classic ;", settings.KeymapClassic, []string{";"}},
		{"classic ]", settings.KeymapClassic, []string{"enter", "]", "]"}},
		{"verbs ]", settings.KeymapVerbs, []string{"enter", "]", "]"}},
		{"verbs beside the list", settings.KeymapVerbs, []string{"tab", "]", "]"}},
	} {
		for _, held := range []bool{false, true} {
			for _, project := range []bool{false, true} {
				c := &arriveClock{t: boardNow}
				h, st := detailOn(t, i18n.Ja, w.keymap, 160, 40, Deps{Now: c.now})
				h.key(w.keys...)
				if held {
					login := verbLogin(seeWeb)
					login.Completed, login.ModifiedAt = true, boardNow.Add(time.Minute)
					if err := st.UpsertTasks(context.Background(), []asana.Task{login}); err != nil {
						t.Fatal(err)
					}
					h.run(h.m.reloadShown())
				}
				if !h.m.localFocused() || h.m.detail.task.GID != "login" {
					t.Fatalf("%s: not on the ⌂ tab of login", w.name)
				}
				want := StartAt{Task: "lazy"}
				if project {
					i := slices.IndexFunc(h.m.scopes, func(s scope) bool { return s.kind == scopeProject && s.project != seeWeb })
					want = StartAt{Project: h.m.scopes[i].project}
				}
				c.add(time.Minute)
				if s := h.arrive(cliOpen(want)); s != OpenOpened {
					t.Fatalf("%s: %s", w.name, s)
				}
				d := h.m.detail.task
				if h.m.localShown() || h.m.detail.pinned || d != nil && d.GID == "login" || !project && (d == nil || d.GID != "lazy" || !h.m.inDetail()) {
					t.Errorf("%s, held %v, %+v: still on the ⌂ tab, or not there:\n%s", w.name, held, want, h.screen())
				}
				if s := h.m.currentScope(); project && s.project != want.Project {
					t.Errorf("%s, held %v: on project %s", w.name, held, s.project)
				}
			}
		}
	}
}

// Only the tab's own keys, its turning and the panes work on the ⌂ tab in classic, as on its
// own screen before.
func TestLocalTabClassicKeys(t *testing.T) {
	t.Parallel()
	h, _ := detailOn(t, i18n.Ja, settings.KeymapClassic, 160, 40, Deps{})
	h.key(";")
	for _, k := range []string{"?", "!", "r"} {
		h.key(k)
		if h.m.overlay != overlayNone || h.m.picker != nil || h.m.syncState.running || !h.m.localFocused() {
			t.Errorf("%s did something:\n%s", k, h.screen())
		}
	}
}

// A pull request that is not known is only unlinked: o says why it does not open.
func TestPullTabUnknownPull(t *testing.T) {
	t.Parallel()
	h, _ := detailJa(t, 160, 40)
	h.key("enter")
	h.showTab(tabPulls)
	for want, set := range map[string]func(p *readmodel.PullDetail){
		tPullFetching.In(i18n.Ja): func(p *readmodel.PullDetail) { p.Pending, p.Missing = true, false },
		tPullMissing.In(i18n.Ja):  func(p *readmodel.PullDetail) { p.Pending, p.Missing = false, true },
	} {
		set(&h.m.detail.pulls.Pulls[0])
		h.key("o")
		if h.m.act != nil || h.m.status != want {
			t.Errorf("window %v, status %q, want %q", h.m.act != nil, h.m.status, want)
			h.m.act = nil
		}
	}
}

// Under a name in a narrow terminal (board 9-4) nothing is cut, and the pull request and
// what is not sent stay.
func TestNarrowRowsAreNotCut(t *testing.T) {
	t.Parallel()
	for _, l := range []i18n.Lang{i18n.Ja, i18n.En} {
		h, _ := detailOn(t, l, settings.KeymapVerbs, 60, 40, Deps{})
		rows := 0
		for _, r := range h.m.list.rows {
			if r.task == nil {
				continue
			}
			rows++
			task := *r.task
			task.Pending, task.NumSubtasks = true, 12
			b := h.m.list.pulls["login"]
			h.m.list.pulls[task.GID] = b
			second := ansi.Strip(h.m.taskItemLines(&task, 0, 56, "2026-12-22", h.m.listColumns(56))[1])
			if strings.Contains(second, "…") || strings.Contains(second, "#") || !strings.HasSuffix(second, tRowUnsent.F(l, markPending)) ||
				!h.m.chipSaysPull(&task) && !strings.Contains(second, unbracketPR(b).Text()) {
				t.Errorf("%s: %q", l, second)
			}
		}
		if rows == 0 {
			t.Fatal("no rows")
		}
		if s := h.screen(); strings.Contains(s, "PR In…") {
			t.Errorf("%s:\n%s", l, s)
		}
	}
}

// The comment written is the one selected, when the comments are what is shown, and only then.
func TestWrittenCommentIsSelected(t *testing.T) {
	t.Parallel()
	for tab, want := range map[detailTab]bool{tabTalk: true, tabFields: false} {
		h, _ := detailJa(t, 160, 40)
		h.key("enter")
		h.showTab(tab)
		h.key("g", "c")
		h.typeText("いま書いた")
		h.key("enter")
		it := h.m.currentItem()
		got := it != nil && it.kind == itemComment && h.m.detail.task.Stories[it.sub].Text == "いま書いた"
		if got != want || h.m.shownTab() != tab {
			t.Errorf("tab %d: selected %v, now tab %d", tab, got, h.m.shownTab())
		}
	}
	h, _ := detailJa(t, 160, 40)
	h.key("enter")
	h.showTab(tabLocal)
	h.key("g", "c")
	h.typeText("ここに書いた")
	h.key("enter")
	if _, c := h.m.anchorItem(h.m.anchorView.cursor); c == nil || c.TextMD != "ここに書いた" {
		t.Errorf("⌂: selected %+v", c)
	}
}

// The cursor stays on its field when the pane is another size and when a value is cleared
// (the fields without one are at the end).
func TestFieldCursorStays(t *testing.T) {
	t.Parallel()
	h, st := detailJa(t, 160, 40)
	h.key("enter")
	for h.m.currentItem().kind != itemTags {
		h.key("j")
	}
	h.send(tea.WindowSizeMsg{Width: 60, Height: 24})
	h.m.render()
	if it := h.m.currentItem(); it == nil || it.kind != itemTags {
		t.Errorf("narrow: on %+v", it)
	}
	h.send(tea.WindowSizeMsg{Width: 160, Height: 40})
	h.m.render()
	login := verbLogin(seeWeb)
	login.Tags = nil
	if err := st.UpsertTasks(context.Background(), []asana.Task{login}); err != nil {
		t.Fatal(err)
	}
	h.run(h.m.reloadShown())
	if it := h.m.currentItem(); it == nil || it.kind != itemTags || len(h.m.detail.task.Tags) != 0 {
		t.Errorf("cleared: on %+v, tags %v", it, h.m.detail.task.Tags)
	}
}

// A narrow terminal (board 9-4): the header is the task's name, the tabs have no counts, and
// the notes come right after who and when, with what waits to be sent under them.
func TestNarrowDetail(t *testing.T) {
	t.Parallel()
	h, _ := detailJa(t, 60, 24)
	h.m.syncState.last = boardAt(22, 14, 20)
	h.key("enter", "c")
	h.typeText("直します")
	h.key("enter")
	h.m.status = ""
	ls := strings.Split(h.screen(), "\n")
	if !strings.HasPrefix(ls[0], " ログイン画面の文言を直す  ") || strings.Contains(ls[0], "Web サイト改修") {
		t.Errorf("header %q", ls[0])
	}
	for i, want := range []string{"[項目]  会話   ⌂   PR ", "担当    佐藤 花子", "期日    今日 12/22 (火)", "", "ボタンの文言を", "は「Sign in」にそろえる。", "", "↑ コメント 1 件は、つながったら送ります"} {
		if got := strings.Trim(ls[2+i], "│ "); !strings.HasPrefix(got+" ", want) || want == "" && got != "" {
			t.Errorf("line %d: %q, want %q", 2+i, got, want)
		}
	}
	h.m.syncState.err, h.m.syncState.busy = nil, false
	if foot := h.footer(); strings.Count(strings.TrimSpace(foot), "   ") > 3 || !strings.Contains(foot, "?") {
		t.Errorf("footer %q", foot)
	}
}

// The chips of the rows (boards 2-1, 3-3, 8-4 and 9-4): words, one per row on the right, and
// classic's stay.
func TestRowChips(t *testing.T) {
	t.Parallel()
	line := func(h *harness, name string) string {
		for _, l := range strings.Split(h.screen(), "\n") {
			if strings.Contains(l, "☐ "+name) {
				return l
			}
		}
		t.Fatalf("no row %s:\n%s", name, h.screen())
		return ""
	}
	chips := map[string]string{"ログイン画面の文言を直す": " 要承認 ", "トップページの案を決める": " PR 要修正 ", "ページの読み込みを速くする": " CI 成功 ", "画像の遅延読み込み": " 返事待ち "}
	h, _ := detailJa(t, 160, 40)
	for name, want := range chips {
		if l := line(h, name); !strings.Contains(l, want) {
			t.Errorf("%s: %q", name, l)
		}
	}
	if strings.Contains(h.screen(), "PR 要修正 ·") || strings.Contains(h.screen(), "· PR 要修正") {
		t.Errorf("the pull request is said twice:\n%s", h.screen())
	}
	h, _ = detailJa(t, 60, 40)
	if l := line(h, "トップページの案を決める"); strings.Contains(l, "要修正") || !strings.Contains(l, " PR ") {
		t.Errorf("narrow: %q", l)
	}
	h, _ = detailOn(t, i18n.Ja, settings.KeymapClassic, 160, 40, Deps{})
	if l := line(h, "ページの読み込みを速くする"); strings.Contains(l, "CI 成功") {
		t.Errorf("classic: %q", l)
	}
}

// What one chip says: the first thing to do wins, and being well is said only alone.
func TestVerbChipsOrder(t *testing.T) {
	t.Parallel()
	h := verbsJa(t, 160, 40)
	row := &readmodel.TaskSummary{GID: "x"}
	words := func() string {
		var out []string
		for _, c := range h.m.verbChips(row) {
			out = append(out, c.text)
		}
		return strings.Join(out, ",")
	}
	h.m.list.pulls = map[string]pullreq.Badge{"x": {Status: pullreq.Open, CIPassed: true}}
	if w := words(); w != "CI 成功" {
		t.Errorf("passed: %q", w)
	}
	h.m.list.anchors = map[string]readmodel.DeskAnchorSummary{"x": {Comments: 1, AwaitingReply: true}}
	if w := words(); w != "返事待ち" {
		t.Errorf("asked: %q", w)
	}
	h.m.list.pulls["x"] = pullreq.Badge{Status: pullreq.ChangesRequestedStatus, NeedsFix: true}
	row.AwaitingApproval = true
	if w := words(); w != "要承認,PR 要修正,返事待ち" {
		t.Errorf("all: %q", w)
	}
}

// Text from Asana and GitHub does not break the tabs, the header or the chips.
func TestDetailTabsHostileText(t *testing.T) {
	t.Parallel()
	const bad = "あ\x1b[31m\n\x07‮"
	h, st := detailJa(t, 160, 40)
	login := verbLogin(seeWeb)
	login.Name = bad
	login.Tags = []asana.Ref{{GID: "tag1", Name: bad}}
	ctx := context.Background()
	if err := st.UpsertTasks(ctx, []asana.Task{login}); err != nil {
		t.Fatal(err)
	}
	if err := st.ReplaceAttachments(ctx, "login", []asana.Attachment{{GID: "att1", Name: bad + ".png", Size: 1}}); err != nil {
		t.Fatal(err)
	}
	newDeskWriter(t, st, desk.ByMCP, boardNow).task(desk.NewTask{ParentGID: "login", Name: "い\x1b[31m"})
	h.run(h.m.reloadShown())
	h.key("enter")
	for _, tab := range h.m.detailTabs() {
		h.showTab(tab)
		s := h.m.render()
		if strings.Contains(s, "\x1b[31m") || strings.Contains(s, "\x07") || strings.Contains(s, "\u202e") || len(strings.Split(s, "\n")) != 40 {
			t.Errorf("tab %d: %d lines\n%q", tab, len(strings.Split(s, "\n")), s)
		}
	}
}

// Every tab in English and Japanese, at the sizes of the boards and lower: as high and as
// wide as the terminal, and the footer's hints are not cut.
func TestDetailTabsFit(t *testing.T) {
	t.Parallel()
	for _, l := range []i18n.Lang{i18n.Ja, i18n.En} {
		h, _ := detailOn(t, l, settings.KeymapVerbs, 160, 40, Deps{})
		h.key("enter")
		for _, tab := range h.m.detailTabs() {
			for _, size := range [][2]int{{160, 40}, {120, 30}, {119, 30}, {90, 30}, {60, 24}, {60, 10}} {
				h.send(tea.WindowSizeMsg{Width: size[0], Height: size[1]})
				h.showTab(tab)
				ls := strings.Split(h.screen(), "\n")
				if len(ls) != size[1] {
					t.Errorf("%v tab %d %v: %d lines", l, tab, size, len(ls))
				}
				for i, s := range ls {
					if ansi.StringWidth(s) > size[0] {
						t.Errorf("%v tab %d %v: line %d is %d wide", l, tab, size, i, ansi.StringWidth(s))
					}
				}
				if strings.Contains(ls[len(ls)-1], "…") || strings.Contains(ls[2], "…") {
					t.Errorf("%v tab %d %v: cut: %q %q", l, tab, size, ls[2], ls[len(ls)-1])
				}
			}
		}
	}
}

// m on the ⌂ tab moves the subtask chosen, not the Asana task the tab is on.
func TestLocalTabMovesTheSubtask(t *testing.T) {
	t.Parallel()
	h, st := detailJa(t, 160, 40)
	h.key("enter")
	h.showTab(tabLocal)
	before := len(h.ops())
	h.key("g", "j", "m")
	if w := h.m.act; w == nil || w.kind != windowMove || w.target() == nil || w.target().Name != "英語の画面の文言を直す" {
		t.Fatalf("m opened %+v\n%s", w, h.screen())
	}
	h.key("p")
	h.choose("⌂ 作業メモ")
	for range 2 {
		if h.m.picker == nil {
			break
		}
		h.settle()
		h.key("enter")
	}
	a, err := st.DeskAnchored(context.Background(), "login", 50)
	if err != nil || len(a.Subtasks) != 2 || len(h.ops()) != before {
		t.Errorf("%d subtasks left, %d ops, %v, %q\n%s", len(a.Subtasks), len(h.ops())-before, err, h.m.status, h.screen())
	}
}

// A thread opened from ⌂ 返事待ち shows its ⌂ tab, where a adds under the task.
func TestLocalTabFromAwaiting(t *testing.T) {
	t.Parallel()
	h, st := detailJa(t, 160, 40)
	h.openScopeKind(scopeDeskAwaiting)
	i := slices.IndexFunc(h.m.list.rows, func(r row) bool { return r.awaiting != nil && r.awaiting.task.GID == "login" })
	if i < 0 {
		t.Fatalf("not there:\n%s", h.screen())
	}
	h.m.list.cursor = i
	h.key("enter")
	if !h.m.localFocused() || h.m.anchorView.gid != "login" {
		t.Fatalf("not on its ⌂ tab:\n%s", h.screen())
	}
	h.key("a")
	h.typeText("手元のこと")
	h.key("enter")
	a, err := st.DeskAnchored(context.Background(), "login", 50)
	if err != nil || len(a.Subtasks) != 4 {
		t.Errorf("%d subtasks, %v, %q", len(a.Subtasks), err, h.m.status)
	}
	h.key("esc")
	if h.m.writing() {
		h.key("esc")
	}
	h.showTab(tabFields)
	h.key("a")
	if s := h.screen(); !strings.Contains(s, "[サブタスク]") || strings.Contains(s, "置く場所  返事待ち") {
		t.Errorf("a on 項目 (⌂ 返事待ち is no place for a task):\n%s", s)
	}
}

// d on PR unlinks after its question (やめる first), and o o there opens that pull request.
func TestPullTabUnlinks(t *testing.T) {
	t.Parallel()
	h, st := detailJa(t, 160, 40)
	h.key("enter")
	h.showTab(tabPulls)
	h.key("g", "d")
	if p := h.m.picker; p == nil || p.title != "web#131 の結び付けを外しますか？" || p.items[p.cursor].label != "やめる" {
		t.Fatalf("asked %+v\n%s", p, h.screen())
	}
	h.settle()
	h.key("enter") // (やめる)
	count := func() int {
		h.run(h.m.reloadShown())
		return len(h.m.detail.pulls.Pulls)
	}
	if n := count(); n != 1 {
		t.Fatalf("%d pull requests after やめる", n)
	}
	h.key("d")
	h.settle()
	h.pickLabel("外す")
	if n := count(); n != 0 {
		t.Errorf("%d pull requests after 外す; %q", n, h.m.status)
	}
	_ = st
}
