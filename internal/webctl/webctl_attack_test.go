//go:build unix

package webctl

import (
	"io"
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"golang.org/x/sys/unix"
)

// Attacks on asagao web's folder, lock and socket (Issue #247 段 4, design-web.md 9 章).

// XDG_RUNTIME_DIR that is itself a link is not used: the state folder is.
func TestAttackRuntimeDirThatIsALinkFallsBack(t *testing.T) {
	real := shortDir(t)
	link := filepath.Join(shortDir(t), "run")
	if err := os.Symlink(real, link); err != nil {
		t.Fatal(err)
	}
	t.Setenv("XDG_RUNTIME_DIR", link)
	state := shortDir(t)
	t.Setenv("XDG_STATE_HOME", state)
	dir, err := Dir()
	if err != nil {
		t.Fatal(err)
	}
	if want := filepath.Join(realPath(t, state), "asagao"); dir != want {
		t.Errorf("Dir = %s, want %s", dir, want)
	}
	if _, err := os.Lstat(filepath.Join(real, "asagao")); err == nil {
		t.Error("a folder was made through the link")
	}
}

// A runtime folder of another user (the root folder) is not used.
func TestAttackRuntimeDirOfAnotherOwnerFallsBack(t *testing.T) {
	if os.Getuid() == 0 {
		t.Skip("root owns it")
	}
	t.Setenv("XDG_RUNTIME_DIR", "/")
	state := shortDir(t)
	t.Setenv("XDG_STATE_HOME", state)
	dir, err := Dir()
	if err != nil || !strings.HasPrefix(dir, realPath(t, state)) {
		t.Errorf("Dir = %s, %v", dir, err)
	}
}

// The state folder: a link on the way is followed to where it is (the folder is made
// there, private), but the last folder as a link, a file, or a group-open folder is refused.
func TestAttackStateDirVariants(t *testing.T) {
	t.Setenv("XDG_RUNTIME_DIR", "")
	base := shortDir(t)
	real := shortDir(t)
	if err := os.Symlink(real, filepath.Join(base, "via")); err != nil {
		t.Fatal(err)
	}
	t.Setenv("XDG_STATE_HOME", filepath.Join(base, "via"))
	dir, err := Dir()
	if err != nil {
		t.Fatalf("a link on the way: %v", err)
	}
	if want := filepath.Join(realPath(t, real), "asagao"); dir != want {
		t.Errorf("Dir = %s, want %s", dir, want)
	}
	if fi, err := os.Lstat(dir); err != nil || fi.Mode().Perm() != 0o700 {
		t.Errorf("folder %v %v", fi, err)
	}
	for name, make := range map[string]func(p string) error{
		"file":       func(p string) error { return os.WriteFile(p, nil, 0o600) },
		"group open": func(p string) error { return os.Mkdir(p, 0o770) },
		"read open":  func(p string) error { return os.Mkdir(p, 0o750) },
		"link": func(p string) error {
			return os.Symlink(shortDir(t), p)
		},
	} {
		st := shortDir(t)
		t.Setenv("XDG_STATE_HOME", st)
		p := filepath.Join(st, "asagao")
		if err := make(p); err != nil {
			t.Fatal(err)
		}
		if name != "file" && name != "link" {
			_ = os.Chmod(p, map[string]os.FileMode{"group open": 0o770, "read open": 0o750}[name])
		}
		if d, err := Dir(); err == nil {
			t.Errorf("%s: taken as %s", name, d)
		}
	}
}

// web.lock as a link is not opened (and what it points at is not touched).
func TestAttackLockLinkRefused(t *testing.T) {
	dir := shortDir(t)
	victim := filepath.Join(shortDir(t), "victim")
	if err := os.WriteFile(victim, []byte("keep"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(victim, filepath.Join(dir, LockName)); err != nil {
		t.Fatal(err)
	}
	if l, ok, err := TryLock(dir); err == nil || ok {
		l.Release()
		t.Fatalf("link taken: %v %v", ok, err)
	}
	if b, _ := os.ReadFile(victim); string(b) != "keep" {
		t.Errorf("victim = %q", b)
	}
}

// A lock is inherited by no child (O_CLOEXEC) and Release twice is safe.
func TestAttackLockCloexecAndDoubleRelease(t *testing.T) {
	dir := shortDir(t)
	l, ok, err := TryLock(dir)
	if err != nil || !ok {
		t.Fatal(ok, err)
	}
	fl, err := unix.FcntlInt(l.f.Fd(), unix.F_GETFD, 0)
	if err != nil || fl&unix.FD_CLOEXEC == 0 {
		t.Errorf("lock fd flags %d, %v", fl, err)
	}
	l.Release()
	l.Release()
	(*Lock)(nil).Release()
}

// The socket is 0600 whatever the umask is, and the umask is given back.
func TestAttackSocketModeUnderOpenUmask(t *testing.T) {
	old := unix.Umask(0)
	defer unix.Umask(old)
	dir := shortDir(t)
	l, _ := serveTest(t, dir)
	fi, err := os.Lstat(l.Path())
	if err != nil || fi.Mode().Perm() != 0o600 {
		t.Fatalf("socket %v, %v", fi.Mode(), err)
	}
	if got := unix.Umask(0); got != 0 {
		t.Errorf("umask left as %o", got)
	}
}

// A link (even to a socket) or a folder in the socket's place is not removed.
func TestAttackListenKeepsALinkOrFolder(t *testing.T) {
	dir := shortDir(t)
	other := shortDir(t)
	ol, err := Listen(other, func(string) (string, error) { return "", nil })
	if err != nil {
		t.Fatal(err)
	}
	defer ol.Close()
	sock := filepath.Join(dir, SockName)
	if err := os.Symlink(ol.Path(), sock); err != nil {
		t.Fatal(err)
	}
	if _, err := Listen(dir, nil); err == nil {
		t.Error("a link was replaced")
	}
	if _, err := os.Lstat(ol.Path()); err != nil {
		t.Errorf("target socket gone: %v", err)
	}
	os.Remove(sock)
	if err := os.Mkdir(sock, 0o700); err != nil {
		t.Fatal(err)
	}
	if _, err := Listen(dir, nil); err == nil {
		t.Error("a folder was replaced")
	}
}

// A client that says nothing is let go within ConnTimeout and blocks no one.
func TestAttackSilentClientDoesNotBlock(t *testing.T) {
	dir := shortDir(t)
	serveTest(t, dir)
	c, err := net.Dial("unix", filepath.Join(dir, SockName))
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	if _, err := RequestURL(dir, "/"); err != nil {
		t.Errorf("another request while one is silent: %v", err)
	}
	start := time.Now()
	_ = c.SetReadDeadline(time.Now().Add(ConnTimeout + 2*time.Second))
	buf := make([]byte, 64)
	_, _ = c.Read(buf) // answer or EOF once it gives up
	if d := time.Since(start); d > ConnTimeout+time.Second {
		t.Errorf("held the connection %v", d)
	}
}

// Without a newline, a huge or endless request gets no URL, issues nothing.
func TestAttackOversizeRequestIssuesNothing(t *testing.T) {
	dir := shortDir(t)
	_, n := serveTest(t, dir)
	for _, body := range []string{
		strings.Repeat("a", 5*MaxRequest),
		`{"v":1,"op":"url","path":"/"` + strings.Repeat(" ", 2*MaxRequest) + `}`,
		"\x00\x01\x02{",
		`[]`,
		`{"v":1,"op":"url","path":"/"}{"v":1}`[:20],
	} {
		if got := raw(t, dir, body+"\n"); strings.Contains(got, "http") {
			t.Errorf("%.30q answered %q", body, got)
		}
	}
	if n.Load() != 0 {
		t.Errorf("issued %d", n.Load())
	}
}

// Many requests at once each get their own URL.
func TestAttackConcurrentRequests(t *testing.T) {
	dir := shortDir(t)
	l, err := Listen(dir, func(path string) (string, error) {
		return "http://localhost:1" + path + "?t=" + randTok(), nil
	})
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	var wg sync.WaitGroup
	var mu sync.Mutex
	seen := map[string]bool{}
	for range 40 {
		wg.Go(func() {
			u, err := RequestURL(dir, "/")
			if err != nil {
				t.Error(err)
				return
			}
			mu.Lock()
			if seen[u] {
				t.Errorf("same URL twice: %s", u)
			}
			seen[u] = true
			mu.Unlock()
		})
	}
	wg.Wait()
}

var tokCount atomic.Int64

func randTok() string {
	n := tokCount.Add(1)
	s := ""
	for ; n > 0; n /= 10 {
		s = string(rune('a'+n%10)) + s
	}
	return "x" + s
}

// An issue error is not told to the client.
func TestAttackIssueErrorNotLeaked(t *testing.T) {
	dir := shortDir(t)
	l, err := Listen(dir, func(string) (string, error) { return "", os.ErrPermission })
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	got := raw(t, dir, `{"v":1,"op":"url","path":"/"}`+"\n")
	if !strings.Contains(got, "error") || strings.Contains(got, "permission") {
		t.Errorf("answered %q", got)
	}
	if _, err := RequestURL(dir, "/"); err == nil {
		t.Error("no error")
	}
}

// fakeServer answers every connection with reply (after reading the request), or hangs.
func fakeServer(t *testing.T, dir string, reply string, hang bool) {
	t.Helper()
	ln, err := net.Listen("unix", filepath.Join(dir, SockName))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ln.Close() })
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			go func() {
				defer c.Close()
				buf := make([]byte, 256)
				_, _ = c.Read(buf)
				if hang { // until the other end gives up
					_ = c.SetReadDeadline(time.Now().Add(30 * time.Second))
					_, _ = io.Copy(io.Discard, c)
					return
				}
				_, _ = c.Write([]byte(reply))
			}()
		}
	}()
}

// An answer that is not a URL of asagao web for the path is not taken.
func TestAttackRequestURLDistrustsTheAnswer(t *testing.T) {
	for name, reply := range map[string]string{
		"other host":   `{"url":"http://evil.example/?t=a"}` + "\n",
		"other path":   `{"url":"http://localhost:5/a/apv_abcdefghijklmnopqrst?t=a"}` + "\n",
		"control char": `{"url":"http://localhost:5/?t=a\u001b[31m"}` + "\n",
		"huge":         `{"url":"http://localhost:5/?t=` + strings.Repeat("a", 2*MaxRequest) + `"}` + "\n",
		"not json":     "hello\n",
		"empty":        "",
		"userinfo":     `{"url":"http://localhost:5@evil/?t=a"}` + "\n",
		"error":        `{"error":"nope"}` + "\n",
	} {
		t.Run(name, func(t *testing.T) {
			dir := shortDir(t)
			fakeServer(t, dir, reply, false)
			if u, err := RequestURL(dir, "/"); err == nil {
				t.Errorf("took %q", u)
			}
		})
	}
}

// A server that never answers is given up on after about ConnTimeout.
func TestAttackRequestURLTimesOut(t *testing.T) {
	dir := shortDir(t)
	fakeServer(t, dir, "", true)
	start := time.Now()
	if _, err := RequestURL(dir, "/"); err == nil {
		t.Fatal("no error")
	}
	if d := time.Since(start); d > ConnTimeout+time.Second {
		t.Errorf("waited %v", d)
	}
}

// WaitURL gives up at its time, takes a socket that comes meanwhile, and refuses a bad
// path without waiting.
func TestAttackWaitURL(t *testing.T) {
	dir := shortDir(t)
	start := time.Now()
	const wait = 300 * time.Millisecond
	if _, err := WaitURL(dir, "/", wait); err == nil || time.Since(start) > 2*time.Second {
		t.Errorf("no server: %v after %v", err, time.Since(start))
	}
	if d := time.Since(start); d < wait { // (a socket not there yet is waited for)
		t.Errorf("no server: gave up after %v", d)
	}
	start = time.Now()
	if _, err := WaitURL(dir, "/a/x", 5*time.Second); err == nil || time.Since(start) > time.Second {
		t.Errorf("bad path: %v after %v", err, time.Since(start))
	}

	// The first server only tells that it was asked, and goes without an answer.
	first, err := net.Listen("unix", filepath.Join(dir, SockName))
	if err != nil {
		t.Fatal(err)
	}
	defer first.Close()
	if err := first.(*net.UnixListener).SetDeadline(time.Now().Add(30 * time.Second)); err != nil {
		t.Fatal(err)
	}
	var u string
	ended := make(chan error, 1)
	go func() {
		var err error
		u, err = WaitURL(dir, "/", 30*time.Second)
		ended <- err
	}()
	c, err := first.Accept()
	if err != nil {
		t.Fatal(err)
	}
	c.Close()
	first.Close() // (removes the socket)
	l, err := Listen(dir, func(p string) (string, error) { return "http://localhost:9" + p + "?t=z", nil })
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	if err := <-ended; err != nil || u != "http://localhost:9/?t=z" {
		t.Errorf("late server: %q %v", u, err)
	}
}

// Close is safe twice and at once, and the socket can be made again.
func TestAttackCloseTwiceAndRelisten(t *testing.T) {
	dir := shortDir(t)
	for range 3 {
		l, err := Listen(dir, func(string) (string, error) { return "http://localhost:1/?t=a", nil })
		if err != nil {
			t.Fatal(err)
		}
		var wg sync.WaitGroup
		for range 3 {
			wg.Go(l.Close)
		}
		wg.Wait()
		if _, err := os.Lstat(l.Path()); !os.IsNotExist(err) {
			t.Errorf("socket left: %v", err)
		}
	}
}
