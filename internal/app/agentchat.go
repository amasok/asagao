package app

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/readmodel"
	"github.com/amasok/asagao/internal/termsafe"
)

// The conversations with the agent of [agent] (Issue #262, openspec/changes/archive/2026-12-15-agent-chat
// design.md 1・4 章): asagao keeps the questions and answers, and puts them in the next
// question's text (AskInput.History). A turn is added only when its answer came back.

// AgentChatStore keeps the conversations (store/agentchat.go).
type AgentChatStore interface {
	AddAgentChatTurn(ctx context.Context, in readmodel.AgentChatTurnIn, now time.Time) (readmodel.AgentChatAdded, error)
	AgentChat(ctx context.Context, id string) (readmodel.AgentChat, error)
	AgentChats(ctx context.Context, f readmodel.AgentChatFilter) ([]readmodel.AgentChatSummary, error)
	LatestAgentChat(ctx context.Context, scope, target string) (string, error)
	DeleteAgentChat(ctx context.Context, id string) error
	// DeleteAgentTalks deletes every conversation and every request to a watching agent, as
	// a reset does.
	DeleteAgentTalks(ctx context.Context) error
	// UpdateAgentChatApplied rewrites a turn's applied with fn, in one transaction begun
	// with the write lock (agentchat_apply.go).
	UpdateAgentChatApplied(ctx context.Context, id string, seq int,
		fn func([]readmodel.AgentChatApplied) ([]readmodel.AgentChatApplied, error)) error
	// DeskHolding is the local-only task or comment that by made from from on and before
	// until, whose last line starts with one of texts ("" for none).
	DeskHolding(ctx context.Context, by string, from, until time.Time, texts []string) (string, error)
}

// agentChatPrefix starts a conversation's id ("chat:" and 16 hex digits).
const agentChatPrefix = "chat:"

// AgentChats are the use cases on the conversations, written as By.
type AgentChats struct {
	Store AgentChatStore
	Clock Clock
	By    string
}

// AgentChats is the use cases on the conversations, written as WithDesk said (the entry
// point's writer: tui, cli, cli:agent).
func (u *UseCases) AgentChats(clock Clock) *AgentChats {
	return &AgentChats{Store: u.ports.AgentChats, Clock: clock, By: u.deskBy}
}

// ParseAgentChatID is the id s names: "chat:" and 16 hex digits, or the 16 digits alone
// (upper case is read as lower case). An error for anything else.
func ParseAgentChatID(s string) (string, error) {
	s = strings.ToLower(strings.TrimSpace(s))
	s = strings.TrimPrefix(s, agentChatPrefix)
	if len(s) != 16 || strings.Trim(s, "0123456789abcdef") != "" {
		return "", i18n.Errorf(tChatBadID)
	}
	return agentChatPrefix + s, nil
}

// chatGoneError is a conversation that is not there: readmodel.ErrNotFound, in the words
// that name it.
type chatGoneError struct{ id string }

func (e *chatGoneError) Error() string               { return e.Localize(i18n.Default()) }
func (e *chatGoneError) Localize(l i18n.Lang) string { return tChatNotFound.F(l, e.id) }
func (e *chatGoneError) Unwrap() error               { return readmodel.ErrNotFound }

// Get is conversation id with its turns; readmodel.ErrNotFound when it is not there.
func (c *AgentChats) Get(ctx context.Context, id string) (readmodel.AgentChat, error) {
	id, err := ParseAgentChatID(id)
	if err != nil {
		return readmodel.AgentChat{}, err
	}
	ch, err := c.Store.AgentChat(ctx, id)
	if errors.Is(err, readmodel.ErrNotFound) {
		return readmodel.AgentChat{}, &chatGoneError{id: id}
	}
	return ch, err
}

// List is the conversations of f, the newest first.
func (c *AgentChats) List(ctx context.Context, f readmodel.AgentChatFilter) ([]readmodel.AgentChatSummary, error) {
	return c.Store.AgentChats(ctx, f)
}

// Delete deletes conversation id.
func (c *AgentChats) Delete(ctx context.Context, id string) error {
	id, err := ParseAgentChatID(id)
	if err != nil {
		return err
	}
	if err := c.Store.DeleteAgentChat(ctx, id); errors.Is(err, readmodel.ErrNotFound) {
		return i18n.Errorf(tChatNotFound, id)
	} else if err != nil {
		return err
	}
	return nil
}

// DeleteAll deletes every conversation, and every request to a watching agent (a logout: both
// tell of the account's tasks).
func (c *AgentChats) DeleteAll(ctx context.Context) error { return c.Store.DeleteAgentTalks(ctx) }

// Latest is the id of the newest conversation of scope about target ("" for none).
func (c *AgentChats) Latest(ctx context.Context, scope AskScope, target string) (string, error) {
	return c.Store.LatestAgentChat(ctx, string(scope), target)
}

// Of is conversation id when it is of scope and about target: refused otherwise (a
// conversation's scope and target are fixed when it starts). MCP's ask_task and
// ask_project put its turns in their text without adding one (design.md 6 章の段 3), so a
// full conversation is not refused here.
func (c *AgentChats) Of(ctx context.Context, id string, scope AskScope, target string) (readmodel.AgentChat, error) {
	ch, err := c.Get(ctx, id)
	if err != nil {
		return readmodel.AgentChat{}, err
	}
	if ch.Scope != string(scope) || ch.TargetGID != target {
		return readmodel.AgentChat{}, i18n.Errorf(tChatOther, ch.ID, ch.Scope, ch.TargetGID)
	}
	return ch, nil
}

// ToContinue is conversation id, to ask its next question about target in scope: refused
// when it is of another scope or target (a conversation's are fixed when it starts), and
// when it has its most turns (start a new one).
func (c *AgentChats) ToContinue(ctx context.Context, id string, scope AskScope, target string) (readmodel.AgentChat, error) {
	ch, err := c.Of(ctx, id, scope, target)
	if err != nil {
		return readmodel.AgentChat{}, err
	}
	if len(ch.TurnList) >= readmodel.MaxAgentChatTurns {
		return readmodel.AgentChat{}, i18n.Errorf(tChatFull, readmodel.MaxAgentChatTurns)
	}
	return ch, nil
}

// ToContinueOrNew is ToContinue for a screen that shows conversation id (the TUI): when the
// conversation is gone (deleted elsewhere, or cleared away) or full meanwhile, it is not
// refused but the question starts a new one: the conversation returned is empty (its ID
// ""), and moved says why (readmodel.AgentChatGone, readmodel.AgentChatFull). One of
// another scope or target is still refused.
func (c *AgentChats) ToContinueOrNew(ctx context.Context, id string, scope AskScope, target string) (readmodel.AgentChat, string, error) {
	pid, err := ParseAgentChatID(id)
	if err != nil {
		return readmodel.AgentChat{}, "", err
	}
	if _, err := c.Store.AgentChat(ctx, pid); errors.Is(err, readmodel.ErrNotFound) {
		return readmodel.AgentChat{}, readmodel.AgentChatGone, nil
	} else if err != nil {
		return readmodel.AgentChat{}, "", err
	}
	ch, err := c.Of(ctx, pid, scope, target)
	if err != nil {
		return readmodel.AgentChat{}, "", err
	}
	if len(ch.TurnList) >= readmodel.MaxAgentChatTurns {
		return readmodel.AgentChat{}, readmodel.AgentChatFull, nil
	}
	return ch, "", nil
}

// AgentChatTurn is a turn whose answer came back, to add.
type AgentChatTurn struct {
	// ChatID is the conversation it was asked in ("" starts one).
	ChatID     string
	Scope      AskScope
	Target     string
	TargetName string
	// Marked are the tasks asked about (AskScopeMarked), the gone ones too: AskInput.Marked.
	Marked []string
	// Agent names the agent of [agent] (its command, or exchange_dir).
	Agent    string
	Question string
	Answer   string
	// Truncated: the answer was cut at the most bytes kept.
	Truncated bool
	Took      time.Duration
}

// Add keeps a turn whose answer came back (design.md 4 章). When its conversation was
// deleted or filled meanwhile, it starts a new one (Moved says why). The question and the
// answer are kept without terminal control characters, the answer cut at
// readmodel.MaxAgentChatAnswer bytes.
func (c *AgentChats) Add(ctx context.Context, t AgentChatTurn) (readmodel.AgentChatAdded, error) {
	scope, err := askScopeOf(AskInput{Scope: t.Scope})
	if err != nil {
		return readmodel.AgentChatAdded{}, err
	}
	if scope == AskScopeMarked {
		if t.Marked, err = checkMarked(t.Marked); err != nil {
			return readmodel.AgentChatAdded{}, err
		}
	} else {
		t.Marked = nil
	}
	question, err := AskQuestion(t.Question)
	if err != nil {
		return readmodel.AgentChatAdded{}, err
	}
	if t.ChatID != "" {
		if t.ChatID, err = ParseAgentChatID(t.ChatID); err != nil {
			return readmodel.AgentChatAdded{}, err
		}
	}
	answer := strings.ToValidUTF8(termsafe.String(t.Answer), "�")
	if len(answer) > readmodel.MaxAgentChatAnswer {
		answer, t.Truncated = cutBytes(answer, readmodel.MaxAgentChatAnswer), true
	}
	if strings.TrimSpace(t.Target) == "" {
		return readmodel.AgentChatAdded{}, i18n.Errorf(tChatNoTarget)
	}
	by := c.By
	if by == "" {
		by = "cli"
	}
	added, err := c.Store.AddAgentChatTurn(ctx, readmodel.AgentChatTurnIn{
		ChatID: t.ChatID, Scope: string(scope), TargetGID: t.Target, MarkedGIDs: t.Marked,
		TargetName: termsafe.String(t.TargetName), Agent: termsafe.String(t.Agent), By: by,
		Question: question, Answer: answer, Truncated: t.Truncated, TookMS: t.Took.Milliseconds(),
	}, c.Clock())
	if err != nil {
		return readmodel.AgentChatAdded{}, err
	}
	return added, nil
}

// History is ch's turns as AskInput.History takes them.
func History(ch readmodel.AgentChat) []AskTurn {
	out := make([]AskTurn, 0, len(ch.TurnList))
	for _, t := range ch.TurnList {
		out = append(out, AskTurn{Seq: t.Seq, Question: t.Question, Answer: t.Answer})
	}
	return out
}
