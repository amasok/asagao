// Package cli wires the cobra commands.
package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/amasok/asagao/internal/agentask"
	usecase "github.com/amasok/asagao/internal/app" // the cli package has its own type app
	"github.com/amasok/asagao/internal/asana/model"
	"github.com/amasok/asagao/internal/audit"
	"github.com/amasok/asagao/internal/auth"
	"github.com/amasok/asagao/internal/domain/desk"
	"github.com/amasok/asagao/internal/explain"
	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/privfile"
	"github.com/amasok/asagao/internal/readmodel"
	"github.com/amasok/asagao/internal/settings"
	"github.com/amasok/asagao/internal/termsafe"
	"github.com/amasok/asagao/internal/ui/format"
	"github.com/amasok/asagao/internal/xdg"
)

type app struct {
	wiring Wiring
	cfg    settings.Config
	// settingsErr is why the settings could not be read (chrome status, which says it).
	settingsErr error

	json    bool
	offline bool
	// startProject, startView, startTask are the root's --project, --view and --task: where
	// the TUI starts (Issue #281, tui.go startArgs)
	startProject, startView, startTask string
	// dryRun (--dry-run of a write command) makes openStore return a throwaway copy of the
	// store and reportWrite show what would be queued instead of sending it (dryrun.go).
	dryRun bool
	// noContext (--no-context) ignores .asana.json (context.go).
	noContext bool
	// baseURL overrides the Asana API URL (tests).
	baseURL string
	// jsonOut is where --json output goes: the command's output before the termsafe
	// wrapper (JSON escapes control characters already, and must stay byte-exact).
	jsonOut io.Writer
	// redact (--redact of task list/search/show, #169) names people by their role in the
	// JSON (redact.go).
	redact bool
	// lang is the display language, decided once by decideLang (#184).
	lang i18n.Lang
	// told is what of the record of the writes was told on stderr (once each, audit.go).
	told auditTold
	// refusing are the commands whose RunE writes a refused line (audit.go).
	refusing map[*cobra.Command]bool
	// flagErr is set when the flags could not be parsed (run, design 4.4).
	flagErr bool
	// requireApproval (--require-approval) and envRequireApproval (ASAGAO_REQUIRE_APPROVAL,
	// decided once by decideRequireApproval) make the call's writes wait for the user's
	// approval, as [write] approval = "required" does (Issue #250, audit.go).
	requireApproval    bool
	envRequireApproval bool
	// explainAfter is the clock asagao explain waits explain.Patience with (nil: time.After;
	// the tests hand their own).
	explainAfter func(time.Duration) <-chan time.Time
	// laneFlag is --lane; lane the lane the call's approvals and local activity rows take
	// (Issue #315), decided once by decideLane from it and ASAGAO_LANE (Issue #303,
	// lane.go; "" for none). The TUI takes --lane as its own lane (tuisock.go): asagao open
	// --lane hands it places to open, its approvals start filtered by it, and its local
	// activity rows carry it.
	laneFlag, lane string
	// watch replaces the waits and the clock of watch (tests; nil: the real ones).
	watch *watchHooks
}

// decideLang decides the display language from the environment and the
// settings, the one place that does (design.md chapter 2): it keeps it in
// a.lang and makes it the language of Error() (i18n.SetDefault).
func (a *app) decideLang(cfg settings.Config) {
	getenv := a.wiring.Getenv
	if getenv == nil {
		getenv = os.Getenv
	}
	a.lang = i18n.Detect(getenv, cfg.UI.Language)
	i18n.SetDefault(a.lang)
}

func NewRoot(w Wiring) *cobra.Command { return newRoot(&app{wiring: w}) }

// alias is cmd (a fresh one, with flags of its own) under the root as name: the same as
// "asagao <of>", with the same flags and arguments.
func alias(name, of string, cmd *cobra.Command) *cobra.Command {
	use := name
	if _, rest, ok := strings.Cut(cmd.Use, " "); ok {
		use += " " + rest
	}
	cmd.Use = use
	cmd.Short = "Same as " + of + ": " + cmd.Short
	return cmd
}

// rootHints are words that are not commands but are typed for one: the unknown command's
// error suggests the command (Issue #232: list is not an alias, as it does not say what it
// lists).
var rootHints = map[string]string{"list": "task list"}

// docsURL is where the documents are, at the end of every help.
const docsURL = "https://github.com/amasok/asagao/tree/main/docs"

func newRoot(a *app) *cobra.Command {
	root := &cobra.Command{
		Use:           "asagao",
		Short:         "A TUI, CLI and MCP server for Asana in the terminal (with no arguments, starts the TUI)",
		Args:          a.rootArgs,
		RunE:          func(cmd *cobra.Command, _ []string) error { return a.runTUI(cmd) },
		SilenceUsage:  true,
		SilenceErrors: true,
		Version:       currentBuild().String(),
		PersistentPreRunE: func(cmd *cobra.Command, args []string) error {
			if isChromeHostCmd(cmd) {
				return a.prepareChromeHost(cmd, args) // who calls first, before anything is read (Issue #367)
			}
			if isChromeStatusCmd(cmd) {
				return a.prepareChromeStatus(cmd)
			}
			if cmd.Annotations[annParent] != "" {
				return nil // a group of commands only prints its help, reading nothing (Issue #212)
			}
			asanaURLArgs(cmd, args) // Asana URLs as gids (Issue #239): args is the slice the command is given

			// Folders of the former name (asana-tui) move to the new ones. What could not
			// be moved is left in place: warn and go on with the new folders.
			if err := a.wiring.MigrateLegacyDirs(); err != nil {
				fmt.Fprintln(cmd.ErrOrStderr(), "Note:", termsafe.String(err.Error()))
			}
			cfg, err := a.wiring.LoadSettings()
			if err != nil {
				a.decideLang(cfg) // (what could be read of it: the error too is in the user's language)
				if isWebCmd(cmd) {
					return webRefused(tWebBadConfig, err.Error()) // off, exit code 2 (design.md 1 章の 1)
				}
				if commandWords(cmd) != "chrome uninstall" { // (it needs none of them)
					return err
				}
				cfg = settings.Default()
			}
			a.cfg = cfg
			a.decideLang(cfg)
			// Task names, notes, comments and notifications are printed as they are; strip
			// terminal control characters from everything the commands write. (--json goes
			// to the output as it is: JSON escapes them already.)
			a.jsonOut = cmd.OutOrStdout()
			cmd.SetOut(termsafe.Writer(cmd.OutOrStdout()))
			cmd.SetErr(termsafe.Writer(cmd.ErrOrStderr()))
			if err := a.decideRequireApproval(cmd); err != nil {
				return err
			}
			if err := a.decideLane(cmd); err != nil {
				return err
			}
			a.startAudit(cmd)
			return nil
		},
	}
	root.PersistentFlags().BoolVar(&a.json, "json", false, "Print the result as JSON")
	root.PersistentFlags().BoolVar(&a.noContext, "no-context", false, "Do not use .asana.json (the project and task being worked on)")
	root.PersistentFlags().BoolVar(&a.requireApproval, "require-approval", false, `Queue every write to Asana and GitHub awaiting the user's approval, as [write] approval = "required" does (CLI and MCP only; refused by the TUI and web; also ASAGAO_REQUIRE_APPROVAL=1; it cannot turn the setting off)`)
	root.PersistentFlags().StringVar(&a.laneFlag, "lane", "", "Label the approvals this call queues with this lane (letters, digits and - _ ., starting with a letter or a digit; at most 64), so that the user may see them by lane; the local activity rows of the call's writes carry it too, approval required or not; also ASAGAO_LANE (the flag wins). Only a label: it is not checked. asagao mcp --lane is the server's; the TUI's (asagao --lane) is its own lane: asagao open --lane hands it places to open, its approvals start filtered by it, its local activity rows carry it, and exit code 4 when a TUI of the lane runs already")
	root.Flags().BoolVar(&a.offline, "offline", false, "Start the TUI on the local store alone, without syncing with Asana")
	root.Flags().StringVar(&a.startProject, "project", "", "Start the TUI at this project: a gid, a name (or a part of it), an Asana URL, desk:…, gh:PVT_… or owner/number")
	root.Flags().StringVar(&a.startView, "view", "", "Apply this named view of the project the TUI starts at (with --project or --task)")
	root.Flags().StringVar(&a.startTask, "task", "", "Start the TUI at this task, in its project: a gid, an Asana task URL, desk:… or gh:PVTI_…")
	// Every help ends with where the documents are (docs-english, design.md 4.2).
	root.SetHelpTemplate(root.HelpTemplate() + "\nDocs: " + docsURL + "\n")
	root.AddCommand(a.contextCmd(), a.agentGuideCmd())
	root.AddCommand(a.authCmd(), a.syncCmd(), a.taskCmd(), a.searchCmd(), a.projectCmd(), a.commentCmd(), a.timeCmd(), a.outboxCmd(), a.mcpCmd(), a.tagCmd(), a.sectionCmd(), a.imageViewCmd(), a.keysCmd(), a.resetCmd(), a.inboxCmd(), a.searchesCmd(), a.viewsCmd(), a.apiCmd(), a.goalCmd(), a.portfolioCmd(), a.templateCmd())
	root.AddCommand(a.gitCmd(), a.hookCmd(), a.localCmd(), a.prCmd(), a.approvalCmd(), a.webCmd(), a.chatCmd(), a.watchCmd(), a.batchCmd(), a.openCmd(), a.quitCmd(), a.agentCmd(), a.chromeCmd(), a.explainCmd())
	// The words typed first (Issue #232): tasks is task list, show is task show.
	root.AddCommand(alias("tasks", "task list", a.taskListCmd()), alias("show", "task show", a.taskShowCmd()))
	// A wrong flag says where the help is in the JSON of the error (design 4.3).
	root.SetFlagErrorFunc(func(c *cobra.Command, err error) error {
		a.decideErrorLang(c)
		a.flagErr = true // (--json may not be set: run looks for it in the arguments)
		return usageHint(err, c)
	})
	annotateWrites(root)
	addCompletion(root)
	a.guardCommands(root)
	return root
}

// Wiring is what the commands get from internal/wire: the entry point does not build the
// adapters (the store, the Asana client) itself (architecture.md, 依存の決まり 4 and 6).
// cmd/asagao fills it with wire's functions; the package's tests do the same.
type Wiring struct {
	// MigrateLegacyDirs moves the folders of the former name (config.MigrateLegacyDirs).
	MigrateLegacyDirs func() error
	// LoadSettings reads config.toml (config.Load).
	LoadSettings func() (settings.Config, error)
	// APIClient is the Asana client for the login of cfg; baseURL overrides Asana's URL. The
	// login is read within load; the client lives with base (wire.APIClient).
	APIClient func(base, load context.Context, cfg settings.Config, baseURL string) (usecase.AsanaClient, error)
	// OpenStore opens the local store at path, with the use cases and the Asana service
	// over it (StoreOpener; nil with the error).
	OpenStore func(ctx context.Context, path string) (*Local, error)
	// OpenStoreReadOnly is OpenStore for reading only (wire.OpenStoreReadOnly): nothing is
	// made, migrated nor written. StoreBusy reports whether an error is the store being
	// locked too long (store.IsBusy). Both are for asagao chrome host (Issue #367).
	OpenStoreReadOnly func(ctx context.Context, path string) (*Local, error)
	StoreBusy         func(err error) bool
	// OpenStoreCurrent is OpenStore for a store that is there and of this version, left as it
	// is but for what is written then (wire.OpenStoreCurrent); StopKeychain ends the reads of
	// the keychain this process left waiting (wire.StopKeychain; nil: none). Both are for the
	// one task the Chrome extension's user asks for (chrome_pull.go).
	OpenStoreCurrent func(ctx context.Context, path string) (*Local, error)
	StopKeychain     func()
	// CheckPAT asks Asana whose a Personal Access Token is, retrying once after retryDelay.
	CheckPAT func(ctx context.Context, token, baseURL string, retryDelay time.Duration, onRetry func(status int, wait time.Duration)) (*model.User, error)
	// CheckGitHub asks GitHub whose a token is (wire.CheckGitHubToken): a refused token is
	// readmodel.ErrTokenRefused, a rate limit *readmodel.WaitError.
	CheckGitHub func(ctx context.Context, token string) (readmodel.GitHubAccount, error)
	// GHToken is the token gh keeps for github.com (wire.GHToken), for [github] token = "gh".
	GHToken func(ctx context.Context) (string, error)
	// Searches is searches.toml, the saved searches (config.SearchFile).
	Searches usecase.SearchFile
	// Views is views.toml, the projects' named views (config.ViewFile; Issue #242).
	Views usecase.ViewFile
	// Actor is who the commands write local-only (desk:) data as (wire.CLIActor: "cli", or
	// "cli:agent" when an agent runs them); nil reads the environment the same way.
	Actor func() string
	// Audit is the record of the writes of the process (wire.Audit; nil: none): the commands
	// say who writes, and tell on stderr what it could not write (Issue #190).
	Audit *audit.Log
	// LoginHelp is how to log in to Asana again after an error (wire.LoginHelp), for the
	// Remote: the commands ask the Remote (Remote.Help), not the authentication. nil: none.
	LoginHelp func(err error) string
	// Asker is the agent of [agent] in the settings (wire.Asker), for task ask (Issue #173).
	// With requireApproval, the agent's command gets ASAGAO_REQUIRE_APPROVAL=1 (Issue #250).
	Asker func(cfg settings.Config, requireApproval bool) (agentask.Asker, error)
	// Explainer is the command of [explain] in the settings (wire.Explainer), for asagao
	// explain and the TUI's o p (Issue #445): nil without an error when there is none.
	Explainer func(cfg settings.Config) (*explain.Runner, error)
	// Getenv reads the environment for the display language (ASAGAO_LANG and the
	// locale) and ASAGAO_REQUIRE_APPROVAL; nil is os.Getenv.
	Getenv func(string) string
	// The passkeys of asagao web, for the TUI's P (Issue #247; nil: the TUI says it cannot
	// handle them): WebApprovalEnabled is config.WebApprovalEnabled, WebCredentials the
	// passkeys' file (wire.WebCredentials), WebRegistrar the registration's server
	// (wire.WebRegistrar), PrepareApprovalKey makes the approval key before a
	// registration (wire.PrepareApprovalKey).
	WebApprovalEnabled func(cfg settings.Config, err error) bool
	WebCredentials     func() usecase.WebCredentials
	WebRegistrar       func(l i18n.Lang) usecase.WebRegistrar
	PrepareApprovalKey func() error
	// asagao web (Issue #247): OpenWeb starts its server (wire.OpenWeb), CheckApprovalKey
	// checks the approval key without making it (wire.CheckApprovalKey). nil: asagao web
	// does not start.
	OpenWeb          func(ctx context.Context, in WebStart) (WebServer, error)
	CheckApprovalKey func() error
}

func Execute(w Wiring) { os.Exit(run(w, os.Args[1:], os.Stdout, os.Stderr)) }

// cliMessage is err's text in the CLI's words: the part an error said in MCP's words
// (its tools and arguments, usecase.CLIWorded) is said as the CLI says it (Issue #118).
func cliMessage(err error) string {
	msg := err.Error()
	var na *readmodel.NotAuthorError
	if errors.As(err, &na) { // (who wrote it, as the CLI names them: design 6 章)
		return strings.Replace(msg, na.Error(), format.NotAuthor(i18n.Default(), na.Author, na.Edit, na.Thread), 1)
	}
	var w usecase.CLIWorded
	if errors.As(err, &w) {
		if t := w.CLIText(i18n.Default()); t != "" { // (after the root decided the language: a.lang)
			if own := w.Error(); strings.Contains(msg, own) {
				return strings.Replace(msg, own, t, 1)
			}
			return t
		}
	}
	return msg
}

func (a *app) tokenStore() (auth.TokenStore, error) { return auth.OpenTokenStore(a.cfg.Auth) }

// apiClient is the Asana client for the login (wire.APIClient), for `asagao api`.
func (a *app) apiClient(ctx context.Context) (usecase.AsanaClient, error) {
	return a.wiring.APIClient(ctx, ctx, a.cfg, a.baseURL)
}

// remote is the command's Remote over st (one for the store): it connects to Asana with
// the login when first asked. The client lives as long as the command, whatever the
// context of the call that connects.
func (a *app) remote(ctx context.Context, st *Local) *usecase.Remote {
	if st.remote != nil {
		return st.remote
	}
	base := context.WithoutCancel(ctx)
	st.remote = usecase.NewRemote(usecase.RemoteConfig{
		Connect: func(conn context.Context) (usecase.AsanaPort, error) {
			api, err := a.wiring.APIClient(base, conn, a.cfg, a.baseURL)
			if err != nil {
				return nil, err
			}
			return st.Port(api, a.cfg, "")
		},
		Downloaded: a.downloaded(st),
		LoginHelp:  a.wiring.LoginHelp,
		GitHub:     a.githubConnect(st),
		Links:      st.Links,
	})
	return st.remote
}

// offlineRemote is a Remote over st that never connects (asagao --offline): it gives the
// attachments downloaded before.
func (a *app) offlineRemote(st *Local) *usecase.Remote {
	return usecase.NewRemote(usecase.RemoteConfig{Downloaded: a.downloaded(st)})
}

// downloaded gives the attachments downloaded before, over st, without Asana.
func (a *app) downloaded(st *Local) func(dir string) usecase.AttachmentSource {
	return func(dir string) usecase.AttachmentSource {
		p, err := st.Port(nil, a.cfg, dir)
		if err != nil {
			return nil
		}
		return p
	}
}

func (a *app) storePath() string { return filepath.Join(xdg.DataDir(), "store.db") }

// openStore opens the local store for a command. Its use cases write local-only (desk:)
// data as the CLI (a.actor), keeping what they delete or overwrite in backupDir (a dry
// run's in its own folder, never the real one).
func (a *app) openStore(ctx context.Context) (*Local, error) {
	st, err := a.wiring.OpenStore(ctx, a.storePath())
	if err != nil {
		return st, err
	}
	// GitHub's scope is the store's, also for a dry run's copy (which does not reach GitHub:
	// its reads and task send --github-project --dry-run need the projects all the same).
	scope, viaGH := a.githubScope(st), st.GitHub != nil && a.githubUsesGH()
	if a.dryRun {
		if st, err = a.openDryRun(ctx, st); err != nil {
			return st, err
		}
	}
	dir := backupDir()
	if d, ok := st.Store.(*dryRunStore); ok {
		dir = filepath.Join(d.dir, "backups")
	}
	st.App = st.App.WithDesk(a.actor(), dir).WithGitHubViaGH(viaGH).WithGitHubScope(scope).WithPRField(a.cfg.GitHub.PRField)
	st.call = ctx
	return st, nil
}

// openReadOnly opens the local store to read only, for asagao chrome host: as openStore, but
// without what writes (no backups' folder, and no call whose approval closing it would seal).
func (a *app) openReadOnly(ctx context.Context) (*Local, error) {
	st, err := a.wiring.OpenStoreReadOnly(ctx, a.storePath())
	if err != nil {
		return nil, err
	}
	st.App = st.App.WithGitHubViaGH(st.GitHub != nil && a.githubUsesGH()).WithGitHubScope(a.githubScope(st))
	return st, nil
}

// githubScope is what of GitHub's Projects the reads show (Issue #105): those of the
// settings, read again from config.toml at most every minute by a long-running TUI or MCP
// server (as GitHub's sync reads them); none without GitHub.
func (a *app) githubScope(st *Local) *usecase.GitHubScope {
	if st.GitHub == nil {
		return nil
	}
	var reload func() ([]string, error)
	if a.wiring.LoadSettings != nil {
		reload = func() ([]string, error) {
			c, err := a.wiring.LoadSettings()
			return c.GitHub.Projects, err
		}
	}
	return usecase.NewGitHubScope(a.cfg.GitHub.Projects, a.cfg.GitHub.Repos, reload)
}

// actor is who the CLI writes local-only data as (Wiring.Actor).
func (a *app) actor() string {
	if a.wiring.Actor != nil {
		return a.wiring.Actor()
	}
	return desk.CLIActor(os.Getenv)
}

// writeJSON is printJSON into the file output (--output, #164): the same JSON, written
// private and whole (privfile), and a line on stderr saying where and how many (count).
// output "" or "-" is printJSON.
func (a *app) writeJSON(cmd *cobra.Command, output string, v any, count int) error {
	if output == "" || output == "-" {
		return a.printJSON(v)
	}
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetIndent("", "  ")
	if err := enc.Encode(v); err != nil {
		return err
	}
	if err := privfile.WriteFile(output, b.Bytes()); err != nil {
		return err
	}
	fmt.Fprintf(termsafe.Writer(cmd.ErrOrStderr()), "Wrote the tasks to %s (%d)\n", output, count)
	return nil
}

// printJSON writes v as indented JSON to the command's output (#25), with the terminal
// control characters that JSON leaves raw (DEL, C1, bidi) escaped (Issue #201): an error
// or a commit's subject in it can come from outside.
func (a *app) printJSON(v any) error {
	w := a.jsonOut
	if w == nil {
		w = os.Stdout
	}
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetIndent("", "  ")
	if err := enc.Encode(v); err != nil {
		return err
	}
	return writeSafeJSON(w, b.Bytes())
}

// writeSafeJSON writes the JSON document b to w through termsafe.JSON (the values do not
// change), with a newline at the end.
func writeSafeJSON(w io.Writer, b []byte) error {
	out, ok := termsafe.JSON(b, "  ")
	if !ok { // (not from json.Marshal)
		out = []byte(termsafe.String(string(bytes.TrimSpace(b))))
	}
	_, err := w.Write(append(out, '\n'))
	return err
}
