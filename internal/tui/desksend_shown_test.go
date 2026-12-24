package tui

import (
	"context"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/amasok/asagao/internal/domain/desk"
	"github.com/amasok/asagao/internal/domain/gid"
	"github.com/amasok/asagao/internal/domain/outbox"
	"github.com/amasok/asagao/internal/store"
)

// What a confirmation of a send showed is what is sent: another writer (an agent) changing
// it while the question is open has the question asked again, and nothing is sent.

const sendChangedLine = "! 中身が変わったので、まだ送っていません"

// askedToSend opens the confirmation of sending deskNotes' task to 新居プロジェクト / 手続き.
func askedToSend(t *testing.T) (h *harness, ai *deskWriter, task string) {
	t.Helper()
	st := fixtureStore(t)
	_, task = deskNotes(t, st)
	h = deskHarness(t, st, 160, 40)
	h.openDeskProject("作業メモ")
	h.selectTaskNamed("#123 を直す手順")
	h.key("m", "u")
	h.choose("新居プロジェクト")
	h.choose("手続き")
	if h.m.picker == nil {
		t.Fatalf("not asked: %q", h.m.status)
	}
	return h, newDeskWriter(t, st, "mcp:claude-code", testNow), task
}

func (w *deskWriter) change(g string, c desk.TaskChanges) {
	w.t.Helper()
	if _, err := w.d.UpdateTask(context.Background(), g, c); err != nil {
		w.t.Fatal(err)
	}
}

// askedAgain checks that nothing was queued and that the question is there again, saying so.
func (h *harness) askedAgain() {
	h.t.Helper()
	if ops := h.ops(); len(ops) != 0 {
		h.t.Fatalf("sent what was not shown: %+v", ops)
	}
	p := h.m.picker
	if p == nil {
		h.t.Fatalf("not asked again: %q", h.m.status)
	}
	if p.cursor != 0 || len(p.warn) == 0 || !strings.HasPrefix(p.warn[0], sendChangedLine) {
		h.t.Fatalf("asked again at %d without saying why: %q", p.cursor, p.warn)
	}
	if !strings.Contains(h.screen(), sendChangedLine) {
		h.t.Errorf("the line is not on the screen:\n%s", h.screen())
	}
}

func TestDeskSendChangedAfterAsked(t *testing.T) {
	t.Parallel()
	name, notes := "すりかえた名前", "あとから足した本文"
	for what, c := range map[string]struct {
		change func(ai *deskWriter, task string)
		shows  string
	}{
		"name":     {func(ai *deskWriter, g string) { ai.change(g, desk.TaskChanges{Name: &name}) }, name},
		"notes":    {func(ai *deskWriter, g string) { ai.change(g, desk.TaskChanges{NotesMD: &notes}) }, ""},
		"subtasks": {func(ai *deskWriter, g string) { ai.task(desk.NewTask{ParentGID: g, Name: "足した"}) }, "サブタスク 3"},
	} {
		t.Run(what, func(t *testing.T) {
			h, ai, task := askedToSend(t)
			c.change(ai, task)
			h.choose("上げる")
			h.askedAgain()
			if c.shows != "" && !strings.Contains(h.screen(), c.shows) {
				t.Errorf("the question does not show %q:\n%s", c.shows, h.screen())
			}
			h.choose("上げる") // (seen now: it goes)
			if h.m.picker != nil || len(h.opsOf(outbox.KindCreateTask)) == 0 {
				t.Errorf("not sent once shown: %q", h.m.status)
			}
		})
	}
}

// The comments count only when they are sent.
func TestDeskSendCommentAddedAfterAsked(t *testing.T) {
	t.Parallel()
	for _, with := range []bool{true, false} {
		h, ai, task := askedToSend(t)
		if _, err := ai.d.AddComment(context.Background(), task, "あとから足したコメント"); err != nil {
			t.Fatal(err)
		}
		if !with {
			h.choose("上げる")
			if len(h.opsOf(outbox.KindCreateTask)) != 3 || len(h.opsOf(outbox.KindAddComment)) != 0 {
				t.Errorf("a comment that stays stopped the send: %q", h.m.status)
			}
			continue
		}
		h.choose("コメント 2 件も上げる")
		h.askedAgain()
		h.choose("コメント 3 件も上げる")
		if n := len(h.opsOf(outbox.KindAddComment)); n != 3 {
			t.Errorf("%d comments sent once shown, want 3 (%q)", n, h.m.status)
		}
	}
}

// The words of send_warn_words are looked for again in what is asked again.
func TestDeskSendAskedAgainWarns(t *testing.T) {
	warnWordsSet(t, "社外秘")
	h, ai, task := askedToSend(t)
	if len(h.m.picker.warn) != 0 {
		t.Fatalf("warned before: %q", h.m.picker.warn)
	}
	notes := "社外秘の数字"
	ai.change(task, desk.TaskChanges{NotesMD: &notes})
	h.choose("上げる")
	h.askedAgain()
	if w := strings.Join(h.m.picker.warn, "\n"); !strings.Contains(w, "「社外秘」が説明にあります") {
		t.Errorf("no warning of the word: %q", w)
	}
}

// Left while the send is refused: told on the status line, no question opened elsewhere.
func TestDeskSendChangedAndLeft(t *testing.T) {
	t.Parallel()
	h, ai, task := askedToSend(t)
	name := "すりかえた名前"
	ai.change(task, desk.TaskChanges{Name: &name})
	h.m.picker.cursor = 1 // 上げる
	h.settle()
	_, cmd := h.m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	h.key("?")
	h.run(cmd)
	if h.m.picker != nil || len(h.ops()) != 0 || !strings.Contains(h.m.status, "中身が変わった") {
		t.Errorf("picker %v, %d queued, status %q", h.m.picker != nil, len(h.ops()), h.m.status)
	}
}

func TestDeskSendToGitHubChangedAfterAsked(t *testing.T) {
	t.Parallel()
	h, task := githubDeskHarness(t, true)
	h.key("m", "g")
	h.choose(markGitHub + " amasok/1 asagao")
	h.choose("下書き")
	h.choose("Todo")
	st, _ := testStores.Load(h.m.deps.App)
	ai := newDeskWriter(t, st.(*store.Store), "mcp:claude-code", testNow)
	name := "すりかえた名前"
	ai.change(task, desk.TaskChanges{Name: &name})
	h.choose("送る")
	h.askedAgain()
	if !strings.Contains(h.screen(), name) {
		t.Errorf("the question does not show what is sent now:\n%s", h.screen())
	}
	h.choose("送る")
	read, err := h.m.deps.App.Query().ReadTask(context.Background(), task)
	if err != nil || read.Task == nil || !gid.IsGitHubNew(read.Task.SendingTo) {
		t.Errorf("not sent once shown: %q %v", h.m.status, err)
	}
}

func TestDeskSendProjectChangedAfterAsked(t *testing.T) {
	t.Parallel()
	h, st, memo, task, reqs := projectSendHarness(t)
	h.key("m", "u")
	h.choose("開発")
	ai := newDeskWriter(t, st, "mcp:claude-code", testNow)
	notes := "あとから足した本文"
	ai.change(task, desk.TaskChanges{NotesMD: &notes})
	ai.task(desk.NewTask{ProjectGID: memo, Name: "足したタスク"})
	h.choose("上げる")
	for _, r := range reqs() {
		if strings.HasPrefix(r, "POST ") {
			t.Fatalf("made in Asana: %v", reqs())
		}
	}
	h.askedAgain()
	if !strings.Contains(h.screen(), "開発") { // (the team chosen stays)
		t.Errorf("the team is lost:\n%s", h.screen())
	}
	h.choose("上げる")
	if !strings.Contains(h.m.status, "Asana に上げました: 作業メモ") {
		t.Errorf("not sent once shown: %q", h.m.status)
	}
}
