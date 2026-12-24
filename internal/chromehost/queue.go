package chromehost

import (
	"cmp"
	"context"
	"errors"
	"slices"

	"github.com/amasok/asagao/internal/app"
	"github.com/amasok/asagao/internal/domain/agentchat"
	"github.com/amasok/asagao/internal/domain/agentwatch"
	"github.com/amasok/asagao/internal/domain/approval"
	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/readmodel"
	"github.com/amasok/asagao/internal/ui/format"
)

// queueData is what awaits the user, each kind the oldest first. How many there are in all
// is in Turn, counted at the same time.
type queueData struct {
	Turn      *turn         `json:"turn"`
	Replies   []replyRow    `json:"replies"`
	Approvals []approvalRow `json:"approvals"`
	// Answers are those asked for, in that order, without the ones that are not there.
	Answers []answerRow `json:"answers"`
}

// replyRow is a task whose conversation awaits the user's reply.
type replyRow struct {
	GID  string `json:"gid"` // local, or Asana's
	Name string `json:"name"`
	By   string `json:"by"`
	At   string `json:"at"`
	Text string `json:"text"`
}

// approvalRow is an approval the user may approve or discard elsewhere.
type approvalRow struct {
	ID    string `json:"id"`
	State string `json:"state"` // awaiting_approval, held or failed
	// Name is what it changes, "" when it is not known (the changes say it then); Others how
	// many other things it changes.
	Name    string `json:"name"`
	Others  int    `json:"others,omitempty"`
	By      string `json:"by"`
	At      string `json:"at"`
	Changes string `json:"changes"`
}

// answerRow is a request that ended.
type answerRow struct {
	answerEnd
	Name     string `json:"name"`
	Question string `json:"question"`
}

func queue(ctx context.Context, h *host, r request) (any, error) {
	var args struct {
		Answers []string `json:"answers"`
	}
	if err := decodeArgs(r, &args); err != nil {
		return nil, err
	}
	if len(args.Answers) > maxAsked {
		return nil, CodeBadRequest
	}
	var ids []string
	for _, s := range args.Answers {
		id, ok := agentwatch.ParseRequestID(s)
		if !ok {
			return nil, CodeBadRequest
		}
		if !slices.Contains(ids, id) {
			ids = append(ids, id)
		}
	}
	n, err := h.look(ctx, true)
	if err != nil {
		return nil, err
	}
	l := r.language()
	out := &queueData{Turn: n.turn, Answers: []answerRow{}}
	if out.Replies, err = h.replyRows(ctx, l, n.replies); err != nil {
		return nil, err
	}
	slices.SortStableFunc(n.approvals, func(a, b readmodel.ApprovalListItem) int {
		return cmp.Or(cmp.Compare(a.CreatedAt, b.CreatedAt), cmp.Compare(a.ID, b.ID))
	})
	out.Approvals = rows(n.approvals, maxQueue, func(it readmodel.ApprovalListItem) approvalRow { return approvalRowOf(l, it) })
	for _, id := range ids {
		if q, ok := ended(n.requests, id); ok {
			out.Answers = append(out.Answers, answerRow{answerEnd: endOf(q), Name: line(q.TargetName, maxName), Question: line(q.Question, maxExcerpt)})
		}
	}
	return out, nil
}

// replyRows are the oldest of aw, with the names of their tasks.
func (h *host) replyRows(ctx context.Context, l i18n.Lang, aw []readmodel.AwaitingReply) ([]replyRow, error) {
	aw = slices.Clone(aw)
	slices.SortStableFunc(aw, func(a, b readmodel.AwaitingReply) int {
		return cmp.Or(cmp.Compare(a.At, b.At), cmp.Compare(a.TaskGID, b.TaskGID))
	})
	aw = aw[:min(len(aw), maxQueue)]
	names := map[string]string{}
	if len(aw) > 0 {
		gids := make([]string, len(aw))
		for i, a := range aw {
			gids[i] = a.TaskGID
		}
		ts, err := h.store.Reader.Tasks(ctx, app.TaskList{Where: app.WhereWritable, Filter: readmodel.TaskFilter{GIDs: gids}})
		if err != nil {
			return nil, err
		}
		for _, t := range ts {
			names[t.GID] = t.Name
		}
	}
	return rows(aw, maxQueue, func(a readmodel.AwaitingReply) replyRow {
		return replyRow{GID: gidOut(a.TaskGID), Name: line(names[a.TaskGID], maxName), By: actor(l, a.By), At: when(a.At), Text: line(a.Text, maxExcerpt)}
	}), nil
}

func approvalRowOf(l i18n.Lang, it readmodel.ApprovalListItem) approvalRow {
	a := approvalRow{State: string(it.State), Name: line(it.Target, maxName), Others: it.Others, By: actor(l, it.CreatedBy),
		At: when(it.CreatedAt), Changes: changesOf(l, it)}
	if approval.ValidID(it.ID) {
		a.ID = it.ID
	}
	return a
}

// ended is request id of rs, when it ended without the user: seen in the TUI or not.
func ended(rs []agentwatch.Request, id string) (agentwatch.Request, bool) {
	i := slices.IndexFunc(rs, func(r agentwatch.Request) bool { return r.ID == id })
	if i < 0 || rs[i].State.Open() || rs[i].State == agentwatch.Cancelled {
		return agentwatch.Request{}, false
	}
	return rs[i], true
}

// answerData is how one request ended, with what was asked.
type answerData struct {
	answerEnd
	Name        string `json:"name"`
	Question    string `json:"question"`
	QuestionCut bool   `json:"question_cut,omitempty"`
	// By is the agent it was made to.
	By string `json:"by"`
	// Answer is there when it was answered, "" when the agent only made proposals; AnswerCut
	// when that is not the whole of it. Proposals: it made some, left out here (the TUI has
	// them).
	Answer    *string `json:"answer,omitempty"`
	AnswerCut bool    `json:"answer_cut,omitempty"`
	Proposals bool    `json:"proposals,omitempty"`
	// Reason is why it was given back.
	Reason string `json:"reason,omitempty"`
	// Taken: of one that expired, the agent took it but did not answer; else none took it.
	Taken bool `json:"taken,omitempty"`
}

// answer is one request that ended. One whose answer was deleted since is CodeNotFound.
func answer(ctx context.Context, h *host, r request) (any, error) {
	var args struct {
		ID string `json:"id"`
	}
	if err := decodeArgs(r, &args); err != nil {
		return nil, err
	}
	id, ok := agentwatch.ParseRequestID(args.ID)
	if !ok {
		return nil, CodeBadRequest
	}
	rs, err := h.store.Reader.AgentRequests(ctx)
	if err != nil {
		return nil, err
	}
	q, ok := ended(rs, id)
	if !ok {
		return nil, CodeNotFound
	}
	out := &answerData{answerEnd: endOf(q), Name: line(q.TargetName, maxName), By: line(format.WatcherName(q.WatcherBy), maxActor)}
	out.Question, out.QuestionCut = cut(q.Question, maxQuestionText)
	switch q.State {
	case agentwatch.Answered:
		t, err := h.turnOf(ctx, q)
		if err != nil {
			return nil, err
		}
		// (as the TUI shows it: without the block of proposals, which is for asagao)
		said := agentchat.WithoutBlock(t.Answer)
		text, over := cut(said, maxAnswerText)
		out.Answer, out.AnswerCut, out.Proposals = &text, over || t.Truncated, said != t.Answer
	case agentwatch.Returned:
		out.Reason = line(q.Reason, maxReasonText)
	case agentwatch.Expired:
		out.Taken = !q.TakenAt.IsZero()
	}
	return out, nil
}

// turnOf is the turn of a conversation that has the answer to q.
func (h *host) turnOf(ctx context.Context, q agentwatch.Request) (readmodel.AgentChatTurn, error) {
	if q.ChatID == "" {
		return readmodel.AgentChatTurn{}, CodeNotFound
	}
	c, err := h.store.Reader.AgentChat(ctx, q.ChatID)
	if errors.Is(err, readmodel.ErrNotFound) {
		return readmodel.AgentChatTurn{}, CodeNotFound
	} else if err != nil {
		return readmodel.AgentChatTurn{}, err
	}
	for _, t := range c.TurnList {
		if t.Seq == q.TurnSeq {
			return t, nil
		}
	}
	return readmodel.AgentChatTurn{}, CodeNotFound
}
