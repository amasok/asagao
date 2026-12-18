//go:build unix

package webctl

import (
	"net"
	"os"
	"path/filepath"
	"syscall"
	"testing"
)

// More attacks of Issue #299: PrivateSubdir's walk to the root, and what RemoveStaleSocket
// leaves.

// Through a symbolic link the folders of the real path count, not the link's: a link in a
// safe place to a folder under an open one is refused; a link in an open place to a folder
// under safe ones is fine.
func TestAttackPrivateSubdirViaLink(t *testing.T) {
	open := shortDir(t)
	real := filepath.Join(open, "a", "b")
	if err := os.MkdirAll(real, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(open, 0o777); err != nil {
		t.Fatal(err)
	}
	safe := shortDir(t)
	link := filepath.Join(safe, "l")
	if err := os.Symlink(real, link); err != nil {
		t.Fatal(err)
	}
	if _, err := PrivateSubdir(link, "tui"); err == nil {
		t.Error("a link to a folder under an open one was taken")
	}
	if _, err := os.Lstat(filepath.Join(real, "tui")); err == nil {
		t.Error("a folder was made under the open one")
	}

	// the other way round
	okReal := filepath.Join(shortDir(t), "x", "y")
	if err := os.MkdirAll(okReal, 0o700); err != nil {
		t.Fatal(err)
	}
	openHome := shortDir(t)
	if err := os.Chmod(openHome, 0o777); err != nil {
		t.Fatal(err)
	}
	link2 := filepath.Join(openHome, "l")
	if err := os.Symlink(okReal, link2); err != nil {
		t.Fatal(err)
	}
	if _, err := PrivateSubdir(link2, "tui"); err != nil {
		t.Errorf("a link in an open place to a safe folder refused: %v", err)
	}
}

// The one far up the path (not the parent) counts too, and a deep path made on the way
// (dir did not exist) is checked as well.
func TestAttackPrivateSubdirFarAncestorAndMade(t *testing.T) {
	top := shortDir(t)
	deep := filepath.Join(top, "a", "b", "c", "d")
	if err := os.MkdirAll(deep, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(filepath.Join(top, "a"), 0o772); err != nil {
		t.Fatal(err)
	}
	if _, err := PrivateSubdir(deep, "tui"); err == nil {
		t.Error("an open grandparent four up was passed")
	}
	// not yet made, under the same open folder
	if _, err := PrivateSubdir(filepath.Join(top, "a", "new", "x"), "tui"); err == nil {
		t.Error("a path under an open folder, made on the way, was passed")
	}
	// a safe tree made on the way is fine
	if _, err := PrivateSubdir(filepath.Join(shortDir(t), "p", "q"), "tui"); err != nil {
		t.Errorf("a new safe path refused: %v", err)
	}
}

// Calling again with an open ancestor leaves what was made earlier; and the check does not
// leave a folder behind when it refuses.
func TestAttackPrivateSubdirRefusalLeavesNothing(t *testing.T) {
	top := shortDir(t)
	parent := filepath.Join(top, "p")
	if err := os.Mkdir(parent, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(top, 0o777); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if _, err := PrivateSubdir(parent, "tui"); err == nil {
			t.Fatal("taken")
		}
	}
	es, _ := os.ReadDir(parent)
	if len(es) != 0 {
		t.Errorf("left %v", es)
	}
}

// RemoveStaleSocket leaves a pipe, a folder with things in it, and a link to a socket; it
// removes our own dead socket.
func TestAttackRemoveStaleSocketKinds(t *testing.T) {
	dir := shortDir(t)
	fifo := filepath.Join(dir, "fifo")
	if err := syscall.Mkfifo(fifo, 0o600); err != nil {
		t.Skip("no mkfifo:", err)
	}
	folder := filepath.Join(dir, "d")
	if err := os.MkdirAll(filepath.Join(folder, "in"), 0o700); err != nil {
		t.Fatal(err)
	}
	sock := filepath.Join(dir, "s")
	ln, err := net.Listen("unix", sock)
	if err != nil {
		t.Fatal(err)
	}
	ln.(*net.UnixListener).SetUnlinkOnClose(false)
	_ = ln.Close() // a dead socket file stays
	link := filepath.Join(dir, "l")
	if err := os.Symlink(sock, link); err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{fifo, folder, link} {
		if err := RemoveStaleSocket(p); err == nil {
			t.Errorf("%s: no error", p)
		}
		if _, err := os.Lstat(p); err != nil {
			t.Errorf("%s: removed: %v", p, err)
		}
	}
	if _, err := os.Lstat(filepath.Join(folder, "in")); err != nil {
		t.Errorf("the folder's content went: %v", err)
	}
	if err := RemoveStaleSocket(sock); err != nil {
		t.Errorf("our dead socket: %v", err)
	}
	if _, err := os.Lstat(sock); err == nil {
		t.Error("our dead socket stays")
	}
	if err := RemoveStaleSocket(sock); err != nil {
		t.Errorf("none there: %v", err)
	}
}
