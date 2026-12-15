package app

import (
	"context"
	"errors"
	"strconv"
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
	// DeskRefTargets is what desk gids ids are linked as (Issue #263, design 3.2): itself
	// while the desk task is on the desk and not sent, the Asana gid it was sent as, or
	// missing (sent to GitHub, not on the desk): not linked.
	DeskRefTargets(ctx context.Context, ids []string) (map[string]string, error)
	// SetGitHubRefs writes pull request pullID's links read from its text, only if it is
	// still at version (as GitHubOpenRefs read it): else another process saved it since.
	SetGitHubRefs(ctx context.Context, pullID, version string, tasks []string, open bool, askedAt string, now time.Time) error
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
//     one sync, each once for a pull request's updated_at (the rest at the next sync);
//     else, or when Asana cannot be reached, as found before;
//   - a candidate (from a branch name) only as found before, never asked;
//   - a desk task (Issue #263, design 3.2) as DeskRefTargets says: itself on the desk, the
//     Asana task it was sent as once the Asana cache has it, else (sent to GitHub, not on
//     the desk) never. It is linked whoever wrote the pull request, as a gid is: the
//     outsider's mark and unlinking by hand are the guard.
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
	var gids, deskIDs []string
	for _, p := range open {
		for _, r := range p.Refs {
			switch {
			case r.DeskID != "":
				deskIDs = append(deskIDs, r.DeskID)
			case r.TaskGID != "":
				gids = append(gids, r.TaskGID)
			}
		}
	}
	desks := map[string]string{}
	if len(deskIDs) > 0 {
		if desks, err = l.St.DeskRefTargets(ctx, deskIDs); err != nil {
			return 0, err
		}
		for id, to := range desks {
			if to != id { // sent to Asana: linked once the cache has the task
				gids = append(gids, to)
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
		// How far Asana was asked about this pull request's custom IDs at its updated_at:
		// those asked are not asked again until the pull request changes; the next ones are
		// asked from there (a pull request with more than MaxCustomIDAsks goes on next time).
		done, from := askedProgress(p.RefsAskedAt, p.UpdatedAt)
		progress, going, customs := from, true, 0
		for _, r := range p.Refs {
			switch {
			case r.DeskID != "":
				switch to, ok := desks[r.DeskID]; {
				case !ok: // sent to GitHub, or not on the desk: never linked
				case to == r.DeskID || cached[to]:
					add(to)
				default:
					unresolved = true // sent to Asana: the task may come with an Asana sync
				}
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
				i := customs
				customs++
				if done || i < from { // asked already: found (then known) or unknown to Asana
					add(l.knownCustomID(ctx, r.CustomID))
					continue
				}
				if find == nil || asks == 0 {
					if g := l.knownCustomID(ctx, r.CustomID); g != "" {
						add(g)
					} else {
						unresolved = true
					}
					going = false
					continue
				}
				asks--
				g, err := find.TaskByCustomID(ctx, r.CustomID)
				switch {
				case err == nil, errors.Is(err, readmodel.ErrNotFound): // not found: not asked again until the pull request changes
					add(g)
					if going {
						progress = i + 1
					}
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
					going = false
				}
			}
		}
		askedAt := ""
		switch {
		case done || customs == 0:
		case progress == customs:
			askedAt = p.UpdatedAt
		case progress > from:
			askedAt = p.UpdatedAt + "#" + strconv.Itoa(progress)
		}
		if err := l.St.SetGitHubRefs(ctx, p.ID, p.Version, tasks, unresolved, askedAt, now()); err != nil {
			return links, err
		}
		links += len(tasks)
	}
	return links, asanaErr
}

// askedProgress reads refs_asked_at: done when every custom ID was asked at updated_at
// ("<updated_at>"), else how many were ("<updated_at>#<n>"; 0 for another updated_at).
func askedProgress(askedAt, updatedAt string) (done bool, n int) {
	at, count, partial := strings.Cut(askedAt, "#")
	if at != updatedAt || askedAt == "" {
		return false, 0
	}
	if !partial {
		return true, 0
	}
	n, err := strconv.Atoi(count)
	if err != nil || n < 0 {
		return false, 0
	}
	return false, n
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
