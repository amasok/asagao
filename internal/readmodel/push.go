package readmodel

import (
	"time"

	"github.com/amasok/asagao/internal/i18n"
)

// PushResult is what one push of the outbox did (sync.Syncer.Push). It is here, not in
// internal/sync, so that the use case that sends a change right away (app.PushNow) can
// read it.
type PushResult struct {
	Sent      int `json:"sent"`
	Conflicts int `json:"conflicts"`
	Failed    int `json:"failed"`
	// Remaining is the number of pending entries left (e.g. because we went offline).
	Remaining int `json:"remaining"`
	// Busy is set when another process was already sending (Push returns ErrPushBusy).
	Busy bool `json:"busy,omitempty"`
	// Discarded lists changes dropped because what they change was deleted in Asana. They
	// are also kept for the front ends to show once (store.PendingDiscards).
	Discarded []Discard `json:"discarded,omitempty"`
	// InboxReadOnly is set when Asana refused to mark notifications read / unread (no
	// notifications:write scope): those changes were dropped (see pushMarkNotification).
	InboxReadOnly bool `json:"inbox_read_only,omitempty"`
	// Held says why GitHub's changes were not sent (Issue #106): "pause" (GitHub's rate
	// limit, until HeldUntil), "scope" (the token may not write), "account" (they were
	// queued for another account).
	Held      string `json:"held,omitempty"`
	HeldUntil string `json:"held_until,omitempty"`
	// Warnings are what GitHub's send has to say without stopping (two made with the same
	// marker, Issue #106 段 3).
	Warnings []Warning `json:"warnings,omitempty"`
}

// The reasons GitHub's changes are held (PushResult.Held).
const (
	HeldScope   = "scope"
	HeldAccount = "account"
	HeldPause   = "pause"
)

// GitHubHeldMessage is the line saying why GitHub's changes wait (held, until RFC 3339 for
// a pause), in l; tokenFromGH: the token is gh's (how to add the scope). sync's output has
// an English copy (internal/cli/sync.go githubHeldLine): change both.
func GitHubHeldMessage(l i18n.Lang, held, until string, tokenFromGH bool) string {
	switch held {
	case HeldScope:
		w := tHeldScope.In(l)
		if tokenFromGH {
			w = tHeldScopeGH.F(l, w)
		}
		return w
	case HeldAccount:
		return tHeldAccount.In(l)
	case HeldPause:
		if t, err := time.Parse(time.RFC3339, until); err == nil {
			return tHeldPause.F(l, t.Local().Format("15:04"))
		}
	}
	return ""
}
