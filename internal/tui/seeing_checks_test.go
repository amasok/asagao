package tui

import (
	"context"
	"fmt"
	"net/http"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/amasok/asagao/internal/asana"
	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/settings"
	"github.com/amasok/asagao/internal/sync"
	"github.com/amasok/asagao/internal/testsupport/fakeasana"
)

// listedGIDs are the tasks of the list, in its order.
func (h *harness) listedGIDs() []string {
	var out []string
	for _, r := range h.m.list.all {
		if r.task != nil {
			out = append(out, r.task.GID)
		}
	}
	return out
}

// settle lets the time pass in which a question just opened is not answered.
func (h *harness) settle() {
	h.m.confirmAt = h.m.confirmAt.Add(-time.Second)
	h.m.proposals.settledAt = h.m.proposals.settledAt.Add(-time.Second)
}

// seeHead is the header's text.
func (h *harness) seeHead() string { return strings.SplitN(h.screen(), "\n", 2)[0] }

// The window of f lists what the choosers of classic do, for every kind narrowed by together.
func TestFilterWindowAsTheChoosers(t *testing.T) {
	t.Parallel()
	v, _, _ := seeOn(t, i18n.Ja, 160, 50)
	d, _ := seeDeps(t)
	c := verbsOn(t, seeStore(t), i18n.Ja, settings.KeymapClassic, 160, 50, d)
	all := len(v.listedGIDs())
	seen := map[string]bool{}
	for n := range 1 << 5 {
		status, who, tag, field, place := n&1 != 0, n&2 != 0, n&4 != 0, n&8 != 0, n&16 != 0
		v.key("f", "f")
		c.run(c.m.chooseFilter(filterValueStatus + fmt.Sprint(int(filterOpen))))
		c.run(c.m.chooseFilter(filterValueWhere + whereAll.name()))
		c.m.clearNarrowing()
		c.run(c.m.loadTasks())
		v.key("f")
		if status {
			for range int(filterAll) { // (enter: the next of them)
				v.chooseRow("未完了")
			}
			c.run(c.m.chooseFilter(filterValueStatus + fmt.Sprint(int(filterAll))))
		}
		if who {
			v.chooseRow("自分")
			v.chooseRow("山田 太郎")
			c.run(c.m.openAssigneeFilterPicker())
			c.choose("[ ] 自分")
			c.choose("[ ] 山田 太郎")
			c.key("esc")
		}
		if tag {
			v.chooseRow("#文言")
			v.chooseRow("#デザイン")
			c.run(c.m.openTagPicker())
			c.choose("[ ] #文言")
			c.choose("[ ] #デザイン")
			c.key("esc")
		}
		if field {
			v.chooseRow("項目")
			v.choose("優先度")
			v.choose("[ ] 優先度: 高")
			v.key("esc", "esc")
			c.run(c.m.openFieldFilterPicker())
			c.choose("[ ] 優先度: 高")
			c.key("esc")
		}
		if place {
			v.chooseRow("置き場所")
			v.chooseRow("置き場所")
			c.run(c.m.chooseFilter(filterValueWhere + whereAsana.name()))
		}
		got, want := v.listedGIDs(), c.listedGIDs()
		if !slices.Equal(got, want) {
			t.Fatalf("%05b: the window lists %v, the choosers %v", n, got, want)
		}
		seen[strings.Join(got, ",")] = true
		if n == 0 && len(got) != all {
			t.Fatalf("nothing narrowed: %d of %d", len(got), all)
		}
		if v.m.act == nil {
			t.Fatalf("%05b: the window closed", n)
		}
		v.key("esc")
	}
	if len(seen) < 5 {
		t.Fatalf("the choices make only %d lists", len(seen))
	}
}

// f f takes everything off but the words searched for, and says so when there is nothing.
func TestFilterWindowClears(t *testing.T) {
	t.Parallel()
	h, _, _ := seeOn(t, i18n.Ja, 160, 50)
	all := h.listedGIDs()
	h.key("f", "f")
	if h.m.act != nil || h.m.status != tSeeNothing.In(i18n.Ja) {
		t.Fatalf("nothing to take off: status %q, window %v", h.m.status, h.m.act != nil)
	}
	h.filterThree()
	h.chooseRow("タグ") // いずれか → すべて
	if !h.m.list.tagsAll {
		t.Fatal("the heading of the tags does not switch how they match")
	}
	h.key("f")
	n := &h.m.list
	if h.m.act != nil || n.tagsAll || len(n.tagFilters)+len(n.assigneeFilters)+len(n.fieldFilters) != 0 || n.filter != filterOpen || !slices.Equal(h.listedGIDs(), all) {
		t.Fatalf("left: %+v, listed %v", n.tagFilters, h.listedGIDs())
	}
	// a saved search too
	h.key("f")
	h.chooseRow("保存した検索")
	h.choose("急ぎの未割り当て")
	if h.m.list.saved == nil {
		t.Fatal("the saved search is not shown")
	}
	if h.m.act == nil {
		h.key("f")
	}
	h.key("f")
	if h.m.list.saved != nil || !slices.Equal(h.listedGIDs(), all) {
		t.Fatalf("the saved search stays: %v", h.listedGIDs())
	}
	// the words stay
	h.key("/")
	h.typeText("文言")
	h.key("enter", "f")
	h.chooseRow("自分")
	h.key("f")
	if h.m.search.query != "文言" || len(h.m.list.assigneeFilters) != 0 {
		t.Fatalf("query %q, people %v", h.m.search.query, h.m.list.assigneeFilters)
	}
}

// Narrowing keeps the cursor on a task: the detail beside the list stays (board 3-1).
func TestFilterKeepsATask(t *testing.T) {
	t.Parallel()
	h, _, _ := seeOn(t, i18n.Ja, 160, 50)
	h.filterThree()
	if h.selected() != "login" {
		t.Fatalf("on %q", h.selected())
	}
	h.key("esc")
	if s := h.seeHead(); !strings.Contains(s, "未完了   #急ぎ | #文言    @自分") || strings.Contains(s, "[未完了]") {
		t.Fatalf("header %q", s)
	}
}

// / in the window finds a tag that is not among the five listed.
func TestFilterWindowFindsHidden(t *testing.T) {
	t.Parallel()
	d, _ := seeDeps(t)
	st := seeStore(t)
	var tags []asana.Tag
	for i := range 12 {
		tags = append(tags, asana.Tag{GID: fmt.Sprint(7000 + i), Name: fmt.Sprintf("札%02d", i)})
	}
	if err := st.UpsertTags(context.Background(), tags); err != nil {
		t.Fatal(err)
	}
	h := verbsOn(t, st, i18n.Ja, settings.KeymapVerbs, 160, 50, d)
	h.key("f")
	if strings.Contains(h.screen(), "札11") || !strings.Contains(h.screen(), "ほか 12 …") {
		t.Fatalf("not hidden:\n%s", h.screen())
	}
	h.key("/")
	h.typeText("札11")
	h.key("enter")
	if len(h.m.list.tagFilters) == 0 {
		h.key("enter")
	}
	if len(h.m.list.tagFilters) != 1 || h.m.list.tagFilters[0].gid != "7011" {
		t.Fatalf("chosen %v\n%s", h.m.list.tagFilters, h.screen())
	}
}

// The actions of the old choosers, given a key of one's own, open the window on their row.
func TestOldFilterActionsOpenTheWindow(t *testing.T) {
	t.Parallel()
	st := seeStore(t)
	for id, at := range map[string]string{"filter": seeStatus, "assignee_filter": seePeople, "tag_filter": seeTags, "field_filter": seeFields, "saved_search": seeSaved} {
		d, _ := seeDeps(t)
		d.KeyBindings = map[string][]string{id: {"F"}}
		h := verbsOn(t, st, i18n.Ja, settings.KeymapVerbs, 160, 50, d)
		h.key("F")
		if h.m.act == nil || h.m.act.filter == nil || !strings.HasPrefix(h.m.actRowID(), at) {
			t.Errorf("%s: status %q\n%s", id, h.m.status, h.screen())
		}
	}
}

// v opens in a project with views (its rows were counted by drawing them, without end), v v
// goes on to the next layout, a digit chooses one, and the title of the month is written.
func TestShowWindow(t *testing.T) {
	t.Parallel()
	h, _, _ := seeOn(t, i18n.Ja, 160, 40)
	h.key("v")
	for _, want := range []string{"見せ方", "1 担当者別", "2 期限切れボード", "3 急ぎのカレンダー", "外からも 1〜9", "期日・担当・タグ・優先度"} {
		if !strings.Contains(h.screen(), want) {
			t.Fatalf("no %q:\n%s", want, h.screen())
		}
	}
	h.key("v")
	if h.m.act != nil || !h.m.boardActive() {
		t.Fatal("v v is not the board")
	}
	for _, want := range []string{"今日 · 佐藤 花子", "27/1/8 · 未割り当て", "期日なし", "m 移す   s 変える"} {
		if !strings.Contains(h.screen(), want) {
			t.Errorf("the board has no %q:\n%s", want, h.screen())
		}
	}
	h.key("v", "3")
	if s := h.screen(); !strings.Contains(s, "帯のないもの 1 件 (期日なし)") || !strings.Contains(s, "[ ] 前後の期間") {
		t.Errorf("the timeline:\n%s", s)
	}
	h.key("v", "4")
	if s := h.seeHead(); !strings.Contains(s, "カレンダー ・ 2026 年 12 月") {
		t.Errorf("header %q", s)
	}
	ls := strings.Split(h.screen(), "\n")
	if a, b := strings.Index(ls[1], "月"), strings.Index(ls[1], "日 "); a < 0 || b < a { // (Monday first)
		t.Errorf("the week starts %q", ls[1])
	}
	h.key("]")
	if s := h.seeHead(); !strings.Contains(s, "2027 年 1 月") {
		t.Errorf("] : header %q", s)
	}
}

// v z shows the list alone and the header says how to go back.
func TestShowListOnly(t *testing.T) {
	t.Parallel()
	h, _, _ := seeOn(t, i18n.Ja, 160, 40)
	h.key("v", "z")
	if s := h.seeHead(); !strings.Contains(s, "一覧だけ") || !strings.Contains(s, "で戻る") {
		t.Fatalf("header %q", s)
	}
	h.key("esc")
	if h.m.listZoomed() {
		t.Fatal("esc does not go back")
	}
}

// The boxes of what is done are ✓ on the calendar, which shows all of them.
func TestCalendarMarksDone(t *testing.T) {
	t.Parallel()
	h, _, _ := seeOn(t, i18n.Ja, 160, 40)
	h.m.list.filter = filterAll
	h.key("v", "4")
	for _, want := range []string{"✓ 見積もり", "✓ 設計を書く", "◆ 初回リリース"} {
		if !strings.Contains(h.screen(), want) {
			t.Errorf("no %q:\n%s", want, h.screen())
		}
	}
}

// What GitHub cannot show is not chosen: 3 and 4 say why, and the layout stays.
func TestShowOnGitHub(t *testing.T) {
	t.Parallel()
	d, _ := seeDeps(t)
	h := verbsOn(t, seeStore(t), i18n.Ja, settings.KeymapVerbs, 160, 40, d)
	h.openGitHubProject("acme/1")
	if !h.m.inGitHubProject() {
		t.Fatalf("in %q", h.m.currentProject())
	}
	if s := h.footer(); !strings.Contains(s, "o GitHub で開く") || strings.Contains(s, "a 足す") {
		t.Errorf("footer %q", s)
	}
	was := h.m.shownMode()
	for _, k := range []string{"3", "4"} {
		h.key("v", k)
		if h.m.shownMode() != was || h.m.status == "" {
			t.Errorf("v %s: mode %v, status %q", k, h.m.shownMode(), h.m.status)
		}
		h.key("esc")
		if h.m.act != nil {
			h.key("esc")
		}
		h.openGitHubProject("acme/1")
	}
}

// The frame of the views: y alone overwrites; a name taken, too long or empty changes
// nothing; a view renamed keeps its place and what it holds.
func TestViewFrame(t *testing.T) {
	t.Parallel()
	h, _, file := seeOn(t, i18n.Ja, 160, 40)
	names := func() []string {
		t.Helper()
		vs, err := file.LoadViews()
		if err != nil {
			t.Fatal(err)
		}
		var out []string
		for _, v := range vs {
			out = append(out, v.Name+"/"+v.Mode)
		}
		return out
	}
	was := names()
	same := func(what string) {
		t.Helper()
		if got := names(); !slices.Equal(got, was) {
			t.Fatalf("%s: %q, was %q", what, got, was)
		}
	}
	h.key("v", "s")
	f := h.m.act.show.frame
	if f == nil {
		t.Fatalf("no frame:\n%s", h.screen())
	}
	f.cursor = 1
	for _, no := range []string{"n", "esc", "q", "enter"} {
		h.key("enter")
		if f.asking != "期限切れボード" {
			t.Fatalf("not asked: %q", f.asking)
		}
		h.key(no)
		same("asked, then " + no)
		f.asking = ""
	}
	// a name that is taken
	h.key("e")
	h.send(ctrl('u'))
	h.typeText("担当者別")
	h.key("enter")
	same("a name taken")
	if f.name != "担当者別" || !f.naming || h.m.status == "" {
		t.Fatalf("the name typed is lost: %+v, status %q", f, h.m.status)
	}
	// 41 characters: the last is not taken
	h.send(ctrl('u'))
	h.typeText(strings.Repeat("あ", 41))
	if n := len([]rune(f.name)); n != 40 {
		t.Fatalf("%d characters", n)
	}
	h.send(ctrl('u'))
	h.key("enter")
	same("an empty name")
	h.typeText("遅れ")
	h.key("enter")
	was[1] = "遅れ/board"
	same("renamed")
	if h.m.act == nil || h.m.act.show.frame == nil {
		t.Fatal("the frame closed")
	}
	h.key("enter", "y") // (pressed at once: it is not read yet, 0.4 s)
	same("y pressed at once")
	h.settle()
	h.key("esc", "enter", "y") // (asked again: the time starts again)
	same("y pressed at once, asked again")
	h.settle()
	h.key("y") // (a list by section over the board)
	was[1] = "遅れ/"
	if got := names(); got[1] == "遅れ/board" || !strings.HasPrefix(got[1], "遅れ/") || got[0] != was[0] || got[2] != was[2] {
		t.Fatalf("overwritten: %q", got)
	}
}

// A views.toml that cannot be read is left as it is, and the window says why.
func TestViewFrameUnreadable(t *testing.T) {
	t.Parallel()
	h, _, file := seeOn(t, i18n.Ja, 160, 40)
	h.key("v", "s")
	h.m.act.show.frame.cursor = 1
	h.key("e")
	h.send(ctrl('u'))
	h.typeText("遅れ")
	broken := []byte("views = [ これは読めない")
	if err := os.WriteFile(file.Path, broken, 0o600); err != nil {
		t.Fatal(err)
	}
	h.key("enter")
	if got, err := os.ReadFile(file.Path); err != nil || string(got) != string(broken) {
		t.Fatalf("written: %q, %v", got, err)
	}
	if h.m.status == "" {
		t.Fatal("not said")
	}
	h.key("q", "q")
	h.m.act = nil
	h.key("v")
	if strings.Contains(h.screen(), "2 期限切れボード") {
		t.Fatalf("the views are offered:\n%s", h.screen())
	}
}

// holding j in the sidebar asks Asana about the project it stops on only.
func TestOverviewAsksOnce(t *testing.T) {
	t.Parallel()
	h, st, _ := seeOn(t, i18n.Ja, 160, 50)
	var ps []asana.Project
	for i := range 12 {
		ps = append(ps, asana.Project{GID: fmt.Sprint(5000 + i), Name: fmt.Sprintf("山 %02d", i), Members: []asana.Ref{{GID: "sato"}}})
	}
	if err := st.UpsertProjects(context.Background(), "w1", ps, "sato"); err != nil {
		t.Fatal(err)
	}
	h.run(h.m.loadScopes())
	srv := fakeasana.New(t)
	srv.NotFound()
	srv.Me("sato", "佐藤 花子")
	srv.Data("/status_updates", `[]`)
	srv.Data("/tasks", `[]`)
	srv.DataFunc("GET /projects/{gid}", func(r *http.Request) string {
		return fmt.Sprintf(`{"gid":%q,"name":"山","members":[{"gid":"sato"}]}`, r.PathValue("gid"))
	})
	srv.Data("GET /projects/{gid}/task_counts", `{"num_tasks":3,"num_completed_tasks":1}`)
	srv.Data("GET /projects/{gid}/sections", `[]`)
	srv.Data("GET /projects/{gid}/custom_field_settings", `[]`)
	api := asana.NewClient(srv.Client())
	api.BaseURL, api.MaxRetries = srv.URL, 0
	goOnline(h.m, &sync.Syncer{API: api, Store: st, Cfg: sync.Config{CompletedDays: 14, LazyProjects: true}})
	at := func(gid string) int {
		return slices.IndexFunc(h.m.scopes, func(s scope) bool { return s.project == gid })
	}
	h.key("h")
	h.m.scopeCursor = at("5000") - 1
	before := len(srv.Paths()) // (h rested on Web サイト改修)
	var cmds []tea.Cmd
	for range 11 { // (held: nothing it waits for comes between)
		_, cmd := h.m.Update(tea.KeyPressMsg{Code: 'j', Text: "j"})
		cmds = append(cmds, cmd)
	}
	last := h.m.currentProject()
	if last != h.m.scopes[at("5000")+10].project {
		t.Fatalf("on %q", last)
	}
	for _, cmd := range cmds {
		h.run(cmd)
	}
	asked := map[string]int{}
	for _, p := range srv.Paths()[before:] {
		if strings.HasSuffix(p, "/task_counts") {
			asked[strings.TrimSuffix(strings.TrimPrefix(p, "GET /projects/"), "/task_counts")]++
		}
	}
	if len(asked) != 1 || asked[last] != 1 {
		t.Fatalf("asked about %v, on %s", asked, last)
	}
}

// Offline the overview is what the cache has, and says so.
func TestOverviewOffline(t *testing.T) {
	t.Parallel()
	h, _, _ := seeOn(t, i18n.Ja, 160, 50)
	h.key("h")
	s := h.screen()
	for _, want := range []string{"概要", "オーナー 山田 太郎", "2 / 12 完了", "注意が必要", "トップページの案が 1 週間遅れています", "ブリーフ", "確認中"} {
		if !strings.Contains(s, want) {
			t.Errorf("no %q:\n%s", want, s)
		}
	}
	h.key("l")
	if h.m.overviewPaneShown() || !strings.Contains(h.screen(), "リスト ・ 手の並び順") {
		t.Errorf("l does not go to the list:\n%s", h.screen())
	}
}

// o opens the page of a goal, a portfolio and a project, made of a gid of digits only.
func TestGoalPages(t *testing.T) {
	t.Parallel()
	var opened []string
	d, _ := seeDeps(t)
	d.OpenURL = func(u string) error { opened = append(opened, u); return nil }
	h := verbsOn(t, seeStore(t), i18n.Ja, settings.KeymapVerbs, 160, 40, d)
	h.key(" ", "g", "g")
	if !h.m.showing(overlayGoals) {
		t.Fatalf("no goals:\n%s", h.screen())
	}
	for _, want := range []string{"[ゴール 4]", "└ ログインの失敗を半分に", "注意  35%", "遅れ  20%"} {
		if !strings.Contains(h.screen(), want) {
			t.Errorf("no %q:\n%s", want, h.screen())
		}
	}
	h.key("o", "tab")
	if s := h.screen(); !strings.Contains(s, "[ポートフォリオ 1]") || !strings.Contains(s, "注意が必要") {
		t.Errorf("the portfolios:\n%s", s)
	}
	h.key("o")
	if len(opened) != 2 || opened[0] != "https://app.asana.com/0/goal/9001" || !strings.HasPrefix(opened[1], "https://app.asana.com/0/") {
		t.Fatalf("opened %q", opened)
	}
	for _, bad := range []string{"", "9001/../../x", "9001?x=1", "desk:0011223344556677", "a\x1b[31m", "https://evil.example/"} {
		if u := goalURL(bad); u != "" {
			t.Errorf("goalURL(%q) = %q", bad, u)
		}
	}
}

// tab while typing the words searches Asana too: offline it says so and keeps the words.
func TestSearchTab(t *testing.T) {
	t.Parallel()
	h, _, _ := seeOn(t, i18n.Ja, 160, 40)
	h.key("/")
	h.typeText("文言")
	if !strings.Contains(h.footer(), "tab") {
		t.Errorf("footer %q", h.footer())
	}
	h.key("tab")
	if h.m.search.query != "文言" || h.m.status == "" {
		t.Errorf("query %q, status %q", h.m.search.query, h.m.status)
	}
}
