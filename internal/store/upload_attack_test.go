//go:build unix

package store

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// Exactly the limit is accepted; one byte more is refused (sparse files, so the test is cheap).
func TestUploadSizeBoundary(t *testing.T) {
	s := newTestStore(t)
	ctx := context.Background()
	dir := t.TempDir()
	for _, tc := range []struct {
		size int64
		ok   bool
	}{{MaxUploadSize, true}, {MaxUploadSize + 1, false}} {
		path := filepath.Join(dir, "f.bin")
		f, err := os.Create(path)
		if err != nil {
			t.Fatal(err)
		}
		if err := f.Truncate(tc.size); err != nil {
			t.Fatal(err)
		}
		f.Close()
		cache := t.TempDir()
		_, err = s.UploadAttachmentLocal(ctx, "t1", path, cache, time.Now())
		if (err == nil) != tc.ok {
			t.Errorf("size %d: err = %v, want ok=%v", tc.size, err, tc.ok)
		}
		if !tc.ok {
			if entries, _ := os.ReadDir(cache); len(entries) != 0 {
				t.Errorf("size %d: refused file left in the cache", tc.size)
			}
		}
	}
}
