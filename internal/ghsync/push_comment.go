package ghsync

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/amasok/asagao/internal/audit"
	"github.com/amasok/asagao/internal/domain/outbox"
	ghmodel "github.com/amasok/asagao/internal/github/model"
	"github.com/amasok/asagao/internal/readmodel"
)

// Sending comments on issues and pull requests (Issue #327, design-327.md 4 章). They count
// as creates (their bounds of a minute and an hour, the pauses, the account checked first),
// and one whose answer was lost is looked for by its marker before it is sent again. What
// GitHub refuses fails that comment only: not its project (writing in it is another right),
// not its item, and not the other changes (a token that may only write projects).

// CommentsPerSend is how many comments one send can look at: a page of 50 (the client's
// FindComments) for each of its reads but the one of whose the token is.
const CommentsPerSend = (PushReads - 1) * 50

func isComment(k outbox.Kind) bool { return k == outbox.KindGitHubAddComment }

// sendComment sends comment op. One on an issue whose earlier comment still waits (held in
// s.waits) waits too, for they would change places.
func (s *sender) sendComment(ctx context.Context, op outbox.Op) (stop bool, err error) {
	p, err := outbox.PayloadOf[outbox.GitHubAddComment](op)
	if err != nil {
		return false, nil // a newer version's: left as it is
	}
	if s.waits[p.Content] {
		return false, nil
	}
	if op.Verify {
		found, resend, stop, err := s.lookComment(ctx, op, p)
		if err != nil || stop {
			return stop, err
		}
		if found != nil {
			return s.commentMade(ctx, op)
		}
		if !resend {
			s.waits[p.Content] = true
			return false, nil
		}
	}
	if !s.mayCreate() { // the next send has it (no wait here)
		return true, nil
	}
	if stop, err := s.beforeWrite(ctx); err != nil || stop {
		return stop, err
	}
	at := time.Time{} // GitHub's time not known: none is kept (looked for to the end then)
	if !s.serverAt.IsZero() {
		at = s.serverNow()
	}
	ok, err := s.p.st.BeginGitHubCreate(ctx, op, at, s.now())
	if err != nil || !ok {
		s.waits[p.Content] = true // changed just now: the next send has it, before those after it
		return err != nil, err
	}
	_, err = s.p.c.AddComment(ctx, nodeID(p.Content), p.Body)
	s.wrote(true)
	if err != nil {
		return s.commentFailed(ctx, op, err)
	}
	s.set[keyPushNextPause] = ""
	return s.commentMade(ctx, op)
}

// commentMade records that GitHub has comment op.
func (s *sender) commentMade(ctx context.Context, op outbox.Op) (stop bool, err error) {
	if err := s.p.st.GitHubCommentMade(ctx, op.ID); err != nil {
		return true, err
	}
	if op.ApprovalID != "" {
		s.approvedSent(op, outbox.GitHubSetField{})
	}
	s.res.Sent++
	return false, nil
}

// lookComment looks for comment op (sent before without an answer) by its marker among the
// comments on its issue, the last updated first, from where the last look stopped. found:
// the one that bore it. resend: it is not there, and may be sent again: it was looked for
// from the newest to the end in this send (or back to two minutes before its first send, by
// GitHub's clock: a comment is not updated before it is made), a minute after it was last
// sent. A look that went on from an earlier one starts again from the newest next time: the
// comment may have appeared before where it went on. But once such looks saw more comments
// than one send can, none may ever get from the newest to the end in one send: the comment
// is failed, for the user to check (Issue #415).
func (s *sender) lookComment(ctx context.Context, op outbox.Op, p outbox.GitHubAddComment) (found *ghmodel.Found, resend, stop bool, err error) {
	marker := outbox.GitHubMarker(p.Marker)
	bound := parseTime(p.ServerAt)
	if !bound.IsZero() {
		bound = bound.Add(-LookBack)
	}
	cursor, seen := p.Cursor, p.Seen
	fromTop := cursor == ""
	again := func() error { return s.p.st.SetGitHubCreateLook(ctx, op.ID, "", 0) }
	for {
		if s.reads >= PushReads {
			return nil, false, false, s.p.st.SetGitHubCreateLook(ctx, op.ID, cursor, seen)
		}
		s.reads++
		page, err := s.p.c.FindComments(ctx, nodeID(p.Content), marker, cursor)
		if err != nil {
			switch errType(err) {
			case "NOT_FOUND", "FORBIDDEN", "INSUFFICIENT_SCOPES":
				// it can no longer be read: the user is told (a retry looks for it first)
				stop, err := s.commentFailed(ctx, op, readRefused{err})
				return nil, false, stop, err
			}
			e := s.stopped(err)
			if s.res.Held != "" || errors.Is(err, ghmodel.ErrUnauthorized) || !answered(err) {
				return nil, false, true, e
			}
			// GitHub answered, but not with the comments: this one waits (and those after it on
			// its issue), and the other changes go on
			s.res.Warnings = append(s.res.Warnings, warn(tCommentLook, outbox.GitHubRef(p.Repo, p.Number), gitHubMessage(err)))
			return nil, false, false, again()
		}
		if len(page.Found) > 0 {
			first := slices.MinFunc(page.Found, func(a, b ghmodel.Found) int { return a.CreatedAt.Compare(b.CreatedAt) })
			return &first, false, false, nil
		}
		cursor, seen = page.Cursor, seen+page.Seen
		if page.More && (bound.IsZero() || page.Oldest.IsZero() || !page.Oldest.Before(bound)) {
			continue
		}
		last := parseTime(op.LastSentAt)
		if last.IsZero() {
			last = parseTime(op.SentAt)
		}
		switch {
		case !last.IsZero() && s.now().Sub(last) < ResendAfter && !s.now().Before(last):
			return nil, false, false, again()
		case fromTop:
			return nil, true, false, nil
		case seen <= CommentsPerSend: // a look of its own may do: seen is kept, so that this ends
			return nil, false, false, s.p.st.SetGitHubCreateLook(ctx, op.ID, "", seen)
		}
		return nil, false, false, s.commentUnsure(ctx, op)
	}
}

// commentUnsure fails comment op, which may be on GitHub or not, and says so: it is not sent
// again by itself. Tried again, it is looked for from the newest.
func (s *sender) commentUnsure(ctx context.Context, op outbox.Op) error {
	if err := s.p.st.SetGitHubCreateLook(ctx, op.ID, "", 0); err != nil {
		return err
	}
	why := kept(tCommentUnsure)
	if err := s.p.st.MarkGitHubOpFailed(withFailCode(ctx, audit.ReasonAmbiguous), op.ID, why); err != nil {
		return err
	}
	s.res.Failed++
	if op.ApprovalID == "" {
		return nil
	}
	return s.failApproval(ctx, op, why) // (not failOp's reason: GitHub refused nothing)
}

// answered reports whether err is an answer of GitHub's (its APIError), not a request that
// did not get through.
func answered(err error) bool {
	var e interface{ GraphQLType() string }
	return errors.As(err, &e)
}

// readRefused is GitHub's refusal of a look, handled as a refusal of the comment.
type readRefused struct{ error }

func (e readRefused) Unwrap() error  { return e.error }
func (e readRefused) Answered() bool { return true }

// commentFailed handles a comment GitHub did not answer as asked: a pause, the token
// refused, a refusal (that comment failed, saying why), or no answer (verify: looked for
// before it is sent again).
func (s *sender) commentFailed(ctx context.Context, op outbox.Op, err error) (stop bool, _ error) {
	var rl *ghmodel.RateLimitedError
	switch {
	case errors.As(err, &rl):
		s.pause(rl.Until)
		return true, s.p.st.ReleaseGitHubOp(ctx, op.ID)
	case secondaryLimit(err):
		wait, _ := time.ParseDuration(s.get(keyPushNextPause))
		if wait <= 0 {
			wait = SecondaryPause
		}
		s.pause(s.now().Add(wait))
		s.set[keyPushNextPause] = min(2*wait, MaxSecondaryWait).String()
		return true, s.p.st.ReleaseGitHubOp(ctx, op.ID)
	case errors.Is(err, ghmodel.ErrUnauthorized):
		if e := s.p.st.ReleaseGitHubOp(ctx, op.ID); e != nil {
			return true, e
		}
		return true, fmt.Errorf("%w: %w", readmodel.ErrTokenRefused, err)
	case refused(err) || errType(err) == "INSUFFICIENT_SCOPES":
		why := kept(tRefusedBy, gitHubMessage(err))
		switch {
		case errType(err) == "INSUFFICIENT_SCOPES" && s.p.cfg.TokenFromGH:
			why = kept(tNoCommentScopeGH)
		case errType(err) == "INSUFFICIENT_SCOPES":
			why = kept(tNoCommentScope)
		case errType(err) == "NOT_FOUND":
			why = kept(tNotFoundBy, gitHubMessage(err))
		case strings.Contains(strings.ToLower(err.Error()), "saml"):
			why = kept(tSAML)
		}
		if err := s.failOp(ctx, op, why); err != nil {
			return true, err
		}
		s.res.Failed++
		return false, nil
	}
	if e := s.p.st.MarkGitHubOpVerify(ctx, op.ID, kept(tNoAnswer)); e != nil {
		return true, e
	}
	return true, s.stopped(err)
}
