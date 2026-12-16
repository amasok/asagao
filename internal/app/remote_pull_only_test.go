package app

import (
	"context"
	"errors"
	"testing"

	"github.com/amasok/asagao/internal/domain/gid"
	"github.com/amasok/asagao/internal/readmodel"
)

// optsProvider is a GitHub provider that keeps the options of its syncs.
type optsProvider struct {
	fakeProvider
	opts []readmodel.SyncOptions
}

func (p *optsProvider) Sync(ctx context.Context, o readmodel.SyncOptions) (readmodel.SyncResult, error) {
	p.opts = append(p.opts, o)
	return p.fakeProvider.Sync(ctx, o)
}

// A Remote restricted to pulling (Issue #272) gives GitHub a pull-only sync also when
// Asana cannot be reached, and no GitHub pusher: GitHub's outbox is not sent either.
func TestRemoteRestrictedToPullGitHub(t *testing.T) {
	ctx := context.Background()
	gh := &optsProvider{}
	r := NewRemote(RemoteConfig{
		Connect: func(context.Context) (AsanaPort, error) { return nil, errors.New("offline") },
		GitHub:  func(context.Context) (Provider, error) { return gh, nil },
	})
	r.RestrictToPull()
	_, _ = r.Sync(ctx, readmodel.SyncOptions{})
	if len(gh.opts) != 1 || !gh.opts[0].PullOnly {
		t.Fatalf("GitHub's sync options %+v, want PullOnly", gh.opts)
	}
	if p, err := r.Pusher(ctx, gid.PlaceGitHub); p != nil || !errors.Is(err, readmodel.ErrPullOnly) {
		t.Fatalf("Pusher(github) = %v, %v", p, err)
	}
	rep := PushNow{}.PushGitHub(ctx, r)
	if gh.pushes != 0 || rep.Outcome == PushSent {
		t.Fatalf("PushGitHub sent (%d pushes, %+v)", gh.pushes, rep)
	}
}

// Without RestrictToPull, a sync's PullOnly reaches GitHub as asked, and a sync that does
// not ask for it does not pull only.
func TestRemoteSyncPassesPullOnlyToGitHub(t *testing.T) {
	ctx := context.Background()
	gh := &optsProvider{}
	r := NewRemote(RemoteConfig{
		Connect: func(context.Context) (AsanaPort, error) { return &fakePort{}, nil },
		GitHub:  func(context.Context) (Provider, error) { return gh, nil },
	})
	_, _ = r.Sync(ctx, readmodel.SyncOptions{PullOnly: true})
	_, _ = r.Sync(ctx, readmodel.SyncOptions{})
	if len(gh.opts) != 2 || !gh.opts[0].PullOnly || gh.opts[1].PullOnly {
		t.Fatalf("GitHub's sync options %+v", gh.opts)
	}
}
