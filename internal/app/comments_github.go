package app

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/amasok/asagao/internal/domain/desk"
	"github.com/amasok/asagao/internal/domain/outbox"
	ghmodel "github.com/amasok/asagao/internal/github/model"
	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/readmodel"
)

// Comments on GitHub's issues and pull requests (Issue #327, design-327.md). They are a use
// case of their own: Comments (Asana's and the desk's) still refuses a GitHub item, so its
// edits, its deletes and the batches stay closed to them. A comment is only added.

// GitHubCommentStore is the store GitHubComments queues with (*store.Store).
type GitHubCommentStore interface {
	GitHubCommentTarget(ctx context.Context, specs []string, item string) (readmodel.GitHubCommentTarget, error)
	QueueGitHubComment(ctx context.Context, w readmodel.GitHubCommentWrite, now time.Time) (readmodel.GitHubCommentQueued, error)
}

// GitHubComments adds comments to the issues and the pull requests of GitHub's projects.
type GitHubComments struct {
	Store GitHubWriteStore
	Scope *GitHubScope
	Clock Clock
	By    string // who writes (tui, cli, cli:agent, mcp:<name>), set by the entry point
	// To is where the writer was shown the comment goes ("owner/name#12"): one that would go
	// elsewhere by now is refused. "": not said (an agent's is in its dry run's digest).
	To   string
	Text RichText // a GitHubRenderer, for an agent's signature (else its comments are refused)
}

// GitHubRenderer tells whether what ends a body is shown on GitHub, whatever is before it
// (richtext.Converter).
type GitHubRenderer interface {
	GitHubEndShown(body, end string) bool
}

// GitHubComments is the use case of comments on GitHub, by who writes.
func (u *UseCases) GitHubComments(clock Clock, by string) *GitHubComments {
	return &GitHubComments{Store: u.ports.GitHubWrites, Scope: u.githubScope, Clock: clock, By: by, Text: u.text}
}

// GitHubCommentPlan is what a comment on GitHub would send (a dry run), whole.
type GitHubCommentPlan struct {
	Item  string `json:"gid"`
	To    string `json:"to"`   // owner/name#12
	Type  string `json:"type"` // issue or pull
	Title string `json:"title"`
	Text  string `json:"text"` // the whole of what is sent (an agent's signature its last line)
	// Notify says who sees it and who is notified, in words.
	Notify string `json:"notify"`
	// Digest is a hash of the item, where it goes, who writes and the text: a write an agent
	// confirmed is let through only while it is the same.
	Digest string `json:"-"`
}

// Target is where a comment on item goes, refused as Add refuses it (the TUI asks before it
// opens the window).
func (c *GitHubComments) Target(ctx context.Context, item string) (readmodel.GitHubCommentTarget, error) {
	st, specs, err := c.ready(ctx, item)
	if err != nil {
		return readmodel.GitHubCommentTarget{}, err
	}
	t, err := st.GitHubCommentTarget(ctx, specs, item)
	if err != nil {
		return t, err
	}
	return t, c.allowed(t)
}

// Plan is what Add would send for text md on item; nothing is written.
func (c *GitHubComments) Plan(ctx context.Context, item, md string) (GitHubCommentPlan, error) {
	t, err := c.Target(ctx, item)
	if err != nil {
		return GitHubCommentPlan{}, err
	}
	body, err := c.body(md, desk.GitHubSignature(i18n.Default(), c.By), planMarker)
	if err != nil {
		return GitHubCommentPlan{}, err
	}
	return GitHubCommentPlan{Item: item, To: outbox.GitHubRef(t.Repo, t.Number), Type: t.Type, Title: t.Title,
		Text: outbox.GitHubEditableBody(body, planMarker), Notify: GitHubCommentNotify(i18n.Default(), t.Type), Digest: c.digest(t, body, planMarker)}, nil
}

// planMarker is the random part of the marker of a plan (a real one is made as it is queued).
var planMarker = strings.Repeat("a", 22)

// Add queues the comment md on item, for PushNow.PushGitHub to send. confirm is asked, in
// the transaction that queues it, about the digest of what is queued (Plan's); a writer
// other than the TUI needs one (ErrGitHubDryRunFirst): what is on GitHub cannot be taken
// back from here.
func (c *GitHubComments) Add(ctx context.Context, item, md string, confirm func(digest string) error) (readmodel.GitHubCommentQueued, error) {
	if confirm == nil && c.By != desk.ByTUI {
		return readmodel.GitHubCommentQueued{}, ErrGitHubDryRunFirst
	}
	st, specs, err := c.ready(ctx, item)
	if err != nil {
		return readmodel.GitHubCommentQueued{}, err
	}
	// Whether the signature is shown is told before the transaction, as it can take a while: it
	// depends on md and the signature alone, not on the marker's random part.
	sign := desk.GitHubSignature(i18n.Default(), c.By)
	_, refused := c.body(md, sign, planMarker)
	return st.QueueGitHubComment(ctx, readmodel.GitHubCommentWrite{Item: item, Specs: specs, By: c.By,
		Build: func(t readmodel.GitHubCommentTarget, marker string) (string, error) {
			if err := c.allowed(t); err != nil {
				return "", err
			}
			if to := outbox.GitHubRef(t.Repo, t.Number); c.To != "" && c.To != to {
				return "", i18n.Errorf(tGitHubCommentMoved, c.To, to)
			}
			if refused != nil {
				return "", refused
			}
			body, err := githubCommentBody(md, sign, marker)
			if err != nil {
				return "", err
			}
			if confirm != nil {
				if err := confirm(c.digest(t, body, marker)); err != nil {
					return "", err
				}
			}
			return body, nil
		}}, c.Clock())
}

// ready is the store and the projects of the settings, once GitHub was synced.
func (c *GitHubComments) ready(ctx context.Context, item string) (GitHubCommentStore, []string, error) {
	if !IsGitHubItemID(item) {
		return nil, nil, ErrGitHubCommentItem
	}
	st, ok := c.Store.(GitHubCommentStore)
	if !ok {
		return nil, nil, ErrGitHubNotSynced
	}
	viewer, err := c.Store.GitHubViewerID(ctx)
	if err != nil {
		return nil, nil, err
	}
	if viewer == "" {
		return nil, nil, ErrGitHubNotSynced
	}
	return st, c.Scope.Projects(), nil
}

// allowed refuses a repository out of [github] repos: a project may hold issues of anyone's
// public repository, and only the user, in the TUI, writes there.
func (c *GitHubComments) allowed(t readmodel.GitHubCommentTarget) error {
	if c.By == desk.ByTUI || slices.Contains(c.Scope.Repos(), strings.ToLower(t.Repo)) {
		return nil
	}
	return fmt.Errorf("%w: %s", ErrGitHubRepoNotWatched, t.Repo)
}

// body is githubCommentBody's, refused when it would hide an agent's signature sign
// (checkGitHubSign).
func (c *GitHubComments) body(md, sign, r string) (string, error) {
	body, err := githubCommentBody(md, sign, r)
	if err != nil {
		return "", err
	}
	return body, checkGitHubSign(c.Text, body, sign, r)
}

// githubCommentBody is md as it is sent: with signature sign ("" for none) and the marker
// of random part r.
func githubCommentBody(md, sign, r string) (string, error) {
	body, err := outbox.GitHubCommentBody(md, sign, r)
	if errors.Is(err, outbox.ErrGitHubBody) {
		return "", ErrGitHubBodyTooLong
	}
	return body, err
}

// checkGitHubSign refuses (ErrGitHubSignHidden) body, a comment's or a send's that ends
// with an agent's signature sign and the marker of r, when what is before them would hide
// the signature on GitHub: it would pass for the user's own. "" (no agent's) is not
// checked; text that is not a GitHubRenderer cannot tell, so it refuses.
func checkGitHubSign(text RichText, body, sign, r string) error {
	if sign == "" {
		return nil
	}
	if g, ok := text.(GitHubRenderer); !ok || !g.GitHubEndShown(body, sign+"\n\n"+outbox.GitHubMarker(r)) {
		return ErrGitHubSignHidden
	}
	return nil
}

// ErrGitHubSignHidden refuses an agent's body that leaves something open its signature
// would go into.
var ErrGitHubSignHidden = i18n.Errorf(tGitHubSignHidden)

func (c *GitHubComments) digest(t readmodel.GitHubCommentTarget, body, marker string) string {
	h := sha256.New()
	for _, s := range []string{"comment", t.Item, t.Content, outbox.GitHubRef(t.Repo, t.Number), c.By, outbox.GitHubEditableBody(body, marker)} {
		fmt.Fprintf(h, "%d:%s;", len(s), s)
	}
	return hex.EncodeToString(h.Sum(nil))
}

// GitHubCommentNotify says, in l, who sees a comment on an issue or a pull request (typ,
// github/model's; "" when it is not known, as from a queued one) and who is notified.
func GitHubCommentNotify(l i18n.Lang, typ string) string {
	switch typ {
	case ghmodel.ItemIssue:
		return tGitHubCommentSeen.In(l)
	case ghmodel.ItemPull:
		return tGitHubCommentSeenPR.In(l)
	}
	return tGitHubCommentSeenIt.In(l)
}

// RememberDryRun keeps dry run p (the CLI's), for the Add that follows it within
// GitHubDryRunTTL.
func (c *GitHubComments) RememberDryRun(ctx context.Context, p GitHubCommentPlan) error {
	st, ok := c.Store.(GitHubDryRunStore)
	if !ok || p.Digest == "" {
		return ErrGitHubNotSynced
	}
	now := c.Clock()
	return st.PutGitHubDryRun(ctx, p.Item, strconv.FormatInt(now.UnixNano(), 10)+" "+p.Digest, func(v string) bool {
		_, ok := dryRunDigest(v, now)
		return !ok
	})
}

// TakeDryRun uses up the dry run of a comment on item kept (else ErrGitHubDryRunFirst), and
// gives the confirm of the Add that follows it: only what the dry run showed is let through.
func (c *GitHubComments) TakeDryRun(ctx context.Context, item string) (func(digest string) error, error) {
	st, ok := c.Store.(GitHubDryRunStore)
	if !ok {
		return nil, ErrGitHubNotSynced
	}
	v, err := st.TakeGitHubDryRun(ctx, item)
	if err != nil {
		return nil, err
	}
	want, ok := dryRunDigest(v, c.Clock())
	if !ok || want == "" {
		return nil, ErrGitHubDryRunFirst
	}
	return func(digest string) error {
		if subtle.ConstantTimeCompare([]byte(want), []byte(digest)) != 1 {
			return ErrGitHubDryRunFirst
		}
		return nil
	}, nil
}

// ListOps are the outbox's entries as they are shown (a comment on GitHub without its
// marker: outbox.ShownOp). The push reads the store's.
func (q Query) ListOps(ctx context.Context) ([]outbox.Op, error) {
	ops, err := q.QueryStore.ListOps(ctx)
	for i := range ops {
		ops[i] = outbox.ShownOp(ops[i])
	}
	return ops, err
}

// ErrGitHubCommentItem refuses a comment on what is not an item of a project.
var ErrGitHubCommentItem = i18n.Errorf(tGitHubCommentItem)
