package cli

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/signal"
	"path/filepath"
	"reflect"
	gosync "sync"
	"syscall"
	"time"

	"github.com/spf13/cobra"

	usecase "github.com/amasok/asagao/internal/app" // the cli package has its own type app
	"github.com/amasok/asagao/internal/domain/desk"
	localgid "github.com/amasok/asagao/internal/domain/gid"
	"github.com/amasok/asagao/internal/domain/outbox"
	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/ui/format"
	"github.com/amasok/asagao/internal/xdg"
)

// A dry run (--dry-run) carries out a write command on a throwaway copy of the store
// (VACUUM INTO a private temporary folder): the same checks run and the same changes are
// queued, but on the copy, which is removed afterwards. Nothing is sent to Asana and the
// real store and its outbox are not touched. What the copy's outbox gained is what the
// command would have queued, and it is shown instead of the usual result.

// errDryRunSend guards the paths that reach Asana: a dry run must never get there.
var errDryRunSend = i18n.Errorf(tDryRunSend)

// addDryRunFlag gives a write command the --dry-run flag.
func (a *app) addDryRunFlag(cmd *cobra.Command) *cobra.Command {
	cmd.Flags().BoolVar(&a.dryRun, "dry-run", false, "Change nothing; only show the changes that would be made (nothing is sent to Asana or queued in the outbox)")
	return cmd
}

// dryRunStore is the copy of the store a dry run writes to. Close removes it.
type dryRunStore struct {
	Store
	// app is the use cases over the copy.
	app *usecase.UseCases
	dir string
	// before is the copy's outbox before the command ran; deskAfter the last row of its
	// local-only data's activity then (what the command changed on the desk comes after).
	before    []outbox.Op
	deskAfter int64
	// deskMade are the local-only gids the command made on the copy (deskChanges).
	deskMade map[string]bool
	// unwatch stops removing dir on a signal (removeOnSignal).
	unwatch func()
}

func (d *dryRunStore) Close() error {
	defer d.unwatch()
	return errors.Join(d.Store.Close(), os.RemoveAll(d.dir))
}

// exitOnSignal ends the process after a signal removed a dry run's copy (the tests swap it).
var exitOnSignal = func() { os.Exit(130) }

// removeOnSignal removes dir and ends the process when the dry run is stopped (Ctrl-C,
// SIGTERM): the copy holds the cache, and must not stay in the temporary folder. A folder
// left by a dry run that was killed outright is removed by a later one (removeStaleDryRuns).
// The returned function stops watching.
func removeOnSignal(dir string) (unwatch func()) {
	ch := make(chan os.Signal, 1)
	signal.Notify(ch, os.Interrupt, syscall.SIGTERM)
	done := make(chan struct{})
	go func() {
		select {
		case <-ch:
			_ = os.RemoveAll(dir)
			exitOnSignal()
		case <-done:
		}
	}()
	var once gosync.Once
	return func() {
		once.Do(func() {
			signal.Stop(ch)
			close(done)
		})
	}
}

// openDryRun copies st (which it closes) to a private temporary folder and opens the copy.
func (a *app) openDryRun(ctx context.Context, st *Local) (_ *Local, err error) {
	defer func() { err = errors.Join(err, st.Close()) }()
	removeStaleDryRuns(time.Now())
	dir, err := os.MkdirTemp("", dryRunPrefix) // 0700
	if err != nil {
		return nil, err
	}
	unwatch := removeOnSignal(dir)
	fail := func(err error) (*Local, error) {
		defer unwatch()
		return nil, errors.Join(err, os.RemoveAll(dir))
	}
	path := filepath.Join(dir, "store.db")
	if err := st.CopyTo(ctx, path); err != nil {
		return fail(err)
	}
	cp, err := a.wiring.OpenStore(ctx, path)
	if err != nil {
		return fail(err)
	}
	cp.SetAttachmentDir(filepath.Join(dir, "attachments")) // never the real files
	cp.SetAudit(nil)                                       // a dry run writes nothing (Issue #190)
	// the copy is written for real to show what would change: no confirm token (Issue #189)
	cp.App = cp.App.ForDryRun()
	before, err := cp.App.Query().ListOps(ctx)
	if err != nil {
		return fail(errors.Join(err, cp.Close()))
	}
	acts, err := cp.App.Query().DeskActivity(ctx, 0, 1)
	if err != nil {
		return fail(errors.Join(err, cp.Close()))
	}
	d := &dryRunStore{Store: cp.Store, app: cp.App, dir: dir, before: before, unwatch: unwatch}
	if len(acts) > 0 {
		d.deskAfter = acts[0].ID
	}
	return &Local{Store: d, App: cp.App, Port: cp.Port}, nil
}

// dryRunPrefix starts the name of a dry run's temporary folder.
const dryRunPrefix = "asagao-dry-run-"

// staleDryRun is how old a dry run's folder must be to be taken as left behind (by a dry
// run that was killed, which could not remove it). A dry run takes seconds.
const staleDryRun = time.Hour

// removeStaleDryRuns removes the folders that earlier dry runs left behind. Folders of
// other users (in a shared /tmp) cannot be removed and are left alone.
func removeStaleDryRuns(now time.Time) {
	dirs, _ := filepath.Glob(filepath.Join(os.TempDir(), dryRunPrefix+"*"))
	for _, d := range dirs {
		fi, err := os.Lstat(d)
		if err != nil || !fi.IsDir() || now.Sub(fi.ModTime()) < staleDryRun {
			continue
		}
		_ = os.RemoveAll(d)
	}
}

// plannedChange is one change a dry run would make.
type plannedChange struct {
	// Kind is the outbox kind (update_task, create_task, ...), or for a change made on
	// Asana directly create_project, archive_project, unarchive_project, add_member,
	// remove_member, send_project (the rest of a local project, to the Asana project made
	// before: payload project_gid); for an outbox entry resolved: keep_local, keep_remote, retry, discard.
	//
	// A change to the local-only (desk:) data, which goes to no outbox, is desk_ and what
	// the desk's activity records (desk_create_task, desk_complete_task, ...), with
	// LocalOnly set: it is never sent to Asana.
	Kind        string         `json:"kind"`
	TaskGID     string         `json:"task_gid,omitempty"`
	TaskName    string         `json:"task_name,omitempty"`
	Description string         `json:"description"`
	Payload     map[string]any `json:"payload,omitempty"`
	LocalOnly   bool           `json:"local_only,omitempty"`
}

// cancelledChange is a queued change (outbox entry) a dry run would drop.
type cancelledChange struct {
	ID          int64  `json:"id"`
	Description string `json:"description"`
}

// dryRunResult is the --json output of a dry run.
type dryRunResult struct {
	DryRun  bool            `json:"dry_run"`
	TaskGID string          `json:"task_gid,omitempty"`
	Planned []plannedChange `json:"planned"`
	// Cancelled are queued changes the command would drop (reopening a task whose
	// completion is not sent yet, say).
	Cancelled []cancelledChange `json:"cancelled,omitempty"`
	Quick     *quickAddJSON     `json:"quick,omitempty"`
	// Send is what task send / project send would send to Asana (and leave on this computer).
	Send *usecase.DeskSendPreview `json:"send,omitempty"`
	// GitHub is what task send --github-project would send to GitHub.
	GitHub *usecase.GitHubSendPreview `json:"github,omitempty"`
	// Changes and Confirm are task field's custom field change, before and after, and
	// its confirm token (Issue #165).
	Changes []fieldChangeJSON `json:"changes,omitempty"`
	// CommentDryRun is comment add/edit/delete's comment as it would be written (Issue
	// #191, the same form as MCP's), Confirm its token.
	CommentDryRun *usecase.CommentPlan `json:"comment_dry_run,omitempty"`
	Confirm       string               `json:"confirm,omitempty"`
	// GitHubComment is comment add's comment on a GitHub item (Issue #327).
	GitHubComment *usecase.GitHubCommentPlan `json:"github_comment,omitempty"`
}

// queuedChanges compares the copy's outbox with what it was before the command: the
// entries added or changed, and the ids of those that went away.
func (d *dryRunStore) queuedChanges(ctx context.Context, l i18n.Lang) ([]plannedChange, []cancelledChange, error) {
	after, err := d.app.Query().ListOps(ctx)
	if err != nil {
		return nil, nil, err
	}
	old := map[int64]outbox.Op{}
	for _, op := range d.before {
		old[op.ID] = op
	}
	var planned []plannedChange
	for _, op := range after {
		if prev, ok := old[op.ID]; ok {
			delete(old, op.ID)
			if reflect.DeepEqual(prev, op) {
				continue
			}
		}
		planned = append(planned, plannedChange{
			Kind: string(op.Kind), TaskGID: dryRunGID(op.TaskGID), TaskName: op.TaskName,
			Description: format.DescribeOp(l, op), Payload: op.Payload,
		})
	}
	onDesk, err := d.deskChanges(ctx, l)
	if err != nil {
		return nil, nil, err
	}
	planned = append(planned, onDesk...)
	var cancelled []cancelledChange
	for _, op := range d.before {
		if _, gone := old[op.ID]; gone {
			cancelled = append(cancelled, cancelledChange{ID: op.ID, Description: format.DescribeOp(l, op)})
		}
	}
	return planned, cancelled, nil
}

// deskChanges are the changes to the local-only data the command made on the copy, oldest
// first: the copy's desk activity since the command started (the outbox does not see them).
func (d *dryRunStore) deskChanges(ctx context.Context, l i18n.Lang) ([]plannedChange, error) {
	acts, err := d.app.Query().DeskActivity(ctx, d.deskAfter, 0)
	if err != nil {
		return nil, err
	}
	var out []plannedChange
	for i := len(acts) - 1; i >= 0; i-- {
		a := acts[i]
		g := a.TargetGID
		if deskMade[desk.Action(a.Action)] {
			if d.deskMade == nil {
				d.deskMade = map[string]bool{}
			}
			d.deskMade[g] = true
			g = "" // made on the thrown-away copy only
		}
		out = append(out, plannedChange{Kind: "desk_" + a.Action, TaskGID: g, TaskName: a.Name,
			Description: tDryRunLocalOnly.F(l, format.DescribeDeskActivity(l, a)), LocalOnly: true})
	}
	return out, nil
}

// deskMade are the activities that make what they name: its gid is the copy's only.
var deskMade = map[desk.Action]bool{
	desk.ActionCreateTask: true, desk.ActionCreateProject: true, desk.ActionCreateSection: true,
	desk.ActionAddComment: true, desk.ActionCopy: true, desk.ActionMoveIn: true,
}

// dryRunGID hides a local gid (local:...): it names something only the thrown-away copy has.
func dryRunGID(gid string) string {
	if localgid.IsLocal(gid) {
		return ""
	}
	return gid
}

// reportDryRun shows what a write command would have queued (instead of reportWrite).
func (a *app) reportDryRun(cmd *cobra.Command, d *dryRunStore, r writeResult) error {
	planned, cancelled, err := d.queuedChanges(cmd.Context(), a.lang)
	if err != nil {
		return err
	}
	g := dryRunGID(r.TaskGID)
	if d.deskMade[g] {
		g = ""
	}
	res := dryRunResult{TaskGID: g, Planned: planned, Cancelled: cancelled, Quick: r.Quick}
	if r.fieldPlan != nil {
		res.Changes, res.Confirm = fieldChangesJSON(*r.fieldPlan), r.fieldPlan.Confirm
	}
	if r.commentPlan != nil {
		res.CommentDryRun, res.Confirm = r.commentPlan, r.commentPlan.Confirm
		if res.TaskGID == "" && !r.commentPlan.LocalOnly {
			res.TaskGID = r.commentPlan.TaskGID
		}
	}
	return a.printDryRun(cmd, res)
}

// printDryRun prints a dry run's result.
func (a *app) printDryRun(cmd *cobra.Command, r dryRunResult) error {
	r.DryRun = true
	if r.Planned == nil {
		r.Planned = []plannedChange{}
	}
	if a.json {
		return a.printJSON(r)
	}
	out := cmd.OutOrStdout()
	if len(r.Planned) == 0 && len(r.Cancelled) == 0 {
		fmt.Fprintln(out, tDryRunNone.In(a.lang))
		if r.Changes != nil {
			printFieldPlan(out, a.lang, r.Changes, r.Confirm)
		}
		if r.CommentDryRun != nil {
			printCommentPlan(out, a.lang, r.CommentDryRun, r.Confirm)
		}
		return nil
	}
	if r.Changes != nil {
		defer printFieldPlan(out, a.lang, r.Changes, r.Confirm)
	}
	if r.CommentDryRun != nil {
		defer printCommentPlan(out, a.lang, r.CommentDryRun, r.Confirm)
	}
	if r.GitHubComment != nil {
		defer printGitHubComment(out, a.lang, r.GitHubComment)
	}
	fmt.Fprintln(out, tDryRunHead.In(a.lang))
	for _, p := range r.Planned {
		fmt.Fprintln(out, "  - "+oneLine(p.Description))
	}
	for _, c := range r.Cancelled {
		fmt.Fprintln(out, tDryRunCancel.F(a.lang, c.ID, oneLine(c.Description)))
	}
	var warn []usecase.WarnWord // the words of [local] send_warn_words in what is sent (Issue #328)
	switch {
	case r.Send != nil:
		warn = r.Send.WarnWords
	case r.GitHub != nil:
		warn = r.GitHub.WarnWords
	}
	if s := usecase.WarnWordsNote(a.lang, warn); s != "" {
		fmt.Fprintln(out, s)
	}
	return nil
}

// dryRunPlan prints one change that is made on Asana directly (not through the outbox).
func (a *app) dryRunPlan(cmd *cobra.Command, planned ...plannedChange) error {
	return a.printDryRun(cmd, dryRunResult{Planned: planned})
}

// attachmentCacheDir is where a file to attach is copied before it is sent: in a dry run,
// the copy's folder, so that the real cache is not touched either.
func attachmentCacheDir(st *Local) string {
	if d, ok := st.Store.(*dryRunStore); ok {
		return filepath.Join(d.dir, "attachments")
	}
	return filepath.Join(xdg.CacheDir(), "attachments")
}

// resolveLabels say what resolving an outbox entry would do.
var resolveLabels = map[usecase.ResolveAction]i18n.Text{
	usecase.KeepLocal:  tResolveKeepLocal,
	usecase.KeepRemote: tResolveKeepRemote,
	usecase.Retry:      tResolveRetry,
	usecase.Discard:    tResolveDiscard,
}

// dryRunResolve resolves outbox entry id on the copy (so that the same checks run) and
// says what it would do.
func (a *app) dryRunResolve(cmd *cobra.Command, d *dryRunStore, id int64, act usecase.ResolveAction) error {
	// a dry run's writes do not wait for approval (startAudit), but what the command itself
	// would refuse is refused here too: decided as for the command
	ctx := usecase.DecideApproval(cmd.Context(), a.approvalRequired(), a.actor(), commandWords(cmd), a.lane)
	r, err := d.app.Outbox().Resolve(ctx, id, act)
	if err != nil {
		return err
	}
	what := tDryRunResolve.F(a.lang, id, format.DescribeOp(a.lang, r.Op), resolveLabels[act].In(a.lang))
	for _, s := range format.CancelLines(a.lang, r.Discards) { // (Issue #480)
		what += tListSemicolon.In(a.lang) + s
	}
	return a.dryRunPlan(cmd, plannedChange{
		Kind: string(act), TaskGID: dryRunGID(r.Op.TaskGID), TaskName: r.Op.TaskName, Description: what,
	})
}

// projectName is the cached name of project gid (the gid itself when it is not cached).
func projectName(ctx context.Context, st *Local, gid string) string {
	ps, err := st.App.Query().ListProjects(ctx, false)
	if err == nil {
		for _, p := range ps {
			if p.GID == gid {
				return p.Name
			}
		}
	}
	return gid
}
