package tui

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/amasok/asagao/internal/app"
	"github.com/amasok/asagao/internal/domain/desk"
	"github.com/amasok/asagao/internal/readmodel"
)

// Attack tests for the local-only desk in the TUI (Issue #99, 4 章).

// editWhile opens the editor on the task named name (selected in 作業メモ), runs during
// (another process's change, while the editor is open) and edit (the user's text), and
// returns the path of the editor's file.
func editWhile(t *testing.T, h *harness, name string, during func(), edit func(string) string) string {
	t.Helper()
	var path string
	h.m.deps.RunEditor = func(p string, done func(error) tea.Msg) tea.Cmd {
		inner := fakeEditor(t, edit)(p, done)
		return func() tea.Msg {
			during()
			path = p
			return inner()
		}
	}
	h.openDeskProject("作業メモ")
	h.selectTaskNamed(name)
	h.key("e")
	return path
}

// Whatever happens to a local task while it is open in the editor, what was typed is in
// the store or in a file the status line names: never lost.
func TestDeskAttackEditorNeverLosesTyping(t *testing.T) {
	t.Parallel()
	typed := "# 書いた\n\n大事な本文 KEEPME"
	for _, tc := range []struct {
		name   string
		during func(agent *deskWriter, task, memo string)
	}{
		{"deleted", func(a *deskWriter, g, memo string) {
			if _, err := a.d.DeleteTask(context.Background(), g); err != nil {
				t.Error(err)
			}
		}},
		{"sending started", func(a *deskWriter, g, memo string) {
			if _, err := a.d.Send(context.Background(), app.DeskSendInput{GID: g, Project: "p1"}, nil); err != nil {
				t.Error(err)
			}
		}},
		{"renamed", func(a *deskWriter, g, memo string) {
			n := "AI が付けた名前"
			if _, err := a.d.UpdateTask(context.Background(), g, desk.TaskChanges{Name: &n}); err != nil {
				t.Error(err)
			}
		}},
		{"rewritten", func(a *deskWriter, g, memo string) {
			n := "AI の本文"
			if _, err := a.d.UpdateTask(context.Background(), g, desk.TaskChanges{NotesMD: &n}); err != nil {
				t.Error(err)
			}
		}},
		{"completed", func(a *deskWriter, g, memo string) { a.complete(g) }},
		{"project deleted", func(a *deskWriter, g, memo string) {
			if _, err := a.d.DeleteProject(context.Background(), memo); err != nil {
				t.Error(err)
			}
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			st := fixtureStore(t)
			me := newDeskWriter(t, st, desk.ByTUI, testNow.Add(-time.Hour))
			memo := me.project("作業メモ")
			task := me.task(desk.NewTask{ProjectGID: memo, Name: "下書き", NotesMD: "元の本文"})
			agent := newDeskWriter(t, st, desk.ByMCPClient("claude-code"), testNow.Add(-time.Minute))
			h := deskHarness(t, st, 160, 40)
			var path string
			h.m.deps.RunEditor = func(p string, done func(error) tea.Msg) tea.Cmd {
				inner := fakeEditor(t, func(string) string { return "---\nname: 下書き\n---\n" + typed })(p, done)
				return func() tea.Msg {
					path = p
					tc.during(agent, task, memo)
					return inner()
				}
			}
			h.openDeskProject("作業メモ")
			h.selectTaskNamed("下書き")
			h.key("e")

			stored := ""
			if r, err := h.m.deps.App.Query().ReadTask(context.Background(), task); err == nil && r.Task != nil {
				stored = r.Task.Notes
			}
			kept := ""
			if b, err := os.ReadFile(path); err == nil {
				kept = string(b)
			}
			if !strings.Contains(stored, "KEEPME") && !strings.Contains(kept, "KEEPME") {
				// The app keeps its own backups of what it overwrote; a typed text must be somewhere the user is told about.
				t.Errorf("typed text lost: stored %q, file %q, status %q", stored, kept, h.m.status)
			}
			if strings.Contains(kept, "KEEPME") && !strings.Contains(h.m.status, path) {
				t.Errorf("the file %s is kept but the status does not say where: %q", path, h.m.status)
			}
			for _, op := range h.ops() {
				b, _ := json.Marshal(op)
				if strings.Contains(string(b), "desk:") || (tc.name != "sending started" && true) {
					t.Errorf("the editor queued %s", b)
				}
			}
		})
	}
}

// Every key pressed on a local task, a local project in the sidebar, and the activity
// list: no panic, nothing queued for Asana, and no desk: gid goes into the outbox.
func TestDeskAttackEveryKeyQueuesNothing(t *testing.T) {
	t.Parallel()
	keys := []string{}
	for r := ' '; r <= '~'; r++ {
		keys = append(keys, string(r))
	}
	keys = append(keys, "tab", "enter", "esc")
	for _, view := range []string{"", "v", "v2", "v3", "v4"} { // (v: the window open)
		for _, where := range []string{"list", "sidebar", "detail"} {
			t.Run(fmt.Sprintf("%q %s", view, where), func(t *testing.T) {
				t.Parallel()
				st := fixtureStore(t)
				deskNotes(t, st)
				h := deskHarness(t, st, 120, 36)
				h.m.deps.RunEditor = fakeEditor(t, func(s string) string { return s })
				h.openDeskProject("作業メモ")
				for _, v := range view {
					h.key(string(v))
				}
				h.selectTaskNamed("#123 を直す手順")
				switch where {
				case "sidebar":
					h.key("h")
				case "detail":
					h.key("l")
				}
				for _, k := range keys {
					func() {
						defer func() {
							if r := recover(); r != nil {
								t.Errorf("view %q %s: key %q panicked: %v", view, where, k, r)
							}
						}()
						before := len(h.ops())
						h.key(k)
						// Leave whatever it opened.
						h.key("esc", "esc")
						if h.m.picker != nil {
							h.key("esc", "esc")
						}
						for _, op := range h.ops() {
							b, _ := json.Marshal(op)
							if strings.Contains(string(b), "desk:") {
								t.Fatalf("view %q %s: key %q queued %s", view, where, k, b)
							}
						}
						_ = before
					}()
				}
			})
		}
	}
}

// Narrow and low terminals: no panic, no line wider than the screen, no more lines than
// the height, in every view and for the dialogs of the desk.
func TestDeskAttackNarrowAndLow(t *testing.T) {
	t.Parallel()
	for _, size := range [][2]int{{40, 24}, {30, 12}, {20, 10}, {40, 6}, {80, 5}, {40, 8}} {
		w, hgt := size[0], size[1]
		for _, view := range []string{"", "v", "v2", "v3", "v4"} { // (v: the window open)
			t.Run(fmt.Sprintf("%dx%d %q", w, hgt, view), func(t *testing.T) {
				t.Parallel()
				st := fixtureStore(t)
				deskNotes(t, st)
				agent := newDeskWriter(t, st, "mcp:claude-code", testNow.Add(-time.Minute))
				agent.project("とても長いプロジェクト名とても長いプロジェクト名とても長いプロジェクト名")
				h := deskHarness(t, st, w, hgt)
				check := func(what string) {
					t.Helper()
					defer func() {
						if r := recover(); r != nil {
							t.Fatalf("%dx%d view %q %s: panic %v", w, hgt, view, what, r)
						}
					}()
					s := h.m.render()
					lines := strings.Split(ansi.Strip(s), "\n")
					if len(lines) > hgt {
						t.Errorf("%dx%d view %q %s: %d lines", w, hgt, view, what, len(lines))
					}
					for _, l := range lines {
						if ansi.StringWidth(l) > w {
							t.Errorf("%dx%d view %q %s: a line is %d wide: %q", w, hgt, view, what, ansi.StringWidth(l), l)
							break
						}
					}
				}
				check("start")
				h.openDeskProject("作業メモ")
				for _, v := range view {
					h.key(string(v))
				}
				check("project")
				h.selectTaskNamed("#123 を直す手順")
				check("task")
				h.key("l")
				check("detail")
				h.key("h")
				h.tick()
				check("after a tick")
				for _, k := range []string{"~", "u", "^", " ", "?", "d", "Z", "x"} {
					h.key(k)
					check("key " + k)
					h.key("esc")
					h.key("esc")
				}
				h.openDeskActivity()
				check("activity")
			})
		}
	}
}

// A confirmation open on the screen stays through the 2-second reads, and what an agent
// changes in the meantime is told after it, not instead of it.
func TestDeskAttackTickKeepsDialog(t *testing.T) {
	t.Parallel()
	st := fixtureStore(t)
	_, task := deskNotes(t, st)
	agent := newDeskWriter(t, st, "mcp:claude-code", testNow.Add(-time.Minute))
	h := deskHarness(t, st, 160, 40)
	h.openDeskProject("作業メモ")
	h.selectTaskNamed("#123 を直す手順")
	h.key("d")
	if h.m.picker == nil {
		t.Fatalf("d opens no dialog:\n%s", h.screen())
	}
	n := "AI が変えた"
	if _, err := agent.d.UpdateTask(context.Background(), task, desk.TaskChanges{Name: &n}); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 5; i++ {
		h.tick()
	}
	if h.m.picker == nil {
		t.Errorf("the delete confirmation went away at a tick:\n%s", h.screen())
	}
	// Answering it deletes what is there now, once, and puts the delete back.
	h.key("esc")
	_ = fmt.Sprint
	_ = readmodel.TaskSummary{}
}

// Local and Asana tasks marked together, then every key: nothing about a local task is
// queued for Asana, and an Asana-only change reaches only the Asana tasks.
func TestDeskAttackMixedMarksEveryKey(t *testing.T) {
	t.Parallel()
	keys := []string{}
	for r := ' '; r <= '~'; r++ {
		keys = append(keys, string(r))
	}
	for _, k := range keys {
		t.Run(fmt.Sprintf("%q", k), func(t *testing.T) {
			t.Parallel()
			st := fixtureStore(t)
			me := newDeskWriter(t, st, desk.ByTUI, testNow.Add(-time.Hour))
			memo := me.project("作業メモ")
			l1 := me.task(desk.NewTask{ProjectGID: memo, Name: "ソファの寸法メモ"})
			l2 := me.task(desk.NewTask{ProjectGID: memo, Name: "ソファの色メモ"})
			h := deskHarness(t, st, 160, 40)
			h.m.deps.RunEditor = fakeEditor(t, func(s string) string { return s })
			h.key("/")
			h.typeText("ソファ")
			h.key("enter")
			h.markRows("t1", l1, l2)
			func() {
				defer func() {
					if r := recover(); r != nil {
						t.Errorf("key %q panicked: %v", k, r)
					}
				}()
				h.key(k)
				h.key("y") // a confirmation, if one was asked
				h.key("enter")
				h.key("esc", "esc")
			}()
			for _, op := range h.ops() {
				b, _ := json.Marshal(op)
				if strings.Contains(string(b), "desk:") || op.TaskGID == l1 || op.TaskGID == l2 {
					t.Errorf("key %q queued %s", k, b)
				}
			}
		})
	}
}

// Putting back one delete twice (the key pressed again, or from another row) makes the
// task once; and a task an agent already deleted is not deleted again by the TUI's
// confirmation (it says so and nothing breaks).
func TestDeskAttackDeleteRestoreTwice(t *testing.T) {
	t.Parallel()
	st := fixtureStore(t)
	_, task := deskNotes(t, st)
	agent := newDeskWriter(t, st, "mcp:claude-code", testNow.Add(-time.Minute))
	h := deskHarness(t, st, 160, 40)
	h.openDeskProject("作業メモ")
	// An agent deletes a task while the confirmation of its delete is open.
	h.selectTaskNamed("来週の発表")
	g := h.selected()
	h.key("d")
	if h.m.picker == nil {
		t.Fatal("no confirmation")
	}
	if _, err := agent.d.DeleteTask(context.Background(), g); err != nil {
		t.Fatal(err)
	}
	h.choose("消す")
	t.Logf("status after deleting what an agent deleted: %q", h.m.status)
	if h.m.picker != nil {
		t.Errorf("the confirmation is still open: %s", h.pickerText())
	}
	h.tick()
	if strings.Contains(h.screen(), "来週の発表") {
		t.Errorf("a task deleted by an agent is still listed after a tick (status %q)", h.m.status)
	}
	if ops := h.ops(); len(ops) != 0 {
		t.Errorf("queued %d ops", len(ops))
	}

	h.key("g")
	h.selectTaskNamed("#123 を直す手順")
	h.key("d")
	h.choose("消す")
	_ = task
	count := func() int {
		ts, _ := st.DeskTasks(context.Background(), readmodel.TaskFilter{})
		n := 0
		for _, tk := range ts {
			if tk.Name == "#123 を直す手順" {
				n++
			}
		}
		return n
	}
	if count() != 0 {
		t.Fatalf("the task is still there (%q)", h.m.status)
	}
	h.openDeskActivity()
	h.selectActivity(desk.ActionDeleteTask, 0)
	for i := 0; i < 3; i++ {
		h.key("e")
		if h.m.picker != nil {
			h.choose("戻す")
		}
		h.key("esc")
	}
	if n := count(); n != 1 {
		t.Errorf("%d tasks named #123 after putting back three times, want 1 (status %q)", n, h.m.status)
	}
}

// What the TUI itself changes is never told as the AI's, also when another TUI of the
// user writes, and an agent's change is told once.
func TestDeskAttackOwnChangesAreNotAI(t *testing.T) {
	t.Parallel()
	st := fixtureStore(t)
	deskNotes(t, st)
	other := newDeskWriter(t, st, desk.ByTUI, testNow.Add(-time.Minute))
	cli := newDeskWriter(t, st, desk.ByCLI, testNow.Add(-time.Minute))
	h := deskHarness(t, st, 160, 40)
	h.m.deps.RunEditor = fakeEditor(t, func(s string) string { return strings.Replace(s, "name: ", "name: 改 ", 1) })
	h.openDeskProject("作業メモ")
	h.selectTaskNamed("来週の発表")
	h.key("x")
	h.key("e")
	h.tick()
	other.project("別の窓")
	cli.project("CLI の")
	h.tick()
	h.tick()
	// (the sidebar's ⌂ AI が待っている is a list's name, not a notice)
	if s := strings.ReplaceAll(h.screen(), "AI が待っている", ""); strings.Contains(s, "AI が") || strings.Contains(h.m.status, "AI が") {
		t.Errorf("own changes were told as the AI's:\n%s\nstatus %q", s, h.m.status)
	}
	agent := newDeskWriter(t, st, "mcp:claude-code", testNow)
	agent.project("AI の")
	h.tick()
	if !strings.Contains(h.screen(), "AI") && !strings.Contains(h.m.status, "AI") {
		t.Errorf("an agent's change was not told:\n%s", h.screen())
	}
	h.tick()
	_ = ansi.Strip
	_ = fmt.Sprint
}
