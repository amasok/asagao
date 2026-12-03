package store

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"strings"
	"testing"

	"github.com/amasok/asagao/internal/testsupport/storefile"
)

// newFile writes at path (which must not exist) the store Open makes of an empty path,
// copied from one made once for the migrations as they are now (Issue #146: migrating a
// new store is most of a second under -race). A test of how a new store is made or
// migrated calls Open on an empty path instead.
func newFile(tb testing.TB, path string) {
	tb.Helper()
	sum := sha256.Sum256([]byte(strings.Join(migrations, "\x00")))
	storefile.Copy(tb, "store:"+hex.EncodeToString(sum[:]), path, func(path string) error {
		s, err := Open(context.Background(), path)
		if err != nil {
			return err
		}
		return s.Close()
	})
}

// openNew opens a new store at path (which must not exist) made by newFile. The store is
// closed when the test ends.
func openNew(tb testing.TB, path string) *Store {
	tb.Helper()
	newFile(tb, path)
	s, err := Open(context.Background(), path)
	if err != nil {
		tb.Fatal(err)
	}
	tb.Cleanup(func() { s.Close() })
	return s
}
