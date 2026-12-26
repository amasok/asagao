package cli

import (
	"errors"
	"fmt"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/spf13/cobra"

	"github.com/amasok/asagao/internal/domain/desk"
	"github.com/amasok/asagao/internal/explain"
	"github.com/amasok/asagao/internal/i18n"
)

// explainCmd is asagao explain <gid> (Issue #445, explain-command design.md 1.3 章): it
// runs the user's own command of [explain] for one task, as the TUI's o p does.
func (a *app) explainCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "explain <gid>",
		Short: "Open the explanation of a task with your own command ([explain] in config.toml)",
		Long: "Runs the command of [explain] in config.toml for one task, as o p does in the TUI. \"{gid}\" in the command's\n" +
			"arguments is replaced by the task's gid (digits, or desk:… for a local task; an Asana task URL is read as its\n" +
			"gid); nothing else of the task is handed to it. The local data is not read and Asana is not asked: whether\n" +
			"there is an explanation for the gid is the command's to say.\n\n" +
			"The command gets no terminal, an empty standard input and no token of the environment\n" +
			"(nor the AI agents' keys, such as ANTHROPIC_API_KEY: it reads what it needs itself); its standard output\n" +
			"is dropped. When it ends other than with 0, the first line of its standard error is shown. After 10 seconds\n" +
			"asagao stops waiting and says so; the command is never stopped (nor by Ctrl-C).\n\n" +
			"Exit codes: 0 the command ended with 0, or is still running after 10 seconds or when the waiting was\n" +
			"stopped (Ctrl-C); 1 anything else. An agent cannot run it.",
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error { return a.runExplain(cmd, args[0]) },
	}
}

func (a *app) runExplain(cmd *cobra.Command, g string) error {
	// An agent does not run the user's command (like who the CLI writes as, this keeps the
	// two apart and is no guard: an agent can clear its variables).
	if a.actor() == desk.ByCLIAgent {
		getenv := a.wiring.Getenv
		if getenv == nil {
			getenv = os.Getenv
		}
		if name := desk.AgentEnvName(getenv); name != "" {
			return i18n.Errorf(tExplainAgentEnv, name)
		}
		return i18n.Errorf(tExplainAgent)
	}
	if a.wiring.Explainer == nil {
		return i18n.Errorf(tExplainNone)
	}
	runner, err := a.wiring.Explainer(a.cfg)
	if err != nil {
		return err
	}
	if runner == nil {
		return i18n.Errorf(tExplainNone)
	}
	if a.requireApproval { // (the variable is read by the runner itself)
		runner.RequireApproval()
	}
	run, err := runner.Start(g)
	switch {
	case errors.Is(err, explain.ErrBadGID):
		return err
	case err != nil:
		return i18n.Errorf(tExplainFailed, err)
	}
	after := a.explainAfter
	if after == nil {
		after = time.After
	}
	// Ctrl-C and SIGTERM only stop the waiting: the command is in its own session.
	ctx, stop := signal.NotifyContext(cmd.Context(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	select {
	case res := <-run.Done:
		if res.Err != nil {
			return i18n.Errorf(tExplainFailed, res.Err)
		}
	case <-after(explain.Patience):
		fmt.Fprintln(cmd.ErrOrStderr(), tExplainStill.In(a.lang))
	case <-ctx.Done():
	}
	return nil
}
