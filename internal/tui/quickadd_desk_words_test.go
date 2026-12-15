package tui

import (
	"strings"
	"testing"

	"github.com/amasok/asagao/internal/app"
)

// The quick add refuses a task across the desk and Asana in the TUI's words: in Japanese,
// saying why, not in MCP's (its tools and arguments, in English).
func TestQuickAddDeskRefusalInJapanese(t *testing.T) {
	const deskSection, deskProject = "desk:00000000000000a1", "desk:00000000000000a2"
	for _, in := range []app.CreateHereInput{
		{Project: "p1", Section: deskSection}, // a local section of an Asana project
		{Parent: "t1", Project: deskProject},  // an Asana parent in a local project
	} {
		h := projectHarness(t, quickAddStore(t), nil)
		h.run(h.m.quickCreate("カーテンを買う", testNow, in, "", "タスクを作成しました: ", false))
		s := h.m.status
		for _, w := range []string{"local-only", "cannot", "send_to_asana", "a task cannot be in both"} {
			if strings.Contains(s, w) {
				t.Errorf("%+v: %q says %q", in, s, w)
			}
		}
		if !strings.Contains(s, "エラー: ") || !strings.Contains(s, "Asana") || !strings.Contains(s, "ローカル") {
			t.Errorf("%+v: %q should say why in Japanese", in, s)
		}
	}
}
