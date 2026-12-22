package tui

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/amasok/asagao/internal/domain/desk"
)

// Issue #324 attacked in the TUI: a writer's name far longer than the screen (an MCP
// client names itself) must not push the delete off, and control characters in it must
// not reach the terminal.
func TestAttackLongWriterNameKeepsTheChoice(t *testing.T) {
	t.Parallel()
	st := fixtureStore(t)
	memo, _ := deskNotes(t, st)
	ctx := context.Background()
	agent := newDeskWriter(t, st, "mcp:\x1b]0;owned\x07\n│"+strings.Repeat("長い名前 ", 400), testNow.Add(-time.Minute))
	task := agent.task(desk.NewTask{ProjectGID: memo, Name: "進め方"})
	if _, err := agent.d.AddComment(ctx, task, "BODY"); err != nil {
		t.Fatal(err)
	}
	h := deskHarness(t, st, 80, 12)
	h.openDeskProject("作業メモ")
	h.selectTaskNamed("進め方")
	h.key("l")
	h.cursorToComment("BODY")
	h.key("enter")
	s := h.screen()
	if !strings.Contains(s, "削除する…") || strings.Contains(s, "書き直す") {
		t.Errorf("the choices:\n%s", s)
	}
	if strings.Contains(s, "\x1b]0;") || strings.Contains(s, "\x07") {
		t.Errorf("control characters on the screen: %q", s)
	}
	h.key("enter")
	if s := h.screen(); !strings.Contains(s, "やめる") {
		t.Errorf("no confirm:\n%s", s)
	}
}
