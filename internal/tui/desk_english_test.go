package tui

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/amasok/asagao/internal/domain/desk"
	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/readmodel"
	"github.com/amasok/asagao/internal/store"
)

// englishDesk is asciiStore with local-only data (a project Notes with a task, its
// subtask and a comment, made by the TUI; a task an agent made), opened in English on a
// w x h screen.
func englishDesk(t *testing.T, w, h int) (*harness, *store.Store) {
	t.Helper()
	st := asciiStore(t)
	ctx := context.Background()
	// the desk names what it makes (the first section) in the process's language
	i18n.SetDefault(i18n.En)
	t.Cleanup(func() { i18n.SetDefault(i18n.Ja) })
	me := newDeskWriter(t, st, desk.ByTUI, testNow.Add(-time.Hour))
	notes := me.project("Notes")
	task := me.task(desk.NewTask{ProjectGID: notes, Name: "Fix steps"})
	me.task(desk.NewTask{ParentGID: task, Name: "Write a test"})
	if _, err := me.d.AddComment(ctx, task, "found it"); err != nil {
		t.Fatal(err)
	}
	ai := newDeskWriter(t, st, "mcp:claude-code", testNow.Add(-2*time.Minute))
	ai.task(desk.NewTask{ProjectGID: notes, Name: "Draft"})
	d := onStore(st, Deps{Now: func() time.Time { return testNow }, Lang: i18n.En})
	d.App = d.App.WithDesk(desk.ByTUI, t.TempDir())
	testStores.Store(d.App, st)
	hs := &harness{t: t, m: New(ctx, d)}
	hs.send(tea.WindowSizeMsg{Width: w, Height: h})
	hs.run(hs.m.Init())
	return hs, st
}

// openDeskActivity opens ローカルの動き from the sidebar.
func (h *harness) openDeskActivityScope() {
	h.t.Helper()
	for i, s := range h.m.scopes {
		if s.kind == scopeDeskActivity {
			h.m.focus = paneSidebar
			h.run(h.m.moveScope(i - h.m.scopeCursor))
			h.key("l")
			return
		}
	}
	h.t.Fatalf("no ローカルの動き in the sidebar: %+v", h.m.scopes)
}

// checkPicker fails when the open picker says something in Japanese.
func checkPicker(t *testing.T, name string, h *harness) {
	t.Helper()
	if s := h.pickerText(); i18n.HasJapanese(s) {
		t.Errorf("%s: Japanese in the English picker:\n%s", name, s)
	}
}

// In English, the desk's screens (its list, a local task's detail, ローカルの動き, sending a
// local task and the outbox after it, copying an Asana task) fit 80x24 and have no
// Japanese (段 10).
func TestTUIEnglishDeskScreens(t *testing.T) {
	const w, h = 80, 24
	t.Run("list", func(t *testing.T) {
		hs, _ := englishDesk(t, w, h)
		hs.openDeskProject("Notes")
		s := hs.screen()
		checkScreen(t, "list", s, w)
		for _, want := range []string{markLocal + " Notes", "2 tasks", "AI·2m"} {
			if !strings.Contains(s, want) {
				t.Errorf("the list lacks %q:\n%s", want, s)
			}
		}
	})
	t.Run("sidebar", func(t *testing.T) {
		hs, _ := englishDesk(t, 140, 30)
		s := strings.Join(hs.sidebar(), "\n")
		for _, want := range []string{deskSectionTitle(i18n.En), deskActivity(i18n.En)} {
			if !strings.Contains(s, want) {
				t.Errorf("the sidebar lacks %q:\n%s", want, s)
			}
		}
		if i18n.HasJapanese(s) {
			t.Errorf("Japanese in the English sidebar:\n%s", s)
		}
	})
	t.Run("detail", func(t *testing.T) {
		hs, _ := englishDesk(t, w, h)
		hs.openDeskProject("Notes")
		hs.selectTaskNamed("Fix steps")
		hs.key("enter")
		s := hs.screen()
		checkScreen(t, "detail", s, w)
		if !strings.Contains(s, "Subtasks 0/1") {
			t.Errorf("the detail lacks its subtasks:\n%s", s)
		}
		wide, _ := englishDesk(t, 140, 30)
		wide.openDeskProject("Notes")
		wide.selectTaskNamed("Fix steps")
		if s := wide.screen(); !strings.Contains(s, "Local only") || i18n.HasJapanese(s) {
			t.Errorf("the pane of the detail lacks its head:\n%s", s)
		}
	})
	t.Run("activity", func(t *testing.T) {
		hs, _ := englishDesk(t, w, h)
		hs.openDeskActivityScope()
		s := hs.screen()
		checkScreen(t, "activity", s, w)
		if !strings.Contains(s, "Draft") {
			t.Errorf("the activity lacks the agent's task:\n%s", s)
		}
	})
	t.Run("send and the outbox", func(t *testing.T) {
		hs, _ := englishDesk(t, w, h)
		hs.openDeskProject("Notes")
		hs.selectTaskNamed("Fix steps")
		hs.key("m", "u")
		checkPicker(t, "where to", hs)
		hs.choose("Moving")
		checkPicker(t, "section", hs)
		hs.choose("Furniture")
		checkPicker(t, "send", hs)
		checkScreen(t, "send", hs.screen(), w)
		s := hs.pickerText()
		for _, want := range []string{"Send it to Asana", "Moving › Furniture", "1 subtask", "1 comment",
			tDeskSendVisible.In(i18n.En), "Send it with its 1 comment"} {
			if !strings.Contains(s, want) {
				t.Errorf("the confirmation lacks %q:\n%s", want, s)
			}
		}
		hs.choose("Send")
		if i18n.HasJapanese(hs.m.status) || !strings.HasPrefix(hs.m.status, "Sending to Asana: Fix steps → Moving") {
			t.Errorf("status %q", hs.m.status)
		}
		hs.openTab(sectionUnsent)
		s = hs.screen()
		checkScreen(t, "outbox", s, w)
		if !strings.Contains(s, "Fix steps") || strings.Contains(s, tOutboxEmpty.In(i18n.En)) {
			t.Errorf("the outbox is not open with the send queued:\n%s", s)
		}
	})
	t.Run("copy", func(t *testing.T) {
		hs, _ := englishDesk(t, w, h)
		hs.m.selectInList("t1")
		hs.key("m", "l")
		checkPicker(t, "copy", hs)
		checkScreen(t, "copy", hs.screen(), w)
		// no local project for copies yet: the one it makes, named in the display language
		if s := hs.pickerText(); !strings.Contains(s, "\"Buy a sofa\" → "+markLocal+" Work notes") || !strings.Contains(s, "Not copied: assignee") {
			t.Errorf("the copy's confirmation:\n%s", s)
		}
	})
}

// The local project copies go to is named as it is stored (10.1): made in Japanese, or
// renamed, it keeps that name in an English TUI, in the confirmation and the status.
func TestDeskCopyNamesTheStoredProject(t *testing.T) {
	hs, st := englishDesk(t, 120, 30)
	ctx := context.Background()
	me := newDeskWriter(t, st, desk.ByTUI, testNow.Add(-time.Hour))
	g, err := me.d.DefaultProject(ctx)
	if err != nil {
		t.Fatal(err)
	}
	name := "Scratch 作業"
	if err := me.d.UpdateProject(ctx, g, desk.ProjectChanges{Name: &name}); err != nil {
		t.Fatal(err)
	}
	hs.m.selectInList("t1")
	hs.key("m", "l")
	if s := hs.pickerText(); !strings.Contains(s, markLocal+" "+name) || strings.Contains(s, "Work notes") {
		t.Errorf("the confirmation does not name %q:\n%s", name, s)
	}
	hs.choose("Copy it here (keep it in Asana)")
	if want := "Copied here: Buy a sofa (" + name + ")"; !strings.HasPrefix(hs.m.status, want) {
		t.Errorf("status %q, want %q", hs.m.status, want)
	}
}

// The desk's errors and the footer's notice of what others changed are said in English
// (errText takes the language; the sync is told by value, not by its Japanese name).
func TestDeskWordsInEnglish(t *testing.T) {
	en := i18n.En
	sending := errors.Join(errors.New("local task desk:01 (local:01)"), readmodel.ErrDeskSending)
	for _, err := range []error{sending, deskDeleteErr(sending), readmodel.ErrDeskExists,
		&readmodel.DeskCopySendingError{GID: "local:01", Desk: "desk:01"}} {
		if got := errText(en, err); i18n.HasJapanese(got) || got == "" {
			t.Errorf("errText(%v) = %q", err, got)
		}
	}
	acts := []readmodel.DeskActivity{
		{ID: 4, By: desk.BySystem, Action: string(desk.ActionUpdateTask), TargetGID: "desk:3"},
		{ID: 3, By: desk.ByCLI, Action: string(desk.ActionUpdateTask), TargetGID: "desk:2"},
		{ID: 2, By: "mcp:claude-code", Action: string(desk.ActionUpdateTask), TargetGID: "desk:1"},
		{ID: 1, By: "mcp:claude-code", Action: string(desk.ActionCreateTask), TargetGID: "desk:0"},
	}
	if got, want := deskNotice(en, acts, 0), "AI changed 2 local tasks, CLI 1. The sync changed 1 local task"; got != want {
		t.Errorf("deskNotice = %q, want %q", got, want)
	}
	if got, want := deskNotice(i18n.Ja, acts, 0), "AI がローカルのタスクを 2 件、CLI が 1 件変えました。同期でローカルのタスクが 1 件変わりました"; got != want {
		t.Errorf("deskNotice (ja) = %q, want %q", got, want)
	}
}
