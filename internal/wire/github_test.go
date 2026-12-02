package wire

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/amasok/asagao/internal/github"
	"github.com/amasok/asagao/internal/readmodel"
	"github.com/amasok/asagao/internal/testsupport/fakegithub"
)

// The token check asks the viewer, and says the client's errors in readmodel's words; the
// token is in no error.
func TestCheckGitHubToken(t *testing.T) {
	ctx := context.Background()
	const tok = "github_pat_SECRET123"
	f := fakegithub.New(t)
	at := []github.Option{github.WithEndpoint(f.URL + "/graphql"), github.WithHTTPClient(f.Client())}

	f.Answer("Viewer", `{"viewer":{"id":"U_kgDOA","login":"kosuke"},"rateLimit":{"remaining":4999,"resetAt":"2026-12-02T11:00:00Z","cost":1}}`)
	acct, err := checkGitHubToken(ctx, tok, at...)
	if err != nil || acct != (readmodel.GitHubAccount{ID: "U_kgDOA", Login: "kosuke"}) {
		t.Fatalf("checkGitHubToken = %+v, %v", acct, err)
	}
	if got := f.Requests()[0].Header.Get("Authorization"); got != "bearer "+tok {
		t.Errorf("Authorization = %q", got)
	}

	f.Fail("Viewer", http.StatusUnauthorized, "Bad credentials")
	_, err = checkGitHubToken(ctx, tok, at...)
	if !errors.Is(err, readmodel.ErrTokenRefused) || strings.Contains(err.Error(), tok) {
		t.Errorf("401 = %v", err)
	}

	f.Handle("POST /limited", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Retry-After", "120")
		w.WriteHeader(http.StatusForbidden)
	})
	_, err = checkGitHubToken(ctx, tok, github.WithEndpoint(f.URL+"/limited"), github.WithHTTPClient(f.Client()))
	var we *readmodel.WaitError
	if !errors.As(err, &we) || we.Until.Before(time.Now()) {
		t.Errorf("rate limit = %v", err)
	}

	if _, err := checkGitHubToken(ctx, "two words"); err == nil {
		t.Error("a malformed token was sent")
	}
}
