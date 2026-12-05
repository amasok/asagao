package cli

import (
	"context"
	"errors"
	"fmt"
	"os"

	"github.com/spf13/cobra"

	usecase "github.com/amasok/asagao/internal/app"
	"github.com/amasok/asagao/internal/auth"
	"github.com/amasok/asagao/internal/readmodel"
	"github.com/amasok/asagao/internal/settings"
	"github.com/amasok/asagao/internal/termsafe"
	"github.com/amasok/asagao/internal/xdg"
)

// The login to GitHub (Issue #104, design 1 章): a Personal Access Token checked with the
// viewer query before it is saved, or gh's token ([github] token = "gh"), never saved.

// githubPATURL is where a GitHub Personal Access Token is made (fine-grained).
const githubPATURL = "https://github.com/settings/personal-access-tokens"

const githubLoginCommand = "asagao auth login --provider github"

func addProviderFlag(cmd *cobra.Command, p *string) {
	cmd.Flags().StringVar(p, "provider", "asana", "Service to log in to (asana, github)")
}

func providerError(p string) error {
	return fmt.Errorf("--provider %q は使えません（asana か github）", p)
}

func (a *app) githubUsesGH() bool { return a.cfg.GitHub.Token == settings.GitHubTokenGH }

// loginGitHub logs in to GitHub: checks the token (a pasted PAT, or gh's) with the viewer
// query, saves a PAT (gh's is not saved), and moves GitHub's login generation on.
func (a *app) loginGitHub(cmd *cobra.Command) error {
	ctx := cmd.Context()
	if a.wiring.CheckGitHub == nil {
		return errors.New("GitHub へのログインは、このビルドでは使えません")
	}
	if a.githubUsesGH() {
		if a.wiring.GHToken == nil {
			return errors.New("gh のトークンは、このビルドでは使えません")
		}
		checkCtx, cancel := context.WithTimeout(ctx, loginTimeout)
		defer cancel()
		tok, err := a.wiring.GHToken(checkCtx)
		if err != nil {
			return fmt.Errorf("gh からトークンを取れませんでした（%s）。gh auth login でログインしてから、もう一度実行してください", termsafe.String(err.Error()))
		}
		acct, err := a.wiring.CheckGitHub(checkCtx, tok)
		if err != nil {
			return githubCheckError(ctx, err, "gh のトークン")
		}
		a.bumpGitHub(cmd)
		fmt.Fprintf(cmd.OutOrStdout(), "gh のトークンを使います（@%s として確かめました。asagao には保存しません）\n", acct.Login)
		a.githubReposHint(cmd)
		return nil
	}
	tok, err := readToken(cmd, githubPATURL, githubLoginCommand)
	if err != nil {
		return err
	}
	checkCtx, cancel := context.WithTimeout(ctx, loginTimeout)
	defer cancel()
	acct, err := a.wiring.CheckGitHub(checkCtx, tok)
	if err != nil {
		return githubCheckError(ctx, err, "このトークン")
	}
	ts, err := auth.OpenProviderStore(a.cfg.Auth, auth.ProviderGitHub)
	if err != nil {
		return err
	}
	if err := ts.Save(ctx, &auth.Credentials{PersonalAccessToken: tok, UserGID: acct.ID, UserName: acct.Login}); err != nil {
		return fmt.Errorf("トークンの保存 (%s): %w", ts.Name(), err)
	}
	a.bumpGitHub(cmd)
	fmt.Fprintf(cmd.OutOrStdout(), "GitHub に @%s としてログインしました（Personal Access Token、保存先: %s）\n", acct.Login, ts.Name())
	a.githubReposHint(cmd)
	return nil
}

// githubCheckError says why the token (what) was not taken; nothing was saved.
func githubCheckError(ctx context.Context, err error, what string) error {
	var w *readmodel.WaitError
	switch {
	case errors.Is(err, readmodel.ErrTokenRefused):
		return fmt.Errorf("GitHub が%sを受け付けませんでした。貼り付け間違いがないか確かめるか、%s で作り直してください（保存していません）", what, githubPATURL)
	case errors.As(err, &w):
		return fmt.Errorf("GitHub の上限に達しています（%s まで）。保存していません。その後でもう一度 %s を実行してください", w.Until.Local().Format("15:04"), githubLoginCommand)
	case errors.Is(err, context.DeadlineExceeded) && ctx.Err() == nil:
		return fmt.Errorf("GitHub から %s 以内に返事がありませんでした。保存していません。少し待ってから、もう一度 %s を実行してください", loginTimeout, githubLoginCommand)
	}
	return fmt.Errorf("%sの確認 (GitHub): %w。保存していません", what, err)
}

func (a *app) githubReposHint(cmd *cobra.Command) {
	if len(a.cfg.GitHub.Repos) == 0 {
		fmt.Fprintf(cmd.ErrOrStderr(), "見るリポジトリを %s の [github] repos に書いてください（例: repos = [\"owner/name\"]）\n", xdg.ConfigFile())
	}
}

// withStore runs fn on the local store when there is one (no local data yet: nothing to do).
func (a *app) withStore(cmd *cobra.Command, fn func(Store) error) error {
	if _, err := os.Stat(a.storePath()); err != nil {
		return nil
	}
	st, err := a.openStore(cmd.Context())
	if err != nil {
		return err
	}
	defer st.Close()
	return fn(st.Store)
}

// bumpGitHub records the login: the generation moves on, so that a running TUI or MCP server
// reads the new token before it writes what it fetches, and syncs use GitHub from now on.
func (a *app) bumpGitHub(cmd *cobra.Command) {
	err := a.withStore(cmd, func(st Store) error {
		_, err := st.LoginGitHub(cmd.Context())
		return err
	})
	if err != nil {
		fmt.Fprintf(cmd.ErrOrStderr(), "注意: 動いている asagao に新しいログインを知らせられませんでした（%s）。TUI や MCP サーバーを開き直してください\n", termsafe.String(err.Error()))
	}
}

// logoutGitHub deletes the saved token (not gh's login) and then empties GitHub's cache; the
// links made by hand stay. The token goes first: a running provider then finds the
// generation moved on and no login.
func (a *app) logoutGitHub(cmd *cobra.Command) error {
	ctx := cmd.Context()
	var from string
	if !a.githubUsesGH() {
		ts, err := auth.OpenProviderStore(a.cfg.Auth, auth.ProviderGitHub)
		if err != nil {
			return err
		}
		if err := ts.Delete(ctx); err != nil {
			return err
		}
		from = ts.Name()
	}
	var dropped int
	err := a.withStore(cmd, func(st Store) error {
		var err error
		dropped, err = st.LogoutGitHub(ctx)
		if err != nil {
			// The cache stays (another process's sync holds it), but a running provider must
			// still drop the token it holds: move the generation on all the same.
			_, _ = st.BumpGitHubGeneration(ctx)
		}
		return err
	})
	if err != nil {
		return fmt.Errorf("GitHub のキャッシュを消せませんでした（%s）。もう一度 asagao auth logout --provider github を実行してください", termsafe.String(err.Error()))
	}
	out := cmd.OutOrStdout()
	if dropped > 0 {
		fmt.Fprintf(out, "送っていない GitHub の変更 %d 件を捨てました（`asagao outbox discarded` で確かめられます）\n", dropped)
	}
	if a.githubUsesGH() {
		fmt.Fprintln(out, "GitHub のキャッシュを消しました。gh のログインはそのままです (`gh auth logout` で外せます)")
		return nil
	}
	fmt.Fprintf(out, "GitHub からログアウトしました（%s から削除、GitHub のキャッシュも消しました。手で結んだものは残します）\n", from)
	return nil
}

// githubConnect is how the Remote connects to GitHub over st (nil when the build has no
// GitHub): the token is gh's ([github] token = "gh") or the one saved; with neither,
// GitHub is not in use (usecase.ErrProviderNotSetUp).
func (a *app) githubConnect(st *Local) func(ctx context.Context) (usecase.Provider, error) {
	if st.GitHub == nil {
		return nil
	}
	return func(ctx context.Context) (usecase.Provider, error) {
		return st.GitHub(ctx, a.cfg, a.githubToken)
	}
}

// githubToken reads GitHub's token: gh's, or the one saved (usecase.ErrProviderNotSetUp
// when there is none).
func (a *app) githubToken(ctx context.Context) (string, error) {
	if a.githubUsesGH() {
		if a.wiring.GHToken == nil {
			return "", usecase.ErrProviderNotSetUp
		}
		return a.wiring.GHToken(ctx)
	}
	ts, err := auth.OpenProviderStore(a.cfg.Auth, auth.ProviderGitHub)
	if err != nil {
		return "", err
	}
	c, err := ts.Load(ctx)
	switch {
	case errors.Is(err, auth.ErrNoSavedLogin):
		return "", usecase.ErrProviderNotSetUp
	case err != nil:
		return "", err
	case c.PersonalAccessToken == "":
		return "", usecase.ErrProviderNotSetUp
	}
	return c.PersonalAccessToken, nil
}

// githubStatus is GitHub's login for `auth status` (JSON "github").
type githubStatus struct {
	LoggedIn bool `json:"logged_in"`
	// Method is "personal_access_token" (a saved PAT), "gh" (gh's token) or "".
	Method     string `json:"method"`
	Login      string `json:"login,omitempty"`
	TokenStore string `json:"token_store,omitempty"`
	Repos      int    `json:"repos"`
	// Note is why gh's token could not be had ("" otherwise).
	Note string `json:"note,omitempty"`
}

// used reports whether GitHub is used: logged in, or gh's token chosen.
func (s githubStatus) used() bool { return s.LoggedIn || s.Method == settings.GitHubTokenGH }

func (a *app) githubStatus(ctx context.Context) (githubStatus, error) {
	s := githubStatus{Repos: len(a.cfg.GitHub.Repos)}
	if a.githubUsesGH() {
		s.Method = settings.GitHubTokenGH
		if a.wiring.GHToken == nil {
			s.Note = "gh を使えません"
			return s, nil
		}
		if _, err := a.wiring.GHToken(ctx); err != nil {
			s.Note = termsafe.String(err.Error())
			return s, nil
		}
		s.LoggedIn = true
		return s, nil
	}
	ts, err := auth.OpenProviderStore(a.cfg.Auth, auth.ProviderGitHub)
	if err != nil {
		return s, err
	}
	s.TokenStore = ts.Name()
	c, err := ts.Load(ctx)
	switch {
	case errors.Is(err, auth.ErrNoSavedLogin):
		return s, nil
	case err != nil:
		return s, err
	}
	s.LoggedIn, s.Method, s.Login = true, string(auth.MethodPAT), c.UserName
	return s, nil
}

func (a *app) printGitHubStatus(cmd *cobra.Command, s githubStatus) {
	out := cmd.OutOrStdout()
	repos := fmt.Sprintf("見るリポジトリ %d つ", s.Repos)
	if s.Repos == 0 {
		repos = "見るリポジトリ 0 (config.toml の [github] repos に書いてください)"
	}
	switch {
	case s.Method == settings.GitHubTokenGH && s.LoggedIn:
		fmt.Fprintf(out, "GitHub: gh のトークンを使います  %s\n", repos)
	case s.Method == settings.GitHubTokenGH:
		fmt.Fprintf(out, "GitHub: gh のトークンを取れません（%s）。gh auth login を実行してください\n", s.Note)
	case s.LoggedIn:
		fmt.Fprintf(out, "GitHub: @%s としてログイン中（方式: Personal Access Token、保存先: %s）  %s\n", s.Login, s.TokenStore, repos)
	default:
		fmt.Fprintf(out, "GitHub: ログインしていません（保存先: %s）。%s でログインしてください\n", s.TokenStore, githubLoginCommand)
	}
}
