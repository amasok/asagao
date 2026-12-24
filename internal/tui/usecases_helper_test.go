package tui

import (
	"context"
	stdsync "sync"

	"github.com/amasok/asagao/internal/app"
	"github.com/amasok/asagao/internal/auth"
	"github.com/amasok/asagao/internal/readmodel"
	"github.com/amasok/asagao/internal/store"
	"github.com/amasok/asagao/internal/sync"
	"github.com/amasok/asagao/internal/wire"
)

// localStore is what a test hands the TUI as its cache: *store.Store, or a wrapper of one.
type localStore interface {
	wire.UseCaseStore
	sync.LocalStore
}

// testStores remembers the store under each Deps.App onStore made, for storeOf.
var testStores stdsync.Map // *app.UseCases → localStore

// onStore is d over st: the use cases wire makes over it and, unless d has a Remote, one
// that never connects and gives what is cached (the attachments downloaded before), as
// cli gives the TUI offline. The user was told already that the keys changed
// (keysnotice_test.go starts on newOnStore).
func onStore(st localStore, d Deps) Deps {
	if s, ok := st.(interface {
		LayoutState(context.Context) (string, error)
		SetLayoutState(context.Context, string) error
	}); ok {
		if v, err := s.LayoutState(context.Background()); err == nil && v == "" {
			_ = s.SetLayoutState(context.Background(), `{"keys_notice":true}`)
		}
	}
	return newOnStore(st, d)
}

// newOnStore is onStore for a user who was told nothing yet.
func newOnStore(st localStore, d Deps) Deps {
	d.App = wire.UseCases(st)
	if d.Remote == nil {
		d.Remote = app.NewRemote(app.RemoteConfig{
			Downloaded: func(dir string) app.AttachmentSource { return &sync.Syncer{Store: st, CacheDir: dir} },
			LoginHelp:  auth.LoginHelp,
		})
	}
	testStores.Store(d.App, st)
	return d
}

// connecting is a Remote that connects with connect, as cli gives the TUI online.
func connecting(connect func(context.Context) (app.AsanaPort, error)) *app.Remote {
	return app.NewRemote(app.RemoteConfig{Connect: connect, LoginHelp: auth.LoginHelp})
}

// goOnline makes m online through s, as after its first sync.
func goOnline(m *Model, s app.AsanaPort) { m.deps.Remote.Hold(s) }

// failingPort is an Asana service whose syncs fail with err.
type failingPort struct {
	app.AsanaPort
	err error
}

func (f *failingPort) RunWith(context.Context, readmodel.SyncOptions) (readmodel.SyncResult, error) {
	return readmodel.SyncResult{}, f.err
}

// storeOf is the store m's use cases were made over by onStore.
func storeOf(m *Model) *store.Store {
	v, _ := testStores.Load(m.deps.App)
	st, ok := v.(*store.Store)
	if !ok {
		panic("storeOf: the model's Deps were not made by onStore over a *store.Store")
	}
	return st
}
