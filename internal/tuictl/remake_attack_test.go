//go:build unix

package tuictl

import (
	"net"
	"os"
	"path/filepath"
	"syscall"
	"testing"
	"time"
)

// Attacks of Issue #299: remake leaves what is not our socket.

func replaceWith(t *testing.T, p string, make func(tmp string)) {
	t.Helper()
	tmp := p + ".swap"
	make(tmp)
	if fi, err := os.Lstat(tmp); err == nil && fi.IsDir() {
		_ = os.Remove(p) // a folder cannot be renamed over a socket
	}
	if err := os.Rename(tmp, p); err != nil {
		t.Fatal(err)
	}
}

func TestAttackRemakeLeavesPipeDanglingLinkAndFullFolder(t *testing.T) {
	setVar(t, &WatchEvery, 20*time.Millisecond)
	setVar(t, &RemakeEvery, time.Minute) // (one that tries again does not give up in time)
	for name, mk := range map[string]func(tmp string){
		"fifo": func(tmp string) {
			if err := syscall.Mkfifo(tmp, 0o600); err != nil {
				t.Skip(err)
			}
		},
		"dangling link": func(tmp string) {
			if err := os.Symlink(filepath.Join(filepath.Dir(tmp), "nowhere"), tmp); err != nil {
				t.Fatal(err)
			}
		},
		"folder with a file": func(tmp string) {
			if err := os.MkdirAll(tmp, 0o700); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(tmp, "keep"), []byte("k"), 0o600); err != nil {
				t.Fatal(err)
			}
		},
	} {
		dir := shortDir(t)
		events := make(chan Event, 4)
		l, lock := startNamed(t, dir, events)
		p := l.Path()
		var before os.FileInfo
		replaceWith(t, p, func(tmp string) {
			mk(tmp)
			before, _ = os.Lstat(tmp)
		})
		select {
		case e := <-events:
			if e != EventGaveUp {
				t.Fatalf("%s: event %v", name, e)
			}
		case <-time.After(5 * time.Second):
			t.Fatalf("%s: did not give up", name)
		}
		after, err := os.Lstat(p)
		if err != nil {
			t.Fatalf("%s: removed: %v", name, err)
		}
		if !os.SameFile(before, after) {
			t.Errorf("%s: replaced by something else", name)
		}
		if name == "folder with a file" {
			if _, err := os.Stat(filepath.Join(p, "keep")); err != nil {
				t.Errorf("%s: content went: %v", name, err)
			}
		}
		if lock.held() {
			t.Errorf("%s: the lock is still held", name)
		}
	}
}

// A socket of our own that is not the one we made (another process's, dead) is replaced,
// as before: the watch makes it again.
func TestAttackRemakeReplacesOurOwnStaleSocket(t *testing.T) {
	setVar(t, &WatchEvery, 20*time.Millisecond)
	dir := shortDir(t)
	events := make(chan Event, 4)
	l, _ := startNamed(t, dir, events)
	p := l.Path()
	replaceWith(t, p, func(tmp string) {
		ln, err := net.Listen("unix", tmp)
		if err != nil {
			t.Fatal(err)
		}
		ln.(*net.UnixListener).SetUnlinkOnClose(false)
		_ = ln.Close()
	})
	select {
	case e := <-events:
		if e != EventRemade {
			t.Fatalf("event %v", e)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("not remade over our own dead socket")
	}
	if o, _ := SendNamed(dir, "prj", testStore, openReq()); o.Kind != KindOpened {
		t.Errorf("after remaking: %+v", o)
	}
}
