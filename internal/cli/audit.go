package cli

import (
	"context"
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"
	"sync"

	"github.com/spf13/cobra"

	usecase "github.com/amasok/asagao/internal/app"
	"github.com/amasok/asagao/internal/audit"
	"github.com/amasok/asagao/internal/domain/desk"
	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/settings"
)

// The record of the writes (Issue #190): every command says who writes (the CLI, or an
// agent through it) and its words, and one call of it, in its context; what the record
// could not write is told on stderr, once each.

// Annotations of a command for the record.
const (
	// annWrite "remote": the command writes to Asana or GitHub; when it ends with an error
	// having written nothing, the record gets a refused line (design-record.md 2.3).
	// "outbox": the same, for one that sends or settles changes queued before, and so
	// queues no approval itself (it takes no lane: laneQueues).
	annWrite = "asagao/write"
	// annKind is what its first argument names (the refused line's target), when it does.
	annKind = "asagao/kind"
	// annPlace is where it writes: "github", else Asana.
	annPlace = "asagao/place"
)

// longRunning are the commands that are entry points of their own (the TUI: the program
// itself, the MCP server, asagao web and the Chrome extension's host, which writes nothing to
// Asana or GitHub, only the one task pull_task gets into the cache and a login it had to
// refresh): one call of theirs is not one call of the record, and their stderr is the screen
// or the client's log.
var longRunning = map[string]bool{"": true, "mcp": true, "web": true, "chrome host": true}

// auditTold is whether something of the record was told on stderr.
type auditTold struct {
	mu   sync.Mutex
	done bool
}

// startAudit puts in cmd's context who writes and one call, and where to tell what the
// record could not write; a command that writes to Asana or GitHub also tells whether the
// record can be written at all (design.md 5), and writes a refused line when it fails
// having written nothing.
func (a *app) startAudit(cmd *cobra.Command) {
	words := commandWords(cmd)
	if longRunning[words] {
		return // the TUI and the MCP server say who writes and each call themselves
	}
	ctx := cmd.Context()
	if ctx == nil {
		ctx = context.Background()
	}
	by := a.actor()
	ctx = audit.WithWho(ctx, audit.Who{By: by, Tool: words})
	ctx = audit.WithCall(ctx)
	// Whether the command's writes wait for the user's approval (Issue #246, design.md
	// 3.1): decided for every command, whoever says they run it (cli or cli:agent is
	// what the environment says, #204). A dry run writes to a copy thrown away, and shows
	// what the command would queue.
	ctx = usecase.DecideApproval(ctx, a.approvalRequired() && !a.dryRun, by, words, a.lane)
	ctx = desk.WithLane(ctx, a.lane) // its local activity rows' lane (Issue #315, design 4.1)
	ctx = audit.WithNotify(ctx, func(err error) { a.tellAudit(cmd, err) })
	cmd.SetContext(ctx)
	if cmd.Annotations[annWrite] == "" {
		return
	}
	a.tellAudit(cmd, a.wiring.Audit.Check())
	if a.refusing == nil {
		a.refusing = map[*cobra.Command]bool{}
	}
	if run := cmd.RunE; run != nil && !a.refusing[cmd] {
		a.refusing[cmd] = true
		cmd.RunE = func(c *cobra.Command, args []string) error {
			err := run(c, args)
			tried := (*triedError)(nil)
			if err != nil && !errors.As(err, &tried) && !a.dryRun && !onDesk(c, args) && audit.CallLines(c.Context()) == 0 {
				a.refused(c, args, err)
			}
			return err
		}
	}
}

// approvalRequired: [write] approval = "required" in the settings, settings someone else can
// write, --require-approval, or ASAGAO_REQUIRE_APPROVAL (Issue #250). None of them turns off another.
func (a *app) approvalRequired() bool {
	return a.cfg.Write.Approval == settings.ApprovalRequired || a.cfg.Write.OthersCanWrite ||
		a.requireApproval || a.envRequireApproval
}

// envRequireApprovalName is the environment variable that does what --require-approval does.
const envRequireApprovalName = "ASAGAO_REQUIRE_APPROVAL"

var tRequireApprovalEnvBad = i18n.New("%s=%q をオンとして扱います (1 か 0 を使ってください)",
	"%s=%q is taken as on (use 1 or 0)")

// requireApprovalEnv reads ASAGAO_REQUIRE_APPROVAL with getenv (Issue #250, design.md 2.1):
// "", 0, false, no and off (trimmed, in any case) are off; anything else is on, and bad
// when it is not 1, true, yes or on either (a misspelling is not taken as off). raw is the
// value as it was.
func requireApprovalEnv(getenv func(string) string) (on, bad bool, raw string) {
	raw = getenv(envRequireApprovalName)
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "", "0", "false", "no", "off":
		return false, false, raw
	case "1", "true", "yes", "on":
		return true, false, raw
	}
	return true, true, raw
}

// decideRequireApproval refuses --require-approval on the user's own entry points (the TUI,
// asagao web and web open: design.md 2.3), and reads ASAGAO_REQUIRE_APPROVAL once for every
// command, telling on stderr a wrong value taken as on. The TUI and web do not use the
// variable for their writes; the TUI hands it to the agent of task ask (tuiAgent).
func (a *app) decideRequireApproval(cmd *cobra.Command) error {
	if a.requireApproval {
		if commandWords(cmd) == "" {
			return i18n.Errorf(tRequireApprovalHuman)
		}
		if isWebCmd(cmd) {
			return webRefused(tRequireApprovalWeb)
		}
	}
	getenv := a.wiring.Getenv
	if getenv == nil {
		getenv = os.Getenv
	}
	on, bad, raw := requireApprovalEnv(getenv)
	a.envRequireApproval = on
	if bad {
		if r := []rune(raw); len(r) > 40 {
			raw = string(r[:40])
		}
		fmt.Fprintln(cmd.ErrOrStderr(), tRequireApprovalEnvBad.F(a.lang, envRequireApprovalName, raw))
	}
	return nil
}

// refused writes the refused line of command c, which ended with err having written
// nothing. Its target is its first argument as it was given (not resolved).
func (a *app) refused(c *cobra.Command, args []string, err error) {
	r := audit.Record{Event: audit.EventRefused, Place: "asana", Reason: audit.ReasonOf(usecase.RefusalCode(err), err)}
	if p := c.Annotations[annPlace]; p != "" {
		r.Place = p
	}
	// sent to a GitHub project, or an item of one
	if f := c.Flags().Lookup("github-project"); (f != nil && f.Changed) || (len(args) > 0 && strings.HasPrefix(args[0], "gh:")) {
		r.Place = "github"
	}
	if k := c.Annotations[annKind]; k != "" && len(args) > 0 {
		r.Target = &audit.Target{Kind: k, GID: args[0]}
	}
	_ = a.wiring.Audit.Write(c.Context(), r) // told through the context
}

// tellAudit says err on stderr: the first thing a command has to tell of the record (the
// check when it starts and a write after it say the same in other words).
func (a *app) tellAudit(cmd *cobra.Command, err error) {
	if err == nil {
		return
	}
	a.told.mu.Lock()
	defer a.told.mu.Unlock()
	if a.told.done {
		return
	}
	a.told.done = true
	fmt.Fprintln(cmd.ErrOrStderr(), i18n.Message(a.lang, err))
}

// commandWords is the command's words without the program's ("task edit"); "" for the
// program itself.
func commandWords(cmd *cobra.Command) string {
	return strings.TrimSpace(strings.TrimPrefix(cmd.CommandPath(), cmd.Root().Name()))
}

// remoteWrites are the commands that write to Asana or GitHub, by their words, with what
// their first argument names ("" for nothing); annotateWrites marks them (annWrite) so that
// a refused write is recorded. TestRemoteWritesAreCommands keeps it to commands there are.
var remoteWrites = map[string]string{
	"comment add": "task", "comment edit": "comment", "comment delete": "comment",
	"inbox read": "", "inbox unread": "",
	"local send": "comment", "task send": "task", "project send": "project",
	"project archive": "project", "project brief": "project", "project brief rm": "project",
	"project create": "", "project duplicate": "project", "project edit": "project",
	"project fields": "project", "project members": "project", "project status post": "project",
	"section create": "", "section move": "section", "section rename": "section", "section rm": "section",
	"tag color": "tag", "tag rename": "tag", "tag rm": "tag",
	"task approve": "task", "task assign": "task", "task attach": "task", "task complete": "task",
	"task create": "", "task depend": "task", "task detach": "task", "task duplicate": "task",
	"task field": "task", "task follow": "task", "task like": "task", "task move": "task",
	"task parent": "task", "task project": "task", "task reopen": "task", "task rm": "task",
	"task start": "task", "task status": "task", "task tag": "task", "task type": "task",
	"template new-project": "", "template new-task": "project",
	"time add": "task", "time edit": "time_entry", "time delete": "time_entry",
	"git scan":  "", // comments and completions from commits (also run by the hook)
	"batch run": "", // Issue #294: one refused line for the batch (the error says which write)
}

// outboxWrites are the commands that send the changes queued before, or decide what becomes
// of them (annWrite "outbox"): their refusals are recorded too (#383).
var outboxWrites = []string{"outbox send", "outbox retry", "outbox resolve", "outbox discard"}

// githubWrites are those of remoteWrites that write to GitHub alone.
var githubWrites = map[string]bool{}

// sendsLocal are those of remoteWrites that send local-only (desk:) data: the others work
// on the desk alone when their first argument is desk: (no refused line).
var sendsLocal = map[string]bool{"local send": true, "task send": true, "project send": true}

// onDesk reports whether command c works on local-only data alone with args.
func onDesk(c *cobra.Command, args []string) bool {
	return len(args) > 0 && strings.HasPrefix(args[0], "desk:") && !sendsLocal[commandWords(c)]
}

// annotateWrites marks the commands of remoteWrites and outboxWrites under root.
func annotateWrites(root *cobra.Command) {
	var walk func(c *cobra.Command)
	walk = func(c *cobra.Command) {
		if slices.Contains(outboxWrites, commandWords(c)) {
			if c.Annotations == nil {
				c.Annotations = map[string]string{}
			}
			c.Annotations[annWrite] = "outbox"
		}
		if kind, ok := remoteWrites[commandWords(c)]; ok {
			if c.Annotations == nil {
				c.Annotations = map[string]string{}
			}
			c.Annotations[annWrite] = "remote"
			if kind != "" {
				c.Annotations[annKind] = kind
			}
			if githubWrites[commandWords(c)] {
				c.Annotations[annPlace] = "github"
			}
		}
		for _, s := range c.Commands() {
			walk(s)
		}
	}
	walk(root)
}
