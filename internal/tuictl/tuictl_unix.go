//go:build unix

package tuictl

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"net"
	"os"
	"path/filepath"
	"sync"
	"syscall"
	"time"

	"golang.org/x/sys/unix"

	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/webctl"
	"github.com/amasok/asagao/internal/xdg"
)

// peerOK reports whether uid, the other end of a socket, is the user (a test changes it to
// see another uid refused).
var peerOK = func(uid int) bool { return uid == os.Getuid() }

// Dir is the folder of the TUIs' sockets: $XDG_STATE_HOME/asagao/tui, always (not
// XDG_RUNTIME_DIR: a TUI and a launcher that differ in it would look in two folders). It is
// made 0700 when missing, and checked every time (webctl.PrivateSubdir).
func Dir() (string, error) { return webctl.PrivateSubdir(xdg.StateDir(), SubdirName) }

// checkDir checks that dir (Dir) is still a folder of the user's own that only they may use
// (not a link to one): each use checks it again.
func checkDir(dir string) error {
	fi, err := os.Lstat(dir)
	if err != nil {
		return err
	}
	if !fi.IsDir() || !webctl.OwnedByMe(fi) || fi.Mode().Perm()&0o077 != 0 {
		return i18n.Errorf(tBadDir, dir)
	}
	return nil
}

// encode is v as one line of JSON.
func encode(v any) []byte {
	b, _ := json.Marshal(v)
	return append(b, '\n')
}

// ---- the name's lock ----

// NameLock is the lock of a TUI's name (n-<key>.lock), held for as long as the TUI runs. The
// OS lets it go when the process ends, even when it falls.
type NameLock struct {
	mu   sync.Mutex
	f    *os.File
	name string
}

// Name is the name the lock is of.
func (l *NameLock) Name() string { return l.name }

// Release lets the lock go (the file stays: removing it could split the lock in two). It
// may be called more than once.
func (l *NameLock) Release() {
	if l == nil {
		return
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.f == nil {
		return
	}
	_ = unix.Flock(int(l.f.Fd()), unix.LOCK_UN)
	l.f.Close()
	l.f = nil
}

// held reports whether the lock is still held (not released, nor given up).
func (l *NameLock) held() bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.f != nil
}

// flock is unix.Flock tried again on EINTR.
func flock(fd, how int) error {
	for {
		err := unix.Flock(fd, how)
		if !errors.Is(err, unix.EINTR) {
			return err
		}
	}
}

// openLockFile opens the lock file path (not following a link, not waiting on a FIFO) and
// checks that it is a file of the user's own.
func openLockFile(path string, flag int) (*os.File, error) {
	f, err := os.OpenFile(path, flag|unix.O_NOFOLLOW|unix.O_CLOEXEC|unix.O_NONBLOCK, 0o600)
	if err != nil {
		return nil, err
	}
	fi, err := f.Stat()
	if err != nil || !fi.Mode().IsRegular() || !webctl.OwnedByMe(fi) {
		f.Close()
		return nil, i18n.Errorf(tBadLock, path)
	}
	return f, nil
}

// TryLockName takes the lock of name in dir (Dir) for as long as the TUI runs
// (design-name.md 1.1). When another TUI holds it, l is nil and holder is that TUI's pid as
// its socket says (0 when it does not answer). It tries LockTries times, LockEvery apart:
// open's check of the lock holds it for a moment.
func TryLockName(dir, name string) (l *NameLock, holder int, err error) {
	if !ValidLane(name) {
		return nil, 0, i18n.Errorf(tBadName)
	}
	if err := checkDir(dir); err != nil {
		return nil, 0, err
	}
	path := filepath.Join(dir, nameLockName(name))
	f, err := openLockFile(path, os.O_RDWR|os.O_CREATE)
	if err != nil {
		return nil, 0, err
	}
	for i := 0; ; i++ {
		err = flock(int(f.Fd()), unix.LOCK_EX|unix.LOCK_NB)
		if !errors.Is(err, unix.EWOULDBLOCK) || i+1 >= LockTries {
			break
		}
		time.Sleep(LockEvery)
	}
	if errors.Is(err, unix.EWOULDBLOCK) {
		f.Close()
		return nil, holderOf(dir, name), nil
	}
	if err != nil {
		f.Close()
		return nil, 0, err
	}
	return &NameLock{f: f, name: name}, 0, nil
}

// holderOf is the pid of the TUI named name, as its socket says (0 when it does not answer
// as that name).
func holderOf(dir, name string) int {
	path := filepath.Join(dir, nameSockName(name))
	in, peer, err := askInfo(path, DialTimeout)
	if err != nil || in.Name != name || in.PID <= 0 || (peer > 0 && peer != in.PID) {
		return 0
	}
	return in.PID
}

// lockHeld reports whether a TUI holds the lock of name: a shared lock is tried and let go
// at once. A lock file that cannot be opened (other than missing) counts as held: no second
// TUI is started over it.
func lockHeld(dir, name string) bool { return lockFileHeld(filepath.Join(dir, nameLockName(name))) }

func lockFileHeld(path string) bool {
	f, err := openLockFile(path, os.O_RDONLY)
	if errors.Is(err, fs.ErrNotExist) {
		return false
	}
	if err != nil {
		return true
	}
	defer f.Close()
	err = flock(int(f.Fd()), unix.LOCK_SH|unix.LOCK_NB)
	if err == nil {
		_ = flock(int(f.Fd()), unix.LOCK_UN)
		return false
	}
	return errors.Is(err, unix.EWOULDBLOCK)
}

// ---- the TUI's socket ----

// Deliver hands an open request, received at at, to the TUI. It may block (Bubble Tea's
// p.Send waits while an editor runs). It answers on reply (which has room for one, so it
// never blocks): StateOpened, StateHeld, or ErrBadTarget when the TUI refuses the values.
// The socket answers StateQueued when no answer comes within QueueWait.
type Deliver func(req Request, at time.Time, reply chan<- string)

// Options is how a TUI listens.
type Options struct {
	// Dir is the folder of the sockets (Dir).
	Dir string
	// Info is what the TUI says of itself (LastInputAt aside): PID (the socket of an
	// unnamed TUI is <PID>.sock), PPID, Name ("" for none), Accepts ([ui] remote_open),
	// Store (StoreMark), StartedAt, Folder (FolderKey).
	Info Info
	// LastInput is when the user last pressed a key or clicked (zero: StartedAt).
	LastInput func() time.Time
	// Deliver takes the open requests.
	Deliver Deliver
	// Lock is the lock of Info.Name (TryLockName); nil for an unnamed TUI.
	Lock *NameLock
	// OnEvent is told when a named TUI's socket was made again or given up (it may be nil).
	// It is called from the socket's goroutine and must not block.
	OnEvent func(Event)
	// Version is asagao's (asagao --version's number) and Activity what the TUI is doing
	// (Activity*; "" when not known yet), for status. Activity is called from the socket's
	// goroutines and must not block.
	Version  string
	Activity func() string
	// Quit hands the TUI a request to end. Like Deliver, it may block. nil: quit is not
	// known, as in a TUI of an earlier version.
	Quit func(*QuitAsk)
}

// Listener is a TUI's socket.
type Listener struct {
	o    Options
	path string

	lnMu     sync.Mutex
	ln       *net.UnixListener
	dev, ino uint64
	closed   bool
	gaveUp   bool

	conns chan struct{}
	wg    sync.WaitGroup
	quit  chan struct{}
	once  sync.Once
	check chan struct{}

	mu    sync.Mutex
	opens []time.Time
	pend  *pending
	wake  chan struct{}

	quitting chan struct{} // holds one while a quit is handed over (hand)
	quitNext time.Time     // when the next quit is due, were they QuitEvery apart (by the holder of quitting)

	quitMu   sync.Mutex
	asking   *QuitAsk // the last quit: what comes while it is under way waits for it too
	leaving  bool     // an earlier one was claimed: the TUI ends
	activity string   // what the TUI said it was doing
	saidAt   time.Time
}

type pending struct {
	req   Request
	at    time.Time
	reply chan string
}

// Listen serves the TUI's socket in o.Dir (design-socket.md 1.2, design-name.md 2 章): for
// an unnamed TUI <pid>.sock, for a named one n-<key>.sock, whose lock o.Lock the caller
// holds. A socket left behind there is removed when it is a socket of the user's own (else
// Listen refuses). The socket is chmod 0600 right after it is made (the umask is not
// changed: other goroutines make files meanwhile; the folder is 0700). A connection of
// another uid is closed without an answer; MaxConns are answered at once, the others closed.
// Each connection asks once, MaxRequest at most, within ConnTimeout. A named TUI's socket
// checks that the file is still the one it made, every WatchEvery and on each request, and
// makes it again (EventRemade) or lets the name go (EventGaveUp).
//
// It refuses where the other end of a socket cannot be checked.
func Listen(o Options) (*Listener, error) {
	if !webctl.PeerCheckable() {
		return nil, i18n.Errorf(tNoPeerCheck)
	}
	if o.Info.PID <= 0 || o.Deliver == nil || (o.Info.Name != "" && !ValidLane(o.Info.Name)) {
		return nil, i18n.Errorf(tBadInfo)
	}
	name := pidSockName(o.Info.PID)
	if o.Info.Name != "" {
		if o.Lock == nil || o.Lock.Name() != o.Info.Name || !o.Lock.held() {
			return nil, i18n.Errorf(tNoLock)
		}
		name = nameSockName(o.Info.Name)
	}
	if err := checkDir(o.Dir); err != nil {
		return nil, err
	}
	path := filepath.Join(o.Dir, name)
	if len(path) > MaxSockPath {
		return nil, i18n.Errorf(tLongPath, path, MaxSockPath)
	}
	if err := webctl.RemoveStaleSocket(path); err != nil {
		return nil, err
	}
	l := &Listener{
		o: o, path: path,
		conns: make(chan struct{}, MaxConns),
		quit:  make(chan struct{}),
		check: make(chan struct{}, 1),
		wake:  make(chan struct{}, 1),

		quitting: make(chan struct{}, 1),
	}
	if err := l.listen(); err != nil {
		return nil, err
	}
	go l.send()
	if o.Info.Name != "" {
		l.wg.Go(l.watch)
	}
	return l, nil
}

// Path is the socket's path.
func (l *Listener) Path() string { return l.path }

// listen makes the socket at l.path and serves it (lnMu held, or before l is shared).
func (l *Listener) listen() error {
	ln, err := net.ListenUnix("unix", &net.UnixAddr{Name: l.path, Net: "unix"})
	if err != nil {
		return err
	}
	// The file is removed by Close only while it is still the one made here: another's
	// socket put in its place is not removed by closing this one.
	ln.SetUnlinkOnClose(false)
	if err := os.Chmod(l.path, 0o600); err != nil {
		ln.Close()
		_ = os.Remove(l.path)
		return err
	}
	fi, err := os.Lstat(l.path)
	st, ok := statOf(fi)
	if err != nil || !ok {
		ln.Close()
		return errors.Join(err, i18n.Errorf(tBadInfo))
	}
	l.ln, l.dev, l.ino = ln, st.dev, st.ino
	l.wg.Go(func() { l.serve(ln) })
	return nil
}

type fileID struct{ dev, ino uint64 }

func statOf(fi fs.FileInfo) (fileID, bool) {
	if fi == nil {
		return fileID{}, false
	}
	st, ok := fi.Sys().(*syscall.Stat_t)
	if !ok {
		return fileID{}, false
	}
	return fileID{dev: uint64(st.Dev), ino: uint64(st.Ino)}, true // (their types differ by OS)
}

// ours reports whether the file at l.path is the socket l made (lnMu held).
func (l *Listener) ours() bool {
	fi, err := os.Lstat(l.path)
	if err != nil || fi.Mode().Type() != fs.ModeSocket {
		return false
	}
	id, ok := statOf(fi)
	return ok && id.dev == l.dev && id.ino == l.ino
}

// Close stops answering and removes the socket (when it is still the one made here). It
// waits for the connections being answered, not for a Deliver that blocks.
func (l *Listener) Close() {
	l.once.Do(func() {
		close(l.quit)
		l.lnMu.Lock()
		l.closed = true
		if l.ln != nil {
			if l.ours() {
				_ = os.Remove(l.path)
			}
			_ = l.ln.Close()
		}
		l.lnMu.Unlock()
		l.wg.Wait()
	})
}

func (l *Listener) serve(ln *net.UnixListener) {
	for {
		c, err := ln.AcceptUnix()
		if err != nil {
			if errors.Is(err, net.ErrClosed) {
				return
			}
			select {
			case <-l.quit:
				return
			case <-time.After(10 * time.Millisecond): // (too many files open: try again soon)
			}
			continue
		}
		select {
		case l.conns <- struct{}{}:
		default:
			c.Close() // (MaxConns are being answered)
			continue
		}
		l.wg.Go(func() {
			defer func() { <-l.conns }()
			l.answer(c)
		})
	}
}

// info is what the TUI says of itself now.
func (l *Listener) info() Info {
	in := l.o.Info
	in.LastInputAt = in.StartedAt
	if l.o.LastInput != nil {
		if t := l.o.LastInput(); !t.IsZero() && t.After(in.StartedAt) {
			in.LastInputAt = t
		}
	}
	return in
}

// answer answers one request of c, when its other end is the same uid.
func (l *Listener) answer(c *net.UnixConn) {
	held := false // (answered closing: the process's end closes c)
	defer func() {
		if !held {
			c.Close()
		}
	}()
	if uid, err := webctl.PeerUID(c); err != nil || !peerOK(uid) {
		return
	}
	_ = c.SetDeadline(time.Now().Add(ConnTimeout))
	var req Request
	dec := json.NewDecoder(io.LimitReader(c, MaxRequest))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&req); err != nil || !req.known(time.Now()) || (req.Op == OpQuit && l.o.Quit == nil) {
		_, _ = c.Write(encode(Answer{Error: ErrBadRequest}))
		return
	}
	if l.o.Info.Name != "" {
		select { // (the watcher checks that the socket is still ours)
		case l.check <- struct{}{}:
		default:
		}
	}
	switch req.Op {
	case OpInfo:
		in := l.info()
		_, _ = c.Write(encode(Answer{Info: &in}))
		return
	case OpStatus:
		l.answerStatus(c)
		return
	case OpQuit:
		held = l.answerQuit(c, time.UnixMilli(req.Until))
		return
	}
	at := time.Now()
	if !l.o.Info.Accepts {
		_, _ = c.Write(encode(Answer{Error: ErrOff}))
		return
	}
	if !l.allow(at) {
		_, _ = c.Write(encode(Answer{Error: ErrTooMany}))
		return
	}
	reply := make(chan string, 1)
	l.enqueue(&pending{req: req, at: at, reply: reply})
	t := time.NewTimer(QueueWait)
	defer t.Stop()
	var ans Answer
	select {
	case s := <-reply:
		switch s {
		case StateOpened, StateHeld, StateQueued:
			ans.State = s
		default:
			ans.Error = ErrBadTarget
		}
	case <-t.C:
		ans.State = StateQueued
	case <-l.quit:
		ans.State = StateQueued
	}
	_, _ = c.Write(encode(ans))
}

// allow counts an open at now: false past MaxOpensPerMinute in the last minute.
func (l *Listener) allow(now time.Time) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	keep := l.opens[:0]
	for _, t := range l.opens {
		if now.Sub(t) < time.Minute {
			keep = append(keep, t)
		}
	}
	l.opens = keep
	if len(l.opens) >= MaxOpensPerMinute {
		return false
	}
	l.opens = append(l.opens, now)
	return true
}

// enqueue leaves p for the sender. Only one waits: a later one takes the place of an earlier
// one not yet handed to Deliver (the last place asked for is the one that arrives; the one
// replaced is answered queued, as it would be while Deliver blocks).
func (l *Listener) enqueue(p *pending) {
	l.mu.Lock()
	if old := l.pend; old != nil {
		old.reply <- StateQueued
	}
	l.pend = p
	l.mu.Unlock()
	select {
	case l.wake <- struct{}{}:
	default:
	}
}

// send hands the waiting open to Deliver, one at a time.
func (l *Listener) send() {
	for {
		select {
		case <-l.quit:
			return
		case <-l.wake:
		}
		l.mu.Lock()
		p := l.pend
		l.pend = nil
		l.mu.Unlock()
		if p != nil {
			l.o.Deliver(p.req, p.at, p.reply)
		}
	}
}

// watch checks a named TUI's socket every WatchEvery and when a request asks.
func (l *Listener) watch() {
	t := time.NewTicker(WatchEvery)
	defer t.Stop()
	for {
		select {
		case <-l.quit:
			return
		case <-t.C:
		case <-l.check:
		}
		if !l.verify() {
			return
		}
	}
}

// verify makes the socket again when the file is no longer the one made here (removed,
// replaced). false when it gave up (or was closed).
func (l *Listener) verify() bool {
	l.lnMu.Lock()
	if l.closed || l.gaveUp {
		l.lnMu.Unlock()
		return false
	}
	ok := l.ours()
	l.lnMu.Unlock()
	if ok {
		return true
	}
	for i := 0; i < RemakeTries; i++ {
		if i > 0 {
			select {
			case <-l.quit:
				return false
			case <-time.After(RemakeEvery):
			}
		}
		done, err := l.remake()
		if done {
			return false // (closed meanwhile)
		}
		if err == nil {
			l.event(EventRemade)
			return true
		}
		if errors.As(err, new(errNotOurs)) {
			break // what is there is not removed: no use trying again
		}
	}
	l.lnMu.Lock()
	if l.closed {
		l.lnMu.Unlock()
		return false
	}
	l.gaveUp = true
	if l.ln != nil {
		if l.ours() {
			_ = os.Remove(l.path)
		}
		_ = l.ln.Close()
	}
	l.lnMu.Unlock()
	l.o.Lock.Release()
	l.event(EventGaveUp)
	return false
}

// remake removes what is at the socket's path (the lock is held: the path is this TUI's)
// and listens there again. closed is true when the listener was closed meanwhile.
func (l *Listener) remake() (closed bool, err error) {
	l.lnMu.Lock()
	defer l.lnMu.Unlock()
	if l.closed {
		return true, nil
	}
	if l.ln != nil {
		_ = l.ln.Close()
		l.ln = nil
	}
	if err := checkDir(l.o.Dir); err != nil {
		return false, err
	}
	// Only a socket of the user's own is removed, like Listen's (Issue #299): anything
	// else (a file, a link, a folder, someone else's) is not made again over, and trying
	// again would not change that. Other errors (Lstat's, Remove's) are tried again.
	fi, err := os.Lstat(l.path)
	notOurs := err == nil && (fi.Mode().Type() != fs.ModeSocket || !webctl.OwnedByMe(fi))
	if err := webctl.RemoveStaleSocket(l.path); err != nil {
		if notOurs {
			return false, errNotOurs{err}
		}
		return false, err
	}
	return false, l.listen()
}

// errNotOurs is remake's error when what is at the socket's path is not a socket of the
// user's own: it is left as it is and the TUI gives up.
type errNotOurs struct{ error }

func (e errNotOurs) Unwrap() error { return e.error }

func (l *Listener) event(e Event) {
	if l.o.OnEvent != nil {
		l.o.OnEvent(e)
	}
}

// ---- asking a TUI ----

// dial connects to the socket at path within timeout and checks that its other end is the
// user; peer is the other end's pid (0 where it cannot be taken).
func dial(path string, timeout time.Duration) (c *net.UnixConn, peer int, err error) {
	d := net.Dialer{Timeout: timeout}
	conn, err := d.Dial("unix", path)
	if err != nil {
		return nil, 0, err
	}
	c = conn.(*net.UnixConn)
	if uid, err := webctl.PeerUID(c); err != nil || !peerOK(uid) {
		c.Close()
		return nil, 0, errors.Join(err, i18n.Errorf(tNoPeerCheck))
	}
	if webctl.PeerPIDCheckable() {
		pid, err := webctl.PeerPID(c)
		if err != nil || pid <= 0 {
			c.Close()
			return nil, 0, errors.Join(err, i18n.Errorf(tNoPeerCheck))
		}
		peer = pid
	}
	return c, peer, nil
}

// roundTrip sends req on c and reads one answer (MaxRequest at most, no unknown fields).
func roundTrip(c *net.UnixConn, req Request, deadline time.Time) (Answer, error) {
	_ = c.SetDeadline(deadline)
	if _, err := c.Write(encode(req)); err != nil {
		return Answer{}, err
	}
	var ans Answer
	dec := json.NewDecoder(io.LimitReader(c, MaxRequest))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&ans); err != nil {
		return Answer{}, err
	}
	return ans, nil
}

// askInfo asks the socket at path for its info, within timeout in all. peer is the other
// end's pid (0 where it cannot be taken).
func askInfo(path string, timeout time.Duration) (Info, int, error) {
	deadline := time.Now().Add(min(ConnTimeout, timeout))
	c, peer, err := dial(path, timeout)
	if err != nil {
		return Info{}, 0, err
	}
	defer c.Close()
	ans, err := roundTrip(c, Request{V: 1, Op: OpInfo}, deadline)
	if err != nil {
		return Info{}, 0, err
	}
	if ans.Info == nil || ans.State != "" || ans.Error != "" {
		return Info{}, 0, i18n.Errorf(tBadInfo)
	}
	return *ans.Info, peer, nil
}

// ownSocket reports whether path is a socket of the user's own (else it is not read).
func ownSocket(path string) bool {
	fi, err := os.Lstat(path)
	return err == nil && fi.Mode().Type() == fs.ModeSocket && webctl.OwnedByMe(fi)
}

// probe asks the socket at path (named base in the folder) for its info and checks it
// (validInfo, and the other end's pid is the info's): ok. When it is not ok, only
// Info.Store is to be read of r.
func probe(path, base, store string, timeout time.Duration) (r Running, ok bool, err error) {
	in, peer, err := askInfo(path, timeout)
	if err != nil {
		return Running{}, false, err
	}
	if !validInfo(in, base, store, time.Now()) || (peer > 0 && peer != in.PID) {
		return Running{Info: Info{Store: in.Store}}, false, nil
	}
	return Running{Path: path, Info: in}, true, nil
}

// List reads the TUIs whose sockets are in dir (Dir) and answer as TUIs of store
// (StoreMark), the last input first (design-socket.md 1.3). It reads MaxRead socket files
// at most (named ones too: they are listed, with their name) and keeps MaxLive that answer,
// asking ListParallel at once, within ListTimeout in all. An unnamed TUI's socket that
// refuses or is gone is removed only when its pid's process does not exist; a named one is
// never removed here (only the TUI holding its lock does). Files of other names, and those
// that are not a socket of the user's own, are not touched.
func List(dir, store string) ([]Running, error) {
	out, _, err := survey(dir, store)
	if len(out) > MaxLive {
		out = out[:MaxLive]
	}
	return out, err
}

// survey is List without MaxLive, and silent: the pids of the sockets whose process runs but
// did not answer as a TUI, or was not asked in time (silentLane for one with a lane; 0: there
// are more sockets than MaxRead). A TUI that answered as of another store is not one of them.
func survey(dir, store string) (out []Running, silent []int, err error) {
	if err := checkDir(dir); err != nil {
		return nil, nil, err
	}
	names, more, err := sockNames(dir)
	if err != nil {
		return nil, nil, err
	}
	if more {
		silent = append(silent, 0)
	}
	ctx, cancel := context.WithTimeout(context.Background(), ListTimeout)
	defer cancel()
	var (
		mu  sync.Mutex
		wg  sync.WaitGroup
		sem = make(chan struct{}, ListParallel)
	)
	for _, base := range names {
		select {
		case sem <- struct{}{}:
		case <-ctx.Done():
		}
		if ctx.Err() != nil { // (not asked: it may run)
			if pid := silentPID(dir, base); pid != 0 {
				mu.Lock()
				silent = append(silent, pid)
				mu.Unlock()
			}
			continue
		}
		wg.Go(func() {
			defer func() { <-sem }()
			r, ok, pid := listOne(ctx, dir, base, store)
			mu.Lock()
			defer mu.Unlock()
			if ok {
				out = append(out, r)
			} else if pid != 0 {
				silent = append(silent, pid)
			}
		})
	}
	wg.Wait()
	SortRecent(out)
	return out, silent, nil
}

// silentPID is the pid of the socket base in dir when its process runs and is the user's (a
// socket left behind may have the pid of someone else's since); silentLane when it is of a
// lane whose lock is held; 0 otherwise.
func silentPID(dir, base string) int {
	pid, key, ok := sockFile(base)
	if !ok || !ownSocket(filepath.Join(dir, base)) {
		return 0
	}
	if key != "" {
		if lockFileHeld(filepath.Join(dir, "n-"+key+".lock")) {
			return silentLane
		}
		return 0
	}
	if unix.Kill(pid, 0) != nil {
		return 0
	}
	return pid
}

// sockNames are the names of the socket files in dir (MaxRead at most; more: there are
// others).
func sockNames(dir string) (names []string, more bool, err error) {
	f, err := os.Open(dir)
	if err != nil {
		return nil, false, err
	}
	defer f.Close()
	for {
		ents, err := f.ReadDir(64)
		for _, e := range ents {
			if _, _, ok := sockFile(e.Name()); !ok {
				continue
			}
			if len(names) == MaxRead {
				return names, true, nil
			}
			names = append(names, e.Name())
		}
		if err != nil {
			return names, false, nil // (io.EOF: all read)
		}
	}
}

// listOne asks the socket base in dir, and removes an unnamed one left behind. silent is
// its pid when it did not answer as a TUI though its process runs (silentPID).
func listOne(ctx context.Context, dir, base, store string) (r Running, ok bool, silent int) {
	path := filepath.Join(dir, base)
	if !ownSocket(path) {
		return Running{}, false, 0
	}
	timeout := DialTimeout
	if dl, ok := ctx.Deadline(); ok {
		timeout = min(timeout, time.Until(dl))
	}
	if timeout <= 0 {
		return Running{}, false, silentPID(dir, base)
	}
	r, ok, err := probe(path, base, store, timeout)
	if err != nil {
		pid, key, _ := sockFile(base)
		if key == "" && (errors.Is(err, syscall.ECONNREFUSED) || errors.Is(err, syscall.ENOENT)) && !alive(pid) && ownSocket(path) {
			_ = os.Remove(path)
		}
		return Running{}, false, silentPID(dir, base)
	}
	if !ok && r.Info.Store == store {
		silent = silentPID(dir, base) // (a TUI of this store, whose answer is not one to use)
	}
	return r, ok, silent
}

// alive reports whether the process pid exists (kill(pid, 0) is not ESRCH).
func alive(pid int) bool {
	return !errors.Is(unix.Kill(pid, 0), unix.ESRCH)
}

// Send hands r (of List, chosen by Choose) the place to open in req (From and the values
// set by the caller). The other end must be the user, and r's pid where it can be taken.
func Send(r Running, req Request) Kind {
	c, peer, err := dial(r.Path, ConnTimeout)
	if err != nil {
		return KindNotRunning
	}
	defer c.Close()
	if peer > 0 && peer != r.Info.PID {
		return KindNotRunning
	}
	req.V, req.Op = 1, OpOpen
	ans, err := roundTrip(c, req, time.Now().Add(ConnTimeout))
	if err != nil || ans.Info != nil {
		return KindRefused
	}
	return kindOf(ans)
}

// SendNamed hands the TUI named name (of store) the place to open in req (design-name.md
// 3 章). Only n-<key>.sock is read: no other TUI is ever asked. It does not remove the
// named socket. When it does not answer: KindNotRunning if no TUI holds the name's lock,
// else (after NotAnsweringTries more tries) KindNotAnswering. When its answer is not the
// name's, the store's, or its pid the other end's: KindNotRunning with the Reason.
func SendNamed(dir, name, store string, req Request) (Outcome, error) {
	if !ValidLane(name) {
		return Outcome{}, i18n.Errorf(tBadName)
	}
	if err := checkDir(dir); err != nil {
		return Outcome{}, err
	}
	return sendNamedAt(dir, []string{filepath.Join(dir, nameSockName(name))}, name, store, req), nil
}

// sendNamedAt is SendNamed over the sockets at paths: asagao has one per name, but two that
// answer as the name are refused (KindAmbiguousLane) rather than one picked.
func sendNamedAt(dir string, paths []string, name, store string, req Request) Outcome {
	for try := 0; ; try++ {
		answered, reason, unreached := probeNamed(paths, name, store)
		if len(answered) == 0 {
			if !unreached {
				return Outcome{Kind: KindNotRunning, Reason: reason}
			}
			if !lockHeld(dir, name) {
				return Outcome{Kind: KindNotRunning, Reason: ReasonNotRunning}
			}
			if try >= NotAnsweringTries {
				return Outcome{Kind: KindNotAnswering}
			}
			time.Sleep(NotAnsweringEvery)
			continue
		}
		r, k := pickNamed(answered, name)
		if k != "" {
			return Outcome{Kind: k}
		}
		return Outcome{Kind: Send(r, req), TUI: &r}
	}
}

// probeNamed asks each socket at paths for its info. reason is why the last one that
// answered was not the name's; unreached is true when one did not answer at all.
func probeNamed(paths []string, name, store string) (answered []Running, reason string, unreached bool) {
	reason = ReasonNotRunning
	for _, path := range paths {
		if !ownSocket(path) {
			unreached = true
			continue
		}
		in, peer, err := askInfo(path, DialTimeout)
		if err != nil {
			unreached = true
			continue
		}
		switch {
		case in.Name != name:
			reason = ReasonLaneMismatch
		case in.Store != store:
			reason = ReasonOtherStore
		case !validInfo(in, filepath.Base(path), store, time.Now()) || (peer > 0 && peer != in.PID):
			reason = ReasonNotRunning
		default:
			answered = append(answered, Running{Path: path, Info: in})
		}
	}
	return answered, reason, unreached
}
