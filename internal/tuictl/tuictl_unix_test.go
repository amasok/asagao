//go:build unix

package tuictl

import (
	"encoding/json"
	"io"
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// The TUIs' sockets (Issue #297, design-socket.md, design-name.md).

const testStore = "0123456789abcdef"

// shortDir is a private folder with a short path (a socket's path is at most 104 bytes,
// and t.TempDir's on macOS is long), removed after the test.
func shortDir(t *testing.T) string {
	t.Helper()
	d, err := os.MkdirTemp("/tmp", "tc")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(d) })
	return d
}

func testInfo(name string) Info {
	start := time.Now().Add(-time.Minute).Truncate(time.Second)
	return Info{PID: os.Getpid(), PPID: os.Getppid(), Name: name, Accepts: true, Store: testStore,
		StartedAt: start, LastInputAt: start, Folder: "/tmp"}
}

// listen starts a TUI's socket in dir whose Deliver answers with state.
func listen(t *testing.T, dir string, in Info, lock *NameLock, state string) *Listener {
	t.Helper()
	l, err := Listen(Options{Dir: dir, Info: in, Lock: lock,
		Deliver: func(_ Request, _ time.Time, reply chan<- string) { reply <- state }})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(l.Close)
	return l
}

func openReq() Request { return Request{From: "cli", Task: "1203455468597469"} }

func TestListenMakesA0600SocketNamedByPid(t *testing.T) {
	dir := shortDir(t)
	l := listen(t, dir, testInfo(""), nil, StateOpened)
	if want := filepath.Join(dir, pidSockName(os.Getpid())); l.Path() != want {
		t.Fatalf("path %s, want %s", l.Path(), want)
	}
	fi, err := os.Lstat(l.Path())
	if err != nil || fi.Mode().Perm() != 0o600 {
		t.Fatalf("socket %v, %v", fi.Mode(), err)
	}
	l.Close()
	if _, err := os.Lstat(l.Path()); !os.IsNotExist(err) {
		t.Errorf("the socket stays after Close: %v", err)
	}
}

func TestDirIsPrivate(t *testing.T) {
	state := shortDir(t)
	t.Setenv("XDG_STATE_HOME", state)
	dir, err := Dir()
	if err != nil {
		t.Fatal(err)
	}
	fi, err := os.Lstat(dir)
	if err != nil || !fi.IsDir() || fi.Mode().Perm() != 0o700 || filepath.Base(dir) != SubdirName {
		t.Fatalf("Dir %s: %v %v", dir, fi.Mode(), err)
	}
	if err := os.Chmod(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if _, err := Dir(); err == nil {
		t.Error("a folder open to others is used")
	}
	if _, err := List(dir, testStore); err == nil {
		t.Error("List reads a folder open to others")
	}
	if err := os.Chmod(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	// a symbolic link in its place
	if err := os.Remove(dir); err != nil {
		t.Fatal(err)
	}
	other := shortDir(t)
	if err := os.Symlink(other, dir); err != nil {
		t.Fatal(err)
	}
	if _, err := Dir(); err == nil {
		t.Error("a symbolic link is used")
	}
	if _, err := List(dir, testStore); err == nil {
		t.Error("List reads through a symbolic link")
	}
}

func TestListAndSend(t *testing.T) {
	dir := shortDir(t)
	var got atomic.Value
	in := testInfo("")
	last := time.Now().Truncate(time.Second)
	l, err := Listen(Options{Dir: dir, Info: in, LastInput: func() time.Time { return last },
		Deliver: func(r Request, _ time.Time, reply chan<- string) { got.Store(r); reply <- StateHeld }})
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	list, err := List(dir, testStore)
	if err != nil || len(list) != 1 {
		t.Fatalf("List = %v, %v", list, err)
	}
	if !list[0].Info.LastInputAt.Equal(last) || list[0].Info.PID != os.Getpid() {
		t.Errorf("info %+v", list[0].Info)
	}
	if k := Send(list[0], openReq()); k != KindHeld {
		t.Errorf("Send = %q", k)
	}
	if r, _ := got.Load().(Request); r.Task != "1203455468597469" || r.From != "cli" || r.Op != OpOpen {
		t.Errorf("delivered %+v", r)
	}
	// another store's caller sees nothing
	if list, _ := List(dir, "ffffffffffffffff"); len(list) != 0 {
		t.Errorf("another store lists %v", list)
	}
}

func TestOffAndBadTarget(t *testing.T) {
	dir := shortDir(t)
	in := testInfo("")
	in.Accepts = false
	l := listen(t, dir, in, nil, StateOpened)
	r := Running{Path: l.Path(), Info: in}
	if k := Send(r, openReq()); k != KindOff {
		t.Errorf("off: %q", k)
	}
	l.Close()
	l = listen(t, dir, testInfo(""), nil, ErrBadTarget)
	if k := Send(Running{Path: l.Path(), Info: in}, openReq()); k != KindBadTarget {
		t.Errorf("bad target: %q", k)
	}
}

func TestQueuedWhenTheTUIDoesNotAnswer(t *testing.T) {
	old := QueueWait
	QueueWait = 100 * time.Millisecond
	defer func() { QueueWait = old }()
	dir := shortDir(t)
	block := make(chan struct{})
	defer close(block)
	l, err := Listen(Options{Dir: dir, Info: testInfo(""),
		Deliver: func(_ Request, _ time.Time, _ chan<- string) { <-block }})
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	if k := Send(Running{Path: l.Path(), Info: testInfo("")}, openReq()); k != KindQueued {
		t.Errorf("Send = %q, want queued", k)
	}
}

func TestTooManyOpens(t *testing.T) {
	dir := shortDir(t)
	l := listen(t, dir, testInfo(""), nil, StateOpened)
	r := Running{Path: l.Path(), Info: testInfo("")}
	for i := range MaxOpensPerMinute {
		if k := Send(r, openReq()); k != KindOpened {
			t.Fatalf("open %d: %q", i+1, k)
		}
	}
	if k := Send(r, openReq()); k != KindTooMany {
		t.Errorf("open %d: %q, want too many", MaxOpensPerMinute+1, k)
	}
	// info is not counted
	if _, _, err := askInfo(l.Path(), time.Second); err != nil {
		t.Errorf("info after too many: %v", err)
	}
}

// raw sends b over the socket at path and returns the answer line.
func raw(t *testing.T, path string, b []byte) string {
	t.Helper()
	c, err := net.Dial("unix", path)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	_ = c.SetDeadline(time.Now().Add(3 * time.Second))
	_, _ = c.Write(b)
	if uc, ok := c.(*net.UnixConn); ok {
		_ = uc.CloseWrite()
	}
	out, _ := io.ReadAll(c)
	return strings.TrimSpace(string(out))
}

func TestBadRequests(t *testing.T) {
	dir := shortDir(t)
	l := listen(t, dir, testInfo(""), nil, StateOpened)
	big := `{"v":1,"op":"open","from":"cli","task":"` + strings.Repeat("1", MaxRequest) + `"}`
	for name, b := range map[string]string{
		"unknown field": `{"v":1,"op":"info","x":1}`,
		"v 2":           `{"v":2,"op":"info"}`,
		"unknown op":    `{"v":1,"op":"quit"}`,
		"not JSON":      `hello`,
		"over 4 KiB":    big,
	} {
		if got := raw(t, l.Path(), []byte(b)); got != `{"error":"bad request"}` {
			t.Errorf("%s: %s", name, got)
		}
	}
}

func TestAnotherUIDIsNotAnswered(t *testing.T) {
	old := peerOK
	peerOK = func(int) bool { return false }
	t.Cleanup(func() { peerOK = old }) // (after the listener's Close: cleanups run last first)
	dir := shortDir(t)
	l := listen(t, dir, testInfo(""), nil, StateOpened)
	if got := raw(t, l.Path(), []byte(`{"v":1,"op":"info"}`)); got != "" {
		t.Errorf("answered %q", got)
	}
	if _, _, err := askInfo(l.Path(), time.Second); err == nil {
		t.Error("the client takes another uid's socket")
	}
}

// fake serves a socket at path that answers every request with ans (a socket of someone
// else's making). It returns the path.
func fake(t *testing.T, path string, ans any) string {
	t.Helper()
	ln, err := net.Listen("unix", path)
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
				var r Request
				_ = json.NewDecoder(io.LimitReader(c, MaxRequest)).Decode(&r)
				_ = json.NewEncoder(c).Encode(ans)
			}()
		}
	}()
	return path
}

func TestListRemovesOnlyDeadUnnamedSockets(t *testing.T) {
	dir := shortDir(t)
	// a socket of a pid with no process, nobody listening: removed
	dead := filepath.Join(dir, "999999999.sock")
	ln, err := net.Listen("unix", dead)
	if err != nil {
		t.Fatal(err)
	}
	ln.(*net.UnixListener).SetUnlinkOnClose(false)
	ln.Close()
	// one of a living pid (this process), nobody listening: kept
	alive := filepath.Join(dir, pidSockName(os.Getppid()))
	ln, err = net.Listen("unix", alive)
	if err != nil {
		t.Fatal(err)
	}
	ln.(*net.UnixListener).SetUnlinkOnClose(false)
	ln.Close()
	// a named one, nobody listening: kept
	named := filepath.Join(dir, nameSockName("prj"))
	ln, err = net.Listen("unix", named)
	if err != nil {
		t.Fatal(err)
	}
	ln.(*net.UnixListener).SetUnlinkOnClose(false)
	ln.Close()
	// files that are not sockets, or of other names: not touched
	notSock := filepath.Join(dir, "888888888.sock")
	other := filepath.Join(dir, "web.sock")
	for _, p := range []string{notSock, other} {
		if err := os.WriteFile(p, nil, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if list, err := List(dir, testStore); err != nil || len(list) != 0 {
		t.Fatalf("List = %v, %v", list, err)
	}
	if _, err := os.Lstat(dead); !os.IsNotExist(err) {
		t.Errorf("the dead socket stays: %v", err)
	}
	for _, p := range []string{alive, named, notSock, other} {
		if _, err := os.Lstat(p); err != nil {
			t.Errorf("%s removed: %v", filepath.Base(p), err)
		}
	}
}

func TestListSkipsBadAnswers(t *testing.T) {
	dir := shortDir(t)
	good := testInfo("")
	future := good
	future.LastInputAt = time.Now().Add(time.Hour)
	// a socket answering as another pid than its file's, and one from the future
	fake(t, filepath.Join(dir, pidSockName(os.Getpid())), Answer{Info: &future})
	wrongPID := good
	wrongPID.PID = os.Getpid() + 1
	fake(t, filepath.Join(dir, pidSockName(os.Getppid())), Answer{Info: &wrongPID})
	if list, _ := List(dir, testStore); len(list) != 0 {
		t.Errorf("bad answers listed: %+v", list)
	}
}

func TestStaleSocketAtListenIsReplacedButNotAFile(t *testing.T) {
	dir := shortDir(t)
	path := filepath.Join(dir, pidSockName(os.Getpid()))
	if err := os.WriteFile(path, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := Listen(Options{Dir: dir, Info: testInfo(""), Deliver: func(Request, time.Time, chan<- string) {}}); err == nil {
		t.Fatal("Listen removed a file that is not a socket")
	}
	os.Remove(path)
	ln, err := net.Listen("unix", path)
	if err != nil {
		t.Fatal(err)
	}
	ln.(*net.UnixListener).SetUnlinkOnClose(false)
	ln.Close()
	listen(t, dir, testInfo(""), nil, StateOpened)
}

// ---- names ----

func TestNameLock(t *testing.T) {
	dir := shortDir(t)
	l, holder, err := TryLockName(dir, "prj")
	if err != nil || l == nil || holder != 0 {
		t.Fatalf("TryLockName = %v %d %v", l, holder, err)
	}
	fi, err := os.Lstat(filepath.Join(dir, nameLockName("prj")))
	if err != nil || fi.Mode().Perm() != 0o600 {
		t.Errorf("lock file %v %v", fi.Mode(), err)
	}
	if !lockHeld(dir, "prj") {
		t.Error("the held lock is not seen")
	}
	// not answering yet: no pid
	if l2, holder, err := TryLockName(dir, "prj"); err != nil || l2 != nil || holder != 0 {
		t.Errorf("second TryLockName = %v %d %v", l2, holder, err)
	}
	listen(t, dir, testInfo("prj"), l, StateOpened)
	if l2, holder, err := TryLockName(dir, "prj"); err != nil || l2 != nil || holder != os.Getpid() {
		t.Errorf("TryLockName with the TUI answering = %v %d %v", l2, holder, err)
	}
	// another case is another name
	if l3, _, err := TryLockName(dir, "Prj"); err != nil || l3 == nil {
		t.Errorf("Prj: %v %v", l3, err)
	} else {
		l3.Release()
	}
	l.Release()
	if lockHeld(dir, "prj") {
		t.Error("a released lock is seen held")
	}
	if _, _, err := TryLockName(dir, "a/b"); err == nil {
		t.Error("a bad name is locked")
	}
}

func TestLockFileLinkIsRefused(t *testing.T) {
	dir := shortDir(t)
	target := filepath.Join(shortDir(t), "x")
	if err := os.Symlink(target, filepath.Join(dir, nameLockName("prj"))); err != nil {
		t.Fatal(err)
	}
	if _, _, err := TryLockName(dir, "prj"); err == nil {
		t.Error("a link as the lock is followed")
	}
	if _, err := os.Lstat(target); !os.IsNotExist(err) {
		t.Error("the link's target was made")
	}
}

func TestListenNamedNeedsTheLock(t *testing.T) {
	dir := shortDir(t)
	if _, err := Listen(Options{Dir: dir, Info: testInfo("prj"), Deliver: func(Request, time.Time, chan<- string) {}}); err == nil {
		t.Error("a named TUI listens without its lock")
	}
}

func TestSendNamed(t *testing.T) {
	dir := shortDir(t)
	// nothing runs: not_running
	if o, err := SendNamed(dir, "prj", testStore, openReq()); err != nil || o.Kind != KindNotRunning {
		t.Fatalf("nothing: %+v %v", o, err)
	}
	// an unnamed TUI runs: it is not asked
	unnamed := listen(t, dir, testInfo(""), nil, StateOpened)
	if o, _ := SendNamed(dir, "prj", testStore, openReq()); o.Kind != KindNotRunning {
		t.Errorf("an unnamed TUI answers for prj: %+v", o)
	}
	unnamed.Close()
	lock, _, err := TryLockName(dir, "prj")
	if err != nil || lock == nil {
		t.Fatal(err)
	}
	defer lock.Release()
	// the lock held, no socket: not_answering
	old := NotAnsweringEvery
	NotAnsweringEvery = 10 * time.Millisecond
	defer func() { NotAnsweringEvery = old }()
	if o, _ := SendNamed(dir, "prj", testStore, openReq()); o.Kind != KindNotAnswering {
		t.Errorf("held, not answering: %+v", o)
	}
	l := listen(t, dir, testInfo("prj"), lock, StateOpened)
	o, err := SendNamed(dir, "prj", testStore, openReq())
	if err != nil || o.Kind != KindOpened || o.TUI == nil || o.TUI.Info.Name != "prj" {
		t.Errorf("named: %+v %v", o, err)
	}
	if o, _ := SendNamed(dir, "Prj", testStore, openReq()); o.Kind != KindNotRunning {
		t.Errorf("Prj reaches prj: %+v", o)
	}
	if o, _ := SendNamed(dir, "prj", "ffffffffffffffff", openReq()); o.Kind != KindNotRunning || o.Reason != ReasonOtherStore {
		t.Errorf("another store: %+v", o)
	}
	// open does not remove the named socket
	if _, err := os.Lstat(l.Path()); err != nil {
		t.Errorf("the named socket is gone: %v", err)
	}
	// an unnamed open does not choose a named TUI
	list, _ := List(dir, testStore)
	if len(list) != 1 || list[0].Info.Name != "prj" {
		t.Fatalf("List = %+v", list)
	}
	if _, _, k := Choose(list, "/tmp", 0); k != KindNotRunning {
		t.Errorf("Choose took the named TUI: %q", k)
	}
	if r, by, k := Choose(list, "/tmp", os.Getppid()); k != "" || by != ChosenByTo || r.Info.Name != "prj" {
		t.Errorf("--to the parent: %+v %s %q", r, by, k)
	}
}

func TestSendNamedSocketOfAnotherName(t *testing.T) {
	dir := shortDir(t)
	other := testInfo("other")
	fake(t, filepath.Join(dir, nameSockName("prj")), Answer{Info: &other})
	if o, _ := SendNamed(dir, "prj", testStore, openReq()); o.Kind != KindNotRunning || o.Reason != ReasonLaneMismatch {
		t.Errorf("another name: %+v", o)
	}
}

func TestSendNamedTwoAnswerAsTheName(t *testing.T) {
	d1, d2 := shortDir(t), shortDir(t)
	in := testInfo("prj")
	p1 := fake(t, filepath.Join(d1, nameSockName("prj")), Answer{Info: &in})
	p2 := fake(t, filepath.Join(d2, nameSockName("prj")), Answer{Info: &in})
	if o := sendNamedAt(d1, []string{p1, p2}, "prj", testStore, openReq()); o.Kind != KindAmbiguousLane {
		t.Errorf("two answer: %+v", o)
	}
}

func TestNamedSocketIsRemadeWhenReplaced(t *testing.T) {
	oldW := WatchEvery
	WatchEvery = 20 * time.Millisecond
	defer func() { WatchEvery = oldW }()
	dir := shortDir(t)
	lock, _, _ := TryLockName(dir, "prj")
	defer lock.Release()
	events := make(chan Event, 4)
	l, err := Listen(Options{Dir: dir, Info: testInfo("prj"), Lock: lock,
		Deliver: func(_ Request, _ time.Time, reply chan<- string) { reply <- StateOpened },
		OnEvent: func(e Event) { events <- e }})
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	// another program puts its own socket in its place
	if err := os.Remove(l.Path()); err != nil {
		t.Fatal(err)
	}
	in := testInfo("prj")
	fake(t, l.Path(), Answer{Info: &in})
	select {
	case e := <-events:
		if e != EventRemade {
			t.Fatalf("event %v", e)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("not remade")
	}
	if o, _ := SendNamed(dir, "prj", testStore, openReq()); o.Kind != KindOpened {
		t.Errorf("after remaking: %+v", o)
	}
}
