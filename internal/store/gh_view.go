package store

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"github.com/amasok/asagao/internal/domain/desk"
	"github.com/amasok/asagao/internal/domain/pullreq"
	ghmodel "github.com/amasok/asagao/internal/github/model"
	"github.com/amasok/asagao/internal/readmodel"
	"github.com/amasok/asagao/internal/termsafe"
)

// The pull requests as they are shown (Issue #104, design 7 章): read from GitHub's cache
// and the links, in one query for a list's rows.

// The keys of gh_state the provider writes and the view reads.
const (
	keyGHAskedAt      = "fetched_at"
	keyGHSyncedAt     = "synced_at"
	keyGHLastError    = "last_error"
	keyGHLoginProblem = "login_problem"
	keyGHPausedUntil  = "paused_until"
	keyGHViewerLogin  = "viewer_login"
)

// GitHubView is the state of GitHub's provider as a pull request's section shows it.
func (s *Store) GitHubView(ctx context.Context) (readmodel.GitHubView, error) {
	st, err := s.GitHubState(ctx)
	if err != nil {
		return readmodel.GitHubView{}, err
	}
	v := readmodel.GitHubView{
		InUse:        st[keyLoggedIn] != "", // (gh's token: the app says, from the settings)
		SyncedAt:     parseStateTime(st[keyGHSyncedAt]),
		AskedAt:      parseStateTime(st[keyGHAskedAt]),
		Error:        st[keyGHLastError],
		LoginProblem: st[keyGHLoginProblem] != "",
		PausedUntil:  parseStateTime(st[keyGHPausedUntil]),
	}
	return v, nil
}

func parseStateTime(s string) time.Time {
	t, err := time.Parse(time.RFC3339, s)
	if err != nil {
		return time.Time{}
	}
	return t
}

// pullColumns are a pull request's columns as pullSummary scans them, of gh_pulls p (a
// LEFT JOIN: NULL when it is not kept).
const pullColumns = `p.id IS NULL, COALESCE(p.repo, ''), COALESCE(p.number, 0), COALESCE(p.title, ''), COALESCE(p.author, ''),
	COALESCE(p.author_association, ''), COALESCE(p.head_ref, ''), COALESCE(p.state, ''), COALESCE(p.review_decision, ''),
	COALESCE(p.reviews, '[]'), COALESCE(p.requests, '[]'), COALESCE(p.unresolved, 0), COALESCE(p.ci, ''),
	COALESCE(p.missing, 0), COALESCE(p.updated_at, ''), COALESCE(p.fetched_at, '')`

type scanner interface{ Scan(dest ...any) error }

// scanPull reads pullColumns into b (b.ID set already).
func scanPull(row scanner, b *readmodel.PullSummary, extra ...any) error {
	var none bool
	var missing int
	var reviews, requests string
	dest := append([]any{&none, &b.Repo, &b.Number, &b.Title, &b.Author, &b.AuthorAssociation, &b.Branch, &b.State,
		&b.ReviewDecision, &reviews, &requests, &b.UnresolvedThreads, &b.CI, &missing, &b.UpdatedAt, &b.FetchedAt}, extra...)
	if err := row.Scan(dest...); err != nil {
		return err
	}
	finishPull(b, none, missing == 1, reviews, requests)
	return nil
}

func finishPull(b *readmodel.PullSummary, none, missing bool, reviews, requests string) {
	b.Pending = none
	b.Missing = missing
	b.Reviews, b.Requested = []ghmodel.Review{}, []ghmodel.Request{}
	if err := termsafe.Unmarshal([]byte(reviews), &b.Reviews); err != nil || b.Reviews == nil {
		b.Reviews = []ghmodel.Review{}
	}
	for i := range b.Reviews {
		r := &b.Reviews[i]
		r.External = pullreq.IsExternal(r.Author, r.AuthorAssociation, b.Viewer)
	}
	if err := termsafe.Unmarshal([]byte(requests), &b.Requested); err != nil || b.Requested == nil {
		b.Requested = []ghmodel.Request{}
	}
	if b.Repo != "" && b.Number > 0 {
		b.URL = pullreq.URL(b.Repo, b.Number) // built, never GitHub's url
		b.External = pullreq.IsExternal(b.Author, b.AuthorAssociation, b.Viewer)
	}
}

// githubViewerLoginTx is the GitHub login kept, read in tx ("" when there is none): the
// account of an approval of GitHub's changes (approvals.go, Issue #246).
func githubViewerLoginTx(ctx context.Context, tx *sql.Tx) (string, error) {
	var v string
	err := scanIfAny(tx.QueryRowContext(ctx, "SELECT value FROM gh_state WHERE key = ?", keyGHViewerLogin), &v)
	return v, err
}

func (s *Store) viewerLogin(ctx context.Context) (string, error) {
	var v string
	err := s.db.QueryRowContext(ctx, "SELECT value FROM gh_state WHERE key = ?", keyGHViewerLogin).Scan(&v)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	return v, err
}

// TaskPulls are the pull requests shown linked to each of the tasks taskGIDs (design 3 章
// 「出すときの重なり」: a pair read from the text and linked by hand is one, said "manual"),
// the most recently updated first, in one query per 500 tasks. A task without any is not in
// the map.
func (s *Store) TaskPulls(ctx context.Context, taskGIDs []string) (map[string][]readmodel.PullSummary, error) {
	out := map[string][]readmodel.PullSummary{}
	if len(taskGIDs) == 0 {
		return out, nil
	}
	viewer, err := s.viewerLogin(ctx)
	if err != nil {
		return nil, err
	}
	for len(taskGIDs) > 0 {
		n := min(len(taskGIDs), 500)
		part := taskGIDs[:n]
		taskGIDs = taskGIDs[n:]
		args := make([]any, len(part))
		for i, g := range part {
			args[i] = g
		}
		rows, err := s.db.QueryContext(ctx, `SELECT x.task, x.pull, x.manual, x.actor, `+pullColumns+`
			FROM (`+linkPairsSQL(`l.dst_id IN (?`+strings.Repeat(",?", len(part)-1)+`)`)+`) x
			LEFT JOIN gh_pulls p ON p.id = x.pull
			WHERE x.removed = 0
			ORDER BY x.task, COALESCE(p.updated_at, '') DESC, x.pull`, args...)
		if err != nil {
			return nil, err
		}
		for rows.Next() {
			b := readmodel.PullSummary{Viewer: viewer}
			var manual int
			var none bool
			var missing int
			var reviews, requests string
			if err := rows.Scan(&b.Task, &b.ID, &manual, &b.Actor, &none, &b.Repo, &b.Number, &b.Title, &b.Author,
				&b.AuthorAssociation, &b.Branch, &b.State, &b.ReviewDecision, &reviews, &requests, &b.UnresolvedThreads,
				&b.CI, &missing, &b.UpdatedAt, &b.FetchedAt); err != nil {
				rows.Close()
				return nil, err
			}
			b.Link = "text"
			if manual == 1 {
				b.Link = "manual"
			}
			finishPull(&b, none, missing == 1, reviews, requests)
			out[b.Task] = append(out[b.Task], b)
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return nil, err
		}
	}
	return out, nil
}

// PullKey is a pull request's key as KeptPulls gives it (pullreq.Key.ID).
func PullKey(repo string, number int) string { return pullreq.Key{Repo: repo, Number: number}.ID() }

// KeptPulls are which of the pull requests keys (Repo and Number) GitHub's cache has a row
// for that is not missing (Issue #167), by PullKey; read 200 at a time.
func (s *Store) KeptPulls(ctx context.Context, keys []readmodel.PullSpec) (map[string]bool, error) {
	out := map[string]bool{}
	want := map[string]bool{}
	for _, k := range keys {
		if k.Repo != "" && k.Number > 0 {
			want[PullKey(k.Repo, k.Number)] = true
		}
	}
	for len(keys) > 0 {
		n := min(len(keys), 200)
		part := keys[:n]
		keys = keys[n:]
		repos, numbers := map[string]bool{}, map[int]bool{}
		var args []any
		for _, k := range part {
			if r := strings.ToLower(k.Repo); r != "" && !repos[r] {
				repos[r] = true
				args = append(args, r)
			}
		}
		nr := len(args)
		for _, k := range part {
			if k.Number > 0 && !numbers[k.Number] {
				numbers[k.Number] = true
				args = append(args, k.Number)
			}
		}
		if nr == 0 || len(args) == nr {
			continue
		}
		rows, err := s.db.QueryContext(ctx, `SELECT repo, number FROM gh_pulls WHERE missing = 0
			AND lower(repo) IN (?`+strings.Repeat(",?", nr-1)+`) AND number IN (?`+strings.Repeat(",?", len(args)-nr-1)+`)`, args...)
		if err != nil {
			return nil, err
		}
		for rows.Next() {
			var repo string
			var number int
			if err := rows.Scan(&repo, &number); err != nil {
				rows.Close()
				return nil, err
			}
			if k := PullKey(repo, number); want[k] {
				out[k] = true
			}
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return nil, err
		}
	}
	return out, nil
}

// PullLinkIndex is every pair of a pull request and a task in the cache (Issue #266, design
// 2.1, linkPairsSQL), removed ones too: by repository (compared in lower case), number and
// task, those whose pull request is not kept (no repository) last by its id. With repos
// (lower case), only the pull requests of those.
func (s *Store) PullLinkIndex(ctx context.Context, repos []string) ([]readmodel.PullLinkPair, error) {
	viewer, err := s.viewerLogin(ctx)
	if err != nil {
		return nil, err
	}
	filter := ""
	args := make([]any, len(repos))
	if len(repos) > 0 {
		filter = "WHERE lower(p.repo) IN (?" + strings.Repeat(",?", len(repos)-1) + ")"
		for i, r := range repos {
			args[i] = r
		}
	}
	rows, err := s.db.QueryContext(ctx, `SELECT `+pullColumns+`, x.pull, x.task, x.manual, x.removed, x.actor
		FROM (`+linkPairsSQL("1")+`) x LEFT JOIN gh_pulls p ON p.id = x.pull
		`+filter+`
		ORDER BY COALESCE(p.repo, '') = '', lower(COALESCE(p.repo, '')), COALESCE(p.number, 0), x.pull, x.task`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []readmodel.PullLinkPair{}
	for rows.Next() {
		b := readmodel.PullSummary{Viewer: viewer}
		var pair readmodel.PullLinkPair
		var manual, removed int
		if err := scanPull(rows, &b, &b.ID, &pair.Task, &manual, &removed, &pair.Actor); err != nil {
			return nil, err
		}
		pair.Link = "text"
		if manual == 1 || removed == 1 {
			pair.Link = "manual"
		}
		pair.Removed = removed == 1
		pair.Pull = readmodel.PullLinkPull{ID: b.ID, Repo: b.Repo, Number: b.Number, Title: b.Title, URL: b.URL,
			State: b.State, Author: b.Author, External: b.External, Missing: b.Missing, Pending: b.Pending}
		out = append(out, pair)
	}
	return out, rows.Err()
}

// PullsRemovedByAI are the pull requests an agent (MCP, the CLI) removed from task taskGID
// by hand (design 3 章「見える」): shown apart, so that one cannot hide a pull request
// silently.
func (s *Store) PullsRemovedByAI(ctx context.Context, taskGID string) ([]readmodel.PullSummary, error) {
	viewer, err := s.viewerLogin(ctx)
	if err != nil {
		return nil, err
	}
	rows, err := s.db.QueryContext(ctx, `SELECT l.src_id, l.actor, `+pullColumns+`
		FROM item_links l LEFT JOIN gh_pulls p ON p.id = l.src_id
		WHERE l.kind = 'ref' AND l.src_place = 'github' AND l.dst_place IN ('asana', 'desk') AND l.dst_id = ?
		AND l.origin = 'manual' AND l.state = 'removed' AND l.actor <> ? AND `+deskLinkShown("l")+`
		ORDER BY l.updated_at DESC, l.src_id`, taskGID, desk.ByTUI)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []readmodel.PullSummary
	for rows.Next() {
		b := readmodel.PullSummary{Viewer: viewer, Task: taskGID, Link: "manual"}
		var id string
		if err := scanPullRow(rows, &b, &id, &b.Actor); err != nil {
			return nil, err
		}
		if desk.IsAI(b.Actor) {
			out = append(out, b)
		}
	}
	return out, rows.Err()
}

// scanPullRow scans leading columns, then pullColumns.
func scanPullRow(rows *sql.Rows, b *readmodel.PullSummary, id *string, actor *string) error {
	var none bool
	var missing int
	var reviews, requests string
	if err := rows.Scan(id, actor, &none, &b.Repo, &b.Number, &b.Title, &b.Author, &b.AuthorAssociation, &b.Branch,
		&b.State, &b.ReviewDecision, &reviews, &requests, &b.UnresolvedThreads, &b.CI, &missing, &b.UpdatedAt, &b.FetchedAt); err != nil {
		return err
	}
	b.ID = *id
	finishPull(b, none, missing == 1, reviews, requests)
	return nil
}

// storedDetails is gh_pulls.threads as kept.
type storedDetails struct {
	Threads []ghmodel.Thread `json:"threads"`
	Omitted int              `json:"omitted,omitempty"`
}

// GitHubPullDetail is pull request id ("gh:…") with its details and the tasks it is shown
// linked to. readmodel.ErrNotFound when it is not kept (or kept only as missing).
func (s *Store) GitHubPullDetail(ctx context.Context, id string) (readmodel.PullDetail, error) {
	viewer, err := s.viewerLogin(ctx)
	if err != nil {
		return readmodel.PullDetail{}, err
	}
	d := readmodel.PullDetail{PullSummary: readmodel.PullSummary{ID: ghID(id), Viewer: viewer}}
	var threads, bodies string
	row := s.db.QueryRowContext(ctx, `SELECT `+pullColumns+`, p.threads, p.review_bodies, p.details_fetched_at
		FROM gh_pulls p WHERE p.id = ? AND p.repo <> ''`, d.ID)
	if err := scanPull(row, &d.PullSummary, &threads, &bodies, &d.DetailsFetchedAt); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return readmodel.PullDetail{}, readmodel.ErrNotFound
		}
		return readmodel.PullDetail{}, err
	}
	if threads != "" {
		var sd storedDetails
		if termsafe.Unmarshal([]byte(threads), &sd) == nil {
			d.Threads, d.Omitted = sd.Threads, sd.Omitted
		}
		if d.Threads == nil {
			d.Threads = []ghmodel.Thread{}
		}
	}
	if bodies != "" {
		_ = termsafe.Unmarshal([]byte(bodies), &d.ReviewBodies)
	}
	// Who wrote each text (design 3 章「外の人の PR」): an outsider's comment may be on an
	// insider's pull request.
	for i := range d.Threads {
		for j := range d.Threads[i].Comments {
			c := &d.Threads[i].Comments[j]
			c.External = pullreq.IsExternal(c.Author, c.AuthorAssociation, viewer)
		}
	}
	for i := range d.ReviewBodies {
		r := &d.ReviewBodies[i]
		r.External = pullreq.IsExternal(r.Author, r.AuthorAssociation, viewer)
	}
	if d.Tasks, err = s.GitHubLinkedTasks(ctx, d.ID); err != nil {
		return readmodel.PullDetail{}, err
	}
	return d, nil
}

// GitHubDetailsFetchedAt says whether pull request id is kept (with its repository), and
// when its details were last fetched (zero: never).
func (s *Store) GitHubDetailsFetchedAt(ctx context.Context, id string) (bool, time.Time, error) {
	var at string
	err := s.db.QueryRowContext(ctx, "SELECT details_fetched_at FROM gh_pulls WHERE id = ? AND repo <> ''", ghID(id)).Scan(&at)
	if errors.Is(err, sql.ErrNoRows) {
		return false, time.Time{}, nil
	}
	if err != nil {
		return false, time.Time{}, err
	}
	t, _ := time.Parse(time.RFC3339Nano, at)
	return true, t, nil
}

// rawJSON is v as JSON without HTML's escapes (`<` would take 6 bytes): what is kept stays
// as big as what was bounded (design 5 章, 256 KiB for a pull request's details).
func rawJSON(v any) ([]byte, error) {
	var b bytes.Buffer
	e := json.NewEncoder(&b)
	e.SetEscapeHTML(false)
	if err := e.Encode(v); err != nil {
		return nil, err
	}
	return bytes.TrimSuffix(b.Bytes(), []byte("\n")), nil
}

// SaveGitHubDetails writes pull request p fetched again with its details d, at generation
// gen (else readmodel.ErrGitHubGeneration, nothing written). A pull request no longer kept
// (GitHub's cache emptied since) is not written back.
func (s *Store) SaveGitHubDetails(ctx context.Context, gen int64, p readmodel.PulledPR, d ghmodel.Details, now time.Time) error {
	tj, err := rawJSON(storedDetails{Threads: d.Threads, Omitted: d.Omitted})
	if err != nil {
		return err
	}
	bodies := d.Reviews
	if bodies == nil {
		bodies = []ghmodel.ReviewBody{}
	}
	bj, err := rawJSON(bodies)
	if err != nil {
		return err
	}
	return s.tx(ctx, func(tx *sql.Tx) error {
		if err := checkGitHubGenerationTx(ctx, tx, gen); err != nil {
			return err
		}
		var n int
		if err := tx.QueryRowContext(ctx, "SELECT count(*) FROM gh_pulls WHERE id = ?", ghID(p.ID)).Scan(&n); err != nil || n == 0 {
			return err
		}
		at := now.UTC().Format(time.RFC3339Nano)
		if err := savePullTx(ctx, tx, p, at); err != nil {
			return err
		}
		_, err := tx.ExecContext(ctx, "UPDATE gh_pulls SET threads = ?, review_bodies = ?, details_fetched_at = ? WHERE id = ?",
			string(tj), string(bj), at, ghID(p.ID))
		return err
	})
}
