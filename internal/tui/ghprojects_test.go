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
	ghmodel "github.com/amasok/asagao/internal/github/model"
	"github.com/amasok/asagao/internal/readmodel"
	"github.com/amasok/asagao/internal/store"
)

// GitHub's Projects in the TUI (Issue #105, design 6 章): listed last in the sidebar, their
// items in a list and a board grouped by Status, an item's detail, and nothing changed by
// any key.

// osc52 is a control sequence that would write the clipboard: never drawn.
const osc52 = "\x1b]52;c;aGk=\x07"

// githubSeed is fixtureStore with a GitHub login and, kept, Project amasok/1 (Status,
// Iteration and Estimate fields; an issue, a pull request, a draft, a closed issue, one item
// hidden) and amasok/9, not fetched for the token's scope.
func githubSeed(t *testing.T) (*store.Store, int64) {
	t.Helper()
	return githubSeedWith(t, false)
}

// githubSeedWith is githubSeed, amasok/1 one the viewer may change when writable (#106).
func githubSeedWith(t *testing.T, writable bool) (*store.Store, int64) {
	t.Helper()
	ctx := context.Background()
	st := fixtureStore(t)
	gen, err := st.LoginGitHub(ctx)
	if err != nil {
		t.Fatal(err)
	}
	status := ghmodel.ProjectField{ID: "F_S", Name: "Status", Type: ghmodel.FieldSingleSelect, Options: []ghmodel.FieldOption{
		{ID: "O_T", Name: "Todo", Color: "GREEN"}, {ID: "O_P", Name: "In Progress", Color: "YELLOW"}, {ID: "O_D", Name: "Done", Color: "PURPLE"}}}
	iter := ghmodel.ProjectField{ID: "F_I", Name: "Iteration", Type: ghmodel.FieldIteration, Iterations: []ghmodel.Iteration{
		{ID: "IT_2", Title: "Iteration 2", Start: "2026-11-15", Days: 14}, {ID: "IT_1", Title: "Iteration 1", Start: "2026-11-01", Days: 14}}}
	est := ghmodel.ProjectField{ID: "F_E", Name: "見積もり", Type: ghmodel.FieldNumber}
	three := 3.0
	p := &ghmodel.Project{Spec: "amasok/1", ID: "PVT_1", Owner: "amasok", OwnerKind: ghmodel.OwnerUser, Number: 1,
		Title: "asagao", UpdatedAt: testNow, Fields: []ghmodel.ProjectField{status, iter, est}, CanUpdate: writable}
	items := []ghmodel.ProjectItem{
		{ID: "PVTI_1", Type: ghmodel.ItemIssue, ContentID: "I_1", Repo: "amasok/asagao", Number: 142, Title: "Projects を読む" + osc52,
			State: "open", Author: "amasok", AuthorAssociation: "OWNER", Assignees: []string{"me", "bob", "carol"},
			Labels: []ghmodel.Label{{Name: "enhancement" + osc52}, {Name: "tui"}, {Name: "third"}},
			Values: map[string]ghmodel.FieldValue{"F_S": {Option: "O_T"}, "F_I": {Iteration: "IT_2"}, "F_E": {Number: &three}}, UpdatedAt: testNow},
		{ID: "PVTI_2", Type: ghmodel.ItemPull, ContentID: "PR_7", Repo: "other/lib", Number: 7, Title: "外の PR",
			State: "open", Author: "mallory", AuthorAssociation: "OWNER",
			Values: map[string]ghmodel.FieldValue{"F_S": {Option: "O_P"}, "F_I": {Iteration: "IT_1"}}, UpdatedAt: testNow},
		{ID: "PVTI_3", Type: ghmodel.ItemDraft, ContentID: "DI_3", Title: "設計を書く", Author: "me",
			Values: map[string]ghmodel.FieldValue{"F_S": {Option: "O_T"}}, UpdatedAt: testNow},
		{ID: "PVTI_4", Type: ghmodel.ItemIssue, ContentID: "I_4", Repo: "amasok/web", Number: 8, Title: "README を書く",
			State: "open", Author: "amasok", AuthorAssociation: "OWNER", UpdatedAt: testNow},
		{ID: "PVTI_5", Type: ghmodel.ItemIssue, ContentID: "I_5", Repo: "amasok/asagao", Number: 1, Title: "閉じた Issue",
			State: "closed", Author: "amasok", AuthorAssociation: "OWNER", Values: map[string]ghmodel.FieldValue{"F_S": {Option: "O_D"}}, UpdatedAt: testNow},
	}
	w := readmodel.GitHubProjectWrite{Spec: "amasok/1", Project: p, Round: true, Pass: "p", PassMark: "m", NewPass: true, Complete: true, Hidden: 2}
	for i, it := range items {
		w.Items = append(w.Items, readmodel.GitHubItemWrite{Item: it, Position: i})
	}
	state := map[string]string{"viewer_login": "me", "viewer_id": "U_me", "fetched_at": testNow.UTC().Format(time.RFC3339)}
	if _, err := st.SaveGitHub(ctx, gen, readmodel.GitHubSave{State: state, Projects: &readmodel.GitHubProjectsSave{
		Specs:    []string{"amasok/1", "amasok/9"},
		Projects: []readmodel.GitHubProjectWrite{w, {Spec: "amasok/9", Missing: ghmodel.MissingScope}}}}, testNow); err != nil {
		t.Fatal(err)
	}
	return st, gen
}

func windowSize(w, h int) tea.WindowSizeMsg { return tea.WindowSizeMsg{Width: w, Height: h} }

// newGitHubHarness is newHarness over githubSeed with both Projects in the settings.
func newGitHubHarness(t *testing.T, w, hgt int) (*harness, *store.Store, int64) {
	t.Helper()
	return newGitHubHarnessWith(t, w, hgt, false)
}

// newGitHubHarnessWith is newGitHubHarness over githubSeedWith(writable).
func newGitHubHarnessWith(t *testing.T, w, hgt int, writable bool) (*harness, *store.Store, int64) {
	t.Helper()
	st, gen := githubSeedWith(t, writable)
	d := onStore(st, Deps{Now: func() time.Time { return testNow }})
	d.App = d.App.WithGitHubScope(app.NewGitHubScope([]string{"amasok/1", "amasok/9"}, nil, nil))
	testStores.Store(d.App, st)
	m := New(context.Background(), d)
	h := &harness{t: t, m: m}
	h.send(windowSize(w, hgt))
	h.run(m.Init())
	return h, st, gen
}

// openGitHubProject selects the GitHub Project spec in the sidebar and focuses the list.
func (h *harness) openGitHubProject(spec string) {
	h.t.Helper()
	for i, s := range h.m.scopes {
		if githubSpec(s) == spec {
			h.run(h.m.moveScope(i - h.m.scopeCursor))
			h.m.focus = paneList
			return
		}
	}
	h.t.Fatalf("no scope of %s in %v", spec, h.m.scopes)
}

func TestGitHubProjectsInSidebar(t *testing.T) {
	h, _, _ := newGitHubHarness(t, 160, 40)
	n := len(h.m.scopes)
	if n < 2 || githubSpec(h.m.scopes[n-2]) != "amasok/1" || githubSpec(h.m.scopes[n-1]) != "amasok/9" {
		t.Fatalf("GitHub's Projects are not last, in the settings' order: %+v", h.m.scopes)
	}
	s := ansi.Strip(strings.Join(h.m.sidebarLines(40, 100), "\n"))
	for _, want := range []string{markGitHub + " GitHub", markGitHub + " amasok/1 asagao", markGitHub + " amasok/9", "権限がありません"} {
		if !strings.Contains(s, want) {
			t.Errorf("the sidebar lacks %q:\n%s", want, s)
		}
	}
	if strings.Index(s, "新居プロジェクト") > strings.Index(s, markGitHub+" GitHub") {
		t.Errorf("GitHub's heading is above Asana's projects:\n%s", s)
	}
	if g := h.m.scopes[n-2]; g.open != 4 {
		t.Errorf("amasok/1's open items = %d, want 4", g.open)
	}
}

// Without a Project in the settings the sidebar is as it was.
func TestNoGitHubProjectsSidebarUnchanged(t *testing.T) {
	h := newHarness(t, 160, 40)
	for _, s := range h.m.scopes {
		if s.gh != nil {
			t.Fatalf("a GitHub scope without a Project in the settings: %+v", s)
		}
	}
	if s := h.screen(); strings.Contains(s, markGitHub) {
		t.Errorf("the sidebar shows %s:\n%s", markGitHub, s)
	}
	// Kept, but no longer in the settings: not shown either.
	st, _ := githubSeed(t)
	d := onStore(st, Deps{Now: func() time.Time { return testNow }})
	m := New(context.Background(), d)
	h2 := &harness{t: t, m: m}
	h2.send(windowSize(160, 40))
	h2.run(m.Init())
	if s := h2.screen(); strings.Contains(s, markGitHub) {
		t.Errorf("a Project kept but not in the settings is shown:\n%s", s)
	}
}

func TestGitHubProjectListByStatus(t *testing.T) {
	h, _, _ := newGitHubHarness(t, 180, 40)
	h.openGitHubProject("amasok/1")
	if got, want := h.headers(), []string{"Todo", "In Progress", "Done", "未設定"}; !slices.Equal(got, want) {
		t.Errorf("groups = %v, want %v (the options in order, 未設定 last)", got, want)
	}
	raw := strings.Join(h.m.listLines(300, 40), "\n")
	s := ansi.Strip(raw)
	// (#271: the assignees and the labels are columns; the iteration, not one, stays)
	for _, want := range []string{"☐ Projects を読む", "asagao#142 · me bob carol · enhancement", "☐ 外の PR",
		"PR lib#7 · 外 · 未割り当て", "下書き · 未割り当て", "web#8 · 未割り当て", "見る権利の無い Item 2 件"} {
		if !strings.Contains(norm(s), want) {
			t.Errorf("the list lacks %q:\n%s", want, s)
		}
	}
	if !strings.Contains(h.screen(), "Status で分ける") {
		t.Errorf("the title does not say the grouping:\n%s", h.screen())
	}
	if strings.Contains(s, "third") {
		t.Errorf("a third label is drawn:\n%s", s)
	}
	if r := h.m.render(); strings.Contains(r, "\x1b]") || strings.Contains(r, "\x07") {
		t.Errorf("a control sequence is drawn")
	}
	h.chooseFilter(filterCompleted)
	if !slices.Contains(h.visibleGIDs(), "gh:PVTI_5") || len(h.visibleGIDs()) != 1 {
		t.Errorf("completed filter lists %v, want the closed issue only", h.visibleGIDs())
	}
}

func TestGitHubProjectGroupByIterationAndNone(t *testing.T) {
	h, st, _ := newGitHubHarness(t, 180, 40)
	h.openGitHubProject("amasok/1")
	h.key("v", "g")
	if h.m.picker == nil {
		t.Fatalf("no chooser for | (%s)", h.m.status)
	}
	var labels []string
	for _, it := range h.m.picker.items {
		labels = append(labels, it.label)
	}
	if want := []string{"フィールド: Status", "フィールド: Iteration", tGitHubNoGrouping.In(h.m.lang)}; !slices.Equal(labels, want) {
		t.Fatalf("chooser = %v, want %v (no section, assignee or number field)", labels, want)
	}
	h.m.picker.cursor = 1
	h.key("enter")
	if got, want := h.headers(), []string{"Iteration 1", "Iteration 2", "未設定"}; !slices.Equal(got, want) {
		t.Errorf("by iteration = %v, want %v (by start)", got, want)
	}
	if raw, _ := st.GroupBy(context.Background(), "gh:PVT_1"); raw != "ghfield:F_I" {
		t.Errorf("kept grouping = %q", raw)
	}
	h.key("v", "g")
	h.m.picker.cursor = 2
	h.key("enter")
	if got := h.headers(); len(got) != 0 {
		t.Errorf("not grouped, still headers %v", got)
	}
	if n := len(h.visibleGIDs()); n != 4 {
		t.Errorf("not grouped: %d items, want 4", n)
	}
}

// Every key that would change something but c (ghcomment_test.go) says GitHub is only read
// and changes nothing: neither Asana's outbox nor the local-only data.
func TestGitHubKeysChangeNothing(t *testing.T) {
	h, st, _ := newGitHubHarness(t, 180, 40)
	ctx := context.Background()
	rev, err := h.m.deps.App.Query().DeskRev(ctx)
	if err != nil {
		t.Fatal(err)
	}
	h.openGitHubProject("amasok/1")
	writes := []string{"x", "e", "a", "d", "@", "V", "K", "J", "*", "s s", "s a", "s t", "s x", "s 1", "m m", "m p", "m o", "m j", "m u", "m g", "m l"}
	menu := []string{"duplicate", "due", "tags", "edit_fields", "like", "followers", "set_parent", "delete_task", "attach", "time",
		"new_section", "section_up", "section_down", "delete_section", "rename_section", "task_from_template", "duplicate_project", "overview",
		"statuses", "write_status", "project_fields", "members", "archive", "link_pull", "mark_group"}
	try := func(where string) {
		for _, k := range writes {
			h.key(strings.Fields(k)...)
			if h.m.picker != nil || h.m.prompt.mode != promptNone || h.m.bulkAsk != nil {
				t.Errorf("%s: %q opened an input", where, k)
				h.key("esc")
			}
			if k == "x" && h.m.status != tGitHubReadOnly.In(h.m.lang) {
				t.Errorf("%s: x said %q", where, h.m.status)
			}
			if h.m.act != nil {
				h.key("q")
			}
		}
		for _, id := range menu {
			if h.offers(id) {
				h.byName(id)
				if h.m.picker != nil || h.m.prompt.mode != promptNone || h.m.overlay != overlayNone {
					t.Errorf("%s: %s opened something (%s)", where, id, h.m.status)
					h.key("esc")
				}
			}
		}
	}
	try("list")
	if len(h.m.list.marked) != 0 {
		t.Errorf("items marked: %v", h.m.list.marked)
	}
	h.key("v", "v") // the board
	if !h.m.boardActive() {
		t.Fatal("v did not show the board")
	}
	try("board")
	h.key("enter") // the detail
	try("detail")
	if ops, err := st.ListOps(ctx); err != nil || len(ops) != 0 {
		t.Errorf("outbox = %v, %v", ops, err)
	}
	if now, err := h.m.deps.App.Query().DeskRev(ctx); err != nil || now != rev {
		t.Errorf("the desk changed: %d → %d, %v", rev, now, err)
	}
}

func TestGitHubProjectListAndBoardOnly(t *testing.T) {
	h, _, _ := newGitHubHarness(t, 180, 40)
	h.m.mode = viewTimeline // kept from an Asana project
	h.openGitHubProject("amasok/1")
	if h.m.timelineActive() || h.m.calendarActive() {
		t.Fatal("a GitHub Project shows a timeline or a calendar")
	}
	h.m.mode = viewList
	h.key("v", "v")
	if h.m.mode != viewBoard {
		t.Fatalf("v from the list: mode %v", h.m.mode)
	}
	cols := h.m.boardColumns()
	var names []string
	for _, c := range cols {
		names = append(names, c.Name)
		if !c.Settable { // H / L set the field (Issue #106; refused when the project is only read)
			t.Errorf("column %s takes no cards", c.Name)
		}
	}
	if want := []string{"Todo", "In Progress", "Done", "未設定"}; !slices.Equal(names, want) {
		t.Errorf("columns = %v, want %v", names, want)
	}
	if s := h.screen(); !strings.Contains(s, "asagao#142") {
		t.Errorf("the cards lack the number:\n%s", s)
	}
	if got := githubCardName(h.m.lang, cols[0].tasks[0], true); got != "asagao#142 Projects を読む]52;c;aGk= @me" {
		t.Errorf("card = %q", got)
	}
	h.key("v", "v")
	if h.m.mode != viewList || h.m.status != tGitHubListAndBoardOnly.In(h.m.lang) {
		t.Errorf("v from the board: mode %v, said %q", h.m.mode, h.m.status)
	}
}

func TestGitHubItemDetail(t *testing.T) {
	h, st, gen := newGitHubHarness(t, 200, 60)
	ctx := context.Background()
	var comments []ghmodel.Comment
	for i := range 32 {
		comments = append(comments, ghmodel.Comment{Author: "bob", Body: "コメント" + string(rune('A'+i)), CreatedAt: testNow.Add(time.Duration(i) * time.Minute)})
	}
	comments = append(comments, ghmodel.Comment{Author: "stranger", Body: "外から" + osc52 + "\nの二行目", CreatedAt: testNow.Add(time.Hour)})
	if err := st.SaveGitHubItemDetails(ctx, gen, "PVTI_1", ghmodel.ItemDetails{Body: "本文の一行目" + osc52 + "\n本文の二行目",
		Comments: comments, CommentsTotal: 40,
		LinkedPulls: []ghmodel.LinkedPull{{ID: "PR_9", Repo: "amasok/asagao", Number: 131, Title: "タイムアウトを付ける", State: "open"}}}, testNow); err != nil {
		t.Fatal(err)
	}
	h.openGitHubProject("amasok/1")
	h.key("enter")
	if d := h.m.detail.task; d == nil || d.GID != "gh:PVTI_1" {
		t.Fatalf("detail = %+v (%s)", h.m.detail.task, h.m.status)
	}
	raw := ""
	for _, tab := range h.m.detailTabs() {
		h.showTab(tab)
		raw += h.m.renderDetail(200) + "\n"
	}
	h.showTab(tabFields)
	if s := h.screen(); !strings.Contains(s, "会話 40") {
		t.Errorf("the tabs do not say how many comments there are:\n%s", s)
	}
	s := ansi.Strip(raw)
	for _, want := range []string{"読み取りだけです", "オープン", "書いた人 @amasok",
		"https://github.com/amasok/asagao/issues/142", "amasok/1 asagao", "担当 me bob carol", "Status", "In Progress", "Todo",
		"Iteration 2 (11/15〜11/28)", "見積もり", "つながっている PR", "amasok/asagao#131 タイムアウトを付ける",
		"本文の一行目", "本文の二行目", "ほか 10 件", "[外の人] @stranger", "の二行目"} {
		if want == "In Progress" {
			continue // (PVTI_1 is Todo)
		}
		if !strings.Contains(norm(s), want) {
			t.Errorf("the detail lacks %q:\n%s", want, s)
		}
	}
	if strings.Contains(s, "コメントC") || !strings.Contains(s, "コメントD") { // 33 kept: the first 3 go
		t.Errorf("not the newest %d comments:\n%s", githubCommentsShown, s)
	}
	if strings.Contains(raw, "\x1b]") || strings.Contains(raw, "\x07") {
		t.Errorf("a control sequence is drawn")
	}
	if f := ansi.Strip(h.m.renderFooter()); strings.Contains(f, "完了") || !strings.Contains(f, "o GitHub で開く") {
		t.Errorf("the footer offers a change: %s", f)
	}
	if len(h.m.detail.items) != 0 {
		t.Errorf("the detail has things to choose: %v", h.m.detail.items)
	}
}

// The TUI's search finds the items of GitHub's Projects, and one found opens.
func TestSearchFindsAndOpensGitHubItems(t *testing.T) {
	h, _, _ := newGitHubHarness(t, 180, 40)
	h.key("/")
	h.typeText("README")
	h.key("enter")
	if !slices.Contains(h.visibleGIDs(), "gh:PVTI_4") {
		t.Fatalf("the search did not find the item: %v", h.visibleGIDs())
	}
	if s := h.screen(); !strings.Contains(s, markGitHub+" amasok/1") {
		t.Errorf("the found item does not say its Project:\n%s", s)
	}
	h.key("enter")
	if d := h.m.detail.task; d == nil || d.GID != "gh:PVTI_4" {
		t.Fatalf("the item did not open: %+v (%s)", h.m.detail.task, h.m.status)
	}
	h.key("x")
	if h.m.status != tGitHubReadOnly.In(h.m.lang) {
		t.Errorf("x on a found item said %q", h.m.status)
	}
}

// While a search is listed over a GitHub Project, the project's actions and adding a task
// still act on it, so they stay refused: nothing asks Asana about it or writes.
func TestGitHubProjectActionsRefusedWhileSearching(t *testing.T) {
	for _, spec := range []string{"amasok/1", "amasok/9"} {
		h, st, _ := newGitHubHarness(t, 180, 40)
		h.openGitHubProject(spec)
		h.key("/")
		h.typeText("電気")
		h.key("enter")
		if !slices.Contains(h.visibleGIDs(), "t3") {
			t.Fatalf("%s: the search did not find an Asana task: %v", spec, h.visibleGIDs())
		}
		for _, id := range []string{"statuses", "overview", "write_status", "archive", "project_fields", "members", "new_section", "duplicate_project", "task_from_template"} {
			if h.offers(id) {
				h.byName(id)
				if h.m.picker != nil || h.m.prompt.mode != promptNone || h.m.overlay != overlayNone {
					t.Errorf("%s: %s opened something while searching (%s)", spec, id, h.m.status)
					h.key("esc")
				}
			}
		}
		h.key("a")
		if h.m.prompt.mode != promptNone || h.m.status != tGitHubReadOnly.In(h.m.lang) {
			t.Errorf("%s: a while searching: prompt %v, said %q", spec, h.m.prompt.mode, h.m.status)
			h.key("esc")
		}
		if ops, err := st.ListOps(context.Background()); err != nil || len(ops) != 0 {
			t.Errorf("%s: outbox = %v, %v", spec, ops, err)
		}
		h.key("x") // an Asana task found: still its own action
		if h.m.status == tGitHubReadOnly.In(h.m.lang) {
			t.Errorf("%s: x on an Asana task found was refused", spec)
		}
	}
}

// A Project GitHub did not give says why instead of a list.
func TestGitHubMissingProject(t *testing.T) {
	h, _, _ := newGitHubHarness(t, 180, 40)
	h.openGitHubProject("amasok/9")
	if n := len(h.visibleGIDs()); n != 0 {
		t.Errorf("a Project not fetched lists %d tasks", n)
	}
	s := h.screen()
	if !strings.Contains(s, "read:project") {
		t.Errorf("no guidance for the missing scope:\n%s", s)
	}
}
