package readmodel

import (
	"errors"

	"github.com/amasok/asagao/internal/domain/plan"
	"github.com/amasok/asagao/internal/i18n"
)

// ErrNotFound is returned when a task or project is not in the local store.
var ErrNotFound = i18n.Errorf(tNotFound)

// ErrNoSuchName is ErrNotFound (errors.Is says so) for a lookup by a name, or by a name or
// a gid: it says to check the name, not only the gid (#236).
var ErrNoSuchName error = noSuchName{}

type noSuchName struct{}

func (noSuchName) Error() string               { return tNoSuchName.In(i18n.Default()) }
func (noSuchName) Localize(l i18n.Lang) string { return tNoSuchName.In(l) }
func (noSuchName) Is(target error) bool        { return target == ErrNotFound }

// ErrAmbiguous is returned when a project name matches more than one project.
var ErrAmbiguous = errors.New("ambiguous name")

// ErrNoWorkspace is returned for the default workspace before the first sync.
var ErrNoWorkspace = i18n.Errorf(tNoWorkspaceYet)

// ErrPushBusy is returned by TryLockPush when another process (or goroutine) is sending
// the outbox.
var ErrPushBusy = i18n.Errorf(tPushBusy)

// ErrEnding stops a sync that was about to send while asagao ends (SyncOptions.BeginSend):
// what waits in the outbox stays there, for the next sync.
var ErrEnding = i18n.Errorf(tEnding)

// ErrAccountChanged is returned by Push when the logged-in Asana account is not the one
// the local data belongs to: Asana answers 404 for everything, which must not be taken as
// deletions.
var ErrAccountChanged = i18n.Errorf(tAccountChanged)

// ErrNotLoggedIn is no Asana login: neither ASANA_TOKEN nor stored credentials
// (internal/auth gives the same value under the same name; the entry points look at this
// one, #104). It is in English in either language, like the rest of the way to the first
// sync (Issue #171, openspec/specs/docs-and-help).
var ErrNotLoggedIn = errors.New("not logged in. " + LoginHowTo)

// LoginHowTo is how to log in, as ErrNotLoggedIn says it (auth status prints it under its
// own "Not logged in" line, #211).
const LoginHowTo = "Save a Personal Access Token (made at https://app.asana.com/0/my-apps)" +
	" with `asagao auth login --pat`, or log in with OAuth by `asagao auth login`"

// ErrLoginReplaced is a running OAuth session finding the store now holds a login for
// another (or an unknown) user (internal/auth gives the same value under the same name).
var ErrLoginReplaced = i18n.Errorf(tLoginReplaced)

// ErrUnsentChanges is returned by Reset (without force) when local changes have not been
// sent to Asana yet; Reset then deletes nothing.
var ErrUnsentChanges = i18n.Errorf(tUnsentChanges)

// The errors of the sync that the entry points look at (internal/sync gives the same
// values under the same names).
var (
	// ErrOffline is returned by online-only operations when there is no API client.
	ErrOffline = i18n.Errorf(tOffline)
	// ErrPullOnly is returned by Push on a sync that only pulls, and by what writes Asana or
	// GitHub on a server that sends nothing (`asagao mcp --read-only` or `--pull-only`).
	ErrPullOnly = errors.New("this server sends nothing (--read-only or --pull-only): queued changes are not sent; the user's sync (the TUI or `asagao sync`) sends them")
	// ErrToolNotListed is a call of a tool the MCP server does not list (its group is not
	// enabled, `asagao mcp --tools`, Issue #314): nothing was done.
	ErrToolNotListed = errors.New("this tool is not on this server (its group is not enabled: asagao mcp --tools)")
	// ErrNotSettled reports that a task a send may have made was not found, but so soon
	// after it was sent that Asana may not list it yet: look again later.
	ErrNotSettled = i18n.Errorf(tNotSettled)
	// ErrRemoteSearchUnavailable is returned by a search in Asana when the workspace's plan
	// offers neither the search API nor typeahead.
	ErrRemoteSearchUnavailable error = &planSentinel{plan.Typeahead}
	// ErrCustomIDUnavailable is returned when the workspace's plan does not give tasks by
	// custom ID (Asana answered 402, now or before).
	ErrCustomIDUnavailable error = &planSentinel{plan.CustomID}
)
