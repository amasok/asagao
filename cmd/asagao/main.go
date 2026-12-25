package main

import (
	"context"
	"os"

	"github.com/amasok/asagao/internal/app"
	"github.com/amasok/asagao/internal/cli"
	"github.com/amasok/asagao/internal/config"
	"github.com/amasok/asagao/internal/store"
	"github.com/amasok/asagao/internal/wire"
)

func main() { cli.Execute(wiring()) }

// wiring is what the commands get from the adapters (every field set).
func wiring() cli.Wiring {
	return cli.Wiring{
		MigrateLegacyDirs: config.MigrateLegacyDirs,
		LoadSettings:      config.Load,
		APIClient:         wire.APIClient,
		OpenStore: cli.StoreOpener(wire.OpenStore, wire.UseCases, wire.AuditedPort,
			cli.GitHubOf[*store.Store](wire.GitHub, wire.PullLinks)),
		OpenStoreReadOnly: cli.StoreOpener(wire.OpenStoreReadOnly, wire.UseCases, wire.AuditedPort,
			cli.GitHubOf[*store.Store](wire.GitHub, wire.PullLinks)),
		StoreBusy: store.IsBusy,
		// (the plain Port: what it writes is what a sync writes, which is not recorded)
		OpenStoreCurrent: cli.StoreOpener(wire.OpenStoreCurrent, wire.UseCases, wire.Port),
		StopKeychain:     wire.StopKeychain,
		CheckPAT:         wire.CheckPAT,
		CheckGitHub:      wire.CheckGitHubToken,
		GHToken:          wire.GHToken,
		Searches:         config.SearchFile{},
		Views:            config.ViewFile{},
		Actor:            wire.CLIActor,
		Audit:            wire.Audit(),
		LoginHelp:        wire.LoginHelp,
		Asker:            wire.Asker,
		Explainer:        wire.Explainer,
		Getenv:           os.Getenv,

		WebApprovalEnabled: config.WebApprovalEnabled,
		WebCredentials:     func() app.WebCredentials { return wire.WebCredentials() },
		WebRegistrar:       wire.WebRegistrar,
		PrepareApprovalKey: wire.PrepareApprovalKey,
		OpenWeb:            openWeb,
		CheckApprovalKey:   wire.CheckApprovalKey,
	}
}

// openWeb starts asagao web (wire.OpenWeb) for the command.
func openWeb(ctx context.Context, in cli.WebStart) (cli.WebServer, error) {
	s, err := wire.OpenWeb(ctx, wire.WebOpen{Lang: in.Lang, App: in.App, Remote: in.Remote, Audit: in.Audit,
		Log: in.Log, SchemaChanged: in.SchemaChanged, SocketDir: in.SocketDir})
	if err != nil {
		return nil, err // (not a nil *webui.Server in the interface)
	}
	return s, nil
}
