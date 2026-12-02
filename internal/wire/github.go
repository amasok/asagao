package wire

import (
	"context"
	"errors"
	"fmt"

	"github.com/amasok/asagao/internal/github"
	"github.com/amasok/asagao/internal/readmodel"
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

// GHToken is the token gh keeps for github.com (`gh auth token`), when [github] token is
// "gh". asagao does not keep it.
func GHToken(ctx context.Context) (string, error) { return github.GHToken(ctx) }
