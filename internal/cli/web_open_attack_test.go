//go:build unix

package cli

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	usecase "github.com/amasok/asagao/internal/app"
	"github.com/amasok/asagao/internal/webctl"
)

// Attacks on asagao web open (Issue #247 段 4, design-web.md 9 章).

// Whatever stops asagao web stops web open (exit code 2) before anything is started,
// asked or made: no spawn, no browser, no socket.
func TestAttackWebOpenRefusalsMakeNothing(t *testing.T) {
	cases := map[string]struct {
		config string
		edit   func(*Wiring)
		goos   string
	}{
		"off":     {config: ""},
		"windows": {config: webOn, goos: "windows"},
		"no passkey": {config: webOn, edit: func(w *Wiring) {
			w.WebCredentials = func() usecase.WebCredentials { return fakeCreds{} }
		}},
		"no key":     {config: webOn, edit: func(w *Wiring) { w.CheckApprovalKey = func() error { return errors.New("x") } }},
		"not wired":  {config: webOn, edit: func(w *Wiring) { w.OpenWeb = nil }},
		"bad config": {config: webOn + "[web_approval\n"},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			dir, got, spawned := webOpenEnv(t, nil)
			webEnv(t, c.config) // (the settings of this case)
			if c.goos != "" {
				old := webGOOS
				webGOOS = c.goos
				t.Cleanup(func() { webGOOS = old })
			}
			w := webWiring(stopped(), new(int))
			if c.edit != nil {
				c.edit(&w)
			}
			for _, args := range [][]string{{"web", "open", "--print-url"}, {"web", "open", openID}} {
				out, _, code := runSplit(t, w, args...)
				if code != 2 || out != "" || spawned.Load() != 0 || len(*got) != 0 {
					t.Errorf("%v: code %d, stdout %q, spawned %d, browser %v", args, code, out, spawned.Load(), *got)
				}
			}
			if _, err := os.Lstat(filepath.Join(dir, webctl.SockName)); !os.IsNotExist(err) {
				t.Errorf("socket: %v", err)
			}
		})
	}
}

// Others can write config.toml: web open is off too.
func TestAttackWebOpenOthersCanWrite(t *testing.T) {
	_, got, spawned := webOpenEnv(t, nil)
	path := filepath.Join(os.Getenv("XDG_CONFIG_HOME"), "asagao", "config.toml")
	if err := os.Chmod(path, 0o666); err != nil {
		t.Fatal(err)
	}
	out, _, code := runSplit(t, webWiring(stopped(), new(int)), "web", "open")
	if code != 2 || out != "" || spawned.Load() != 0 || len(*got) != 0 {
		t.Errorf("code %d, spawned %d, browser %v", code, spawned.Load(), *got)
	}
}

// Two web open at once with none running: both get a URL from the one asagao web, each
// its own, and the port and path are the running one's.
func TestAttackTwoWebOpenAtOnce(t *testing.T) {
	var once sync.Once
	var dir string
	dir, got, _ := webOpenEnv(t, func() error {
		once.Do(func() { runningWeb(t, dir) })
		return nil
	})
	_ = got
	w := webWiring(stopped(), new(int))
	outs := make([]string, 2)
	codes := make([]int, 2)
	var wg sync.WaitGroup
	for i := range 2 {
		wg.Go(func() {
			outs[i], _, codes[i] = runSplit(t, w, "web", "open", openID, "--print-url")
		})
	}
	wg.Wait()
	for i := range outs {
		if codes[i] != 0 || !strings.HasPrefix(outs[i], "http://localhost:53122/a/"+openID+"?t=tok") || strings.Count(outs[i], "\n") != 1 {
			t.Errorf("web open %d: code %d, stdout %q", i, codes[i], outs[i])
		}
	}
	if outs[0] == outs[1] {
		t.Errorf("both got %q", outs[0])
	}
}

// A running asagao web that refuses (no URL): web open fails, prints nothing, opens nothing.
func TestAttackWebOpenWhenTheRunningOneRefuses(t *testing.T) {
	dir, got, spawned := webOpenEnv(t, nil)
	lock, ok, err := webctl.TryLock(dir)
	if err != nil || !ok {
		t.Fatal(ok, err)
	}
	l, err := webctl.Listen(dir, func(string) (string, error) { return "", errors.New("secret reason") })
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { l.Close(); lock.Release() })
	for _, args := range [][]string{{"web", "open"}, {"web", "open", "--print-url"}} {
		out, errOut, code := runSplit(t, webWiring(stopped(), new(int)), args...)
		if code == 0 || out != "" || len(*got) != 0 || spawned.Load() != 0 || strings.Contains(errOut, "secret reason") {
			t.Errorf("%v: code %d, stdout %q, stderr %q, browser %v", args, code, out, errOut, *got)
		}
	}
}

// The spawn fails: web open fails at once, nothing is opened.
func TestAttackWebOpenSpawnFails(t *testing.T) {
	_, got, spawned := webOpenEnv(t, func() error { return errors.New("no exec") })
	out, errOut, code := runSplit(t, webWiring(stopped(), new(int)), "web", "open", "--print-url")
	if code == 0 || out != "" || spawned.Load() != 1 || len(*got) != 0 || !strings.Contains(errOut, "no exec") {
		t.Errorf("code %d, stdout %q, stderr %q", code, out, errOut)
	}
}

// With a stale socket left and the lock free, web open starts one (it does not ask the
// dead socket) and prints one line.
func TestAttackWebOpenStaleSocketStartsOne(t *testing.T) {
	var dir string
	dir, got, spawned := webOpenEnv(t, func() error {
		runningWeb(t, dir)
		return nil
	})
	l, err := webctl.Listen(dir, func(string) (string, error) { return "", nil })
	if err != nil {
		t.Fatal(err)
	}
	l.Close()
	if err := os.WriteFile(filepath.Join(dir, "other"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	out, errOut, code := runSplit(t, webWiring(stopped(), new(int)), "web", "open", "--print-url")
	if code != 0 || spawned.Load() != 1 || len(*got) != 0 || strings.Count(out, "\n") != 1 {
		t.Errorf("code %d, spawned %d, stdout %q: %s", code, spawned.Load(), out, errOut)
	}
}

// The URL (a token) goes to the browser only: not to stdout, not to stderr, and with
// --print-url only to stdout, not to stderr.
func TestAttackWebOpenTokenOnlyWhereAsked(t *testing.T) {
	dir, got, _ := webOpenEnv(t, nil)
	runningWeb(t, dir)
	out, errOut, code := runSplit(t, webWiring(stopped(), new(int)), "web", "open")
	if code != 0 || out != "" || strings.Contains(errOut, "tok") || len(*got) != 1 {
		t.Errorf("browser mode: code %d, stdout %q, stderr %q", code, out, errOut)
	}
	out, errOut, code = runSplit(t, webWiring(stopped(), new(int)), "web", "open", "--print-url")
	if code != 0 || strings.Contains(errOut, "tok") || !strings.Contains(out, "tok") || len(*got) != 1 {
		t.Errorf("print mode: code %d, stdout %q, stderr %q, browser %d", code, out, errOut, len(*got))
	}
}

// The browser failing is an error with the URL printed nowhere.
func TestAttackWebOpenBrowserFails(t *testing.T) {
	dir, _, _ := webOpenEnv(t, nil)
	runningWeb(t, dir)
	webOpenBrowser = func(string) error { return errors.New("no browser") }
	out, errOut, code := runSplit(t, webWiring(stopped(), new(int)), "web", "open")
	if code == 0 || out != "" || strings.Contains(errOut, "?t=") {
		t.Errorf("code %d, stdout %q, stderr %q", code, out, errOut)
	}
}

// The folder is a link: web open stops with an error, starting nothing.
func TestAttackWebOpenFolderLink(t *testing.T) {
	_, got, spawned := webOpenEnv(t, nil)
	rt := os.Getenv("XDG_RUNTIME_DIR")
	target, err := os.MkdirTemp("/tmp", "wl")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(target) })
	_ = os.RemoveAll(filepath.Join(rt, "asagao"))
	if err := os.Symlink(target, filepath.Join(rt, "asagao")); err != nil {
		t.Fatal(err)
	}
	out, _, code := runSplit(t, webWiring(stopped(), new(int)), "web", "open", "--print-url")
	if code == 0 || out != "" || spawned.Load() != 0 || len(*got) != 0 {
		t.Errorf("code %d, stdout %q, spawned %d", code, out, spawned.Load())
	}
	if ents, _ := os.ReadDir(target); len(ents) != 0 {
		t.Errorf("files made through the link: %v", ents)
	}
}

// Nobody comes up after the start: web open gives up (about SpawnWait) with an error.
func TestAttackWebOpenNobodyAnswers(t *testing.T) {
	_, got, spawned := webOpenEnv(t, nil)
	out, _, code := runSplit(t, webWiring(stopped(), new(int)), "web", "open", "--print-url")
	if code == 0 || out != "" || spawned.Load() != 1 || len(*got) != 0 {
		t.Errorf("code %d, stdout %q, spawned %d", code, out, spawned.Load())
	}
}

// Too many arguments.
func TestAttackWebOpenTooManyArgs(t *testing.T) {
	_, _, spawned := webOpenEnv(t, nil)
	_, _, code := runSplit(t, webWiring(stopped(), new(int)), "web", "open", openID, openID)
	if code == 0 || spawned.Load() != 0 {
		t.Errorf("code %d, spawned %d", code, spawned.Load())
	}
}
