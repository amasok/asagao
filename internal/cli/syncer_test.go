package cli

import (
	"context"
	"path/filepath"
	"testing"

	usecase "github.com/amasok/asagao/internal/app"
	"github.com/amasok/asagao/internal/asana"
	"github.com/amasok/asagao/internal/config"
	"github.com/amasok/asagao/internal/sync"
)

// syncerOf is the Asana service st gives for api with the settings of a (Local.Port), as
// the Syncer it is.
func syncerOf(t *testing.T, a *app, st *Local, api usecase.AsanaClient) *sync.Syncer {
	t.Helper()
	p, err := st.Port(api, a.cfg, "")
	if err != nil {
		t.Fatal(err)
	}
	s, ok := p.(*sync.Syncer)
	if !ok {
		t.Fatalf("Port = %T, want *sync.Syncer", p)
	}
	return s
}

func TestSyncerKeepsOfflineAndSettings(t *testing.T) {
	a := &app{wiring: testWiring(), cfg: config.Config{Sync: config.SyncConfig{CompletedDays: 30, AllProjects: true}}}
	st, err := a.wiring.OpenStore(context.Background(), filepath.Join(t.TempDir(), "store.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	if s := syncerOf(t, a, st, nil); s.API != nil {
		t.Fatalf("a nil client must leave the Syncer offline: %#v", s.API)
	}
	c := asana.NewClient(nil)
	s := syncerOf(t, a, st, c)
	if s.API != sync.AsanaAPI(c) || s.Cfg != (sync.Config{CompletedDays: 30, AllProjects: true}) || s.RichText == nil {
		t.Fatalf("syncer = %+v", s)
	}
	if s.Store == nil || s.Store != st.Store.(sync.LocalStore) {
		t.Fatalf("syncer store = %T, want the store opened", s.Store)
	}
}
