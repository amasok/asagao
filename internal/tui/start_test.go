package tui

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/amasok/asagao/internal/asana"
	"github.com/amasok/asagao/internal/domain/desk"
	"github.com/amasok/asagao/internal/readmodel"
	"github.com/amasok/asagao/internal/store"
)

// startHarness starts the TUI over st at start (Issue #281), as cli gives it: the desk
// written as the TUI, views of f (nil: none). syncing: the first sync is running.
func startHarness(t *testing.T, st *store.Store, start StartAt, f ViewFile, syncing bool, keys map[string][]string) *harness {
	t.Helper()
	d := onStore(st, Deps{Now: func() time.Time { return testNow }, Views: f, Start: start, KeyBindings: keys})
	d.App = d.App.WithDesk(desk.ByTUI, t.TempDir())
	testStores.Store(d.App, st)
	h := &harness{t: t, m: New(context.Background(), d)}
	h.send(tea.WindowSizeMsg{Width: 140, Height: 30})
	h.m.syncState.running = syncing
	h.run(h.m.Init())
	return h
}

func TestFindStartScope(t *testing.T) {
	t.Parallel()
	gh := func(name, project, spec string) scope {
		return scope{kind: scopeProject, name: name, project: project, gh: &readmodel.GitHubProjectInfo{Spec: spec}}
	}
	scopes := []scope{
		{kind: scopeMyTasks, name: "My Tasks"},
		{kind: scopeDeskActivity, name: "窓口"},                              // not a project
		{kind: scopeProject, name: "窓口", project: "desk:01A", local: true}, // 2
		{kind: scopeProject, name: "窓口改善", project: "1001"},                // 3
		{kind: scopeProject, name: "Roadmap", project: "1002"},             // 4
		{kind: scopeProject, name: "roadmap", project: "1003"},             // 5
		{kind: scopeProject, name: "Road Trip", project: "1004"},           // 6
		gh("Board", "gh:PVT_x", "amasok/3"),                                // 7
		gh("Later", "", "amasok/4"),                                        // 8: not fetched
	}
	for _, c := range []struct {
		arg   string
		want  int
		cands []int
	}{
		{"desk:01A", 2, nil},
		{"1001", 3, nil},
		{"gh:PVT_x", 7, nil},
		{"amasok/3", 7, nil},
		{"Amasok/04", 8, nil},
		{"窓口", 2, nil},      // whole name first (the local one), before a part of Asana's
		{"窓口改", 3, nil},     // a part
		{"Roadmap", 4, nil}, // whole name, its case
		{"ROADMAP", -1, []int{4, 5}},
		{"road", -1, []int{4, 5, 6}},
		{"trip", 6, nil},
		{"gh:", -1, nil},      // not a project's form: no first project
		{"amasok/0", -1, nil}, // not owner/number
		{"無い", -1, nil},
		{"My Tasks", -1, nil},
	} {
		i, cands := findStartScope(scopes, c.arg)
		if i != c.want || len(cands) != len(c.cands) {
			t.Errorf("%q: %d %v, want %d %v", c.arg, i, cands, c.want, c.cands)
			continue
		}
		for k := range cands {
			if cands[k] != c.cands[k] {
				t.Errorf("%q: %v", c.arg, cands)
			}
		}
	}
	// an archived project is not in the sidebar: not found
}

func TestStartAtProject(t *testing.T) {
	t.Parallel()
	st := viewsStore(t)
	h := startHarness(t, st, StartAt{Project: "1002"}, nil, false, nil)
	if h.m.currentProject() != "1002" || h.m.start != nil {
		t.Fatalf("project %q start %+v", h.m.currentProject(), h.m.start)
	}
	if !strings.Contains(h.m.status, "実家 を開きました") {
		t.Errorf("status %q", h.m.status)
	}
	// by a part of its name
	h = startHarness(t, st, StartAt{Project: "新"}, nil, false, nil)
	if h.m.currentProject() != "1001" {
		t.Errorf("by a part: %q", h.m.currentProject())
	}
}

func TestStartAtLocalProject(t *testing.T) {
	t.Parallel()
	st := viewsStore(t)
	w := newDeskWriter(t, st, "cli:agent", testNow)
	p := w.project("窓口")
	w.task(desk.NewTask{Name: "見積もりの返事を待つ", ProjectGID: p})
	// a local project's named view is applied (#284)
	f := viewsFile(t, readmodel.SavedView{Name: "今週", Project: p, Status: "due_week", Mode: "calendar"})
	h := startHarness(t, st, StartAt{Project: "窓口", View: "今週"}, f, false, nil)
	if h.m.currentProject() != p {
		t.Fatalf("project %q", h.m.currentProject())
	}
	if h.m.mode != viewCalendar || h.m.list.filter != filterDueWeek {
		t.Errorf("mode %v filter %v", h.m.mode, h.m.list.filter)
	}
	if !strings.Contains(h.m.status, "ビュー「今週」を当てました") || strings.Contains(h.m.status, "当てられません") {
		t.Errorf("status %q", h.m.status)
	}
}

func TestStartAmbiguous(t *testing.T) {
	t.Parallel()
	st := viewsStore(t)
	w := newDeskWriter(t, st, "cli:agent", testNow)
	w.project("新居メモ")
	h := startHarness(t, st, StartAt{Project: "新"}, nil, false, nil) // 新居 and 新居メモ: a part of both
	if h.m.currentScope().kind != scopeMyTasks {
		t.Fatalf("scope %+v", h.m.currentScope())
	}
	s := h.m.status
	if !strings.Contains(s, "「新」に当たるプロジェクトが 2 つあります") || !strings.Contains(s, "新居 (1001)") ||
		!strings.Contains(s, "asagao project list --all") {
		t.Errorf("status %q", s)
	}
}

func TestStartView(t *testing.T) {
	t.Parallel()
	st := viewsStore(t)
	f := viewsFile(t, readmodel.SavedView{Name: "今週", Project: "1001", Status: "all", Mode: "board"})
	h := startHarness(t, st, StartAt{Project: "1001", View: "今週"}, f, false, nil)
	if h.m.mode != viewBoard || h.m.list.filter != filterAll {
		t.Errorf("mode %v filter %v", h.m.mode, h.m.list.filter)
	}
	if !strings.Contains(h.m.status, "新居 を開き、ビュー「今週」を当てました") {
		t.Errorf("status %q", h.m.status)
	}
	h = startHarness(t, st, StartAt{Project: "1001", View: "来週"}, f, false, nil)
	if h.m.mode != viewList || !strings.Contains(h.m.status, "新居 にビュー「来週」はありません") {
		t.Errorf("missing view: mode %v status %q", h.m.mode, h.m.status)
	}
}

// A task hidden by the view's conditions opens full screen; one shown is selected, its
// detail focused.
func TestStartTaskWithView(t *testing.T) {
	t.Parallel()
	st := viewsStore(t)
	f := viewsFile(t, readmodel.SavedView{Name: "急ぎ", Project: "1001", Tags: []string{"2001"}})
	h := startHarness(t, st, StartAt{Task: "501", View: "急ぎ"}, f, false, nil)
	if h.m.currentProject() != "1001" || h.selected() != "501" || h.m.focus != paneDetail || h.m.zoom {
		t.Fatalf("project %q selected %q focus %v zoom %v", h.m.currentProject(), h.selected(), h.m.focus, h.m.zoom)
	}
	h = startHarness(t, st, StartAt{Task: "502", View: "急ぎ"}, f, false, nil)
	if h.m.currentProject() != "1001" || !h.m.zoom || h.m.detailGID() != "502" {
		t.Fatalf("hidden: project %q zoom %v detail %q", h.m.currentProject(), h.m.zoom, h.m.detailGID())
	}
	if !strings.Contains(h.m.status, "ビュー「急ぎ」を当てました") {
		t.Errorf("status %q", h.m.status)
	}
}

func TestStartTask(t *testing.T) {
	t.Parallel()
	st := viewsStore(t)
	ctx := context.Background()
	ref := func(gid string) *asana.Ref { return &asana.Ref{GID: gid} }
	if err := st.UpsertTasks(ctx, []asana.Task{{GID: "5011", Name: "サイズを測る", Parent: ref("501")}}); err != nil {
		t.Fatal(err)
	}
	h := startHarness(t, st, StartAt{Task: "601"}, nil, false, nil)
	if h.m.currentProject() != "1002" || h.selected() != "601" || h.m.focus != paneDetail {
		t.Fatalf("top: project %q selected %q focus %v", h.m.currentProject(), h.selected(), h.m.focus)
	}
	// a subtask: full screen over My Tasks
	h = startHarness(t, st, StartAt{Task: "5011"}, nil, false, nil)
	if h.m.currentScope().kind != scopeMyTasks || !h.m.zoom || h.m.detailGID() != "5011" {
		t.Fatalf("subtask: %+v zoom %v %q", h.m.currentScope(), h.m.zoom, h.m.detailGID())
	}
	// --project wins over the task's own; not listed there: full screen over it
	h = startHarness(t, st, StartAt{Project: "1001", Task: "601"}, nil, false, nil)
	if h.m.currentProject() != "1001" || !h.m.zoom || h.m.detailGID() != "601" {
		t.Fatalf("other project: %q zoom %v %q", h.m.currentProject(), h.m.zoom, h.m.detailGID())
	}
	// not in the cache
	h = startHarness(t, st, StartAt{Task: "999"}, nil, false, nil)
	if h.m.currentScope().kind != scopeMyTasks || h.m.zoom || !strings.Contains(h.m.status, "タスク 999 がキャッシュにありません。マイタスクで開きました") {
		t.Fatalf("missing: zoom %v status %q", h.m.zoom, h.m.status)
	}
	// --project not found: as --task alone, and said
	h = startHarness(t, st, StartAt{Project: "無い", Task: "601"}, nil, false, nil)
	if h.m.currentProject() != "1002" || h.selected() != "601" || !strings.Contains(h.m.status, "プロジェクト「無い」が見つかりません") {
		t.Fatalf("no project: %q %q %q", h.m.currentProject(), h.selected(), h.m.status)
	}
}

func TestStartLocalTask(t *testing.T) {
	t.Parallel()
	st := viewsStore(t)
	w := newDeskWriter(t, st, "cli:agent", testNow)
	p := w.project("窓口")
	w.task(desk.NewTask{Name: "写真の差し替えを頼む", ProjectGID: p})
	g := w.task(desk.NewTask{Name: "見積もりの返事を待つ", ProjectGID: p})
	h := startHarness(t, st, StartAt{Task: g}, nil, false, nil)
	if h.m.currentProject() != p || h.selected() != g || h.m.focus != paneDetail {
		t.Fatalf("project %q selected %q focus %v", h.m.currentProject(), h.selected(), h.m.focus)
	}
}

// Not found while the first sync runs: looked for again after it (not on a read of the
// scopes meanwhile).
func TestStartWaitsForTheSync(t *testing.T) {
	t.Parallel()
	st := viewsStore(t)
	h := startHarness(t, st, StartAt{Project: "別荘"}, nil, true, nil)
	if h.m.start == nil || !strings.Contains(h.m.status, "「別荘」が見つかりません。同期のあとにもう一度探します") {
		t.Fatalf("start %+v status %q", h.m.start, h.m.status)
	}
	if err := st.UpsertProjects(context.Background(), "w1", []asana.Project{{GID: "1003", Name: "別荘", Members: []asana.Ref{{GID: "4001"}}}}, "4001"); err != nil {
		t.Fatal(err)
	}
	h.run(h.m.loadScopes()) // a read of the scopes during the sync does not decide
	if h.m.currentProject() == "1003" || h.m.start == nil {
		t.Fatalf("decided before the sync ended")
	}
	h.send(syncDoneMsg{at: testNow})
	if h.m.currentProject() != "1003" || h.m.start != nil {
		t.Fatalf("after the sync: %q %+v", h.m.currentProject(), h.m.start)
	}
}

func TestStartSyncFailedOrBusy(t *testing.T) {
	t.Parallel()
	st := viewsStore(t)
	h := startHarness(t, st, StartAt{Project: "別荘"}, nil, true, nil)
	h.send(syncDoneMsg{err: errors.New("offline")})
	if h.m.start != nil || !strings.Contains(h.m.status, "キャッシュにあるものだけを探しました") ||
		!strings.Contains(h.m.status, "プロジェクト「別荘」が見つかりません。マイタスクで開きました") {
		t.Fatalf("failed: %+v %q", h.m.start, h.m.status)
	}
	// another asagao syncing: waited for 3 times, then decided
	h = startHarness(t, st, StartAt{Project: "別荘"}, nil, true, nil)
	for i := range 3 {
		if h.m.start == nil {
			t.Fatalf("decided after %d busy syncs", i)
		}
		h.m.Update(syncDoneMsg{err: readmodel.ErrPushBusy}) // (its retry timer is not run)
	}
	if h.m.start != nil {
		t.Fatalf("still waiting after 3 busy syncs")
	}
}

// What the fetch (or the sync) said while the start waited stays after the start's text;
// a --view with no project opened is said too.
func TestStartKeepsWhatTheFetchSaid(t *testing.T) {
	t.Parallel()
	st := viewsStore(t)
	if err := st.SetProjectTaskState(context.Background(), "1002", ""); err != nil {
		t.Fatal(err)
	}
	h := startHarness(t, st, StartAt{Task: "601"}, nil, true, nil)
	if h.m.start == nil || h.m.start.waitFetch != "1002" {
		t.Fatalf("not waiting for the fetch: %+v", h.m.start)
	}
	h.send(projectOpenedMsg{gid: "1002", err: errors.New("boom")})
	if h.m.start != nil || !strings.Contains(h.m.status, "boom") || !strings.Contains(h.m.status, "取得できませんでした") {
		t.Fatalf("start %+v status %q", h.m.start, h.m.status)
	}
	h = startHarness(t, st, StartAt{Project: "無い", View: "今週"}, nil, false, nil)
	if !strings.Contains(h.m.status, "ビュー「今週」を当てるプロジェクトを開けなかった") {
		t.Errorf("status %q", h.m.status)
	}
}

// A key while it waits: the start is dropped, nothing jumps later.
func TestStartDroppedByAKey(t *testing.T) {
	t.Parallel()
	st := viewsStore(t)
	h := startHarness(t, st, StartAt{Project: "別荘"}, nil, true, nil)
	h.key("j")
	if err := st.UpsertProjects(context.Background(), "w1", []asana.Project{{GID: "1003", Name: "別荘", Members: []asana.Ref{{GID: "4001"}}}}, "4001"); err != nil {
		t.Fatal(err)
	}
	h.send(syncDoneMsg{at: testNow})
	if h.m.currentProject() == "1003" || h.m.start != nil {
		t.Fatalf("jumped after a key")
	}
}

// The status line: what the user gave and the names are on one line, cut; the keys in
// conflict stay in front.
func TestStartStatusLine(t *testing.T) {
	t.Parallel()
	st := viewsStore(t)
	long := strings.Repeat("長", 40)
	h := startHarness(t, st, StartAt{Project: long}, nil, false, map[string][]string{"sidebar": {"\\"}, "hide_detail": {"\\"}})
	s := h.m.status
	if !strings.HasPrefix(s, "注意: ") || !strings.Contains(s, " · プロジェクト「") || strings.Contains(s, long) || !strings.Contains(s, "…") {
		t.Errorf("status %q", s)
	}
	w := newDeskWriter(t, st, "cli:agent", testNow)
	w.project("a\x1b[31mb\nc" + long)
	h = startHarness(t, st, StartAt{Project: "a"}, nil, false, nil)
	if strings.ContainsAny(h.m.status, "\x1b\n") || strings.Contains(h.m.status, long) {
		t.Errorf("status %q", h.m.status)
	}
}
