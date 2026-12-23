package app

import (
	"context"
	"errors"
	"net"
	"net/http"

	"github.com/amasok/asagao/internal/asana/model"
	"github.com/amasok/asagao/internal/audit"
	"github.com/amasok/asagao/internal/domain/outbox"
	"github.com/amasok/asagao/internal/readmodel"
)

// ErrWriteNotAllowed is a write the entry point was not allowed to make (`asagao mcp
// --allow-write`, Issue #188): nothing was written. The entry point's error wraps it and
// says what is allowed.
var ErrWriteNotAllowed = errors.New("this write is not allowed (--allow-write)")

// RefusalCode is the reason code of a refused line (Issue #190, design-record.md 2.3) for
// err, the error a tool that writes to Asana or GitHub ended with before it wrote anything.
func RefusalCode(err error) string {
	switch {
	case errors.Is(err, ErrWriteNotAllowed):
		return audit.ReasonNotAllowed
	case errors.Is(err, readmodel.ErrPullOnly): // a server that sends nothing (Issue #272)
		return audit.ReasonPullOnly
	case errors.Is(err, readmodel.ErrToolNotListed): // asagao mcp --tools (Issue #314)
		return audit.ReasonToolNotListed
	case errors.Is(err, ErrAgentSendOff):
		return audit.ReasonAgentSendOff
	case errors.Is(err, ErrCommentConfirm), errors.Is(err, ErrFieldConfirm), errors.Is(err, ErrConfirmRequired),
		errors.Is(err, readmodel.ErrCommentChanged):
		return audit.ReasonConfirmMismatch
	case IsPlanUnavailable(err):
		return audit.ReasonPlan
	case neverLeft(err):
		// stopped before connecting (no login, no connection made): one refused line,
		// offline, as a write that stopped in the port would say (Issue #202)
		return audit.ReasonOffline
	case errors.Is(err, readmodel.ErrNotFound), errors.Is(err, readmodel.ErrGitHubItemGone):
		return audit.ReasonNotFound
	case errors.Is(err, ErrGitHubTitleTooLong), errors.Is(err, ErrGitHubNotesTooLong), errors.Is(err, ErrGitHubBodyTooLong),
		errors.Is(err, ErrGitHubTooMany), errors.Is(err, readmodel.ErrDeskFull), errors.Is(err, outbox.ErrGitHubCommentLong):
		return audit.ReasonTooLarge
	case errors.Is(err, readmodel.ErrAmbiguous), errors.Is(err, readmodel.ErrSectionWithoutProject),
		errors.Is(err, outbox.ErrNotAsanaInOutbox), errors.Is(err, ErrGitHubBadValue),
		errors.Is(err, outbox.ErrGitHubCommentEmpty), errors.Is(err, outbox.ErrGitHubCommentControl),
		errors.Is(err, readmodel.ErrGitHubDraftComment), errors.Is(err, ErrGitHubCommentItem), errors.Is(err, ErrGitHubCommentHides),
		errors.Is(err, ErrGitHubUnknownField), errors.Is(err, ErrGitHubUnknownOption), errors.Is(err, ErrGitHubFieldNotKind):
		return audit.ReasonInvalidArgument
	}
	return audit.ReasonOther
}

// SendFailCode is the reason code of the failed result line of a write sent to Asana at
// once, not through the outbox (Issue #190, design-record.md 2.2), for err, the error it
// ended with: offline when the request never left (no client, the offline mode, no token,
// no connection made, the name not found), rejected when Asana refused it (4xx but 429),
// else other (a cancelled request or a connection lost after sending included: it may
// have reached Asana).
func SendFailCode(err error) string {
	if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return audit.ReasonOther
	}
	var apiErr *model.Error
	if errors.As(err, &apiErr) {
		if apiErr.Status >= 400 && apiErr.Status < 500 && apiErr.Status != http.StatusTooManyRequests {
			return audit.ReasonRejected
		}
		return audit.ReasonOther
	}
	if neverLeft(err) {
		return audit.ReasonOffline
	}
	// a connection lost after the request left (reset, a read that timed out) may have
	// been applied: not offline
	return audit.ReasonOther
}

// neverLeft reports whether err stopped a write before its request left: no client, the
// offline mode, no login or no token, no connection made, the name not found. Asana has
// nothing of it.
func neverLeft(err error) bool {
	var opErr *net.OpError
	var dnsErr *net.DNSError
	var noToken interface{ RequestNotSent() bool }
	return errors.Is(err, readmodel.ErrOffline) || errors.Is(err, ErrNeverConnects) ||
		errors.Is(err, readmodel.ErrNotLoggedIn) || errors.Is(err, readmodel.ErrLoginReplaced) ||
		errors.As(err, &noToken) && noToken.RequestNotSent() ||
		errors.As(err, &opErr) && (opErr.Op == "dial" || opErr.Op == "proxyconnect") ||
		errors.As(err, &dnsErr)
}
