package app

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/amasok/asagao/internal/asana/model"
	"github.com/amasok/asagao/internal/readmodel"
)

// MaxCustomIDAsks is how many custom IDs one sync asks Asana for, to resolve the pull
// requests' references (design 3 章「解決」): a pull request writing many cannot use up the
// user's Asana rate limit.
const MaxCustomIDAsks = 20

// PullLinkStore is GitHub's cache and the Asana cache as resolving reads and writes them
// (*store.Store).
type PullLinkStore interface {
	GitHubOpenRefs(ctx context.Context) ([]readmodel.PullRefs, error)
	CachedTasks(ctx context.Context, gids []string) (map[string]bool, error)
	CustomIDTaskGID(ctx context.Context, customID string) (string, error)
	SetGitHubRefs(ctx context.Context, pullID string, tasks []string, open bool, askedAt string, now time.Time) error
}

// PullLinks links the pull requests of the places to the Asana tasks they refer to.
type PullLinks struct {
	St  PullLinkStore
	Now func() time.Time // nil: time.Now
}

// Resolve resolves the references of the pull requests not all resolved yet (refs_open)
// and links them (origin "text"), after every sync (design 3 章「解決」):
//   - a gid is linked only when the task is in the Asana cache (a ten-digit number in a
//     branch name or a timestamp is no task);
//   - a custom ID is asked of Asana (find; nil when offline), at most MaxCustomIDAsks in
//     one sync, and for a pull request only when it changed since it was last asked;
//     else, or when Asana cannot be reached, as found before;
//   - a candidate (from a branch name) only as found before, never asked.
//
// A pull request with a reference that may still resolve is tried again at the next sync.
// It returns how many links the resolved pull requests have, and Asana's failure (for a
// warning: what could be resolved was).
func (l PullLinks) Resolve(ctx context.Context, find CustomIDFinder) (int, error) {
	if l.St == nil {
		return 0, nil
	}
	now := time.Now
	if l.Now != nil {
		now = l.Now
	}
	open, err := l.St.GitHubOpenRefs(ctx)
	if err != nil || len(open) == 0 {
		return 0, err
	}
	var gids []string
	for _, p := range open {
		for _, r := range p.Refs {
			if r.TaskGID != "" {
				gids = append(gids, r.TaskGID)
			}
		}
	}
	cached, err := l.St.CachedTasks(ctx, gids)
	if err != nil {
		return 0, err
	}
	asks := MaxCustomIDAsks
	links := 0
	var asanaErr error
	for _, p := range open {
		var tasks []string
		seen := map[string]bool{}
		add := func(g string) {
			if g != "" && !seen[g] {
				seen[g] = true
				tasks = append(tasks, g)
			}
		}
		unresolved := false
		mayAsk := p.RefsAskedAt != p.UpdatedAt // changed since Asana was last asked
		askedAll := true
		asked := false
		for _, r := range p.Refs {
			switch {
			case r.TaskGID != "":
				if cached[r.TaskGID] {
					add(r.TaskGID)
				} else {
					unresolved = true // the task may come with an Asana sync
				}
			case r.Candidate:
				if g := l.knownCustomID(ctx, r.CustomID); g != "" {
					add(g)
				} else {
					unresolved = true
				}
			case r.CustomID != "":
				if !mayAsk || find == nil || asks == 0 {
					if g := l.knownCustomID(ctx, r.CustomID); g != "" {
						add(g)
					} else if mayAsk {
						unresolved, askedAll = true, false
					}
					continue
				}
				asks--
				g, err := find.TaskByCustomID(ctx, r.CustomID)
				switch {
				case err == nil:
					add(g)
					asked = true
				case errors.Is(err, readmodel.ErrNotFound):
					asked = true // Asana does not know it: not asked again until the pull request changes
				default:
					asanaErr = err
					var apiErr *model.Error
					if !errors.As(err, &apiErr) {
						find = nil // Asana not reached: not asked for the others
					}
					if g := l.knownCustomID(ctx, r.CustomID); g != "" {
						add(g)
					} else {
						unresolved = true
					}
					askedAll = false
				}
			}
		}
		askedAt := ""
		if asked && askedAll {
			askedAt = p.UpdatedAt
		}
		if err := l.St.SetGitHubRefs(ctx, p.ID, tasks, unresolved, askedAt, now()); err != nil {
			return links, err
		}
		links += len(tasks)
	}
	return links, asanaErr
}

// knownCustomID is the task found before for a custom ID, as written or in capitals.
func (l PullLinks) knownCustomID(ctx context.Context, id string) string {
	for _, k := range []string{id, strings.ToUpper(id)} {
		if g, err := l.St.CustomIDTaskGID(ctx, k); err == nil && g != "" {
			return g
		}
	}
	return ""
}
