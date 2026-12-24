//go:build unix

package tuictl

import (
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"golang.org/x/sys/unix"

	"github.com/amasok/asagao/internal/testsupport/poll"
)

// Attacks on the TUIs' sockets (Issue #297 段 1, design-socket.md and design-name.md).

// setVar sets *p to v until the test ends.
func setVar[T any](t *testing.T, p *T, v T) {
	t.Helper()
	old := *p
	*p = v
	t.Cleanup(func() { *p = old })
}

// fakeRaw serves a socket at path (of someone else's making) that answers every connection
// with the bytes made by body, and counts the connections and the requests read. It
// returns the path.
func fakeRaw(t *testing.T, path string, body func() []byte, conns, opens *atomic.Int32) string {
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
			if conns != nil {
				conns.Add(1)
			}
			go func() {
				defer c.Close()
				_ = c.SetDeadline(time.Now().Add(2 * time.Second))
				buf := make([]byte, MaxRequest)
				n, _ := c.Read(buf)
				if opens != nil && strings.Contains(string(buf[:n]), `"open"`) {
					opens.Add(1)
				}
				_, _ = c.Write(body())
			}()
		}
	}()
	return path
}

func infoBody(in Info) func() []byte {
	return func() []byte { return encode(Answer{Info: &in}) }
}

// ---- the folder ----

func TestAttackFolderNotPrivateIsNotUsed(t *testing.T) {
	good := shortDir(t)
	l := listen(t, good, testInfo(""), nil, StateOpened)
	_ = l
	lock, _, err := TryLockName(good, "prj")
	if err != nil || lock == nil {
		t.Fatal(err)
	}
	defer lock.Release()

	bad := map[string]func(t *testing.T) string{
		"0755": func(t *testing.T) string {
			d := shortDir(t)
			if err := os.Chmod(d, 0o755); err != nil {
				t.Fatal(err)
			}
			return d
		},
		"0770": func(t *testing.T) string {
			d := shortDir(t)
			if err := os.Chmod(d, 0o770); err != nil {
				t.Fatal(err)
			}
			return d
		},
		"0701": func(t *testing.T) string {
			d := shortDir(t)
			if err := os.Chmod(d, 0o701); err != nil {
				t.Fatal(err)
			}
			return d
		},
		"link": func(t *testing.T) string {
			link := filepath.Join(shortDir(t), "tui")
			if err := os.Symlink(good, link); err != nil {
				t.Fatal(err)
			}
			return link
		},
		"file": func(t *testing.T) string {
			f := filepath.Join(shortDir(t), "tui")
			if err := os.WriteFile(f, nil, 0o600); err != nil {
				t.Fatal(err)
			}
			return f
		},
		"missing": func(t *testing.T) string { return filepath.Join(shortDir(t), "none") },
	}
	for name, mk := range bad {
		dir := mk(t)
		if _, err := Listen(Options{Dir: dir, Info: testInfo(""), Deliver: func(Request, time.Time, chan<- string) {}}); err == nil {
			t.Errorf("%s: Listen used it", name)
		}
		if _, err := List(dir, testStore); err == nil {
			t.Errorf("%s: List read it", name)
		}
		if _, err := SendNamed(dir, "prj", testStore, openReq()); err == nil {
			t.Errorf("%s: SendNamed used it", name)
		}
		if l, _, err := TryLockName(dir, "prj"); err == nil {
			if l != nil {
				l.Release()
			}
			t.Errorf("%s: TryLockName used it", name)
		}
		if name == "link" {
			// nothing was made in the folder the link leads to
			ents, _ := os.ReadDir(good)
			for _, e := range ents {
				if e.Name() != pidSockName(os.Getpid()) && e.Name() != nameLockName("prj") {
					t.Errorf("link: %s was made through it", e.Name())
				}
			}
		}
	}
}

func TestAttackRemakeNeedsTheFolderStillPrivate(t *testing.T) {
	// (see TestAttackNamedGivesUp: a folder opened up makes the remaking fail)
	dir := shortDir(t)
	l := listen(t, dir, testInfo(""), nil, StateOpened)
	if err := os.Chmod(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	// the open folder is refused at the next use, whatever was checked before
	if _, err := List(dir, testStore); err == nil {
		t.Error("List reads the folder opened up after Listen")
	}
	_ = l
	_ = os.Chmod(dir, 0o700)
}

// ---- sizes and connections ----

// padded is the request {"v":1,"op":"info","from":"xxx"} of exactly n bytes.
func padded(n int) []byte {
	head, tail := `{"v":1,"op":"info","from":"`, `"}`
	return []byte(head + strings.Repeat("x", n-len(head)-len(tail)) + tail)
}

func TestAttackRequestSizeBoundary(t *testing.T) {
	dir := shortDir(t)
	l := listen(t, dir, testInfo(""), nil, StateOpened)
	for n, ok := range map[int]bool{MaxRequest - 1: true, MaxRequest: true, MaxRequest + 1: false, MaxRequest * 4: false} {
		got := raw(t, l.Path(), padded(n))
		if ok && !strings.HasPrefix(got, `{"info":`) {
			t.Errorf("%d bytes: %s", n, got)
		}
		if !ok && got != `{"error":"bad request"}` {
			t.Errorf("%d bytes: %s", n, got)
		}
	}
}

func TestAttackOneRequestPerConnection(t *testing.T) {
	dir := shortDir(t)
	l := listen(t, dir, testInfo(""), nil, StateOpened)
	got := raw(t, l.Path(), []byte(`{"v":1,"op":"info"}`+"\n"+`{"v":1,"op":"info"}`+"\n"))
	if n := strings.Count(got, "\n") + 1; n != 1 {
		t.Errorf("%d answers: %s", n, got)
	}
	// a second open on the same connection is not delivered
	var delivered atomic.Int32
	l2, err := Listen(Options{Dir: shortDir(t), Info: testInfo(""),
		Deliver: func(_ Request, _ time.Time, reply chan<- string) { delivered.Add(1); reply <- StateOpened }})
	if err != nil {
		t.Fatal(err)
	}
	defer l2.Close()
	one := `{"v":1,"op":"open","from":"cli","task":"1"}` + "\n"
	got = raw(t, l2.Path(), []byte(one+one))
	if strings.Count(got, "\n") != 0 {
		t.Errorf("two answers: %s", got)
	}
	handMark(t, l2)
	if n := delivered.Load(); n != 1+1 {
		t.Errorf("delivered %d with the mark, want 2", n)
	}
}

// handMark hands l's TUI an open of the test's own, the way the others go once they are taken
// (one at a time, in their order), and waits until it has it: what was handed over before
// came before it.
func handMark(t *testing.T, l *Listener) {
	t.Helper()
	l.mu.Lock()
	waits := l.pend
	l.mu.Unlock()
	if waits != nil {
		t.Errorf("an open still waits to be handed over: %+v", waits.req)
	}
	reply := make(chan string, 1)
	l.enqueue(&pending{req: Request{V: 1, Op: OpOpen, From: "cli", Task: "mark"}, at: time.Now(), reply: reply})
	select {
	case <-reply:
	case <-time.After(20 * time.Second):
		t.Fatal("the mark was not handed over")
	}
}

func TestAttackFifthConnectionIsClosed(t *testing.T) {
	setVar(t, &ConnTimeout, time.Minute) // (no place is freed by it)
	dir := shortDir(t)
	l := listen(t, dir, testInfo(""), nil, StateOpened)
	var idle []net.Conn
	for range MaxConns {
		c, err := net.Dial("unix", l.Path())
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { c.Close() })
		idle = append(idle, c)
	}
	poll.Until(t, "all are accepted, each holding a place", func() bool { return len(l.conns) == MaxConns })
	fifth, err := net.Dial("unix", l.Path())
	if err != nil {
		t.Fatal(err)
	}
	defer fifth.Close()
	_, _ = fifth.Write([]byte(`{"v":1,"op":"info"}`))
	_ = fifth.SetReadDeadline(time.Now().Add(20 * time.Second))
	if got, err := io.ReadAll(fifth); len(got) != 0 || errors.Is(err, os.ErrDeadlineExceeded) {
		t.Errorf("the 5th connection was not closed at once: %q %v", got, err)
	}
	// once one is let go, a new one is answered
	idle[0].Close()
	poll.Until(t, "its place is free", func() bool { return len(l.conns) < MaxConns })
	if got := raw(t, l.Path(), []byte(`{"v":1,"op":"info"}`)); !strings.HasPrefix(got, `{"info":`) {
		t.Errorf("after a place was freed: %q", got)
	}
}

func TestAttackSlowRequestTimesOut(t *testing.T) {
	setVar(t, &ConnTimeout, 200*time.Millisecond)
	dir := shortDir(t)
	l := listen(t, dir, testInfo(""), nil, StateOpened)
	c, err := net.Dial("unix", l.Path())
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	_, _ = c.Write([]byte(`{"v":1,"op":"in`)) // never finished
	_ = c.SetReadDeadline(time.Now().Add(20 * time.Second))
	if _, err := io.ReadAll(c); errors.Is(err, os.ErrDeadlineExceeded) {
		t.Error("a half request holds the connection")
	}
}

// ---- stale sockets and limits ----

func mkDeadSock(t *testing.T, path string) {
	t.Helper()
	ln, err := net.Listen("unix", path)
	if err != nil {
		t.Fatal(err)
	}
	ln.(*net.UnixListener).SetUnlinkOnClose(false)
	ln.Close()
}

func countSocks(dir string) int {
	n := 0
	ents, _ := os.ReadDir(dir)
	for _, e := range ents {
		if e.Type()&os.ModeSocket != 0 {
			n++
		}
	}
	return n
}

func TestAttackListReadsAtMost128Files(t *testing.T) {
	dir := shortDir(t)
	const total = MaxRead + 2
	for i := range total {
		mkDeadSock(t, filepath.Join(dir, pidSockName(900000000+i)))
	}
	// files of other names do not take a place in the 128
	for i := range 200 {
		if err := os.WriteFile(filepath.Join(dir, fmt.Sprintf("junk%d", i)), nil, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	setVar(t, &ListTimeout, 20*time.Second)
	if _, err := List(dir, testStore); err != nil {
		t.Fatal(err)
	}
	// the dead ones that were read are removed: 130 - 128 stay
	if n := countSocks(dir); n != total-MaxRead {
		t.Errorf("%d sockets left, want %d (only %d are read)", n, total-MaxRead, MaxRead)
	}
}

func TestAttackListKeeps32Live(t *testing.T) {
	dir := shortDir(t)
	for i := range MaxLive + 8 {
		name := fmt.Sprintf("tui%d", i)
		in := testInfo(name)
		in.LastInputAt = in.StartedAt.Add(time.Duration(i) * time.Second)
		fakeRaw(t, filepath.Join(dir, nameSockName(name)), infoBody(in), nil, nil)
	}
	list, err := List(dir, testStore)
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != MaxLive {
		t.Fatalf("%d listed, want %d", len(list), MaxLive)
	}
	for i := 1; i < len(list); i++ {
		if list[i].Info.LastInputAt.After(list[i-1].Info.LastInputAt) {
			t.Fatalf("not the last input first at %d", i)
		}
	}
}

func TestAttackListKeepsLiveSocketsOfLivePids(t *testing.T) {
	// a TUI of this pid that answers is not removed, nor a named socket that refuses
	dir := shortDir(t)
	l := listen(t, dir, testInfo(""), nil, StateOpened)
	mkDeadSock(t, filepath.Join(dir, nameSockName("gone")))
	if list, _ := List(dir, testStore); len(list) != 1 {
		t.Errorf("listed %d", len(list))
	}
	if _, err := os.Lstat(l.Path()); err != nil {
		t.Errorf("a live socket was removed: %v", err)
	}
	if _, err := os.Lstat(filepath.Join(dir, nameSockName("gone"))); err != nil {
		t.Errorf("a named socket was removed by List: %v", err)
	}
}

func TestAttackListDoesNotRemoveALinkOrSomeoneElsesLook(t *testing.T) {
	dir := shortDir(t)
	other := shortDir(t)
	target := filepath.Join(other, "t.sock")
	mkDeadSock(t, target)
	link := filepath.Join(dir, pidSockName(900000001))
	if err := os.Symlink(target, link); err != nil {
		t.Fatal(err)
	}
	if _, err := List(dir, testStore); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Lstat(link); err != nil {
		t.Errorf("the link was removed: %v", err)
	}
	if _, err := os.Lstat(target); err != nil {
		t.Errorf("the target was removed: %v", err)
	}
}

// ---- answers ----

func TestAttackListChecksAnswers(t *testing.T) {
	now := time.Now()
	mod := func(f func(in *Info)) Info {
		in := testInfo("n1")
		f(&in)
		return in
	}
	cases := map[string]Info{
		"control folder":     mod(func(in *Info) { in.Folder = "/tmp/\x1b[31mred" }),
		"newline folder":     mod(func(in *Info) { in.Folder = "/tmp/a\nb" }),
		"nul folder":         mod(func(in *Info) { in.Folder = "/tmp/a\x00b" }),
		"relative folder":    mod(func(in *Info) { in.Folder = "tmp" }),
		"empty folder":       mod(func(in *Info) { in.Folder = "" }),
		"long folder":        mod(func(in *Info) { in.Folder = "/" + strings.Repeat("a", MaxFolder) }),
		"bad name":           mod(func(in *Info) { in.Name = "a b" }),
		"another name":       mod(func(in *Info) { in.Name = "n2" }),
		"empty name":         mod(func(in *Info) { in.Name = "" }),
		"future start":       mod(func(in *Info) { in.StartedAt = now.Add(2 * time.Minute) }),
		"future input":       mod(func(in *Info) { in.LastInputAt = now.Add(2 * time.Minute) }),
		"zero start":         mod(func(in *Info) { in.StartedAt = time.Time{} }),
		"zero input":         mod(func(in *Info) { in.LastInputAt = time.Time{} }),
		"pid is not the end": mod(func(in *Info) { in.PID = os.Getpid() + 1 }),
		"zero pid":           mod(func(in *Info) { in.PID = 0 }),
		"zero ppid":          mod(func(in *Info) { in.PPID = 0 }),
		"other store":        mod(func(in *Info) { in.Store = "ffffffffffffffff" }),
	}
	for name, in := range cases {
		dir := shortDir(t)
		fakeRaw(t, filepath.Join(dir, nameSockName("n1")), infoBody(in), nil, nil)
		if list, _ := List(dir, testStore); len(list) != 0 {
			t.Errorf("%s: listed %+v", name, list[0].Info)
		}
	}
	// the controls: a good answer, and a time a little ahead, are taken
	for name, in := range map[string]Info{
		"good":          testInfo("n1"),
		"input +30s":    mod(func(in *Info) { in.LastInputAt = time.Now().Add(30 * time.Second) }),
		"folder 1024":   mod(func(in *Info) { in.Folder = "/" + strings.Repeat("a", MaxFolder-1) }),
		"folder spaces": mod(func(in *Info) { in.Folder = "/tmp/a b/日本語" }),
	} {
		dir := shortDir(t)
		fakeRaw(t, filepath.Join(dir, nameSockName("n1")), infoBody(in), nil, nil)
		if list, _ := List(dir, testStore); len(list) != 1 {
			t.Errorf("%s: not listed", name)
		}
	}
}

func TestAttackListChecksTheAnswerShape(t *testing.T) {
	good, _ := json2(Answer{Info: ptr(testInfo("n1"))})
	cases := map[string][]byte{
		"unknown field":      []byte(strings.Replace(good, `{"info":`, `{"x":1,"info":`, 1) + "\n"),
		"unknown in info":    []byte(strings.Replace(good, `"pid":`, `"zz":1,"pid":`, 1) + "\n"),
		"with a state":       []byte(strings.Replace(good, `{"info":`, `{"state":"opened","info":`, 1) + "\n"),
		"with an error":      []byte(strings.Replace(good, `{"info":`, `{"error":"x","info":`, 1) + "\n"),
		"no info":            []byte(`{}` + "\n"),
		"not JSON":           []byte("hello\n"),
		"empty":              nil,
		"over 4 KiB":         []byte(strings.Repeat(" ", MaxRequest) + good + "\n"),
		"one byte over 4KiB": []byte(strings.Repeat(" ", MaxRequest-len(good)+1) + good),
	}
	for name, b := range cases {
		dir := shortDir(t)
		fakeRaw(t, filepath.Join(dir, nameSockName("n1")), func() []byte { return b }, nil, nil)
		if list, _ := List(dir, testStore); len(list) != 0 {
			t.Errorf("%s: listed", name)
		}
	}
	// the answer's exact size is taken
	dir := shortDir(t)
	b := []byte(strings.Repeat(" ", MaxRequest-len(good)) + good)
	fakeRaw(t, filepath.Join(dir, nameSockName("n1")), func() []byte { return b }, nil, nil)
	if list, _ := List(dir, testStore); len(list) != 1 {
		t.Errorf("an answer of %d bytes is refused", len(b))
	}
}

func json2(a Answer) (string, error) { return strings.TrimSpace(string(encode(a))), nil }
func ptr[T any](v T) *T              { return &v }

func TestAttackUnnamedSocketCannotAnswerAsNamed(t *testing.T) {
	// <pid>.sock that says it has a name, n-<key>.sock that says no name or another key
	dir := shortDir(t)
	named := testInfo("prj")
	fakeRaw(t, filepath.Join(dir, pidSockName(os.Getpid())), infoBody(named), nil, nil)
	unnamed := testInfo("")
	fakeRaw(t, filepath.Join(dir, nameSockName("prj")), infoBody(unnamed), nil, nil)
	if list, _ := List(dir, testStore); len(list) != 0 {
		t.Errorf("listed %+v", list)
	}
}

// ---- names ----

func TestAttackBadNames(t *testing.T) {
	dir := shortDir(t)
	for _, n := range []string{"", " ", "a b", "a/b", "../x", "a\x00", "a\n", "a\t", "\x1b[0m", "é", "日本", "a:b",
		strings.Repeat("a", MaxName+1), strings.Repeat("a", 65)} {
		if ValidLane(n) {
			t.Errorf("ValidLane(%q)", n)
		}
		if _, err := SendNamed(dir, n, testStore, openReq()); err == nil {
			t.Errorf("SendNamed(%q)", n)
		}
		if l, _, err := TryLockName(dir, n); err == nil {
			if l != nil {
				l.Release()
			}
			t.Errorf("TryLockName(%q)", n)
		}
		if n == "" {
			continue
		}
		if _, err := Listen(Options{Dir: dir, Info: testInfo(n), Lock: &NameLock{name: n},
			Deliver: func(Request, time.Time, chan<- string) {}}); err == nil {
			t.Errorf("Listen(%q)", n)
		}
	}
	if ents, _ := os.ReadDir(dir); len(ents) != 0 {
		t.Errorf("files were made for bad names: %v", ents)
	}
	if !ValidLane(strings.Repeat("a", MaxName)) || !ValidLane("A_b-c.9") {
		t.Error("a good name refused")
	}
	if NameKey("Prj") == NameKey("prj") {
		t.Error("case folded in the key")
	}
}

func TestAttackSendNamedHandsNothingToWrongSockets(t *testing.T) {
	good := testInfo("prj")
	otherStore := good
	otherStore.Store = "ffffffffffffffff"
	otherPID := good
	otherPID.PID = os.Getpid() + 1
	otherName := testInfo("PRJ")
	cases := map[string]struct {
		in     Info
		reason string
	}{
		"other name":  {otherName, ReasonLaneMismatch},
		"other store": {otherStore, ReasonOtherStore},
		"other pid":   {otherPID, ReasonNotRunning},
	}
	for name, c := range cases {
		dir := shortDir(t)
		var conns, opens atomic.Int32
		fakeRaw(t, filepath.Join(dir, nameSockName("prj")), infoBody(c.in), &conns, &opens)
		o, err := SendNamed(dir, "prj", testStore, openReq())
		if err != nil {
			t.Fatal(err)
		}
		if o.Kind != KindNotRunning || o.Reason != c.reason {
			t.Errorf("%s: %+v, want not_running/%s", name, o, c.reason)
		}
		if opens.Load() != 0 {
			t.Errorf("%s: an open was sent to it", name)
		}
	}
}

func TestAttackSendNamedReadsNoOtherSocket(t *testing.T) {
	dir := shortDir(t)
	var conns, opens atomic.Int32
	// an unnamed socket that answers as prj, another name's socket, a pid socket
	fakeRaw(t, filepath.Join(dir, pidSockName(os.Getpid())), infoBody(testInfo("prj")), &conns, &opens)
	fakeRaw(t, filepath.Join(dir, nameSockName("other")), infoBody(testInfo("prj")), &conns, &opens)
	fakeRaw(t, filepath.Join(dir, "web.sock"), infoBody(testInfo("prj")), &conns, &opens)
	o, _ := SendNamed(dir, "prj", testStore, openReq())
	if o.Kind != KindNotRunning || o.Reason != ReasonNotRunning {
		t.Errorf("%+v", o)
	}
	if conns.Load() != 0 {
		t.Errorf("%d connections to other sockets", conns.Load())
	}
}

func TestAttackSendNamedLinkIsNotFollowed(t *testing.T) {
	dir := shortDir(t)
	var conns atomic.Int32
	target := fakeRaw(t, filepath.Join(shortDir(t), "t.sock"), infoBody(testInfo("prj")), &conns, nil)
	if err := os.Symlink(target, filepath.Join(dir, nameSockName("prj"))); err != nil {
		t.Fatal(err)
	}
	o, _ := SendNamed(dir, "prj", testStore, openReq())
	if o.Kind.Delivered() || conns.Load() != 0 {
		t.Errorf("through a link: %+v, %d connections", o, conns.Load())
	}
}

func TestAttackSendNamedLockStates(t *testing.T) {
	setVar(t, &DialTimeout, 100*time.Millisecond)
	setVar(t, &NotAnsweringEvery, 10*time.Millisecond)
	// a stale socket file, nobody listening, no lock: not_running, and the file is kept
	dir := shortDir(t)
	stale := filepath.Join(dir, nameSockName("prj"))
	mkDeadSock(t, stale)
	if o, _ := SendNamed(dir, "prj", testStore, openReq()); o.Kind != KindNotRunning || o.Reason != ReasonNotRunning {
		t.Errorf("stale, no lock: %+v", o)
	}
	if _, err := os.Lstat(stale); err != nil {
		t.Errorf("SendNamed removed the named socket: %v", err)
	}
	// a lock file that nobody holds: not_running
	l, _, err := TryLockName(dir, "prj")
	if err != nil || l == nil {
		t.Fatal(err)
	}
	l.Release()
	if o, _ := SendNamed(dir, "prj", testStore, openReq()); o.Kind != KindNotRunning {
		t.Errorf("lock released: %+v", o)
	}
	// the lock held, the socket refusing: not_answering, after the tries
	l, _, _ = TryLockName(dir, "prj")
	defer l.Release()
	start := time.Now()
	if o, _ := SendNamed(dir, "prj", testStore, openReq()); o.Kind != KindNotAnswering {
		t.Errorf("held, refusing: %+v", o)
	}
	if time.Since(start) < time.Duration(NotAnsweringTries)*NotAnsweringEvery {
		t.Errorf("gave up after %v: it did not try %d more times", time.Since(start), NotAnsweringTries)
	}
	// the lock held, the socket accepting but never answering: not_answering, not a hang
	dir2 := shortDir(t)
	l2, _, _ := TryLockName(dir2, "prj")
	defer l2.Release()
	ln, err := net.Listen("unix", filepath.Join(dir2, nameSockName("prj")))
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			defer c.Close()
		}
	}()
	start = time.Now()
	if o, _ := SendNamed(dir2, "prj", testStore, openReq()); o.Kind != KindNotAnswering {
		t.Errorf("held, silent: %+v", o)
	}
	if time.Since(start) > 5*time.Second {
		t.Errorf("took %v", time.Since(start))
	}
}

func TestAttackSendNamedAnswersWhileTheLockIsTaken(t *testing.T) {
	// a named TUI that answers is reached without looking at the lock at all
	dir := shortDir(t)
	lock, _, _ := TryLockName(dir, "prj")
	defer lock.Release()
	listen(t, dir, testInfo("prj"), lock, StateHeld)
	if o, _ := SendNamed(dir, "prj", testStore, openReq()); o.Kind != KindHeld {
		t.Errorf("%+v", o)
	}
}

func TestAttackTryLockNameSurvivesTheSharedCheck(t *testing.T) {
	// (a lock that is held is refused at once: nothing here waits but by the clock)
	synctest.Test(t, func(t *testing.T) {
		dir := shortDir(t)
		l, _, err := TryLockName(dir, "prj")
		if err != nil || l == nil {
			t.Fatal(err)
		}
		l.Release()
		// open's check: a shared lock held for a moment
		hold := func(d time.Duration) (released chan struct{}) {
			f, err := os.Open(filepath.Join(dir, nameLockName("prj")))
			if err != nil {
				t.Fatal(err)
			}
			if err := unix.Flock(int(f.Fd()), unix.LOCK_SH|unix.LOCK_NB); err != nil {
				t.Error(err)
			}
			released = make(chan struct{})
			go func() {
				defer close(released)
				time.Sleep(d)
				f.Close()
			}()
			return released
		}
		start := time.Now()
		released := hold(LockEvery * 3 / 2)
		l, holder, err := TryLockName(dir, "prj")
		if err != nil || l == nil {
			t.Fatalf("refused by the moment's check: %v %d %v", l, holder, err)
		}
		if d := time.Since(start); d != 2*LockEvery {
			t.Errorf("taken after %v", d)
		}
		l.Release()
		<-released
		// a hold that outlasts the tries: refused, with no holder
		start = time.Now()
		released = hold(time.Minute)
		l, holder, err = TryLockName(dir, "prj")
		if err != nil || l != nil || holder != 0 {
			t.Errorf("a long hold: %v %d %v", l, holder, err)
		}
		if d := time.Since(start); d != time.Duration(LockTries-1)*LockEvery {
			t.Errorf("tried %d times in %v", LockTries, d)
		}
		<-released
	})
}

func TestAttackLockHeldUnderOtherFiles(t *testing.T) {
	dir := shortDir(t)
	if lockHeld(dir, "prj") {
		t.Error("no file is held")
	}
	// a directory or a link in place of the lock file counts as held (no second TUI over it)
	p := filepath.Join(dir, nameLockName("prj"))
	if err := os.Symlink("/nonexistent", p); err != nil {
		t.Fatal(err)
	}
	if !lockHeld(dir, "prj") {
		t.Error("a link counts as free")
	}
	// lockHeld does not make the file
	dir2 := shortDir(t)
	lockHeld(dir2, "prj")
	if _, err := os.Lstat(filepath.Join(dir2, nameLockName("prj"))); err == nil {
		t.Error("lockHeld made the lock file")
	}
}

func TestAttackLockFileOfAnotherKindIsRefused(t *testing.T) {
	dir := shortDir(t)
	if err := os.Mkdir(filepath.Join(dir, nameLockName("prj")), 0o700); err != nil {
		t.Fatal(err)
	}
	if l, _, err := TryLockName(dir, "prj"); err == nil || l != nil {
		t.Error("a folder as the lock")
	}
	dir = shortDir(t)
	if err := unix.Mkfifo(filepath.Join(dir, nameLockName("prj")), 0o600); err != nil {
		t.Fatal(err)
	}
	done := make(chan struct{})
	go func() {
		defer close(done)
		if l, _, err := TryLockName(dir, "prj"); err == nil || l != nil {
			t.Error("a FIFO as the lock")
		}
	}()
	select {
	case <-done:
	case <-time.After(3 * time.Second):
		t.Fatal("TryLockName hangs on a FIFO")
	}
}

// ---- the named socket's watch ----

func startNamed(t *testing.T, dir string, events chan Event) (*Listener, *NameLock) {
	t.Helper()
	lock, _, err := TryLockName(dir, "prj")
	if err != nil || lock == nil {
		t.Fatal(err)
	}
	t.Cleanup(lock.Release)
	l, err := Listen(Options{Dir: dir, Info: testInfo("prj"), Lock: lock,
		Deliver: func(_ Request, _ time.Time, reply chan<- string) { reply <- StateOpened },
		OnEvent: func(e Event) { events <- e }})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(l.Close)
	return l, lock
}

func TestAttackNamedSocketRemadeWhenRemoved(t *testing.T) {
	setVar(t, &WatchEvery, 20*time.Millisecond)
	dir := shortDir(t)
	events := make(chan Event, 4)
	l, _ := startNamed(t, dir, events)
	if err := os.Remove(l.Path()); err != nil {
		t.Fatal(err)
	}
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
	if fi, err := os.Lstat(l.Path()); err != nil || fi.Mode().Perm() != 0o600 {
		t.Errorf("remade socket %v %v", fi, err)
	}
	// and again
	if err := os.Remove(l.Path()); err != nil {
		t.Fatal(err)
	}
	select {
	case <-events:
	case <-time.After(3 * time.Second):
		t.Fatal("not remade a second time")
	}
}

func TestAttackNamedSocketRemadeByARequest(t *testing.T) {
	// a request makes the watcher look at once (WatchEvery is long)
	dir := shortDir(t)
	events := make(chan Event, 4)
	l, _ := startNamed(t, dir, events)
	// a connection made before the file goes: its request is what makes the watcher look
	c, err := net.Dial("unix", l.Path())
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	poll.Until(t, "the connection is accepted", func() bool { return len(l.conns) == 1 })
	if err := os.Remove(l.Path()); err != nil {
		t.Fatal(err)
	}
	_, _ = c.Write([]byte(`{"v":1,"op":"info"}` + "\n"))
	select {
	case e := <-events:
		if e != EventRemade {
			t.Errorf("event %v", e)
		}
	case <-time.After(3 * time.Second):
		t.Error("a request did not make the watcher look")
	}
}

func TestAttackNamedGivesUp(t *testing.T) {
	setVar(t, &WatchEvery, 20*time.Millisecond)
	setVar(t, &RemakeEvery, 100*time.Millisecond)
	dir := shortDir(t)
	events := make(chan Event, 4)
	l, lock := startNamed(t, dir, events)
	// the folder is opened up: it cannot be made again
	if err := os.Chmod(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(l.Path()); err != nil {
		t.Fatal(err)
	}
	start := time.Now()
	select {
	case e := <-events:
		if e != EventGaveUp {
			t.Fatalf("event %v", e)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("did not give up")
	}
	if d := time.Since(start); d < time.Duration(RemakeTries-1)*RemakeEvery {
		t.Errorf("gave up after %v: RemakeTries (%d) not tried", d, RemakeTries)
	}
	if lock.held() {
		t.Error("the lock is still held")
	}
	if err := os.Chmod(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	// the name is free for another TUI
	l2, holder, err := TryLockName(dir, "prj")
	if err != nil || l2 == nil || holder != 0 {
		t.Errorf("the name was not let go: %v %d %v", l2, holder, err)
	} else {
		l2.Release()
	}
	// and nothing answers any more
	if o, _ := SendNamed(dir, "prj", testStore, openReq()); o.Kind != KindNotRunning {
		t.Errorf("after giving up: %+v", o)
	}
	// its goroutines end by themselves, Close or not: the events are all there
	ended := make(chan struct{})
	go func() { l.wg.Wait(); close(ended) }()
	select {
	case <-ended:
	case <-time.After(20 * time.Second):
		t.Fatal("it still watches after it gave up")
	}
	select {
	case e := <-events:
		t.Errorf("a second event %v", e)
	default:
	}
}

func TestAttackNamedSocketPathBecomesAFolder(t *testing.T) {
	setVar(t, &WatchEvery, 20*time.Millisecond)
	setVar(t, &RemakeEvery, 10*time.Millisecond)
	dir := shortDir(t)
	events := make(chan Event, 4)
	l, _ := startNamed(t, dir, events)
	p := l.Path()
	if err := os.Remove(p); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(p, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(p, "keep"), []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	select {
	case e := <-events:
		if e != EventGaveUp {
			t.Fatalf("event %v", e)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("did not give up")
	}
	if _, err := os.Stat(filepath.Join(p, "keep")); err != nil {
		t.Errorf("someone's folder was removed: %v", err)
	}
}

// A file or a symbolic link put at the socket's path is not removed: the TUI gives up at
// once, as Listen does not remove them either (Issue #299).
func TestAttackNamedSocketPathBecomesAFileOrLink(t *testing.T) {
	setVar(t, &WatchEvery, 20*time.Millisecond)
	setVar(t, &RemakeEvery, time.Minute) // (one that tries again does not give up in time)
	for _, kind := range []string{"file", "link"} {
		dir := shortDir(t)
		events := make(chan Event, 4)
		l, lock := startNamed(t, dir, events)
		p := l.Path()
		tmp := filepath.Join(dir, "x.tmp")
		target := filepath.Join(shortDir(t), "theirs")
		if err := os.WriteFile(target, []byte("keep"), 0o600); err != nil {
			t.Fatal(err)
		}
		if kind == "file" {
			if err := os.WriteFile(tmp, []byte("keep"), 0o600); err != nil {
				t.Fatal(err)
			}
		} else if err := os.Symlink(target, tmp); err != nil {
			t.Fatal(err)
		}
		if err := os.Rename(tmp, p); err != nil { // in one step: never missing
			t.Fatal(err)
		}
		select {
		case e := <-events:
			if e != EventGaveUp {
				t.Fatalf("%s: event %v", kind, e)
			}
		case <-time.After(5 * time.Second):
			t.Fatalf("%s: did not give up", kind)
		}
		if fi, err := os.Lstat(p); err != nil {
			t.Errorf("%s: removed: %v", kind, err)
		} else if (kind == "link") != (fi.Mode()&os.ModeSymlink != 0) {
			t.Errorf("%s: replaced: %v", kind, fi.Mode())
		}
		if b, err := os.ReadFile(target); err != nil || string(b) != "keep" {
			t.Errorf("%s: the link's target changed: %q %v", kind, b, err)
		}
		if lock.held() {
			t.Errorf("%s: the lock is still held", kind)
		}
	}
}

func TestAttackCloseKeepsAReplacedSocket(t *testing.T) {
	for _, named := range []bool{false, true} {
		dir := shortDir(t)
		var l *Listener
		if named {
			l, _ = startNamed(t, dir, make(chan Event, 4)) // (WatchEvery is long: no remaking)
		} else {
			l = listen(t, dir, testInfo(""), nil, StateOpened)
		}
		if err := os.Remove(l.Path()); err != nil {
			t.Fatal(err)
		}
		in := testInfo("")
		if named {
			in = testInfo("prj")
		}
		fakeRaw(t, l.Path(), infoBody(in), nil, nil)
		l.Close()
		fi, err := os.Lstat(l.Path())
		if err != nil || fi.Mode().Type() != os.ModeSocket {
			t.Errorf("named=%v: Close removed another's socket: %v", named, err)
		}
		l.Close() // (twice)
	}
}

func TestAttackListenReplacesOnlyOwnStale(t *testing.T) {
	dir := shortDir(t)
	path := filepath.Join(dir, pidSockName(os.Getpid()))
	target := filepath.Join(shortDir(t), "t")
	if err := os.WriteFile(target, []byte("keep"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, path); err != nil {
		t.Fatal(err)
	}
	if _, err := Listen(Options{Dir: dir, Info: testInfo(""), Deliver: func(Request, time.Time, chan<- string) {}}); err == nil {
		t.Fatal("Listen went through a link")
	}
	if b, _ := os.ReadFile(target); string(b) != "keep" {
		t.Errorf("the link's target changed: %q", b)
	}
	// a long path is refused, not truncated
	long := filepath.Join(shortDir(t), strings.Repeat("d", 100))
	if err := os.Mkdir(long, 0o700); err != nil {
		t.Fatal(err)
	}
	if _, err := Listen(Options{Dir: long, Info: testInfo(""), Deliver: func(Request, time.Time, chan<- string) {}}); err == nil {
		t.Error("a path over 104 bytes taken")
	}
	// Listen without Deliver, with a bad pid
	if _, err := Listen(Options{Dir: dir, Info: testInfo("")}); err == nil {
		t.Error("no Deliver")
	}
	in := testInfo("")
	in.PID = 0
	if _, err := Listen(Options{Dir: dir, Info: in, Deliver: func(Request, time.Time, chan<- string) {}}); err == nil {
		t.Error("pid 0")
	}
	// a named TUI whose lock was released, or is another name's
	lock, _, _ := TryLockName(dir, "a")
	lock.Release()
	if _, err := Listen(Options{Dir: dir, Info: testInfo("a"), Lock: lock, Deliver: func(Request, time.Time, chan<- string) {}}); err == nil {
		t.Error("a released lock")
	}
	lockB, _, _ := TryLockName(dir, "b")
	defer lockB.Release()
	if _, err := Listen(Options{Dir: dir, Info: testInfo("a"), Lock: lockB, Deliver: func(Request, time.Time, chan<- string) {}}); err == nil {
		t.Error("another name's lock")
	}
}

// ---- opens ----

func TestAttackAllowWindow(t *testing.T) {
	l := &Listener{}
	t0 := time.Now()
	for i := range MaxOpensPerMinute {
		if !l.allow(t0.Add(time.Duration(i) * time.Second)) {
			t.Fatalf("open %d refused", i+1)
		}
	}
	if l.allow(t0.Add(30 * time.Second)) {
		t.Error("11th within the minute taken")
	}
	// refused ones are not counted: when the first leaves the window one place opens
	if l.allow(t0.Add(59 * time.Second)) {
		t.Error("taken at 59s")
	}
	if !l.allow(t0.Add(time.Minute)) {
		t.Error("not taken when the first is a minute old")
	}
	if l.allow(t0.Add(time.Minute)) {
		t.Error("two places opened for one")
	}
	if !l.allow(t0.Add(5 * time.Minute)) {
		t.Error("not taken after 5 minutes")
	}
}

func TestAttackOffNamedAndUnnamed(t *testing.T) {
	for _, name := range []string{"", "prj"} {
		dir := shortDir(t)
		in := testInfo(name)
		in.Accepts = false
		var delivered atomic.Int32
		var lock *NameLock
		if name != "" {
			lock, _, _ = TryLockName(dir, name)
			defer lock.Release()
		}
		l, err := Listen(Options{Dir: dir, Info: in, Lock: lock,
			Deliver: func(_ Request, _ time.Time, reply chan<- string) { delivered.Add(1); reply <- StateOpened }})
		if err != nil {
			t.Fatal(err)
		}
		defer l.Close()
		if name != "" {
			if o, _ := SendNamed(dir, name, testStore, openReq()); o.Kind != KindOff {
				t.Errorf("named off: %+v", o)
			}
		}
		list, _ := List(dir, testStore) // an off TUI still answers info
		if len(list) != 1 || list[0].Info.Accepts {
			t.Fatalf("name %q: %+v", name, list)
		}
		if k := Send(list[0], openReq()); k != KindOff {
			t.Errorf("name %q: %q", name, k)
		}
		if _, _, k := Choose(list, "/", 0); name == "" && k != KindOff {
			t.Errorf("Choose over an off TUI: %q", k)
		}
		// off is not counted as an open: info and off after any number of tries
		for range MaxOpensPerMinute + 3 {
			if k := Send(list[0], openReq()); k != KindOff {
				t.Fatalf("off after many: %q", k)
			}
		}
		handMark(t, l)
		if n := delivered.Load(); n != 1 {
			t.Errorf("name %q: %d delivered while off", name, n-1)
		}
	}
}

func TestAttackDeliverBlockedQueuesAndLastWins(t *testing.T) {
	setVar(t, &QueueWait, 400*time.Millisecond)
	dir := shortDir(t)
	block := make(chan struct{})
	var mu sync.Mutex
	var got []string
	l, err := Listen(Options{Dir: dir, Info: testInfo(""),
		Deliver: func(r Request, _ time.Time, reply chan<- string) {
			mu.Lock()
			got = append(got, r.Task)
			mu.Unlock()
			<-block
			reply <- StateOpened
		}})
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	r := Running{Path: l.Path(), Info: testInfo("")}
	send := func(task string) Kind {
		req := openReq()
		req.Task = task
		return Send(r, req)
	}
	if k := send("A"); k != KindQueued { // Deliver holds A and does not answer
		t.Fatalf("A: %q", k)
	}
	kinds := make(chan Kind, 2)
	for _, task := range []string{"B", "C"} {
		go func() { kinds <- send(task) }()
		poll.Until(t, task+" waits to be handed over", func() bool {
			l.mu.Lock()
			defer l.mu.Unlock()
			return l.pend != nil && l.pend.req.Task == task
		})
	}
	close(block)
	for range 2 {
		select {
		case k := <-kinds:
			if k != KindQueued && k != KindOpened {
				t.Errorf("waiting open: %q", k)
			}
		case <-time.After(3 * time.Second):
			t.Fatal("an open was not answered")
		}
	}
	poll.Until(t, "C is handed over", func() bool { // (it may have been answered queued before)
		l.mu.Lock()
		defer l.mu.Unlock()
		return l.pend == nil
	})
	handMark(t, l)
	mu.Lock()
	defer mu.Unlock()
	if strings.Join(got, ",") != "A,C,mark" {
		t.Errorf("delivered %v, want A then C (B replaced by C), then the mark", got)
	}
}

func TestAttackDeliverAnswersAreChecked(t *testing.T) {
	dir := shortDir(t)
	for reply, want := range map[string]Kind{
		StateOpened: KindOpened, StateHeld: KindHeld, StateQueued: KindQueued,
		ErrBadTarget: KindBadTarget, "": KindBadTarget, "off": KindBadTarget, "weird\x1b": KindBadTarget,
	} {
		l := listen(t, shortDir(t), testInfo(""), nil, reply)
		if k := Send(Running{Path: l.Path(), Info: testInfo("")}, openReq()); k != want {
			t.Errorf("Deliver %q: %q, want %q", reply, k, want)
		}
	}
	_ = dir
}

func TestAttackSendRefusesWrongPeerPID(t *testing.T) {
	dir := shortDir(t)
	l := listen(t, dir, testInfo(""), nil, StateOpened)
	in := testInfo("")
	in.PID = os.Getpid() + 1 // the list said another pid than the one at the socket
	if k := Send(Running{Path: l.Path(), Info: in}, openReq()); k != KindNotRunning {
		t.Errorf("Send to a socket of another pid: %q", k)
	}
	if k := Send(Running{Path: filepath.Join(dir, "none.sock"), Info: in}, openReq()); k != KindNotRunning {
		t.Errorf("Send to nothing: %q", k)
	}
}

// ---- Choose ----

func TestAttackChooseTo(t *testing.T) {
	a := run(100, 50, "", "/a", 5, true)
	b := run(200, 100, "", "/b", 9, true) // its parent is a's pid
	// --to a pid that is a TUI wins over a TUI that has it as a parent
	if r, by, k := Choose([]Running{a, b}, "/", 100); r.Info.PID != 100 || by != ChosenByTo || k != "" {
		t.Errorf("to pid: %d %s %q", r.Info.PID, by, k)
	}
	// --to the parent's pid
	if r, by, k := Choose([]Running{a, b}, "/", 50); r.Info.PID != 100 || by != ChosenByTo || k != "" {
		t.Errorf("to parent: %d %s %q", r.Info.PID, by, k)
	}
	// two with the same parent
	c := run(300, 50, "", "/c", 1, true)
	if _, _, k := Choose([]Running{a, c}, "/", 50); k != KindNotRunning {
		t.Errorf("two parents: %q", k)
	}
	// none
	if _, _, k := Choose([]Running{a, b}, "/", 7); k != KindNotRunning {
		t.Errorf("none: %q", k)
	}
	if _, _, k := Choose(nil, "/", 7); k != KindNotRunning {
		t.Errorf("empty: %q", k)
	}
	// a named TUI is reached by --to, never otherwise
	n := run(400, 60, "prj", "/n", 1, true)
	if r, _, k := Choose([]Running{n}, "/", 60); k != "" || r.Info.PID != 400 {
		t.Errorf("named by parent: %d %q", r.Info.PID, k)
	}
	if _, _, k := Choose([]Running{n}, "/", 0); k != KindNotRunning {
		t.Errorf("named by folder: %q", k)
	}
	// a named and an unnamed under one parent: two
	u := run(401, 60, "", "/u", 1, true)
	if _, _, k := Choose([]Running{n, u}, "/", 60); k != KindNotRunning {
		t.Errorf("named+unnamed under one parent: %q", k)
	}
	// negative --to is not "none"
	if _, _, k := Choose([]Running{a}, "/", -1); k != "" && k != KindNotRunning {
		t.Errorf("negative to: %q", k)
	}
}

func TestAttackChooseFolderPrefix(t *testing.T) {
	// /a/bc is not inside /a/b, nor the other way round
	x := run(10, 1, "", "/a/b", 5, true)
	y := run(11, 1, "", "/z", 9, true)
	if _, by, _ := Choose([]Running{x, y}, "/a/bc", 0); by != ChosenByRecent {
		t.Errorf("a prefix of the name is taken as the folder: %s", by)
	}
	if _, by, _ := Choose([]Running{x, y}, "/a", 0); by != ChosenByRecent {
		t.Errorf("a parent of the folder is taken as inside: %s", by)
	}
	if _, by, _ := Choose([]Running{x, y}, "/a/b/d", 0); by != ChosenByFolder {
		t.Errorf("inside: %s", by)
	}
	root := run(12, 1, "", "/", 1, true)
	if r, by, _ := Choose([]Running{root, y}, "/q", 0); by != ChosenByFolder || r.Info.PID != 12 {
		t.Errorf("root folder: %d %s", r.Info.PID, by)
	}
}
