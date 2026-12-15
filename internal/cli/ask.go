package cli

import (
	"fmt"
	"io"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"unicode/utf8"

	"github.com/spf13/cobra"
	"golang.org/x/term"

	"github.com/amasok/asagao/internal/agentask"
	usecase "github.com/amasok/asagao/internal/app"
	idgid "github.com/amasok/asagao/internal/domain/gid"
	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/richtext"
)

// taskAskCmd is `task ask` (Issue #173, design.md 7 章): the question and the task as one
// text, handed to the agent of [agent]; the answer goes to the standard output. The answer
// is never put anywhere (no local comment: an agent may be running this command).
func (a *app) taskAskCmd() *cobra.Command {
	var promptOnly bool
	cmd := &cobra.Command{
		Use:   "ask <gid> [question...]",
		Short: "Ask the agent of [agent] in the settings about a task",
		Long: "Put the question and the task's details, comments, subtasks and parent into one text, pass it on stdin to the command of [agent] in the settings,\n" +
			"and print its answer (its stdout) as it is. The answer is not saved anywhere.\n" +
			"Without a question in the arguments, it is read from stdin (when stdin is not a terminal).\n" +
			"--prompt-only only prints the text and runs nothing (it works without [agent]).",
		Example: "  asagao task ask 1201234567890 \"What needs deciding?\"\n" +
			"  asagao task ask 1201234567890 --prompt-only \"Draft a reply\" | claude -p",
		Args: cobra.MinimumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			question, err := askQuestionArg(cmd, args[1:])
			if err != nil {
				return err
			}
			return a.runTaskAsk(cmd, args[0], question, promptOnly)
		},
	}
	cmd.Flags().BoolVar(&promptOnly, "prompt-only", false, "Only print the text; do not run the agent")
	return cmd
}

// askQuestionArg is the question: the arguments joined, or else the standard input when
// it is not a terminal.
func askQuestionArg(cmd *cobra.Command, args []string) (string, error) {
	var q string
	if len(args) > 0 {
		q = strings.Join(args, " ")
	} else {
		in := cmd.InOrStdin()
		if f, ok := in.(*os.File); ok && term.IsTerminal(int(f.Fd())) {
			return "", i18n.Errorf(tAskNoQuestion)
		}
		limit := int64(usecase.MaxAskQuestion*utf8.UTFMax + 1)
		b, err := io.ReadAll(io.LimitReader(in, limit))
		if err != nil {
			return "", err
		}
		if int64(len(b)) >= limit {
			return "", i18n.Errorf(tAskTooLong, usecase.MaxAskQuestion)
		}
		q = string(b)
	}
	return usecase.AskQuestion(q)
}

func (a *app) runTaskAsk(cmd *cobra.Command, g, question string, promptOnly bool) error {
	if usecase.OnGitHub(g) {
		return usecase.ErrAskGitHub
	}
	var agent agentask.Asker
	if !promptOnly { // the settings first: nothing is fetched for a question that cannot be asked
		if a.wiring.Asker == nil {
			return i18n.Errorf(tAskNoAgent)
		}
		var err error
		// the agent's own asagao waits for approval when this one does (Issue #250)
		if agent, err = a.wiring.Asker(a.cfg, a.requireApproval || a.envRequireApproval); err != nil {
			return err
		}
	}
	text, err := a.askText(cmd, g, question)
	if err != nil {
		return err
	}
	if promptOnly {
		_, err := io.WriteString(cmd.OutOrStdout(), text)
		return err
	}
	// Ctrl-C and SIGTERM stop the agent; Ask returns once its processes have stopped.
	ctx, stop := signal.NotifyContext(cmd.Context(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	ans, err := agent.Ask(ctx, text)
	if err != nil {
		return err
	}
	out := ans.Text
	if !strings.HasSuffix(out, "\n") {
		out += "\n"
	}
	if _, err := io.WriteString(cmd.OutOrStdout(), out); err != nil {
		return err
	}
	if ans.Truncated {
		fmt.Fprintln(cmd.ErrOrStderr(), tAskCut.In(a.lang))
	}
	return nil
}

// askText fetches the task's details as task show does (the Asana task a local-only one
// became, for one sent there), and puts the text together; the store is closed before the
// agent is asked.
func (a *app) askText(cmd *cobra.Command, g, question string) (string, error) {
	ctx := cmd.Context()
	st, err := a.openStore(ctx)
	if err != nil {
		return "", err
	}
	defer st.Close()
	fetch := g
	if usecase.LocalOnly(g) {
		r, err := st.App.Query().ReadTask(ctx, g)
		if err != nil {
			return "", err
		}
		fetch = ""
		if r.MovedTo != "" && !idgid.IsGitHub(r.MovedTo) {
			fetch = r.MovedTo
		}
	}
	stale := false
	if fetch != "" {
		if err := a.fetchDetails(ctx, st, fetch); err != nil {
			stale = true
			fmt.Fprintln(cmd.ErrOrStderr(), tAskStale.F(a.lang, i18n.Message(a.lang, err)))
		}
	}
	return st.App.Query().AskText(ctx, a.lang, usecase.AskInput{Task: g, Question: question, Stale: stale,
		For: usecase.AskForCommand, Markdown: askMarkdown})
}

// askMarkdown is an Asana description or comment as Markdown (its plain text when it has
// no rich text).
func askMarkdown(html, plain string) string {
	if html != "" {
		return richtext.ToEditableMarkdown(html)
	}
	return plain
}
