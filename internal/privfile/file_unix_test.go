//go:build unix

package privfile

import (
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"
)

func put(t *testing.T, path, s string, mode fs.FileMode) {
	t.Helper()
	if err := os.WriteFile(path, []byte(s), mode); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(path, mode); err != nil {
		t.Fatal(err)
	}
}

// onlyFiles checks that dir holds these names and nothing else (no temporary file left).
func onlyFiles(t *testing.T, dir string, want ...string) {
	t.Helper()
	ents, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, e := range ents {
		got = append(got, e.Name())
	}
	if strings.Join(got, " ") != strings.Join(want, " ") {
		t.Errorf("files = %v, want %v", got, want)
	}
}

// What each Link does to a link and to what it points to; the file written is 0600 even
// over a wider one.
func TestReplaceLinks(t *testing.T) {
	for _, tc := range []struct {
		link     Link
		wantErr  bool
		stays    bool   // path is still a link after
		contents string // the target's, after
	}{
		{FollowLink, false, true, "new"},
		{RefuseLink, true, true, "old"},
		{ReplaceLink, false, false, "old"},
	} {
		dir, away := t.TempDir(), t.TempDir()
		target, path := filepath.Join(away, "t"), filepath.Join(dir, "f")
		put(t, target, "old", 0o644)
		if err := os.Symlink(target, path); err != nil {
			t.Fatal(err)
		}
		if err := Replace(path, tc.link, []byte("new")); (err != nil) != tc.wantErr {
			t.Errorf("%d: err = %v", tc.link, err)
		}
		fi, err := os.Lstat(path)
		if err != nil {
			t.Fatal(err)
		}
		if isLink := fi.Mode()&fs.ModeSymlink != 0; isLink != tc.stays {
			t.Errorf("%d: mode = %v", tc.link, fi.Mode())
		}
		if b, _ := os.ReadFile(target); string(b) != tc.contents {
			t.Errorf("%d: target = %q", tc.link, b)
		}
		if !tc.wantErr {
			if fi, _ := os.Stat(path); fi.Mode().Perm() != 0o600 {
				t.Errorf("%d: written %v", tc.link, fi.Mode())
			}
		}
		onlyFiles(t, dir, "f")
		onlyFiles(t, away, "t")
	}
}

// A relative link to a file not made yet, in a folder not made yet, is followed; a loop is
// an error; without a choice of Link nothing is done.
func TestReplaceFollowsToAMissingFile(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "f")
	if err := os.Symlink("sub/t", path); err != nil {
		t.Fatal(err)
	}
	if err := Replace(path, FollowLink, []byte("x")); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(filepath.Join(dir, "sub", "t")); string(b) != "x" {
		t.Errorf("target = %q", b)
	}
	if fi, _ := os.Stat(filepath.Join(dir, "sub")); fi.Mode().Perm() != 0o700 {
		t.Errorf("folder made %v", fi.Mode())
	}
	loop := filepath.Join(dir, "loop")
	_ = os.Symlink("loop", loop)
	if err := Replace(loop, FollowLink, nil); err == nil {
		t.Error("a loop was followed")
	}
	if err := Replace(filepath.Join(dir, "g"), 0, nil); err == nil {
		t.Error("Replace without a choice")
	}
	if _, _, err := ReadLimited(path, 0, 10, nil); err == nil {
		t.Error("ReadLimited without a choice")
	}
	if _, _, err := ReadLimited(path, ReplaceLink, 10, nil); err == nil {
		t.Error("ReadLimited with ReplaceLink")
	}
}

// A rename that fails leaves no temporary file.
func TestReplaceFailureLeavesNothing(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "d", "in"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := Replace(filepath.Join(dir, "d"), ReplaceLink, []byte("x")); err == nil {
		t.Fatal("a folder was replaced")
	}
	onlyFiles(t, dir, "d")
}

// Writers at the same time: every one succeeds, and a reader always finds one's whole file.
func TestReplaceConcurrent(t *testing.T) {
	path := filepath.Join(t.TempDir(), "f")
	const n, size = 4, 1 << 14
	var wg sync.WaitGroup
	for i := range n {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if err := Replace(path, ReplaceLink, bytes.Repeat([]byte{byte('a' + i)}, size)); err != nil {
				t.Error(err)
			}
			b, _, err := ReadLimited(path, RefuseLink, size, nil)
			if err != nil || len(b) != size || bytes.Count(b, b[:1]) != size {
				t.Errorf("read %d bytes, %v", len(b), err)
			}
		}()
	}
	wg.Wait()
	onlyFiles(t, filepath.Dir(path), "f")
}

func TestReadLimited(t *testing.T) {
	dir := t.TempDir()
	at := func(n string) string { return filepath.Join(dir, n) }
	put(t, at("full"), "12345", 0o600)
	put(t, at("over"), "123456", 0o600)
	if err := syscall.Mkfifo(at("fifo"), 0o600); err != nil {
		t.Fatal(err)
	}
	for name, to := range map[string]string{"lfull": "full", "lfifo": "fifo", "dangling": "nothing"} {
		if err := os.Symlink(to, at(name)); err != nil {
			t.Fatal(err)
		}
	}
	for _, tc := range []struct {
		name string
		link Link
		want error
	}{
		{"full", FollowLink, nil}, {"full", RefuseLink, nil},
		{"over", FollowLink, ErrTooLarge}, {"over", RefuseLink, ErrTooLarge},
		{"fifo", FollowLink, ErrNotRegular}, {"fifo", RefuseLink, ErrNotRegular},
		{".", FollowLink, ErrNotRegular},
		{"lfull", FollowLink, nil}, {"lfull", RefuseLink, ErrSymlink},
		{"lfifo", FollowLink, ErrNotRegular}, {"lfifo", RefuseLink, ErrSymlink},
		{"dangling", FollowLink, fs.ErrNotExist}, {"dangling", RefuseLink, ErrSymlink},
		{"nothing", FollowLink, fs.ErrNotExist}, {"nothing", RefuseLink, fs.ErrNotExist},
	} {
		t.Run(fmt.Sprintf("%s/%d", tc.name, tc.link), func(t *testing.T) {
			b, fi, err := ReadLimited(at(tc.name), tc.link, 5, nil)
			if !errors.Is(err, tc.want) || (err == nil) != (string(b) == "12345") {
				t.Fatalf("%q, %v", b, err)
			}
			if errors.Is(err, ErrNotRegular) && (fi == nil || fi.Mode().IsRegular()) {
				t.Errorf("fi = %v", fi)
			}
		})
	}

	// the caller's check of the open file: its error as it is, and nothing read
	no := errors.New("no")
	if b, _, err := ReadLimited(at("full"), RefuseLink, 5, func(fs.FileInfo) error { return no }); err != no || b != nil {
		t.Errorf("check: %q, %v", b, err)
	}
}

// The start of a file too long is of the file that was opened and checked, whatever its name
// is by then: a FIFO put in its place is neither waited on nor read (Issue #427).
func TestReadLimitedHeadOfTheOpenFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "f")
	put(t, path, "123456", 0o600)
	swap := func(fs.FileInfo) error {
		if err := os.Remove(path); err != nil {
			return err
		}
		return syscall.Mkfifo(path, 0o600)
	}
	b, fi, err := ReadLimitedHead(path, FollowLink, 5, 3, swap)
	if !errors.Is(err, ErrTooLarge) || string(b) != "123" || fi == nil || fi.Size() != 6 {
		t.Errorf("%q, %v, %v", b, fi, err)
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	put(t, path, "123456", 0o600)
	if b, _, err := ReadLimited(path, FollowLink, 5, nil); !errors.Is(err, ErrTooLarge) || b != nil {
		t.Errorf("without a head: %q, %v", b, err)
	}
	if b, _, err := ReadLimitedHead(path, FollowLink, 6, 3, nil); err != nil || string(b) != "123456" {
		t.Errorf("within the limit: %q, %v", b, err)
	}
	if b, _, err := ReadLimitedHead(path, FollowLink, 2, 512, nil); !errors.Is(err, ErrTooLarge) || string(b) != "123" {
		t.Errorf("a head past what was read: %q, %v", b, err)
	}
}

// Only old temporary files go: another process may be writing the young ones.
func TestRemoveTempsKeepsTheYoung(t *testing.T) {
	dir := t.TempDir()
	put(t, filepath.Join(dir, TempPrefix+"old"), "x", 0o600)
	put(t, filepath.Join(dir, TempPrefix+"young"), "x", 0o600)
	put(t, filepath.Join(dir, "file"), "x", 0o600)
	old := time.Now().Add(-2 * staleTemp)
	for _, n := range []string{TempPrefix + "old", "file"} {
		if err := os.Chtimes(filepath.Join(dir, n), old, old); err != nil {
			t.Fatal(err)
		}
	}
	RemoveTemps(dir)
	onlyFiles(t, dir, TempPrefix+"young", "file")
}
