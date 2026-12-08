package app

import (
	"context"

	"github.com/amasok/asagao/internal/domain/gid"
)

// PushGitHub sends GitHub's queued changes now (the outbox's place='github' entries),
// connecting through r, for the three entry points after a change of GitHub's fields or a
// retry of one. Failing to send is reported (PushReport), not an error.
func (p PushNow) PushGitHub(ctx context.Context, r *Remote) PushReport {
	return p.Run(ctx, func(ctx context.Context) (Pusher, error) {
		return r.Pusher(ctx, gid.PlaceGitHub)
	}, PushTarget{})
}

// GitHubAllSent says whether a GitHub push (PushGitHub) sent everything queued: nothing
// held back, left, in conflict, failed or discarded.
func (rep PushReport) GitHubAllSent() bool {
	res := rep.Result
	return res != nil && rep.Err == nil && res.Held == "" && res.Remaining == 0 && res.Conflicts == 0 &&
		res.Failed == 0 && len(res.Discarded) == 0
}

// GitHubLeft says whether a GitHub push left changes worth sending again soon: another
// asagao was sending, or changes remain that were not held back (e.g. queued while it ran).
func (rep PushReport) GitHubLeft() bool {
	return rep.Outcome == PushBusy ||
		rep.Err == nil && rep.Result != nil && rep.Result.Held == "" && rep.Result.Remaining > 0
}
