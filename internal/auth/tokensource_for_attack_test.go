package auth

import (
	"context"
	"io"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"golang.org/x/oauth2"

	"github.com/amasok/asagao/internal/auth/tokenstore"
	"github.com/amasok/asagao/internal/config"
)

// ctxStore records the context each store call was made with (and whether it was done).
type ctxStore struct {
	memStore
	loadCtx    context.Context
	saveCancel []bool
	loadCancel []bool
}

func (s *ctxStore) Load(ctx context.Context) (*tokenstore.Credentials, error) {
	s.loadCtx = ctx
	s.loadCancel = append(s.loadCancel, ctx.Err() != nil)
	return s.memStore.Load(ctx)
}

func (s *ctxStore) Save(ctx context.Context, c *tokenstore.Credentials) error {
	s.saveCancel = append(s.saveCancel, ctx.Err() != nil)
	return s.memStore.Save(ctx, c)
}

type tokenEndpoint struct{ hits atomic.Int32 }

func (e *tokenEndpoint) RoundTrip(r *http.Request) (*http.Response, error) {
	e.hits.Add(1)
	if err := r.Context().Err(); err != nil {
		return nil, err
	}
	body := `{"access_token":"fresh","token_type":"bearer","expires_in":3600,"refresh_token":"rt2"}`
	return &http.Response{
		StatusCode: 200, Header: http.Header{"Content-Type": {"application/json"}},
		Body: io.NopCloser(strings.NewReader(body)), Request: r,
	}, nil
}

// A source made within a call that is cancelled afterwards (app.Remote connects with a
// context that ends with the connection) still refreshes and saves: the credentials are
// read within load, everything later lives with base.
func TestAttackTokenSourceForSurvivesLoadContext(t *testing.T) {
	t.Setenv(EnvToken, "")
	ep := &tokenEndpoint{}
	base := context.WithValue(context.Background(), oauth2.HTTPClient, &http.Client{Transport: ep})
	load, cancelLoad := context.WithTimeout(context.Background(), time.Minute)

	st := &ctxStore{memStore: memStore{caches: true, creds: &tokenstore.Credentials{
		RefreshToken: "rt1", AccessToken: "old", Expiry: time.Now().Add(-time.Hour), UserGID: "u1",
	}}}
	src, err := TokenSourceFor(base, load, config.AuthConfig{ClientID: "cid", RedirectPort: 8976}, st)
	if err != nil {
		t.Fatal(err)
	}
	if st.loadCtx != load {
		t.Fatal("the credentials were not read within load")
	}
	cancelLoad() // the connection's context ends

	tok, err := src.Token()
	if err != nil {
		t.Fatalf("Token after the load context ended: %v", err)
	}
	if tok.AccessToken != "fresh" || ep.hits.Load() != 1 {
		t.Fatalf("token %q after %d refreshes", tok.AccessToken, ep.hits.Load())
	}
	if len(st.saved) != 1 || st.saved[0].RefreshToken != "rt2" || st.saved[0].AccessToken != "fresh" {
		t.Fatalf("saved %+v", st.saved)
	}
	for i, c := range append(append([]bool{}, st.saveCancel...), st.loadCancel[1:]...) {
		if c {
			t.Errorf("store call %d ran with a done context", i)
		}
	}
}

// Even when base itself is cancelled later (the command ended), a refresh in flight is not
// stopped by it: the refresh is made with the context without its cancel.
func TestAttackTokenSourceForBaseCancelKeepsRefreshing(t *testing.T) {
	t.Setenv(EnvToken, "")
	ep := &tokenEndpoint{}
	parent := context.WithValue(context.Background(), oauth2.HTTPClient, &http.Client{Transport: ep})
	base, cancelBase := context.WithCancel(parent)
	st := &ctxStore{memStore: memStore{caches: true, creds: &tokenstore.Credentials{
		RefreshToken: "rt1", AccessToken: "old", Expiry: time.Now().Add(-time.Hour), UserGID: "u1",
	}}}
	src, err := TokenSourceFor(base, context.Background(), config.AuthConfig{ClientID: "cid"}, st)
	if err != nil {
		t.Fatal(err)
	}
	cancelBase()
	if tok, err := src.Token(); err != nil || tok.AccessToken != "fresh" {
		t.Fatalf("Token = %+v, %v", tok, err)
	}
}

// TokenSource is TokenSourceFor with one context, and a PAT or a missing login behaves as
// before whichever context is cancelled.
func TestAttackTokenSourceForPATAndMissing(t *testing.T) {
	t.Setenv(EnvToken, "")
	done, cancel := context.WithCancel(context.Background())
	cancel()
	st := &ctxStore{memStore: memStore{creds: &tokenstore.Credentials{PersonalAccessToken: "pat"}}}
	src, err := TokenSourceFor(context.Background(), done, config.AuthConfig{}, st)
	if err != nil {
		t.Fatal(err)
	}
	if tok, err := src.Token(); err != nil || tok.AccessToken != "pat" {
		t.Fatalf("Token = %+v, %v", tok, err)
	}
	if _, err := TokenSourceFor(context.Background(), context.Background(), config.AuthConfig{}, &ctxStore{}); err != ErrNotLoggedIn {
		t.Fatalf("err = %v", err)
	}
	t.Setenv(EnvToken, "envpat")
	src, err = TokenSourceFor(context.Background(), done, config.AuthConfig{}, &ctxStore{})
	if err != nil || !src.FromEnv {
		t.Fatalf("env: %+v, %v", src, err)
	}
}
