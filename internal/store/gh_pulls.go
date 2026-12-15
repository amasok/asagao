package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/amasok/asagao/internal/domain/gid"
	ghmodel "github.com/amasok/asagao/internal/github/model"
	"github.com/amasok/asagao/internal/readmodel"
	"github.com/amasok/asagao/internal/termsafe"
)

// The pull requests GitHub's sync fetched (gh_pulls, Issue #104, design 4・5 章).

// SaveGitHub writes what one GitHub sync fetched (readmodel.GitHubSave) in one transaction,
// at generation gen: a login or logout since (another generation) is
// readmodel.ErrGitHubGeneration, and nothing is written. With ResetFirst, GitHub's cache is
// emptied first and the generation moves on; the generation after is returned.
func (s *Store) SaveGitHub(ctx context.Context, gen int64, w readmodel.GitHubSave, now time.Time) (int64, error) {
	err := s.tx(ctx, func(tx *sql.Tx) error {
		if err := checkGitHubGenerationTx(ctx, tx, gen); err != nil {
			return err
		}
		if w.ResetFirst {
			var err error
			if gen, _, err = s.resetGitHubTx(ctx, tx, true, now); err != nil {
				return err
			}
		}
		// To the nanosecond: resolving writes only over the row it read (SetGitHubRefs).
		at := now.UTC().Format(time.RFC3339Nano)
		for _, p := range w.Pulls {
			if err := savePullTx(ctx, tx, p, at); err != nil {
				return err
			}
		}
		for _, id := range w.Missing {
			// A row for one not kept (linked by hand, the cache emptied since, then gone
			// from GitHub), so that it can be shown as missing.
			if _, err := tx.ExecContext(ctx, `INSERT INTO gh_pulls(id, repo, number, missing, fetched_at) VALUES(?, '', 0, 1, ?)
				ON CONFLICT(id) DO UPDATE SET missing = 1`, ghID(id), at); err != nil {
				return err
			}
		}
		if err := setGitHubStateTx(ctx, tx, w.State); err != nil {
			return err
		}
		if w.Projects != nil {
			if err := saveGitHubProjectsTx(ctx, tx, w.Projects, at); err != nil {
				return err
			}
		}
		if !w.PruneBefore.IsZero() {
			// Not what this sync fetched: it is resolved after the save.
			if _, err := tx.ExecContext(ctx, `DELETE FROM gh_pulls WHERE updated_at < ? AND fetched_at <> ? AND id NOT IN
				(SELECT l.src_id FROM item_links l WHERE `+shownLink+`)`,
				w.PruneBefore.UTC().Format(time.RFC3339), at); err != nil {
				return err
			}
		}
		return nil
	})
	return gen, err
}

// GitHubPullOf is the id ("gh:…") of the pull request spec names in GitHub's cache: by its
// id, or its repository (whatever its case) and number. readmodel.ErrNotFound when it is
// not kept (or kept only as missing on GitHub, without its repository).
func (s *Store) GitHubPullOf(ctx context.Context, spec readmodel.PullSpec) (string, error) {
	var id string
	var err error
	if spec.ID != "" {
		err = s.db.QueryRowContext(ctx, "SELECT id FROM gh_pulls WHERE id = ? AND repo <> ''", ghID(spec.ID)).Scan(&id)
	} else {
		err = s.db.QueryRowContext(ctx, "SELECT id FROM gh_pulls WHERE repo = ? COLLATE NOCASE AND number = ? ORDER BY fetched_at DESC LIMIT 1",
			spec.Repo, spec.Number).Scan(&id)
	}
	if errors.Is(err, sql.ErrNoRows) {
		return "", readmodel.ErrNotFound
	}
	return id, err
}

// GitHubPullBrief is pull request id as GitHub's cache keeps it, with the token's login
// (gh_state viewer_login): only its id when it is not kept, or kept only as missing.
func (s *Store) GitHubPullBrief(ctx context.Context, id string) (readmodel.PullBrief, error) {
	b := readmodel.PullBrief{ID: ghID(id)}
	err := s.db.QueryRowContext(ctx, `SELECT repo, number, title, author, author_association,
		COALESCE((SELECT value FROM gh_state WHERE key = 'viewer_login'), '') FROM gh_pulls WHERE id = ? AND repo <> ''`, b.ID).
		Scan(&b.Repo, &b.Number, &b.Title, &b.Author, &b.AuthorAssociation, &b.Viewer)
	if errors.Is(err, sql.ErrNoRows) {
		return readmodel.PullBrief{ID: b.ID}, nil
	}
	return b, err
}

func ghID(nodeID string) string {
	if strings.HasPrefix(nodeID, "gh:") {
		return nodeID
	}
	return "gh:" + nodeID
}

// savePullTx writes one pull request. One without references is written only when it is
// kept already or linked (nothing could link it otherwise); its links read from the text go.
// Its references marked open (to resolve) when they are new or changed.
func savePullTx(ctx context.Context, tx *sql.Tx, p readmodel.PulledPR, at string) error {
	id := ghID(p.ID)
	refs := p.Refs
	if refs == nil {
		refs = []readmodel.PullRef{}
	}
	refsJSON, err := json.Marshal(refs)
	if err != nil {
		return err
	}
	var oldRefs string
	err = tx.QueryRowContext(ctx, "SELECT refs FROM gh_pulls WHERE id = ?", id).Scan(&oldRefs)
	exists := err == nil
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	if !exists && len(p.Refs) == 0 {
		linked, err := activeLinksTx(ctx, tx, id)
		if err != nil {
			return err
		}
		if linked == 0 {
			return nil
		}
	}
	open := 0
	if len(p.Refs) > 0 && (!exists || !sameRefs(oldRefs, refs)) {
		open = 1
	}
	reviews := p.Reviews
	if reviews == nil {
		reviews = []ghmodel.Review{}
	}
	requests := p.Requests
	if requests == nil {
		requests = []ghmodel.Request{}
	}
	rj, err := json.Marshal(reviews)
	if err != nil {
		return err
	}
	qj, err := json.Marshal(requests)
	if err != nil {
		return err
	}
	keepOpen := "refs_open = excluded.refs_open"
	if len(p.Refs) > 0 && open == 0 {
		keepOpen = "refs_open = gh_pulls.refs_open" // the same references: as resolved as before
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO gh_pulls(id, repo, number, title, author, author_association, head_ref, state,
			review_decision, reviews, requests, unresolved, ci, refs, refs_open, missing, updated_at, fetched_at)
		VALUES(?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, 0, ?, ?)
		ON CONFLICT(id) DO UPDATE SET repo = excluded.repo, number = excluded.number, title = excluded.title,
			author = excluded.author, author_association = excluded.author_association, head_ref = excluded.head_ref,
			state = excluded.state, review_decision = excluded.review_decision, reviews = excluded.reviews,
			requests = excluded.requests, unresolved = excluded.unresolved, ci = excluded.ci, refs = excluded.refs,
			`+keepOpen+`, missing = 0, updated_at = excluded.updated_at, fetched_at = excluded.fetched_at`,
		id, p.Repo, p.Number, p.Title, p.Author, p.AuthorAssociation, p.HeadRef, p.State, p.ReviewDecision,
		string(rj), string(qj), p.Unresolved, p.CI, string(refsJSON), open, p.UpdatedAt.UTC().Format(time.RFC3339), at)
	if err != nil {
		return err
	}
	if len(p.Refs) == 0 {
		return replaceRefsTx(ctx, tx, id, nil, nil, at) // its references are gone: so are its links from the text
	}
	return nil
}

// SetGitHubRefs writes what resolving pull request pullID's references gave: its links read
// from the text become exactly tasks (Asana gids and desk gids, which are resolved again in
// the transaction; the links to the desk tasks its references still hold stay: see
// replaceRefsTx, design 3.3); open says some reference is still unresolved (tried
// again at the next sync); askedAt, when not "", is the pull request's updated_at when Asana
// was asked for its custom IDs (and how far: "<updated_at>#<n>"). It writes only over the
// row as resolving read it (version, its fetched_at): a pull request saved since by another
// process, or no longer kept (GitHub's cache emptied), is left alone, for the next sync.
func (s *Store) SetGitHubRefs(ctx context.Context, pullID, version string, tasks []string, open bool, askedAt string, now time.Time) error {
	return s.tx(ctx, func(tx *sql.Tx) error {
		var refs string
		err := tx.QueryRowContext(ctx, "SELECT refs FROM gh_pulls WHERE id = ? AND fetched_at = ?", pullID, version).Scan(&refs)
		if errors.Is(err, sql.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		if err := replaceRefsTx(ctx, tx, pullID, tasks, deskRefsOf(refs), now.UTC().Format(time.RFC3339)); err != nil {
			return err
		}
		o := 0
		if open {
			o = 1
		}
		if askedAt != "" {
			_, err := tx.ExecContext(ctx, "UPDATE gh_pulls SET refs_open = ?, refs_asked_at = ? WHERE id = ?", o, askedAt, pullID)
			return err
		}
		_, err = tx.ExecContext(ctx, "UPDATE gh_pulls SET refs_open = ? WHERE id = ?", o, pullID)
		return err
	})
}

// deskRefsOf is the desk gids of a pull request's references as kept (gh_pulls.refs): their
// links read from the text stay while the text holds them (replaceRefsTx). A broken row
// holds none.
func deskRefsOf(refs string) []string {
	var rs []readmodel.PullRef
	if err := json.Unmarshal([]byte(refs), &rs); err != nil {
		return nil
	}
	var out []string
	for _, r := range rs {
		if gid.IsDesk(r.DeskID) {
			out = append(out, r.DeskID)
		}
	}
	return out
}

func sameRefs(old string, refs []readmodel.PullRef) bool {
	var o []readmodel.PullRef
	if err := json.Unmarshal([]byte(old), &o); err != nil {
		return false
	}
	return slices.Equal(o, refs)
}

// GitHubPullsToRefetch are the node ids (without "gh:") of the pull requests with an active
// link that are not kept, are a draft or open, or were missing: fetched again at every
// sync, wherever they are (CI does not move a pull request's updatedAt; a pull request not
// to be seen may be again, after a SAML approval).
func (s *Store) GitHubPullsToRefetch(ctx context.Context) ([]string, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT DISTINCT l.src_id FROM item_links l LEFT JOIN gh_pulls p ON p.id = l.src_id
		WHERE `+shownLink+` AND (p.id IS NULL OR p.state IN ('draft', 'open') OR p.missing = 1)
		ORDER BY l.src_id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		if rest, ok := strings.CutPrefix(id, "gh:"); ok {
			out = append(out, rest)
		}
	}
	return out, rows.Err()
}

// GitHubOpenRefs are the pull requests whose references are not all resolved yet.
func (s *Store) GitHubOpenRefs(ctx context.Context) ([]readmodel.PullRefs, error) {
	rows, err := s.db.QueryContext(ctx, "SELECT id, refs, updated_at, refs_asked_at, fetched_at FROM gh_pulls WHERE refs_open = 1 ORDER BY updated_at DESC, id")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []readmodel.PullRefs
	for rows.Next() {
		var p readmodel.PullRefs
		var refs string
		if err := rows.Scan(&p.ID, &refs, &p.UpdatedAt, &p.RefsAskedAt, &p.Version); err != nil {
			return nil, err
		}
		if err := termsafe.Unmarshal([]byte(refs), &p.Refs); err != nil {
			continue // a broken row: left for the next fetch to write again
		}
		out = append(out, p)
	}
	return out, rows.Err()
}
