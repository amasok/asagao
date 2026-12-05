package readmodel

import (
	"errors"

	"github.com/amasok/asagao/internal/domain/plan"
)

// ErrNotFound is returned when a task or project is not in the local store.
var ErrNotFound = errors.New("not found in local store")

// ErrAmbiguous is returned when a project name matches more than one project.
var ErrAmbiguous = errors.New("ambiguous name")

// ErrPushBusy is returned by TryLockPush when another process (or goroutine) is sending
// the outbox.
var ErrPushBusy = errors.New("別のプロセスが未送信の変更を送信中です")

// ErrAccountChanged is returned by Push when the logged-in Asana account is not the one
// the local data belongs to: Asana answers 404 for everything, which must not be taken as
// deletions.
var ErrAccountChanged = errors.New("ログイン中の Asana アカウントが、ローカルのデータを同期したアカウントと違うため送れません")

// ErrNotLoggedIn is no Asana login: neither ASANA_TOKEN nor stored credentials
// (internal/auth gives the same value under the same name; the entry points look at this
// one, #104).
var ErrNotLoggedIn = errors.New("not logged in. Save a Personal Access Token (made at https://app.asana.com/0/my-apps)" +
	" with `asagao auth login --pat`, or log in with OAuth by `asagao auth login`")

// ErrLoginReplaced is a running OAuth session finding the store now holds a login for
// another (or an unknown) user (internal/auth gives the same value under the same name).
var ErrLoginReplaced = errors.New("別の場所で別のアカウントにログインし直されました。新しいログインで同期し直します")

// ErrUnsentChanges is returned by Reset (without force) when local changes have not been
// sent to Asana yet; Reset then deletes nothing.
var ErrUnsentChanges = errors.New("Asana に送っていない変更があります")

// The errors of the sync that the entry points look at (internal/sync gives the same
// values under the same names).
var (
	// ErrOffline is returned by online-only operations when there is no API client.
	ErrOffline = errors.New("オンラインのときだけできる操作です")
	// ErrPullOnly is returned by Push on a sync that only pulls (the read-only MCP server).
	ErrPullOnly = errors.New("read-only: queued changes are not sent")
	// ErrNotSettled reports that a task a send may have made was not found, but so soon
	// after it was sent that Asana may not list it yet: look again later.
	ErrNotSettled = errors.New("Asana にまだ出ていないかもしれないので、次の同期のあとにもう一度確かめます")
	// ErrRemoteSearchUnavailable is returned by a search in Asana when the workspace's plan
	// offers neither the search API nor typeahead.
	ErrRemoteSearchUnavailable = errors.New(PlanUnavailableMessage(plan.Typeahead))
	// ErrCustomIDUnavailable is returned when the workspace's plan does not give tasks by
	// custom ID (Asana answered 402, now or before).
	ErrCustomIDUnavailable = errors.New(PlanUnavailableMessage(plan.CustomID))
)
