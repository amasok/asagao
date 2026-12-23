package agentwatch

import (
	"errors"

	"github.com/amasok/asagao/internal/i18n"
)

var (
	// What an agent is told when a request is refused (design-ask.md 4 章).
	tNotFound = i18n.New("そういう頼みごとはありません", "there is no such request")
	tTaken    = i18n.New("もう受け取られています。自分が受け取ったのに文章を失ったときだけ、again を付けて呼んでください",
		"the request was taken already: only if you took it and lost its text, call again with again")
	tCancelled = i18n.New("利用者が取り消しました。作業を続けないでください", "the user cancelled the request: stop working on it")
	tExpired   = i18n.New("頼みごとの期限が切れました。何もしないでください", "the request expired: do nothing")
	tNotTaken  = i18n.New("まだ受け取っていません。先に受け取ってください", "the request is not taken yet: take it first")
	tClosed    = i18n.New("この頼みごとはもう終わっています。前に渡した答え（か理由）は残っています",
		"the request has ended already: the answer (or the reason) given before is kept")
	tTargetGone = i18n.New("頼んだ相手がもう無いので、この頼みごとは終わらせました。何もしないでください",
		"what the request is about is not there any more, so it has ended: do nothing")

	tWatcherGone = i18n.New("見張りがいなくなりました。相手を選び直してください", "the agent is no longer watching: choose another")
	tNoTakes     = i18n.New("この見張りは頼みごとを受け取れません。相手を選び直してください", "this agent does not take requests: choose another")
	tTooMany     = i18n.New("終わっていない頼みごとが %d 件あります。取り消すか、答えを待ってください",
		"%d requests have not ended: cancel some, or wait for the answers")
	tChatWaits      = i18n.New("この会話の、前の頼みの答えを待っています", "this conversation waits for the answer to its last request")
	tAnsweredBefore = i18n.New("前の頼みに、もう答えが届いています", "the request before was answered already")
	tOnlyTUI        = i18n.New("見張り中のエージェントに頼めるのは、TUI だけです", "only the TUI asks a watching agent")

	tBadWatcher  = i18n.New("見張りの記録の形が違います", "the watcher's record is not valid")
	tWatcherBusy = i18n.New("この見張りは、ほかの呼び出しで待っています。30 秒待って、同じ --watcher で呼び直してください",
		"this watcher waits in another call: wait 30 seconds and call again with the same --watcher")
	tWatchersFull = i18n.New("見張りが %d 件いるので、記録できません", "%d agents are watching: this one cannot be recorded")

	tNoReason   = i18n.New("戻す理由がありません", "a reason is needed to give the request back")
	tLongReason = i18n.New("戻す理由は %d 文字までです", "the reason is at most %d characters")
)

// The errors of making a request: nothing was made.
var (
	// ErrWatcherGone: the watcher is not there (Gone) any more; ErrNoTakes: it takes none.
	ErrWatcherGone = i18n.Errorf(tWatcherGone)
	ErrNoTakes     = i18n.Errorf(tNoTakes)
	// ErrTooMany: MaxOpen have not ended; ErrChatWaits: one of the same conversation has not.
	ErrTooMany   = i18n.Errorf(tTooMany, MaxOpen)
	ErrChatWaits = i18n.Errorf(tChatWaits)
	// ErrAnsweredBefore: the request it was to replace was answered meanwhile.
	ErrAnsweredBefore = i18n.Errorf(tAnsweredBefore)
	// ErrOnlyTUI: someone else than the TUI's user asked.
	ErrOnlyTUI = i18n.Errorf(tOnlyTUI)
)

// The errors of recording a watcher, and of the reason a request is given back with.
var (
	ErrBadWatcher = i18n.Errorf(tBadWatcher)
	// ErrWatcherBusy: another command waits as the same watcher (the CLI's --watcher).
	ErrWatcherBusy = i18n.Errorf(tWatcherBusy)
	// ErrWatchersFull: MaxWatchers are recorded, and none of them is gone.
	ErrWatchersFull = i18n.Errorf(tWatchersFull, MaxWatchers)
	ErrNoReason     = i18n.Errorf(tNoReason)
	ErrLongReason   = i18n.Errorf(tLongReason, MaxReason)
)

// Why is the mark of why a step on a request was refused.
type Why string

const (
	NotFound     Why = "not_found"
	AlreadyTaken Why = "already_taken"
	WasCancelled Why = "cancelled"
	WasExpired   Why = "expired"
	NotTaken     Why = "not_taken"
	Closed       Why = "closed"
	// TargetGone: what it is about is not there any more; it has ended, given back.
	TargetGone Why = "gone"
)

var whyTexts = map[Why]i18n.Text{
	NotFound: tNotFound, AlreadyTaken: tTaken, WasCancelled: tCancelled,
	WasExpired: tExpired, NotTaken: tNotTaken, Closed: tClosed, TargetGone: tTargetGone,
}

// Refused is a step on a request that was refused: nothing changed.
type Refused struct{ Why Why }

func (r *Refused) Error() string { return r.Localize(i18n.Default()) }

// Localize is what to tell in l (i18n.Localizer).
func (r *Refused) Localize(l i18n.Lang) string { return whyTexts[r.Why].In(l) }

// WhyOf is why err refused a step ("" when it is not a refusal).
func WhyOf(err error) Why {
	var r *Refused
	if errors.As(err, &r) {
		return r.Why
	}
	return ""
}
