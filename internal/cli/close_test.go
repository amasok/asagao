package cli

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	usecase "github.com/amasok/asagao/internal/app"
	"github.com/amasok/asagao/internal/domain/gid"
	"github.com/amasok/asagao/internal/settings"
	"github.com/amasok/asagao/internal/store"
)

// Closing the store stops a connection to Asana still being made: reading the token (a
// 1Password prompt, `op` run with the context) does not outlive the command, e.g. a git
// hook that gave up waiting.
func TestLocalCloseStopsTheConnection(t *testing.T) {
	ctx := context.Background()
	s, err := store.Open(ctx, filepath.Join(t.TempDir(), "store.db"))
	if err != nil {
		t.Fatal(err)
	}
	st := localFor(s)
	started, stopped := make(chan struct{}), make(chan struct{})
	a := &app{wiring: Wiring{APIClient: func(_, load context.Context, _ settings.Config, _ string) (usecase.AsanaClient, error) {
		close(started)
		<-load.Done()
		close(stopped)
		return nil, load.Err()
	}}}
	waiting, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	go func() { _ = a.remote(waiting, st).Connect(waiting, gid.PlaceAsana) }()
	<-started
	if err := st.Close(); err != nil {
		t.Fatal(err)
	}
	select {
	case <-stopped:
	case <-time.After(time.Second):
		t.Fatal("the token was still being read after the store was closed")
	}

	// a command that never connected closes as before
	s2, err := store.Open(ctx, filepath.Join(t.TempDir(), "store.db"))
	if err != nil {
		t.Fatal(err)
	}
	if err := localFor(s2).Close(); err != nil {
		t.Fatal(err)
	}
}
