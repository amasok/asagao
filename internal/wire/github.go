package wire

import (
	"context"
	"errors"
	"fmt"

	"github.com/amasok/asagao/internal/app"
	"github.com/amasok/asagao/internal/config"
	"github.com/amasok/asagao/internal/ghsync"
	"github.com/amasok/asagao/internal/github"
	"github.com/amasok/asagao/internal/readmodel"
	"github.com/amasok/asagao/internal/settings"
	"github.com/amasok/asagao/internal/store"
)

// CheckGitHubToken asks GitHub whose token is (its viewer), for `auth login --provider
// github`. A refused token is readmodel.ErrTokenRefused, a rate limit *readmodel.WaitError;
// the other errors are the client's (their texts already terminal-safe and short).
func CheckGitHubToken(ctx context.Context, token string) (readmodel.GitHubAccount, error) {
	return checkGitHubToken(ctx, token)
}

func checkGitHubToken(ctx context.Context, token string, opts ...github.Option) (readmodel.GitHubAccount, error) {
	c, err := github.New(token, opts...)
	if err != nil {
		return readmodel.GitHubAccount{}, err
	}
	v, _, err := c.Viewer(ctx)
	if err != nil {
		return readmodel.GitHubAccount{}, githubError(err)
	}
	return readmodel.GitHubAccount{ID: v.ID, Login: v.Login}, nil
}

// githubError says the client's errors that the entry points tell apart in readmodel's
// words (they do not import the client).
func githubError(err error) error {
	var rl *github.RateLimitedError
	switch {
	case errors.Is(err, github.ErrUnauthorized):
		return fmt.Errorf("%w: %w", readmodel.ErrTokenRefused, err)
	case errors.As(err, &rl):
		return &readmodel.WaitError{Until: rl.Until}
	}
	return err
}

// GitHubStore is the store as GitHub's provider and the resolving of the references use
// it (*store.Store).
type GitHubStore interface {
	ghsync.Store
	app.PullLinkStore
	GitHubLoggedIn(ctx context.Context) (bool, error)
}

var _ GitHubStore = (*store.Store)(nil)

// GitHub's push writes its result lines through the store (Issue #190).
var _ ghsync.AuditSource = (*store.Store)(nil)

// GitHub connects to GitHub's provider over st (app.RemoteConfig.GitHub): unless a login
// is recorded (store.LoginGitHub) or gh's token is chosen, GitHub is not in use, without
// opening the token store. Else it reads the login generation, then the token with load (app.ErrProviderNotSetUp when GitHub is not
// in use), and makes the client and the provider with the [github] settings of cfg. The
// generation is read first, so a login made meanwhile is seen at the first write.
//
// The Projects (v2) to sync are read again from config.toml at every sync (Issue #105): a
// long-running TUI or MCP server follows a project added or removed.
func GitHub[S GitHubStore](ctx context.Context, st S, cfg settings.Config, load func(ctx context.Context) (string, error)) (app.Provider, error) {
	return gitHub(ctx, st, cfg, load, reloadProjects)
}

// reloadProjects reads [github] projects from config.toml again.
func reloadProjects() ([]string, error) {
	c, err := config.Load()
	if err != nil {
		return nil, err
	}
	return c.GitHub.Projects, nil
}

func gitHub[S GitHubStore](ctx context.Context, st S, cfg settings.Config, load func(ctx context.Context) (string, error), reload func() ([]string, error), opts ...github.Option) (app.Provider, error) {
	if cfg.GitHub.Token != settings.GitHubTokenGH {
		// Without a login recorded, the token store is not opened (1Password would run op
		// at every sync of who does not use GitHub).
		if in, err := st.GitHubLoggedIn(ctx); err != nil || !in {
			if err != nil {
				return nil, err
			}
			return nil, app.ErrProviderNotSetUp
		}
	}
	gen, err := st.GitHubGeneration(ctx)
	if err != nil {
		return nil, err
	}
	token, err := load(ctx)
	if err != nil {
		return nil, err
	}
	c, err := github.New(token, opts...)
	if err != nil {
		return nil, err
	}
	return ghsync.New(c, st, ghsync.Config{
		Repos:        cfg.GitHub.Repos,
		Involves:     cfg.GitHub.Involves,
		Projects:     cfg.GitHub.Projects,
		LoadProjects: reload,
		TokenFromGH:  cfg.GitHub.Token == settings.GitHubTokenGH,
		Generation:   gen,
		SameToken: func(ctx context.Context) (bool, error) {
			again, err := load(ctx)
			if errors.Is(err, app.ErrProviderNotSetUp) {
				return false, nil // logged out since
			}
			return again == token, err
		},
		ApprovalKey: ApprovalKey(),
	}), nil
}

// PullLinks resolves the pull requests' references over st (app.RemoteConfig.Links).
func PullLinks[S GitHubStore](st S) *app.PullLinks { return &app.PullLinks{St: st} }

// GHToken is the token gh keeps for github.com (`gh auth token`), when [github] token is
// "gh". asagao does not keep it.
func GHToken(ctx context.Context) (string, error) { return github.GHToken(ctx) }
