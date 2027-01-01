package cli

import (
	"context"
	"errors"
	"fmt"
	"io"
	"slices"
	"strconv"

	"github.com/spf13/cobra"

	usecase "github.com/amasok/asagao/internal/app"
	"github.com/amasok/asagao/internal/domain/gid"
	"github.com/amasok/asagao/internal/domain/outbox"
	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/readmodel"
	"github.com/amasok/asagao/internal/ui/format"
)

// asagao outbox send (Issue #331, openspec/changes/archive/2026-12-23-tui-leftovers/design-331.md 5 章).

var (
	tSendDryHead  = i18n.New("次の順に送ります（--dry-run のため、何も送っていません）:", "These would be sent, in this order (--dry-run: nothing was sent):")
	tSendDryFirst = i18n.New("  - #%d  %s（先に要るもの）", "  - #%d  %s (needed first)")
	tSendDryOne   = i18n.New("  - #%d  %s", "  - #%d  %s")
	tSendDryLeft  = i18n.New("残りの %d 件は、次の sync で送ります", "The next sync sends the other %d")
)

// sendChangeJSON is a change of outbox send's --json.
type sendChangeJSON struct {
	ID          int64       `json:"id"`
	Kind        outbox.Kind `json:"kind,omitempty"`
	TaskGID     string      `json:"task_gid,omitempty"`
	TaskName    string      `json:"task_name,omitempty"`
	Description string      `json:"description,omitempty"`
	// Needed is set for a change that was not chosen, but must go first.
	Needed bool   `json:"needed,omitempty"`
	Reason string `json:"reason,omitempty"`
}

// sendJSON is outbox send's --json: what arrived (sent: the chosen ones; needed: those that
// had to go first), and what did not, with why.
type sendJSON struct {
	DryRun    bool             `json:"dry_run,omitempty"`
	Sent      []sendChangeJSON `json:"sent"`
	Needed    []sendChangeJSON `json:"needed"`
	Remaining int              `json:"remaining"`
	Waiting   []sendChangeJSON `json:"waiting,omitempty"`
	Failed    []sendChangeJSON `json:"failed,omitempty"`
	Conflicts []sendChangeJSON `json:"conflicts,omitempty"`
	Held      []sendChangeJSON `json:"held,omitempty"`
	Discarded []sendChangeJSON `json:"discarded,omitempty"`
	// Gone are chosen changes another asagao sent or cancelled before this send.
	Gone []sendChangeJSON `json:"gone,omitempty"`
	// Blocked must be settled (or sent) first: nothing was sent.
	Blocked []sendChangeJSON `json:"blocked,omitempty"`
}

func (a *app) sendChange(op outbox.Op, needed bool, why string) sendChangeJSON {
	op = outbox.ShownOp(op)
	c := sendChangeJSON{ID: op.ID, Kind: op.Kind, TaskGID: op.TaskGID, TaskName: op.TaskName, Needed: needed, Reason: why}
	if op.Kind != "" {
		c.Description = format.DescribeOp(a.lang, op)
	}
	return c
}

func (a *app) outboxSendCmd() *cobra.Command {
	return a.addDryRunFlag(&cobra.Command{
		Use:   "send <id>...",
		Short: "Send only these changes now, with what must go before them (the rest goes with the next sync)",
		Long: `Send only the changes with these ids (asagao outbox list) now, together with the
changes that must go before them. The others are not kept back: the next sync sends them.

It changes nothing in what is sent, so it also works with [write] approval = "required", as
asagao sync does; outbox resolve, retry and discard decide what becomes of a change, and
are refused then. A change in conflict or failed cannot be sent before it is resolved.

The exit code is not 0 when one of the changes given did not arrive. --dry-run shows what
would be sent first.`,
		Args: cobra.MinimumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			var ids []int64
			for _, arg := range args {
				id, err := strconv.ParseInt(arg, 10, 64)
				if err != nil {
					return i18n.Errorf(tOutboxID, arg)
				}
				if !slices.Contains(ids, id) {
					ids = append(ids, id)
				}
			}
			ctx := cmd.Context()
			st, err := a.openStore(ctx)
			if err != nil {
				return err
			}
			defer st.Close()
			if _, ok := st.Store.(*dryRunStore); ok {
				return a.dryRunSend(ctx, cmd.OutOrStdout(), st, ids)
			}
			return a.sendOnly(ctx, cmd.OutOrStdout(), st, ids)
		},
	})
}

// dryRunSend shows what sending ids alone would send, in its order.
func (a *app) dryRunSend(ctx context.Context, out io.Writer, st *Local, ids []int64) error {
	plan, err := st.App.Outbox().PlanSend(ctx, ids)
	if err != nil {
		return err
	}
	order := plan.Order()
	stopped := plan.Stopped(a.lang)
	if a.json {
		r := sendJSON{DryRun: true, Sent: []sendChangeJSON{}, Needed: []sendChangeJSON{}, Remaining: plan.Left}
		for _, op := range slices.Concat(plan.Blocked, plan.Sending) {
			r.Blocked = append(r.Blocked, a.sendChange(op, true, format.OpLabel(a.lang, op)))
		}
		if stopped != "" {
			r.Remaining += len(order)
			order = nil
		}
		for _, op := range order {
			if slices.Contains(ids, op.ID) {
				r.Sent = append(r.Sent, a.sendChange(op, false, ""))
			} else {
				r.Needed = append(r.Needed, a.sendChange(op, true, ""))
			}
		}
		if err := a.printJSON(r); err != nil {
			return err
		}
	}
	if stopped != "" {
		return errors.New(stopped)
	}
	if a.json {
		return nil
	}
	fmt.Fprintln(out, tSendDryHead.In(a.lang))
	for _, op := range order {
		t := tSendDryFirst
		if slices.Contains(ids, op.ID) {
			t = tSendDryOne
		}
		fmt.Fprintln(out, t.F(a.lang, op.ID, oneLine(format.DescribeOp(a.lang, op))))
	}
	if plan.Left > 0 {
		fmt.Fprintln(out, tSendDryLeft.F(a.lang, plan.Left))
	}
	return nil
}

// triedError is the error of an outbox send that went as far as sending: what did not arrive
// is still queued, or may have reached the service with the answer lost. It was not refused,
// so the record gets no refused line (startAudit); the push writes what became of a change.
type triedError struct{ error }

func (e *triedError) Unwrap() error { return e.error }

// sendOnly sends ids alone and says what became of them: an error when one did not arrive.
func (a *app) sendOnly(ctx context.Context, out io.Writer, st *Local, ids []int64) (err error) {
	if _, err := st.App.Outbox().PlanSend(ctx, ids); err != nil { // (refuses what cannot be chosen)
		return err
	}
	rep, err := st.App.Outbox().SendOnly(ctx, ids, nil, a.pushUseCase(st), func(ctx context.Context, p gid.Place) (usecase.Pusher, error) {
		return a.remote(ctx, st).Pusher(ctx, p)
	})
	if err != nil {
		return err
	}
	if rep.Asana != nil || rep.GitHub != nil {
		defer func() {
			if err != nil {
				err = &triedError{err}
			}
		}()
	}
	if a.json {
		if err := a.printJSON(a.sendResult(rep)); err != nil {
			return err
		}
		var told []int64 // (in the result)
		for _, c := range rep.Changes {
			for _, d := range c.Discards {
				if d.ID != 0 {
					told = append(told, d.ID)
				}
			}
		}
		if len(told) > 0 {
			_ = st.App.Outbox().MarkDiscardsNotified(ctx, told)
		}
	} else {
		a.takeDiscards(ctx, st, out, true) // what was dropped, with the text written
	}
	said := rep.Summary(a.lang)
	if rep.Asana != nil && rep.Asana.Outcome == usecase.PushAccountChanged {
		said = i18n.Message(a.lang, accountChanged(ctx, a.lang, st))
	}
	if !rep.AllSent() {
		return errors.New(said)
	}
	if !a.json {
		fmt.Fprintln(out, said)
	}
	return nil
}

func (a *app) sendResult(rep usecase.SendReport) sendJSON {
	r := sendJSON{Sent: []sendChangeJSON{}, Needed: []sendChangeJSON{}, Remaining: rep.Left}
	for _, op := range slices.Concat(rep.Plan.Blocked, rep.Plan.Sending) {
		r.Blocked = append(r.Blocked, a.sendChange(op, true, format.OpLabel(a.lang, op)))
	}
	for _, c := range rep.Changes {
		j := a.sendChange(c.Op, !c.Chosen, rep.Why(a.lang, c))
		to := &r.Waiting
		switch c.State {
		case readmodel.SendSent:
			if to = &r.Sent; !c.Chosen {
				to = &r.Needed
			}
		case readmodel.SendFailed:
			to = &r.Failed
		case readmodel.SendConflict:
			to = &r.Conflicts
		case readmodel.SendHeld:
			to = &r.Held
		case readmodel.SendDiscarded:
			to = &r.Discarded
		case readmodel.SendGone:
			to = &r.Gone
		}
		*to = append(*to, j)
	}
	return r
}
