package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/signal"
	gosync "sync"
	"syscall"
	"time"

	"github.com/spf13/cobra"

	usecase "github.com/amasok/asagao/internal/app"
	"github.com/amasok/asagao/internal/domain/desk"
	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/readmodel"
	"github.com/amasok/asagao/internal/termsafe"
)

// watch (Issue #279, design.md, design-asana.md 3.1・3.2・4 章): the local activity and the
// changes a sync found to my Asana tasks as they happen, one line each, for a watcher
// outside asagao (an agent woken by a new line). It reads each source's revision every
// --interval and the source only when it changed; it reaches Asana only with --sync.

// The limits of watch.
const (
	watchIntervalDefault = 2 * time.Second
	watchIntervalMin     = time.Second
	watchIntervalMax     = time.Minute
	// watchSyncMin and watchSyncMax bound --sync (design-asana.md 4 章): not shorter than
	// the TUI's sync, as each holds the sync's lock.
	watchSyncMin = 5 * time.Minute
	watchSyncMax = 24 * time.Hour
	// watchMaxFailures reads failed in a row end watch.
	watchMaxFailures = 30
	// watchStoreCheck is how often the store's file is checked for being replaced.
	watchStoreCheck = time.Minute
	// watchSourceLocal and watchSourceAsana are the sources of the lines (--source).
	watchSourceLocal = "local"
	watchSourceAsana = "asana"
)

// watchHooks replace what watch waits with and reads the time from (tests); nil fields
// are the real ones.
type watchHooks struct {
	// wait waits d, or until ctx is done (its error then).
	wait func(ctx context.Context, d time.Duration) error
	now  func() time.Time
	// source wraps what the activity is read from (to count the reads); asana what the
	// Asana changes are read from.
	source func(watchSource) watchSource
	asana  func(asanaWatchSource) asanaWatchSource
	// sync replaces the sync of --sync; syncWait the wait between two.
	sync     func(ctx context.Context) error
	syncWait func(ctx context.Context, d time.Duration) error
	// find replaces procid.Find for agent wait --parent (app.findProcess).
	find func(pid int) (gone func() bool, err error)
	// caller replaces procid.Caller for --parent auto (app.findCaller).
	caller func() (pid int, gone func() bool, err error)
}

// watchSource is what watch reads of the local activity: usecase.Query.
type watchSource interface {
	DeskRev(ctx context.Context) (int64, error)
	LocalActivity(ctx context.Context, in usecase.LocalActivityInput) (usecase.LocalActivityPage, error)
}

// asanaWatchSource is what watch reads of the changes to my Asana tasks: usecase.Query.
type asanaWatchSource interface {
	AsanaChangesRev(ctx context.Context) (int64, error)
	AsanaChanges(ctx context.Context, in usecase.AsanaChangesInput) (usecase.AsanaChangesPage, error)
}

// watchLine is a line of watch --jsonl (design 3.1): a LocalActivityItem with its source,
// or a gap of either source (Op "gap", After where it was).
type watchLine struct {
	Source      string   `json:"source"`
	Seq         int64    `json:"seq,omitempty"`
	At          string   `json:"at,omitempty"`
	Op          string   `json:"op"`
	ApprovalID  string   `json:"approval_id,omitempty"`
	Kind        string   `json:"kind,omitempty"`
	TaskGID     string   `json:"task_gid,omitempty"`
	CommentGID  string   `json:"comment_gid,omitempty"` // (Issue #324: a comment's row only)
	SentTo      string   `json:"sent_to,omitempty"`
	SectionGID  string   `json:"section_gid,omitempty"`
	ProjectGID  string   `json:"project_gid,omitempty"`
	ProjectGIDs []string `json:"project_gids,omitzero"` // (Issue #292: on every row, none on a gap)
	// LocalProjectGIDs: only when there are some (Issue #319).
	LocalProjectGIDs []string `json:"local_project_gids,omitempty"`
	By               string   `json:"by,omitempty"`
	// Lane is a local row's writer's lane (Issue #315): none on a gap.
	Lane  string `json:"lane,omitempty"`
	After *int64 `json:"after,omitempty"`
}

// watchAsanaLine is a line of watch --jsonl for a change to my Asana tasks
// (design-asana.md 3.1): the AsanaChangeItem with its source first.
type watchAsanaLine struct {
	Source string `json:"source"`
	usecase.AsanaChangeItem
}

func (a *app) watchCmd() *cobra.Command {
	var jsonl, once bool
	var after, afterAsana int64
	var statePath, source string
	var projects []string
	var interval, syncEvery time.Duration
	cmd := &cobra.Command{
		Use:   "watch [--jsonl] [--source local|asana] [--after <seq>] [--after-asana <seq>] [--state <file>] [--sync <dur>] [--interval <dur>] [--once] [--project <name|gid>]...",
		Short: "Print the changes to the local-only data and to my Asana tasks (and those listed in local projects) as they happen, oldest first",
		Long: "Print each change to the local-only data (who did what to which gid), as local activity does, and each change a sync found to my Asana tasks " +
			"and to anyone's listed in a local project by reference, " +
			"as task changes does, oldest first, until Ctrl-C. Names and texts are not shown. " +
			"Asana's changes are recorded by any sync (the TUI's, asagao sync, MCP's sync); without one running, add --sync 5m, which pulls (sends nothing) every 5 minutes.\n" +
			"--source local or asana prints one of them only (both by default). Each starts from now, from --after <seq> (local) / --after-asana <seq>, or from where the --state file says.\n" +
			"With --jsonl, each change is a line of JSON with source \"local\" or \"asana\" and its seq; op \"gap\" says changes not read were dropped (only the newest " +
			fmt.Sprint(desk.ActivityKept) + " local ones are kept) or the store was made again: read again the tasks you watch.\n" +
			"--state <file> keeps where to go on from ({\"local\": 1045, \"asana\": 19}; written after the lines are out: a line may come twice, never missed). One watch at a time uses a file.\n" +
			"local_project_gids on a line are the local projects that list its Asana task, or one above it, by reference (left out for none).\n" +
			"--project <name or gid> (repeat it, at most 10) prints only the changes of those projects (their tasks and subtasks, and for a local project the Asana tasks it lists by reference) and the gaps; a name both Asana and " +
			"the local-only data have is Asana's (give the gid for the other). An approval's outcome is a local line too (approval_sent, approval_rejected, approval_failed, approval_held, with approval_id).",
		Example: "  asagao watch\n  asagao watch --jsonl --sync 5m --state ~/.local/state/asagao-watch.json >> ~/inbox/events.jsonl",
		Args:    cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			// (before the store is opened, design 2 章)
			if interval < watchIntervalMin || interval > watchIntervalMax {
				return i18n.Errorf(tWatchInterval, watchIntervalMin, watchIntervalMax, interval)
			}
			if source != "" && source != watchSourceLocal && source != watchSourceAsana {
				return i18n.Errorf(tWatchSource, source)
			}
			watchLocal, watchAsana := source != watchSourceAsana, source != watchSourceLocal
			hasAfter, hasAfterAsana := cmd.Flags().Changed("after"), cmd.Flags().Changed("after-asana")
			switch {
			case hasAfter && after < 0:
				return i18n.Errorf(tWatchAfterNeg, "--after", after)
			case hasAfterAsana && afterAsana < 0:
				return i18n.Errorf(tWatchAfterNeg, "--after-asana", afterAsana)
			case hasAfter && !watchLocal:
				return i18n.Errorf(tWatchAfterSource, "--after", watchSourceAsana)
			case hasAfterAsana && !watchAsana:
				return i18n.Errorf(tWatchAfterSource, "--after-asana", watchSourceLocal)
			case cmd.Flags().Changed("sync") && (syncEvery < watchSyncMin || syncEvery > watchSyncMax):
				return i18n.Errorf(tWatchSyncRange, watchSyncMin, watchSyncMax, syncEvery)
			case cmd.Flags().Changed("sync") && !watchAsana: // (it would hold the sync's lock for nothing)
				return i18n.Errorf(tWatchAfterSource, "--sync", watchSourceLocal)
			}
			if err := usecase.CheckActivityProjects(projects); err != nil {
				return err
			}
			w := &watcher{
				jsonl: jsonl, once: once, interval: interval, syncEvery: syncEvery,
				lang: a.lang, loc: time.Local, hooks: a.watch,
				out: cmd.OutOrStdout(), errOut: termsafe.Writer(cmd.ErrOrStderr()),
			}
			found := false
			if statePath != "" {
				s, local, ok, err := openWatchState(statePath)
				if err != nil {
					return err
				}
				defer s.close()
				w.state, w.cursor, found = s, local, ok
				w.asanaCursor, w.asanaFound = s.asana()
			}
			if hasAfter {
				w.cursor, found = after, true
			}
			if hasAfterAsana {
				w.asanaCursor, w.asanaFound = afterAsana, true
			}

			signal.Ignore(syscall.SIGPIPE) // a reader gone is a write error (design 2 章)
			defer signal.Reset(syscall.SIGPIPE)
			ctx, stop := signal.NotifyContext(cmd.Context(), os.Interrupt, syscall.SIGTERM)
			defer stop()
			path := a.storePath()
			st, err := a.openStore(ctx)
			if err != nil {
				return err
			}
			defer st.Close()
			q := st.App.Query()
			if w.projects, err = q.ResolveActivityProjects(ctx, projects); err != nil {
				return err
			}
			if watchLocal {
				w.src = watchSource(q)
				if a.watch != nil && a.watch.source != nil {
					w.src = a.watch.source(w.src)
				}
			}
			if watchAsana {
				w.asana = asanaWatchSource(q)
				if a.watch != nil && a.watch.asana != nil {
					w.asana = a.watch.asana(w.asana)
				}
			}
			if syncEvery > 0 {
				w.sync = func(ctx context.Context) error { // (pulls only, design-asana.md 4 章)
					_, err := a.remote(ctx, st).Sync(ctx, readmodel.SyncOptions{PullOnly: true})
					return err
				}
				if a.watch != nil && a.watch.sync != nil {
					w.sync = a.watch.sync
				}
				w.accountChanged = func(ctx context.Context) error { return accountChanged(ctx, a.lang, st) }
			}
			w.moved = storeMoved(path, tWatchStoreMoved)
			return w.run(ctx, found)
		},
	}
	cmd.Flags().BoolVar(&jsonl, "jsonl", false, "One line of JSON for each change")
	cmd.Flags().StringVar(&source, "source", "", "Print only the changes of local (the local-only data) or asana (my Asana tasks and those listed in local projects); both when not given")
	cmd.Flags().Int64Var(&after, "after", 0, "Print the local changes after this seq (with --state, replaces its local seq)")
	cmd.Flags().Int64Var(&afterAsana, "after-asana", 0, "Print the Asana changes after this seq (with --state, replaces its asana seq)")
	cmd.Flags().StringVar(&statePath, "state", "", "The file that keeps where to go on from (made when not there)")
	cmd.Flags().DurationVar(&syncEvery, "sync", 0, "Pull from Asana at start and then every this long (5m to 24h; nothing is sent). Without it, Asana is not reached")
	cmd.Flags().DurationVar(&interval, "interval", watchIntervalDefault, "How often to look for changes (1s to 1m)")
	cmd.Flags().BoolVar(&once, "once", false, "Print the changes up to now and stop, without waiting (with --sync, after one sync)")
	cmd.Flags().StringArrayVar(&projects, "project", nil, projectFlagUsage)
	return cmd
}

// storeMoved is a check that the store's file at path is still the one there now, its error
// text with path (nil: it cannot be checked).
func storeMoved(path string, text i18n.Text) func() error {
	fi, err := os.Stat(path)
	if err != nil {
		return nil
	}
	return func() error {
		if now, err := os.Stat(path); err != nil || !os.SameFile(fi, now) {
			return i18n.Errorf(text, path)
		}
		return nil
	}
}

// watcher is a run of watch.
type watcher struct {
	// src is where the local activity is read (nil: not watched, --source asana); asana
	// where the Asana changes are (nil: --source local).
	src       watchSource
	asana     asanaWatchSource
	jsonl     bool
	once      bool
	interval  time.Duration
	syncEvery time.Duration
	lang      i18n.Lang
	loc       *time.Location
	hooks     *watchHooks
	// out is the command's output as it is (the lines go through termsafe themselves);
	// errOut is through termsafe, written under errMu (the sync writes it too).
	out, errOut io.Writer
	errMu       gosync.Mutex
	// state is the --state file (nil: none); cursor is the local seq printed up to,
	// asanaCursor the Asana one (asanaFound: given, not from now).
	state       *watchState
	cursor      int64
	asanaCursor int64
	asanaFound  bool
	// projects are the gids of --project (nil: every row).
	projects []string
	// moved says the store's file was replaced (nil: not checked).
	moved func() error
	// sync is a sync that pulls only (nil: no --sync); accountChanged explains
	// readmodel.ErrAccountChanged, which ends watch.
	sync           func(ctx context.Context) error
	accountChanged func(ctx context.Context) error
}

func (w *watcher) now() time.Time {
	if w.hooks != nil && w.hooks.now != nil {
		return w.hooks.now()
	}
	return time.Now()
}

func (w *watcher) wait(ctx context.Context, d time.Duration) error {
	if w.hooks != nil && w.hooks.wait != nil {
		return w.hooks.wait(ctx, d)
	}
	return sleepCtx(ctx, d)
}

func (w *watcher) syncWait(ctx context.Context, d time.Duration) error {
	if w.hooks != nil && w.hooks.syncWait != nil {
		return w.hooks.syncWait(ctx, d)
	}
	return sleepCtx(ctx, d)
}

// sleepCtx waits d, or until ctx is done (its error then).
func sleepCtx(ctx context.Context, d time.Duration) error {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return nil
	}
}

// errLine writes s and a newline to errOut in one go.
func (w *watcher) errLine(s string) {
	w.errMu.Lock()
	defer w.errMu.Unlock()
	fmt.Fprintln(w.errOut, s)
}

// run prints the changes after the cursors (or, for a source not found, from now) until
// ctx is done (nil: Ctrl-C), the output cannot be written, --once has caught up, or the
// sync of --sync finds another account (design 5 章, design-asana.md 4 章). found is
// whether the local cursor was given.
func (w *watcher) run(ctx context.Context, found bool) error {
	if err := w.start(ctx, found); err != nil {
		return err
	}
	if w.sync == nil {
		return w.loop(ctx)
	}
	if w.once { // one sync, then what it recorded
		if err := w.syncOnce(ctx); err != nil {
			return err
		}
		return w.loop(ctx)
	}
	// the sync in its own goroutine: the reads every interval do not wait for it
	loopCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	fatal := make(chan error, 1)
	done := make(chan struct{})
	go func() {
		defer close(done)
		for {
			if err := w.syncOnce(loopCtx); err != nil {
				fatal <- err
				cancel()
				return
			}
			if loopCtx.Err() != nil || w.syncWait(loopCtx, w.syncEvery) != nil {
				return
			}
		}
	}()
	err := w.loop(loopCtx)
	cancel()
	<-done
	select {
	case f := <-fatal:
		return f
	default:
	}
	return err
}

// start sets the cursors not given to now, saving them at once (design 4.3), and says
// where it waits from.
func (w *watcher) start(ctx context.Context, found bool) error {
	fromNow := false
	if w.src != nil && !found {
		page, err := w.src.LocalActivity(ctx, usecase.LocalActivityInput{Limit: 1})
		if err != nil {
			return quietOnDone(ctx, err)
		}
		w.cursor, fromNow = page.NextAfter, true
	}
	if w.asana != nil && !w.asanaFound {
		page, err := w.asana.AsanaChanges(ctx, usecase.AsanaChangesInput{Limit: 1})
		if err != nil {
			return quietOnDone(ctx, err)
		}
		w.asanaCursor, w.asanaFound, fromNow = page.NextAfter, true, true
	}
	if fromNow {
		if err := w.saveState(); err != nil {
			return err
		}
	}
	if !w.jsonl && !w.once {
		var from string
		if w.src != nil {
			from = tWatchFromLocal.F(w.lang, w.cursor)
		}
		if w.asana != nil {
			if from != "" {
				from += tWatchFromSep.F(w.lang)
			}
			from += tWatchFromAsana.F(w.lang, w.asanaCursor)
		}
		w.errLine(tWatchWaiting.F(w.lang, from))
	}
	return nil
}

// syncOnce runs the sync of --sync: a failure is a line on stderr, and the next one is
// tried at the next time (offline, logged out, another sync running); another account
// ends watch (design-asana.md 4 章).
func (w *watcher) syncOnce(ctx context.Context) error {
	err := w.sync(ctx)
	switch {
	case err == nil || ctx.Err() != nil:
		return nil
	case readmodel.IsErrorIn(err, readmodel.ErrAccountChanged):
		if w.accountChanged != nil {
			return w.accountChanged(ctx)
		}
		return err
	case readmodel.IsErrorIn(err, readmodel.ErrPushBusy):
		w.errLine(tWatchSyncBusy.F(w.lang))
	default:
		w.errLine(tWatchSyncFailed.F(w.lang, i18n.Message(w.lang, err)))
	}
	return nil
}

// loop reads the sources every interval until ctx is done, the output cannot be written,
// or --once has caught up.
func (w *watcher) loop(ctx context.Context) error {
	revs, fails := watchRevs{local: -1, asana: -1}, 0
	checked := w.now()
	for {
		err := w.catchUp(ctx, &revs)
		var we writeError
		switch {
		case errors.As(err, &we): // (before Ctrl-C: a reader gone is not a clean end)
			return we.err
		case ctx.Err() != nil:
			return nil
		case err != nil && w.once: // (--once does not wait to try again)
			return err
		case err != nil:
			fails++
			if fails >= watchMaxFailures {
				return i18n.Errorf(tWatchGiveUp, fails, err)
			}
			w.errLine(tWatchReadFailed.F(w.lang, w.interval, err))
		default:
			fails = 0
		}
		if w.once {
			return nil
		}
		if w.moved != nil && w.now().Sub(checked) >= watchStoreCheck {
			checked = w.now()
			if err := w.moved(); err != nil {
				return err
			}
		}
		if err := w.wait(ctx, w.interval); err != nil {
			return nil // (ctx done)
		}
	}
}

// writeError is an error of writing the output (or the state): watch ends on it.
type writeError struct{ err error }

func (e writeError) Error() string { return e.err.Error() }

// watchRevs are the revisions of the sources last read up to (-1: not yet).
type watchRevs struct{ local, asana int64 }

// catchUp reads each source whose revision changed: the local one, then Asana's
// (design-asana.md 3.1, 並び).
func (w *watcher) catchUp(ctx context.Context, revs *watchRevs) error {
	if w.src != nil {
		if err := w.catchUpLocal(ctx, &revs.local); err != nil {
			return err
		}
	}
	if w.asana != nil {
		if err := w.catchUpAsana(ctx, &revs.asana); err != nil {
			return err
		}
	}
	return nil
}

// catchUpLocal reads the activity after the cursor when the revision is not *rev, prints
// it oldest first and saves the cursor after each page printed.
func (w *watcher) catchUpLocal(ctx context.Context, rev *int64) error {
	r, err := w.src.DeskRev(ctx)
	if err != nil {
		return err
	}
	if r == *rev {
		return nil
	}
	for {
		before := w.cursor
		page, err := w.src.LocalActivity(ctx, usecase.LocalActivityInput{After: &before, Limit: usecase.LocalActivityMaxLimit, Projects: w.projects})
		if err != nil {
			return err
		}
		if err := w.print(page, before); err != nil {
			return writeError{err}
		}
		w.cursor = page.NextAfter
		// (also when --project left every row out: the rows read are not read again, Issue #292)
		if page.Gap || len(page.Items) > 0 || page.NextAfter != before {
			if err := w.saveState(); err != nil {
				return writeError{err}
			}
		}
		if !page.HasMore {
			break
		}
	}
	*rev = r
	return nil
}

// catchUpAsana is catchUpLocal for the changes to my Asana tasks: their newest seq is
// their revision (design-asana.md 3.2).
func (w *watcher) catchUpAsana(ctx context.Context, rev *int64) error {
	r, err := w.asana.AsanaChangesRev(ctx)
	if err != nil {
		return err
	}
	if r == *rev {
		return nil
	}
	for {
		before := w.asanaCursor
		page, err := w.asana.AsanaChanges(ctx, usecase.AsanaChangesInput{After: &before, Limit: usecase.AsanaChangesMaxLimit, Projects: w.projects})
		if err != nil {
			return err
		}
		if err := w.printAsana(page, before); err != nil {
			return writeError{err}
		}
		w.asanaCursor = page.NextAfter
		if page.Gap || len(page.Items) > 0 || page.NextAfter != before {
			if err := w.saveState(); err != nil {
				return writeError{err}
			}
		}
		if !page.HasMore {
			break
		}
	}
	*rev = r
	return nil
}

// saveState writes the cursors of the sources watched into the --state file (if any).
func (w *watcher) saveState() error {
	if w.state == nil {
		return nil
	}
	seqs := map[string]int64{}
	if w.src != nil {
		seqs[watchStateLocal] = w.cursor
	}
	if w.asana != nil {
		seqs[watchStateAsana] = w.asanaCursor
	}
	return w.state.save(seqs)
}

// print writes page's gap and items, oldest first.
func (w *watcher) print(page usecase.LocalActivityPage, after int64) error {
	items := make([]usecase.LocalActivityItem, len(page.Items))
	for i, it := range page.Items { // (the page is newest first)
		items[len(items)-1-i] = it
	}
	if !w.jsonl {
		if page.Gap {
			if _, err := fmt.Fprintln(termsafe.Writer(w.out), tWatchGapLine.F(w.lang, tActivityGap.F(w.lang, desk.ActivityKept))); err != nil {
				return err
			}
		}
		return writeActivityLines(termsafe.Writer(w.out), w.lang, items, w.loc)
	}
	if page.Gap {
		at := w.now().UTC().Format(time.RFC3339Nano)
		if err := w.writeJSONLine(watchLine{Source: watchSourceLocal, Op: "gap", At: at, After: &after}); err != nil {
			return err
		}
	}
	for _, it := range items {
		if err := w.writeJSONLine(watchLine{
			Source: watchSourceLocal, Seq: it.Seq, At: it.At, Op: it.Op, ApprovalID: it.ApprovalID, Kind: it.Kind,
			TaskGID: it.TaskGID, CommentGID: it.CommentGID, SentTo: it.SentTo, SectionGID: it.SectionGID, ProjectGID: it.ProjectGID,
			ProjectGIDs: it.ProjectGIDs, LocalProjectGIDs: it.LocalProjectGIDs, By: it.By, Lane: it.Lane,
		}); err != nil {
			return err
		}
	}
	return nil
}

// printAsana writes page's gap and items, oldest first (design-asana.md 3.1).
func (w *watcher) printAsana(page usecase.AsanaChangesPage, after int64) error {
	items := make([]usecase.AsanaChangeItem, len(page.Items))
	for i, it := range page.Items { // (the page is newest first)
		items[len(items)-1-i] = it
	}
	if !w.jsonl {
		if page.Gap {
			if _, err := fmt.Fprintln(termsafe.Writer(w.out), tWatchGapLine.F(w.lang, tAsanaChangesGap.F(w.lang))); err != nil {
				return err
			}
		}
		return writeAsanaChangeLines(termsafe.Writer(w.out), w.lang, items, w.loc)
	}
	if page.Gap {
		at := w.now().UTC().Format(time.RFC3339Nano)
		if err := w.writeJSONLine(watchLine{Source: watchSourceAsana, Op: "gap", At: at, After: &after}); err != nil {
			return err
		}
	}
	for _, it := range items {
		if err := w.writeJSONLine(watchAsanaLine{Source: watchSourceAsana, AsanaChangeItem: it}); err != nil {
			return err
		}
	}
	return nil
}

// writeJSONLine writes v as one line of JSON in one Write, the terminal's control
// characters escaped (termsafe.JSON, design 3.1).
func (w *watcher) writeJSONLine(v any) error {
	b, err := json.Marshal(v)
	if err != nil {
		return err
	}
	out, ok := termsafe.JSON(b, "")
	if !ok {
		return i18n.Errorf(tWatchLineBad) // (json.Marshal's output is valid)
	}
	var line []byte
	if line, err = compactLine(out); err != nil {
		return err
	}
	_, err = w.out.Write(line)
	return err
}

// compactLine is b (valid JSON) on one line, with a newline at the end.
func compactLine(b []byte) ([]byte, error) {
	var c bytes.Buffer
	if err := json.Compact(&c, b); err != nil {
		return nil, err
	}
	c.WriteByte('\n')
	return c.Bytes(), nil
}

// quietOnDone is nil when ctx is done (Ctrl-C while reading), err otherwise.
func quietOnDone(ctx context.Context, err error) error {
	if ctx.Err() != nil {
		return nil
	}
	return err
}
