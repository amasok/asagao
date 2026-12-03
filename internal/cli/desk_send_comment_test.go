package cli

import (
	"strings"
	"testing"

	"github.com/spf13/cobra"

	usecase "github.com/amasok/asagao/internal/app"
	"github.com/amasok/asagao/internal/domain/desk"
	"github.com/amasok/asagao/internal/readmodel"
)

// Issue #151 段 4: `local send` sends a thread comment to Asana: confirmed in a terminal (a
// person's CLI), or by an agent by itself with --yes and the dry run's札.
func TestDeskCLILocalSend(t *testing.T) {
	deskCLIEnv(t)
	t.Setenv(desk.ActorEnv, "agent")
	out, _ := mustRun(t, "--json", "local", "comment", "t1", "報告します")
	cg := decode[writeResult](t, out).CommentID

	t.Setenv(desk.ActorEnv, "cli") // not in a terminal, without --yes
	if _, _, err := runCLISplit(t, "local", "send", cg); err == nil || !strings.Contains(cliMessage(err), "端末で確かめるか") {
		t.Errorf("a person's CLI outside a terminal: %v", err)
	}

	t.Setenv(desk.ActorEnv, "agent")
	old := terminalIO
	terminalIO = func(*cobra.Command) bool { return true }
	t.Cleanup(func() { terminalIO = old })
	if _, _, err := runCLISplit(t, "local", "send", cg); err == nil || !strings.Contains(cliMessage(err), "端末で確かめるか") {
		t.Errorf("the agent's CLI in a terminal without --yes: %v", err)
	}
	if _, _, err := runCLISplit(t, "local", "send", cg, "--yes"); err == nil || !strings.Contains(cliMessage(err), "--confirm") {
		t.Errorf("--yes without --confirm: %v", err)
	}
	text, _ := mustRun(t, "local", "send", cg, "--dry-run")
	for _, want := range []string{"行き先: ソファを買う", "│ 報告します", "— asagao から cli:agent が送信", "札:"} {
		if !strings.Contains(text, want) {
			t.Errorf("dry run lacks %q:\n%s", want, text)
		}
	}
	out, _ = mustRun(t, "--json", "local", "send", cg, "--dry-run")
	pv := decode[usecase.CommentSendPreview](t, out)
	if _, _, err := runCLISplit(t, "local", "send", cg, "--yes", "--confirm", "0000"); err == nil {
		t.Error("a wrong confirm was accepted")
	}
	out, _ = mustRun(t, "--json", "local", "send", cg, "--yes", "--confirm", pv.Confirm)
	if s := decode[readmodel.DeskCommentSent](t, out); s.GID != cg || s.TaskGID != "t1" || s.State == "" {
		t.Errorf("sent %+v", s)
	}
	text, _ = mustRun(t, "local", "thread", "t1")
	if !strings.Contains(text, "Asana に送") {
		t.Errorf("local thread does not say it was sent:\n%s", text)
	}
}
