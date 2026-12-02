package cli

import (
	usecase "github.com/amasok/asagao/internal/app"
	"github.com/amasok/asagao/internal/settings"
	"github.com/amasok/asagao/internal/store"
	"github.com/amasok/asagao/internal/wire"
)

// localFor is st as Wiring.OpenStore gives it to the commands (StoreOpener with wire's
// functions).
func localFor(st *store.Store) *Local {
	return &Local{Store: st, App: wire.UseCases(st), Port: func(api usecase.AsanaClient, cfg settings.Config, cacheDir string) (usecase.AsanaPort, error) {
		return wire.Port(api, st, cfg, cacheDir)
	}}
}
