package webui

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/amasok/asagao/internal/app"
	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/webctl"
)

// asagao web's socket (Issue #247 段 4, design-web.md 4 章): `web open` gets a one-time URL
// of the running server's port, which opens once; the token is in no file of the folder;
// the socket goes when the server stops.

// socketDir is a private folder with a short path (a socket's path is at most 104 bytes).
func socketDir(t *testing.T) string {
	t.Helper()
	d, err := os.MkdirTemp("/tmp", "wu")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(d) })
	return d
}

func TestSocketURLOpensOnce(t *testing.T) {
	e := newWebEnv(t)
	dir := socketDir(t)
	s := e.start(func(o *Options) { o.SocketDir = dir })
	u, err := webctl.RequestURL(dir, "/a/"+apvA)
	if err != nil {
		t.Fatal(err)
	}
	pu, err := url.Parse(u)
	if err != nil || pu.Host != "localhost:"+strconv.Itoa(s.Port()) || pu.Path != "/a/"+apvA {
		t.Fatalf("URL %s (port %d)", u, s.Port())
	}
	tok := pu.Query().Get("t")
	b := newBrowser(t, s.Origin())
	if code := b.open(u); code != http.StatusOK {
		t.Fatalf("first open: %d", code)
	}
	if code := newBrowser(t, s.Origin()).open(u); code != http.StatusForbidden {
		t.Errorf("second open of the same URL: %d", code)
	}
	// the token is kept in memory only
	_ = filepath.WalkDir(dir, func(p string, d os.DirEntry, err error) error {
		if err == nil && d.Type().IsRegular() {
			if b, _ := os.ReadFile(p); strings.Contains(string(b), tok) {
				t.Errorf("token in %s", p)
			}
		}
		return nil
	})
	s.Close()
	if _, err := os.Lstat(filepath.Join(dir, webctl.SockName)); !os.IsNotExist(err) {
		t.Errorf("socket after the server stopped: %v", err)
	}
}

// A socket that cannot be made stops the start: nothing listens.
func TestSocketThatCannotBeMadeStopsTheStart(t *testing.T) {
	e := newWebEnv(t)
	dir := socketDir(t)
	if err := os.WriteFile(filepath.Join(dir, webctl.SockName), []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	aud := Options{Approvals: e.apv, WebCredentials: e.creds, SocketDir: dir}
	if s, err := Start(context.Background(), aud); err == nil {
		s.Close()
		t.Fatal("started over a file in the socket's place")
	}
}

type countSettle struct {
	n     atomic.Int32
	check atomic.Bool
}

func (c *countSettle) Settle(_ context.Context, check app.DeskChecker) (int, error) {
	c.n.Add(1)
	c.check.Store(check != nil)
	return 0, nil
}

// checkerPush is a Pusher that can also look for the desk's tasks in Asana (as app.Remote).
type checkerPush struct{ *syncerPush }

func (c checkerPush) Checker(context.Context) (app.DeskChecker, error) { return c.s, nil }

// approveA approves apvA with the passkey and waits for its result.
func approveA(t *testing.T, e *webEnv) {
	t.Helper()
	b := e.browser()
	sc := e.screen(b, apvA)
	code, r, _ := e.begin(b, sc.Screen)
	if code != http.StatusOK || len(r.Items) != 1 {
		t.Fatalf("begin %d %+v", code, r)
	}
	if code, body := e.finish(b, e.sign(r, e.srv.Origin())); code != http.StatusAccepted {
		t.Fatalf("finish %d %s", code, body)
	}
	_ = e.results(b, r.Begin)
}

// After the push of an approval, the desk is put right, as the TUI does after its sync:
// with the checker of Asana when the sync reached it, without when it did not.
func TestApprovalSettlesTheDesk(t *testing.T) {
	e := newWebEnv(t)
	e.queueTwo()
	desk := &countSettle{}
	e.start(func(o *Options) { o.Desk, o.Push = desk, checkerPush{e.push} })
	approveA(t, e)
	if desk.n.Load() != 1 || !desk.check.Load() {
		t.Errorf("Settle called %d times, with a checker %v", desk.n.Load(), desk.check.Load())
	}

	e2 := newWebEnv(t)
	e2.queueTwo()
	e2.push.fail = errors.New("offline")
	desk2 := &countSettle{}
	e2.start(func(o *Options) { o.Desk, o.Push = desk2, checkerPush{e2.push} })
	approveA(t, e2)
	if desk2.n.Load() != 1 || desk2.check.Load() {
		t.Errorf("sync failed: Settle called %d times, with a checker %v", desk2.n.Load(), desk2.check.Load())
	}
}

// When Asana cannot be read at begin (the before is then the cache's, which differs from
// what the screen showed), the approval is left out as not read; when Asana's value
// changed, as changed.
func TestBeginTellsAsanaCouldNotBeRead(t *testing.T) {
	for _, tc := range []struct {
		name string
		edit func(f *fakeTask)
		want i18n.Text
	}{
		{"down", func(f *fakeTask) { f.down = true }, tReadFailed},
		{"changed", func(f *fakeTask) { f.due = "2026-12-22" }, tChanged},
	} {
		t.Run(tc.name, func(t *testing.T) {
			e := newWebEnv(t)
			e.queueTwo()
			e.fake.mu.Lock()
			e.fake.due = "2026-12-21" // Asana's value is not the cache's base
			e.fake.mu.Unlock()
			e.start()
			b := e.browser()
			sc := e.screen(b, apvA)
			e.fake.mu.Lock()
			tc.edit(e.fake)
			e.fake.mu.Unlock()
			code, r, _ := e.begin(b, sc.Screen)
			if code != http.StatusOK || len(r.Excluded) != 1 || len(r.Items) != 0 {
				t.Fatalf("begin %d %+v", code, r)
			}
			if msg := r.Excluded[0].Message; msg != tc.want.In(e.srv.lang) {
				t.Errorf("message %q, want %q", msg, tc.want.In(e.srv.lang))
			}
		})
	}
}
