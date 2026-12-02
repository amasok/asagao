package mcpserver

import (
	"context"

	"github.com/amasok/asagao/internal/app"
	"github.com/amasok/asagao/internal/auth"
	"github.com/amasok/asagao/internal/sync"
)

// remoteFor is the Remote the server is given, as cli builds it: it connects through
// newSyncer (nil: never connects), forgets the connection after a login problem
// (auth.LoginHelp), and gives the attachments downloaded before through local (nil: none).
func remoteFor(newSyncer func(ctx context.Context) (*sync.Syncer, error), local func() *sync.Syncer) *app.Remote {
	c := app.RemoteConfig{LoginHelp: auth.LoginHelp}
	if newSyncer != nil {
		c.Connect = func(ctx context.Context) (app.AsanaPort, error) {
			y, err := newSyncer(ctx)
			if err != nil {
				return nil, err
			}
			return y, nil
		}
	}
	if local != nil {
		c.Downloaded = func(string) app.AttachmentSource { return local() }
	}
	return app.NewRemote(c)
}
