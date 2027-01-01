package mcpserver

import (
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/amasok/asagao/internal/i18n"
)

// send_to_github that waits for the user's approval says so, and not that it was sent: and
// nothing is.
func TestSendToGitHubAwaitingApprovalNote(t *testing.T) {
	for name, c := range map[string]struct {
		lang    i18n.Lang
		connect func(*testing.T, *Server, string) *mcp.ClientSession
		want    string
	}{
		"Japanese": {i18n.Ja, connectAs, tNoteAwaitingApproval.In(i18n.Ja)},
		"English":  {i18n.En, connectAsEn, tNoteAwaitingApproval.In(i18n.En)},
	} {
		t.Run(name, func(t *testing.T) {
			s, _, gh, _, g := sendToGitHubEnv(t)
			s.RequireApproval = true
			cs := c.connect(t, s, "claude-code")
			args := map[string]any{"gid": g, "project": "amasok/1", "status": "Todo", "dry_run": true}
			var dry, out SendToGitHubOutput
			call(t, cs, "send_to_github", args, &dry)
			delete(args, "dry_run")
			args["confirm"] = dry.Confirm
			call(t, cs, "send_to_github", args, &out)
			if !out.AwaitingApproval || out.Sent || gh.pushes != 0 {
				t.Fatalf("out = %+v, pushes %d", out, gh.pushes)
			}
			if !strings.Contains(out.Note, c.want) || strings.Contains(out.Note, "GitHub") {
				t.Errorf("note = %q, want %q and nothing of GitHub", out.Note, c.want)
			}
		})
	}
}
