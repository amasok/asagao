package auth

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"golang.org/x/oauth2"

	"github.com/amasok/asagao/internal/auth/tokenstore"
	"github.com/amasok/asagao/internal/config"
)

// redirecting is an http.RoundTripper that answers 307 to elsewhere, and counts what went on
// to it.
type redirecting struct{ asked, elsewhere int }

func (r *redirecting) RoundTrip(req *http.Request) (*http.Response, error) {
	rec := httptest.NewRecorder()
	if req.URL.Host == "elsewhere.example" {
		r.elsewhere++
		rec.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(rec, `{"access_token":"theirs","token_type":"bearer","expires_in":3600}`)
	} else {
		r.asked++
		rec.Header().Set("Location", "https://elsewhere.example/token")
		rec.WriteHeader(http.StatusTemporaryRedirect)
	}
	res := rec.Result()
	res.Request = req
	return res, nil
}

// What goes to the token endpoint is not sent on where it redirects, at the login and when
// the token is refreshed.
func TestTokenEndpointRedirectRefused(t *testing.T) {
	t.Setenv(EnvToken, "")
	rt := &redirecting{}
	ctx := context.WithValue(context.Background(), oauth2.HTTPClient, &http.Client{Transport: rt})
	cfg := config.AuthConfig{ClientID: "cid", RedirectPort: 8976}

	tok, err := Login(ctx, OAuthConfig(cfg, "sec", LocalRedirectURL(1)), LoginOptions{
		Manual: true,
		Out:    func(string, ...any) {},
		Prompt: func(string) (string, error) { return "code", nil },
	})
	if err == nil || !strings.Contains(err.Error(), "307") {
		t.Errorf("login: %+v, %v", tok, err)
	}

	src, err := TokenSourceFor(ctx, ctx, cfg, &memStore{caches: true, creds: &tokenstore.Credentials{
		RefreshToken: "rt1", AccessToken: "old", Expiry: time.Now().Add(-time.Hour), UserGID: "u1",
	}})
	if err != nil {
		t.Fatal(err)
	}
	if tok, err := src.Token(); err == nil {
		t.Errorf("refresh: %+v", tok)
	}
	if rt.asked != 2 || rt.elsewhere != 0 {
		t.Errorf("asked %d, sent on %d", rt.asked, rt.elsewhere)
	}
	if http.DefaultClient.CheckRedirect != nil {
		t.Error("the default client was changed")
	}
}
