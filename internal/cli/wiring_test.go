package cli

import (
	"github.com/spf13/cobra"

	"github.com/amasok/asagao/internal/config"
	"github.com/amasok/asagao/internal/wire"
)

// testWiring returns the default production wiring for tests.
func testWiring() Wiring {
	return Wiring{
		MigrateLegacyDirs: config.MigrateLegacyDirs,
		LoadSettings:      config.Load,
		APIClient:         wire.APIClient,
		OpenStore:         StoreOpener(wire.OpenStore, wire.UseCases, wire.Port),
		CheckPAT:          wire.CheckPAT,
		CheckGitHub:       wire.CheckGitHubToken,
		GHToken:           wire.GHToken,
		Searches:          config.SearchFile{},
		Actor:             wire.CLIActor,
		LoginHelp:         wire.LoginHelp,
	}
}

func newTestRoot(baseURL string) *cobra.Command {
	return newRoot(&app{wiring: testWiring(), baseURL: baseURL})
}
