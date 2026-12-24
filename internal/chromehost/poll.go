package chromehost

import (
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"slices"
	"time"

	"github.com/amasok/asagao/internal/domain/agentwatch"
	"github.com/amasok/asagao/internal/domain/approval"
	"github.com/amasok/asagao/internal/readmodel"
)

// maxAnswers is the most ends of requests a turn has.
const maxAnswers = 500

// repliesFor is how long the count of the replies awaited is kept while the store's
// revisions stay the same.
const repliesFor = 60 * time.Second

type helloData struct {
	Version   string `json:"version"`
	Extension string `json:"extension"`
	// Approval is where the user approves: "web" or "tui".
	Approval string `json:"approval"`
	// LastSync is absent before the first sync.
	LastSync string `json:"last_sync,omitempty"`
}

// hello says what this asagao is, and when the store was last synced.
func hello(ctx context.Context, h *host, r request) (any, error) {
	if err := decodeArgs(r, &struct{}{}); err != nil {
		return nil, err
	}
	st, err := h.store.Reader.Stats(ctx)
	if err != nil {
		return nil, err
	}
	in, err := h.store.ApproveIn()
	if err != nil {
		return nil, err
	}
	d := &helloData{Version: h.opt.Version, Extension: h.opt.Extension, Approval: in}
	if st.LastSync != nil {
		d.LastSync = stamp(*st.LastSync)
	}
	return d, nil
}

type pollData struct {
	// Rev only tells whether something changed: it is the same as long as nothing did.
	Rev  string `json:"rev"`
	Turn *turn  `json:"turn"`
}

// poll says whether something changed, and how much awaits the user.
func poll(ctx context.Context, h *host, r request) (any, error) {
	if err := decodeArgs(r, &struct{}{}); err != nil {
		return nil, err
	}
	n, err := h.look(ctx, false)
	if err != nil {
		return nil, err
	}
	return &pollData{Rev: n.rev, Turn: n.turn}, nil
}

// turn is what awaits the user. Which of the answers were read in the extension only it
// knows, so it gets them all, not a count.
type turn struct {
	// Replies and Approvals are how many tasks await a reply and how many approvals may be
	// approved or discarded.
	Replies   int `json:"replies"`
	Approvals int `json:"approvals"`
	// Answers are the ends of requests the user has not seen in the TUI, the newest first;
	// AnswersCut when there are more than maxAnswers.
	Answers    []answerEnd `json:"answers"`
	AnswersCut bool        `json:"answers_cut"`
}

// answerEnd is how a request ended.
type answerEnd struct {
	ID  string `json:"id"`
	End string `json:"end"` // answered, returned or expired
	At  string `json:"at"`
}

// nowSeen is one look at the store.
type nowSeen struct {
	rev       string
	turn      *turn
	approvals []readmodel.ApprovalListItem // those that may be chosen, in the list's order
	requests  []agentwatch.Request
	replies   []readmodel.AwaitingReply // only when they were asked for
}

// repliesSeen is the last count of the replies awaited.
type repliesSeen struct {
	rev string
	n   int
	at  time.Time
}

// look reads what awaits the user and the revision of it all. The revisions are read first:
// what changes after them is in the next look's, at the latest. With replies, the replies
// awaited are read, not only counted (and the count is of those read).
func (h *host) look(ctx context.Context, replies bool) (nowSeen, error) {
	var n nowSeen
	rd := h.store.Reader
	revs, err := rd.Revs(ctx)
	if err != nil {
		return n, err
	}
	list, err := rd.ApprovalList(ctx)
	if err != nil {
		return n, err
	}
	if n.requests, err = rd.AgentRequests(ctx); err != nil {
		return n, err
	}
	if n.rev, err = revOf(revs, list.Approvals, n.requests); err != nil {
		return n, err
	}
	now := h.opt.Now()
	if age := now.Sub(h.replies.at); replies || h.replies.rev != n.rev || age < 0 || age >= repliesFor {
		if n.replies, err = rd.AwaitingReplies(ctx); err != nil {
			return n, err
		}
		h.replies = repliesSeen{rev: n.rev, n: len(n.replies), at: now}
	}
	for _, it := range list.Approvals {
		if choosable(it.ApprovalItem) {
			n.approvals = append(n.approvals, it)
		}
	}
	n.turn = &turn{Replies: h.replies.n, Approvals: len(n.approvals)}
	n.turn.Answers, n.turn.AnswersCut = answersOf(n.requests)
	return n, nil
}

// choosable reports whether the TUI would show it to approve or discard (its choosable): its
// call ended, and it awaits, is held or failed.
func choosable(it readmodel.ApprovalItem) bool {
	return it.Sealed && slices.Contains([]string{approval.StateAwaiting, approval.StateHeld, approval.StateFailed}, it.State)
}

// answersOf are the ends of rs the user has not seen, the newest first, and whether there
// were more than maxAnswers.
func answersOf(rs []agentwatch.Request) (ends []answerEnd, cut bool) {
	var unseen []agentwatch.Request
	for _, r := range rs {
		if agentwatch.Unseen(r) {
			unseen = append(unseen, r)
		}
	}
	slices.SortStableFunc(unseen, func(a, b agentwatch.Request) int {
		return cmp.Or(endedAt(b).Compare(endedAt(a)), cmp.Compare(a.ID, b.ID))
	})
	if cut = len(unseen) > maxAnswers; cut {
		unseen = unseen[:maxAnswers]
	}
	ends = make([]answerEnd, 0, len(unseen)) // ([] in the JSON, not null)
	for _, r := range unseen {
		ends = append(ends, endOf(r))
	}
	return ends, cut
}

func endOf(r agentwatch.Request) answerEnd {
	return answerEnd{ID: r.ID, End: string(r.State), At: stamp(endedAt(r))}
}

// endedAt is when r ended: one that expired may not be recorded as closed yet.
func endedAt(r agentwatch.Request) time.Time {
	if r.ClosedAt.IsZero() {
		return r.ExpiresAt
	}
	return r.ClosedAt
}

// revOf is one string of the revisions and of what they do not tell: that an approval was
// closed or decided, and that a request went on or was seen.
func revOf(revs readmodel.Revs, as []readmodel.ApprovalListItem, rs []agentwatch.Request) (string, error) {
	type item struct {
		ID, State string
		Sealed    bool
		Seen      string
	}
	of := struct {
		Desk, Asana         int64
		Approvals, Requests []item
	}{Desk: revs.Desk, Asana: revs.Asana}
	for _, a := range as {
		of.Approvals = append(of.Approvals, item{ID: a.ID, State: a.State, Sealed: a.Sealed})
	}
	for _, r := range rs {
		of.Requests = append(of.Requests, item{ID: r.ID, State: string(r.State), Seen: stamp(r.SeenAt)})
	}
	b, err := json.Marshal(of)
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:16]), nil
}

func stamp(t time.Time) string { return t.UTC().Format(time.RFC3339) }
