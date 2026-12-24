package tui

import (
	"os"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/amasok/asagao/internal/readmodel"
)

// The comment is of the task shown when e was pressed, whatever is shown by the time its
// file is written: nothing, or another task (Issue #383).
func TestRewriteCommentKeepsItsTask(t *testing.T) {
	t.Parallel()
	h := newHarness(t, 140, 30)
	h.m.deps.RunEditor = func(string, func(error) tea.Msg) tea.Cmd { return nil }
	was := h.m.detail.task
	if was == nil {
		t.Fatal("no task is shown")
	}
	for name, now := range map[string]*readmodel.TaskDetail{
		"nothing shown": nil,
		"another task":  {TaskSummary: readmodel.TaskSummary{GID: "another"}},
	} {
		h.m.detail.task = was
		cmd := h.m.rewriteComment(readmodel.StoryView{GID: "c1", Type: "comment", Text: "元の文"})
		h.m.detail.task = now
		msg, ok := cmd().(commentReadyMsg)
		if !ok || msg.err != nil {
			t.Fatalf("%s: %+v", name, msg)
		}
		t.Cleanup(func() { os.Remove(msg.path) })
		if msg.gid != was.GID || msg.story != "c1" {
			t.Errorf("%s: task %q, comment %q, want %q and c1", name, msg.gid, msg.story, was.GID)
		}
	}
}
