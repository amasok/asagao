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
	"syscall"
	"time"

	"github.com/spf13/cobra"

	usecase "github.com/amasok/asagao/internal/app"
	"github.com/amasok/asagao/internal/domain/desk"
	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/termsafe"
)

// watch (Issue #279, design.md): the local activity as it happens, one line each, for a
// watcher outside asagao (an agent woken by a new line). It reads the desk's revision
// every --interval and the activity only when it changed; it never reaches Asana.

// The limits of watch.
const (
	watchIntervalDefault = 2 * time.Second
	watchIntervalMin     = time.Second
	watchIntervalMax     = time.Minute
	// watchMaxFailures reads failed in a row end watch.
	watchMaxFailures = 30
	// watchStoreCheck is how often the store's file is checked for being replaced.
	watchStoreCheck = time.Minute
	// watchSourceLocal is the source of the local activity's lines.
	watchSourceLocal = "local"
)

// watchHooks replace what watch waits with and reads the time from (tests); nil fields
// are the real ones.
type watchHooks struct {
	// wait waits d, or until ctx is done (its error then).
	wait func(ctx context.Context, d time.Duration) error
	now  func() time.Time
	// source wraps what the activity is read from (to count the reads).
	source func(watchSource) watchSource
}

// watchSource is what watch reads: usecase.Query.
type watchSource interface {
	DeskRev(ctx context.Context) (int64, error)
	LocalActivity(ctx context.Context, in usecase.LocalActivityInput) (usecase.LocalActivityPage, error)
}

// watchLine is a line of watch --jsonl (design 3.1): a LocalActivityItem with its source,
// or a gap (Op "gap", After where it was).
type watchLine struct {
	Source     string `json:"source"`
	Seq        int64  `json:"seq,omitempty"`
	At         string `json:"at,omitempty"`
	Op         string `json:"op"`
	TaskGID    string `json:"task_gid,omitempty"`
	SectionGID string `json:"section_gid,omitempty"`
	ProjectGID string `json:"project_gid,omitempty"`
	By         string `json:"by,omitempty"`
	After      *int64 `json:"after,omitempty"`
}

func (a *app) watchCmd() *cobra.Command {
	var jsonl, once bool
	var after int64
	var statePath string
	var interval time.Duration
	cmd := &cobra.Command{
		Use:   "watch [--jsonl] [--after <seq>] [--state <file>] [--interval <dur>] [--once]",
		Short: "Print the changes to the local-only data as they happen, oldest first",
		Long: "Print each change to the local-only data (who did what to which gid) as it happens, as local activity does, oldest first, until Ctrl-C. " +
			"It starts from now, from --after <seq>, or from where the --state file says. Names and texts are not shown, and Asana is not reached.\n" +
			"With --jsonl, each change is a line of JSON with source \"local\" and its seq; op \"gap\" says changes not read were dropped (only the newest " +
			fmt.Sprint(desk.ActivityKept) + " are kept) or the store was made again: read again the tasks you watch.\n" +
			"--state <file> keeps where to go on from (written after the lines are out: a line may come twice, never missed). One watch at a time uses a file.",
		Example: "  asagao watch\n  asagao watch --jsonl --state ~/.local/state/asagao-watch.json >> ~/inbox/events.jsonl",
		Args:    cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			// (before the store is opened, design 2 章)
			if interval < watchIntervalMin || interval > watchIntervalMax {
				return i18n.Errorf(tWatchInterval, watchIntervalMin, watchIntervalMax, interval)
			}
			hasAfter := cmd.Flags().Changed("after")
			if hasAfter && after < 0 {
				return i18n.Errorf(tWatchAfterNeg, after)
			}
			w := &watcher{
				jsonl: jsonl, once: once, interval: interval,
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
			}
			if hasAfter {
				w.cursor, found = after, true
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
			w.src = watchSource(st.App.Query())
			if a.watch != nil && a.watch.source != nil {
				w.src = a.watch.source(w.src)
			}
			if fi, err := os.Stat(path); err == nil {
				w.moved = func() error {
					now, err := os.Stat(path)
					if err != nil || !os.SameFile(fi, now) {
						return i18n.Errorf(tWatchStoreMoved, path)
					}
					return nil
				}
			}
			return w.run(ctx, found)
		},
	}
	cmd.Flags().BoolVar(&jsonl, "jsonl", false, "One line of JSON for each change")
	cmd.Flags().Int64Var(&after, "after", 0, "Print the changes after this seq (with --state, replaces its local seq)")
	cmd.Flags().StringVar(&statePath, "state", "", "The file that keeps where to go on from (made when not there)")
	cmd.Flags().DurationVar(&interval, "interval", watchIntervalDefault, "How often to look for changes (1s to 1m)")
	cmd.Flags().BoolVar(&once, "once", false, "Print the changes up to now and stop, without waiting")
	return cmd
}

// watcher is a run of watch.
type watcher struct {
	src      watchSource
	jsonl    bool
	once     bool
	interval time.Duration
	lang     i18n.Lang
	loc      *time.Location
	hooks    *watchHooks
	// out is the command's output as it is (the lines go through termsafe themselves);
	// errOut is through termsafe.
	out, errOut io.Writer
	// state is the --state file (nil: none); cursor is the local seq printed up to.
	state  *watchState
	cursor int64
	// moved says the store's file was replaced (nil: not checked).
	moved func() error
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
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return nil
	}
}

// run prints the activity after the cursor (or, when found is false, from now) until ctx
// is done (nil: Ctrl-C), the output cannot be written, or --once has caught up (design 5 章).
func (w *watcher) run(ctx context.Context, found bool) error {
	if !found {
		page, err := w.src.LocalActivity(ctx, usecase.LocalActivityInput{Limit: 1})
		if err != nil {
			return quietOnDone(ctx, err)
		}
		w.cursor = page.NextAfter
		if w.state != nil { // (written at once, design 4.3)
			if err := w.state.save(w.cursor); err != nil {
				return err
			}
		}
	}
	if !w.jsonl && !w.once {
		fmt.Fprintln(w.errOut, tWatchWaiting.F(w.lang, w.cursor))
	}
	rev, fails := int64(-1), 0
	checked := w.now()
	for {
		err := w.catchUp(ctx, &rev)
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
			fmt.Fprintln(w.errOut, tWatchReadFailed.F(w.lang, w.interval, err))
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

// catchUp reads the activity after the cursor when the revision is not *rev, prints it
// oldest first and saves the cursor after each page printed.
func (w *watcher) catchUp(ctx context.Context, rev *int64) error {
	r, err := w.src.DeskRev(ctx)
	if err != nil {
		return err
	}
	if r == *rev {
		return nil
	}
	for {
		before := w.cursor
		page, err := w.src.LocalActivity(ctx, usecase.LocalActivityInput{After: &before, Limit: usecase.LocalActivityMaxLimit})
		if err != nil {
			return err
		}
		if err := w.print(page, before); err != nil {
			return writeError{err}
		}
		w.cursor = page.NextAfter
		if (page.Gap || len(page.Items) > 0) && w.state != nil {
			if err := w.state.save(w.cursor); err != nil {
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
			Source: watchSourceLocal, Seq: it.Seq, At: it.At, Op: it.Op,
			TaskGID: it.TaskGID, SectionGID: it.SectionGID, ProjectGID: it.ProjectGID, By: it.By,
		}); err != nil {
			return err
		}
	}
	return nil
}

// writeJSONLine writes v as one line of JSON in one Write, the terminal's control
// characters escaped (termsafe.JSON, design 3.1).
func (w *watcher) writeJSONLine(v watchLine) error {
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
