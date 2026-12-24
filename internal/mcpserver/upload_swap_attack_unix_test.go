//go:build unix

package mcpserver

import (
	"errors"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync/atomic"
	"syscall"
	"testing"
	"time"
)

// #114: UploadPolicy.Open on its own, attacked.

// A folder above the file swapped for a symlink to another folder (with a file of the same
// name holding a secret) while Open is called: what Open returns is never the secret.
func TestUploadOpenAttackFolderSwapRace(t *testing.T) {
	root := t.TempDir()
	allowed := filepath.Join(root, "allowed")
	secretDir := filepath.Join(root, "secrets")
	must(t, os.MkdirAll(filepath.Join(allowed, "sub"), 0o700))
	must(t, os.MkdirAll(secretDir, 0o700))
	must(t, os.WriteFile(filepath.Join(allowed, "sub", "a.txt"), []byte("public"), 0o600))
	must(t, os.WriteFile(filepath.Join(secretDir, "a.txt"), []byte("SECRET"), 0o600))
	p := UploadPolicy{Allowed: []string{allowed}}
	path := filepath.Join(mustEval(allowed), "sub", "a.txt")

	var stop atomic.Bool
	var opens atomic.Int64 // begun
	done := make(chan struct{})
	go func() {
		defer close(done)
		sub, old := filepath.Join(allowed, "sub"), filepath.Join(allowed, "sub.old")
		for !stop.Load() {
			if os.Rename(sub, old) != nil {
				continue
			}
			_ = os.Symlink(secretDir, sub)
			// the symlink stays until the next Open begins, and goes away in the middle of it
			for n := opens.Load(); opens.Load() == n && !stop.Load(); {
				runtime.Gosched()
			}
			_ = os.Remove(sub)
			_ = os.Rename(old, sub)
		}
	}()
	opened := 0
	for i := 0; i < 3000; i++ {
		opens.Add(1)
		f, err := p.Open(path)
		if err != nil {
			continue
		}
		b, _ := io.ReadAll(f)
		f.Close()
		opened++
		if strings.Contains(string(b), "SECRET") {
			stop.Store(true)
			<-done
			t.Fatalf("Open returned the secret behind the swapped folder (iteration %d)", i)
		}
	}
	stop.Store(true)
	<-done
	t.Logf("%d of 3000 opens succeeded", opened)
}

// The file swapped between itself and a hard link to a secret: never the secret.
//
// While a rename over the name is in flight, a lookup of the name can still return the
// old file (the secret) after its link count has already dropped to 1, so both the open
// and the Lstat see "the secret, one link" for a moment (seen on macOS under heavy CPU
// load, about once in 1000 runs). On macOS the open file's own name and folder close it
// (#126, TestUploadOpenRefusesStaleLookupOfReplacedHardLink makes the window on purpose).
// Elsewhere the window is not known to exist and nothing checks for it, so the test runs
// there only with ASAGAO_RACE_TESTS=1. TestUploadOpenHardLinkSwappedAroundStat keeps the
// property of #124 (a count read before the name was swapped back is not trusted) on
// every OS, in a fixed order.
func TestUploadOpenAttackHardLinkSwapRace(t *testing.T) {
	if runtime.GOOS != "darwin" && os.Getenv("ASAGAO_RACE_TESTS") == "" {
		t.Skip("a lookup during a rename may return the old file with its new link count; only macOS checks the open file's name (#126); set ASAGAO_RACE_TESTS=1 to run")
	}
	allowed := t.TempDir()
	secret := write(t, filepath.Join(t.TempDir(), ".ssh", "id_ed25519"))
	must(t, os.WriteFile(secret, []byte("SECRET"), 0o600))
	target := filepath.Join(allowed, "n.txt")
	must(t, os.WriteFile(target, []byte("public"), 0o600))
	p := UploadPolicy{Allowed: []string{allowed}}
	// a hard link needs the same device: put the secret next to the target instead
	secret = filepath.Join(allowed, ".hidden-secret")
	must(t, os.WriteFile(secret, []byte("SECRET"), 0o600))
	var stop atomic.Bool
	done := make(chan struct{})
	go func() {
		defer close(done)
		l, r := filepath.Join(allowed, "l.tmp"), filepath.Join(allowed, "r.tmp")
		for !stop.Load() {
			_ = os.Remove(l)
			if os.Link(secret, l) == nil {
				_ = os.Rename(l, target)
			}
			if os.WriteFile(r, []byte("public"), 0o600) == nil {
				_ = os.Rename(r, target)
			}
		}
	}()
	for i := 0; i < 3000; i++ {
		f, err := p.Open(target)
		if err != nil {
			continue
		}
		b, _ := io.ReadAll(f)
		f.Close()
		if strings.Contains(string(b), "SECRET") {
			stop.Store(true)
			<-done
			t.Fatalf("Open returned a hard link to the secret (iteration %d)", i)
		}
	}
	stop.Store(true)
	<-done
}

// #124: the race above, in its losing order, made on purpose. Open opens the name while it
// is a hard link to the secret; the name is swapped to a plain file (the secret back to one
// link) before the open file is statted, and back to the secret link right after. The link
// count from that stat is 1 and the file at the name is again the one opened: Open must
// still refuse it.
func TestUploadOpenHardLinkSwappedAroundStat(t *testing.T) {
	allowed := t.TempDir()
	secret := filepath.Join(allowed, ".hidden-secret")
	must(t, os.WriteFile(secret, []byte("SECRET"), 0o600))
	target := filepath.Join(allowed, "n.txt")
	must(t, os.Link(secret, target))
	p := UploadPolicy{Allowed: []string{allowed}}

	orig := statOpened
	t.Cleanup(func() { statOpened = orig })
	statOpened = func(f *os.File) (os.FileInfo, error) {
		public := filepath.Join(allowed, "r.tmp")
		must(t, os.WriteFile(public, []byte("public"), 0o600))
		must(t, os.Rename(public, target)) // the secret has one link now
		info, err := f.Stat()
		if err == nil && links(info) != 1 {
			t.Fatalf("setup: the opened file has %d links at the stat, want 1", links(info))
		}
		l := filepath.Join(allowed, "l.tmp")
		must(t, os.Link(secret, l))
		must(t, os.Rename(l, target)) // the name is the secret again
		return info, err
	}

	f, err := p.Open(target)
	if err == nil {
		b, _ := io.ReadAll(f)
		f.Close()
		t.Fatalf("Open returned the file (%q), want refused as a hard link", b)
	}
	if !strings.Contains(enMsg(err), "hard link") {
		t.Fatalf("Open = %v, want refused as a hard link (the swap was not caught by the link count)", err)
	}
}

// #124: the folders are walked with search permission only. A folder above the allowed
// one that may be passed through but not listed (0711) does not stop the upload, and a
// file that cannot be opened is reported as it is, not as "changed; try again".
func TestUploadOpenThroughSearchOnlyFolder(t *testing.T) {
	root := mustEval(t.TempDir())
	pass := filepath.Join(root, "pass")
	allowed := filepath.Join(pass, "allowed")
	must(t, os.MkdirAll(allowed, 0o700))
	file := filepath.Join(allowed, "a.txt")
	must(t, os.WriteFile(file, []byte("public"), 0o600))
	locked := filepath.Join(allowed, "locked.txt")
	must(t, os.WriteFile(locked, []byte("x"), 0o000))
	must(t, os.Chmod(pass, 0o111))
	t.Cleanup(func() { _ = os.Chmod(pass, 0o700) })
	p := UploadPolicy{Allowed: []string{allowed}}

	f, err := p.Open(file)
	if err != nil {
		t.Fatalf("Open through a search-only folder: %v", err)
	}
	b, err := io.ReadAll(f)
	f.Close()
	if err != nil || string(b) != "public" {
		t.Fatalf("read = %q, %v; want public", b, err)
	}
	if os.Geteuid() != 0 { // root may open a 0000 file
		if _, err := p.Open(locked); err == nil || errors.Is(err, errUploadChanged) {
			t.Fatalf("Open(0000 file) = %v, want the permission error itself", err)
		}
	}
}

// #124: the folder swap above, at the moment of the open. A folder of the checked path is
// a symlink to the secrets' folder when the file is opened: the open fails, whatever the
// path looks like when it is checked again (a swap back in time would pass that check).
func TestOpenNoFollowRefusesSymlinkedFolder(t *testing.T) {
	root := mustEval(t.TempDir())
	secretDir := filepath.Join(root, "secrets")
	must(t, os.MkdirAll(secretDir, 0o700))
	must(t, os.WriteFile(filepath.Join(secretDir, "a.txt"), []byte("SECRET"), 0o600))
	allowed := filepath.Join(root, "allowed")
	must(t, os.MkdirAll(allowed, 0o700))
	must(t, os.Symlink(secretDir, filepath.Join(allowed, "sub")))
	for _, path := range []string{
		filepath.Join(allowed, "sub", "a.txt"),
		filepath.Join(allowed, "sub", "..", "sub", "a.txt"),
	} {
		f, err := openNoFollow(path)
		if err == nil {
			b, _ := io.ReadAll(f)
			f.Close()
			t.Fatalf("openNoFollow(%s) opened %q through the symlinked folder, want refused", path, b)
		}
	}
	// The same path with real folders opens, and reads as a blocking regular file.
	must(t, os.Remove(filepath.Join(allowed, "sub")))
	must(t, os.Mkdir(filepath.Join(allowed, "sub"), 0o700))
	must(t, os.WriteFile(filepath.Join(allowed, "sub", "a.txt"), []byte("public"), 0o600))
	f, err := openNoFollow(filepath.Join(allowed, "sub", "a.txt"))
	if err != nil {
		t.Fatalf("openNoFollow of a real path: %v", err)
	}
	defer f.Close()
	if b, err := io.ReadAll(f); err != nil || string(b) != "public" {
		t.Fatalf("read = %q, %v; want public", b, err)
	}
	if _, err := openNoFollow("rel/a.txt"); err == nil {
		t.Fatal("openNoFollow of a relative path succeeded")
	}
}

// What Open refuses, quickly: a FIFO, a folder, a symlink to /dev/zero, a hard link, a
// symlink out of the allowed folder, a hidden file.
func TestUploadOpenAttackRefused(t *testing.T) {
	allowed := t.TempDir()
	p := UploadPolicy{Allowed: []string{allowed}}
	fifo := filepath.Join(allowed, "pipe")
	must(t, syscall.Mkfifo(fifo, 0o600))
	must(t, os.Mkdir(filepath.Join(allowed, "dir"), 0o700))
	must(t, os.Symlink("/dev/zero", filepath.Join(allowed, "zero")))
	orig := filepath.Join(allowed, "orig.txt")
	must(t, os.WriteFile(orig, []byte("x"), 0o600))
	must(t, os.Link(orig, filepath.Join(allowed, "hard.txt")))
	must(t, os.Symlink(orig, filepath.Join(allowed, "inside-link.txt")))
	must(t, os.WriteFile(filepath.Join(allowed, ".dot"), []byte("x"), 0o600))
	for _, name := range []string{"pipe", "zero", "hard.txt", "orig.txt", ".dot"} {
		done := make(chan error, 1)
		go func() {
			f, err := p.Open(filepath.Join(allowed, name))
			if err == nil {
				f.Close()
			}
			done <- err
		}()
		select {
		case err := <-done:
			// A FIFO is opened (O_NONBLOCK, no wait) and refused later by the store as not a
			// regular file (TestUploadToolRefusesSpecialFiles); orig.txt lost its single
			// link when hard.txt was made, so it is refused too.
			if err == nil && name != "pipe" {
				t.Errorf("Open(%s) = nil, want refused", name)
			}
		case <-time.After(3 * time.Second):
			t.Fatalf("Open(%s) did not return", name)
		}
	}
}
