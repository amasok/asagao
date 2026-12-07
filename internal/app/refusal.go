package app

import (
	"context"
	"errors"
	"net"
	"net/http"
	"net/url"

	"github.com/amasok/asagao/internal/asana/model"
	"github.com/amasok/asagao/internal/audit"
	"github.com/amasok/asagao/internal/domain/outbox"
	"github.com/amasok/asagao/internal/readmodel"
)

// RefusalCode is the reason code of a refused line (Issue #190, design-record.md 2.3) for
// err, the error a tool that writes to Asana or GitHub ended with before it wrote anything.
func RefusalCode(err error) string {
	switch {
	case errors.Is(err, ErrAgentSendOff):
		return audit.ReasonAgentSendOff
	case errors.Is(err, ErrCommentConfirm), errors.Is(err, ErrFieldConfirm), errors.Is(err, ErrConfirmRequired),
		errors.Is(err, readmodel.ErrCommentChanged):
		return audit.ReasonConfirmMismatch
	case IsPlanUnavailable(err):
		return audit.ReasonPlan
	case errors.Is(err, readmodel.ErrOffline), errors.Is(err, ErrNeverConnects):
		return audit.ReasonOffline
	case errors.Is(err, readmodel.ErrNotFound), errors.Is(err, readmodel.ErrGitHubItemGone):
		return audit.ReasonNotFound
	case errors.Is(err, ErrGitHubTitleTooLong), errors.Is(err, ErrGitHubNotesTooLong), errors.Is(err, ErrGitHubBodyTooLong),
		errors.Is(err, ErrGitHubTooMany), errors.Is(err, readmodel.ErrDeskFull):
		return audit.ReasonTooLarge
	case errors.Is(err, readmodel.ErrAmbiguous), errors.Is(err, readmodel.ErrSectionWithoutProject),
		errors.Is(err, outbox.ErrNotAsanaInOutbox), errors.Is(err, ErrGitHubBadValue),
		errors.Is(err, ErrGitHubUnknownField), errors.Is(err, ErrGitHubUnknownOption), errors.Is(err, ErrGitHubFieldNotKind):
		return audit.ReasonInvalidArgument
	}
	return audit.ReasonOther
}

// SendFailCode is the reason code of the failed result line of a write sent to Asana at
// once, not through the outbox (Issue #190, design-record.md 2.2), for err, the error it
// ended with: offline when Asana was not reached (no client, the offline mode, a request
// that could not be sent), rejected when Asana refused it (4xx but 429), else other (a
// cancelled request included: it may have reached Asana).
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
	var netErr net.Error
	var urlErr *url.Error
	var noToken interface{ RequestNotSent() bool }
	switch {
	case errors.Is(err, readmodel.ErrOffline), errors.Is(err, ErrNeverConnects),
		errors.As(err, &netErr), errors.As(err, &urlErr),
		errors.As(err, &noToken) && noToken.RequestNotSent():
		return audit.ReasonOffline
	}
	return audit.ReasonOther
}
