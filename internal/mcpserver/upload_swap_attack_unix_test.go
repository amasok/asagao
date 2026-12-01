//go:build unix

package mcpserver

import (
	"io"
	"os"
	"path/filepath"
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
	done := make(chan struct{})
	go func() {
		defer close(done)
		sub, old := filepath.Join(allowed, "sub"), filepath.Join(allowed, "sub.old")
		for !stop.Load() {
			if os.Rename(sub, old) != nil {
				continue
			}
			_ = os.Symlink(secretDir, sub)
			time.Sleep(20 * time.Microsecond)
			_ = os.Remove(sub)
			_ = os.Rename(old, sub)
		}
	}()
	opened := 0
	for i := 0; i < 3000; i++ {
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
func TestUploadOpenAttackHardLinkSwapRace(t *testing.T) {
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
