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
	"github.com/amasok/asagao/internal/readmodel"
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

// After the push of an approval, the desk is put right, as the TUI does after its sync.
func TestApprovalSettlesTheDesk(t *testing.T) {
	e := newWebEnv(t)
	e.queueTwo()
	desk := &countSettle{}
	e.start(func(o *Options) { o.Desk = desk })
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
	if desk.n.Load() != 1 {
		t.Errorf("Settle called %d times", desk.n.Load())
	}
}

// failPrepare makes Prepare fail as a read of Asana does, after a screen was made.
type failPrepare struct {
	Approver
	fail atomic.Bool
}

func (f *failPrepare) Prepare(ctx context.Context, id string) (rm readmodel.ApprovalScreen, err error) {
	if f.fail.Load() {
		return rm, errors.New("asana: 503")
	}
	return f.Approver.Prepare(ctx, id)
}

// When Asana cannot be read at begin, the approval is left out as not read, not as changed.
func TestBeginTellsAsanaCouldNotBeRead(t *testing.T) {
	e := newWebEnv(t)
	e.queueTwo()
	fp := &failPrepare{Approver: e.apv}
	e.start(func(o *Options) { o.Approvals = fp })
	b := e.browser()
	sc := e.screen(b, apvA)
	fp.fail.Store(true)
	code, r, _ := e.begin(b, sc.Screen)
	if code != http.StatusOK || len(r.Excluded) != 1 {
		t.Fatalf("begin %d %+v", code, r)
	}
	if msg := r.Excluded[0].Message; msg != tReadFailed.In(e.srv.lang) {
		t.Errorf("message %q", msg)
	}
}
