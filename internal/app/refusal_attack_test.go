package app_test

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"testing"

	"golang.org/x/oauth2"

	"github.com/amasok/asagao/internal/app"
	"github.com/amasok/asagao/internal/asana/model"
	"github.com/amasok/asagao/internal/auth"
	"github.com/amasok/asagao/internal/readmodel"
)

type failingTokens struct{ err error }

func (f failingTokens) Token() (*oauth2.Token, error) { return nil, f.err }

// RefusalCode and SendFailCode share one test for "the request never left" (Issue #202):
// the errors that stopped before connecting are offline for both, wrapped or not, and the
// ones that may have left (a read that dropped, a cancel) are not.
func TestRefusalCodeNeverLeftBoundaryAttack(t *testing.T) {
	retrieve := &oauth2.RetrieveError{Response: &http.Response{StatusCode: 500}, ErrorCode: "server_error"}
	src := &auth.Source{TokenSource: failingTokens{retrieve}}
	_, viaClient := src.Client(context.Background()).Get("http://127.0.0.1:1/")

	for _, tc := range []struct {
		name string
		err  error
		want string
	}{
		{"not logged in", readmodel.ErrNotLoggedIn, "offline"},
		{"not logged in, wrapped twice", fmt.Errorf("a: %w", fmt.Errorf("b: %w", readmodel.ErrNotLoggedIn)), "offline"},
		{"login replaced", readmodel.ErrLoginReplaced, "offline"},
		{"login replaced, wrapped", fmt.Errorf("x: %w", readmodel.ErrLoginReplaced), "offline"},
		{"oauth refresh failed through a client", viaClient, "offline"},
		{"oauth refresh failed, wrapped TokenError", fmt.Errorf("x: %w", &auth.TokenError{Err: retrieve}), "offline"},
		{"offline mode", app.ErrNeverConnects, "offline"},
		{"readmodel offline", readmodel.ErrOffline, "offline"},
		{"dial", &net.OpError{Op: "dial", Err: errors.New("refused")}, "offline"},
		{"proxyconnect", &net.OpError{Op: "proxyconnect", Err: errors.New("refused")}, "offline"},
		{"proxyconnect in url.Error", &url.Error{Op: "Post", URL: "https://x", Err: &net.OpError{Op: "proxyconnect", Err: errors.New("x")}}, "offline"},
		{"dns", &net.DNSError{Err: "no such host", Name: "x"}, "offline"},
		{"wrapped dns", fmt.Errorf("x: %w", &url.Error{Op: "Get", URL: "https://x", Err: &net.DNSError{Err: "no such host"}}), "offline"},
		{"read dropped after sending", &net.OpError{Op: "read", Err: errors.New("connection reset")}, "other"},
		{"write op", &net.OpError{Op: "write", Err: errors.New("broken pipe")}, "other"},
		{"canceled", context.Canceled, "other"},
		{"deadline", fmt.Errorf("x: %w", context.DeadlineExceeded), "other"},
		{"plain", errors.New("boom"), "other"},
		{"nil-ish api error 500", &model.Error{Status: 500}, "other"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := app.SendFailCode(tc.err); got != tc.want && !(tc.want == "other" && got == "rejected") {
				t.Errorf("SendFailCode = %q, want %q", got, tc.want)
			}
			// a refusal is judged before it writes: the same errors, the same "offline"
			if tc.want == "offline" {
				if got := app.RefusalCode(tc.err); got != "offline" {
					t.Errorf("RefusalCode = %q, want offline", got)
				}
			} else if got := app.RefusalCode(tc.err); got == "offline" {
				t.Errorf("RefusalCode = offline for an error that may have left: %v", tc.err)
			}
		})
	}
}
