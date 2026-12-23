package cli

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/spf13/cobra"

	usecase "github.com/amasok/asagao/internal/app"
	"github.com/amasok/asagao/internal/domain/agentwatch"
	"github.com/amasok/asagao/internal/domain/pullreq"
	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/readmodel"
	"github.com/amasok/asagao/internal/termsafe"
	"github.com/amasok/asagao/internal/ui/format"
)

// agent wait and agent list (Issue #361, openspec/changes/agent-watch design-wait.md): an
// agent that has a shell waits for what the user does, and is shown to the user as watching
// while it does. The watcher's id is what allows taking its requests: agent wait says the
// caller's own, and nothing else says any (design.md 4.3).

const (
	agentWaitDefault = 10 * time.Minute
	agentWaitMax     = 24 * time.Hour
	// agentWriteFor is how long a write of the watcher's record may take.
	agentWriteFor = 2 * time.Second
	// envWatcherName is the environment variable that does what --watcher does (arguments
	// are seen by other processes).
	envWatcherName = "ASAGAO_WATCHER"
)

func (a *app) agentCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "agent",
		Short: "For an agent: wait for what the user does (wait); list the agents that watch (list)",
	}
	cmd.AddCommand(a.agentWaitCmd(), a.agentListCmd())
	return cmd
}

func (a *app) agentWaitCmd() *cobra.Command {
	var in usecase.WaitInput
	var watcher string
	cmd := &cobra.Command{
		Use:   "wait [--cursor <cursor>] [--wait <dur>] [--source requests|local|asana]... [--project <name|gid>]... [--only-lane <lane>] [--include-agents] [--watcher <id>]",
		Short: "Wait until the user asks this agent something, or the local-only data or Asana's tasks change, print it and end",
		Long: "Wait for something new, print it and end: a request the user made to this agent with @ in the TUI, the user's changes to the local-only data and the outcomes of approvals " +
			"(rows as local activity's), and what syncs found changed in Asana (rows as task changes'). Names and texts are not shown. While it waits, the user sees the agent as watching.\n" +
			"An agent runs it in the background with --json: that it ended is what wakes the agent. Then pass the cursor and the watcher of the answer as --cursor and --watcher (or ASAGAO_WATCHER) " +
			"to the next wait: every row comes at least once, and the agent stays the same watcher. Without --cursor it waits from now.\n" +
			"status is activity, or timeout when nothing came within --wait (exit code 0 too). has_more: wait again, it returns at once. gap: changes were dropped before they were read: read again the tasks you watch.\n" +
			"The user's changes are those made in the TUI and asagao web; --include-agents adds other agents' and the CLI's (not your own). An agent whose ASAGAO_ACTOR is not set writes as the CLI. " +
			"It does not sync: Asana's changes come when the TUI or a sync finds them.",
		Example: "  asagao agent wait --json\n  asagao agent wait --json --wait 1h --source requests --source local",
		Args:    cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			if in.Wait < 0 || in.Wait > agentWaitMax { // (before the store is opened)
				return i18n.Errorf(tAgentWaitRange, agentWaitMax, in.Wait)
			}
			if err := in.Check(); err != nil {
				return err
			}
			fromEnv := false
			if watcher == "" {
				getenv := a.wiring.Getenv
				if getenv == nil {
					getenv = os.Getenv
				}
				watcher = strings.TrimSpace(getenv(envWatcherName))
				fromEnv = watcher != ""
			}
			if watcher == "" {
				watcher = usecase.NewWatcherID()
			} else if !agentwatch.IsWatcherID(watcher) {
				return i18n.Errorf(tAgentWatcherBad) // (without what was given: it is a secret)
			}

			ctx, stop := signal.NotifyContext(cmd.Context(), os.Interrupt, syscall.SIGTERM)
			defer stop()
			st, err := a.openStore(ctx)
			if err != nil {
				return err
			}
			defer st.Close()
			if in.Projects, err = st.App.Query().ResolveActivityProjects(ctx, in.Projects); err != nil {
				return err
			}
			activity := st.App.Activity(a.agentNow())
			if a.watch != nil && a.watch.wait != nil {
				activity.Now, activity.Sleep = a.agentNow(), a.watch.wait
			}
			in.Watcher, in.OwnLane, in.Moved = watcher, a.lane, storeMoved(a.storePath(), tAgentStoreMoved)
			end := func() {}
			if in.Wait > 0 { // (0 only looks: the agent does not watch)
				cwd, _ := os.Getwd()
				rec := &cliWatcher{store: activity.Store, now: a.agentNow(), w: agentwatch.Watcher{ID: watcher, By: activity.By, Lane: a.lane, Folder: cwd,
					Projects: in.Projects, Takes: in.Waits(usecase.WaitRequests), Via: agentwatch.ViaCLI, Waiting: 1}}
				err := rec.begin(ctx)
				if errors.Is(err, agentwatch.ErrWatcherBusy) || errors.Is(err, agentwatch.ErrBadWatcher) {
					return err
				} else if err != nil && ctx.Err() == nil {
					fmt.Fprintln(cmd.ErrOrStderr(), tAgentNotRecorded.F(a.lang, i18n.Message(a.lang, err)))
				}
				in.Each, end = func() { rec.beat(ctx) }, rec.end
			}
			res, err := activity.Wait(ctx, in)
			end()
			if ctx.Err() != nil { // Ctrl-C: nothing was printed, so nothing is lost
				return nil
			}
			if err != nil {
				return err
			}
			if a.json {
				return a.printJSON(struct {
					usecase.WaitResult
					Watcher string `json:"watcher"`
				}{res, watcher})
			}
			if fromEnv {
				watcher = "" // (the next command reads it there too)
			}
			return printAgentWait(termsafe.Writer(cmd.OutOrStdout()), a.lang, res, agentWaitAgain(cmd, in, res.Cursor, watcher))
		},
	}
	f := cmd.Flags()
	f.StringVar(&in.Cursor, "cursor", "", "Go on from this cursor of the last answer (from now when not given)")
	f.DurationVar(&in.Wait, "wait", agentWaitDefault, "How long to wait (0, which only looks, to 24h)")
	f.StringArrayVar(&in.Sources, "source", nil, "Wait for requests, local or asana only; repeat it for two of them (all when not given)")
	f.StringArrayVar(&in.Projects, "project", nil, "Only the local and Asana changes of this project (name or gid); repeat it for any of several (at most 10). Requests always come")
	f.StringVar(&in.Lane, "only-lane", "", "Only the local changes written with this lane (--lane is this agent's own)")
	f.BoolVar(&in.IncludeAgents, "include-agents", false, "Also what other agents and the CLI write locally")
	f.StringVar(&watcher, "watcher", "", "The watcher of the last answer, to stay the same one (also ASAGAO_WATCHER, which other processes do not see); keep it to yourself: it takes your requests")
	return cmd
}

// agentNow is the clock of agent wait and agent list (a.watch replaces it in tests).
func (a *app) agentNow() func() time.Time {
	if a.watch != nil && a.watch.now != nil {
		return a.watch.now
	}
	return time.Now
}

// cliWatcher records that the command waits, as the watcher w: only while it does.
type cliWatcher struct {
	store    usecase.AgentWatchStore
	now      func() time.Time
	w        agentwatch.Watcher
	recorded bool
	last     time.Time
}

func (r *cliWatcher) write(ctx context.Context, do func(ctx context.Context) error) error {
	ctx, cancel := context.WithTimeout(ctx, agentWriteFor)
	defer cancel()
	r.last = r.now()
	return do(ctx)
}

func (r *cliWatcher) begin(ctx context.Context) error {
	err := r.write(ctx, func(ctx context.Context) error { return r.store.PutWatcher(ctx, r.w, r.now()) })
	r.recorded = err == nil
	return err
}

// beat says again that it waits, every agentwatch.BeatEvery; what could not be written is
// tried again then.
func (r *cliWatcher) beat(ctx context.Context) {
	if d := r.now().Sub(r.last); d >= 0 && d < agentwatch.BeatEvery {
		return
	}
	if r.recorded {
		err := r.write(ctx, func(ctx context.Context) error { return r.store.BeatWatcher(ctx, r.w.ID, 1, r.w.Takes, r.now()) })
		if !errors.Is(err, readmodel.ErrNotFound) {
			return
		}
	}
	_ = r.begin(ctx)
}

// end says that it no longer waits (also after Ctrl-C, whose context is done).
func (r *cliWatcher) end() {
	if r.recorded {
		_ = r.write(context.Background(), func(ctx context.Context) error {
			return r.store.BeatWatcher(ctx, r.w.ID, 0, r.w.Takes, r.now())
		})
	}
}

// agentWaitAgain is the command that goes on from cursor, as cmd was given (in: its
// projects as gids). None of its words needs quoting.
func agentWaitAgain(cmd *cobra.Command, in usecase.WaitInput, cursor, watcher string) string {
	words := []string{"asagao", "agent", "wait"}
	add := func(flag, v string) {
		if v != "" {
			words = append(words, flag, v)
		}
	}
	if f := cmd.Flags().Lookup("lane"); f != nil && f.Changed {
		add("--lane", in.OwnLane) // (not the flag's: what is no lane was dropped with a warning)
	}
	if cmd.Flags().Changed("wait") {
		add("--wait", in.Wait.String())
	}
	for _, s := range in.Sources {
		add("--source", s)
	}
	for _, p := range in.Projects {
		add("--project", p)
	}
	add("--only-lane", in.Lane)
	if in.IncludeAgents {
		words = append(words, "--include-agents")
	}
	add("--cursor", cursor)
	add("--watcher", watcher)
	return strings.Join(words, " ")
}

// printAgentWait writes res as lines, each source's newest first, then the next command.
func printAgentWait(w io.Writer, l i18n.Lang, res usecase.WaitResult, next string) error {
	if res.Status == usecase.WaitTimeout {
		fmt.Fprintln(w, tAgentTimeout.In(l))
	}
	for _, r := range res.Requests {
		about := r.TargetGID
		if len(r.MarkedGIDs) > 0 {
			about = strings.Join(r.MarkedGIDs, ",")
		}
		fmt.Fprintln(w, tAgentRequest.F(l, r.ID, r.Scope, oneLine(about)))
	}
	if res.Local.Gap {
		fmt.Fprintln(w, tActivityGap.F(l, usecase.LocalActivityMaxLimit))
	}
	if err := writeActivityLines(w, l, res.Local.Items, time.Local); err != nil {
		return err
	}
	if res.Asana.Gap {
		fmt.Fprintln(w, tAsanaChangesGap.In(l))
	}
	if err := writeAsanaChangeLines(w, l, res.Asana.Items, time.Local); err != nil {
		return err
	}
	if res.Local.HasMore || res.Asana.HasMore {
		fmt.Fprintln(w, tAgentMore.In(l))
	}
	_, err := fmt.Fprintln(w, tAgentNext.F(l, next))
	return err
}

// agentList is agent list --json: no watcher's id, nor a question.
type agentList struct {
	Watchers []agentListWatcher `json:"watchers"`
	Requests []agentListRequest `json:"requests"`
}

type agentListWatcher struct {
	By            string `json:"by"`
	Lane          string `json:"lane,omitempty"`
	Folder        string `json:"folder,omitempty"`
	State         string `json:"state"` // watching or busy
	Since         string `json:"since"`
	TakesRequests bool   `json:"takes_requests"`
}

type agentListRequest struct {
	ID         string   `json:"id"`
	To         string   `json:"to"`
	ToLane     string   `json:"to_lane,omitempty"`
	State      string   `json:"state"` // waiting or taken
	Scope      string   `json:"scope"`
	TargetGID  string   `json:"target_gid,omitempty"`
	MarkedGIDs []string `json:"marked_gids,omitempty"`
	AskedAt    string   `json:"asked_at"`
}

func (a *app) agentListCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "list",
		Short: "List the agents that watch, and the requests to them that have not ended",
		Long: "List the agents that wait with wait_for_activity (MCP) or agent wait, or work on what they got (busy), and the requests made to them in the TUI that have not ended. " +
			"Their names, lanes and folders are what they say they are, unchecked. The questions are not shown.",
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			st, err := a.openStore(cmd.Context())
			if err != nil {
				return err
			}
			defer st.Close()
			now := a.agentNow()
			reqs := st.App.AgentRequests(now)
			ws, err := reqs.Watchers(cmd.Context())
			if err != nil {
				return err
			}
			rs, err := reqs.List(cmd.Context())
			if err != nil {
				return err
			}
			out := agentList{Watchers: []agentListWatcher{}, Requests: []agentListRequest{}}
			for _, w := range ws {
				state := "watching"
				if w.State == agentwatch.Busy {
					state = "busy"
				}
				out.Watchers = append(out.Watchers, agentListWatcher{By: w.By, Lane: w.Lane, Folder: w.Folder, State: state,
					Since: w.Since.Format(time.RFC3339), TakesRequests: w.Takes})
			}
			for _, r := range rs {
				if !r.State.Open() {
					continue
				}
				it := agentListRequest{ID: r.ID, To: r.WatcherBy, ToLane: r.WatcherLane, State: string(r.State), Scope: r.Scope,
					TargetGID: r.TargetGID, AskedAt: r.AskedAt.Format(time.RFC3339)}
				if r.Scope == readmodel.AgentChatMarked {
					it.TargetGID, it.MarkedGIDs = "", r.MarkedGIDs
				}
				out.Requests = append(out.Requests, it)
			}
			if a.json {
				return a.printJSON(out)
			}
			printAgentList(termsafe.Writer(cmd.OutOrStdout()), a.lang, out, now())
			return nil
		},
	}
}

func printAgentList(w io.Writer, l i18n.Lang, list agentList, now time.Time) {
	ago := func(at string) string {
		t, _ := time.Parse(time.RFC3339, at)
		return pullreq.Ago(l, t, now)
	}
	line := func(parts ...string) {
		var said []string
		for _, p := range parts {
			if p != "" {
				said = append(said, oneLine(p))
			}
		}
		fmt.Fprintln(w, strings.Join(said, "  "))
	}
	if len(list.Watchers) == 0 {
		fmt.Fprintln(w, tAgentListNone.In(l))
	}
	for _, x := range list.Watchers {
		state, takes := tAgentSince.F(l, ago(x.Since)), ""
		if x.State == "busy" {
			state = tAgentBusy.In(l)
		}
		if !x.TakesRequests {
			takes = tAgentNoTakes.In(l)
		}
		line("◉ "+format.WatcherName(x.By), x.Lane, x.Folder, state, takes)
	}
	for _, r := range list.Requests {
		state := tAgentRequestWaiting
		if r.State == string(agentwatch.Taken) {
			state = tAgentRequestTaken
		}
		about := r.TargetGID
		if len(r.MarkedGIDs) > 0 {
			about = strings.Join(r.MarkedGIDs, ",")
		}
		line(r.ID, "→ "+format.WatcherName(r.To), r.ToLane, state.In(l), r.Scope, about, ago(r.AskedAt))
	}
}
