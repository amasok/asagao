//go:build unix

package webctl

import (
	"bufio"
	"io"
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
)

// asagao web's folder, lock and socket (Issue #247, design-web.md 4 章).

const testID = "apv_abcdefghijklmnopqrst"

// shortDir is a private folder with a short path (a socket's path is at most 104 bytes,
// and t.TempDir's on macOS is long), removed after the test.
func shortDir(t *testing.T) string {
	t.Helper()
	d, err := os.MkdirTemp("/tmp", "wc")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(d) })
	return d
}

// runtimeDir points XDG_RUNTIME_DIR at a new private folder and returns it.
func runtimeDir(t *testing.T) string {
	t.Helper()
	d := shortDir(t)
	t.Setenv("XDG_RUNTIME_DIR", d)
	return d
}

func realPath(t *testing.T, p string) string {
	t.Helper()
	r, err := filepath.EvalSymlinks(p)
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func TestDirIsMade0700InTheRuntimeDir(t *testing.T) {
	rt := runtimeDir(t)
	dir, err := Dir()
	if err != nil {
		t.Fatal(err)
	}
	if want := filepath.Join(realPath(t, rt), "asagao"); dir != want {
		t.Errorf("Dir = %s, want %s", dir, want)
	}
	fi, err := os.Lstat(dir)
	if err != nil || !fi.IsDir() || fi.Mode().Perm() != 0o700 {
		t.Errorf("folder %v, %v", fi.Mode(), err)
	}
	if again, err := Dir(); err != nil || again != dir {
		t.Errorf("second Dir: %s, %v", again, err)
	}
}

// A runtime folder that others may use (or that is not set) is not used: the state folder is.
func TestDirFallsBackToTheStateDir(t *testing.T) {
	rt := runtimeDir(t)
	if err := os.Chmod(rt, 0o755); err != nil {
		t.Fatal(err)
	}
	state := shortDir(t)
	t.Setenv("XDG_STATE_HOME", state)
	dir, err := Dir()
	if err != nil {
		t.Fatal(err)
	}
	if want := filepath.Join(realPath(t, state), "asagao"); dir != want {
		t.Errorf("Dir = %s, want %s", dir, want)
	}
	t.Setenv("XDG_RUNTIME_DIR", "relative/run")
	if dir, err := Dir(); err != nil || !strings.HasPrefix(dir, realPath(t, state)) {
		t.Errorf("relative XDG_RUNTIME_DIR: %s, %v", dir, err)
	}
}

// The folder that is a symbolic link, or open to others, is refused (not made 0700).
func TestDirRefusesALinkOrAnOpenFolder(t *testing.T) {
	rt := runtimeDir(t)
	other := shortDir(t)
	if err := os.Symlink(other, filepath.Join(rt, "asagao")); err != nil {
		t.Fatal(err)
	}
	if dir, err := Dir(); err == nil {
		t.Errorf("a link was taken: %s", dir)
	}
	if err := os.Remove(filepath.Join(rt, "asagao")); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(rt, "asagao"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(filepath.Join(rt, "asagao"), 0o755); err != nil {
		t.Fatal(err)
	}
	if dir, err := Dir(); err == nil {
		t.Errorf("a folder open to others was taken: %s", dir)
	}
	if fi, _ := os.Lstat(filepath.Join(rt, "asagao")); fi.Mode().Perm() != 0o755 {
		t.Errorf("its mode was changed to %v", fi.Mode().Perm())
	}
}

func TestLockIsHeldOnce(t *testing.T) {
	dir := shortDir(t)
	l, ok, err := TryLock(dir)
	if err != nil || !ok {
		t.Fatalf("first: %v %v", ok, err)
	}
	if _, ok2, err := TryLock(dir); err != nil || ok2 {
		t.Errorf("second while held: %v %v", ok2, err)
	}
	l.Release()
	l2, ok, err := TryLock(dir)
	if err != nil || !ok {
		t.Errorf("after release: %v %v", ok, err)
	}
	l2.Release()
	if fi, err := os.Lstat(filepath.Join(dir, LockName)); err != nil || fi.Mode().Perm() != 0o600 {
		t.Errorf("lock file: %v %v", fi, err)
	}
}

// serveTest listens in dir with an issue that hands out numbered tokens, and counts them.
func serveTest(t *testing.T, dir string) (*Listener, *atomic.Int32) {
	t.Helper()
	var n atomic.Int32
	l, err := Listen(dir, func(path string) (string, error) {
		n.Add(1)
		return "http://localhost:53122" + path + "?t=tok" + string(rune('a'+n.Load())), nil
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(l.Close)
	return l, &n
}

func TestSocketGivesAURLToTheSameUser(t *testing.T) {
	dir := shortDir(t)
	l, n := serveTest(t, dir)
	fi, err := os.Lstat(l.Path())
	if err != nil || fi.Mode().Type() != os.ModeSocket || fi.Mode().Perm() != 0o600 {
		t.Fatalf("socket %v, %v", fi.Mode(), err)
	}
	u, err := RequestURL(dir, "/a/"+testID)
	if err != nil || u != "http://localhost:53122/a/"+testID+"?t=tokb" {
		t.Errorf("RequestURL = %q, %v", u, err)
	}
	u, err = RequestURL(dir, "/")
	if err != nil || !strings.HasPrefix(u, "http://localhost:53122/?t=") {
		t.Errorf("RequestURL / = %q, %v", u, err)
	}
	for _, p := range []string{"/a/" + testID + "#1", "/a/apv_x", "/../", "/api/approvals", "", "/a/" + testID + "/x"} {
		if _, err := RequestURL(dir, p); err == nil {
			t.Errorf("path %q was asked", p)
		}
	}
	if n.Load() != 2 {
		t.Errorf("issued %d", n.Load())
	}
	l.Close()
	if _, err := os.Lstat(l.Path()); !os.IsNotExist(err) {
		t.Errorf("socket left after Close: %v", err)
	}
}

// raw sends line on the socket in dir and returns what came back.
func raw(t *testing.T, dir, line string) string {
	t.Helper()
	c, err := net.Dial("unix", filepath.Join(dir, SockName))
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	// The server may hang up before the line is written (another uid's connection is
	// closed at once): that is no answer, as when nothing comes back.
	if _, err := io.WriteString(c, line); err != nil {
		return ""
	}
	b, _ := bufio.NewReader(c).ReadString('\n')
	return b
}

// The server checks the request itself: the path, the version, the op, the size.
func TestSocketRefusesBadRequests(t *testing.T) {
	dir := shortDir(t)
	_, n := serveTest(t, dir)
	for _, line := range []string{
		`{"v":1,"op":"url","path":"/api/approvals"}` + "\n",
		`{"v":1,"op":"url","path":"/a/` + testID + `#2"}` + "\n",
		`{"v":2,"op":"url","path":"/"}` + "\n",
		`{"v":1,"op":"key","path":"/"}` + "\n",
		`{"v":1,"op":"url","path":"/","x":1}` + "\n",
		`{"v":1,"op":"url","path":"/` + strings.Repeat("a", MaxRequest) + `"}` + "\n",
	} {
		if got := raw(t, dir, line); !strings.Contains(got, `"error"`) || strings.Contains(got, "http") {
			t.Errorf("%.60s… answered %q", line, got)
		}
	}
	if n.Load() != 0 {
		t.Errorf("issued %d", n.Load())
	}
}

// A connection of another uid gets no answer, and no URL is made for it.
func TestSocketRefusesAnotherUID(t *testing.T) {
	dir := shortDir(t)
	old := peerOK
	peerOK = func(int) bool { return false }
	t.Cleanup(func() { peerOK = old }) // (after the listener's Close, registered later)
	_, n := serveTest(t, dir)
	if got := raw(t, dir, `{"v":1,"op":"url","path":"/"}`+"\n"); got != "" {
		t.Errorf("answered %q", got)
	}
	if _, err := RequestURL(dir, "/"); err == nil {
		t.Error("RequestURL took another uid's socket")
	}
	if n.Load() != 0 {
		t.Errorf("issued %d", n.Load())
	}
}

// A socket left behind (the lock was free) is removed; anything else in its place is not.
func TestListenReplacesOnlyItsOwnStaleSocket(t *testing.T) {
	dir := shortDir(t)
	l, _ := serveTest(t, dir)
	// leave the socket behind: a closed listener whose file stays
	l.ln.SetUnlinkOnClose(false)
	l.Close()
	if _, err := os.Lstat(filepath.Join(dir, SockName)); err != nil {
		t.Fatal(err)
	}
	l2, err := Listen(dir, func(string) (string, error) { return "http://localhost:1/?t=a", nil })
	if err != nil {
		t.Fatalf("stale socket: %v", err)
	}
	l2.Close()
	if err := os.WriteFile(filepath.Join(dir, SockName), []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := Listen(dir, nil); err == nil {
		t.Error("a file in the socket's place was removed")
	}
	if b, _ := os.ReadFile(filepath.Join(dir, SockName)); string(b) != "x" {
		t.Errorf("file is %q", b)
	}
}

func TestListenRefusesALongPath(t *testing.T) {
	dir := filepath.Join(shortDir(t), strings.Repeat("d", MaxSockPath))
	if _, err := Listen(dir, nil); err == nil || !strings.Contains(err.Error(), "104") {
		t.Errorf("long path: %v", err)
	}
}

// An answer that is not a URL of this computer's asagao web for the path is not taken.
func TestValidURL(t *testing.T) {
	for _, tc := range []struct {
		u, path string
		ok      bool
	}{
		{"http://localhost:5/?t=abc_-9", "/", true},
		{"http://localhost:5/a/" + testID + "?t=abc", "/a/" + testID, true},
		{"http://localhost:5/a/" + testID + "?t=abc", "/", false},
		{"https://localhost:5/?t=abc", "/", false},
		{"http://localhost:5/?t=", "/", false},
		{"http://localhost:5/?t=a b", "/", false},
		{"http://localhost:5/?t=a\x1b", "/", false},
		{"http://evil:5/?t=a", "/", false},
		{"http://localhost:x/?t=a", "/", false},
		{"http://localhost:5/?t=a&u=b", "/", false},
	} {
		if got := validURL(tc.u, tc.path); got != tc.ok {
			t.Errorf("validURL(%q, %q) = %v", tc.u, tc.path, got)
		}
	}
}
