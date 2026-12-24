package tui

import (
	"bytes"
	"context"
	"errors"
	"strings"
	gosync "sync"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/amasok/asagao/internal/app"
	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/webauthn"
)

// The passkeys' screen (P in the outbox overlay; Issue #247, design-web.md 5 章).

// memCreds is a passkeys' file in memory.
type memCreds struct {
	mu   gosync.Mutex
	list []webauthn.Credential
	adds int
}

func (c *memCreds) Load() ([]webauthn.Credential, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	return append([]webauthn.Credential(nil), c.list...), nil
}

func (c *memCreds) Add(cr webauthn.Credential) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.adds++
	c.list = append(c.list, cr)
	return nil
}

func (c *memCreds) Remove(id []byte) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	out := c.list[:0:0]
	for _, x := range c.list {
		if !bytes.Equal(x.ID, id) {
			out = append(out, x)
		}
	}
	c.list = out
	return nil
}

func (c *memCreds) RaiseSignCount([]byte, uint32) error { return nil }

func (c *memCreds) count() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return len(c.list)
}

// fakeReg is a registration that receives cred (or err) at once.
type fakeReg struct {
	cred        webauthn.Credential
	err         error
	interrupted chan struct{}
	closeOnce   gosync.Once
	closed      chan struct{}
}

func (r *fakeReg) URL() string { return "http://localhost:53122/?t=token" }
func (r *fakeReg) Received(context.Context) (webauthn.Credential, error) {
	return r.cred, r.err
}
func (r *fakeReg) Interrupted() <-chan struct{} { return r.interrupted }
func (r *fakeReg) Close()                       { r.closeOnce.Do(func() { close(r.closed) }) }

type fakeRegistrar struct {
	reg        *fakeReg
	started    int
	registered []webauthn.Credential
}

func (f *fakeRegistrar) Start(_ context.Context, registered []webauthn.Credential) (app.WebRegistration, error) {
	f.started++
	f.registered = registered
	return f.reg, nil
}

type wkClock struct {
	mu gosync.Mutex
	t  time.Time
}

func (c *wkClock) now() time.Time { c.mu.Lock(); defer c.mu.Unlock(); return c.t }
func (c *wkClock) add(d time.Duration) {
	c.mu.Lock()
	c.t = c.t.Add(d)
	c.mu.Unlock()
}

type wkFixture struct {
	*harness
	creds    *memCreds
	reg      *fakeReg
	regr     *fakeRegistrar
	clock    *wkClock
	opened   []string
	prepared int
}

func newWKFixture(t *testing.T, enabled bool) *wkFixture {
	t.Helper()
	f := &wkFixture{creds: &memCreds{}, clock: &wkClock{t: testNow}}
	f.reg = &fakeReg{cred: webauthn.Credential{ID: []byte{0x5c, 0x71, 0xe0, 0xaa, 1, 2}, PublicKey: []byte("spki"), Alg: webauthn.AlgES256,
		AAGUID: []byte{0xfb, 0xfc, 0x30, 0x07, 0x15, 0x4e, 0x4e, 0xcc, 0x8c, 0x0b, 0x6e, 0x02, 0x05, 0x57, 0xd7, 0xbd}},
		interrupted: make(chan struct{}), closed: make(chan struct{})}
	f.regr = &fakeRegistrar{reg: f.reg}
	deps := Deps{Now: f.clock.now, WebApproval: enabled, WebCredentials: f.creds, WebRegistrar: f.regr,
		PrepareApprovalKey: func() error { f.prepared++; return nil },
		OpenLoopback:       func(u string) error { f.opened = append(f.opened, u); return nil }}
	m := New(context.Background(), onStore(fixtureStore(t), deps))
	f.harness = &harness{t: t, m: m}
	f.send(tea.WindowSizeMsg{Width: 140, Height: 30})
	f.run(m.Init())
	return f
}

// press sends a key and returns its command, not run.
func (f *wkFixture) press(k string) tea.Cmd {
	f.t.Helper()
	_, cmd := f.m.Update(tea.KeyPressMsg{Code: []rune(k)[0], Text: k})
	return cmd
}

// step runs cmd (it must return within 5 seconds) and gives its message to the model,
// returning the next command, not run.
func (f *wkFixture) step(cmd tea.Cmd) tea.Cmd {
	f.t.Helper()
	if cmd == nil {
		f.t.Fatal("no command")
	}
	done := make(chan tea.Msg, 1)
	go func() { done <- cmd() }()
	select {
	case msg := <-done:
		if msg == nil {
			return nil
		}
		_, next := f.m.Update(msg)
		return next
	case <-time.After(5 * time.Second):
		f.t.Fatal("command did not return")
		return nil
	}
}

// passkeys opens the passkeys (space w) and loads them.
func (f *wkFixture) passkeys() {
	f.t.Helper()
	f.key(" ", "w")
}

// receive opens the passkeys, presses a, and goes until the key is received; it returns the command
// that watches for an interruption (not run).
func (f *wkFixture) receive() tea.Cmd {
	f.t.Helper()
	f.passkeys() // loads the list
	if f.m.wk == nil {
		f.t.Fatalf("space w did not open the passkeys:\n%s", f.screen())
	}
	next := f.step(f.press("a")) // started: waits for the key
	if f.regr.started != 1 || f.prepared != 1 || len(f.opened) != 1 || f.opened[0] != f.reg.URL() {
		f.t.Fatalf("started %d, prepared %d, opened %q", f.regr.started, f.prepared, f.opened)
	}
	return f.step(next) // received
}

func TestWebKeysDisabledSaysHow(t *testing.T) {
	f := newWKFixture(t, false)
	f.passkeys()
	if f.m.wk != nil || !strings.Contains(f.m.status, "[web_approval] enabled = true") {
		t.Fatalf("wk %v, status %q", f.m.wk, f.m.status)
	}
	f.m.deps.WebApprovalOthersCanWrite = true
	f.passkeys()
	if !strings.Contains(f.m.status, "ほかの人が書ける") {
		t.Fatalf("status %q", f.m.status)
	}
	if f.regr.started != 0 {
		t.Fatal("a registration started")
	}
}

// The key received is saved only on y, after the browser had time to break in.
func TestWebKeysSavesOnlyOnYes(t *testing.T) {
	f := newWKFixture(t, true)
	if s := (func() string { f.passkeys(); return f.screen() })(); !strings.Contains(s, "登録した passkey はありません") {
		t.Fatalf("screen:\n%s", s)
	}
	f.key("esc")
	f.key("esc")
	f.receive()
	s := f.screen()
	for _, want := range []string{"鍵 5c71e0aa (iCloud キーチェーン (申告)) を受け付けました", "Touch ID", "n を押してください", "y 保存"} {
		if !strings.Contains(s, want) {
			t.Fatalf("screen lacks %q:\n%s", want, s)
		}
	}
	if f.creds.count() != 0 {
		t.Fatal("saved before y")
	}
	// y too soon: waits
	if cmd := f.press("y"); cmd != nil || f.creds.count() != 0 || !strings.Contains(f.m.wk.status, "秒後に y") {
		t.Fatalf("y too soon: %q", f.m.wk.status)
	}
	f.clock.add(webSettle)
	next := f.step(f.press("y")) // saved; the list is read again
	f.step(next)
	if f.creds.count() != 1 || f.creds.adds != 1 {
		t.Fatalf("saved %d", f.creds.count())
	}
	waitClosed(t, f.reg.closed)
	if s := f.screen(); !strings.Contains(s, "5c71e0aa") || !strings.Contains(s, "鍵 5c71e0aa を登録しました") {
		t.Fatalf("screen:\n%s", s)
	}
}

// n (and esc) drop the key received.
func TestWebKeysNoDiscards(t *testing.T) {
	for _, k := range []string{"n", "esc"} {
		f := newWKFixture(t, true)
		f.receive()
		f.clock.add(webSettle)
		var cmd tea.Cmd
		if k == "esc" {
			_, cmd = f.m.Update(tea.KeyPressMsg{Code: tea.KeyEscape})
		} else {
			cmd = f.press(k)
		}
		f.step(cmd)
		waitClosed(t, f.reg.closed)
		if f.m.wk == nil || f.m.wk.reg != nil || !strings.Contains(f.m.wk.status, "登録しませんでした") {
			t.Fatalf("%s: %+v", k, f.m.wk)
		}
		// y after it saves nothing
		f.run(f.press("y"))
		if f.creds.count() != 0 {
			t.Fatalf("%s: saved", k)
		}
	}
}

// A request breaking in after the key was received calls the registration off: y saves
// nothing, whether the interruption was seen before y or only by y.
func TestWebKeysInterruptedIsNotSaved(t *testing.T) {
	t.Run("seen before y", func(t *testing.T) {
		f := newWKFixture(t, true)
		watch := f.receive()
		close(f.reg.interrupted)
		f.step(f.step(watch)) // the interruption, then the stop
		if f.m.wk.reg != nil || !strings.Contains(f.m.wk.status, "ほかの要求が来たので登録を取り消しました") {
			t.Fatalf("status %q", f.m.wk.status)
		}
		f.clock.add(webSettle)
		f.run(f.press("y"))
		if f.creds.count() != 0 {
			t.Fatal("saved")
		}
	})
	t.Run("seen by y", func(t *testing.T) {
		f := newWKFixture(t, true)
		f.receive()
		close(f.reg.interrupted)
		f.clock.add(webSettle)
		f.step(f.step(f.press("y")))
		if f.creds.count() != 0 || !strings.Contains(f.m.wk.status, "ほかの要求が来たので") {
			t.Fatalf("saved %d, status %q", f.creds.count(), f.m.wk.status)
		}
	})
	t.Run("before the key", func(t *testing.T) {
		f := newWKFixture(t, true)
		f.reg.err = app.ErrWebRegistrationInterrupted
		f.receive()
		if f.m.wk.reg != nil || !strings.Contains(f.m.wk.status, "ほかの要求が来たので") {
			t.Fatalf("status %q", f.m.wk.status)
		}
	})
	t.Run("a refused check", func(t *testing.T) {
		f := newWKFixture(t, true)
		f.reg.err = errors.New("bad key")
		f.receive()
		if f.m.wk.reg != nil || !strings.Contains(f.m.wk.status, "登録しませんでした: bad key") {
			t.Fatalf("status %q", f.m.wk.status)
		}
	})
}

// A key that waited for y past app.WebRegistrationHold is said to have timed out (the
// server gave up on it), not to have been interrupted by another request.
func TestWebKeysHoldRunsOut(t *testing.T) {
	f := newWKFixture(t, true)
	watch := f.receive()
	f.clock.add(app.WebRegistrationHold)
	close(f.reg.interrupted)
	f.step(f.step(watch))
	want := i18n.Message(i18n.Ja, app.ErrWebRegistrationTimeout)
	if f.m.wk.reg != nil || !strings.Contains(f.m.wk.status, want) || strings.Contains(f.m.wk.status, "ほかの要求") {
		t.Fatalf("status %q, want %q", f.m.wk.status, want)
	}
	if f.creds.count() != 0 {
		t.Fatal("saved")
	}
}

// x removes the key under the cursor after y; the registered keys are excluded from a
// registration.
func TestWebKeysRemove(t *testing.T) {
	f := newWKFixture(t, true)
	f.creds.list = []webauthn.Credential{{ID: []byte{0x3a, 0x9f, 0x02, 0xc1}, CreatedAt: testNow}}
	f.passkeys()
	if s := f.screen(); !strings.Contains(s, "3a9f02c1") || !strings.Contains(s, "に登録") {
		t.Fatalf("screen:\n%s", s)
	}
	if cmd := f.press("x"); cmd != nil || !strings.Contains(f.screen(), "最後の 1 つ") {
		t.Fatalf("screen:\n%s", f.screen())
	}
	f.run(f.press("n"))
	if f.creds.count() != 1 {
		t.Fatal("removed on n")
	}
	f.press("x")
	if cmd := f.press("y"); cmd != nil || f.m.wk.ask == nil { // (a finger too quick: not read yet)
		t.Fatalf("y at once answered: %+v", f.m.wk)
	}
	f.clock.add(confirmSettle)
	f.step(f.step(f.press("y")))
	if f.creds.count() != 0 || !strings.Contains(f.m.wk.status, "鍵 3a9f02c1 を消しました") {
		t.Fatalf("count %d, status %q", f.creds.count(), f.m.wk.status)
	}
}

// Closing the screen while registering stops the registration's server.
func TestWebKeysCloseStopsTheServer(t *testing.T) {
	f := newWKFixture(t, true)
	f.passkeys()
	f.step(f.press("a")) // started
	_, cmd := f.m.Update(tea.KeyPressMsg{Code: tea.KeyEscape})
	f.step(cmd)
	waitClosed(t, f.reg.closed)
	_, _ = f.m.Update(tea.KeyPressMsg{Code: tea.KeyEscape})
	if f.m.wk != nil {
		t.Fatal("the screen did not close")
	}
}

func waitClosed(t *testing.T, ch <-chan struct{}) {
	t.Helper()
	select {
	case <-ch:
	case <-time.After(5 * time.Second):
		t.Fatal("not closed")
	}
}
