package ghsync

import (
	"context"
	"errors"
	"strings"
	"time"

	ghmodel "github.com/amasok/asagao/internal/github/model"
	"github.com/amasok/asagao/internal/readmodel"
)

// DetailsInterval is how often one pull request's details are fetched at most (design 4
// 章「詳細」): an agent asking again and again uses no more points.
const DetailsInterval = 60 * time.Second

// Details fetches pull request id's details (its review threads and the reviews' texts)
// into GitHub's cache, with the pull request itself (design 4 章「詳細」). It asks nothing
// when they were fetched less than DetailsInterval ago, while GitHub's sync pauses for the
// rate limit (*ghmodel.RateLimitedError), for a pull request not kept (nil: nothing to
// fetch), nor after a login since the connection (readmodel.ErrGitHubGeneration). One
// GitHub no longer shows is marked missing. A rate limit met records the pause.
func (p *Provider) Details(ctx context.Context, id string) error {
	gen, err := p.st.GitHubGeneration(ctx)
	if err != nil {
		return err
	}
	if gen != p.cfg.Generation {
		return readmodel.ErrGitHubGeneration
	}
	state, err := p.st.GitHubState(ctx)
	if err != nil {
		return err
	}
	now := p.cfg.Now()
	if until := parseTime(state[keyPausedUntil]); now.Before(until) {
		return &ghmodel.RateLimitedError{Until: until}
	}
	id = strings.TrimPrefix(id, "gh:")
	if strings.HasPrefix(id, "PVTI_") { // a project's item (Issue #105)
		return p.itemDetails(ctx, gen, state, now, id)
	}
	kept, at, err := p.st.GitHubDetailsFetchedAt(ctx, id)
	if err != nil || !kept {
		return err
	}
	if recent(at, now) || recent(parseTime(state[keyDetailsAsked+id]), now) {
		return nil
	}
	// The ask is recorded first, whatever comes of it: a pull request GitHub no longer
	// shows, or a failure, is not asked again sooner either (by any process).
	if err := p.st.SetGitHubState(ctx, gen, askedMarks(state, id, now)); err != nil {
		return err
	}
	got, err := p.c.PullDetails(ctx, id)
	if err != nil {
		if errors.Is(err, ghmodel.ErrPullNotFound) {
			if kept := state[keyViewerID]; got.Viewer.ID == "" || kept != "" && kept != got.Viewer.ID {
				return readmodel.ErrGitHubGeneration // another account: the next sync sees to it
			}
			_, err := p.st.SaveGitHub(ctx, gen, readmodel.GitHubSave{Missing: []string{id}, State: map[string]string{}}, now)
			return err
		}
		return p.detailsFailed(ctx, gen, now, fetchErr(err))
	}
	if kept := state[keyViewerID]; got.Viewer.ID == "" || kept != "" && kept != got.Viewer.ID {
		return readmodel.ErrGitHubGeneration
	}
	pr := got.Pull
	out := readmodel.PulledPR{Pull: pr, Refs: pullRefs(pr)}
	out.Body = "" // read for the references only
	if err := p.st.SaveGitHubDetails(ctx, gen, out, got.Details, now); err != nil {
		return err
	}
	if got.Rate.Known && got.Rate.Remaining < LowRemaining {
		return p.recordPause(ctx, gen, now, got.Rate.ResetAt)
	}
	return nil
}

// keyDetailsAsked + a pull request's node id is when its details were last asked of GitHub.
const keyDetailsAsked = "details_asked:"

// recent reports whether at is less than DetailsInterval before now (a clock gone back is
// not recent).
func recent(at, now time.Time) bool {
	return !at.IsZero() && now.Sub(at) < DetailsInterval && !now.Before(at)
}

// askedMarks are the state to write when pull request id's details are asked at now: its
// mark, and the other marks gone stale removed (they are kept no longer than they count).
func askedMarks(state map[string]string, id string, now time.Time) map[string]string {
	kv := map[string]string{keyDetailsAsked + id: now.UTC().Format(time.RFC3339)}
	for k, v := range state {
		if strings.HasPrefix(k, keyDetailsAsked) && k != keyDetailsAsked+id && !recent(parseTime(v), now) {
			kv[k] = ""
		}
	}
	return kv
}

// detailsFailed records the pause of a rate limit met (then returns it), else returns err.
func (p *Provider) detailsFailed(ctx context.Context, gen int64, now time.Time, err error) error {
	var rl *ghmodel.RateLimitedError
	if errors.As(err, &rl) {
		if perr := p.recordPause(ctx, gen, now, rl.Until); perr != nil {
			return perr
		}
	}
	return err
}

// recordPause pauses GitHub's sync and the details until until (capped as a sync's pause).
func (p *Provider) recordPause(ctx context.Context, gen int64, now, until time.Time) error {
	if until.IsZero() || until.Before(now) {
		until = now.Add(DefaultPause)
	}
	if until.After(now.Add(MaxPause)) {
		until = now.Add(MaxPause)
	}
	return p.st.SetGitHubState(ctx, gen, map[string]string{keyPausedUntil: until.UTC().Format(time.RFC3339)})
}
