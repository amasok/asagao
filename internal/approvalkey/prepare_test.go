package approvalkey

import (
	"os"
	"path/filepath"
	"testing"
)

// Prepare makes the key the passkeys' file is signed with (Issue #247): once, never
// replacing one; it refuses a key in an unsafe place.
func TestPrepareMakesTheKeyOnce(t *testing.T) {
	k := newKey(t)
	if err := k.Check(); err == nil {
		t.Fatal("a key before Prepare")
	}
	if err := k.Prepare(); err != nil {
		t.Fatal(err)
	}
	before, err := os.ReadFile(k.Path())
	if err != nil || len(before) != Size {
		t.Fatalf("key %d bytes, %v", len(before), err)
	}
	if err := k.Prepare(); err != nil {
		t.Fatal(err)
	}
	if after, _ := os.ReadFile(k.Path()); string(after) != string(before) {
		t.Fatal("Prepare replaced the key")
	}
	if err := os.Chmod(k.Path(), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := k.Prepare(); err == nil {
		t.Fatal("Prepare passed a key others may read")
	}

	// a link is not followed
	l := newKey(t)
	real := filepath.Join(t.TempDir(), "real.key")
	if err := os.WriteFile(real, before, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Dir(l.Path()), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(real, l.Path()); err != nil {
		t.Fatal(err)
	}
	if err := l.Prepare(); err == nil {
		t.Fatal("Prepare passed a link")
	}
}
