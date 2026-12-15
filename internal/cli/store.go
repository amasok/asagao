package cli

import (
	"context"
	"time"

	usecase "github.com/amasok/asagao/internal/app"
	"github.com/amasok/asagao/internal/audit"
	"github.com/amasok/asagao/internal/settings"
)

// Store is what the commands do with the local store itself, besides reading and writing
// the cache through the use cases: closing it, copying it for --dry-run, and the account's
// state that logging in changes.
type Store interface {
	// SetInboxWriteForbidden records whether the login may mark notifications.
	SetInboxWriteForbidden(ctx context.Context, forbidden bool) error
	// SyncedMeGID is the account the local data was synced with ("" before the first sync).
	SyncedMeGID(ctx context.Context) (string, error)
	// CopyTo writes a copy of the store to a new file (for --dry-run).
	CopyTo(ctx context.Context, dst string) error
	// SetAttachmentDir is where the attachment files it may delete are (a dry run's own).
	SetAttachmentDir(dir string)
	// SetAudit sets the record of the writes it appends to (nil for a dry run's copy: what
	// it writes is not written).
	SetAudit(l *audit.Log)
	// BumpGitHubGeneration moves GitHub's login generation on (a GitHub login), so that a
	// running TUI or MCP server reads the token again.
	BumpGitHubGeneration(ctx context.Context) (int64, error)
	// LoginGitHub records a GitHub login: the generation moves on, and a sync opens the
	// token store from then on (until a logout).
	LoginGitHub(ctx context.Context) (int64, error)
	// LogoutGitHub empties GitHub's cache (a GitHub logout); the links made by hand stay.
	// dropped is how many of GitHub's changes not sent went to the dropped changes.
	LogoutGitHub(ctx context.Context) (dropped int, err error)
	// SchemaChanged reports whether another asagao migrated the store meanwhile (asagao
	// web stops then).
	SchemaChanged(ctx context.Context) (bool, error)
	Close() error
}

// Local is the local store the commands work on, with what internal/wire builds on it:
// the use cases (which the TUI and the MCP server are started with too) and the Asana
// service over it, which the commands reach through an app.Remote (app.remote). It comes
// from Wiring.OpenStore; the CLI does not import the store nor the sync.
type Local struct {
	Store
	App *usecase.UseCases
	// Port is the Asana service over the store for api (nil: none, for the attachments
	// downloaded before), with the [sync] settings of cfg, downloading attachments to
	// cacheDir ("" the default).
	Port func(api usecase.AsanaClient, cfg settings.Config, cacheDir string) (usecase.AsanaPort, error)
	// GitHub connects to GitHub's provider over the store, reading the token with load
	// (nil: GitHub is not used). Links resolves the pull requests' references (nil: none).
	GitHub func(ctx context.Context, cfg settings.Config, load func(context.Context) (string, error)) (usecase.Provider, error)
	Links  *usecase.PullLinks
	// remote is the command's Remote over the store (app.remote), made when first asked.
	remote *usecase.Remote
	// call is the context of the command that opened it: its approval is sealed when the
	// store closes (Issue #246).
	call context.Context
}

// Close stops a connection to Asana still being made (so that a 1Password prompt does
// not outlive the command), seals the approval of the command's writes (they wait for the
// user's, nothing more is added to them) and closes the store.
func (l *Local) Close() error {
	l.remote.Close()
	if l.App != nil && l.call != nil {
		_ = l.App.EndApproval(l.call, time.Now())
	}
	return l.Store.Close()
}

// StoreOpener turns a function that opens a concrete store (wire.OpenStore), and wire's
// functions that build the use cases and the Asana service over it (wire.UseCases,
// wire.Port), into Wiring.OpenStore. On an error the Local is nil.
func StoreOpener[S Store](
	open func(ctx context.Context, path string) (S, error),
	useCases func(st S) *usecase.UseCases,
	port func(api usecase.AsanaClient, st S, cfg settings.Config, cacheDir string) (usecase.AsanaPort, error),
	opts ...func(st S, l *Local),
) func(ctx context.Context, path string) (*Local, error) {
	return func(ctx context.Context, path string) (*Local, error) {
		st, err := open(ctx, path)
		if err != nil {
			return nil, err
		}
		l := &Local{
			Store: st,
			App:   useCases(st),
			Port: func(api usecase.AsanaClient, cfg settings.Config, cacheDir string) (usecase.AsanaPort, error) {
				return port(api, st, cfg, cacheDir)
			},
		}
		for _, o := range opts {
			o(st, l)
		}
		return l, nil
	}
}

// GitHubOf is StoreOpener's option that gives the Local GitHub's provider and the
// resolving of the pull requests' references over the store (wire.GitHub, wire.PullLinks,
// Issue #104). Without it, GitHub is never used.
func GitHubOf[S Store](
	gh func(ctx context.Context, st S, cfg settings.Config, load func(context.Context) (string, error)) (usecase.Provider, error),
	links func(st S) *usecase.PullLinks,
) func(st S, l *Local) {
	return func(st S, l *Local) {
		l.GitHub = func(ctx context.Context, cfg settings.Config, load func(context.Context) (string, error)) (usecase.Provider, error) {
			return gh(ctx, st, cfg, load)
		}
		l.Links = links(st)
	}
}
