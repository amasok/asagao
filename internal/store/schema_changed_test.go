package store

import (
	"context"
	"fmt"
	"path/filepath"
	"testing"
)

// asagao web stops once another asagao migrated the store (Issue #247 design.md 1 章):
// SchemaChanged tells it.
func TestSchemaChanged(t *testing.T) {
	ctx := context.Background()
	s := openNew(t, filepath.Join(t.TempDir(), "store.db"))
	if changed, err := s.SchemaChanged(ctx); err != nil || changed {
		t.Fatalf("a store this build opened: changed=%v err=%v", changed, err)
	}
	if _, err := s.db.ExecContext(ctx, fmt.Sprintf("PRAGMA user_version = %d", len(migrations)+1)); err != nil {
		t.Fatal(err)
	}
	if changed, err := s.SchemaChanged(ctx); err != nil || !changed {
		t.Fatalf("after a newer asagao migrated it: changed=%v err=%v", changed, err)
	}
}
