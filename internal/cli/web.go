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
)

// asagao web (Issue #247, openspec/changes/web-passkey-approval design.md 1 章): the
// browser's human entry point, where the approvals of the agents' writes are approved
// with a passkey. It starts only when [web_approval] is on, a passkey is registered and
// the approval key checks (else exit code 2, nothing listened on). It does not go
// through startAudit (it is an entry point of its own, as the TUI is), and names nothing
// of internal/webui: the wiring starts the server (Wiring.OpenWeb).

// WebServer is a running asagao web (*webui.Server).
type WebServer interface {
	// IssueURL is a URL that opens path (/ or /a/<ID>) once, with a one-time token.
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
}

var (
	tWebNotUnix     = i18n.New("asagao web は Windows では動きません", "asagao web does not run on Windows")
	tWebOff         = i18n.New("asagao web は無効です。config.toml に [web_approval] enabled = true を書いてください", "asagao web is off; write [web_approval] enabled = true in config.toml")
	tWebOthersWrite = i18n.New("config.toml をほかの人が書けるので、asagao web は無効です。chmod go-w で直してください", "others can write config.toml, so asagao web is off; fix it with chmod go-w")
	tWebNoKey       = i18n.New("承認の鍵 (approval.key) を使えません: %s (TUI の ! → P で passkey を登録すると作られます)", "the approval key (approval.key) cannot be used: %s (registering a passkey with ! then P in the TUI makes it)")
	tWebNoPasskey   = i18n.New("passkey がありません。TUI の ! → P で passkey を登録してください", "there is no passkey; register one with ! then P in the TUI")
	tWebBadPasskeys = i18n.New("passkey のファイルを使えません: %s", "the passkeys' file cannot be used: %s")
	tWebBadConfig   = i18n.New("設定ファイルを読めないので、asagao web は無効です: %s", "the settings file cannot be read, so asagao web is off: %s")
	tWebNotWired    = i18n.New("この asagao は asagao web を動かせません", "this asagao cannot run asagao web")
	tWebOpened      = i18n.New("asagao web: ブラウザで開きました (15 分なにもしなければ止まります。ctrl+c で止める)", "asagao web: opened in the browser (it stops after 15 minutes with nothing done; ctrl+c stops it)")
	tWebNoBrowser   = i18n.New("asagao web: ブラウザを開けませんでした (%s)。asagao web --print-url で URL を出して開いてください", "asagao web: the browser could not be opened (%s); print the URL with asagao web --print-url and open it")
	tWebStopped     = i18n.New("asagao web: 止まりました", "asagao web: stopped")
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

// webOpenBrowser and webGOOS are browser.OpenLoopback and runtime.GOOS (the tests).
var (
	webOpenBrowser = browser.OpenLoopback
	webGOOS        = runtime.GOOS
)

func (a *app) webCmd() *cobra.Command {
	var printURL, serve bool
	cmd := &cobra.Command{
		Use:   "web",
		Short: "Approve the agents' writes in the browser with a passkey (Touch ID)",
		Long: "Starts asagao web on this computer's loopback and opens the list of the approvals in the browser.\n" +
			"It needs [web_approval] enabled = true and a passkey registered in the TUI (! then P). It stops after\n" +
			"15 minutes with nothing done, or with ctrl+c. Nothing is approved without the user's passkey.",
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			return a.runWeb(cmd, printURL, serve)
		},
	}
	cmd.Flags().BoolVar(&printURL, "print-url", false, "Print the URL (one use, 60 seconds) instead of opening the browser, and go on running")
	cmd.Flags().BoolVar(&serve, "serve", false, "Run without opening the browser nor printing")
	_ = cmd.Flags().MarkHidden("serve")
	return cmd
}

// isWebCmd reports whether cmd is asagao web (its settings that cannot be read make it
// off, with exit code 2, not an error of 1).
func isWebCmd(cmd *cobra.Command) bool {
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
	ctx, stop := signal.NotifyContext(cmd.Context(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	st, err := a.openStore(ctx)
	if err != nil {
		return err
	}
	defer st.Close()
	remote := a.remote(ctx, st)
	srv, err := a.wiring.OpenWeb(ctx, WebStart{Lang: a.lang, App: st.App, Remote: remote,
		Audit: a.wiring.Audit, Log: cmd.ErrOrStderr(), SchemaChanged: st.SchemaChanged})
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
