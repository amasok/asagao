//go:build unix

package cli

import (
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/amasok/asagao/internal/webctl"
)

// asagao web open (Issue #247 段 4, design-web.md 4.3): it asks the running asagao web
// for a one-time URL over its socket, or starts one in the background first.

const openID = "apv_abcdefghijklmnopqrst"

// webOpenEnv is webEnv with a short runtime folder (a socket's path is at most 104 bytes),
// the browser and the spawn replaced: it returns what the browser got and how many were
// spawned (spawn runs instead of starting asagao).
func webOpenEnv(t *testing.T, spawn func() error) (dir string, browserGot *[]string, spawned *atomic.Int32) {
	t.Helper()
	webEnv(t, webOn)
	rt, err := os.MkdirTemp("/tmp", "wo")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(rt) })
	t.Setenv("XDG_RUNTIME_DIR", rt)
	if dir, err = webctl.Dir(); err != nil {
		t.Fatal(err)
	}
	got := &[]string{}
	n := &atomic.Int32{}
	oldB, oldS := webOpenBrowser, webSpawn
	webOpenBrowser = func(u string) error { *got = append(*got, u); return nil }
	webSpawn = func() error {
		n.Add(1)
		if spawn != nil {
			return spawn()
		}
		return nil
	}
	t.Cleanup(func() { webOpenBrowser, webSpawn = oldB, oldS })
	return dir, got, n
}

// runningWeb is an asagao web running in dir: it holds the lock and answers on the socket
// with URLs of port 53122.
func runningWeb(t *testing.T, dir string) *atomic.Int32 {
	t.Helper()
	n, ok, err := startRunningWeb(t, dir)
	if err != nil || !ok {
		t.Fatalf("running web: %v %v", ok, err)
	}
	return n
}

// startRunningWeb is runningWeb as asagao web --serve starts: ok is false, and nothing
// runs, when the lock is taken (by a running one, or for a moment by a web open's check,
// which then starts one itself).
func startRunningWeb(t *testing.T, dir string) (issued *atomic.Int32, ok bool, err error) {
	t.Helper()
	lock, ok, err := webctl.TryLock(dir)
	if err != nil || !ok {
		return nil, false, err
	}
	var n atomic.Int32
	l, err := webctl.Listen(dir, func(path string) (string, error) {
		nth := n.Add(1) // not a later Load: two asks at once would get the same token
		return "http://localhost:53122" + path + "?t=tok" + string(rune('a'+nth)), nil
	})
	if err != nil {
		lock.Release()
		return nil, false, err
	}
	t.Cleanup(func() { l.Close(); lock.Release() })
	return &n, true, nil
}

func TestWebOpenAsksTheRunningOne(t *testing.T) {
	dir, got, spawned := webOpenEnv(t, nil)
	issued := runningWeb(t, dir)
	opened := 0
	srv := stopped()
	out, errOut, code := runSplit(t, webWiring(srv, &opened), "web", "open", openID, "--print-url")
	if code != 0 || out != "http://localhost:53122/a/"+openID+"?t=tokb\n" {
		t.Fatalf("code %d, stdout %q: %s", code, out, errOut)
	}
	if spawned.Load() != 0 || opened != 0 || len(*got) != 0 {
		t.Errorf("spawned %d, opened %d, browser %v", spawned.Load(), opened, *got)
	}
	// without --print-url the browser gets a new URL, and nothing is printed
	out, errOut, code = runSplit(t, webWiring(srv, &opened), "web", "open")
	if code != 0 || out != "" || len(*got) != 1 || (*got)[0] != "http://localhost:53122/?t=tokc" {
		t.Errorf("code %d, stdout %q, browser %v: %s", code, out, *got, errOut)
	}
	if spawned.Load() != 0 || issued.Load() != 2 {
		t.Errorf("spawned %d, issued %d", spawned.Load(), issued.Load())
	}
}

// asagao web while one runs listens on nothing new: it opens the running one's list.
func TestWebWhileRunningOpensTheRunningOne(t *testing.T) {
	dir, got, _ := webOpenEnv(t, nil)
	runningWeb(t, dir)
	opened := 0
	out, errOut, code := runSplit(t, webWiring(stopped(), &opened), "web")
	if code != 0 || opened != 0 || out != "" || len(*got) != 1 || !strings.HasPrefix((*got)[0], "http://localhost:53122/?t=") {
		t.Errorf("code %d, opened %d, stdout %q, browser %v: %s", code, opened, out, *got, errOut)
	}
	// --serve (a second background start) just ends
	out, _, code = runSplit(t, webWiring(stopped(), &opened), "web", "--serve")
	if code != 0 || opened != 0 || out != "" || len(*got) != 1 {
		t.Errorf("--serve: code %d, opened %d, stdout %q, browser %v", code, opened, out, *got)
	}
}

// None runs: one is started in the background, and the URL comes from it once it answers.
func TestWebOpenStartsOneFirst(t *testing.T) {
	var dir string
	dir, got, spawned := webOpenEnv(t, func() error {
		runningWeb(t, dir) // the started asagao web takes the lock and listens
		return nil
	})
	out, errOut, code := runSplit(t, webWiring(stopped(), new(int)), "web", "open", "--print-url")
	if code != 0 || spawned.Load() != 1 || out != "http://localhost:53122/?t=tokb\n" || len(*got) != 0 {
		t.Errorf("code %d, spawned %d, stdout %q, browser %v: %s", code, spawned.Load(), out, *got, errOut)
	}
}

// What stops asagao web stops web open too (exit code 2): nothing is started nor asked,
// and no socket is made.
func TestWebOpenRefused(t *testing.T) {
	dir, got, spawned := webOpenEnv(t, nil)
	w := webWiring(stopped(), new(int))
	w.CheckApprovalKey = func() error { return os.ErrNotExist }
	out, errOut, code := runSplit(t, w, "web", "open", openID, "--print-url")
	if code != 2 || out != "" || spawned.Load() != 0 || len(*got) != 0 {
		t.Errorf("code %d, stdout %q, spawned %d: %s", code, out, spawned.Load(), errOut)
	}
	if _, err := os.Lstat(filepath.Join(dir, webctl.SockName)); !os.IsNotExist(err) {
		t.Errorf("socket: %v", err)
	}
	// off
	webEnv(t, "")
	if _, _, code := runSplit(t, webWiring(stopped(), new(int)), "web", "open"); code != 2 || spawned.Load() != 0 {
		t.Errorf("off: code %d, spawned %d", code, spawned.Load())
	}
}

func TestWebOpenRefusesABadID(t *testing.T) {
	_, got, spawned := webOpenEnv(t, nil)
	for _, id := range []string{"apv_x", openID + "#1", "../etc", "apv_ABCDEFGHIJKLMNOPQRST"} {
		_, errOut, code := runSplit(t, webWiring(stopped(), new(int)), "web", "open", id, "--print-url")
		if code == 0 || !strings.Contains(errOut, "not an approval ID") {
			t.Errorf("%q: code %d: %s", id, code, errOut)
		}
	}
	if spawned.Load() != 0 || len(*got) != 0 {
		t.Errorf("spawned %d, browser %v", spawned.Load(), *got)
	}
}
