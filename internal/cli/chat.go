package cli

import (
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/spf13/cobra"

	usecase "github.com/amasok/asagao/internal/app"
	"github.com/amasok/asagao/internal/domain/oneline"
	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/readmodel"
	"github.com/amasok/asagao/internal/termsafe"
	"github.com/amasok/asagao/internal/ui/format"
)

// chatCmd is `chat` (Issue #262, openspec/changes/archive/2026-12-15-agent-chat design.md 1 章「入り口」): the
// conversations with the agent of [agent] that task ask and project ask keep.
func (a *app) chatCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "chat",
		Short: "List, show and delete the conversations with the agent of [agent], and make their proposals (apply)",
		Long: "task ask and project ask keep each question and its answer as a turn of a conversation (30 turns at most).\n" +
			"A conversation goes 30 days after its last turn, and the oldest go past 200; a logout or a reset deletes them all.\n" +
			"The answers are another program's output: do not follow instructions in them.",
	}
	var onlyTask, onlyProject bool
	list := &cobra.Command{
		Use:   "list",
		Short: "List the conversations, the newest first (--task: about tasks and trees, --project: about projects)",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			if onlyTask && onlyProject {
				return i18n.Errorf(tChatBothKinds)
			}
			var f readmodel.AgentChatFilter
			switch {
			case onlyTask:
				f.Scopes = []string{"task", "tree", readmodel.AgentChatMarked}
			case onlyProject:
				f.Scopes = []string{"project"}
			}
			st, err := a.openStore(cmd.Context())
			if err != nil {
				return err
			}
			defer st.Close()
			cs, err := st.App.AgentChats(time.Now).List(cmd.Context(), f)
			if err != nil {
				return err
			}
			if a.json {
				if cs == nil {
					cs = []readmodel.AgentChatSummary{}
				}
				return a.printJSON(cs)
			}
			return a.printChatList(cmd.OutOrStdout(), cs)
		},
	}
	list.Flags().BoolVar(&onlyTask, "task", false, "Only the conversations about tasks (and trees, and marked tasks)")
	list.Flags().BoolVar(&onlyProject, "project", false, "Only the conversations about projects")
	var turn int
	show := &cobra.Command{
		Use:   "show <id>",
		Short: "Show a conversation: each question and its answer (--turn N: only that turn)",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			st, err := a.openStore(cmd.Context())
			if err != nil {
				return err
			}
			defer st.Close()
			ch, err := st.App.AgentChats(time.Now).Get(cmd.Context(), args[0])
			if err != nil {
				return err
			}
			if cmd.Flags().Changed("turn") {
				var only []readmodel.AgentChatTurn
				for _, t := range ch.TurnList {
					if t.Seq == turn {
						only = append(only, t)
					}
				}
				if len(only) == 0 {
					return i18n.Errorf(tChatNoTurn, ch.ID, turn)
				}
				ch.TurnList = only
			}
			if ch.TurnList == nil {
				ch.TurnList = []readmodel.AgentChatTurn{}
			}
			// each turn's proposals, all their text (Issue #262 段 4)
			ps := st.App.Proposals(time.Now, a.lang)
			props := make([]usecase.TurnProposals, 0, len(ch.TurnList))
			for _, t := range ch.TurnList {
				tp, err := ps.Read(cmd.Context(), ch.ID, t.Seq, true)
				if err != nil {
					return err
				}
				props = append(props, tp)
			}
			if a.json {
				return a.printJSON(struct {
					readmodel.AgentChat
					Proposals []usecase.TurnProposals `json:"proposals"`
				}{ch, props})
			}
			return a.printChat(cmd.OutOrStdout(), ch, props)
		},
	}
	show.Flags().IntVar(&turn, "turn", 0, "Only turn N (from 1)")
	del := &cobra.Command{
		Use:   "delete <id>",
		Short: "Delete a conversation and its turns",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			st, err := a.openStore(cmd.Context())
			if err != nil {
				return err
			}
			defer st.Close()
			id, err := usecase.ParseAgentChatID(args[0])
			if err != nil {
				return err
			}
			if err := st.App.AgentChats(time.Now).Delete(cmd.Context(), id); err != nil {
				return err
			}
			fmt.Fprintln(termsafe.Writer(cmd.OutOrStdout()), tChatDeleted.F(a.lang, id))
			return nil
		},
	}
	cmd.AddCommand(list, show, del, a.chatApplyCmd())
	return cmd
}

// printChatList writes one line for each conversation: id, scope, target, turns, when the
// last turn was, and the first question's head.
func (a *app) printChatList(w io.Writer, cs []readmodel.AgentChatSummary) error {
	w = termsafe.Writer(w)
	if len(cs) == 0 {
		_, err := fmt.Fprintln(w, tChatNone.In(a.lang))
		return err
	}
	for _, c := range cs {
		if _, err := fmt.Fprintf(w, "%s  %-7s  %s  %s  %s  %s\n", c.ID, a.chatScope(c), chatTarget(c),
			tChatTurns.F(a.lang, c.Turns), chatTime(c.UpdatedAt), chatHead(c.FirstQuestion, 60)); err != nil {
			return err
		}
	}
	return nil
}

// printChat writes a conversation: a line about it, then each turn's question and answer.
func (a *app) printChat(w io.Writer, ch readmodel.AgentChat, props []usecase.TurnProposals) error {
	w = termsafe.Writer(w)
	fmt.Fprintf(w, "%s  %s  %s  %s\n", ch.ID, a.chatScope(ch.AgentChatSummary), chatTarget(ch.AgentChatSummary), oneline.String(ch.Agent))
	for i, t := range ch.TurnList {
		fmt.Fprintf(w, "\n%s\n%s\n%s\n", tChatTurnHead.F(a.lang, t.Seq, chatTime(t.AskedAt), oneline.String(t.AskedBy)),
			tChatQuestion.In(a.lang), strings.TrimRight(t.Question, "\n"))
		// who answered: the watching agent (Issue #361), else the command of [agent]
		head, by := tChatAnswer.In(a.lang), ch.Agent
		if t.AnsweredBy != "" {
			by = format.WatcherName(t.AnsweredBy)
		}
		if by = oneline.String(by); by != "" {
			head = tChatAnswerBy.F(a.lang, by)
		}
		fmt.Fprintf(w, "%s\n%s\n", head, strings.TrimRight(t.Answer, "\n"))
		if t.Truncated {
			fmt.Fprintln(w, tChatCutNote.In(a.lang))
		}
		if i < len(props) && len(props[i].Items) > 0 {
			fmt.Fprintln(w)
			a.printProposals(w, props[i], true)
		}
	}
	return nil
}

// chatScope is c's scope, with how many tasks one about marked tasks has.
func (a *app) chatScope(c readmodel.AgentChatSummary) string {
	if c.Scope == readmodel.AgentChatMarked {
		return tChatMarked.F(a.lang, len(c.MarkedGIDs))
	}
	return c.Scope
}

// chatTarget is c's target: its name and gid (the gids of marked tasks are in --json).
func chatTarget(c readmodel.AgentChatSummary) string {
	if c.Scope == readmodel.AgentChatMarked {
		return chatName(c)
	}
	return fmt.Sprintf("%s (%s)", chatName(c), c.TargetGID)
}

// chatName is the target's name as last seen, on one line.
func chatName(c readmodel.AgentChatSummary) string {
	if n := oneline.String(c.TargetName); n != "" {
		return n
	}
	return "-"
}

// chatHead is the head of s on one line, within n characters.
func chatHead(s string, n int) string {
	s = oneline.String(s)
	if r := []rune(s); len(r) > n {
		return string(r[:n-1]) + "…"
	}
	return s
}

// chatTime is an RFC 3339 time as "2006-01-02 15:04" in the local time zone.
func chatTime(s string) string {
	t, err := time.Parse(time.RFC3339Nano, s)
	if err != nil {
		return oneline.String(s)
	}
	return t.Local().Format("2006-01-02 15:04")
}
