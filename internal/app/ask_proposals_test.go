package app

import (
	"strings"
	"testing"

	"github.com/amasok/asagao/internal/domain/agentchat"
	"github.com/amasok/asagao/internal/i18n"
)

// The command's preface asks for the proposals' block; MCP's, whose answer is kept in no
// conversation (so no block of it could be made), asks for a list made only once the user
// agrees, or not at all when read-only (Issue #262 段 4).
func TestAskProposalsPreface(t *testing.T) {
	for _, l := range []i18n.Lang{i18n.Ja, i18n.En} {
		cmd := askText(l, askDetail(0, 0), nil, "q", AskInput{For: AskForCommand}, "n")
		if !strings.Contains(cmd, "```"+agentchat.BlockName) {
			t.Errorf("%v command: no block asked for", l)
		}
		rw := askText(l, askDetail(0, 0), nil, "q", AskInput{For: AskForMCP}, "n")
		ro := askText(l, askDetail(0, 0), nil, "q", AskInput{For: AskForMCP, ReadOnly: true}, "n")
		for name, text := range map[string]string{"mcp": rw, "mcp read-only": ro} {
			if strings.Contains(text, agentchat.BlockName) {
				t.Errorf("%v %s: asks for a block no one can make", l, name)
			}
		}
		// MCP's fixed words are English whatever l
		if !strings.Contains(rw, tAskProposalsMCPWrite.In(i18n.En)) || !strings.Contains(ro, tAskProposalsMCPReadOnly.In(i18n.En)) {
			t.Errorf("%v: the MCP lines are missing", l)
		}
	}
}
