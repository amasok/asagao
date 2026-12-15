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
	var promptOnly, tree bool
	cmd := &cobra.Command{
		Use:   "ask <gid> [question...]",
		Short: "Ask the agent of [agent] in the settings about a task",
		Long: "Put the question and the task's details, comments, subtasks and parent into one text, pass it on stdin to the command of [agent] in the settings,\n" +
			"and print its answer (its stdout) as it is. The answer is not saved anywhere.\n" +
			"With --tree, every task under it in the cache (at most 500, local-only ones too, with the heads of their descriptions) is added.\n" +
			"Without a question in the arguments, it is read from stdin (when stdin is not a terminal).\n" +
			"--prompt-only only prints the text and runs nothing (it works without [agent]).",
		Example: "  asagao task ask 1201234567890 \"What needs deciding?\"\n" +
			"  asagao task ask 1201234567890 --tree \"What is left before the release?\"\n" +
			"  asagao task ask 1201234567890 --prompt-only \"Draft a reply\" | claude -p",
		Args: cobra.MinimumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			question, err := askQuestionArg(cmd, args[1:])
			if err != nil {
				return err
			}
			g := args[0]
			if usecase.OnGitHub(g) {
				return usecase.ErrAskGitHub
			}
			scope := usecase.AskScopeTask
			if tree {
				scope = usecase.AskScopeTree
			}
			return a.runAsk(cmd, promptOnly, func() (string, error) { return a.askText(cmd, g, question, scope) })
		},
	}
	cmd.Flags().BoolVar(&promptOnly, "prompt-only", false, "Only print the text; do not run the agent")
	cmd.Flags().BoolVar(&tree, "tree", false, "Also every task under it in the cache")
	return cmd
}

// projectAskCmd is `project ask` (Issue #262, openspec/changes/agent-chat design.md 3 章):
// task ask for a project, from the cache (nothing is fetched).
func (a *app) projectAskCmd() *cobra.Command {
	var promptOnly bool
	cmd := &cobra.Command{
		Use:   "ask <project> [question...]",
		Short: "Ask the agent of [agent] in the settings about a project",
		Long: "Put the question and the project's description, its tasks by section (with the heads of their descriptions), the local-only tasks placed in it\n" +
			"and the tasks completed in the last 14 days (at most 1,000 tasks, from the cache) into one text, pass it on stdin to the command of [agent],\n" +
			"and print its answer as it is. The answer is not saved anywhere. The project is a gid or a name (a local-only one too).\n" +
			"Without a question in the arguments, it is read from stdin (when stdin is not a terminal).\n" +
			"--prompt-only only prints the text and runs nothing (it works without [agent]).",
		Example: "  asagao project ask \"Website\" \"What is late, and why?\"\n" +
			"  asagao project ask 1209876543210 --prompt-only \"Sum up this week\" | claude -p",
		Args: cobra.MinimumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			question, err := askQuestionArg(cmd, args[1:])
			if err != nil {
				return err
			}
			return a.runAsk(cmd, promptOnly, func() (string, error) {
				ctx := cmd.Context()
				st, err := a.openStore(ctx)
				if err != nil {
					return "", err
				}
				defer st.Close()
				res, err := st.App.Query().AskText(ctx, a.lang, usecase.AskInput{Project: args[0], Question: question,
					Scope: usecase.AskScopeProject, For: usecase.AskForCommand})
				return res.Text, err
			})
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

// runAsk asks the agent of [agent] the text of text (or only prints it, for promptOnly).
func (a *app) runAsk(cmd *cobra.Command, promptOnly bool, text func() (string, error)) error {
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
	s, err := text()
	if err != nil {
		return err
	}
	if promptOnly {
		_, err := io.WriteString(cmd.OutOrStdout(), s)
		return err
	}
	// Ctrl-C and SIGTERM stop the agent; Ask returns once its processes have stopped.
	ctx, stop := signal.NotifyContext(cmd.Context(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	ans, err := agent.Ask(ctx, s)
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
func (a *app) askText(cmd *cobra.Command, g, question string, scope usecase.AskScope) (string, error) {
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
	res, err := st.App.Query().AskText(ctx, a.lang, usecase.AskInput{Task: g, Question: question, Stale: stale,
		Scope: scope, For: usecase.AskForCommand, Markdown: askMarkdown})
	return res.Text, err
}

// askMarkdown is an Asana description or comment as Markdown (its plain text when it has
// no rich text).
func askMarkdown(html, plain string) string {
	if html != "" {
		return richtext.ToEditableMarkdown(html)
	}
	return plain
}
