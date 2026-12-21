package model

import (
	"errors"
	"fmt"
	"net/http"

	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/termsafe"
)

// Error is an Asana API error response.
type Error struct {
	Status int
	// Hint is what the user can do about it (set on 401 from Client.AuthHint).
	Hint   string `json:"-"`
	Errors []struct {
		Message string `json:"message"`
		Help    string `json:"help"`
		// Error is a code some errors have (e.g. requires_workspace_received_organization).
		Error string `json:"error,omitempty"`
	} `json:"errors"`
	// Sync is the new sync token of a 412 from GET /events (see SyncToken).
	Sync string `json:"sync"`
}

func (e *Error) Error() string { return e.Localize(i18n.Default()) }

// Localize writes the error in l (only the brackets of the hint differ).
func (e *Error) Localize(l i18n.Lang) string {
	msg := http.StatusText(e.Status)
	if len(e.Errors) > 0 {
		msg = termsafe.String(e.Errors[0].Message) // shown in the TUI status line as is
	}
	if e.Hint != "" {
		return tWithHint.F(l, e.Status, msg, e.Hint)
	}
	return fmt.Sprintf("asana: %d %s", e.Status, msg)
}

// IsUnauthorized reports whether Asana rejected the token (401: revoked or expired PAT,
// revoked OAuth grant).
func IsUnauthorized(err error) bool {
	var e *Error
	return errors.As(err, &e) && e.Status == http.StatusUnauthorized
}

// IsPaymentRequired reports whether the endpoint needs a paid Asana plan.
func IsPaymentRequired(err error) bool {
	var e *Error
	return errors.As(err, &e) && e.Status == http.StatusPaymentRequired
}

// IsNotFound reports whether Asana has no such object, or none the user can see (404).
func IsNotFound(err error) bool {
	var e *Error
	return errors.As(err, &e) && e.Status == http.StatusNotFound
}

// SyncToken returns the new sync token of a 412 from GET /events (no token, or it expired).
func SyncToken(err error) (string, bool) {
	var e *Error
	if errors.As(err, &e) && e.Status == http.StatusPreconditionFailed && e.Sync != "" {
		return e.Sync, true
	}
	return "", false
}
