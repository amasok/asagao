package main

import (
	"github.com/amasok/asagao/internal/cli"
	"github.com/amasok/asagao/internal/config"
	"github.com/amasok/asagao/internal/wire"
)

func main() { cli.Execute(wiring()) }

// wiring is what the commands get from the adapters (every field set).
func wiring() cli.Wiring {
	return cli.Wiring{
		MigrateLegacyDirs: config.MigrateLegacyDirs,
		LoadSettings:      config.Load,
		APIClient:         wire.APIClient,
		OpenStore:         cli.StoreOpener(wire.OpenStore, wire.UseCases, wire.Port),
		CheckPAT:          wire.CheckPAT,
		CheckGitHub:       wire.CheckGitHubToken,
		GHToken:           wire.GHToken,
		Searches:          config.SearchFile{},
		Actor:             wire.CLIActor,
	}
}
