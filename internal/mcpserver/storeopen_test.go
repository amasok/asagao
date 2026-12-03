package mcpserver

import (
	"context"
	"testing"

	"github.com/amasok/asagao/internal/store"
	"github.com/amasok/asagao/internal/testsupport/storefile"
)

// openNewStore opens a new store at path (which must not exist) from a copy of a migrated
// one, so that the test does not run every migration again (Issue #146). The store is
// closed when the test ends.
func openNewStore(tb testing.TB, path string) *store.Store {
	tb.Helper()
	storefile.Copy(tb, "store", path, func(path string) error {
		st, err := store.Open(context.Background(), path)
		if err != nil {
			return err
		}
		return st.Close()
	})
	st, err := store.Open(context.Background(), path)
	if err != nil {
		tb.Fatal(err)
	}
	tb.Cleanup(func() { st.Close() })
	return st
}
