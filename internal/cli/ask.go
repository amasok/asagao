package cli

import (
	"context"
	"fmt"
	"io"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"
	"unicode/utf8"

	"github.com/spf13/cobra"
	"golang.org/x/term"

	"github.com/amasok/asagao/internal/agentask"
	usecase "github.com/amasok/asagao/internal/app"
	idgid "github.com/amasok/asagao/internal/domain/gid"
	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/readmodel"
	"github.com/amasok/asagao/internal/richtext"
	"github.com/amasok/asagao/internal/termsafe"
)

// chatLast is --chat last: the newest conversation of the same scope and target.
const chatLast = "last"

// taskAskCmd is `task ask` (Issue #173, design.md 7 章): the question and the task as one
// text, handed to the agent of [agent]; the answer goes to the standard output. The answer
// is kept only as a turn of a conversation with the agent (Issue #262), never put on the
// task (no local comment: an agent may be running this command).
func (a *app) taskAskCmd() *cobra.Command {
	var promptOnly, tree bool
	var chat string
	cmd := &cobra.Command{
		Use:   "ask <gid> [question...]",
		Short: "Ask the agent of [agent] in the settings about a task",
		Long: "Put the question and the task's details, comments, subtasks and parent into one text, pass it on stdin to the command of [agent] in the settings,\n" +
			"and print its answer (its stdout) as it is. The question and the answer are kept as a conversation (see asagao chat; 30 days, 200 conversations),\n" +
			"whose id is printed on stderr: --chat <id> (or --chat last, the newest one about the same task and scope) asks the next question in it,\n" +
			"with the conversation so far in the text.\n" +
			"With --tree, every task under it in the cache (at most 500, local-only ones too, with the heads of their descriptions) is added.\n" +
			"Without a question in the arguments, it is read from stdin (when stdin is not a terminal).\n" +
			"--prompt-only only prints the text and runs nothing (it works without [agent]; nothing is kept).",
		Example: "  asagao task ask 1201234567890 \"What needs deciding?\"\n" +
			"  asagao task ask 1201234567890 --chat last \"And who decides it?\"\n" +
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
			in := usecase.AskInput{Task: g, Question: question, Scope: scope, For: usecase.AskForCommand, Markdown: askMarkdown}
			return a.runAsk(cmd, promptOnly, chat, in, a.askFetch)
		},
	}
	cmd.Flags().BoolVar(&promptOnly, "prompt-only", false, "Only print the text; do not run the agent")
	cmd.Flags().BoolVar(&tree, "tree", false, "Also every task under it in the cache")
	cmd.Flags().StringVar(&chat, "chat", "", "Go on with a conversation: its id, or last (the newest about the same task and scope)")
	return cmd
}

// projectAskCmd is `project ask` (Issue #262, openspec/changes/archive/2026-12-15-agent-chat design.md 3 章):
// task ask for a project, from the cache (nothing is fetched).
func (a *app) projectAskCmd() *cobra.Command {
	var promptOnly bool
	var chat string
	cmd := &cobra.Command{
		Use:   "ask <project> [question...]",
		Short: "Ask the agent of [agent] in the settings about a project",
		Long: "Put the question and the project's description, its tasks by section (with the heads of their descriptions), the local-only tasks placed in it\n" +
			"and the tasks completed in the last 14 days (at most 1,000 tasks, from the cache) into one text, pass it on stdin to the command of [agent],\n" +
			"and print its answer as it is. The project is a gid or a name (a local-only one too).\n" +
			"The question and the answer are kept as a conversation (see asagao chat), whose id is printed on stderr: --chat <id> (or --chat last)\n" +
			"asks the next question in it.\n" +
			"Without a question in the arguments, it is read from stdin (when stdin is not a terminal).\n" +
			"--prompt-only only prints the text and runs nothing (it works without [agent]; nothing is kept).",
		Example: "  asagao project ask \"Website\" \"What is late, and why?\"\n" +
			"  asagao project ask \"Website\" --chat last \"Which of those can wait?\"\n" +
			"  asagao project ask 1209876543210 --prompt-only \"Sum up this week\" | claude -p",
		Args: cobra.MinimumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			question, err := askQuestionArg(cmd, args[1:])
			if err != nil {
				return err
			}
			in := usecase.AskInput{Project: args[0], Question: question, Scope: usecase.AskScopeProject, For: usecase.AskForCommand}
			return a.runAsk(cmd, promptOnly, chat, in, nil)
		},
	}
	cmd.Flags().BoolVar(&promptOnly, "prompt-only", false, "Only print the text; do not run the agent")
	cmd.Flags().StringVar(&chat, "chat", "", "Go on with a conversation: its id, or last (the newest about the same project)")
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

// askPrep is the text of a question and the conversation it goes on with.
type askPrep struct {
	res    usecase.AskResult
	chatID string // "" starts a conversation
}

// runAsk asks the agent of [agent] the question of in (or only prints the text, for
// promptOnly), in conversation chat ("" a new one, chatLast the newest of the same scope
// and target). fetch (nil: none) fetches what the text is made of first and says whether
// the cache is stale. The store is closed while the agent answers; the turn is kept after
// the answer came back (never with promptOnly, nor for a failed or stopped question).
func (a *app) runAsk(cmd *cobra.Command, promptOnly bool, chat string, in usecase.AskInput,
	fetch func(ctx context.Context, cmd *cobra.Command, st *Local, g string) bool) error {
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
	p, err := a.askPrepare(cmd, chat, in, fetch)
	if err != nil {
		return err
	}
	if promptOnly {
		_, err := io.WriteString(cmd.OutOrStdout(), p.res.Text)
		return err
	}
	// Ctrl-C and SIGTERM stop the agent; Ask returns once its processes have stopped.
	ctx, stop := signal.NotifyContext(cmd.Context(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	ans, err := agent.Ask(ctx, p.res.Text)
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
	errOut := termsafe.Writer(cmd.ErrOrStderr())
	if ans.Truncated {
		fmt.Fprintln(errOut, tAskCut.In(a.lang))
	}
	return a.keepTurn(cmd, p, in, ans)
}

// askPrepare fetches what the text is made of, finds the conversation to go on with, and
// puts the text together; the store is closed before the agent is asked.
func (a *app) askPrepare(cmd *cobra.Command, chat string, in usecase.AskInput,
	fetch func(ctx context.Context, cmd *cobra.Command, st *Local, g string) bool) (askPrep, error) {
	ctx := cmd.Context()
	st, err := a.openStore(ctx)
	if err != nil {
		return askPrep{}, err
	}
	defer st.Close()
	if fetch != nil {
		in.Stale = fetch(ctx, cmd, st, in.Task)
	}
	var p askPrep
	if chat = strings.TrimSpace(chat); chat != "" {
		target, err := st.App.Query().AskTarget(ctx, in)
		if err != nil {
			return askPrep{}, err
		}
		chats := st.App.AgentChats(time.Now)
		id := chat
		if strings.EqualFold(chat, chatLast) {
			if id, err = chats.Latest(ctx, in.Scope, target); err != nil {
				return askPrep{}, err
			}
			if id == "" {
				fmt.Fprintln(termsafe.Writer(cmd.ErrOrStderr()), tChatNoLast.In(a.lang))
			}
		}
		if id != "" {
			ch, err := chats.ToContinue(ctx, id, in.Scope, target)
			if err != nil {
				return askPrep{}, err
			}
			in.History, p.chatID = usecase.History(ch), ch.ID
		}
	}
	if p.res, err = st.App.Query().AskText(ctx, a.lang, in); err != nil {
		return askPrep{}, err
	}
	return p, nil
}

// keepTurn keeps the question and its answer as a turn of the conversation, and says on
// stderr which one (a new one when the conversation was deleted or filled meanwhile).
// A dry run keeps nothing. The answer was printed already: an error here says it was not
// kept.
func (a *app) keepTurn(cmd *cobra.Command, p askPrep, in usecase.AskInput, ans agentask.Answer) error {
	if a.dryRun {
		fmt.Fprintln(termsafe.Writer(cmd.ErrOrStderr()), tChatDryRun.In(a.lang))
		return nil
	}
	ctx := cmd.Context()
	st, err := a.openStore(ctx)
	if err != nil {
		return i18n.Errorf(tChatNotKept, i18n.Message(a.lang, err))
	}
	defer st.Close()
	added, err := st.App.AgentChats(time.Now).Add(ctx, usecase.AgentChatTurn{
		ChatID: p.chatID, Scope: in.Scope, Target: p.res.Target, TargetName: p.res.TargetName,
		Agent: a.agentName(), Question: in.Question, Answer: ans.Text, Truncated: ans.Truncated, Took: ans.Took,
	})
	if err != nil {
		return i18n.Errorf(tChatNotKept, i18n.Message(a.lang, err))
	}
	errOut := termsafe.Writer(cmd.ErrOrStderr())
	switch added.Moved {
	case readmodel.AgentChatGone:
		fmt.Fprintln(errOut, tChatMovedGone.F(a.lang, p.chatID))
	case readmodel.AgentChatFull:
		fmt.Fprintln(errOut, tChatMovedFull.F(a.lang, p.chatID))
	}
	fmt.Fprintln(errOut, tChatKept.F(a.lang, added.ChatID, added.Seq))
	return nil
}

// agentName names the agent of [agent] for a conversation: its command's name, or
// exchange_dir for the shared folder.
func (a *app) agentName() string {
	if c := a.cfg.Agent.Command; len(c) > 0 {
		return filepath.Base(c[0])
	}
	if a.cfg.Agent.ExchangeDir != "" {
		return "exchange_dir"
	}
	return ""
}

// askFetch fetches the task's details as task show does (the Asana task a local-only one
// became, for one sent there); true when they could not be fetched (the cache is asked
// about, said on stderr).
func (a *app) askFetch(ctx context.Context, cmd *cobra.Command, st *Local, g string) bool {
	fetch := g
	if usecase.LocalOnly(g) {
		r, err := st.App.Query().ReadTask(ctx, g)
		if err != nil {
			return false // AskText says it
		}
		fetch = ""
		if r.MovedTo != "" && !idgid.IsGitHub(r.MovedTo) {
			fetch = r.MovedTo
		}
	}
	if fetch == "" {
		return false
	}
	if err := a.fetchDetails(ctx, st, fetch); err != nil {
		fmt.Fprintln(cmd.ErrOrStderr(), tAskStale.F(a.lang, i18n.Message(a.lang, err)))
		return true
	}
	return false
}

// askMarkdown is an Asana description or comment as Markdown (its plain text when it has
// no rich text).
func askMarkdown(html, plain string) string {
	if html != "" {
		return richtext.ToEditableMarkdown(richtext.SafeHTML(html))
	}
	return plain
}
