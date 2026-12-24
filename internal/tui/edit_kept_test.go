package tui

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/amasok/asagao/internal/app"
	"github.com/amasok/asagao/internal/audit"
	"github.com/amasok/asagao/internal/domain/outbox"
	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/settings"
	"github.com/amasok/asagao/internal/store"
)

// writtenFile is a file of the editor with content, readable by others as an editor may
// leave it.
func writtenFile(t *testing.T, content string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "asagao-written-1234567890.md")
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

// leftFile checks that path is there with want in it, and that h's screen says where.
func leftFile(t *testing.T, h *harness, path, want string) {
	t.Helper()
	if b, err := os.ReadFile(path); err != nil || !strings.Contains(string(b), want) {
		t.Errorf("what was written is lost: %q, %v (%s)", b, err, h.m.status)
	}
	if !strings.Contains(h.m.status, path) {
		t.Errorf("status %q does not say %s", h.m.status, path)
	}
	leftIsSaid(t, h)
	w, height := h.m.width, h.m.height
	for _, size := range [][2]int{{80, 24}, {120, 40}} {
		h.send(tea.WindowSizeMsg{Width: size[0], Height: size[1]})
		pathOnScreen(t, h, path)
	}
	h.send(tea.WindowSizeMsg{Width: w, Height: height})
}

// leftIsSaid checks that asagao does not end over a status that names what was left: until
// a key is pressed (sayLeft).
func leftIsSaid(t *testing.T, h *harness) {
	t.Helper()
	if !h.m.leftSaid || !h.m.unsaved() {
		t.Errorf("asagao could end over %q", h.m.status)
	}
}

// pathOnScreen checks that the whole of path can be read on h's screen, over as many lines
// as it takes, and that the screen is no larger than the terminal.
func pathOnScreen(t *testing.T, h *harness, path string) {
	t.Helper()
	s := h.screen()
	lines := strings.Split(s, "\n")
	if len(lines) > h.m.height {
		t.Errorf("%d lines on a terminal of %d", len(lines), h.m.height)
	}
	var all strings.Builder
	for _, l := range lines {
		if ansi.StringWidth(l) > h.m.width {
			t.Errorf("a line wider than %d: %q", h.m.width, l)
		}
		all.WriteString(strings.Trim(l, " │"))
	}
	if !strings.Contains(all.String(), path) {
		t.Errorf("%dx%d: %s cannot be read:\n%s", h.m.width, h.m.height, path, s)
	}
}

// Where the file is can be read on narrow and low terminals, after a long reason too; what
// is said otherwise stays on one line.
func TestKeptPathIsReadWhole(t *testing.T) {
	t.Parallel()
	path := "/var/folders/ab/" + strings.Repeat("c", 30) + "/T/asagao-task-1234567890.md"
	for _, keymap := range bothKeymaps {
		h := verbsHarness(t, i18n.Ja, keymap, 160, 40, Deps{})
		for _, size := range [][2]int{{160, 40}, {80, 24}, {80, 10}, {40, 12}} {
			h.send(tea.WindowSizeMsg{Width: size[0], Height: size[1]})
			for _, why := range []string{"理由", strings.Repeat("長い理由", 200)} {
				h.m.status = tEditUnreadable.F(h.m.lang, why, path)
				pathOnScreen(t, h, path)
				h.m.status = tEditEditorLeft.F(h.m.lang, path, why)
				pathOnScreen(t, h, path)
				h.m.status = why
				if n := lipgloss.Height(h.m.renderFooter()); n != 1 {
					t.Errorf("%v: %d lines for %q", size, n, why)
				}
			}
		}
	}
}

// An editor that ends with an error says where what was written is.
func TestEditorErrorSaysWhere(t *testing.T) {
	t.Parallel()
	failed := errors.New("exit status 1")
	for name, apply := range map[string]func(h *harness, path string) tea.Cmd{
		"task": func(h *harness, path string) tea.Cmd {
			return h.m.applyEdit(editDoneMsg{gid: "t1", path: path, err: failed})
		},
		"comment": func(h *harness, path string) tea.Cmd {
			return h.m.applyComment(commentDoneMsg{gid: "t1", path: path, err: failed})
		},
		"thread": func(h *harness, path string) tea.Cmd {
			return h.m.applyAnchorEdit(anchorEditDoneMsg{gid: "t1", path: path, err: failed})
		},
		"project": func(h *harness, path string) tea.Cmd {
			return h.m.applyProjectEdit(projectEditDoneMsg{project: "p1", path: path, err: failed})
		},
		"brief": func(h *harness, path string) tea.Cmd {
			return h.m.applyBriefEdit(briefEditDoneMsg{project: "p1", path: path, err: failed})
		},
		"status": func(h *harness, path string) tea.Cmd {
			return h.m.applyStatus(statusEditDoneMsg{project: "p1", path: path, err: failed})
		},
		"new task": func(h *harness, path string) tea.Cmd {
			w := writeEditor{path: path, state: h.m.prompt}
			return h.m.applyWriteEditor(writeEditorDoneMsg{w: w, err: failed})
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			h := deskHarness(t, fixtureStore(t), 160, 40)
			path := writtenFile(t, "本文")
			h.run(apply(h, path))
			leftFile(t, h, path, "本文")
			if !strings.Contains(h.m.status, failed.Error()) {
				t.Errorf("status %q does not say why", h.m.status)
			}
		})
	}
}

// What was written in the editor for a change awaiting approval stays when the change was
// decided or changed meanwhile, and the screen says where; once saved it is removed.
func TestApprovalEditorFileKeptUntilSaved(t *testing.T) {
	t.Parallel()
	discard := func(t *testing.T, h *harness, st *store.Store, id string) {
		tui := audit.WithWho(context.Background(), audit.Who{By: "tui"})
		if err := st.DiscardApproval(tui, id, testNow, false); err != nil {
			t.Error(err)
		}
	}
	change := func(t *testing.T, h *harness, st *store.Store, id string) {
		apv := h.m.approvals()
		sc, err := apv.Prepare(h.m.ctx, id)
		if err != nil {
			t.Error(err)
			return
		}
		op := sc.Entries[0].Op
		if _, err := apv.EditEntry(h.m.ctx, app.ShownOf(sc), app.EntryChange{Seq: op.ApprovalSeq,
			Before: docOf(op), After: app.EditDoc{"due_on": "2026-12-30"}}); err != nil {
			t.Error(err)
		}
	}
	for name, meanwhile := range map[string]func(*testing.T, *harness, *store.Store, string){
		"decided": discard, "changed": change, "saved": nil,
	} {
		for _, keymap := range bothKeymaps {
			t.Run(name+"/"+keymap, func(t *testing.T) {
				t.Parallel()
				var path string
				edit := func(h *harness, from string, then func()) {
					run := fakeEditor(t, func(s string) string {
						if !strings.Contains(s, from) {
							t.Errorf("file = %q", s)
						}
						return strings.Replace(s, from, "due_on: 2026-12-26", 1)
					})
					h.m.deps.RunEditor = func(p string, done func(error) tea.Msg) tea.Cmd {
						path = p
						if then != nil {
							then()
						}
						return run(p, done)
					}
				}
				var h *harness
				if keymap == settings.KeymapClassic {
					st := fixtureStore(t)
					twoChanges(t, st)
					h = storeHarness(t, st, 140, 50)
					edit(h, "due_on: 2026-12-24", nil)
					h.openApprovals()
					h.key("enter", "e", "1", "enter", "E")
					if _, err := os.Stat(path); err != nil {
						t.Fatalf("removed before it is saved: %v (%s)", err, h.m.status)
					}
					if meanwhile != nil {
						meanwhile(t, h, st, editApvID)
					}
					h.key("s")
				} else {
					var st *store.Store
					h, st = waitingJa(t, 160, 40)
					h.openLogin()
					edit(h, "due_on: 2026-12-22", func() {
						if meanwhile != nil {
							meanwhile(t, h, st, boardApvLogin)
						}
					})
					h.key("e")
					h.tableOn("due_on")
					h.key("e")
				}
				if path == "" {
					t.Fatalf("no editor: %s\n%s", h.m.status, h.screen())
				}
				if meanwhile == nil {
					if _, err := os.Stat(path); !os.IsNotExist(err) || strings.Contains(h.m.status, path) {
						t.Errorf("the file once saved: %v (%s)", err, h.m.status)
					}
					return
				}
				defer os.Remove(path)
				leftFile(t, h, path, "due_on: 2026-12-26")
			})
		}
	}
}

// The table closed while what was written is being saved: the file stays until it is, and
// is named when it is not.
func TestApprovalTableClosedWhileSaving(t *testing.T) {
	t.Parallel()
	for _, key := range []string{"esc", "q", "!"} {
		for _, refused := range []bool{true, false} {
			h, st := waitingJa(t, 160, 40)
			h.openLogin()
			var path string
			h.m.deps.RunEditor = func(p string, _ func(error) tea.Msg) tea.Cmd {
				path = p
				return nil
			}
			h.key("e")
			h.tableOn("due_on")
			v := h.m.apv.screen
			rows := h.m.tableRows(v)
			row := rows[v.table.tableCursor(rows)]
			if !h.m.draftOf(v, row.seq) {
				t.Fatal("no draft")
			}
			h.m.openApvEditor(v)
			b, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			defer os.Remove(path)
			text := strings.Replace(string(b), "due_on: 2026-12-22", "due_on: 2026-12-26", 1)
			if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
				t.Fatal(err)
			}
			save := h.m.onApvEditorDone(apvEditorDoneMsg{id: v.id, seq: row.seq, path: path, text: string(b)})
			if !v.busy {
				t.Fatalf("not being saved: %s", h.m.status)
			}
			if refused {
				tui := audit.WithWho(context.Background(), audit.Who{By: "tui"})
				if err := st.DiscardApproval(tui, boardApvLogin, testNow, false); err != nil {
					t.Fatal(err)
				}
			}
			h.key(key)
			h.run(save)
			if refused {
				leftFile(t, h, path, "due_on: 2026-12-26")
			} else if _, err := os.Stat(path); !os.IsNotExist(err) || strings.Contains(h.m.status, path) {
				t.Errorf("%s: the file once saved: %v (%s)", key, err, h.m.status)
			}
		}
	}
}

// A mistake in one field of the editor's file does not lose the rest of it: nothing is
// written, and the file is left for the user only. Once saved, it is removed.
func TestEditMistakeKeepsFile(t *testing.T) {
	t.Parallel()
	const text = "長く書いた本文"
	for name, c := range map[string]struct{ old, new string }{
		"due":      {"\ndue: 2026-11-10", "\ndue: someday"},
		"assignee": {"\nassignee: 直す", "\nassignee: だれか"},
		"section":  {"\nsection: 直す", "\nsection: ない所"},
		"saved":    {"\nname: 直す", "\nname: 直した"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			h := asanaEditor(t, "直す", nil)
			var path string
			h.m.deps.RunEditor = func(p string, done func(error) tea.Msg) tea.Cmd {
				path = p
				return func() tea.Msg {
					b, err := os.ReadFile(p)
					if err != nil {
						t.Error(err)
					}
					edited := strings.Replace(string(b), c.old, c.new, 1)
					if edited == string(b) {
						t.Errorf("nothing to change in\n%s", b)
					}
					if err := os.WriteFile(p, []byte(edited+"\n"+text+"\n"), 0o600); err != nil {
						t.Error(err)
					}
					if err := os.Chmod(p, 0o644); err != nil {
						t.Error(err)
					}
					return done(nil)
				}
			}
			h.run(h.m.editTask("t2"))
			if name == "saved" {
				if _, err := os.Stat(path); !os.IsNotExist(err) || len(h.ops()) == 0 {
					t.Errorf("the file of a saved edit: %v, queued %d (%s)", err, len(h.ops()), h.m.status)
				}
				return
			}
			t.Cleanup(func() { os.Remove(path) })
			leftFile(t, h, path, text)
			if ops := h.ops(); len(ops) != 0 {
				t.Errorf("queued %+v", ops)
			}
			if fi, err := os.Stat(path); err != nil || fi.Mode().Perm() != 0o600 {
				t.Errorf("the file left: %v, %v", fi.Mode(), err)
			}
		})
	}
}

// The same for what else is written in the editor: comments, a status update, a value
// awaiting approval.
func TestEditorFilesKeptWhenNotSaved(t *testing.T) {
	t.Parallel()
	const text = "長く書いた本文"
	for name, apply := range map[string]func(h *harness, path string) tea.Cmd{
		"task": func(h *harness, path string) tea.Cmd {
			return h.m.applyEdit(editDoneMsg{gid: "t1", original: taskDoc{Name: "前"}, path: path})
		},
		"comment": func(h *harness, path string) tea.Cmd {
			return h.m.applyComment(commentDoneMsg{gid: "t1", path: path})
		},
		"rewritten comment": func(h *harness, path string) tea.Cmd {
			return h.m.applyComment(commentDoneMsg{gid: "t1", story: "none", original: "前", path: path})
		},
		"thread comment": func(h *harness, path string) tea.Cmd {
			return h.m.applyAnchorEdit(anchorEditDoneMsg{gid: "t1", path: path})
		},
		"rewritten thread comment": func(h *harness, path string) tea.Cmd {
			return h.m.applyAnchorEdit(anchorEditDoneMsg{gid: "t1", comment: "desk:none", original: "前", path: path})
		},
		"comment to send": func(h *harness, path string) tea.Cmd {
			return h.m.applyAnchorEdit(anchorEditDoneMsg{gid: "t1", send: true, path: path})
		},
		"status": func(h *harness, path string) tea.Cmd {
			return h.m.applyStatus(statusEditDoneMsg{project: "p1", path: path})
		},
		"approval closed meanwhile": func(h *harness, path string) tea.Cmd {
			return h.m.onApvEditorDone(apvEditorDoneMsg{id: "gone", path: path, text: "前"})
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			h := deskHarness(t, fixtureStore(t), 160, 40)
			content := text
			switch name {
			case "status":
				content = "---\nstatus: on_track\ntitle: 週報\n---\n\n" + text
			case "task":
				content = "---\nname: 前\n---\n\n" + text
			}
			path := writtenFile(t, content)
			cmd := apply(h, path)
			storeOf(h.m).Close() // (nothing can be saved)
			h.run(cmd)
			leftFile(t, h, path, text)
		})
	}
}

// A file of an approval closed meanwhile, with nothing written in it, is not left.
func TestApprovalFileNotWrittenIsRemoved(t *testing.T) {
	t.Parallel()
	h := deskHarness(t, fixtureStore(t), 160, 40)
	path := writtenFile(t, "前")
	h.run(h.m.onApvEditorDone(apvEditorDoneMsg{id: "gone", path: path, text: "前"}))
	if _, err := os.Stat(path); !os.IsNotExist(err) || strings.Contains(h.m.status, path) {
		t.Errorf("the file: %v (%s)", err, h.m.status)
	}
}

// A comment that is saved leaves no file.
func TestEditorCommentSavedLeavesNoFile(t *testing.T) {
	t.Parallel()
	h := deskHarness(t, fixtureStore(t), 160, 40)
	path := writtenFile(t, "本文")
	h.run(h.m.applyComment(commentDoneMsg{gid: "t1", path: path}))
	if _, err := os.Stat(path); !os.IsNotExist(err) || len(h.opsOf(outbox.KindAddComment)) != 1 {
		t.Errorf("the file: %v, queued %+v (%s)", err, h.ops(), h.m.status)
	}
}
