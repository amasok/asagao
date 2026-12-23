package app

import (
	"context"
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/amasok/asagao/internal/domain/agentwatch"
	"github.com/amasok/asagao/internal/domain/desk"
	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/readmodel"
	"github.com/amasok/asagao/internal/termsafe"
)

// What the user asks an agent that waits for it (Issue #361, openspec/changes/archive/2026-12-23-agent-watch
// design-ask.md): the TUI makes a request to one watcher, which takes and answers it or
// gives it back; the answer becomes a turn of a conversation (AgentChats). None of it is
// sent to Asana, and none of it approves anything.

// AgentWatchStore keeps the watching agents and the requests (store/agentwatch.go).
type AgentWatchStore interface {
	PutWatcher(ctx context.Context, w agentwatch.Watcher, now time.Time) error
	BeatWatcher(ctx context.Context, id string, waiting int, takes bool, now time.Time) error
	EndWatcher(ctx context.Context, id string, now time.Time) error
	Watchers(ctx context.Context) ([]agentwatch.Watcher, error)

	AddAgentRequest(ctx context.Context, r agentwatch.Request, replaces string, now time.Time) (agentwatch.Request, error)
	AgentRequest(ctx context.Context, id string) (agentwatch.Request, error)
	AgentRequests(ctx context.Context) ([]agentwatch.Request, error)
	WaitingRequestsFor(ctx context.Context, watcher string, now time.Time) ([]agentwatch.Request, error)
	TakeAgentRequest(ctx context.Context, id, watcher string, again bool, now time.Time) (agentwatch.Request, error)
	AnswerAgentRequest(ctx context.Context, id, watcher, answer string, now time.Time) (readmodel.AgentChatAdded, error)
	ReturnAgentRequest(ctx context.Context, id, watcher, reason string, now time.Time) error
	RefuseAgentRequest(ctx context.Context, id, watcher, reason string, now time.Time) error
	CancelAgentRequest(ctx context.Context, id string, now time.Time) error
	SeeAgentRequest(ctx context.Context, id string, now time.Time) error
}

// AgentRequests are the use cases on the requests, written as By.
//
// The watcher's id Take, Answer and Return are given is what says who calls: an entry point
// never shows it, nor takes it for a name (design.md 4.3). What they refuse is an
// *agentwatch.Refused (agentwatch.WhyOf is its mark).
type AgentRequests struct {
	Store AgentWatchStore
	Chats *AgentChats
	Query Query
	Clock Clock
	By    string
}

// AgentRequests is the use cases on the requests, written as WithDesk said.
func (u *UseCases) AgentRequests(clock Clock) *AgentRequests {
	return &AgentRequests{Store: u.ports.AgentWatch, Chats: u.AgentChats(clock), Query: u.Query(), Clock: clock, By: u.deskBy}
}

// NewAgentRequest is what the user asks a watcher. Only the TUI may name this type
// (archtest): no other entry point has a way to make a request (design.md 4.2).
type NewAgentRequest struct {
	_ struct{} // (no struct type of another package is assignable to it without its name)

	// Watcher is the id of the watcher it goes to (agentwatch.Default, or the user's choice).
	Watcher string
	// Scope, Task, Project and Marked are what it is about, as AskInput's; TargetName is
	// its name on the screen.
	Scope         AskScope
	Task, Project string
	Marked        []string
	TargetName    string
	Question      string
	// Stale: the details could not be fetched from Asana just before.
	Stale bool
	// ChatID is the conversation it goes on ("" starts one).
	ChatID string
	// Replaces is the request the user gives up for this one ("": none): cancelled once this
	// one is made, and only then.
	Replaces string
}

// Create makes a request for the user of the TUI. When the conversation in.ChatID is gone or
// full meanwhile it starts a new one, and moved says why (as AgentChats.ToContinueOrNew).
// Nothing is made with an error: agentwatch.ErrOnlyTUI for any other writer, and those of
// the store (ErrWatcherGone, ErrNoTakes, ErrTooMany, ErrChatWaits, and ErrAnsweredBefore
// when in.Replaces was answered meanwhile).
func (a *AgentRequests) Create(ctx context.Context, in NewAgentRequest) (r agentwatch.Request, moved string, err error) {
	if a.By != desk.ByTUI {
		return r, "", agentwatch.ErrOnlyTUI
	}
	question, err := AskQuestion(in.Question)
	if err != nil {
		return r, "", err
	}
	about := AskInput{Task: in.Task, Project: in.Project, Scope: in.Scope, Marked: in.Marked, For: AskForCommand}
	scope, err := askScopeOf(about)
	if err != nil {
		return r, "", err
	}
	target, err := a.Query.AskTarget(ctx, about)
	if err != nil {
		return r, "", err
	}
	var marked []string
	if scope == AskScopeMarked {
		if marked, err = checkMarked(in.Marked); err != nil {
			return r, "", err
		}
	}
	chat := ""
	if in.ChatID != "" {
		var ch readmodel.AgentChat
		if ch, moved, err = a.Chats.ToContinueOrNew(ctx, in.ChatID, scope, target); err != nil {
			return r, "", err
		}
		chat = ch.ID
	}
	r, err = a.Store.AddAgentRequest(ctx, agentwatch.Request{Watcher: in.Watcher, Scope: string(scope), TargetGID: target, MarkedGIDs: marked,
		TargetName: termsafe.String(in.TargetName), Question: question, Stale: in.Stale, ChatID: chat, AskedBy: a.By}, in.Replaces, a.Clock())
	if err != nil {
		return agentwatch.Request{}, "", err
	}
	return r, moved, nil
}

// TakeInput is how a request is taken. Markdown, AnswerWith, ReadWith and Redact are
// AskInput's.
type TakeInput struct {
	// Again gives the text once more to the watcher that took the request and lost it.
	Again                bool
	Markdown             func(html, plain string) string
	AnswerWith, ReadWith string
	Redact               *readmodel.Redactor
}

// TakenRequest is a request taken: Text is what the agent is asked (AskText).
type TakenRequest struct {
	ID    string `json:"id"`
	Text  string `json:"text"`
	Scope string `json:"scope"`
	// TargetGID is what it is about; MarkedGIDs instead for the marked tasks.
	TargetGID  string   `json:"target_gid,omitempty"`
	MarkedGIDs []string `json:"marked_gids,omitempty"`
	// Turn is the turn of the conversation the answer is to be, as it is now.
	Turn    int    `json:"turn"`
	AskedAt string `json:"asked_at"`
}

// Take gives request id to watcher, which it was made to: once, or with in.Again once more
// to the one that took it. The text is made of the cache first. When it can never be (the
// task is gone) the request ends as one given back, saying why, and is refused
// (agentwatch.TargetGone): it would be told of at every wait until it expires otherwise.
// When something else fails, or with in.Again, it stays as it is.
func (a *AgentRequests) Take(ctx context.Context, id, watcher string, in TakeInput) (TakenRequest, error) {
	r, err := a.Get(ctx, id)
	if err != nil {
		return TakenRequest{}, sayWhy(err)
	}
	step := agentwatch.StepTake
	if in.Again {
		step = agentwatch.StepTakeAgain
	}
	if err := agentwatch.Check(r, step, watcher, a.Clock()); err != nil {
		return TakenRequest{}, sayWhy(err)
	}
	ask := AskInput{Scope: AskScope(r.Scope), Question: r.Question, Stale: r.Stale, Now: a.Clock(), For: AskForWatcher,
		Markdown: in.Markdown, AnswerWith: in.AnswerWith, ReadWith: in.ReadWith, Redact: in.Redact}
	out := TakenRequest{ID: r.ID, Scope: r.Scope, Turn: 1, AskedAt: r.AskedAt.Format(time.RFC3339)}
	switch ask.Scope {
	case AskScopeMarked:
		ask.Marked, out.MarkedGIDs = r.MarkedGIDs, r.MarkedGIDs
	case AskScopeProject:
		ask.Project, out.TargetGID = r.TargetGID, r.TargetGID
	default:
		ask.Task, out.TargetGID = r.TargetGID, r.TargetGID
	}
	if r.ChatID != "" { // (gone or full meanwhile: the answer starts a new one)
		ch, _, err := a.Chats.ToContinueOrNew(ctx, r.ChatID, ask.Scope, r.TargetGID)
		if err != nil {
			return TakenRequest{}, a.noText(ctx, r, watcher, in.Again, err)
		}
		ask.History = History(ch)
		if n := len(ch.TurnList); n > 0 {
			out.Turn = ch.TurnList[n-1].Seq + 1
		}
	}
	res, err := a.Query.AskText(ctx, i18n.En, ask)
	if err != nil {
		return TakenRequest{}, a.noText(ctx, r, watcher, in.Again, err)
	}
	out.Text = termsafe.String(res.Text)
	if _, err := a.Store.TakeAgentRequest(ctx, r.ID, watcher, in.Again, a.Clock()); err != nil {
		return TakenRequest{}, sayWhy(err)
	}
	return out, nil
}

// noText is what to tell watcher when err kept the text of r from being made; r is ended
// first when err stays however often it is tried.
func (a *AgentRequests) noText(ctx context.Context, r agentwatch.Request, watcher string, again bool, err error) error {
	if again || !neverAsked(err) {
		return err
	}
	reason, bad := agentwatch.Reason(tRequestGoneReason.F(i18n.Default(), i18n.Message(i18n.Default(), err)))
	if bad != nil { // (too long)
		reason = i18n.Message(i18n.Default(), &agentwatch.Refused{Why: agentwatch.TargetGone})
	}
	if err := a.Store.RefuseAgentRequest(ctx, r.ID, watcher, reason, a.Clock()); err != nil {
		return sayWhy(err)
	}
	return i18n.Errorf(tRequestGone, string(agentwatch.TargetGone), &agentwatch.Refused{Why: agentwatch.TargetGone}, err)
}

// neverAsked reports whether err, of AskText or of the conversation, says that there is
// nothing to ask about: the same however often it is tried, unlike a failure of the store
// or a call given up.
func neverAsked(err error) bool {
	if errors.Is(err, readmodel.ErrNotFound) || errors.Is(err, ErrAskGitHub) {
		return true
	}
	var said *i18n.Error
	return errors.As(err, &said) && slices.Contains([]i18n.Text{tAskNotCached, tAskNoTask, tAskNoTaskBecaus, tAskMarkedGone,
		tAskProjectUnsynced, tChatOther}, said.Text)
}

// sayWhy is err, a refusal with its mark (agentwatch.Why) before what to do, for the agent.
func sayWhy(err error) error {
	if why := agentwatch.WhyOf(err); why != "" {
		return i18n.Errorf(tRequestRefused, string(why), err)
	}
	return err
}

// Answer ends request id, which watcher took, with answer (Markdown): a turn of the
// conversation it was asked in. One over readmodel.MaxAgentChatAnswer bytes is refused, not
// cut, so that the agent can give a shorter one.
func (a *AgentRequests) Answer(ctx context.Context, id, watcher, answer string) (readmodel.AgentChatAdded, error) {
	if len(answer) > readmodel.MaxAgentChatAnswer {
		return readmodel.AgentChatAdded{}, i18n.Errorf(tRequestAnswerLong, readmodel.MaxAgentChatAnswer>>10)
	}
	answer = termsafe.String(answer)
	if strings.TrimSpace(answer) == "" {
		return readmodel.AgentChatAdded{}, i18n.Errorf(tRequestAnswerEmpty)
	}
	if len(answer) > readmodel.MaxAgentChatAnswer { // (invalid UTF-8 grew)
		return readmodel.AgentChatAdded{}, i18n.Errorf(tRequestAnswerLong, readmodel.MaxAgentChatAnswer>>10)
	}
	id, err := agentRequestID(id)
	if err != nil {
		return readmodel.AgentChatAdded{}, sayWhy(err)
	}
	added, err := a.Store.AnswerAgentRequest(ctx, id, watcher, answer, a.Clock())
	return added, sayWhy(err)
}

// Return ends request id, which watcher took, without an answer: it cannot do it, for
// reason.
func (a *AgentRequests) Return(ctx context.Context, id, watcher, reason string) error {
	reason, err := agentwatch.Reason(reason)
	if err != nil {
		return err
	}
	if id, err = agentRequestID(id); err != nil {
		return sayWhy(err)
	}
	return sayWhy(a.Store.ReturnAgentRequest(ctx, id, watcher, reason, a.Clock()))
}

// Cancel ends request id for the user: refused (agentwatch.ErrOnlyTUI) for any other
// writer than the TUI, as Create.
func (a *AgentRequests) Cancel(ctx context.Context, id string) error {
	if a.By != desk.ByTUI {
		return agentwatch.ErrOnlyTUI
	}
	id, err := agentRequestID(id)
	if err != nil {
		return err
	}
	return a.Store.CancelAgentRequest(ctx, id, a.Clock())
}

// See records that the user saw how request id ended (the TUI's only, as Cancel).
func (a *AgentRequests) See(ctx context.Context, id string) error {
	if a.By != desk.ByTUI {
		return agentwatch.ErrOnlyTUI
	}
	id, err := agentRequestID(id)
	if err != nil {
		return err
	}
	return a.Store.SeeAgentRequest(ctx, id, a.Clock())
}

// Get is request id, its State what it is now; an *agentwatch.Refused when it is not there.
func (a *AgentRequests) Get(ctx context.Context, id string) (agentwatch.Request, error) {
	id, err := agentRequestID(id)
	if err != nil {
		return agentwatch.Request{}, err
	}
	r, err := a.Store.AgentRequest(ctx, id)
	if errors.Is(err, readmodel.ErrNotFound) {
		return r, &agentwatch.Refused{Why: agentwatch.NotFound}
	} else if err != nil {
		return r, err
	}
	r.State = agentwatch.RequestStateOf(r, a.Clock())
	return r, nil
}

// List is all the requests kept, the newest first, the State of each what it is now.
func (a *AgentRequests) List(ctx context.Context) ([]agentwatch.Request, error) {
	rs, err := a.Store.AgentRequests(ctx)
	now := a.Clock()
	for i := range rs {
		rs[i].State = agentwatch.RequestStateOf(rs[i], now)
	}
	return rs, err
}

// WatcherNow is a watcher with what it looks like now.
type WatcherNow struct {
	agentwatch.Watcher
	State agentwatch.State
}

// Watchers are the watchers that are there now (Watching or Busy), the newest first. Their
// ids are for Create only, never to be shown.
func (a *AgentRequests) Watchers(ctx context.Context) ([]WatcherNow, error) {
	ws, err := a.Store.Watchers(ctx)
	if err != nil {
		return nil, err
	}
	now := a.Clock()
	var out []WatcherNow
	for _, w := range ws {
		if st := agentwatch.StateOf(w, now); st != agentwatch.Gone {
			out = append(out, WatcherNow{Watcher: w, State: st})
		}
	}
	return out, nil
}

// AgentsNow is what a screen shows of the watchers and the requests, read together.
type AgentsNow struct {
	// At is when it was read.
	At time.Time
	// Watchers are all recorded, those gone too: agentwatch.StateOf tells. Their ids are for
	// Create only, never to be shown.
	Watchers []agentwatch.Watcher
	// Requests are those kept, the newest first, the State of each what it was at At.
	Requests []agentwatch.Request
}

// Here are the watchers that are there: Watching or Busy.
func (n AgentsNow) Here() []agentwatch.Watcher {
	var out []agentwatch.Watcher
	for _, w := range n.Watchers {
		if agentwatch.StateOf(w, n.At) != agentwatch.Gone {
			out = append(out, w)
		}
	}
	return out
}

// Watcher is the watcher of id (the zero one when it is not recorded).
func (n AgentsNow) Watcher(id string) agentwatch.Watcher {
	for _, w := range n.Watchers {
		if w.ID == id {
			return w
		}
	}
	return agentwatch.Watcher{}
}

// Now reads the watchers and the requests.
func (a *AgentRequests) Now(ctx context.Context) (AgentsNow, error) {
	now := AgentsNow{At: a.Clock()}
	var err error
	if now.Watchers, err = a.Store.Watchers(ctx); err != nil {
		return now, err
	}
	now.Requests, err = a.List(ctx)
	return now, err
}

// agentRequestID is the request id names: what is no id is refused as one that is not there.
func agentRequestID(id string) (string, error) {
	id, ok := agentwatch.ParseRequestID(id)
	if !ok {
		return "", &agentwatch.Refused{Why: agentwatch.NotFound}
	}
	return id, nil
}
