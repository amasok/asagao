package auth

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"golang.org/x/oauth2"

	"github.com/amasok/asagao/internal/auth/tokenstore"
	"github.com/amasok/asagao/internal/config"
	"github.com/amasok/asagao/internal/netlimit"
)

// silentAt never answers the requests to a path, and answers the others after wait.
type silentAt struct {
	path string
	wait func()
}

func (s silentAt) RoundTrip(r *http.Request) (*http.Response, error) {
	if r.URL.Path == s.path {
		<-r.Context().Done()
		return nil, r.Context().Err()
	}
	s.wait()
	rec := httptest.NewRecorder()
	rec.Header().Set("Content-Type", "application/json")
	_, _ = io.WriteString(rec, `{"access_token":"new","token_type":"bearer","expires_in":3600}`)
	return rec.Result(), nil
}

func stalled(err error) bool {
	var se *netlimit.StallError
	var ue *url.Error
	return errors.As(err, &se) && errors.As(err, &ue) && ue.Timeout()
}

// What is sent with a login is given up on when no answer comes: an API request (OAuth, a
// PAT, the check of a PAT), the refresh before it, and the login's own exchange.
func TestSilentAsanaIsGivenUpOn(t *testing.T) {
	t.Setenv(EnvToken, "")
	cfg := config.AuthConfig{ClientID: "cid", RedirectPort: 8976}
	tokenPath := strings.TrimPrefix(TokenURL, "https://app.asana.com")
	const api = "https://app.asana.com/api/1.0/users/me"
	client := func(ctx context.Context, t *testing.T, creds tokenstore.Credentials) *http.Client {
		src, err := TokenSourceFor(ctx, ctx, cfg, &memStore{caches: true, creds: &creds})
		if err != nil {
			t.Fatal(err)
		}
		return src.Client(ctx)
	}
	expired := func() tokenstore.Credentials {
		return tokenstore.Credentials{RefreshToken: "rt1", AccessToken: "old", Expiry: time.Now().Add(-time.Hour), UserGID: "u1"}
	}
	get := func(hc *http.Client) error {
		_, err := hc.Get(api)
		return err
	}
	for _, tc := range []struct {
		name string
		rt   silentAt
		do   func(ctx context.Context, t *testing.T) error
		want time.Duration
	}{
		{"PAT", silentAt{path: "/api/1.0/users/me"}, func(ctx context.Context, t *testing.T) error {
			return get(client(ctx, t, tokenstore.Credentials{PersonalAccessToken: "pat"}))
		}, netlimit.Stall},
		{"PAT check", silentAt{path: "/api/1.0/users/me"}, func(ctx context.Context, _ *testing.T) error {
			return get(PATClient(ctx, "pat"))
		}, netlimit.Stall},
		{"OAuth after a slow refresh", silentAt{path: "/api/1.0/users/me"}, func(ctx context.Context, t *testing.T) error {
			return get(client(ctx, t, expired()))
		}, 50*time.Second + netlimit.Stall},
		{"refresh", silentAt{path: tokenPath}, func(ctx context.Context, t *testing.T) error {
			return get(client(ctx, t, expired()))
		}, netlimit.Stall},
		{"login", silentAt{path: tokenPath}, func(ctx context.Context, _ *testing.T) error {
			_, err := Login(ctx, OAuthConfig(cfg, "sec", LocalRedirectURL(1)), LoginOptions{
				Manual: true,
				Out:    func(string, ...any) {},
				Prompt: func(string) (string, error) { return "code", nil },
			})
			return err
		}, netlimit.Stall},
	} {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				tc.rt.wait = func() { time.Sleep(50 * time.Second) } // (a slow refresh)
				ctx := context.WithValue(t.Context(), oauth2.HTTPClient, &http.Client{Transport: tc.rt})
				start := time.Now()
				err := tc.do(ctx, t)
				// (a form's few bytes add a moment: netlimit's slowest line)
				if took := time.Since(start).Round(time.Second); !stalled(err) || took != tc.want {
					t.Errorf("%v after %s, want a stall after %s", err, took, tc.want)
				}
			})
		})
	}
}
