package tui

import (
	"context"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/amasok/asagao/internal/domain/desk"
	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/readmodel"
	"github.com/amasok/asagao/internal/settings"
)

// What the review of the write windows (Issue #326) found.

// editing opens the board's screen with an editor that does edit.
func editing(t *testing.T, edit func(string) string) *harness {
	t.Helper()
	return verbsHarness(t, i18n.Ja, settings.KeymapVerbs, 160, 40, Deps{RunEditor: fakeEditor(t, edit)})
}

// keptFile is the text of the file h's screen says something is kept in.
func keptFile(t *testing.T, said string) string {
	t.Helper()
	path := regexp.MustCompile(`/\S+\.md`).FindString(said)
	if path == "" {
		t.Fatalf("no file is said: %q", said)
	}
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.Remove(path) })
	return string(b)
}

// With notes that are too long no task is made, in Asana or here: they are kept in a file,
// and the window is open again with the name (Issue #393).
func TestWriteEditorKeepsNotesTooLong(t *testing.T) {
	t.Parallel()
	long := strings.Repeat("長", 65001)
	for where, keys := range map[string][]string{"asana": {"a"}, "here": {"a", "tab", "tab"}} {
		st := boardStore(t)
		h := verbsOn(t, st, i18n.Ja, settings.KeymapVerbs, 160, 40, Deps{RunEditor: fakeEditor(t, func(s string) string { return s + "\n" + long + "\n" })})
		h.key(keys...)
		h.typeText("計測")
		h.send(ctrl('e'))
		if got := keptFile(t, h.m.status); !strings.Contains(got, long) || !strings.Contains(got, "計測") {
			t.Errorf("%s: kept %d bytes", where, len(got))
		}
		if !strings.Contains(h.m.status, "長すぎます") || h.m.prompt.input.Value() != "計測" {
			t.Errorf("%s: said %q, typed %q", where, h.m.status, h.m.prompt.input.Value())
		}
		leftIsSaid(t, h)
		here, err := st.DeskTasks(context.Background(), readmodel.TaskFilter{})
		made := slices.ContainsFunc(here, func(t readmodel.TaskSummary) bool { return t.Name == "計測" })
		if err != nil || made || len(h.ops()) != 0 {
			t.Errorf("%s: a task was made: here %v, %d entries, %v", where, made, len(h.ops()), err)
		}
	}
}

// The name a copy is first given fits, however long the original's (Issue #393).
func TestDuplicateOfALongName(t *testing.T) {
	t.Parallel()
	h := verbsJa(t, 160, 40)
	task := h.m.actionTask()
	if task == nil {
		t.Fatal("no task")
	}
	task.Name = strings.Repeat("名", 1024)
	h.key(" ", "t", "d")
	got := h.m.prompt.input.Value()
	if n := len([]rune(got)); h.m.prompt.mode != promptDuplicate || n != 1024 || !strings.HasSuffix(got, "名… のコピー") {
		t.Errorf("mode %v, %d characters, %q", h.m.prompt.mode, n, got[max(0, len(got)-40):])
	}
}

// Where it is kept is read whole on the screen, however long the name and the path are:
// when the notes were not saved, and when nothing was made.
func TestWriteEditorKeptFileIsSeen(t *testing.T) { // (not parallel: TMPDIR)
	tmp := filepath.Join(t.TempDir(), strings.Repeat("d", 30))
	if err := os.Mkdir(tmp, 0o700); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{strings.Repeat("名", 30), strings.Repeat("名", 1025)} {
		for _, w := range []int{160, 60} {
			h := verbsHarness(t, i18n.Ja, settings.KeymapVerbs, w, 40, Deps{RunEditor: fakeEditor(t, func(s string) string { return s + "\n" + strings.Repeat("長", 65001) + "\n" })})
			t.Setenv("TMPDIR", tmp)
			h.key("a", "tab", "tab")
			h.send(tea.PasteMsg{Content: name})
			h.send(ctrl('e'))
			var seen strings.Builder // the window's lines, joined
			for l := range strings.SplitSeq(h.screen(), "\n") {
				seen.WriteString(strings.Join(strings.Fields(strings.Trim(l, "│ ")), ""))
			}
			path := regexp.MustCompile(`/\S+\.md`).FindString(h.m.status)
			// (60 wide the window is the whole line; wider, the panes are beside it)
			if path == "" || w == 60 && !strings.Contains(seen.String(), path) || !strings.Contains(h.screen(), filepath.Base(path)[len("asagao-task-"):]) {
				t.Errorf("%d letters, %d wide: %q is not whole on\n%s", len([]rune(name)), w, path, h.screen())
			}
		}
	}
}

// When the place is gone meanwhile, the file of what was written is said.
func TestWriteEditorPlaceGoneSaysFile(t *testing.T) {
	t.Parallel()
	h := editing(t, func(s string) string { return s + "\n本文です\n" })
	h.key("a")
	h.typeText("直す")
	h.m.prompt.openScope.project = "gone"
	h.send(ctrl('e'))
	if len(h.ops()) != 0 || h.m.prompt.input.Value() != "直す" {
		t.Fatalf("ops %+v, typed %q", h.ops(), h.m.prompt.input.Value())
	}
	if got := keptFile(t, h.m.prompt.notice); !strings.Contains(got, "本文です") {
		t.Errorf("kept %q", got)
	}
}

// The calendar's day is a task's, not a subtask's, in the editor too.
func TestWriteEditorSubtaskHasNoCalendarDay(t *testing.T) {
	t.Parallel()
	var seen string
	h := editing(t, func(s string) string { seen = s; return s })
	h.key("a")
	h.m.prompt.due = "2026-12-24"
	h.typeText("一つ")
	h.send(ctrl('e'))
	if !strings.Contains(seen, "2026-12-24") {
		t.Errorf("a task's file lacks the day:\n%s", seen)
	}
	h.key("tab")
	h.send(ctrl('e'))
	if strings.Contains(seen, "2026-12-24") {
		t.Errorf("a subtask's file has the day:\n%s", seen)
	}
}

// Keys and pastes before the editor is up do nothing: one task, one comment.
func TestWriteEditorOpeningTakesNoKeys(t *testing.T) {
	t.Parallel()
	for _, key := range []string{"a", "c"} {
		runs := 0
		h := editing(t, func(s string) string { runs++; return s + "\n足した\n" })
		h.key(key)
		h.typeText("一度だけ")
		_, editor := h.m.Update(ctrl('e'))
		_, enter := h.m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
		_, again := h.m.Update(ctrl('e'))
		_, paste := h.m.Update(tea.PasteMsg{Content: "x"})
		for _, cmd := range []tea.Cmd{enter, again, paste, editor} {
			h.run(cmd)
		}
		if n := len(h.ops()); n != 1 || runs != 1 {
			t.Errorf("%s: %d ops, the editor ran %d times", key, n, runs)
		}
		if h.m.prompt.opening {
			t.Errorf("%s: still opening", key)
		}
	}
}

// What is pasted has no character that reorders or hides text; its newlines stay in a
// comment, however the terminal sends them.
func TestWritePasteIsSafe(t *testing.T) {
	t.Parallel()
	h := verbsJa(t, 160, 40)
	for _, key := range []string{"a", "c"} {
		h.key(key)
		h.send(tea.PasteMsg{Content: "前\u202e後\u2066\x1b[31m\r\n次\r終"})
		got := h.m.typedText()
		if strings.ContainsAny(got, "\u202e\u2066\x1b\r") || strings.ContainsAny(h.screen(), "\u202e\u2066") {
			t.Errorf("%s: %q", key, got)
		}
		if key == "c" && strings.Count(got, "\n") != 2 {
			t.Errorf("newlines: %q", got)
		}
		h.key("esc", "esc")
	}
}

// The window leaves the task selected in sight, and the comment's says which it is.
func TestWriteWindowShowsItsTask(t *testing.T) {
	t.Parallel()
	for _, w := range []int{160, 90} {
		h := verbsJa(t, w, 40)
		for _, name := range []string{"ログイン画面の文言を直す", "トップページの案を決める", "404 のページを作る"} {
			for _, key := range []string{"a", "c"} {
				h.selectTaskNamed(name)
				h.key(key)
				s := h.screen()
				bar := false
				for l := range strings.SplitSeq(s, "\n") {
					bar = bar || strings.Contains(l, selectedBar) && strings.Contains(l, name)
				}
				if !bar {
					t.Errorf("%d %s: %s is hidden:\n%s", w, key, name, s)
				}
				if key == "c" && !strings.Contains(s, name+" ─╮") {
					t.Errorf("%d: the window does not name %s:\n%s", w, name, s)
				}
				h.key("esc")
			}
		}
	}
}

// It stays where it is as tasks are added behind it.
func TestWriteWindowStaysPut(t *testing.T) {
	t.Parallel()
	h := verbsJa(t, 160, 40)
	h.key("a")
	at := func() int { return strings.Index(h.screen(), "╭ 足す") }
	before := at()
	h.typeText("一つ目")
	h.key("enter")
	if before < 0 || strings.Count(h.screen()[:at()], "\n") != strings.Count(h.screen()[:before], "\n") {
		t.Errorf("moved from %d to %d", before, at())
	}
}

// On a low screen the last thing said is not cut off.
func TestWriteWindowLowKeepsWhatIsSaid(t *testing.T) {
	t.Parallel()
	for _, height := range []int{8, 9, 10, 12} {
		for _, key := range []string{"a", "c"} {
			h := verbsJa(t, 160, height)
			h.key(key)
			h.typeText("書きかけ")
			h.key("esc")
			if s := h.screen(); !strings.Contains(s, "もう一度 esc で捨てます") {
				t.Errorf("%s, %d high:\n%s", key, height, s)
			}
		}
	}
}

// The answer to what a closed window had typed is not the next window's.
func TestWritePreviewOfAClosedWindow(t *testing.T) {
	t.Parallel()
	h := verbsJa(t, 160, 40)
	h.key("a")
	_, old := h.m.Update(tea.PasteMsg{Content: "前の @佐藤"})
	h.key("esc", "esc", "a")
	_, next := h.m.Update(tea.PasteMsg{Content: "次の"})
	h.run(next)
	h.run(old)
	if a := h.m.prompt.preview.Assignee; a != nil {
		t.Errorf("the closed window's assignee: %+v", a)
	}
}

// In a local project, what is typed under a task of Asana's put there stays local; the ⌂
// screen's subtask too, by enter and by the editor.
func TestWriteLocalSubtaskNeverToAsana(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	st := fixtureStore(t)
	h := &harness{t: t}
	d := onStore(st, Deps{Lang: i18n.Ja, Keymap: settings.KeymapVerbs, RunEditor: fakeEditor(t, func(s string) string { return s + "\n内緒の本文\n" })})
	d.App = d.App.WithDesk(desk.ByTUI, t.TempDir())
	testStores.Store(d.App, st)
	p, err := d.App.Desk(time.Now).CreateProject(ctx, desk.NewProject{Name: "控え"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := d.App.Desk(time.Now).LinkTasks(ctx, []string{"t1"}, p, ""); err != nil {
		t.Fatal(err)
	}
	h.m = New(ctx, d)
	h.send(tea.WindowSizeMsg{Width: 160, Height: 40})
	h.run(h.m.Init())
	h.openScopeOf(p)
	h.m.selectInList("t1")
	h.key("a", "tab")
	if s := h.screen(); !strings.Contains(s, "[⌂ サブタスク]") {
		t.Errorf("the tab:\n%s", s)
	}
	h.typeText("内緒 一")
	h.key("enter")
	h.typeText("内緒 二")
	h.send(ctrl('e'))
	h.key("esc")
	h.m.selectInList("t1")
	h.key("enter", "]", "]", "a")
	if h.m.prompt.mode != promptAnchorSubtask {
		t.Fatalf("the ⌂ screen: mode %v", h.m.prompt.mode)
	}
	h.typeText("内緒 三")
	h.send(ctrl('e'))
	if ops := h.ops(); len(ops) != 0 {
		t.Fatalf("queued for Asana: %+v", ops)
	}
	a, err := st.DeskAnchored(ctx, "t1", 10)
	if err != nil || len(a.Subtasks) != 3 {
		t.Errorf("local subtasks %+v, %v (status %q)", a.Subtasks, err, h.m.status)
	}
}

// The ⌂ screen of a task, in a project of Asana's: its subtask written in the editor is not
// made in that project.
func TestWriteAnchorEditorNotInAsana(t *testing.T) {
	t.Parallel()
	h := editing(t, func(s string) string { return s + "\n内緒の本文\n" })
	h.key("enter", "tab", "tab", "a")
	h.typeText("内緒")
	h.send(ctrl('e'))
	a, err := storeOf(h.m).DeskAnchored(context.Background(), "login", 10)
	if ops := h.ops(); len(ops) != 0 || err != nil || len(a.Subtasks) != 1 || a.Subtasks[0].Name != "内緒" {
		t.Errorf("ops %+v, local %+v, %v (status %q)", ops, a.Subtasks, err, h.m.status)
	}
}

// a on the calendar adds with its day as the due date, and says so.
func TestAddOnCalendarSaysItsDay(t *testing.T) {
	t.Parallel()
	h := verbsJa(t, 160, 40)
	h.key("v", "4")
	if !h.m.calendarActive() {
		t.Fatal("no calendar")
	}
	h.key("a")
	if s := h.screen(); !strings.Contains(s, "期日      今日 12/22 (火)") {
		t.Errorf("the calendar's day is not said:\n%s", s)
	}
}

// Y, which confirms a change of the marked tasks, is dropped right after the question too.
func TestVerbsConfirmSettlesY(t *testing.T) {
	t.Parallel()
	h := verbsJa(t, 160, 40)
	h.key("*", "x")
	if h.m.bulkAsk == nil {
		t.Fatal("nothing asked")
	}
	h.key("Y")
	if h.m.bulkAsk == nil || len(h.ops()) != 0 {
		t.Errorf("Y went through at once: %+v", h.ops())
	}
}
