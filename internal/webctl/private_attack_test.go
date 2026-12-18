//go:build unix

package webctl

import (
	"net"
	"os"
	"path/filepath"
	"testing"
)

// Attacks on PrivateSubdir and RemoveStaleSocket (Issue #297 段 1).

func TestAttackPrivateSubdirParentOpenToOthers(t *testing.T) {
	for _, mode := range []os.FileMode{0o770, 0o707, 0o777, 0o720, 0o702} {
		parent := shortDir(t)
		if err := os.Chmod(parent, mode); err != nil {
			t.Fatal(err)
		}
		if _, err := PrivateSubdir(parent, "tui"); err == nil {
			t.Errorf("parent %o: taken", mode)
		}
		if _, err := os.Lstat(filepath.Join(parent, "tui")); err == nil {
			t.Errorf("parent %o: a folder was made in it", mode)
		}
	}
	// readable by others (not writable) is fine
	parent := shortDir(t)
	if err := os.Chmod(parent, 0o755); err != nil {
		t.Fatal(err)
	}
	if _, err := PrivateSubdir(parent, "tui"); err != nil {
		t.Errorf("0755 parent refused: %v", err)
	}
}

// A folder above dir that others may write to, without the sticky bit, is refused: they
// could rename dir and put their own in its place (Issue #299). A sticky one (/tmp's) is
// fine, and so is the test's own temporary folder (macOS's /private/var/folders/...).
func TestAttackPrivateSubdirAncestorOpenToOthers(t *testing.T) {
	for _, mode := range []os.FileMode{0o777, 0o770, 0o757} {
		grand := shortDir(t)
		parent := filepath.Join(grand, "a", "state")
		if err := os.MkdirAll(parent, 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.Chmod(grand, mode); err != nil {
			t.Fatal(err)
		}
		if _, err := PrivateSubdir(parent, "tui"); err == nil {
			t.Errorf("ancestor %o: taken", mode)
		}
		if _, err := os.Lstat(filepath.Join(parent, "tui")); err == nil {
			t.Errorf("ancestor %o: a folder was made", mode)
		}
		if err := os.Chmod(grand, mode|os.ModeSticky); err != nil {
			t.Fatal(err)
		}
		if _, err := PrivateSubdir(parent, "tui"); err != nil {
			t.Errorf("sticky ancestor %o refused: %v", mode, err)
		}
	}
	if _, err := PrivateSubdir(filepath.Join(t.TempDir(), "state"), "tui"); err != nil {
		t.Errorf("the temporary folder refused: %v", err)
	}
}

// A folder above dir owned by someone else (not root) is refused, even when only its
// owner may write to it: the owner may rename what is in it (Issue #299).
func TestAttackPrivateSubdirAncestorOfAnother(t *testing.T) {
	old := ancestorOwnerOK
	ancestorOwnerOK = func(uid int) bool { return uid == 0 } // the user's own folders play another's
	t.Cleanup(func() { ancestorOwnerOK = old })
	parent := filepath.Join(shortDir(t), "state")
	if _, err := PrivateSubdir(parent, "tui"); err == nil {
		t.Error("a folder of another above was taken")
	}
	if _, err := os.Lstat(filepath.Join(parent, "tui")); err == nil {
		t.Error("a folder was made")
	}
}

func TestAttackPrivateSubdirParentIsAFile(t *testing.T) {
	f := filepath.Join(shortDir(t), "f")
	if err := os.WriteFile(f, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := PrivateSubdir(f, "tui"); err == nil {
		t.Error("a file as the parent")
	}
}

func TestAttackPrivateSubdirBadNames(t *testing.T) {
	parent := shortDir(t)
	for _, n := range []string{"", ".", "..", "a/b", "/", "../x", "x/"} {
		if _, err := PrivateSubdir(parent, n); err == nil {
			t.Errorf("name %q taken", n)
		}
	}
}

func TestAttackPrivateSubdirTheFolderItself(t *testing.T) {
	parent := shortDir(t)
	sub, err := PrivateSubdir(parent, "tui")
	if err != nil {
		t.Fatal(err)
	}
	if fi, _ := os.Lstat(sub); fi.Mode().Perm() != 0o700 {
		t.Errorf("made %v", fi.Mode())
	}
	// open to others (someone else's making, or chmod): refused, not repaired
	for _, mode := range []os.FileMode{0o755, 0o750, 0o701, 0o777} {
		if err := os.Chmod(sub, mode); err != nil {
			t.Fatal(err)
		}
		if _, err := PrivateSubdir(parent, "tui"); err == nil {
			t.Errorf("folder %o taken", mode)
		}
		if fi, _ := os.Lstat(sub); fi.Mode().Perm() != mode {
			t.Errorf("folder %o was changed to %v", mode, fi.Mode().Perm())
		}
	}
	// a link
	if err := os.Remove(sub); err != nil {
		t.Fatal(err)
	}
	other := shortDir(t)
	if err := os.Symlink(other, sub); err != nil {
		t.Fatal(err)
	}
	if _, err := PrivateSubdir(parent, "tui"); err == nil {
		t.Error("a link taken")
	}
	// a file
	os.Remove(sub)
	if err := os.WriteFile(sub, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := PrivateSubdir(parent, "tui"); err == nil {
		t.Error("a file taken")
	}
}

func TestAttackPrivateSubdirParentLinkIsResolved(t *testing.T) {
	real := shortDir(t)
	link := filepath.Join(shortDir(t), "l")
	if err := os.Symlink(real, link); err != nil {
		t.Fatal(err)
	}
	sub, err := PrivateSubdir(link, "tui")
	if err != nil {
		t.Fatal(err)
	}
	want, _ := filepath.EvalSymlinks(real)
	if sub != filepath.Join(want, "tui") {
		t.Errorf("sub %s, want it under the real %s", sub, want)
	}
}

func TestAttackPrivateSubdirMakesMissingParent(t *testing.T) {
	parent := filepath.Join(shortDir(t), "a", "b")
	sub, err := PrivateSubdir(parent, "tui")
	if err != nil {
		t.Fatal(err)
	}
	if fi, err := os.Lstat(sub); err != nil || fi.Mode().Perm() != 0o700 {
		t.Errorf("%v %v", fi, err)
	}
}

func TestAttackRemoveStaleSocket(t *testing.T) {
	dir := shortDir(t)
	if err := RemoveStaleSocket(filepath.Join(dir, "none.sock")); err != nil {
		t.Errorf("missing: %v", err)
	}
	// a file is refused and kept
	f := filepath.Join(dir, "f.sock")
	if err := os.WriteFile(f, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := RemoveStaleSocket(f); err == nil {
		t.Error("a file removed")
	}
	if _, err := os.Lstat(f); err != nil {
		t.Errorf("the file is gone: %v", err)
	}
	// a directory is refused and kept
	d := filepath.Join(dir, "d.sock")
	if err := os.Mkdir(d, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := RemoveStaleSocket(d); err == nil {
		t.Error("a folder removed")
	}
	// a link to a socket is refused (the link stays, and so does its target)
	target := filepath.Join(dir, "t.sock")
	ln, err := net.Listen("unix", target)
	if err != nil {
		t.Fatal(err)
	}
	ln.(*net.UnixListener).SetUnlinkOnClose(false)
	defer ln.Close()
	link := filepath.Join(dir, "l.sock")
	if err := os.Symlink(target, link); err != nil {
		t.Fatal(err)
	}
	if err := RemoveStaleSocket(link); err == nil {
		t.Error("a link removed")
	}
	if _, err := os.Lstat(target); err != nil {
		t.Errorf("the target is gone: %v", err)
	}
	// a socket of the user's own is removed
	if err := RemoveStaleSocket(target); err != nil {
		t.Errorf("socket: %v", err)
	}
	if _, err := os.Lstat(target); !os.IsNotExist(err) {
		t.Errorf("the socket stays: %v", err)
	}
}
