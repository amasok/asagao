//go:build unix

package webctl

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The folders above Dir's are checked as PrivateSubdir's are (Issue #458).

// under is a new private folder in one of mode.
func under(t *testing.T, mode os.FileMode) (above, dir string) {
	t.Helper()
	above = shortDir(t)
	dir = filepath.Join(above, "d")
	if err := os.Mkdir(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(above, mode); err != nil {
		t.Fatal(err)
	}
	return above, dir
}

func TestDirStateFolderUnderAnOpenOne(t *testing.T) {
	t.Setenv("XDG_RUNTIME_DIR", "")
	for _, mode := range []os.FileMode{0o777, 0o772} {
		above, state := under(t, mode)
		for _, s := range []string{state, above} { // (a folder above, and the very parent)
			t.Setenv("XDG_STATE_HOME", s)
			if dir, err := Dir(); err == nil {
				t.Errorf("%o: %s was taken", mode, dir)
			}
			if _, err := os.Lstat(filepath.Join(s, "asagao")); err == nil {
				t.Errorf("%o: a folder was made in %s", mode, s)
			}
		}
	}
}

// Through a link the real path counts.
func TestDirStateFolderLinkToAnOpenPlace(t *testing.T) {
	t.Setenv("XDG_RUNTIME_DIR", "")
	_, state := under(t, 0o777)
	link := filepath.Join(shortDir(t), "l")
	if err := os.Symlink(state, link); err != nil {
		t.Fatal(err)
	}
	t.Setenv("XDG_STATE_HOME", link)
	if dir, err := Dir(); err == nil {
		t.Errorf("%s was taken", dir)
	}
}

func TestDirStateFolderUnderAnothers(t *testing.T) {
	if os.Getuid() == 0 {
		t.Skip("root's folders are taken")
	}
	t.Setenv("XDG_RUNTIME_DIR", "")
	t.Setenv("XDG_STATE_HOME", shortDir(t))
	old := ancestorOwnerOK
	ancestorOwnerOK = func(uid int) bool { return uid == 0 } // the user's own folders play another's
	t.Cleanup(func() { ancestorOwnerOK = old })
	if dir, err := Dir(); err == nil {
		t.Errorf("%s was taken", dir)
	}
}

// A runtime folder under an open one is not used: the state folder is.
func TestDirRuntimeFolderUnderAnOpenOneFallsBack(t *testing.T) {
	_, rt := under(t, 0o777)
	t.Setenv("XDG_RUNTIME_DIR", rt)
	state := shortDir(t)
	t.Setenv("XDG_STATE_HOME", state)
	dir, err := Dir()
	if err != nil || !strings.HasPrefix(dir, realPath(t, state)) {
		t.Errorf("Dir = %s, %v", dir, err)
	}
}

// The usual places are taken: under a sticky folder others can write to (/tmp, also as the
// parent itself), under one others can read, and through macOS's /var and /tmp links.
func TestDirTakesTheUsualPlaces(t *testing.T) {
	_, sticky := under(t, 0o777|os.ModeSticky)
	_, readable := under(t, 0o755)
	stickyParent, _ := under(t, 0o777|os.ModeSticky)
	for _, d := range []string{sticky, readable, stickyParent, filepath.Join(t.TempDir(), "new", "state")} {
		t.Setenv("XDG_RUNTIME_DIR", "")
		t.Setenv("XDG_STATE_HOME", d)
		if _, err := Dir(); err != nil {
			t.Errorf("state folder %s: %v", d, err)
		}
	}
	t.Setenv("XDG_STATE_HOME", shortDir(t))
	for _, d := range []string{sticky, readable} {
		t.Setenv("XDG_RUNTIME_DIR", d)
		if dir, err := Dir(); err != nil || dir != filepath.Join(realPath(t, d), "asagao") {
			t.Errorf("runtime folder %s: %s, %v", d, dir, err)
		}
	}
}
