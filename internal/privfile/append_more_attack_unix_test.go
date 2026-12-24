//go:build unix

package privfile

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"testing"
	"testing/synctest"
	"time"
)

// A new file is 0600 whatever the umask, and later lines are appended in order.
func TestAppendMoreUmaskAndOrder(t *testing.T) {
	old := syscall.Umask(0)
	defer syscall.Umask(old)
	p := filepath.Join(t.TempDir(), "a.jsonl")
	for _, l := range []string{"1", "2", "3"} {
		must(t, AppendLine(p, []byte(l)))
	}
	fi, err := os.Stat(p)
	must(t, err)
	if fi.Mode().Perm() != 0o600 {
		t.Errorf("mode %v", fi.Mode())
	}
	if b, _ := os.ReadFile(p); string(b) != "1\n2\n3\n" {
		t.Errorf("%q", b)
	}
}

// Existing content is never cut or rewritten, even a file without a final newline.
func TestAppendMoreKeepsContent(t *testing.T) {
	p := filepath.Join(t.TempDir(), "a.jsonl")
	must(t, os.WriteFile(p, []byte("old"), 0o600))
	must(t, AppendLine(p, []byte("new")))
	if b, _ := os.ReadFile(p); string(b) != "oldnew\n" {
		t.Errorf("%q", b)
	}
}

// A symlink in a folder on the way is allowed (the user chose the path).
func TestAppendMoreFolderLinkAllowed(t *testing.T) {
	dir := t.TempDir()
	real := filepath.Join(dir, "real")
	must(t, os.Mkdir(real, 0o700))
	must(t, os.Symlink(real, filepath.Join(dir, "link")))
	p := filepath.Join(dir, "link", "a.jsonl")
	must(t, AppendLine(p, []byte("x")))
	if b, _ := os.ReadFile(filepath.Join(real, "a.jsonl")); string(b) != "x\n" {
		t.Errorf("%q", b)
	}
}

// Empty line, a NUL and 256 KiB of line are written whole in one line.
func TestAppendMoreLineShapes(t *testing.T) {
	p := filepath.Join(t.TempDir(), "a.jsonl")
	big := bytes.Repeat([]byte("b"), 256<<10)
	for _, l := range [][]byte{nil, []byte("a\x00b"), big} {
		must(t, AppendLine(p, l))
	}
	b, _ := os.ReadFile(p)
	want := "\na\x00b\n" + string(big) + "\n"
	if string(b) != want {
		t.Errorf("%d bytes, want %d", len(b), len(want))
	}
	// the other line breaks that make the line two for some readers are not refused here,
	// but NL and CR are
	for _, l := range []string{"x\ny", "x\ry", "\n", "\r"} {
		if AppendLine(p, []byte(l)) == nil {
			t.Errorf("%q written", l)
		}
	}
}

// Changing the file to 0644 after the first line stops the next line, and nothing is added.
func TestAppendMoreModeChangedLater(t *testing.T) {
	p := filepath.Join(t.TempDir(), "a.jsonl")
	must(t, AppendLine(p, []byte("1")))
	must(t, os.Chmod(p, 0o644))
	if AppendLine(p, []byte("2")) == nil {
		t.Error("written to a 0644 file")
	}
	must(t, os.Chmod(p, 0o600))
	must(t, AppendLine(p, []byte("3")))
	if b, _ := os.ReadFile(p); string(b) != "1\n3\n" {
		t.Errorf("%q", b)
	}
}

// A hard link made later (a name to the audit file elsewhere) stops the writes.
func TestAppendMoreHardLinkLater(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "a.jsonl")
	must(t, AppendLine(p, []byte("1")))
	must(t, os.Link(p, filepath.Join(dir, "other")))
	if AppendLine(p, []byte("2")) == nil {
		t.Error("written to a file with two names")
	}
	if b, _ := os.ReadFile(filepath.Join(dir, "other")); string(b) != "1\n" {
		t.Errorf("%q", b)
	}
}

// A FIFO with no reader returns at once (O_NONBLOCK), and a FIFO under a reader gets nothing.
func TestAppendMoreFIFONoHang(t *testing.T) {
	p := filepath.Join(t.TempDir(), "f")
	if err := syscall.Mkfifo(p, 0o600); err != nil {
		t.Skip(err)
	}
	done := make(chan error, 1)
	go func() { done <- AppendLine(p, []byte("x")) }()
	select {
	case err := <-done:
		if err == nil {
			t.Error("written to a FIFO")
		}
	case <-time.After(3 * time.Second):
		t.Fatal("hangs on a FIFO")
	}
}

// Other special files: a device is not a regular file.
func TestAppendMoreDevice(t *testing.T) {
	if err := AppendLine("/dev/null", []byte("x")); err == nil {
		t.Error("written to /dev/null")
	}
	if CheckAppend("/dev/null") == nil {
		t.Error("CheckAppend passes /dev/null")
	}
}

// The folder is never made, and a file in a missing folder is not made.
func TestAppendMoreNoFolder(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "no", "a.jsonl")
	if AppendLine(p, []byte("x")) == nil || CheckAppend(p) == nil {
		t.Error("a missing folder is accepted")
	}
	if _, err := os.Stat(filepath.Join(dir, "no")); err == nil {
		t.Error("the folder is made")
	}
	// the folder is a file
	f := filepath.Join(dir, "file")
	must(t, os.WriteFile(f, nil, 0o600))
	if AppendLine(filepath.Join(f, "a"), []byte("x")) == nil || CheckAppend(filepath.Join(f, "a")) == nil {
		t.Error("a file as the folder is accepted")
	}
}

// CheckAppend never makes the file.
func TestAppendMoreCheckMakesNothing(t *testing.T) {
	p := filepath.Join(t.TempDir(), "a.jsonl")
	must(t, CheckAppend(p))
	if _, err := os.Lstat(p); err == nil {
		t.Error("CheckAppend made the file")
	}
}

// Lines of several goroutines (each its own open file, so flock is per open file): none mixed.
func TestAppendMoreGoroutines(t *testing.T) {
	p := filepath.Join(t.TempDir(), "a.jsonl")
	var wg sync.WaitGroup
	const n, per = 8, 40
	for g := range n {
		wg.Add(1)
		go func() {
			defer wg.Done()
			ch := string(rune('a' + g))
			for range per {
				if err := AppendLine(p, []byte(strings.Repeat(ch, 100_000))); err != nil {
					t.Error(err)
				}
			}
		}()
	}
	wg.Wait()
	b, _ := os.ReadFile(p)
	lines := strings.Split(strings.TrimSuffix(string(b), "\n"), "\n")
	if len(lines) != n*per {
		t.Fatalf("%d lines", len(lines))
	}
	for _, l := range lines {
		if len(l) != 100_000 || strings.Trim(l, l[:1]) != "" {
			t.Fatalf("a mixed line of %d bytes", len(l))
		}
	}
}

// The lock waits for a holder that lets go within the wait, and then writes.
func TestAppendMoreWaitsForLock(t *testing.T) {
	p := filepath.Join(t.TempDir(), "a.jsonl")
	must(t, AppendLine(p, []byte("1")))
	holder, err := os.OpenFile(p, os.O_RDONLY, 0)
	must(t, err)
	defer holder.Close()
	must(t, syscall.Flock(int(holder.Fd()), syscall.LOCK_EX))
	synctest.Test(t, func(t *testing.T) {
		done := make(chan error, 1)
		go func() { done <- AppendLine(p, []byte("2")) }()
		time.Sleep(AppendLockWait - time.Second)
		synctest.Wait()
		select {
		case err := <-done:
			t.Errorf("did not wait: %v", err)
			done <- err
		default:
		}
		if b, _ := os.ReadFile(p); string(b) != "1\n" {
			t.Errorf("written while another holds the lock: %q", b)
		}
		must(t, syscall.Flock(int(holder.Fd()), syscall.LOCK_UN))
		if err := <-done; err != nil {
			t.Errorf("gave up: %v", err)
		}
	})
	if b, _ := os.ReadFile(p); string(b) != "1\n2\n" {
		t.Errorf("%q", b)
	}
}

// A file replaced by rename while the lock is waited for: the line goes to a file that still
// has its name, or is refused; the replacement (a link to a victim) never gets it.
func TestAppendMoreReplacedWhileLocked(t *testing.T) {
	dir := t.TempDir()
	v := victim(t, dir)
	p := filepath.Join(dir, "a.jsonl")
	must(t, AppendLine(p, []byte("1")))
	holder, err := os.OpenFile(p, os.O_RDONLY, 0)
	must(t, err)
	defer holder.Close()
	must(t, syscall.Flock(int(holder.Fd()), syscall.LOCK_EX))
	synctest.Test(t, func(t *testing.T) {
		done := make(chan struct{})
		go func() {
			defer close(done)
			_ = AppendLine(p, []byte("2"))
		}()
		synctest.Wait() // it waits for the lock
		select {
		case <-done:
			t.Error("did not wait")
		default:
		}
		tmp := filepath.Join(dir, "tmp")
		must(t, os.Symlink(v, tmp))
		must(t, os.Rename(tmp, p))
		must(t, syscall.Flock(int(holder.Fd()), syscall.LOCK_UN))
		<-done
	})
	victimKept(t, v)
}
