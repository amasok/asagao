package wire

import (
	"context"
	"testing"
	"time"

	"github.com/amasok/asagao/internal/auth"
	"github.com/amasok/asagao/internal/config"
	"github.com/amasok/asagao/internal/sync"
)

type notAnAPI struct{}

func (notAnAPI) ClockOffset() time.Duration { return 0 }

// An api that is not an Asana client is refused (no panic), and no port comes with the error.
func TestAttackPortRefusesAForeignClient(t *testing.T) {
	p, err := Port[sync.LocalStore](notAnAPI{}, nil, config.Default(), "")
	if err == nil || p != nil {
		t.Fatalf("Port = %v, %v", p, err)
	}
}

// No client (the attachments downloaded before) still gives a Syncer, with the cache folder
// and the settings; it is never a typed nil.
func TestAttackPortWithoutAClient(t *testing.T) {
	cfg := config.Default()
	cfg.Sync = config.SyncConfig{CompletedDays: 7}
	p, err := Port[sync.LocalStore](nil, nil, cfg, "/cache")
	if err != nil || p == nil {
		t.Fatalf("Port = %v, %v", p, err)
	}
	s, ok := p.(*sync.Syncer)
	if !ok || s == nil || s.API != nil || s.CacheDir != "/cache" || s.Cfg.CompletedDays != 7 {
		t.Fatalf("Syncer = %+v", p)
	}
}

// A login made by ASANA_TOKEN is read within load, and the client works after load ends.
func TestAttackAPIClientAfterLoadContextEnds(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv(auth.EnvToken, "pat")
	cfg := config.Default()
	cfg.Auth.TokenStore = config.TokenStoreFile
	load, cancel := context.WithCancel(context.Background())
	api, err := APIClient(context.Background(), load, cfg, "http://127.0.0.1:1")
	cancel()
	if err != nil || api == nil {
		t.Fatalf("APIClient = %v, %v", api, err)
	}
	if _, ok := api.(sync.AsanaAPI); !ok {
		t.Fatalf("%T is not an Asana client", api)
	}
}
