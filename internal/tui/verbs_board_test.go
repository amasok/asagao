package tui

import (
	"context"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/amasok/asagao/internal/app"
	asana "github.com/amasok/asagao/internal/asana/model"
	"github.com/amasok/asagao/internal/domain/desk"
	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/readmodel"
	"github.com/amasok/asagao/internal/settings"
	"github.com/amasok/asagao/internal/store"
)

// The made-up data the screens of verbs (Issue #326) were designed on, to draw the same
// screens and compare them.

// boardNow is when the designs' screens are.
var boardNow = time.Date(2026, 12, 22, 15, 4, 0, 0, time.Local)

// boardStore is the store of the designs' screens: Web サイト改修 (gid web) and the tasks in
// it, the first of them (login) with a subtask done and one open, two comments and three
// followers.
func boardStore(t *testing.T) *store.Store {
	t.Helper()
	return boardStoreOf(t, "web")
}

// boardStoreOf is boardStore with Web サイト改修's gid (views.toml takes digits only).
func boardStoreOf(t *testing.T, web string) *store.Store {
	t.Helper()
	ctx := context.Background()
	st := newStore(t)
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	people := []asana.User{{GID: "sato", Name: "佐藤 花子"}, {GID: "yamada", Name: "山田 太郎"}, {GID: "suzuki", Name: "鈴木 一郎"}}
	who := func(i int) *asana.Ref { return &asana.Ref{GID: people[i].GID, Name: people[i].Name} }
	members := []asana.Ref{*who(0), *who(1), *who(2)}
	must(st.SetMeGID(ctx, "sato"))
	must(st.UpsertWorkspaces(ctx, []asana.Workspace{{GID: "w1", Name: "サンプル"}}))
	must(st.UpsertUsers(ctx, people))
	corp, product := &asana.Ref{GID: "tc", Name: "コーポレート"}, &asana.Ref{GID: "tp", Name: "プロダクト"}
	must(st.UpsertProjects(ctx, "w1", []asana.Project{
		{GID: web, Name: "Web サイト改修", Members: members, Team: product},
		{GID: "hire", Name: "採用 2027", Members: members, Team: corp},
		{GID: "study", Name: "社内勉強会", Members: members, Team: corp},
	}, "sato"))
	must(st.ReplaceFavoriteProjects(ctx, "w1", []asana.Ref{{GID: web, Name: "Web サイト改修"}}))
	tag := func(gid, name string) asana.Ref { return asana.Ref{GID: gid, Name: name} }
	must(st.UpsertTags(ctx, []asana.Tag{
		{GID: "tag1", Name: "文言", Workspace: &asana.Ref{GID: "w1"}}, {GID: "tag2", Name: "デザイン", Workspace: &asana.Ref{GID: "w1"}},
		{GID: "tag3", Name: "急ぎ", Workspace: &asana.Ref{GID: "w1"}},
	}))
	must(st.ReplaceSections(ctx, web, []asana.Section{{GID: "doing", Name: "作業中"}, {GID: "todo", Name: "未着手"}}))
	for _, p := range []string{web, "hire", "study"} {
		must(st.SetProjectTaskState(ctx, p, readmodel.TasksAll))
	}
	task := func(gid, name, sec, due string, by *asana.Ref, tags ...asana.Ref) asana.Task {
		x := asana.Task{GID: gid, Name: name, DueOn: due, Assignee: by, Tags: tags, CreatedAt: boardNow.AddDate(0, 0, -9), ModifiedAt: boardNow.Add(-time.Hour)}
		if sec != "" {
			x.Memberships = []asana.Membership{{Project: &asana.Ref{GID: web, Name: "Web サイト改修"}, Section: &asana.Ref{GID: sec}}}
		}
		return x
	}
	login := task("login", "ログイン画面の文言を直す", "doing", "2026-12-22", who(0), tag("tag1", "文言"))
	login.Notes = "ボタンの文言を「送信」から「ログイン」に直す。英語の画面は「Sign in」にそろえる。"
	login.Followers, login.NumSubtasks = append(slices.Clone(members), asana.Ref{GID: "tanaka", Name: "田中 美咲"}), 2 // (three told besides me)
	ja := task("ja", "日本語の画面", "", "", who(0))
	ja.Completed, ja.Parent = true, &asana.Ref{GID: "login"}
	en := task("en", "英語の画面", "", "", who(0))
	en.Parent = &asana.Ref{GID: "login"}
	must(st.UpsertTasks(ctx, []asana.Task{
		login, ja, en,
		task("top", "トップページの案を決める", "doing", "2026-12-25", who(1), tag("tag2", "デザイン")),
		task("phone", "スマートフォンで確かめる", "doing", "2026-12-28", who(0)),
		task("form", "お問い合わせフォームを直す", "todo", "2026-12-25", who(2), tag("tag3", "急ぎ")),
		task("lazy", "画像の遅延読み込み", "todo", "2027-01-08", nil),
		task("404", "404 のページを作る", "todo", "", nil),
	}))
	must(st.SetProjectTaskOrder(ctx, web, []string{"login", "top", "phone", "form", "lazy", "404"}))
	say := func(gid, text string, by int, at time.Time) asana.Story {
		return asana.Story{GID: gid, Type: "comment", ResourceSubtype: "comment_added", Text: text, HTMLText: "<body>" + text + "</body>", CreatedBy: who(by), CreatedAt: at}
	}
	must(st.ReplaceStories(ctx, "login", []asana.Story{
		say("c1", "「送信」だと何が起きるか分からない、という声がありました。", 0, time.Date(2026, 12, 21, 16, 40, 0, 0, time.Local)),
		say("c2", "英語の画面も一緒に直しますか。別のタスクにするなら作っておきます。", 2, time.Date(2026, 12, 22, 14, 20, 0, 0, time.Local)),
	}, boardNow))
	return st
}

// verbsHarness opens Web サイト改修 on login, in the keymap given, w×height.
func verbsHarness(t *testing.T, l i18n.Lang, keymap string, w, height int, d Deps) *harness {
	t.Helper()
	return verbsOn(t, boardStore(t), l, keymap, w, height, d)
}

func verbsOn(t *testing.T, st *store.Store, l i18n.Lang, keymap string, w, height int, d Deps) *harness {
	t.Helper()
	if d.Now == nil {
		d.Now = func() time.Time { return boardNow }
	}
	d.Lang, d.Keymap, d.ConfigFile = l, keymap, "/tmp/asagao/config.toml"
	d = onStore(st, d)
	d.App = d.App.WithDesk(desk.ByTUI, t.TempDir()).WithGitHubScope(app.NewGitHubScope([]string{"acme/1"}, nil, nil))
	testStores.Store(d.App, st)
	h := &harness{t: t, m: New(context.Background(), d)}
	h.send(tea.WindowSizeMsg{Width: w, Height: height})
	h.run(h.m.Init())
	web := "web"
	for _, s := range h.m.scopes {
		if s.project == seeWeb { // (seeing_test.go)
			web = seeWeb
		}
	}
	h.openScopeOf(web)
	h.selectTaskNamed("ログイン画面の文言を直す")
	h.key("k")
	h.selectTaskNamed("ログイン画面の文言を直す")
	return h
}

// ctrl is ctrl and the key r.
func ctrl(r rune) tea.KeyPressMsg { return tea.KeyPressMsg{Code: r, Mod: tea.ModCtrl} }

// boardScreens are the screens of the boards, by the number of the board, and what opens
// each on what openBoard gives.
func boardScreens() map[string]func(h *harness) {
	screens := map[string]func(h *harness){
		"0-keys-notice":     func(h *harness) { h.m.keysWin = true }, // (no board)
		"2-1-list":          func(*harness) {},
		"2-2-add":           func(h *harness) { h.key("a"); h.typeText("英語の画面の文言を直す 明日 @佐藤 #文言") },
		"2-2-add-subtask":   func(h *harness) { h.key("a", "tab"); h.typeText("英語の画面") },
		"2-2-add-local":     func(h *harness) { h.key("a", "tab", "tab"); h.typeText("計測の手順 明日") },
		"2-5-comment":       func(h *harness) { h.key("c"); h.typeText("英語の画面もこのタスクで直します。") },
		"2-5-comment-local": func(h *harness) { h.key("c", "tab"); h.typeText("メモ") },
		"9-2-space":         func(h *harness) { h.key(" ") },
		"9-2-space-task":    func(h *harness) { h.key(" ", "t") },
		"9-2-space-find":    func(h *harness) { h.key(" ", "/"); h.typeText("期日") },
		"9-3-help":          func(h *harness) { h.key("?") },
		"9-3-help-all":      func(h *harness) { h.key("?", "tab") },
		"9-3-help-marks":    func(h *harness) { h.key("?", "tab", "tab") },
		"9-3-settings":      func(h *harness) { h.key(" ", "k") },
		"9-4-list":          func(*harness) {},
		"9-4-sidebar":       func(h *harness) { h.key("esc", "esc") },
		"9-4-detail": func(h *harness) {
			h.key("c")
			h.typeText("直します")
			h.key("enter", "enter")
		},
		"2-4-set":          func(h *harness) { h.key("s") },
		"2-4-set-due":      func(h *harness) { h.key("s", "s") },
		"4-1-marks":        (*harness).markThree,
		"4-2-set":          func(h *harness) { h.markThree(); h.key("s") },
		"4-2-set-due":      func(h *harness) { h.markThree(); h.key("s", "s") },
		"4-3-ask":          func(h *harness) { h.markThree(); h.key("s", "s", "down", "down", "enter") },
		"4-3-ask-done":     func(h *harness) { h.markThree(); h.key("x") },
		"4-3-ask-delete":   func(h *harness) { h.markThree(); h.key("d") },
		"5-1-move":         func(h *harness) { h.openTask("API の移行案"); h.key("m") },
		"5-1-move-asana":   func(h *harness) { h.key("m") },
		"5-1-moving":       func(h *harness) { h.openTask("仕様を確かめる"); h.key("m", "j") },
		"5-1-moving-asana": func(h *harness) { h.key("m", "j") },
		"5-1-moving-board": func(h *harness) { h.key("v", "2", "m", "j") },
		"5-1-section":      func(h *harness) { h.openTask("API の移行案"); h.key("m", "m") },
		"5-2-send": func(h *harness) {
			h.openTask("API の移行案")
			h.key("m", "u")
			h.choose("Web サイト改修")
			h.choose("未着手")
		},
		"5-3-out":          func(h *harness) { h.key("o") },
		"5-3-out-marks":    func(h *harness) { h.markThree(); h.key("o") },
		"8-2-heading":      func(h *harness) { h.key("[") },
		"8-2-heading-m":    func(h *harness) { h.key("[", "m") },
		"8-2-heading-x":    func(h *harness) { h.key("[", "x") },
		"1-1-mytasks":      func(h *harness) { h.openMyTasks() },
		"8-4-github-item":  func(h *harness) { h.openGitHubProject("acme/1"); h.key("s") },
		"8-4-github":       func(h *harness) { h.openGitHubProject("acme/1") },
		"3-1-filter":       (*harness).filterThree,
		"3-1-filtered":     func(h *harness) { h.filterThree(); h.key("esc") },
		"3-1-search":       func(h *harness) { h.key("/"); h.typeText("文言") },
		"3-2-view":         func(h *harness) { h.key("v") },
		"3-3-board":        func(h *harness) { h.key("v", "2") },
		"3-4-timeline":     func(h *harness) { h.key("v", "3") },
		"3-5-calendar":     func(h *harness) { h.key("v", "4") },
		"3-6-fields":       func(h *harness) { h.key("v", "p") },
		"3-6-frame":        func(h *harness) { h.key("v", "s") },
		"3-6-frame-ask":    func(h *harness) { h.key("v", "s", "k", "k", "k", "enter") },
		"3-6-frame-new":    func(h *harness) { h.key("v", "p", "tab", "j", "j", "j", "enter"); h.typeText("文言の確認") },
		"8-1-overview":     func(h *harness) { h.key("h") },
		"8-1-overview-e":   func(h *harness) { h.key("h", "e") },
		"8-1-overview-all": func(h *harness) { h.key("h", " ", "p", "o") },
		"8-3-goals":        func(h *harness) { h.key(" ", "g", "g") },
		"8-3-portfolios":   func(h *harness) { h.key(" ", "g", "g", "tab") },
	}
	maps.Copy(screens, detailBoards)
	maps.Copy(screens, waitingBoards)
	maps.Copy(screens, talkBoards)
	for name, open := range activityBoards {
		screens[name] = func(h *harness) {
			h.openScopeKind(scopeDeskActivity)
			h.m.focus, h.m.status = paneList, ""
			open(h)
		}
	}
	return screens
}

// openBoard opens screen name of boardScreens on the data it was designed with.
func openBoard(t *testing.T, name string, open func(h *harness), l i18n.Lang, w, height int) *harness {
	t.Helper()
	return openBoardIn(t, settings.KeymapVerbs, name, open, l, w, height)
}

// openBoardIn is openBoard in keymap.
func openBoardIn(t *testing.T, keymap, name string, open func(h *harness), l i18n.Lang, w, height int) *harness {
	t.Helper()
	offline := strings.HasPrefix(name, "9-4")
	d := Deps{}
	if !offline {
		d.Remote = connecting(func(context.Context) (app.AsanaPort, error) { return nil, context.Canceled })
	}
	st := boardStore
	if !strings.HasPrefix(name, "2-2") && !strings.HasPrefix(name, "2-5") && !strings.HasPrefix(name, "9") { // (the second stage's)
		st = verbStore
	}
	if strings.HasPrefix(name, "3-") || strings.HasPrefix(name, "8-") && !strings.HasPrefix(name, "8-2") { // (the third stage's)
		files, _ := seeDeps(t)
		d.Views, d.Searches, st = files.Views, files.Searches, seeStore
	}
	if _, ok := detailBoards[name]; ok { // (the fourth stage's)
		st = detailStore
	}
	if _, ok := waitingBoards[name]; ok {
		st, d.Remote, d.Now = waitingStore, boardRemote(), (&clock{at: boardNow}).now
	}
	if _, ok := talkBoards[name]; ok { // (the fifth stage's)
		st = talkStore
		d.Agent, _ = talkAgent(talkAnswer)
	}
	if _, ok := activityBoards[name]; ok {
		st = activityStore
	}
	h := verbsOn(t, st(t), l, keymap, w, height, d)
	h.m.syncState.err, h.m.syncState.last, h.m.status = nil, boardNow, ""
	if offline { // (as the board's: the last sync at 14:20)
		h.m.syncState.last = time.Date(2026, 12, 22, 14, 20, 0, 0, time.Local)
	}
	open(h)
	return h
}

// Every screen of the boards has at most six hints, four on a narrow terminal, and the help
// of the panes tells every direct key that works there.
func TestBoardFootersAndHelp(t *testing.T) {
	t.Parallel()
	gaps := regexp.MustCompile(` {3,}`)
	for name, open := range boardScreens() {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			for w, most := range map[int]int{160: 6, 60: 4} {
				h := openBoard(t, name, open, i18n.Ja, w, 40)
				h.m.status = ""
				footer := strings.TrimSpace(ansi.Strip(h.footer()))
				if n := len(gaps.Split(footer, -1)); n > most {
					t.Errorf("%d: %d hints: %q", w, n, footer)
				}
				if w != 160 || h.m.overlay != overlayNone || h.m.picker != nil || h.m.act != nil || h.m.askWin != nil || h.m.keysWin || h.m.writing() || h.m.bulkAsk != nil {
					continue
				}
				help := strings.Join(strings.Fields(ansi.Strip(strings.Join(h.m.helpHereLines(156), " "))), " ")
				for _, a := range h.m.available() {
					if len(a.shortcut) > 0 && !strings.Contains(" "+help+" ", " "+a.shortcut[0]+" ") {
						t.Errorf("the help does not tell %s (%s)", a.shortcut[0], a.id)
					}
				}
			}
		})
	}
}

// No line of a screen of the boards is wider than the terminal, however narrow it is made.
func TestBoardScreensFitTheTerminal(t *testing.T) {
	t.Parallel()
	screens := boardScreens()
	screens["2-1-link-pull"] = func(h *harness) { h.key(" ", "t", "p") }
	for name, open := range screens {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			h := openBoard(t, name, open, i18n.Ja, 160, 40)
			for _, w := range []int{160, 120, 100, 99, 60, 40, 30} {
				h.send(tea.WindowSizeMsg{Width: w, Height: 40})
				for i, line := range strings.Split(ansi.Strip(h.m.render()), "\n") {
					if n := ansi.StringWidth(line); n > w {
						t.Errorf("%d: line %d is %d wide: %q", w, i, n, line)
						break
					}
				}
			}
		})
	}
}

// On the heading of a section the names of the space window say what they do: the keys a, e
// and d act on the section there, so their names about a task cannot be chosen.
func TestSpaceFindOnHeadingSaysWhatItDoes(t *testing.T) {
	t.Parallel()
	h := openBoard(t, "8-2-heading", boardScreens()["8-2-heading"], i18n.Ja, 160, 40)
	h.key(" ", "/")
	usable := map[string]bool{}
	for _, r := range h.m.moreFound() {
		usable[r.label] = r.act != nil
	}
	for label, want := range map[string]bool{
		tActAddTask.In(i18n.Ja): false, tActDeleteTask.In(i18n.Ja): false, tActDeleteSection.In(i18n.Ja): true,
	} {
		if got, ok := usable[label]; !ok || got != want {
			t.Errorf("%s: %v (there: %v), want %v", label, got, ok, want)
		}
	}
}

// The arrows between the screens of the boards (0-3 and the one of each use): the keys written
// on them, from the first screen, and a text that only the screen they lead to shows.
func TestBoardArrows(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		from string
		keys []string
		want string
	}{
		{"1-1-waiting", []string{"!"}, "AI が待っている"},
		{"2-1-list", []string{"enter"}, "tab 次のタブ"},
		{"2-1-list", []string{"a"}, "╭ 足す ─"},
		{"2-1-list", []string{"s"}, "項目を変える"},
		{"2-1-list", []string{"enter", "c"}, "╭ コメント ─"},
		{"2-1-list", []string{"?"}, "この画面"},
		{"2-1-list", []string{" "}, "名前で探す"},
		{"2-1-list", []string{"o"}, "外で開く"},
		{"3-2-view", []string{"2"}, "ボード"},
		{"3-3-board", []string{"v", "v"}, "タイムライン"},
		{"3-4-timeline", []string{"v", "v"}, "カレンダー"},
		{"3-2-view", []string{"p"}, "ビュー"},
		{"2-1-list", []string{"f"}, "絞る"},
		{"4-1-marks", []string{"s", "s", "down", "down", "enter"}, "3 件"},
		{"5-1-move", []string{"m"}, "セクション"},
		{"5-1-move", []string{"u"}, "Asana に上げる"},
		{"6-1-approvals", []string{"e"}, "送る値"},
		{"6-1-approvals", []string{"shift+tab"}, "未送信"},
		{"7-1-ask", []string{"enter"}, "エージェントとの会話"},
		{"7-2-talk", []string{"tab"}, "最後の質問"},
		{"8-1-overview", []string{"enter"}, "Web サイト改修"},
		{"8-1-overview", []string{" ", "g", "g"}, "ゴール"},
		{"9-2-space", []string{"g", "l"}, "ローカルの動き"},
	} {
		h := openBoard(t, c.from, boardScreens()[c.from], i18n.Ja, 160, 40)
		before := ansi.Strip(h.m.render())
		h.key(c.keys...)
		if s := ansi.Strip(h.m.render()); s == before || !strings.Contains(s, c.want) {
			t.Errorf("%s then %v: no %q (changed: %v)\n%s", c.from, c.keys, c.want, s != before, s)
		}
	}
}

// The tables of a very narrow terminal keep the columns that matter most.
func TestNarrowTables(t *testing.T) {
	t.Parallel()
	for name, want := range map[string]string{"6-2-table-edits": "送る値", "7-5-chats": "最後の質問"} {
		h := openBoard(t, name, boardScreens()[name], i18n.Ja, 160, 40)
		h.send(tea.WindowSizeMsg{Width: 38, Height: 24})
		if s := ansi.Strip(h.m.render()); !strings.Contains(s, want) {
			t.Errorf("%s lacks %s:\n%s", name, want, s)
		}
	}
}

// TestDumpBoardScreens writes the screens of the boards to the directory
// ASAGAO_DUMP_SCREENS, to compare them with the designs by eye. Skipped without it.
func TestDumpBoardScreens(t *testing.T) {
	dir := os.Getenv("ASAGAO_DUMP_SCREENS")
	if dir == "" {
		t.Skip("ASAGAO_DUMP_SCREENS is not set")
	}
	for lang, l := range map[string]i18n.Lang{"ja": i18n.Ja, "en": i18n.En} {
		for _, size := range [][2]int{{160, 40}, {90, 30}, {60, 24}} {
			for name, open := range boardScreens() {
				if only := os.Getenv("ASAGAO_DUMP_ONLY"); only != "" && !strings.HasPrefix(name, only) {
					continue
				}
				h := openBoard(t, name, open, l, size[0], size[1])
				file := name + "-" + lang + "-" + strconv.Itoa(size[0])
				for ext, s := range map[string]string{".txt": ansi.Strip(h.m.render()), ".ansi": h.m.render()} {
					if err := os.WriteFile(filepath.Join(dir, file+ext), []byte(s+"\n"), 0o600); err != nil {
						t.Fatal(err)
					}
				}
			}
		}
	}
}
