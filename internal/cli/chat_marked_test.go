package cli

import (
	"strings"
	"testing"

	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/readmodel"
)

// chat list and chat show say how many tasks a conversation about marked ones has (Issue
// #326), not the target made of their gids.
func TestChatMarkedShown(t *testing.T) {
	c := readmodel.AgentChatSummary{ID: "chat:00000000000000c1", Scope: readmodel.AgentChatMarked, TargetGID: "marked:1,2,3",
		MarkedGIDs: []string{"1", "2", "3"}, TargetName: "一 / 二 / 三", Turns: 1, FirstQuestion: "q"}
	for l, want := range map[i18n.Lang]string{i18n.Ja: "印の 3 件", i18n.En: "3 marked"} {
		a := &app{lang: l}
		var list, show strings.Builder
		if err := a.printChatList(&list, []readmodel.AgentChatSummary{c}); err != nil {
			t.Fatal(err)
		}
		if err := a.printChat(&show, readmodel.AgentChat{AgentChatSummary: c}, nil); err != nil {
			t.Fatal(err)
		}
		for _, s := range []string{list.String(), show.String()} {
			if !strings.Contains(s, want) || !strings.Contains(s, "一 / 二 / 三") || strings.Contains(s, "marked:") {
				t.Errorf("%s: %q", l, s)
			}
		}
	}
}
