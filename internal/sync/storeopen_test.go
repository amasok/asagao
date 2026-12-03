package sync

import (
	"context"
	"testing"

	"github.com/amasok/asagao/internal/store"
	"github.com/amasok/asagao/internal/testsupport/storefile"
)

// openStore is store.Open for a test: a path with no store yet first gets a copy of a
// migrated one (storefile, Issue #146: migrating a new store is most of a second under
// -race), so that the test does not run every migration again. A path that holds a store
// (or anything else) is opened as it is.
func openStore(tb testing.TB, ctx context.Context, path string) (*store.Store, error) {
	tb.Helper()
	storefile.Ensure(tb, "store", path, buildStore)
	return store.Open(ctx, path)
}

// buildStore makes the store openStore copies: what store.Open makes of an empty path.
func buildStore(path string) error {
	st, err := store.Open(context.Background(), path)
	if err != nil {
		return err
	}
	return st.Close()
}
