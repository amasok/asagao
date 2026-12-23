package cli

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/signal"
	"runtime"
	"syscall"

	"github.com/spf13/cobra"

	usecase "github.com/amasok/asagao/internal/app"
	"github.com/amasok/asagao/internal/audit"
	"github.com/amasok/asagao/internal/browser"
	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/webctl"
)

// asagao web (Issue #247, openspec/changes/web-passkey-approval design.md 1 章): the
// browser's human entry point, where the approvals of the agents' writes are approved
// with a passkey. It starts only when [web_approval] is on, a passkey is registered and
// the approval key checks (else exit code 2, nothing listened on). It does not go
// through startAudit (it is an entry point of its own, as the TUI is), and names nothing
// of internal/webui: the wiring starts the server (Wiring.OpenWeb).

// WebServer is a running asagao web (*webui.Server).
type WebServer interface {
	// IssueURL is a URL that opens path (/, /l/<lane> or /a/<ID>) once, with a one-time token.
	IssueURL(path string) (string, error)
	// Done is closed once it stopped (15 minutes idle, the store's version changed).
	Done() <-chan struct{}
	// Close stops it and waits.
	Close()
}

// WebStart is what asagao web runs on (wire.OpenWeb makes the server's options of it).
type WebStart struct {
	Lang i18n.Lang
	// App are the use cases over the store: the wiring makes asagao web's approvals of
	// them (the CLI never has app.Approvals).
	App *usecase.UseCases
	// Remote reads Asana for the screens and sends after an approval (the sync the TUI
	// runs).
	Remote *usecase.Remote
	// Audit records each approval with a passkey.
	Audit *audit.Log
	// Log gets what the browser is not told.
	Log io.Writer
	// SchemaChanged reports whether another asagao migrated the store.
	SchemaChanged func(ctx context.Context) (bool, error)
	// SocketDir is the folder of web.sock (webctl.Dir), whose web.lock the command holds.
	SocketDir string
}

var (
	tWebNotUnix     = i18n.New("asagao web は Windows では動きません", "asagao web does not run on Windows")
	tWebOff         = i18n.New("asagao web は無効です。config.toml に [web_approval] enabled = true を書いてください", "asagao web is off; write [web_approval] enabled = true in config.toml")
	tWebOthersWrite = i18n.New("config.toml (またはその置き場所) をほかの人が書けるので、asagao web は無効です。chmod go-w で外し、config.toml はシンボリックリンクにしないでください (docs/setup.md)", "others can write config.toml (or where it is), so asagao web is off; take that away with chmod go-w, and do not make config.toml a symbolic link (docs/setup.md)")
	tWebNoKey       = i18n.New("承認の鍵 (approval.key) を使えません: %s (TUI の space w で passkey を登録すると作られます)", "the approval key (approval.key) cannot be used: %s (registering a passkey with space w in the TUI makes it)")
	tWebNoPasskey   = i18n.New("passkey がありません。TUI の space w で passkey を登録してください", "there is no passkey; register one with space w in the TUI")
	tWebBadPasskeys = i18n.New("passkey のファイルを使えません: %s", "the passkeys' file cannot be used: %s")
	tWebBadConfig   = i18n.New("設定ファイルを読めないので、asagao web は無効です: %s", "the settings file cannot be read, so asagao web is off: %s")
	tWebNotWired    = i18n.New("この asagao は asagao web を動かせません", "this asagao cannot run asagao web")
	tWebOpened      = i18n.New("asagao web: ブラウザで開きました (15 分なにもしなければ止まります。ctrl+c で止める)", "asagao web: opened in the browser (it stops after 15 minutes with nothing done; ctrl+c stops it)")
	tWebNoBrowser   = i18n.New("asagao web: ブラウザを開けませんでした (%s)。asagao web --print-url で URL を出して開いてください", "asagao web: the browser could not be opened (%s); print the URL with asagao web --print-url and open it")
	tWebStopped     = i18n.New("asagao web: 止まりました", "asagao web: stopped")
	tWebOpenOpened  = i18n.New("asagao web: ブラウザで開きました", "asagao web: opened in the browser")
	tWebOpenNoURL   = i18n.New("asagao web から URL をもらえませんでした: %w", "no URL came from asagao web: %w")
	tWebOpenBrowser = i18n.New("asagao web: ブラウザを開けませんでした (%s)。asagao web open --print-url で URL を出して開いてください", "asagao web: the browser could not be opened (%s); print the URL with asagao web open --print-url and open it")
	// --require-approval on asagao web (Issue #250, design.md 2.3)
	tRequireApprovalWeb = i18n.New("--require-approval は CLI と MCP の書き込みに効きます。asagao web は利用者の入口なので付けられません",
		"--require-approval is for the writes of the CLI and MCP; asagao web is the user's own entry point, so it cannot be given")
	tWebOpenBadID = i18n.New("承認の ID ではありません: %q", "not an approval ID: %q")
	// web open --lane (Issue #303, design.md 6.3)
	tWebOpenLaneAnd = i18n.New("--lane は承認の ID と一緒に使えません (1 件のページは絞りと関係ありません)", "--lane cannot be given with an approval ID (one approval's page is not filtered)")
	tWebOpenBadLane = i18n.New("--lane %q はレーンではないので使えません (英数字と - _ .、最初は英数字、64 文字まで)",
		"--lane %q is not a lane, so it cannot be used (letters, digits and - _ ., starting with a letter or a digit, at most 64)")
)

// exitError is an error with an exit code of its own (runApp).
type exitError struct {
	code int
	err  error
}

func (e *exitError) Error() string { return e.err.Error() }
func (e *exitError) Unwrap() error { return e.err }

// webRefused is why asagao web does not start, with exit code 2.
func webRefused(t i18n.Text, args ...any) error {
	return &exitError{code: 2, err: i18n.Errorf(t, args...)}
}

// webOpenBrowser, webGOOS and webSpawn are browser.OpenLoopback, runtime.GOOS and
// webctl.Spawn (the tests: they get the URL, and start no asagao).
var (
	webOpenBrowser = browser.OpenLoopback
	webGOOS        = runtime.GOOS
	webSpawn       = webctl.Spawn
)

func (a *app) webCmd() *cobra.Command {
	var printURL, serve bool
	cmd := &cobra.Command{
		Use:   "web",
		Short: "Approve the agents' writes in the browser with a passkey (Touch ID)",
		Long: "Starts asagao web on this computer's loopback and opens the list of the approvals in the browser.\n" +
			"It needs [web_approval] enabled = true and a passkey registered in the TUI (space w). It stops after\n" +
			"15 minutes with nothing done, or with ctrl+c. Nothing is approved without the user's passkey.",
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			return a.runWeb(cmd, printURL, serve)
		},
	}
	cmd.Flags().BoolVar(&printURL, "print-url", false, "Print the URL (one use, 60 seconds) instead of opening the browser, and go on running")
	cmd.Flags().BoolVar(&serve, "serve", false, "Run without opening the browser nor printing")
	_ = cmd.Flags().MarkHidden("serve")
	cmd.AddCommand(a.webOpenCmd())
	return cmd
}

func (a *app) webOpenCmd() *cobra.Command {
	var printURL bool
	var lane string
	cmd := &cobra.Command{
		Use:   "open [<approval_id>]",
		Short: "Open the list of the approvals, or one approval, in the running asagao web (started if it is not)",
		Long: "Opens the list of the approvals (or the approval <approval_id>) of the asagao web that runs, with a URL\n" +
			"that works once. When none runs, it starts one in the background first. It ends at once.\n" +
			"With --lane, the list opens filtered by that lane (/l/<lane>).",
		Args: cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			path := "/"
			if cmd.Flags().Changed("lane") { // the list of a lane (Issue #303, design.md 6.3)
				if len(args) == 1 {
					return i18n.Errorf(tWebOpenLaneAnd)
				}
				path = "/l/" + lane
				if !webctl.ValidPath(path) {
					return i18n.Errorf(tWebOpenBadLane, lane)
				}
			}
			if len(args) == 1 {
				path = "/a/" + args[0]
				if !webctl.ValidPath(path) {
					return i18n.Errorf(tWebOpenBadID, args[0])
				}
			}
			if err := a.webReady(); err != nil {
				return err
			}
			dir, err := webctl.Dir()
			if err != nil {
				return err
			}
			lock, got, err := webctl.TryLock(dir)
			if err != nil {
				return err
			}
			if got { // none runs: start one (it takes the lock)
				lock.Release()
				if err := webSpawn(); err != nil {
					return i18n.Errorf(tWebOpenNoURL, err)
				}
			}
			return a.openRunningWeb(cmd, dir, path, printURL)
		},
	}
	cmd.Flags().BoolVar(&printURL, "print-url", false, "Print the URL (one use, 60 seconds) instead of opening the browser")
	cmd.Flags().StringVar(&lane, "lane", "", "Open the list filtered by this lane (not with <approval_id>); the page can show all again")
	return cmd
}

// openRunningWeb asks the asagao web whose socket is in dir for a URL of path (waiting
// for one being started, webctl.SpawnWait at most), and prints it or opens it.
func (a *app) openRunningWeb(cmd *cobra.Command, dir, path string, printURL bool) error {
	url, err := webctl.WaitURL(dir, path, webctl.SpawnWait)
	if err != nil {
		return i18n.Errorf(tWebOpenNoURL, err)
	}
	if printURL {
		fmt.Fprintln(cmd.OutOrStdout(), url)
		return nil
	}
	if err := webOpenBrowser(url); err != nil {
		return i18n.Errorf(tWebOpenBrowser, err)
	}
	fmt.Fprintln(cmd.ErrOrStderr(), tWebOpenOpened.In(a.lang))
	return nil
}

// isWebCmd reports whether cmd is asagao web (its settings that cannot be read make it
// off, with exit code 2, not an error of 1).
func isWebCmd(cmd *cobra.Command) bool {
	if cmd.Name() == "open" && cmd.HasParent() {
		cmd = cmd.Parent() // asagao web open
	}
	return cmd.Name() == "web" && cmd.HasParent() && !cmd.Parent().HasParent()
}

// webReady is why asagao web may not start (design.md 1 章 1〜4), nil when it may.
func (a *app) webReady() error {
	w := a.wiring
	if webGOOS == "windows" {
		return webRefused(tWebNotUnix)
	}
	if a.cfg.WebApproval.Enabled && a.cfg.Write.OthersCanWrite {
		return webRefused(tWebOthersWrite)
	}
	if w.WebApprovalEnabled == nil || !w.WebApprovalEnabled(a.cfg, nil) {
		return webRefused(tWebOff)
	}
	if w.OpenWeb == nil || w.WebCredentials == nil || w.CheckApprovalKey == nil {
		return webRefused(tWebNotWired)
	}
	if err := w.CheckApprovalKey(); err != nil {
		return webRefused(tWebNoKey, i18n.Message(a.lang, err))
	}
	creds, err := w.WebCredentials().Load()
	if err != nil {
		return webRefused(tWebBadPasskeys, i18n.Message(a.lang, err))
	}
	if len(creds) == 0 {
		return webRefused(tWebNoPasskey)
	}
	return nil
}

func (a *app) runWeb(cmd *cobra.Command, printURL, serve bool) error {
	if err := a.webReady(); err != nil {
		return err
	}
	dir, err := webctl.Dir()
	if err != nil {
		return err
	}
	lock, got, err := webctl.TryLock(dir)
	if err != nil {
		return err
	}
	if !got {
		// One runs already (design.md 1 章): nothing new listens. --serve (a `web open`
		// that started one meanwhile) ends; else its list is opened, as `web open` does.
		if serve {
			return nil
		}
		return a.openRunningWeb(cmd, dir, "/", printURL)
	}
	defer lock.Release()
	ctx, stop := signal.NotifyContext(cmd.Context(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	st, err := a.openStore(ctx)
	if err != nil {
		return err
	}
	defer st.Close()
	remote := a.remote(ctx, st)
	srv, err := a.wiring.OpenWeb(ctx, WebStart{Lang: a.lang, App: st.App, Remote: remote,
		Audit: a.wiring.Audit, Log: cmd.ErrOrStderr(), SchemaChanged: st.SchemaChanged, SocketDir: dir})
	if err != nil {
		return err
	}
	defer srv.Close()
	if !serve {
		url, err := srv.IssueURL("/")
		if err != nil {
			return err
		}
		switch {
		case printURL:
			fmt.Fprintln(cmd.OutOrStdout(), url)
		default:
			if err := webOpenBrowser(url); err != nil {
				fmt.Fprintln(cmd.ErrOrStderr(), tWebNoBrowser.F(a.lang, i18n.Message(a.lang, err)))
			} else {
				fmt.Fprintln(cmd.ErrOrStderr(), tWebOpened.In(a.lang))
			}
		}
	}
	select {
	case <-ctx.Done():
	case <-srv.Done():
		fmt.Fprintln(cmd.ErrOrStderr(), tWebStopped.In(a.lang))
	}
	return nil
}

// exitCode is err's exit code: its own (exitError), else 1.
func exitCode(err error) int {
	var e *exitError
	if errors.As(err, &e) && e.code != 0 {
		return e.code
	}
	return 1
}
