package cli

import (
	"github.com/spf13/cobra"

	"github.com/amasok/asagao/internal/config"
	"github.com/amasok/asagao/internal/store"
	"github.com/amasok/asagao/internal/wire"
)

// testWiring returns the default production wiring for tests; a new store is a copy of a
// migrated one (openWiredStore, Issue #146).
func testWiring() Wiring {
	return Wiring{
		MigrateLegacyDirs: config.MigrateLegacyDirs,
		LoadSettings:      config.Load,
		APIClient:         wire.APIClient,
		OpenStore:         StoreOpener(openWiredStore, wire.UseCases, wire.Port),
		OpenStoreReadOnly: StoreOpener(wire.OpenStoreReadOnly, wire.UseCases, wire.Port),
		OpenStoreCurrent:  StoreOpener(wire.OpenStoreCurrent, wire.UseCases, wire.Port),
		StoreBusy:         store.IsBusy,
		CheckPAT:          wire.CheckPAT,
		CheckGitHub:       wire.CheckGitHubToken,
		GHToken:           wire.GHToken,
		Searches:          config.SearchFile{},
		Views:             config.ViewFile{},
		Actor:             wire.CLIActor,
		LoginHelp:         wire.LoginHelp,
		Asker:             wire.Asker,
		Explainer:         wire.Explainer,
	}
}

func newTestRoot(baseURL string) *cobra.Command {
	return newRoot(&app{wiring: testWiring(), baseURL: baseURL})
}
