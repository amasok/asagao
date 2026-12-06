package github

import (
	"context"
	"encoding/json"
	"net/http"
	"time"

	"github.com/amasok/asagao/internal/github/model"
	"github.com/amasok/asagao/internal/i18n"
)

// The bounds of a pull request's details (design 5 章).
const (
	maxCommentBody = 16 << 10  // bytes of a comment's or a review's text
	maxPath        = 1 << 10   // bytes of a thread's file path
	maxDetails     = 256 << 10 // bytes of a pull request's threads and reviews together
	maxThreads     = 100
	maxComments    = 20
	maxReviews     = 20
)

// tCutMark ends a text cut to its bound (Issue #184: kept in the cache, so written in the
// language of the moment it is fetched).
var tCutMark = i18n.New("…(続きは GitHub で)", "…(more on GitHub)")

// cutMark is tCutMark in i18n.Default().
func cutMark() string { return tCutMark.In(i18n.Default()) }

const pullDetailsQuery = `query PullDetails($id: ID!) {
  viewer { id login }
  rateLimit { remaining resetAt cost }
  node(id: $id) { ... on PullRequest {
    ...PR
    reviewBodies: latestReviews(first: 20) { nodes { author { login } authorAssociation state submittedAt body } }
    threadDetails: reviewThreads(first: 100) { nodes {
      isResolved isOutdated path line
      comments(first: 20) { nodes { author { login } authorAssociation body createdAt } }
    } }
  } }
}` + pullFields

type rawDetails struct {
	rawPull
	ReviewBodies struct {
		Nodes []*struct {
			Author            *login    `json:"author"`
			AuthorAssociation string    `json:"authorAssociation"`
			State             string    `json:"state"`
			SubmittedAt       time.Time `json:"submittedAt"`
			Body              string    `json:"body"`
		} `json:"nodes"`
	} `json:"reviewBodies"`
	ThreadDetails struct {
		Nodes []*struct {
			IsResolved bool   `json:"isResolved"`
			IsOutdated bool   `json:"isOutdated"`
			Path       string `json:"path"`
			Line       *int   `json:"line"`
			Comments   struct {
				Nodes []*struct {
					Author            *login    `json:"author"`
					AuthorAssociation string    `json:"authorAssociation"`
					Body              string    `json:"body"`
					CreatedAt         time.Time `json:"createdAt"`
				} `json:"nodes"`
			} `json:"comments"`
		} `json:"nodes"`
	} `json:"threadDetails"`
}

// PullDetails is pull request id (a node id, without "gh:") with its details: its review
// threads with their comments and the reviews' texts. One GitHub gives nothing for (or an
// id not of its form, asked for nothing) is model.ErrPullNotFound.
func (c *Client) PullDetails(ctx context.Context, id string) (model.PullDetails, error) {
	if !ValidNodeID(id) {
		return model.PullDetails{}, model.ErrPullNotFound
	}
	r, err := c.Query(ctx, pullDetailsQuery, map[string]any{"id": id})
	if err != nil {
		return model.PullDetails{}, err
	}
	var d struct {
		head
		Node *rawDetails `json:"node"`
	}
	if err := json.Unmarshal(r.Data, &d); err != nil {
		return model.PullDetails{}, &APIError{Status: http.StatusOK, Message: "the answer is not of the expected form"}
	}
	out := model.PullDetails{Viewer: d.viewer(), Rate: r.Rate}
	if d.Node == nil || d.Node.ID == "" {
		return out, model.ErrPullNotFound
	}
	p, ok := d.Node.pull()
	if !ok || p.ID != id {
		return out, model.ErrPullNotFound
	}
	out.Pull = p
	out.Details = d.Node.details()
	return out, nil
}

func (r *rawDetails) details() model.Details {
	out := model.Details{Threads: []model.Thread{}, Reviews: []model.ReviewBody{}}
	size := 0
	for _, n := range r.ReviewBodies.Nodes {
		if n == nil || len(out.Reviews) == maxReviews {
			continue
		}
		st := pick(n.State, map[string]string{"APPROVED": "approved", "CHANGES_REQUESTED": "changes_requested", "COMMENTED": "commented", "DISMISSED": "dismissed"})
		who := loginOf(n.Author)
		if st == "" || who == "" {
			continue
		}
		b := cutText(n.Body)
		size += len(b) + 64
		out.Reviews = append(out.Reviews, model.ReviewBody{Author: who, AuthorAssociation: association(n.AuthorAssociation), State: st, SubmittedAt: n.SubmittedAt, Body: b})
	}
	var threads []model.Thread
	var sizes []int
	for _, n := range r.ThreadDetails.Nodes {
		if n == nil || len(threads) == maxThreads {
			continue
		}
		t := model.Thread{Path: cutBytes(n.Path, maxPath), Resolved: n.IsResolved, Outdated: n.IsOutdated, Comments: []model.Comment{}}
		if n.Line != nil && *n.Line > 0 {
			t.Line = *n.Line
		}
		ts := len(t.Path) + 64
		for _, m := range n.Comments.Nodes {
			if m == nil || len(t.Comments) == maxComments {
				continue
			}
			b := cutText(m.Body)
			ts += len(b) + 64
			// A deleted account (ghost) is said by an empty author.
			t.Comments = append(t.Comments, model.Comment{Author: loginOf(m.Author), AuthorAssociation: association(m.AuthorAssociation), Body: b, CreatedAt: m.CreatedAt})
		}
		threads = append(threads, t)
		sizes = append(sizes, ts)
	}
	// Within the bound, the newest threads (GitHub gives the oldest first) are kept.
	for _, ts := range sizes {
		size += ts
	}
	drop := 0
	for size > maxDetails && drop < len(threads) {
		size -= sizes[drop]
		drop++
	}
	out.Omitted = drop
	out.Threads = append(out.Threads, threads[drop:]...)
	// Twenty reviews of 16 KiB are more than the bound alone: the oldest texts go then.
	for i := 0; size > maxDetails && i < len(out.Reviews); i++ {
		size -= len(out.Reviews[i].Body)
		out.Reviews[i].Body = cutMark()
		size += len(out.Reviews[i].Body)
	}
	return out
}

// cutText cuts a comment's or a review's text to its bound, saying so at its end.
func cutText(s string) string {
	if len(s) <= maxCommentBody {
		return s
	}
	mark := cutMark()
	return cutBytes(s, maxCommentBody-len(mark)) + mark
}
