package cli

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/spf13/cobra"
	"golang.org/x/term"

	"github.com/amasok/asagao/internal/asana/model"
	"github.com/amasok/asagao/internal/auth"
	"github.com/amasok/asagao/internal/domain/oneline"
	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/readmodel"
	"github.com/amasok/asagao/internal/xdg"
)

// EnvClientSecret lets the client secret be passed non-interactively (e.g. `op run`).
const EnvClientSecret = "ASANA_CLIENT_SECRET"

func (a *app) authCmd() *cobra.Command {
	cmd := &cobra.Command{Use: "auth", Short: "Log in to and out of Asana and GitHub (GitHub with --provider github)"}
	cmd.AddCommand(a.authLoginCmd(), a.authStatusCmd(), a.authLogoutCmd(), a.authMigrateCmd())
	return cmd
}

func (a *app) authLoginCmd() *cobra.Command {
	var manual, noBrowser, pat bool
	var provider string
	cmd := &cobra.Command{
		Use:   "login",
		Short: "Log in to Asana and save the token (OAuth, or a Personal Access Token with --pat)",
		Long: `Log in to Asana and save the token.

A Personal Access Token (PAT) is the easiest way (no OAuth app to register):
  1. Create a token under "Personal access tokens" at ` + auth.PATConsoleURL + `
  2. Run asagao auth login --pat and paste the token (what you type is not shown)
     It can also come from stdin: pbpaste | asagao auth login --pat
     (A token in the command's arguments would stay in the shell history, so arguments are refused.)

If auth.client_id is not set, the login uses a PAT even without --pat.
To use OAuth, register an OAuth app in Asana, set auth.client_id in config.toml,
and run it without --pat (a browser opens).

Log in to GitHub with --provider github (a PAT made at ` + githubPATURL + `;
with [github] token = "gh" in config.toml, gh's token is used and nothing is saved).`,
		RunE: func(cmd *cobra.Command, _ []string) error {
			ctx := cmd.Context()
			p, err := auth.ParseProvider(provider)
			if err != nil {
				return providerError(provider)
			}
			if p == auth.ProviderGitHub {
				if manual || noBrowser {
					return errors.New("GitHub login takes a Personal Access Token only (--manual and --no-browser do not apply)")
				}
				return a.loginGitHub(cmd)
			}
			ts, err := a.tokenStore()
			if err != nil {
				return err
			}
			if a.cfg.Auth.ClientID == "" && !pat && (manual || noBrowser) {
				return fmt.Errorf("auth.client_id is not set. To use OAuth, set it in %s or set ASANA_CLIENT_ID"+
					" (without an OAuth app, use asagao auth login --pat)", xdg.ConfigFile())
			}
			if pat || a.cfg.Auth.ClientID == "" {
				return a.loginPAT(cmd, ts)
			}
			secret, err := a.clientSecret(cmd, ts)
			if err != nil {
				return err
			}
			oc := auth.OAuthConfig(a.cfg.Auth, secret, auth.LocalRedirectURL(a.cfg.Auth.RedirectPort))
			tok, err := auth.Login(ctx, oc, auth.LoginOptions{
				Manual:    manual,
				NoBrowser: noBrowser,
				Prompt:    func(label string) (string, error) { return promptLine(cmd, label) },
				Out:       func(f string, args ...any) { fmt.Fprintf(cmd.ErrOrStderr(), f, args...) },
			})
			if err != nil {
				return err
			}
			creds := auth.CredentialsFromToken(tok, secret)
			if err := ts.Save(ctx, creds); err != nil {
				return fmt.Errorf("save the token (%s): %w", ts.Name(), err)
			}
			fmt.Fprintf(cmd.OutOrStdout(), "Logged in as %s (%s) (OAuth, saved in %s)\n", creds.UserName, creds.UserEmail, ts.Name())
			a.afterLogin(cmd, creds.UserGID)
			return nil
		},
	}
	cmd.Flags().BoolVar(&pat, "pat", false, "Log in with a Personal Access Token (paste it, or pass it on stdin)")
	cmd.Flags().BoolVar(&manual, "manual", false, "OAuth: paste the code by hand (for places with no browser, such as over SSH)")
	cmd.Flags().BoolVar(&noBrowser, "no-browser", false, "OAuth: show the URL instead of opening a browser")
	addProviderFlag(cmd, &provider)
	cmd.MarkFlagsMutuallyExclusive("pat", "manual")
	cmd.MarkFlagsMutuallyExclusive("pat", "no-browser")
	return cmd
}

// loginRetryDelay is the longest wait before retrying the token check at login, and
// loginTimeout the longest the whole check may take (an Asana that accepts the connection
// but never answers would keep the user waiting otherwise).
var (
	loginRetryDelay = 2 * time.Second
	loginTimeout    = 20 * time.Second
)

// busyMessage says what an HTTP status the token check got means: 429 is a rate limit,
// 5xx a failure on Asana's side.
func busyMessage(status int) string {
	if status == http.StatusTooManyRequests {
		return fmt.Sprintf("Asana is busy (HTTP %d)", status)
	}
	return fmt.Sprintf("Asana is temporarily unavailable (HTTP %d)", status)
}

// loginPAT reads a Personal Access Token, checks it with /users/me and saves it.
func (a *app) loginPAT(cmd *cobra.Command, ts auth.TokenStore) error {
	ctx := cmd.Context()
	token, err := readPAT(cmd)
	if err != nil {
		return err
	}
	checkCtx, cancel := context.WithTimeout(ctx, loginTimeout)
	defer cancel()
	// The user is waiting: retry a busy or failing Asana once, briefly and saying so, not
	// with the backoff of a sync (about 30 s in all, #24).
	me, err := a.wiring.CheckPAT(checkCtx, token, a.baseURL, loginRetryDelay, func(status int, wait time.Duration) {
		fmt.Fprintf(cmd.ErrOrStderr(), "%s. Checking again in %s...\n", busyMessage(status), wait.Round(time.Second))
	})
	if model.IsUnauthorized(err) {
		return fmt.Errorf("Asana did not accept this token. Check that it was pasted correctly, or make a new one at %s", auth.PATConsoleURL)
	}
	var ae *model.Error
	if errors.As(err, &ae) && (ae.Status >= 500 || ae.Status == http.StatusTooManyRequests) {
		return fmt.Errorf("%s. The token was not saved. Wait a little and run asagao auth login --pat again", busyMessage(ae.Status))
	}
	if errors.Is(err, context.DeadlineExceeded) && ctx.Err() == nil {
		return fmt.Errorf("Asana did not answer within %s. The token was not saved. Wait a little and run asagao auth login --pat again", loginTimeout)
	}
	if err != nil {
		return fmt.Errorf("check the token (/users/me): %w", err)
	}
	creds := &auth.Credentials{PersonalAccessToken: token, UserGID: me.GID, UserName: me.Name, UserEmail: me.Email}
	// Keep the client secret of an earlier OAuth login, so switching back needs no re-entry.
	if old, err := ts.Load(ctx); err == nil {
		creds.ClientSecret = old.ClientSecret
	}
	if err := ts.Save(ctx, creds); err != nil {
		return fmt.Errorf("save the token (%s): %w", ts.Name(), err)
	}
	fmt.Fprintf(cmd.OutOrStdout(), "Logged in as %s (%s) (Personal Access Token, saved in %s)\n", me.Name, me.Email, ts.Name())
	a.afterLogin(cmd, me.GID)
	return nil
}

// readPAT takes Asana's token from a hidden prompt on a terminal, or else from stdin, never
// from the command line (it would stay in the shell history).
func readPAT(cmd *cobra.Command) (string, error) {
	return readToken(cmd, auth.PATConsoleURL, "asagao auth login --pat")
}

// readToken reads a Personal Access Token made at consoleURL, as readPAT does; command is
// the login command shown in the example.
func readToken(cmd *cobra.Command, consoleURL, command string) (string, error) {
	var b []byte
	var err error
	if f, ok := cmd.InOrStdin().(*os.File); ok && term.IsTerminal(int(f.Fd())) {
		fmt.Fprintf(cmd.ErrOrStderr(), "Paste the Personal Access Token made at %s (input is hidden): ", consoleURL)
		b, err = term.ReadPassword(int(f.Fd()))
		fmt.Fprintln(cmd.ErrOrStderr())
	} else {
		fmt.Fprintln(cmd.ErrOrStderr(), "Reading the Personal Access Token from stdin...")
		b, err = io.ReadAll(io.LimitReader(cmd.InOrStdin(), 64<<10))
	}
	if err != nil {
		return "", fmt.Errorf("read the Personal Access Token: %w", err)
	}
	token := strings.TrimSpace(string(b))
	switch {
	case token == "":
		return "", fmt.Errorf("the Personal Access Token is empty. Make one at %s, then paste it or pass it on stdin (for example: pbpaste | %s)", consoleURL, command)
	case strings.ContainsAny(token, " \t\r\n"):
		return "", errors.New("the Personal Access Token contains spaces or line breaks. Pass the token alone, on one line")
	}
	return token, nil
}

// afterLogin tells the user what else affects the login just made: ASANA_TOKEN still wins
// over it, and a different account than the local data's stops syncing
// (sync.ErrAccountChanged) until they log back in or reset.
func (a *app) afterLogin(cmd *cobra.Command, gid string) {
	if os.Getenv(auth.EnvToken) != "" {
		fmt.Fprintf(cmd.ErrOrStderr(), "Note: while the environment variable %s is set, its token is used instead\n", auth.EnvToken)
	}
	if gid == "" {
		return
	}
	if _, err := os.Stat(a.storePath()); err != nil {
		return // no local data yet
	}
	ctx := cmd.Context()
	st, err := a.openStore(ctx)
	if err != nil {
		return
	}
	defer st.Close()
	_ = st.SetInboxWriteForbidden(ctx, false) // the new login may allow marking notifications
	if want, err := st.SyncedMeGID(ctx); err != nil || want == "" || want == gid {
		return
	}
	n, _ := st.App.Query().UnsentCount(ctx)
	fmt.Fprintln(cmd.ErrOrStderr(), "Note: "+accountChangedHelp(n))
}

// clientSecret takes the secret from the environment, an existing login, or a hidden prompt.
func (a *app) clientSecret(cmd *cobra.Command, ts auth.TokenStore) (string, error) {
	if v := os.Getenv(EnvClientSecret); v != "" {
		return v, nil
	}
	if c, err := ts.Load(cmd.Context()); err == nil && c.ClientSecret != "" {
		return c.ClientSecret, nil
	}
	if !term.IsTerminal(int(os.Stdin.Fd())) {
		return "", fmt.Errorf("no client secret. Set %s", EnvClientSecret)
	}
	fmt.Fprint(cmd.ErrOrStderr(), "Client secret (input is hidden): ")
	b, err := term.ReadPassword(int(os.Stdin.Fd()))
	fmt.Fprintln(cmd.ErrOrStderr())
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(string(b)), nil
}

func (a *app) authStatusCmd() *cobra.Command {
	var provider string
	cmd := &cobra.Command{
		Use:   "status",
		Short: "Show the login state and method (OAuth / Personal Access Token; GitHub only when it is in use)",
		RunE: func(cmd *cobra.Command, _ []string) error {
			var only auth.Provider
			if cmd.Flags().Changed("provider") {
				p, err := auth.ParseProvider(provider)
				if err != nil {
					return providerError(provider)
				}
				only = p
			}
			if only == auth.ProviderGitHub {
				gs, err := a.githubStatus(cmd.Context())
				if err != nil {
					return err
				}
				if a.json {
					return a.printJSON(gs)
				}
				a.printGitHubStatus(cmd, gs)
				return nil
			}
			type status struct {
				LoggedIn bool `json:"logged_in"`
				// Method is "oauth" or "personal_access_token" ("" when not logged in).
				Method     string `json:"method"`
				Env        string `json:"env,omitempty"` // the variable the token comes from
				TokenStore string `json:"token_store,omitempty"`
				UserName   string `json:"user_name,omitempty"`
				UserEmail  string `json:"user_email,omitempty"`
				// GitHub is GitHub's login, only when GitHub is used (#104).
				GitHub *githubStatus `json:"github,omitempty"`
			}
			var st status
			if os.Getenv(auth.EnvToken) != "" {
				st = status{LoggedIn: true, Method: string(auth.MethodPAT), Env: auth.EnvToken}
			} else {
				ts, err := a.tokenStore()
				if err != nil {
					return err
				}
				st.TokenStore = ts.Name()
				c, err := ts.Load(cmd.Context())
				switch {
				case errors.Is(err, auth.ErrNoSavedLogin):
				case err != nil:
					return err
				default:
					st.LoggedIn, st.Method, st.UserName, st.UserEmail = true, string(c.Method()), c.UserName, c.UserEmail
				}
			}
			if only == "" { // no --provider: GitHub's line too, when GitHub is used
				// GitHub's store failing (a locked keychain, op signed out) does not stop
				// Asana's status: GitHub is then taken as not used (--provider github says why).
				if gs, err := a.githubStatus(cmd.Context()); err == nil && gs.used() {
					st.GitHub = &gs
				}
			}
			if a.json {
				return a.printJSON(st)
			}
			out := cmd.OutOrStdout()
			switch {
			case !st.LoggedIn:
				// (English in either language: Issue #171. The how-to does not repeat "not
				// logged in", #211.)
				fmt.Fprintf(out, "Not logged in (store: %s)\n%s\n", st.TokenStore, readmodel.LoginHowTo)
			case st.Env != "":
				fmt.Fprintf(out, "Using the Personal Access Token in %s\n", st.Env)
			default:
				fmt.Fprintf(out, "Logged in as %s (%s) (method: %s, saved in %s)\n",
					st.UserName, st.UserEmail, methodLabel(auth.Method(st.Method)), st.TokenStore)
			}
			if st.GitHub != nil {
				a.printGitHubStatus(cmd, *st.GitHub)
			}
			return nil
		},
	}
	addProviderFlag(cmd, &provider)
	return cmd
}

func methodLabel(m auth.Method) string {
	if m == auth.MethodPAT {
		return "Personal Access Token"
	}
	return "OAuth"
}

func (a *app) authLogoutCmd() *cobra.Command {
	var provider string
	cmd := &cobra.Command{
		Use:   "logout",
		Short: "Delete the saved token (OAuth / Personal Access Token; GitHub with --provider github)",
		Long: "Delete the saved token (OAuth / Personal Access Token) and the conversations with the agent (asagao chat),\n" +
			"with the requests to the agents watching (asagao agent list).\n" +
			"The cached tasks, the attachments and the backups stay on this computer: asagao reset deletes the cached tasks and the\n" +
			"attachments (the changes not sent yet are written to backups/ first).\n" +
			"With --provider github, delete GitHub's token and its cache instead.",
		RunE: func(cmd *cobra.Command, _ []string) error {
			p, err := auth.ParseProvider(provider)
			if err != nil {
				return providerError(provider)
			}
			if p == auth.ProviderGitHub {
				return a.logoutGitHub(cmd)
			}
			ts, err := a.tokenStore()
			if err != nil {
				return err
			}
			if err := ts.Delete(cmd.Context()); err != nil {
				return err
			}
			fmt.Fprintf(cmd.OutOrStdout(), "Logged out (deleted from %s)\n", ts.Name())
			if os.Getenv(auth.EnvToken) != "" {
				fmt.Fprintf(cmd.ErrOrStderr(), "Note: the environment variable %s is set, so its token is still used\n", auth.EnvToken)
			}
			a.afterLogout(cmd)
			return nil
		},
	}
	addProviderFlag(cmd, &provider)
	return cmd
}

// afterLogout deletes the conversations with the agent and the requests to those watching, as
// a reset does (they tell of the account's tasks), and says what stays on this computer. The
// token is deleted by now: a store that cannot be opened or written does not fail the
// logout, only what is left is told. With no local data, none is made.
func (a *app) afterLogout(cmd *cobra.Command) {
	if _, err := os.Stat(a.storePath()); errors.Is(err, fs.ErrNotExist) {
		return
	}
	ctx := cmd.Context()
	st, err := a.openStore(ctx)
	if err == nil {
		defer st.Close()
		err = st.App.AgentChats(time.Now).DeleteAll(ctx)
	}
	if err != nil {
		fmt.Fprintln(cmd.ErrOrStderr(), tLogoutChatsLeft.F(a.lang, oneline.String(i18n.Message(a.lang, err))))
	}
	fmt.Fprintln(cmd.OutOrStdout(), tLogoutStays.In(a.lang))
}

func (a *app) authMigrateCmd() *cobra.Command {
	var to string
	cmd := &cobra.Command{
		Use:   "migrate --to <keychain|1password|file>",
		Short: "Move the token to another store (then change auth.token_store in the config too)",
		RunE: func(cmd *cobra.Command, _ []string) error {
			ctx := cmd.Context()
			from, err := a.tokenStore()
			if err != nil {
				return err
			}
			dst, err := auth.MoveLogin(ctx, from, a.cfg.Auth, to)
			if err != nil {
				return err
			}
			fmt.Fprintf(cmd.OutOrStdout(), "Moved from %s to %s. Set auth.token_store in %s to %q\n",
				from.Name(), dst.Name(), xdg.ConfigFile(), to)
			return nil
		},
	}
	cmd.Flags().StringVar(&to, "to", "", "Store to move to (keychain, 1password, file)")
	_ = cmd.MarkFlagRequired("to")
	return cmd
}

func promptLine(cmd *cobra.Command, label string) (string, error) {
	fmt.Fprint(cmd.ErrOrStderr(), label)
	line, err := bufio.NewReader(cmd.InOrStdin()).ReadString('\n')
	if err != nil && line == "" {
		return "", err
	}
	return line, nil
}
