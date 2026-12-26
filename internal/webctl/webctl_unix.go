//go:build unix

package webctl

import (
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"time"

	"golang.org/x/sys/unix"

	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/xdg"
)

// Dir is the folder of web.lock and web.sock: $XDG_RUNTIME_DIR/asagao when
// XDG_RUNTIME_DIR is an absolute path to a folder of the user's own that only they may
// use (0700), else $XDG_STATE_HOME/asagao (~/.local/state/asagao). It is made 0700 when
// missing, and checked every time (privateDir): an error when it is a symbolic link, not the
// user's own, or open to others (it is not made 0700: someone else made it so). The folders
// above it, where they really are, are checked too (safeAncestors): a runtime folder under
// one that others could change is not used, and a state folder there is an error.
func Dir() (string, error) {
	dir := xdg.StateDir()
	if rt := xdg.RuntimeDir(); rt != "" && privateDir(filepath.Dir(rt)) == nil {
		if real, err := filepath.EvalSymlinks(filepath.Dir(rt)); err == nil && safeAncestors(real) == nil {
			dir = rt
		}
	}
	parent, err := filepath.EvalSymlinks(filepath.Dir(dir))
	if errors.Is(err, fs.ErrNotExist) {
		if err = os.MkdirAll(filepath.Dir(dir), 0o700); err == nil {
			parent, err = filepath.EvalSymlinks(filepath.Dir(dir))
		}
	}
	if err != nil {
		return "", i18n.Errorf(tBadDir, dir, err)
	}
	// The folders on the way are taken where they really are; the last one must not be
	// a link.
	dir = filepath.Join(parent, filepath.Base(dir))
	if err := safeAncestors(dir); err != nil {
		return "", err
	}
	if err := os.Mkdir(dir, 0o700); err != nil && !errors.Is(err, fs.ErrExist) {
		return "", i18n.Errorf(tBadDir, dir, err)
	}
	if err := privateDir(dir); err != nil {
		return "", i18n.Errorf(tBadDir, dir, err)
	}
	return dir, nil
}

// privateDir checks that dir is a folder (not a link to one) of the user's own that only
// they may use.
func privateDir(dir string) error {
	fi, err := os.Lstat(dir)
	if err != nil {
		return err
	}
	switch {
	case fi.Mode()&fs.ModeSymlink != 0:
		return i18n.Errorf(tSymlink)
	case !fi.IsDir():
		return i18n.Errorf(tNotDir)
	case !ownedByMe(fi):
		return i18n.Errorf(tNotOwn)
	case fi.Mode().Perm()&0o077 != 0:
		return i18n.Errorf(tTooOpen)
	}
	return nil
}

// ownedByMe reports whether fi is the user's own.
func ownedByMe(fi fs.FileInfo) bool {
	st, ok := fi.Sys().(*syscall.Stat_t)
	return ok && int(st.Uid) == os.Getuid()
}

// OwnedByMe reports whether fi (of os.Lstat) is the user's own.
func OwnedByMe(fi fs.FileInfo) bool { return ownedByMe(fi) }

// PrivateSubdir is the folder name in dir, made 0700 when missing, for sockets only the
// user may reach (the TUI's, Issue #297 design-socket.md 1.1). dir is made 0700 when
// missing and taken where it really is (symbolic links on the way resolved); it must be a
// folder of the user's own that others may not write to. The folder name itself is checked
// every time like Dir's (privateDir): an error when it is a symbolic link, not a folder,
// not the user's own, or open to others (it is not made 0700: someone else made it so).
func PrivateSubdir(dir, name string) (string, error) {
	if name == "" || name == "." || name == ".." || strings.ContainsRune(name, filepath.Separator) {
		return "", i18n.Errorf(tBadDir, name, i18n.Errorf(tNotDir))
	}
	real, err := filepath.EvalSymlinks(dir)
	if errors.Is(err, fs.ErrNotExist) {
		if err = os.MkdirAll(dir, 0o700); err == nil {
			real, err = filepath.EvalSymlinks(dir)
		}
	}
	if err != nil {
		return "", i18n.Errorf(tBadDir, dir, err)
	}
	fi, err := os.Stat(real)
	switch {
	case err != nil:
		return "", i18n.Errorf(tBadDir, real, err)
	case !fi.IsDir():
		return "", i18n.Errorf(tBadDir, real, i18n.Errorf(tNotDir))
	case !ownedByMe(fi):
		return "", i18n.Errorf(tBadDir, real, i18n.Errorf(tNotOwn))
	case fi.Mode().Perm()&0o022 != 0:
		return "", i18n.Errorf(tBadDir, real, i18n.Errorf(tTooOpen))
	}
	if err := safeAncestors(real); err != nil {
		return "", err
	}
	sub := filepath.Join(real, name)
	if err := os.Mkdir(sub, 0o700); err != nil && !errors.Is(err, fs.ErrExist) {
		return "", i18n.Errorf(tBadDir, sub, err)
	}
	if err := privateDir(sub); err != nil {
		return "", i18n.Errorf(tBadDir, sub, err)
	}
	return sub, nil
}

// safeAncestors checks the folders above real (a path with no symbolic links): none may
// be written to by others without the sticky bit (like /tmp's), else someone else could
// rename real, or a folder on the way, and put their own in its place (Issue #299). Each
// must also be the user's own or root's: its owner may rename what is in it, sticky or not.
func safeAncestors(real string) error {
	for d := filepath.Dir(real); ; d = filepath.Dir(d) {
		fi, err := os.Stat(d)
		if err != nil {
			return i18n.Errorf(tBadDir, d, err)
		}
		st, ok := fi.Sys().(*syscall.Stat_t)
		if !ok || !ancestorOwnerOK(int(st.Uid)) {
			return i18n.Errorf(tBadDir, d, i18n.Errorf(tNotOwnParent))
		}
		if fi.Mode().Perm()&0o022 != 0 && fi.Mode()&fs.ModeSticky == 0 {
			return i18n.Errorf(tBadDir, d, i18n.Errorf(tOpenParent))
		}
		if p := filepath.Dir(d); p == d {
			return nil
		}
	}
}

// ancestorOwnerOK reports whether uid may own a folder above PrivateSubdir's (a test
// changes it to see another owner refused: it cannot make one).
var ancestorOwnerOK = func(uid int) bool { return uid == 0 || uid == os.Getuid() }

// RemoveStaleSocket removes the socket at path left behind by a server that ended, before
// a new one listens there: nothing when there is none, an error (and nothing removed) when
// it is not a socket of the user's own (a file, a link, someone else's).
func RemoveStaleSocket(path string) error {
	fi, err := os.Lstat(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	if fi.Mode().Type() != fs.ModeSocket || !ownedByMe(fi) {
		return i18n.Errorf(tStaleSocket, path)
	}
	if err := os.Remove(path); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	return nil
}

// PeerCheckable reports whether the uid of a socket's other end can be taken here (a
// server does not listen where it cannot: anyone could ask it).
func PeerCheckable() bool { return peerCheckable }

// PeerPIDCheckable reports whether the pid of a socket's other end can be taken here
// (Linux's SO_PEERCRED, macOS's LOCAL_PEERPID). Elsewhere a client checks the uid only.
func PeerPIDCheckable() bool { return peerPIDCheckable }

// peerOK reports whether uid, the other end of a socket, is the user (a test changes it
// to see another uid refused).
var peerOK = func(uid int) bool { return uid == os.Getuid() }

// Lock is web.lock held: an asagao web runs.
type Lock struct{ f *os.File }

// TryLock takes web.lock in dir (Dir) for as long as asagao web runs. ok is false when
// another asagao web holds it.
func TryLock(dir string) (l *Lock, ok bool, err error) {
	f, err := os.OpenFile(filepath.Join(dir, LockName), os.O_RDWR|os.O_CREATE|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0o600)
	if err != nil {
		return nil, false, err
	}
	for {
		err = unix.Flock(int(f.Fd()), unix.LOCK_EX|unix.LOCK_NB)
		if !errors.Is(err, unix.EINTR) {
			break
		}
	}
	if errors.Is(err, unix.EWOULDBLOCK) {
		f.Close()
		return nil, false, nil
	}
	if err != nil {
		f.Close()
		return nil, false, err
	}
	return &Lock{f: f}, true, nil
}

// Release lets the lock go (the file stays: removing it could split the lock in two).
func (l *Lock) Release() {
	if l == nil || l.f == nil {
		return
	}
	_ = unix.Flock(int(l.f.Fd()), unix.LOCK_UN)
	l.f.Close()
	l.f = nil
}

// Listener is web.sock, answering the requests of `web open`.
type Listener struct {
	ln   *net.UnixListener
	path string
	wg   sync.WaitGroup
	once sync.Once
}

// umaskMu keeps the umask of Listen from leaking to another Listen of the process.
var umaskMu sync.Mutex

// Listen serves web.sock in dir (Dir) with issue, which makes a one-time URL of a path
// (/ or /a/<approval ID>). The caller holds web.lock (TryLock): a socket left behind by an
// asagao web that ended is removed, when it is a socket of the user's own. The socket is
// made 0600 (under umask 0177, then chmod), and a connection of another uid is closed
// without an answer. Each connection asks once, MaxRequest at most, within ConnTimeout.
func Listen(dir string, issue func(path string) (string, error)) (*Listener, error) {
	path := filepath.Join(dir, SockName)
	if len(path) > MaxSockPath {
		return nil, i18n.Errorf(tLongPath, path, MaxSockPath)
	}
	if !peerCheckable {
		return nil, i18n.Errorf(tNoPeerCheck)
	}
	if err := RemoveStaleSocket(path); err != nil {
		return nil, err
	}
	umaskMu.Lock()
	old := unix.Umask(0o177)
	ln, err := net.ListenUnix("unix", &net.UnixAddr{Name: path, Net: "unix"})
	unix.Umask(old)
	umaskMu.Unlock()
	if err != nil {
		return nil, err
	}
	if err := os.Chmod(path, 0o600); err != nil {
		ln.Close()
		return nil, err
	}
	l := &Listener{ln: ln, path: path}
	l.wg.Go(func() { l.serve(issue) })
	return l, nil
}

// Path is the socket's path.
func (l *Listener) Path() string { return l.path }

// Close stops answering, removes the socket and waits for the connections being answered.
func (l *Listener) Close() {
	l.once.Do(func() {
		_ = l.ln.Close() // (removes the socket: it was made by Listen)
		l.wg.Wait()
	})
}

func (l *Listener) serve(issue func(string) (string, error)) {
	for {
		c, err := l.ln.AcceptUnix()
		if err != nil {
			if errors.Is(err, net.ErrClosed) {
				return
			}
			time.Sleep(10 * time.Millisecond) // (too many files open: try again soon)
			continue
		}
		l.wg.Go(func() { answerConn(c, issue) })
	}
}

// answerConn answers one request of c, when its other end is the same uid.
func answerConn(c *net.UnixConn, issue func(string) (string, error)) {
	defer c.Close()
	if uid, err := peerUID(c); err != nil || !peerOK(uid) {
		return
	}
	_ = c.SetDeadline(time.Now().Add(ConnTimeout))
	var req request
	dec := json.NewDecoder(io.LimitReader(c, MaxRequest))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&req); err != nil || req.V != 1 || req.Op != "url" {
		_, _ = c.Write(encode(answer{Error: "bad request"}))
		return
	}
	if !ValidPath(req.Path) {
		_, _ = c.Write(encode(answer{Error: "bad path"}))
		return
	}
	u, err := issue(req.Path)
	if err != nil {
		_, _ = c.Write(encode(answer{Error: "no url"}))
		return
	}
	_, _ = c.Write(encode(answer{URL: u}))
}

// peerUID is the uid of the other end of c.
func peerUID(c *net.UnixConn) (int, error) { return peerOf(c, peerUIDOf) }

// PeerUID is the uid of the other end of c (an error where it cannot be taken).
func PeerUID(c *net.UnixConn) (int, error) { return peerOf(c, peerUIDOf) }

// PeerPID is the pid of the other end of c (an error where it cannot be taken:
// PeerPIDCheckable is false).
func PeerPID(c *net.UnixConn) (int, error) { return peerOf(c, peerPIDOf) }

func peerOf(c *net.UnixConn, of func(int) (int, error)) (int, error) {
	raw, err := c.SyscallConn()
	if err != nil {
		return -1, err
	}
	v, verr := -1, error(nil)
	if err := raw.Control(func(fd uintptr) { v, verr = of(int(fd)) }); err != nil {
		return -1, err
	}
	return v, verr
}

// RequestURL asks the asagao web whose socket is in dir (Dir) for a URL that opens path
// (/ or /a/<approval ID>) once. The other end must be the same uid, and its answer a URL of
// this computer's asagao web for path.
func RequestURL(dir, path string) (string, error) {
	if !ValidPath(path) {
		return "", i18n.Errorf(tBadPath, path)
	}
	sock := filepath.Join(dir, SockName)
	if len(sock) > MaxSockPath {
		return "", i18n.Errorf(tLongPath, sock, MaxSockPath)
	}
	d := net.Dialer{Timeout: ConnTimeout}
	conn, err := d.Dial("unix", sock)
	if err != nil {
		return "", i18n.Errorf(tNotRunning, err)
	}
	c := conn.(*net.UnixConn)
	defer c.Close()
	if uid, err := peerUID(c); err != nil || !peerOK(uid) {
		return "", i18n.Errorf(tOtherUser)
	}
	_ = c.SetDeadline(time.Now().Add(ConnTimeout))
	if _, err := c.Write(encode(request{V: 1, Op: "url", Path: path})); err != nil {
		return "", i18n.Errorf(tNotRunning, err)
	}
	var ans answer
	if err := json.NewDecoder(io.LimitReader(c, MaxRequest)).Decode(&ans); err != nil {
		return "", i18n.Errorf(tBadAnswer)
	}
	if ans.Error != "" {
		return "", i18n.Errorf(tRefused, ans.Error)
	}
	if !validURL(ans.URL, path) {
		return "", i18n.Errorf(tBadAnswer)
	}
	return ans.URL, nil
}

// Spawn starts this asagao (os.Executable) as `asagao web --serve` in the background: in a
// session of its own (no terminal), its standard input and outputs /dev/null, with the
// caller's environment. It does not wait for it: the caller waits for the socket
// (WaitURL), not for its exit code (another `web open` may have started one first).
func Spawn() error {
	exe, err := os.Executable()
	if err != nil {
		return i18n.Errorf(tNoExecutable, err)
	}
	cmd := exec.Command(exe, "web", "--serve")
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	cmd.Dir = "/" // (it does not keep the caller's folder busy while it runs)
	// (Stdin, Stdout and Stderr nil: /dev/null.)
	if err := cmd.Start(); err != nil {
		return err
	}
	go func() { _ = cmd.Wait() }()
	return nil
}

// WaitURL asks the socket in dir for a URL of path until it answers or wait passes.
func WaitURL(dir, path string, wait time.Duration) (string, error) {
	if !ValidPath(path) {
		return "", i18n.Errorf(tBadPath, path)
	}
	deadline := time.Now().Add(wait)
	for {
		u, err := RequestURL(dir, path)
		if err == nil || time.Now().After(deadline) {
			return u, err
		}
		time.Sleep(100 * time.Millisecond)
	}
}
