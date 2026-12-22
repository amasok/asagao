package tui

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/amasok/asagao/internal/app"
	"github.com/amasok/asagao/internal/asana"
	"github.com/amasok/asagao/internal/config"
	"github.com/amasok/asagao/internal/domain/desk"
	"github.com/amasok/asagao/internal/readmodel"
	"github.com/amasok/asagao/internal/store"
)

// Attack tests of where the TUI starts (Issue #281, tasks.md 1.9).

// addAsanaProject puts project g (4001 is a member) with tasks (gid -> name) in it.
func addAsanaProject(t *testing.T, st *store.Store, g, name string, tasks map[string]string) {
	t.Helper()
	ctx := context.Background()
	if err := st.UpsertProjects(ctx, "w1", []asana.Project{{GID: g, Name: name, Members: []asana.Ref{{GID: "4001"}}}}, "4001"); err != nil {
		t.Fatal(err)
	}
	var ts []asana.Task
	for tg, tn := range tasks {
		ts = append(ts, asana.Task{GID: tg, Name: tn, Memberships: []asana.Membership{{Project: &asana.Ref{GID: g}}}})
	}
	if len(ts) > 0 {
		if err := st.UpsertTasks(ctx, ts); err != nil {
			t.Fatal(err)
		}
	}
}

func busy() syncDoneMsg { return syncDoneMsg{err: readmodel.ErrPushBusy} }

// A busy sync (another asagao) and then a good one: decided by the good one's scopes.
func TestStartAttackBusyThenSuccess(t *testing.T) {
	t.Parallel()
	st := viewsStore(t)
	h := startHarness(t, st, StartAt{Project: "別荘"}, nil, true, nil)
	h.m.Update(busy())
	if h.m.start == nil {
		t.Fatalf("decided by a busy sync")
	}
	addAsanaProject(t, st, "1003", "別荘", nil)
	h.send(syncDoneMsg{at: testNow})
	if h.m.currentProject() != "1003" || h.m.start != nil {
		t.Fatalf("after busy + success: %q %+v %q", h.m.currentProject(), h.m.start, h.m.status)
	}
}

// A project found by a sync that ended after the first scopes read (the scopes read of the
// sync's end is what decides, not an older one).
func TestStartAttackScopesReadMidSyncDoNotDecideTask(t *testing.T) {
	t.Parallel()
	st := viewsStore(t)
	h := startHarness(t, st, StartAt{Task: "9001"}, nil, true, nil)
	if h.m.start == nil {
		t.Fatalf("decided with the task unknown while syncing: %q", h.m.status)
	}
	if !strings.Contains(h.m.status, "見つかりません") {
		t.Errorf("status %q", h.m.status)
	}
	// the sync brings the project and the task
	addAsanaProject(t, st, "1003", "別荘", map[string]string{"9001": "鍵を預ける"})
	h.run(h.m.loadScopes()) // mid-sync read: not deciding
	if h.m.start == nil || h.m.currentProject() == "1003" {
		t.Fatalf("decided mid-sync: %q", h.m.currentProject())
	}
	h.send(syncDoneMsg{at: testNow})
	if h.m.start != nil || h.m.currentProject() != "1003" || h.selected() != "9001" || h.m.focus != paneDetail {
		t.Fatalf("after: start %+v project %q selected %q focus %v status %q", h.m.start, h.m.currentProject(), h.selected(), h.m.focus, h.m.status)
	}
}

// A task still not found after the sync: My Tasks, said once, start dropped.
func TestStartAttackTaskNeverFound(t *testing.T) {
	t.Parallel()
	st := viewsStore(t)
	h := startHarness(t, st, StartAt{Task: "9002"}, nil, true, nil)
	h.send(syncDoneMsg{at: testNow})
	if h.m.start != nil || h.m.currentScope().kind != scopeMyTasks || !strings.Contains(h.m.status, "タスク 9002 がキャッシュにありません") {
		t.Fatalf("start %+v scope %+v status %q", h.m.start, h.m.currentScope(), h.m.status)
	}
	// sync failed: not looked for again forever
	h = startHarness(t, st, StartAt{Task: "9002"}, nil, true, nil)
	h.send(syncDoneMsg{err: errors.New("offline")})
	if h.m.start != nil || !strings.Contains(h.m.status, "9002") {
		t.Fatalf("failed: start %+v status %q", h.m.start, h.m.status)
	}
}

// An Asana project not fetched yet + --task: opened, the project's tasks fetched (recorded
// here), then the task is selected.
func TestStartAttackUnfetchedProjectTask(t *testing.T) {
	t.Parallel()
	for _, syncing := range []bool{false, true} {
		st := viewsStore(t)
		addAsanaProject(t, st, "1003", "別荘", map[string]string{"9001": "鍵を預ける"})
		h := startHarness(t, st, StartAt{Task: "9001"}, nil, syncing, nil)
		if syncing {
			// the sync that fetches it ends
			h.send(syncDoneMsg{at: testNow})
		}
		if h.m.start != nil || h.m.currentProject() != "1003" || h.selected() != "9001" {
			t.Fatalf("syncing=%v: start %+v project %q selected %q status %q", syncing, h.m.start, h.m.currentProject(), h.selected(), h.m.status)
		}
	}
}

// The sync fails while the project's tasks are being waited for: the cache decides.
func TestStartAttackUnfetchedProjectSyncFails(t *testing.T) {
	t.Parallel()
	st := viewsStore(t)
	addAsanaProject(t, st, "1003", "別荘", map[string]string{"9001": "鍵を預ける"})
	h := startHarness(t, st, StartAt{Task: "9001"}, nil, true, nil)
	h.send(syncDoneMsg{err: errors.New("offline")})
	if h.m.start != nil || h.m.currentProject() != "1003" {
		t.Fatalf("start %+v project %q status %q", h.m.start, h.m.currentProject(), h.m.status)
	}
	h = startHarness(t, st, StartAt{Task: "9001"}, nil, true, nil)
	for range 3 {
		h.m.Update(busy())
	}
	// (the cmd that reads the list is not run here: it is no longer waiting for the fetch)
	if h.m.start != nil && h.m.start.waitFetch != "" {
		t.Fatalf("still waiting after 3 busy: %+v", h.m.start)
	}
}

// The task's project is not in the sidebar (archived): full screen over My Tasks.
func TestStartAttackTaskProjectNotInSidebar(t *testing.T) {
	t.Parallel()
	st := viewsStore(t)
	if err := st.UpsertTasks(context.Background(), []asana.Task{{GID: "9100", Name: "古い仕事",
		Memberships: []asana.Membership{{Project: &asana.Ref{GID: "7777"}}}}}); err != nil {
		t.Fatal(err)
	}
	h := startHarness(t, st, StartAt{Task: "9100"}, nil, false, nil)
	if h.m.currentScope().kind != scopeMyTasks || !h.m.zoom || h.m.detailGID() != "9100" || h.m.start != nil {
		t.Fatalf("scope %+v zoom %v detail %q start %+v", h.m.currentScope(), h.m.zoom, h.m.detailGID(), h.m.start)
	}
}

// A local task sent to Asana: --task desk:… opens the Asana task it became.
func TestStartAttackSentLocalTask(t *testing.T) {
	t.Parallel()
	st := viewsStore(t)
	w := newDeskWriter(t, st, "cli:agent", testNow)
	p := w.project("窓口")
	g := w.task(desk.NewTask{Name: "見積もりの返事を待つ", ProjectGID: p})
	if _, err := w.d.Send(context.Background(), app.DeskSendInput{GID: g, Project: "1001"}, nil); err != nil {
		t.Fatalf("send: %v", err)
	}
	h := startHarness(t, st, StartAt{Task: g}, nil, false, nil)
	if h.m.start != nil {
		t.Fatalf("start not decided: %q", h.m.status)
	}
	if h.m.currentScope().kind == scopeMyTasks && !h.m.zoom {
		t.Fatalf("opened nothing: %q", h.m.status)
	}
}

// --task gh:PVTI_ opens the GitHub Project the item is listed in, selecting it.
func TestStartAttackGitHubItem(t *testing.T) {
	t.Parallel()
	st, _ := githubSeed(t)
	d := onStore(st, Deps{Now: func() time.Time { return testNow }, Start: StartAt{Task: "gh:PVTI_3"}})
	d.App = d.App.WithGitHubScope(app.NewGitHubScope([]string{"amasok/1", "amasok/9"}, nil, nil))
	d.App = d.App.WithDesk(desk.ByTUI, t.TempDir())
	testStores.Store(d.App, st)
	m := New(context.Background(), d)
	h := &harness{t: t, m: m}
	h.send(windowSize(140, 30))
	h.run(m.Init())
	if h.m.start != nil {
		t.Fatalf("not decided: %q", h.m.status)
	}
	// opened in a project (the GitHub one) or full screen: either way it is the item
	if h.m.detailGID() != "gh:PVTI_3" && h.selected() != "gh:PVTI_3" {
		t.Fatalf("scope %+v selected %q detail %q status %q", h.m.currentScope(), h.selected(), h.m.detailGID(), h.m.status)
	}
}

// --project of a GitHub Project with --view: no named views, said, opened.
func TestStartAttackGitHubProjectView(t *testing.T) {
	t.Parallel()
	st, _ := githubSeed(t)
	d := onStore(st, Deps{Now: func() time.Time { return testNow }, Start: StartAt{Project: "amasok/1", View: "今週"}})
	d.App = d.App.WithGitHubScope(app.NewGitHubScope([]string{"amasok/1", "amasok/9"}, nil, nil))
	testStores.Store(d.App, st)
	m := New(context.Background(), d)
	h := &harness{t: t, m: m}
	h.send(windowSize(140, 30))
	h.run(m.Init())
	if githubSpec(h.m.currentScope()) != "amasok/1" || h.m.start != nil || !strings.Contains(h.m.status, "GitHub の Project なので") {
		t.Fatalf("scope %+v start %+v status %q", h.m.currentScope(), h.m.start, h.m.status)
	}
}

// A name with a ZWJ sequence opens by itself.
func TestStartAttackZWJName(t *testing.T) {
	t.Parallel()
	st := viewsStore(t)
	w := newDeskWriter(t, st, "cli:agent", testNow)
	name := "家族👨‍👩‍👧"
	p := w.project(name)
	h := startHarness(t, st, StartAt{Project: name}, nil, false, nil)
	if h.m.currentProject() != p || h.m.start != nil {
		t.Fatalf("project %q start %+v status %q", h.m.currentProject(), h.m.start, h.m.status)
	}
	if strings.Contains(h.m.status, "‍\x1b") || !strings.Contains(h.m.status, "を開きました") {
		t.Errorf("status %q", h.m.status)
	}
}

// A mouse click or wheel before the start is decided drops it.
func TestStartAttackMouseDrops(t *testing.T) {
	t.Parallel()
	for name, msg := range map[string]tea.Msg{
		"click": tea.MouseClickMsg{X: 3, Y: 3, Button: tea.MouseLeft},
		"wheel": tea.MouseWheelMsg{X: 3, Y: 3, Button: tea.MouseWheelDown},
	} {
		st := viewsStore(t)
		h := startHarness(t, st, StartAt{Project: "別荘"}, nil, true, nil)
		h.send(msg)
		if h.m.start != nil {
			t.Errorf("%s: start kept", name)
		}
		addAsanaProject(t, st, "1003", "別荘", nil)
		h.send(syncDoneMsg{at: testNow})
		if h.m.currentProject() == "1003" {
			t.Errorf("%s: jumped after the user moved", name)
		}
	}
}

// A narrow terminal hides the detail: the focus stays on the list.
func TestStartAttackNarrowFocus(t *testing.T) {
	t.Parallel()
	st := viewsStore(t)
	d := onStore(st, Deps{Now: func() time.Time { return testNow }, Start: StartAt{Task: "501"}})
	d.App = d.App.WithDesk(desk.ByTUI, t.TempDir())
	testStores.Store(d.App, st)
	m := New(context.Background(), d)
	h := &harness{t: t, m: m}
	h.send(tea.WindowSizeMsg{Width: 40, Height: 20})
	h.run(m.Init())
	if h.m.start != nil {
		t.Fatalf("not decided")
	}
	if h.m.detailHidden() && h.m.focus == paneDetail {
		t.Fatalf("focus on a hidden detail")
	}
	if h.m.currentProject() != "1001" {
		t.Fatalf("project %q", h.m.currentProject())
	}
}

// A view of calendar or timeline shape + --task: the task is shown full screen (not left
// selected where it cannot be seen), the focus is not on a pane that is not there.
func TestStartAttackCalendarTimelineTask(t *testing.T) {
	t.Parallel()
	for _, mode := range []string{"calendar", "timeline"} {
		st := viewsStore(t)
		f := viewsFile(t, readmodel.SavedView{Name: "v", Project: "1001", Status: "all", Mode: mode})
		h := startHarness(t, st, StartAt{Task: "501", View: "v"}, f, false, nil)
		if h.m.start != nil || h.m.currentProject() != "1001" {
			t.Fatalf("%s: start %+v project %q status %q", mode, h.m.start, h.m.currentProject(), h.m.status)
		}
		if h.m.detailGID() != "501" {
			t.Errorf("%s: detail %q (zoom %v focus %v)", mode, h.m.detailGID(), h.m.zoom, h.m.focus)
		}
	}
}

// views.toml unreadable: said, opened without a view, the task still selected.
func TestStartAttackViewsUnreadable(t *testing.T) {
	t.Parallel()
	st := viewsStore(t)
	path := filepath.Join(t.TempDir(), "views.toml")
	if err := os.WriteFile(path, []byte("[[view\nname = \x00"), 0o600); err != nil {
		t.Fatal(err)
	}
	f := config.ViewFile{Path: path}
	h := startHarness(t, st, StartAt{Project: "1001", View: "今週"}, f, false, nil)
	if h.m.start != nil || h.m.currentProject() != "1001" {
		t.Fatalf("start %+v project %q status %q", h.m.start, h.m.currentProject(), h.m.status)
	}
	if !strings.Contains(h.m.status, "ビューを読み込めませんでした") {
		t.Errorf("status %q", h.m.status)
	}
	h = startHarness(t, st, StartAt{Task: "501", View: "今週"}, f, false, nil)
	if h.m.start != nil || h.selected() != "501" {
		t.Fatalf("task: start %+v selected %q status %q", h.m.start, h.selected(), h.m.status)
	}
}

// What the status line shows has no control characters and is cut.
func TestStartAttackStatusLineChars(t *testing.T) {
	t.Parallel()
	st := viewsStore(t)
	w := newDeskWriter(t, st, "cli:agent", testNow)
	evil := "x\x1b]52;c;aGk=\x07\r\n‮" + strings.Repeat("名", 30)
	w.project(evil)
	h := startHarness(t, st, StartAt{Project: "x"}, nil, false, nil)
	check := func(label string) {
		t.Helper()
		s := h.m.status
		for _, r := range s {
			if r < 0x20 || r == 0x7f || (r >= 0x80 && r < 0xa0) || r == 0x202e {
				t.Errorf("%s: control %U in %q", label, r, s)
				break
			}
		}
	}
	check("opened")
	if w := ansi.StringWidth(h.m.status); w > 80 {
		t.Errorf("opened: status %d wide: %q", w, h.m.status)
	}
	// a task gid with controls (the CLI refuses these; the TUI does not rely on it)
	h = startHarness(t, st, StartAt{Task: "9\x1b[31m9\n"}, nil, false, nil)
	check("task")
	h = startHarness(t, st, StartAt{Project: "p\x1b[31m\nq‮"}, nil, false, nil)
	check("project arg")
	h = startHarness(t, st, StartAt{Project: "1001", View: "v\x1b[2J\n"}, viewsFile(t), false, nil)
	check("view arg")
}

// Names are cut: the project the user gave to 24 columns, a scope's name to 16.
func TestStartAttackWidths(t *testing.T) {
	t.Parallel()
	st := viewsStore(t)
	long := strings.Repeat("あ", 40)
	h := startHarness(t, st, StartAt{Project: long}, nil, false, nil)
	s := h.m.status
	i, j := strings.Index(s, "「"), strings.Index(s, "」")
	if i < 0 || j < i {
		t.Fatalf("status %q", s)
	}
	if w := ansi.StringWidth(s[i+len("「") : j]); w > 24 {
		t.Errorf("given name %d wide: %q", w, s)
	}
	w := newDeskWriter(t, st, "cli:agent", testNow)
	w.project(strings.Repeat("い", 30))
	h = startHarness(t, st, StartAt{Project: "いい"}, nil, false, nil)
	s = h.m.status
	if strings.Contains(s, strings.Repeat("い", 17)) || !strings.Contains(s, "…") {
		t.Errorf("scope name not cut to 16: %q", s)
	}
	if !strings.Contains(s, "⌂ ") {
		t.Errorf("local mark: %q", s)
	}
}

// Two candidates are named, the others counted.
func TestStartAttackCandidates(t *testing.T) {
	t.Parallel()
	st := viewsStore(t)
	w := newDeskWriter(t, st, "cli:agent", testNow)
	for _, n := range []string{"zz一", "zz二", "zz三", "zz四", "zz五"} {
		w.project(n)
	}
	h := startHarness(t, st, StartAt{Project: "zz"}, nil, false, nil)
	s := h.m.status
	if !strings.Contains(s, "5 つあります") || !strings.Contains(s, "ほか 3 件") || strings.Count(s, "desk:") != 2 {
		t.Errorf("status %q", s)
	}
	if h.m.currentScope().kind != scopeMyTasks {
		t.Errorf("scope %+v", h.m.currentScope())
	}
	// exactly two: no "more"
	st2 := viewsStore(t)
	w2 := newDeskWriter(t, st2, "cli:agent", testNow)
	w2.project("yy一")
	w2.project("yy二")
	h = startHarness(t, st2, StartAt{Project: "yy"}, nil, false, nil)
	if strings.Contains(h.m.status, "ほか") || strings.Count(h.m.status, "desk:") != 2 {
		t.Errorf("status %q", h.m.status)
	}
}

// English: the same texts exist and have their verbs filled.
func TestStartAttackNoFormatLeftovers(t *testing.T) {
	t.Parallel()
	st := viewsStore(t)
	for _, s := range []StartAt{{Project: "無い"}, {Task: "999"}, {Project: "1001", View: "無い"}, {Project: "新"}, {Project: "無い", Task: "601"}} {
		h := startHarness(t, st, s, nil, false, nil)
		if strings.Contains(h.m.status, "%!") || strings.Contains(h.m.status, "%s") || strings.Contains(h.m.status, "%d") {
			t.Errorf("%+v: %q", s, h.m.status)
		}
	}
}
