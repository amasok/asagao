package cli

import (
	"bufio"
	"fmt"
	"io"
	"strconv"
	"strings"
	"time"

	"github.com/spf13/cobra"

	usecase "github.com/amasok/asagao/internal/app"
	"github.com/amasok/asagao/internal/domain/agentchat"
	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/termsafe"
)

// chatApplyCmd is `chat apply` (Issue #262 段 4, openspec/changes/archive/2026-12-15-agent-chat
// design-proposals.md 4 章): the proposals of a turn, made on this computer only after
// the user picks them and says yes. Without a terminal, both --pick and --yes are needed.
func (a *app) chatApplyCmd() *cobra.Command {
	var turn int
	var pick string
	var dryRun, yes bool
	cmd := &cobra.Command{
		Use:   "apply <id>",
		Short: "Make the proposals of a turn (the last one, or --turn N) as local-only subtasks and notes",
		Long: "Lists the proposals of the agent's answer (its asagao-proposals block, or its list) and makes those picked,\n" +
			"on this computer only: nothing goes to Asana. Where each goes must be in the conversation's material.\n" +
			"On a terminal it asks which ones and then y/N; otherwise --pick and --yes are both needed.\n" +
			"A proposal made already is made again only after asking on a terminal.",
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			ctx := cmd.Context()
			st, err := a.openStore(ctx)
			if err != nil {
				return err
			}
			defer st.Close()
			ps := st.App.Proposals(time.Now, a.lang)
			tp, err := ps.Read(ctx, args[0], turn, !dryRun)
			if err != nil {
				return err
			}
			w := termsafe.Writer(cmd.OutOrStdout())
			ew := termsafe.Writer(cmd.ErrOrStderr())
			if !a.json {
				a.printProposals(w, tp, false)
			}
			if len(tp.Items) == 0 {
				if a.json {
					return a.printJSON(usecase.ApplyResult{TurnProposals: tp})
				}
				return nil
			}
			terminal := terminalIO(cmd)
			in := bufio.NewReader(cmd.InOrStdin())
			if pick == "" && !cmd.Flags().Changed("pick") {
				if !terminal {
					fmt.Fprintln(ew, tPropNeedFlags.In(a.lang))
					if a.json {
						return a.printJSON(usecase.ApplyResult{TurnProposals: tp})
					}
					return nil
				}
				fmt.Fprint(w, tPropPickAsk.In(a.lang))
				pick = readLine(in)
				if pick == "" {
					fmt.Fprintln(w, tPropNothing.In(a.lang))
					return nil
				}
			}
			picks, err := parsePick(pick, len(tp.Items))
			if err != nil {
				return err
			}
			apply := usecase.ApplyInput{Chat: tp.Chat.ID, Turn: tp.Turn, Pick: picks, DryRun: dryRun}
			if dryRun {
				res, err := ps.Apply(ctx, apply)
				if err != nil {
					return err
				}
				if a.json {
					return a.printJSON(res)
				}
				return a.printApplied(w, res, true)
			}
			if !yes && !terminal {
				fmt.Fprintln(ew, tPropNeedFlags.In(a.lang))
				return nil
			}
			var again []string
			subtasks, memos := 0, 0
			for _, n := range picks {
				if n < 1 || n > len(tp.Items) {
					continue // parsePick keeps them out; Apply refuses them
				}
				st := tp.Items[n-1]
				if len(st.Applied) > 0 {
					again = append(again, strconv.Itoa(n))
				}
				if !st.Placeable {
					continue
				}
				if st.Kind == agentchat.KindMemo {
					memos++
				} else {
					subtasks++
				}
			}
			if len(again) > 0 && terminal {
				fmt.Fprint(w, tPropAgainAsk.F(a.lang, strings.Join(again, ",")))
				apply.Again = readYes(strings.NewReader(readLine(in) + "\n"))
			}
			if !yes {
				fmt.Fprint(w, tPropConfirm.F(a.lang, subtasks, memos))
				if !readYes(strings.NewReader(readLine(in) + "\n")) {
					fmt.Fprintln(w, tPropNothing.In(a.lang))
					return nil
				}
			}
			res, err := ps.Apply(ctx, apply)
			if err != nil {
				return err
			}
			if a.json {
				return a.printJSON(res)
			}
			return a.printApplied(w, res, false)
		},
	}
	cmd.Flags().IntVar(&turn, "turn", 0, "The turn (from 1; default: the last)")
	cmd.Flags().StringVar(&pick, "pick", "", "The proposals to make: numbers like 1,3, or all")
	cmd.Flags().BoolVar(&dryRun, "dry-run", false, "Only list the proposals picked and check where they go; write nothing")
	cmd.Flags().BoolVarP(&yes, "yes", "y", false, "Do not ask y/N (needed without a terminal)")
	return cmd
}

// readLine is the next line of in, without its line break and the spaces around it.
func readLine(in *bufio.Reader) string {
	line, _ := in.ReadString('\n')
	return strings.TrimSpace(line)
}

// parsePick reads --pick: numbers separated by commas (or spaces), or all (1 to n).
func parsePick(s string, n int) ([]int, error) {
	s = strings.TrimSpace(s)
	if strings.EqualFold(s, "all") {
		out := make([]int, n)
		for i := range out {
			out[i] = i + 1
		}
		return out, nil
	}
	var out []int
	for _, f := range strings.FieldsFunc(s, func(r rune) bool { return r == ',' || r == ' ' || r == '、' }) {
		k, err := strconv.Atoi(f)
		if err != nil || k < 1 || k > n {
			return nil, i18n.Errorf(tPropBadPick, s)
		}
		out = append(out, k)
	}
	if len(out) == 0 {
		return nil, i18n.Errorf(tPropBadPick, s)
	}
	return out, nil
}

// proposalHeadChars is how much of a description or a note `chat apply` shows.
const proposalHeadChars = 200

// printProposals writes the proposals of a turn: number, kind, where it goes, its text
// (all of it with full, else its head), and whether it can be made or was made.
func (a *app) printProposals(w io.Writer, tp usecase.TurnProposals, full bool) {
	l := a.lang
	if len(tp.Items) == 0 {
		fmt.Fprintln(w, tPropNone.F(l, tp.Turn))
	} else if tp.Source == agentchat.SourceList {
		fmt.Fprintln(w, tPropHeadList.F(l, tp.Turn, len(tp.Items)))
	} else {
		fmt.Fprintln(w, tPropHeadBlock.F(l, tp.Turn, len(tp.Items)))
	}
	for _, c := range []struct {
		n int
		t i18n.Text
	}{{tp.BadLines, tPropBadLines}, {tp.UnknownKinds, tPropUnknownKinds}, {tp.Skipped, tPropSkipped}, {tp.Over, tPropOver}} {
		if c.n > 0 {
			fmt.Fprintln(w, c.t.F(l, c.n))
		}
	}
	if tp.MaterialErr != "" && len(tp.Items) > 0 {
		fmt.Fprintln(w, tPropMaterialErr.F(l, tp.MaterialErr))
	}
	for _, st := range tp.Items {
		fmt.Fprintf(w, "  %d. %s\n", st.N, a.proposalLine(tp, st))
		if text := st.Text; text != "" {
			rest := 0
			if r := []rune(text); !full && len(r) > proposalHeadChars {
				text, rest = string(r[:proposalHeadChars]), len(r)-proposalHeadChars
			}
			for _, line := range strings.Split(text, "\n") {
				fmt.Fprintln(w, "     │ "+line)
			}
			if rest > 0 {
				fmt.Fprintln(w, tPropRest.F(l, rest, tp.Chat.ID, tp.Turn))
			}
		}
		switch {
		case !st.Placeable:
			fmt.Fprintln(w, tPropNotPlace.F(l, st.Reason))
		case st.Applying:
			fmt.Fprintln(w, tPropApplying.In(l))
		case len(st.Applied) > 0:
			fmt.Fprintln(w, tPropApplied.F(l, strings.Join(st.Applied, ", ")))
		}
	}
}

// proposalLine is what a proposal makes and where, on one line.
func (a *app) proposalLine(tp usecase.TurnProposals, st usecase.ProposalState) string {
	l := a.lang
	project := tp.Chat.Scope == string(usecase.AskScopeProject)
	name := st.PlaceName
	if name == "" {
		name = "-"
	}
	var s string
	if st.Kind == agentchat.KindMemo {
		s = tPropMemo.In(l)
		switch {
		case project && st.Place == "":
			s += tPropMemoTask.F(l, name, st.PlaceGID)
		default:
			s += tPropOnThread.F(l, name, st.PlaceGID)
		}
	} else {
		s = tPropSubtask.F(l, st.Name)
		switch {
		case st.PlaceSection:
			s += tPropInSection.F(l, name, st.PlaceGID)
		case project && st.Place == "":
			s += tPropFirstSection.F(l, name, st.PlaceGID)
		default:
			s += tPropOnTask.F(l, name, st.PlaceGID)
		}
	}
	if st.Source == agentchat.SourceList {
		s += tPropFromList.In(l)
	}
	return s
}

// printApplied writes what Apply did: with a dry run what it would make, else the gids
// made, then those not made and why.
func (a *app) printApplied(w io.Writer, res usecase.ApplyResult, dryRun bool) error {
	l := a.lang
	if dryRun {
		// a dry run: those picked that are not refused
		var ok []usecase.ProposalState
		for _, st := range res.Picked {
			refused := false
			for _, nm := range res.NotMade {
				refused = refused || nm.N == st.N
			}
			if !refused {
				ok = append(ok, st)
			}
		}
		fmt.Fprintln(w, tPropDryRun.F(l, len(ok)))
		for _, st := range ok {
			fmt.Fprintln(w, tPropDryRunItem.F(l, st.N, a.proposalLine(res.TurnProposals, st)))
		}
	} else if len(res.Made) > 0 {
		fmt.Fprintln(w, tPropMade.F(l, len(res.Made)))
		for _, m := range res.Made {
			what := m.Name
			if m.Kind == agentchat.KindMemo && what == "" {
				what = tPropMadeMemo.F(l, m.PlacedOn)
			}
			fmt.Fprintln(w, tPropMadeLine.F(l, m.GID, what))
		}
	}
	if len(res.NotMade) > 0 {
		fmt.Fprintln(w, tPropNotMade.F(l, len(res.NotMade)))
		for _, nm := range res.NotMade {
			fmt.Fprintln(w, tPropNotMadeLine.F(l, nm.N, nm.Reason))
		}
	}
	if !dryRun && len(res.Made) == 0 {
		fmt.Fprintln(w, tPropNothing.In(l))
	}
	return nil
}
