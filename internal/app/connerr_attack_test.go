package app

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/amasok/asagao/internal/domain/gid"
	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/readmodel"
)

func shortText(t *testing.T, p gid.Place, err error) string {
	t.Helper()
	i18n.SetDefault(i18n.En)
	return shortenUnreachable(p, err).Error()
}

func TestUnreachableAttackShapes(t *testing.T) {
	defer i18n.SetDefault(i18n.Default())
	// a real timeout through the http client
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		<-r.Context().Done() // no answer: until the client gives up
	}))
	defer srv.Close()
	c := &http.Client{Timeout: 50 * time.Millisecond}
	_, terr := c.Get(srv.URL)
	if terr == nil {
		t.Fatal("no timeout")
	}
	if got := shortText(t, gid.PlaceAsana, terr); got != "Cannot reach Asana (timeout)" {
		t.Errorf("client timeout: %q", got)
	}
	// context deadline
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancel()
	req, _ := http.NewRequestWithContext(ctx, "GET", srv.URL, nil)
	_, derr := http.DefaultClient.Do(req)
	if got := shortText(t, gid.PlaceAsana, derr); got != "Cannot reach Asana (timeout)" {
		t.Errorf("deadline: %q", got)
	}
	if !errors.Is(shortenUnreachable(gid.PlaceAsana, derr), context.DeadlineExceeded) {
		t.Error("deadline lost")
	}
	// real cancel via the http client stays as it is
	ctx2, cancel2 := context.WithCancel(context.Background())
	cancel2()
	req2, _ := http.NewRequestWithContext(ctx2, "GET", srv.URL, nil)
	_, cerr := http.DefaultClient.Do(req2)
	if got := shortenUnreachable(gid.PlaceAsana, cerr); got != cerr {
		t.Errorf("canceled changed: %v", got)
	}
	// wrapped cancel with fmt.Errorf
	wrapped := fmt.Errorf("sync: %w", cerr)
	if got := shortenUnreachable(gid.PlaceAsana, wrapped); got != wrapped {
		t.Errorf("wrapped canceled changed: %v", got)
	}
	// proxy: an unreachable proxy
	pc := &http.Client{Transport: &http.Transport{Proxy: mustURL(t, "http://127.0.0.1:1")}}
	_, perr := pc.Get("https://app.asana.com/api/1.0/users/me")
	if perr == nil {
		t.Fatal("proxy reached")
	}
	got := shortText(t, gid.PlaceAsana, perr)
	if !strings.HasPrefix(got, "Cannot reach Asana (") || strings.Contains(got, "app.asana.com/api") || len([]rune(got)) > 160 {
		t.Errorf("proxy: %q", got)
	}
	t.Logf("proxy: %q", got)
	// GitHub, ja
	ue := &url.Error{Op: "Post", URL: "https://api.github.com/graphql", Err: &net.OpError{Op: "dial", Err: errors.New("connection refused")}}
	i18n.SetDefault(i18n.Ja)
	if got := shortenUnreachable(gid.PlaceGitHub, ue).Error(); got != "GitHub につながりません (connection refused)" {
		t.Errorf("github ja: %q", got)
	}
	// nil, empty reason, nil inner error
	if shortenUnreachable(gid.PlaceAsana, nil) != nil {
		t.Error("nil")
	}
	i18n.SetDefault(i18n.En)
	if got := shortenUnreachable(gid.PlaceAsana, &url.Error{Op: "Get", URL: "x"}).Error(); got != "Cannot reach Asana (?)" {
		t.Errorf("nil inner: %q", got)
	}
	if got := shortenUnreachable(gid.PlaceAsana, &url.Error{Err: errors.New("\x00\x1b\x07")}).Error(); got != "Cannot reach Asana (?)" {
		t.Errorf("only control: %q", got)
	}
	// multibyte truncation stays valid UTF-8 and bounded
	long := &url.Error{Err: errors.New(strings.Repeat("あ", 1000))}
	got = shortenUnreachable(gid.PlaceAsana, long).Error()
	if !strings.Contains(got, "…") || len([]rune(got)) > 160 {
		t.Errorf("long: %d runes", len([]rune(got)))
	}
	// newline / tab / OSC / C1 in the reason
	for _, bad := range []string{"a\x1b]0;title\x07b", "a\u009bb", "a\rb"} {
		got := shortenUnreachable(gid.PlaceAsana, &url.Error{Err: errors.New(bad)}).Error()
		for _, r := range got {
			if r < 0x20 || (r >= 0x7f && r < 0xa0) {
				t.Errorf("control %U left in %q (from %q)", r, got, bad)
			}
		}
	}
	// the place error keeps working: placeErr twice does not double wrap
	pe := placeErr(gid.PlaceAsana, ue)
	if placeErr(gid.PlaceGitHub, pe) != pe {
		t.Error("double wrap")
	}
	var plain *readmodel.PlaceError
	if !errors.As(pe, &plain) || !errors.As(pe, new(*url.Error)) {
		t.Error("As lost")
	}
}

// The message is one line: a reason with a newline (termsafe keeps \n and \t) would break
// the one-line "Cannot reach ..." text and the one-line error JSON.
func TestUnreachableReasonIsOneLine(t *testing.T) {
	defer i18n.SetDefault(i18n.Default())
	got := shortText(t, gid.PlaceAsana, &url.Error{Err: errors.New("a\nb\tc")})
	if strings.ContainsAny(got, "\n\t") {
		t.Errorf("not one line: %q", got)
	}
}

func mustURL(t *testing.T, s string) func(*http.Request) (*url.URL, error) {
	t.Helper()
	u, err := url.Parse(s)
	if err != nil {
		t.Fatal(err)
	}
	return func(*http.Request) (*url.URL, error) { return u, nil }
}
