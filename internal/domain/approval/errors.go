package approval

import (
	"errors"

	"github.com/amasok/asagao/internal/i18n"
)

var (
	tUndecided = i18n.New("書き込みの承認の方針が決まっていません（入口の誤りです）。書き込みませんでした",
		"no approval decision for this write (a bug of the entry point); nothing was written")
	tNoWriter = i18n.New("書き手の分からない書き込みです（入口の誤りです）。書き込みませんでした",
		"a write that does not say who writes (a bug of the entry point); nothing was written")
	tFold = i18n.New("承認待ちの変更と、ほかの変更を混ぜられません。書き込みませんでした",
		"changes awaiting approval and other changes cannot be mixed; nothing was written")
	tFoldUsed = i18n.New("承認待ち %s がこれを使っています。先に承認待ちを捨ててください",
		"approval %s awaiting uses this; discard it first")
	tSealed = i18n.New("この承認待ちはもう閉じています。書き込みませんでした",
		"this approval is closed; nothing was written")
	// (whether the settings, --require-approval or ASAGAO_REQUIRE_APPROVAL require it is not
	// said: Issue #250)
	tRequired = i18n.New(`承認が必須なので、エージェントは outbox を操作できません。TUI で行ってください`,
		`approval is required, so agents cannot work on the outbox; use the TUI`)
	tNotReady = i18n.New("この承認待ちは承認できる状態ではありません", "this approval cannot be approved in its state")
	tNotHuman = i18n.New("承認と承認待ちを捨てるのは、TUI だけでできます",
		"only the TUI approves and discards approvals")
	tWebWrite = i18n.New("asagao web は承認だけができます。書き込みませんでした",
		"asagao web only approves; nothing was written")
	tDirect = i18n.New(`承認待ちに積めない書き込みです（承認が必須です）。TUI で行ってください`,
		`this write cannot wait for approval (approval is required); use the TUI`)
)

// The errors of the approvals (design.md 3).
var (
	// ErrUndecided: an agent's write whose context carries no Decision (an entry point
	// that forgot to decide): never written, never sent.
	ErrUndecided = i18n.Errorf(tUndecided)
	// ErrNoWriter: a write whose context names no writer, and is not the push's own
	// (audit.Internal) nor the approvals' (Managing): never written, never sent (Issue #385).
	ErrNoWriter = i18n.Errorf(tNoWriter)
	// ErrFold: a write that would change an entry of another approval, or of the user's.
	ErrFold = i18n.Errorf(tFold)
	// ErrSealed: a write added to an approval whose call ended, or not awaiting any more.
	ErrSealed = i18n.Errorf(tSealed)
	// ErrRequired: an agent's outbox tool (resolve, retry, discard) with approval required.
	ErrRequired = i18n.Errorf(tRequired)
	// ErrDirect: a write that does not go through the outbox (sent at once) in a call
	// whose writes wait for approval.
	ErrDirect = i18n.Errorf(tDirect)
	// ErrNotHuman: an approval or a discard of one by someone else than a human entry
	// point (the TUI; asagao web with #247).
	ErrNotHuman = i18n.Errorf(tNotHuman)
	// ErrNotReady: an approval that may not be approved now (unsealed: its call goes on;
	// sending, done or discarded).
	ErrNotReady = i18n.Errorf(tNotReady)
	// ErrWebWrite: a write by asagao web (audit.ByWeb) that is not its approval's own
	// (approval.Managing): the browser's entry point only approves (Issue #247, design.md
	// 2.1).
	ErrWebWrite = i18n.Errorf(tWebWrite)
)

// UsedError is ErrFold for the user's write that would take with it an entry of approval
// ID (what it uses: a task, a comment the user created and did not send).
type UsedError struct{ ID string }

func (e *UsedError) Error() string { return e.Localize(i18n.Default()) }

// Localize writes the error in l.
func (e *UsedError) Localize(l i18n.Lang) string { return tFoldUsed.F(l, e.ID) }

// Is makes errors.Is(err, ErrFold) true.
func (e *UsedError) Is(target error) bool { return target == ErrFold }

// IsFold reports whether err is ErrFold (UsedError among them).
func IsFold(err error) bool { return errors.Is(err, ErrFold) }

var (
	tNotFound   = i18n.New("承認待ちが見つかりません（approval not found）", "approval not found")
	tIncomplete = i18n.New("この承認待ちの行の一部がキャッシュから消えています。捨ててください",
		"some entries of this approval are no longer in the cache; discard it")
	tWaitsFor = i18n.New("先に積まれた承認待ち %s が同じ欄を変えます。先にそちらを承認するか捨ててください",
		"approval %s, queued earlier, changes the same field; approve or discard it first")
)

// ErrNotFound: no approval has the ID (or it is not an approval's ID).
var ErrNotFound = i18n.Errorf(tNotFound)

// ErrIncomplete: an approval with fewer entries than it was sealed with (one was dropped):
// not shown for approving (it would only fail when sent).
var ErrIncomplete = i18n.Errorf(tIncomplete)

// WaitsForError is an approval that changes a field of a task an approval queued earlier
// changes too, while that one is not decided (awaiting, held or failed): its before is
// the earlier one's value, which Asana does not have. It is approved once the earlier one
// is approved or discarded (its base is then made again from what was decided).
type WaitsForError struct{ ID string }

func (e *WaitsForError) Error() string { return e.Localize(i18n.Default()) }

// Localize writes the error in l.
func (e *WaitsForError) Localize(l i18n.Lang) string { return tWaitsFor.F(l, e.ID) }
