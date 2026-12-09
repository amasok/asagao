package app

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"github.com/amasok/asagao/internal/domain/gid"
	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/readmodel"
)

// refusedGet is the error of a GET to a port nothing listens on, with a long URL (as the
// Asana client's, with opt_fields).
func refusedGet(t *testing.T) error {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := ln.Addr().String()
	ln.Close()
	u := "http://" + addr + "/api/1.0/users/me?opt_fields=" + strings.Repeat("name,email,", 100)
	resp, err := http.Get(u)
	if err == nil {
		resp.Body.Close()
		t.Fatal("the GET reached something")
	}
	return err
}

// Issue #230: an Asana that cannot be reached is said shortly, without the URL, in both
// languages, and errors.Is / errors.As still find what the request returned.
func TestConnectRefusedIsShort(t *testing.T) {
	defer i18n.SetDefault(i18n.Default())
	cause := refusedGet(t)
	r := NewRemote(RemoteConfig{Connect: func(context.Context) (AsanaPort, error) {
		return nil, fmt.Errorf("fetch the user: %w", cause)
	}})
	defer r.Close()
	err := r.Connect(context.Background(), gid.PlaceAsana)
	if err == nil {
		t.Fatal("connected")
	}
	for _, c := range []struct {
		lang i18n.Lang
		want string
	}{
		{i18n.En, "Cannot reach Asana (connection refused)"},
		{i18n.Ja, "Asana につながりません (connection refused)"},
	} {
		i18n.SetDefault(c.lang)
		if got := err.Error(); got != c.want {
			t.Errorf("%v: %q, want %q", c.lang, got, c.want)
		}
	}
	var ue *url.Error
	if !errors.As(err, &ue) || !errors.Is(err, cause) {
		t.Errorf("the request's error is lost: %#v", err)
	}
	if p, ok := readmodel.ErrorIn(err, cause); !ok || p != gid.PlaceAsana {
		t.Errorf("place %v, %v", p, ok)
	}
}

type notSentErr struct{}

func (notSentErr) Error() string        { return "another login replaced this one" }
func (notSentErr) RequestNotSent() bool { return true }

// A request never sent (no token, the login replaced, the limiter), which the HTTP client
// also wraps in a *url.Error, is not said "Cannot reach": the login is the problem.
func TestNotSentIsNotUnreachable(t *testing.T) {
	err := &url.Error{Op: "Get", URL: "https://app.asana.com/api/1.0/users/me", Err: fmt.Errorf("token: %w", notSentErr{})}
	if got := shortenUnreachable(gid.PlaceAsana, err); got != error(err) {
		t.Errorf("not sent: %v", got)
	}
}

// What is not a request that failed to reach, and a request the caller canceled, stays as
// it was; the reason is kept short and without control characters.
func TestShortenUnreachableKeeps(t *testing.T) {
	defer i18n.SetDefault(i18n.Default())
	i18n.SetDefault(i18n.En)
	plain := errors.New("boom")
	if got := shortenUnreachable(gid.PlaceAsana, plain); got != plain {
		t.Errorf("plain: %v", got)
	}
	canceled := &url.Error{Op: "Get", URL: "https://app.asana.com/x", Err: context.Canceled}
	if got := shortenUnreachable(gid.PlaceAsana, canceled); got != error(canceled) {
		t.Errorf("canceled: %v", got)
	}
	dns := &url.Error{Op: "Get", URL: "https://app.asana.com/x", Err: &net.OpError{Op: "dial", Net: "tcp",
		Err: &net.DNSError{Err: "no such host", Name: "app.asana.com", Server: "10.0.0.1:53"}}}
	if got := shortenUnreachable(gid.PlaceAsana, dns).Error(); got != "Cannot reach Asana (no such host)" {
		t.Errorf("dns: %q", got)
	}
	evil := &url.Error{Op: "Get", URL: "https://api.github.com/x", Err: errors.New("bad\x1b[31m" + strings.Repeat("x", 500))}
	got := shortenUnreachable(gid.PlaceGitHub, evil).Error()
	if strings.ContainsRune(got, 0x1b) || len([]rune(got)) > 160 || !strings.HasPrefix(got, "Cannot reach GitHub (bad") {
		t.Errorf("evil: %q", got)
	}
}
