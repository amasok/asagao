package readmodel

import (
	"errors"
	"time"
)

// GitHubAccount is the account a GitHub token belongs to (its viewer, Issue #104).
type GitHubAccount struct {
	ID    string // the node id
	Login string
}

// ErrTokenRefused is a service refusing the token it was sent (401): wrong, expired or
// revoked. Of GitHub for now (#104).
var ErrTokenRefused = errors.New("the token was refused")

// WaitError is a service asking to wait until Until before asking again (a rate limit).
type WaitError struct{ Until time.Time }

func (e *WaitError) Error() string { return "rate limited until " + e.Until.Format(time.RFC3339) }
