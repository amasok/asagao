package tui

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/amasok/asagao/internal/domain/outbox"
)

// writtenFile is a file of the editor with content, readable by others as an editor may
// leave it.
func writtenFile(t *testing.T, content string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "asagao-written.md")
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
