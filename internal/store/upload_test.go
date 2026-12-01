package store

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// copyFile reads at most the limit, even if the file grew after it was checked.
func TestCopyFileStopsAtLimit(t *testing.T) {
	dir := t.TempDir()
	src, dst := filepath.Join(dir, "src"), filepath.Join(dir, "dst")
	if err := os.WriteFile(src, []byte("0123456789abcdef"), 0o600); err != nil {
		t.Fatal(err)
	}
	in, err := os.Open(src)
	if err != nil {
		t.Fatal(err)
	}
	defer in.Close()
	if _, err := copyFile(in, dst, 10); !errors.Is(err, errTooLarge) {
		t.Fatalf("err = %v, want errTooLarge", err)
	}
	if _, err := os.Stat(dst); !os.IsNotExist(err) {
		t.Errorf("partial copy should be removed: %v", err)
	}
	// From the start again: the first try read the file already.
	if n, err := copyFile(in, dst, 16); err != nil || n != 16 {
		t.Fatalf("copy within the limit: n=%d err=%v", n, err)
	}
}

// The file opened is the file copied: a file put at its path after it was opened (the
// path replaced, or turned into a symlink to ~/.ssh/id_ed25519) is not what is sent (#114).
func TestUploadFileCopiesTheOpenFile(t *testing.T) {
	s := newTestStore(t)
	ctx := context.Background()
	dir := t.TempDir()
	src, secret := filepath.Join(dir, "a.txt"), filepath.Join(t.TempDir(), "id_ed25519")
	must(t, os.WriteFile(src, []byte("checked"), 0o600))
	must(t, os.WriteFile(secret, []byte("SECRET"), 0o600))
	in, err := os.Open(src)
	must(t, err)
	defer in.Close()
	// Swapped after the check: the path is now a symlink to the secret.
	must(t, os.Remove(src))
	must(t, os.Symlink(secret, src))
	cache := t.TempDir()
	if _, err := s.UploadAttachmentFileLocal(ctx, "t1", in, cache, time.Now()); err != nil {
		t.Fatal(err)
	}
	entries, err := os.ReadDir(cache)
	must(t, err)
	if len(entries) != 1 {
		t.Fatalf("cache = %v, want one copy", entries)
	}
	got, err := os.ReadFile(filepath.Join(cache, entries[0].Name()))
	must(t, err)
	if string(got) != "checked" {
		t.Errorf("copied %q, want the file that was opened and checked", got)
	}
}
