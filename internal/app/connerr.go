package app

import (
	"context"
	"errors"
	"net"
	"net/url"
	"strings"

	"github.com/amasok/asagao/internal/domain/gid"
	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/termsafe"
)

// maxReasonRunes caps the reason of an unreachable service (a long TLS or proxy error).
const maxReasonRunes = 120

// unreachableError is a request that did not reach the place's service: its text is short
// ("Cannot reach Asana (connection refused)"), and it wraps the request's error as it was,
// so errors.Is and errors.As see what they saw before.
type unreachableError struct {
	place  gid.Place
	reason string
	err    error
}

func (e *unreachableError) Error() string { return e.Localize(i18n.Default()) }

func (e *unreachableError) Localize(l i18n.Lang) string {
	return tUnreachable.F(l, placeName(e.place), e.reason)
}

func (e *unreachableError) Unwrap() error { return e.err }

// Unreachable reports whether err, of a Remote, is a request that did not reach the service.
// A login that could not be read or saved in the middle of a request looks the same: ask
// that first (auth.StoreError).
func Unreachable(err error) bool {
	var u *unreachableError
	return errors.As(err, &u)
}

// shortenUnreachable makes err short when it is a request that did not reach the service
// (a *url.Error in its chain); any other error, one the caller stopped (canceled), and one
// that was never sent (no token, the login replaced, the limiter: RequestNotSent, which
// the client also wraps in a *url.Error) stays as it is. Out of time is said "timeout".
func shortenUnreachable(p gid.Place, err error) error {
	var ue *url.Error
	if !errors.As(err, &ue) || errors.Is(err, context.Canceled) {
		return err
	}
	var notSent interface{ RequestNotSent() bool }
	if errors.As(err, &notSent) && notSent.RequestNotSent() {
		return err
	}
	return &unreachableError{place: p, reason: unreachableReason(ue), err: err}
}

// unreachableReason is why ue did not reach the service, in the words of the system:
// "connection refused", "no such host", "timeout".
func unreachableReason(ue *url.Error) string {
	var reason string
	var dns *net.DNSError
	switch {
	case ue.Timeout():
		reason = "timeout"
	case errors.As(ue, &dns) && dns.Err != "":
		reason = dns.Err
	default:
		e := ue.Err
		for e != nil {
			next := errors.Unwrap(e)
			if next == nil {
				break
			}
			e = next
		}
		if e != nil {
			reason = e.Error()
		}
	}
	reason = strings.Join(strings.Fields(termsafe.String(reason)), " ") // on one line
	if r := []rune(reason); len(r) > maxReasonRunes {
		reason = string(r[:maxReasonRunes]) + "…"
	}
	if reason == "" {
		reason = "?"
	}
	return reason
}

// placeName is the place's name as the user knows it.
func placeName(p gid.Place) string {
	switch p {
	case gid.PlaceGitHub:
		return "GitHub"
	default:
		return "Asana"
	}
}
