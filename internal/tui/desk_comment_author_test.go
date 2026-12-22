package tui

import (
	"context"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/amasok/asagao/internal/domain/desk"
)

// Issue #324 in the TUI: another writer's comment of a local-only task offers its delete
// only, and says why it is not rewritten; my own is as before.

// cursorToComment puts the detail cursor on the comment whose text is text.
func (h *harness) cursorToComment(text string) {
	h.t.Helper()
	h.cursorTo(itemComment)
	for range 60 {
		if it := h.m.currentItem(); it != nil && it.kind == itemComment && h.m.detail.task.Stories[it.sub].Text == text {
			return
		}
		h.key("j")
	}
	h.t.Fatalf("no comment %q in the detail:\n%s", text, h.screen())
}

func TestDeskOthersCommentIsOnlyDeleted(t *testing.T) {
	t.Parallel()
	st := fixtureStore(t)
	memo, _ := deskNotes(t, st)
	ctx := context.Background()
	me := newDeskWriter(t, st, desk.ByTUI, testNow.Add(-time.Hour))
	task := me.task(desk.NewTask{ProjectGID: memo, Name: "進め方"})
	agent := newDeskWriter(t, st, desk.ByMCPClient("claude-code"), testNow.Add(-30*time.Minute))
	if _, err := agent.d.AddComment(ctx, task, "この手順で進めてよいですか？"); err != nil {
		t.Fatal(err)
	}
	if _, err := me.d.AddComment(ctx, task, "承認します"); err != nil {
		t.Fatal(err)
	}
	h := deskHarness(t, st, 160, 40)
	h.m.deps.RunEditor = func(string, func(error) tea.Msg) tea.Cmd { t.Error("the editor opened"); return nil }
	h.openDeskProject("作業メモ")
	h.selectTaskNamed("進め方")
	h.key("l")
	h.showTab(tabTalk)
	if s := h.screen(); strings.Count(s, "（enter で削除）") != 1 || strings.Count(s, "（enter で編集・削除）") != 1 {
		t.Errorf("the hints:\n%s", s)
	}

	h.cursorToComment("承認します")
	h.key("enter")
	if s := h.pickerText(); !strings.Contains(s, "書き直す（エディタ）") || !strings.Contains(s, "削除する…") || strings.Contains(s, "ほかの書き手") {
		t.Errorf("my own comment: %s", s)
	}
	h.key("esc")

	h.cursorToComment("この手順で進めてよいですか？")
	h.key("enter")
	if s := h.pickerText(); strings.Contains(s, "書き直す") || !strings.Contains(s, "削除する…") ||
		!strings.Contains(s, "ほかの書き手 (AI claude) のコメントは直せません。新しいコメントとして書いてください") {
		t.Errorf("another's comment: %s", s)
	}
	// on a low screen the choice still shows
	h.send(tea.WindowSizeMsg{Width: 60, Height: 12})
	if s := h.screen(); !strings.Contains(s, "削除する…") {
		t.Errorf("a low screen:\n%s", s)
	}
	h.send(tea.WindowSizeMsg{Width: 160, Height: 40})

	h.key("enter", "enter") // 削除する… → やめる (the default)
	if d, err := st.DeskTask(ctx, task); err != nil || len(d.Stories) != 2 {
		t.Fatalf("enter twice deleted it: %+v %v", d.Stories, err)
	}
	h.cursorToComment("この手順で進めてよいですか？")
	h.key("enter")
	h.choose("削除する…")
	h.key("j", "enter")
	if d, err := st.DeskTask(ctx, task); err != nil || len(d.Stories) != 1 {
		t.Fatalf("not deleted: %+v %v (%q)", d.Stories, err, h.m.status)
	}
	h.openDeskActivity()
	h.selectActivity(desk.ActionDeleteComment, 0)
	h.key("enter")
	h.choose("戻す")
	d, err := st.DeskTask(ctx, task)
	if err != nil || len(d.Stories) != 2 || d.Stories[1].CreatedBy.Name != "mcp:claude-code" { // (oldest first)
		t.Errorf("not put back as the agent's: %+v %v", d.Stories, err)
	}
}

func TestDeskOthersCommentInEnglish(t *testing.T) {
	h, st := englishDesk(t, 160, 40)
	ctx := context.Background()
	agent := newDeskWriter(t, st, desk.ByMCPClient("claude-code"), testNow.Add(-time.Minute))
	task := agent.task(desk.NewTask{Name: "Ask", ProjectGID: h.localProject("Notes")})
	if _, err := agent.d.AddComment(ctx, task, "May I go on?"); err != nil {
		t.Fatal(err)
	}
	h.tick()
	h.openDeskProject("Notes")
	h.selectTaskNamed("Ask")
	h.key("l")
	h.showTab(tabTalk)
	if s := h.screen(); !strings.Contains(s, "(enter: delete)") {
		t.Errorf("the hint:\n%s", s)
	}
	h.cursorTo(itemComment)
	h.key("enter")
	checkPicker(t, "another's comment", h)
	if s := h.pickerText(); !strings.Contains(s, "Cannot edit what another writer (AI claude) said: write it as a new comment") {
		t.Errorf("the picker: %s", s)
	}
}

// localProject is the gid of the local project named name.
func (h *harness) localProject(name string) string {
	h.t.Helper()
	for _, s := range h.m.scopes {
		if s.local && s.name == name {
			return s.project
		}
	}
	h.t.Fatalf("no local project %q", name)
	return ""
}
