package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/amasok/asagao/internal/domain/gid"
	"github.com/amasok/asagao/internal/domain/outbox"
	ghmodel "github.com/amasok/asagao/internal/github/model"
	"github.com/amasok/asagao/internal/readmodel"
)

// Comments on GitHub's issues and pull requests (Issue #327, design-327.md 3 章). A comment
// is only an entry of the outbox: the cache's comments are what GitHub said, and the screens
// show the ones not sent yet from their entries. Where it goes is read from the cache and
// kept in the entry, in the transaction that queues it.

// GitHubCommentTarget is where a comment on item (of a project of specs) goes: refused for
// an item not kept (readmodel.ErrGitHubItemGone), a draft (ErrGitHubDraftComment) and an
// issue still being made (ErrGitHubNotMadeYet).
func (s *Store) GitHubCommentTarget(ctx context.Context, specs []string, item string) (readmodel.GitHubCommentTarget, error) {
	return githubCommentTarget(ctx, s.db, specs, item)
}

func githubCommentTarget(ctx context.Context, q dbQuerier, specs []string, item string) (readmodel.GitHubCommentTarget, error) {
	t := readmodel.GitHubCommentTarget{Item: item}
	in, args := specsIn(specs)
	err := q.QueryRowContext(ctx, `SELECT i.type, i.content_id, i.repo, i.number, i.title FROM gh_project_items i
		JOIN gh_projects p ON p.id = i.project_id AND p.id <> '' WHERE i.id = ? AND p.spec IN `+in,
		append([]any{item}, args...)...).Scan(&t.Type, &t.Content, &t.Repo, &t.Number, &t.Title)
	if errors.Is(err, sql.ErrNoRows) {
		return t, readmodel.ErrGitHubItemGone
	}
	if err != nil {
		return t, err
	}
	if t.Type != ghmodel.ItemIssue && t.Type != ghmodel.ItemPull {
		return t, readmodel.ErrGitHubDraftComment
	}
	if !gid.IsGitHub(item) || !gid.IsGitHub(t.Content) || t.Number <= 0 {
		return t, readmodel.ErrGitHubNotMadeYet
	}
	return t, nil
}

// QueueGitHubComment queues comment w for GitHub's sender. Two comments are never put
// together, whatever they say.
func (s *Store) QueueGitHubComment(ctx context.Context, w readmodel.GitHubCommentWrite, now time.Time) (readmodel.GitHubCommentQueued, error) {
	var out readmodel.GitHubCommentQueued
	err := s.tx(ctx, func(tx *sql.Tx) error {
		t, err := githubCommentTarget(ctx, tx, w.Specs, w.Item)
		if err != nil {
			return err
		}
		var viewer string
		if err := tx.QueryRowContext(ctx, "SELECT value FROM gh_state WHERE key = 'viewer_id'").Scan(&viewer); err != nil && !errors.Is(err, sql.ErrNoRows) {
			return err
		}
		if viewer == "" { // GitHub's cache was emptied meanwhile (a logout)
			return readmodel.ErrGitHubItemGone
		}
		marker := random22()
		body, err := w.Build(t, marker)
		if err != nil {
			return err
		}
		name := t.Title
		if name == "" {
			name = outbox.GitHubRef(t.Repo, t.Number)
		}
		op := &Op{Kind: outbox.KindGitHubAddComment, TaskGID: t.Item, State: OpPending, Place: outbox.PlaceGitHub, CreatedAt: formatTime(now)}
		if err := savePayload(ctx, tx, op, outbox.GitHubAddComment{Content: t.Content, Repo: t.Repo, Number: t.Number, ItemName: name,
			Body: body, Marker: marker, Viewer: viewer, By: w.By}); err != nil {
			return err
		}
		out = readmodel.GitHubCommentQueued{ID: op.ID, Target: t}
		return nil
	})
	return out, err
}

// GitHubCommentMade records that GitHub has the comment of entry id (sent, or found by its
// marker): the entry goes, and the details of every item of that issue or pull request are
// taken as not fetched, so that the next look at them gets the comment.
func (s *Store) GitHubCommentMade(ctx context.Context, id int64) error {
	return s.tx(ctx, func(tx *sql.Tx) error {
		op, err := getOpTx(ctx, tx, id)
		if err != nil {
			return err
		}
		if op.Place != outbox.PlaceGitHub || op.Kind != outbox.KindGitHubAddComment {
			return fmt.Errorf("outbox entry %d is not a comment on GitHub", id)
		}
		p, err := outbox.PayloadOf[outbox.GitHubAddComment](*op)
		if err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, "UPDATE gh_project_items SET details_fetched_at = '' WHERE content_id = ?", p.Content); err != nil {
			return err
		}
		return finishSentTx(ctx, tx, id)
	})
}

func init() {
	// Dropped before it was sent: nothing of it is in the cache.
	registerUndo(outbox.KindGitHubAddComment, nothingToUndo[outbox.GitHubAddComment])
	registerEditor(entryEditor{keys: noKeys, check: checkGitHubCommentEntry, refresh: noRefresh, apply: notPutBack}, outbox.KindGitHubAddComment)
}

// checkGitHubCommentEntry is the check of a GitHub comment's entries: the body, whose marker
// is put back.
func checkGitHubCommentEntry(_ context.Context, _ *sql.Tx, c *entryCheck, k string) error {
	if k != "body" {
		return nil
	}
	body, err := outbox.GitHubCommentEdited(outbox.FieldStr(*c.next, k), outbox.FieldStr(c.op, "marker"))
	if err != nil {
		return err
	}
	c.names["body"] = body
	return nil
}
