package cli

import (
	"context"
	"fmt"
	"io"
	"slices"
	"strings"
	"time"

	"github.com/spf13/cobra"

	usecase "github.com/amasok/asagao/internal/app" // the cli package has its own type app
	"github.com/amasok/asagao/internal/domain/gid"
	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/readmodel"
	"github.com/amasok/asagao/internal/richtext"
	"github.com/amasok/asagao/internal/ui/format"
)

// How a write command reports what it did: it sends the outbox right after the write, and
// says what reached Asana, what stays on this computer and what was discarded.

// writeResult is the JSON output of write commands.
type writeResult struct {
	// reported: the command said what it did itself (a write to GitHub, #106).
	reported  bool
	TaskGID   string `json:"task_gid,omitempty"`
	CommentID string `json:"comment_gid,omitempty"`
	// TimeEntryID is the time tracking entry `time add` recorded (its real gid once sent,
	// a local one until then).
	TimeEntryID string `json:"time_entry_gid,omitempty"`
	// SectionGID is the section `section create` made (its Asana gid once sent).
	SectionGID string                `json:"section_gid,omitempty"`
	Sent       bool                  `json:"sent"`
	Push       *readmodel.PushResult `json:"push,omitempty"`
	// Discarded lists queued changes dropped because what they changed was deleted in Asana
	// (by this push or an earlier one not shown yet).
	Discarded []readmodel.Discard `json:"discarded,omitempty"`
	Error     string              `json:"error,omitempty"`
	// Quick is what `task create --quick` read from the name.
	Quick *quickAddJSON `json:"quick,omitempty"`
	// LocalOnly is set for a write to local-only (desk:) data: kept on this computer,
	// nothing is sent (Sent stays false) and nothing is to be retried; Note says so.
	LocalOnly bool   `json:"local_only,omitempty"`
	Note      string `json:"note,omitempty"`
	// Placed says where a new local-only task went (Issue #151 段 2): a local project, or
	// an Asana project where it stays local-only.
	Placed string `json:"placed,omitempty"`
	// Place is where the write goes when not Asana ("github": a GitHub item's field, #106).
	Place string `json:"place,omitempty"`
	// the writes wait for the user's approval (Issue #246)
	approvalFields

	// results are what the use cases said of the writes: which of them were queued to be
	// sent (NeedsPush) and which stay on this computer.
	results []usecase.WriteResult
	// fieldPlan is task field's custom field change, shown by a dry run (Issue #165).
	fieldPlan *usecase.FieldPlan
	// commentPlan is comment add/edit/delete's comment, shown by a dry run (Issue #191).
	commentPlan *usecase.CommentPlan
	// confirmed: written with --confirm; dropping it because Asana's value changed is an
	// error (errBeforeChanged).
	confirmed bool
}

// wrote is r with what the use cases' writes did.
func (r writeResult) wrote(rs ...usecase.WriteResult) writeResult {
	r.results = append(r.results, rs...)
	return r
}

// taskWrite is the result of a write to task g that use case result res tells of.
func taskWrite(g string, res usecase.WriteResult) writeResult {
	return writeResult{TaskGID: g}.wrote(res)
}

// onDesk reports whether r is a write to local-only data only: said so, or every write
// the use cases told of stays on this computer.
func (r writeResult) onDesk() bool {
	if r.LocalOnly {
		return true
	}
	if len(r.results) == 0 {
		return false
	}
	for _, x := range r.results {
		if x.NeedsPush {
			return false
		}
	}
	return true
}

// stays reports whether task g was written where nothing is sent: as the use case's
// result for g says, or (a write that returned none for g) as g's place says.
func (r writeResult) stays(g string) bool {
	for _, x := range r.results {
		if slices.Contains(x.GIDs, g) {
			return !x.NeedsPush
		}
	}
	return usecase.LocalOnly(g)
}

// reportLocalOnly reports a write to local-only data: nothing is pushed.
func (a *app) reportLocalOnly(cmd *cobra.Command, r writeResult, done string) error {
	r.LocalOnly, r.Sent, r.Note = true, false, tNoteLocalOnly.In(a.lang)
	if a.json {
		return a.printJSON(r)
	}
	fmt.Fprintln(cmd.OutOrStdout(), done+tLocalOnlyDone.In(a.lang)) // (what the text output adds to a write to local-only data)
	if r.Placed != "" {
		fmt.Fprintln(cmd.OutOrStdout(), r.Placed)
	}
	return nil
}

// printDiscard prints a dropped change with what the user wrote in full, so it can be
// recovered (copied back into Asana).
func printDiscard(w io.Writer, lang i18n.Lang, d readmodel.Discard) {
	when := ""
	if t, err := time.Parse(time.RFC3339, d.DiscardedAt); err == nil {
		when = "  (" + t.Local().Format("2006-01-02 15:04") + ")"
	}
	fmt.Fprintln(w, "  - "+oneLine(format.DiscardLine(lang, d))+when)
	for _, dt := range format.DiscardDetails(lang, d, richtext.ToEditableMarkdown) {
		fmt.Fprintf(w, "      %s:\n", oneLine(dt.Label))
		for _, l := range strings.Split(strings.TrimRight(dt.Text, "\n"), "\n") {
			fmt.Fprintln(w, "        "+l)
		}
	}
}

// takeDiscards returns the dropped changes not shown yet and marks them as shown. When
// print is set they are printed to w first.
func (a *app) takeDiscards(ctx context.Context, st *Local, w io.Writer, print bool) []readmodel.Discard {
	// on a failure to mark them, they are shown again next time
	t, err := st.App.Outbox().TakeDiscards(ctx)
	if err != nil {
		return nil
	}
	if print { // changes deleted by a reset were confirmed by the user
		printAnnounced(w, a.lang, t.Announce)
	}
	return t.All
}

// printAnnounced prints the dropped changes to tell, under their headings: the changes to
// something deleted in Asana, then the sends of local-only tasks that Asana refused (they
// went back to the desk).
func printAnnounced(w io.Writer, l i18n.Lang, ds []readmodel.Discard) {
	if len(ds) == 0 {
		return
	}
	for i, heading := range format.DiscardHeadings(l) {
		first := true
		for _, d := range ds {
			if format.DiscardGroup(d) != i {
				continue
			}
			if first {
				fmt.Fprintln(w, heading+":")
				first = false
			}
			printDiscard(w, l, d)
		}
	}
	fmt.Fprintln(w, tDiscardsLater.In(l))
}

func (a *app) reportWrite(cmd *cobra.Command, st *Local, r writeResult, done string) error {
	if d, ok := st.Store.(*dryRunStore); ok {
		return a.reportDryRun(cmd, d, r)
	}
	if r.onDesk() {
		return a.reportLocalOnly(cmd, r, done)
	}
	ctx := cmd.Context()
	if f, line, ok := a.awaiting(ctx, st, done); ok { // nothing of it can be sent (Issue #246)
		r.approvalFields = f
		if a.json {
			return a.printJSON(r)
		}
		fmt.Fprintln(cmd.OutOrStdout(), line)
		return nil
	}
	var all, tasks []string // the local-only ones of all are not pushed
	if r.TaskGID != "" {
		all = strings.Split(r.TaskGID, ",")
	}
	for _, g := range all {
		if !r.stays(g) {
			tasks = append(tasks, g)
		}
	}
	rep := a.pushUseCase(st).Run(ctx, a.pushConnect(st), usecase.PushTarget{TaskGIDs: tasks, SectionGID: r.SectionGID, TimeEntryGID: r.TimeEntryID})
	out := cmd.OutOrStdout()
	// The discards not shown yet: this push's and those of an earlier push or another
	// process's (which may have dropped this change while it sent the outbox).
	r.Discarded = a.takeDiscards(ctx, st, out, !a.json)
	rep.Drop(r.Discarded)
	r.Push, r.Sent = rep.Result, rep.Sent
	if rep.Err != nil {
		r.Error = rep.Err.Error()
	}
	for i, k := 0, 0; i < len(all) && k < len(rep.TaskGIDs); i++ {
		if !r.stays(all[i]) {
			all[i], k = rep.TaskGIDs[k], k+1
		}
	}
	r.TaskGID = strings.Join(all, ",")
	r.SectionGID, r.TimeEntryID = rep.SectionGID, rep.TimeEntryGID
	if a.json {
		if err := a.printJSON(r); err != nil {
			return err
		}
	} else {
		fmt.Fprintln(out, a.pushText(ctx, st, rep, done))
	}
	if r.confirmed && rep.Dropped && rep.BeforeChanged {
		return errBeforeChanged
	}
	return nil
}

// pushText says what a write (done) did, with what the push right after it did (rep).
func (a *app) pushText(ctx context.Context, st *Local, rep usecase.PushReport, done string) string {
	switch {
	case rep.Outcome == usecase.PushInboxReadOnly:
		return tPushRefused.F(a.lang, done, readmodel.InboxReadOnlyMessage(a.lang, a.cfg.Auth.Scopes))
	case rep.Outcome == usecase.PushAccountChanged:
		return tPushAccount.F(a.lang, done, i18n.Message(a.lang, accountChanged(ctx, a.lang, st)))
	case rep.Dropped && rep.BeforeChanged:
		return tPushBefore.F(a.lang, done)
	case rep.Cancelled: // by another process, as this was written
		return tPushCancelled.F(a.lang, done)
	case rep.NotKept: // what was not kept is printed above (takeDiscards)
		return tPushNotKept.F(a.lang, done)
	case rep.Returned:
		return tPushReturned.F(a.lang, done)
	case rep.Dropped:
		return tPushDropped.F(a.lang, done)
	case rep.Withdrawn: // the parts and their reasons are printed above (takeDiscards)
		return tPushWithdrawn.F(a.lang, done)
	case rep.Outcome == usecase.PushBusy:
		return tPushBusy.F(a.lang, done)
	case rep.Outcome == usecase.PushNotLoggedIn || rep.Outcome == usecase.PushLoginRejected:
		return tPushLogin.F(a.lang, done, rep.LoginHelp)
	case rep.Err != nil:
		return tPushOffline.F(a.lang, done, i18n.Message(a.lang, rep.Err))
	case !rep.Sent:
		return tPushUnsent.F(a.lang, done)
	}
	return tPushSent.F(a.lang, done)
}

// pushUseCase is the use case that sends the outbox right after a write. Failing to send
// is not an error for the command: the change is saved locally and the next sync sends it.
func (a *app) pushUseCase(st *Local) usecase.PushNow {
	return st.App.PushNow(a.wiring.LoginHelp)
}

// pushConnect connects to Asana for pushUseCase. A dry run never gets there.
func (a *app) pushConnect(st *Local) func(context.Context) (usecase.Pusher, error) {
	return func(ctx context.Context) (usecase.Pusher, error) {
		if a.dryRun {
			return nil, errDryRunSend
		}
		return a.remote(ctx, st).Pusher(ctx, gid.PlaceAsana)
	}
}
