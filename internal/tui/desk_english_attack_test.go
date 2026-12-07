package tui

import (
	"context"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/amasok/asagao/internal/app"
	"github.com/amasok/asagao/internal/domain/desk"
	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/readmodel"
)

// The attack tests of #184 段 10: the desk's confirmations, errors and the name of the
// local project copies go to, in English, in Japanese, and when it is gone.

// onlyData fails when s still has Japanese after the data names (what the user typed) are
// taken out.
func onlyData(t *testing.T, name, s string, data ...string) {
	t.Helper()
	for _, d := range data {
		s = strings.ReplaceAll(s, d, "")
	}
	if i18n.HasJapanese(s) {
		t.Errorf("%s: Japanese in English:\n%s", name, s)
	}
}

// openEnglishDesk is englishDesk on a screen of the 80x24 size.
func openEnglish(t *testing.T) (*harness, string) {
	t.Helper()
	hs, _ := englishDesk(t, 80, 24)
	hs.openDeskProject("Notes")
	hs.selectTaskNamed("Fix steps")
	return hs, hs.selected()
}

// Deleting a local task or a local project, and putting a deleted one back, ask in
// English and say so in the status; the screens stay in 80x24.
func TestAttackEnglishDeskDeleteAndRestore(t *testing.T) {
	hs, task := openEnglish(t)
	hs.key(" ", "Z")
	onlyData(t, "delete task", hs.pickerText())
	checkScreen(t, "delete task", hs.screen(), 80)
	if s := hs.pickerText(); !strings.Contains(s, "Fix steps") || !strings.Contains(s, "1 subtask") {
		t.Errorf("delete confirm:\n%s", s)
	}
	hs.key("enter") // cancel
	if hs.m.picker != nil {
		t.Fatal("cancel left a picker")
	}
	hs.key(" ", "Z")
	hs.choose("Delete")
	onlyData(t, "delete status", hs.m.status)
	if !strings.Contains(hs.m.status, "Fix steps") {
		t.Errorf("status %q", hs.m.status)
	}
	// 手元の動き: enter on the delete row puts it back
	hs.openDeskActivityScope()
	hs.selectActivity(desk.ActionDeleteTask, 0)
	hs.key("enter")
	onlyData(t, "restore", hs.pickerText())
	checkScreen(t, "restore", hs.screen(), 80)
	hs.choose("Put back")
	onlyData(t, "restored", hs.m.status)
	// putting back what is back already
	hs.selectActivity(desk.ActionDeleteTask, 0)
	hs.key("enter")
	if hs.m.picker != nil {
		hs.choose("Put back")
	}
	onlyData(t, "restored twice", hs.m.status)
	_ = task
}

// Deleting the local project from the sidebar, in English.
func TestAttackEnglishDeskDeleteProject(t *testing.T) {
	hs, _ := englishDesk(t, 80, 24)
	hs.openDeskProject("Notes")
	hs.m.focus = paneSidebar
	hs.key("Z")
	if hs.m.picker == nil {
		hs.key(" ", "Z")
	}
	onlyData(t, "delete project", hs.pickerText())
	checkScreen(t, "delete project", hs.screen(), 80)
	if s := hs.pickerText(); !strings.Contains(s, "Notes") {
		t.Errorf("confirm lacks the name:\n%s", s)
	}
}

// A new project: where it goes, and the prompt's placeholder, in English.
func TestAttackEnglishNewProject(t *testing.T) {
	hs, _ := englishDesk(t, 80, 24)
	hs.key(" ", "N")
	onlyData(t, "new project", hs.pickerText())
	checkScreen(t, "new project", hs.screen(), 80)
	hs.choose(markLocal + " Make it here")
	hs.typeText("Ideas")
	hs.key("enter")
	onlyData(t, "project made", hs.m.status)
	checkScreen(t, "project made", hs.screen(), 80)
}

// The copy's and the move's confirmation, in English; the status names the project.
func TestAttackEnglishCopyAndMove(t *testing.T) {
	hs, _ := englishDesk(t, 80, 24)
	hs.m.selectInList("t1")
	hs.key("u")
	onlyData(t, "copy", hs.pickerText())
	checkScreen(t, "copy", hs.screen(), 80)
	hs.choose("Copy it here (keep it in Asana)")
	onlyData(t, "copied", hs.m.status)
	if !strings.Contains(hs.m.status, markLocal) && !strings.Contains(hs.m.status, "Work notes") {
		t.Errorf("status %q", hs.m.status)
	}
}

// The name copies go to: the stored project's name is used when it was renamed, made in
// Japanese or archived; while there is none, the name made in the language.
func TestAttackDeskDefaultProjectName(t *testing.T) {
	ctx := context.Background()
	hs, st := englishDesk(t, 80, 24)
	q := hs.m.deps.App.Query()
	// not made yet
	for l, want := range map[i18n.Lang]string{i18n.En: desk.DefaultProjectName(i18n.En), i18n.Ja: desk.DefaultProjectName(i18n.Ja)} {
		got, err := q.DeskDefaultProjectName(ctx, l)
		if err != nil || got != want || got == "" {
			t.Errorf("lang %v: %q, %v; want %q", l, got, err, want)
		}
	}
	if got, _ := st.DeskDefaultProjectName(ctx); got != "" {
		t.Errorf("the store names a project that is not made: %q", got)
	}
	me := newDeskWriter(t, st, desk.ByTUI, testNow.Add(-time.Hour))
	g, err := me.d.DefaultProject(ctx)
	if err != nil {
		t.Fatal(err)
	}
	made, _ := q.DeskDefaultProjectName(ctx, i18n.Ja)
	if made != desk.DefaultProjectName(i18n.En) && made != desk.DefaultProjectName(i18n.Ja) {
		t.Errorf("made name %q", made)
	}
	// the stored name wins over the language, also with spaces and Japanese in it
	for _, name := range []string{"Scratch 作業", " padded ", "名前"} {
		n := name
		if err := me.d.UpdateProject(ctx, g, desk.ProjectChanges{Name: &n}); err != nil {
			t.Fatal(err)
		}
		for _, l := range []i18n.Lang{i18n.En, i18n.Ja} {
			got, err := q.DeskDefaultProjectName(ctx, l)
			if err != nil || got != strings.TrimSpace(n) && got != n {
				t.Errorf("renamed %q, lang %v: got %q (%v)", n, l, got, err)
			}
		}
	}
	// deleted: the name is what the next copy would make, in the language
	if _, err := me.d.DeleteProject(ctx, g); err != nil {
		t.Fatal(err)
	}
	if got, _ := st.DeskDefaultProjectName(ctx); got != "" {
		t.Errorf("a deleted default project is still named: %q", got)
	}
	for _, l := range []i18n.Lang{i18n.En, i18n.Ja} {
		if got, err := q.DeskDefaultProjectName(ctx, l); err != nil || got != desk.DefaultProjectName(l) {
			t.Errorf("deleted, lang %v: %q, %v", l, got, err)
		}
	}
}

// The copy's confirmation after the default project was deleted names the new one in the
// language of the TUI.
func TestAttackCopyAfterDefaultDeleted(t *testing.T) {
	ctx := context.Background()
	hs, st := englishDesk(t, 120, 30)
	me := newDeskWriter(t, st, desk.ByTUI, testNow.Add(-time.Hour))
	g, err := me.d.DefaultProject(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := me.d.DeleteProject(ctx, g); err != nil {
		t.Fatal(err)
	}
	hs.m.selectInList("t1")
	hs.key("u")
	s := hs.pickerText()
	if !strings.Contains(s, markLocal+" "+desk.DefaultProjectName(i18n.En)) {
		t.Errorf("confirmation:\n%s", s)
	}
	if i18n.HasJapanese(s) {
		t.Errorf("Japanese:\n%s", s)
	}
}

// The keys that remember the collapsed groups do not depend on the language: the due
// groups and the completed group of My Tasks.
func TestAttackCollapseKeysSameInBothLanguages(t *testing.T) {
	ctx := context.Background()
	hs, _ := englishDesk(t, 80, 24)
	st := hs.m.deps.App
	for _, filter := range []filterMode{filterAll, filterCompleted} {
		sc := scope{kind: scopeMyTasks}
		en, err1 := queryRows(ctx, i18n.En, st, sc, grouping{}, "", filter, "", fieldFilter{}, testNow, nil)
		ja, err2 := queryRows(ctx, i18n.Ja, st, sc, grouping{}, "", filter, "", fieldFilter{}, testNow, nil)
		if err1 != nil || err2 != nil {
			t.Fatalf("%v %v", err1, err2)
		}
		keys := func(rows []row) (out []string) {
			for _, r := range rows {
				if r.task == nil && !r.note {
					out = append(out, r.key)
				}
			}
			return
		}
		ke, kj := keys(en), keys(ja)
		if len(ke) == 0 || strings.Join(ke, "|") != strings.Join(kj, "|") {
			t.Errorf("filter %v: keys differ: %q vs %q", filter, ke, kj)
		}
		for _, r := range en {
			if r.task == nil && !r.note && i18n.HasJapanese(r.header) {
				t.Errorf("English header %q", r.header)
			}
		}
	}
}

// Sending a local task to GitHub, in English: the form, the Status, the confirmation, the
// status line and the refusal while it is on its way; 80x24, no Japanese but the names.
func TestAttackEnglishSendToGitHub(t *testing.T) {
	st, _ := githubSeedWith(t, true)
	i18n.SetDefault(i18n.En) // (the desk names what it makes in the process's language)
	t.Cleanup(func() { i18n.SetDefault(i18n.Ja) })
	me := newDeskWriter(t, st, desk.ByTUI, testNow.Add(-time.Hour))
	notes := me.project("Notes")
	task := me.task(desk.NewTask{ProjectGID: notes, Name: "Fix steps"})
	me.task(desk.NewTask{ParentGID: task, Name: "Write a test"})
	if _, err := me.d.AddComment(context.Background(), task, "found it"); err != nil {
		t.Fatal(err)
	}
	d := onStore(st, Deps{Now: func() time.Time { return testNow }, Lang: i18n.En})
	d.App = d.App.WithDesk(desk.ByTUI, t.TempDir()).
		WithGitHubScope(app.NewGitHubScope([]string{"amasok/1", "amasok/9"}, []string{"amasok/asagao"}, nil))
	testStores.Store(d.App, st)
	h := &harness{t: t, m: New(context.Background(), d)}
	h.send(tea.WindowSizeMsg{Width: 80, Height: 24})
	h.run(h.m.Init())
	h.openDeskProject("Notes")
	h.selectTaskNamed("Fix steps")
	h.key("u")
	step := func(name string) {
		t.Helper()
		onlyData(t, name, h.pickerText(), "見積もり", "新居プロジェクト")
		checkScreen(t, name, strings.ReplaceAll(h.screen(), "新居プロジェクト", ""), 80)
	}
	step("destinations")
	h.choose(markGitHub + " amasok/1 asagao")
	step("form")
	h.choose("Issue  amasok/asagao")
	step("status")
	h.choose("Todo")
	step("confirm")
	if s := h.pickerText(); !strings.Contains(s, "Send it to GitHub?") || !strings.Contains(s, "Form  Issue (amasok/asagao)") {
		t.Errorf("confirm:\n%s", s)
	}
	h.choose("Send")
	onlyData(t, "status", h.m.status)
	if !strings.HasPrefix(h.m.status, "Sending to GitHub: Fix steps") {
		t.Errorf("status %q", h.m.status)
	}
	h.run(h.m.reloadShown())
	h.selectTaskNamed("Fix steps")
	h.key("u")
	onlyData(t, "refusal", h.m.status)
	checkScreen(t, "refusal", h.screen(), 80)
	if h.m.picker != nil || h.m.status != tDeskSendingGitHub.In(i18n.En) {
		t.Errorf("u while sent: %q", h.m.status)
	}
}

// A send that cannot go (another process sent the task while the picker was open) says
// why in English.
func TestAttackEnglishSendFails(t *testing.T) {
	hs, st := englishDesk(t, 80, 24)
	hs.openDeskProject("Notes")
	hs.selectTaskNamed("Fix steps")
	task := hs.selected()
	hs.key("u")
	hs.choose("Moving")
	other := newDeskWriter(t, st, "mcp:claude-code", testNow)
	if _, err := other.d.Send(context.Background(), app.DeskSendInput{GID: task, Project: "p1"}, nil); err != nil {
		t.Fatal(err)
	}
	hs.choose("Furniture")
	onlyData(t, "send error", hs.m.status)
	if hs.m.picker != nil {
		onlyData(t, "send error picker", hs.pickerText())
	}
	checkScreen(t, "send error", hs.screen(), 80)
}

var _ = readmodel.ErrDeskSending
