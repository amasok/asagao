// Package netlimit gives up on an HTTP request that stopped making progress: a connection
// that stays open while the answer never comes. There is no limit on the whole request (as
// http.Client.Timeout is), which would cut a large attachment sent on a slow line.
package netlimit

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"sync"
	"time"
)

// Stall is how long a request may go without progress: until the connection is made and
// the next part of the body is taken, until the answer begins once the body was handed
// over, and until the next part of the answer's body.
const Stall = 60 * time.Second

// The body is "sent" once the system took it, not once it arrived: up to maxInFlight bytes
// may still be on their way. A line of slowestLine bytes per second is given the time to
// carry them, on top of Stall.
const (
	maxInFlight = 4 << 20
	slowestLine = 32 << 10
)

// Transport is Base with the limits. A request it gives up on fails with a *StallError,
// which does not say whether the server got the request.
type Transport struct {
	// Base sends the requests (nil: http.DefaultTransport, as it is at each request).
	Base http.RoundTripper
	// Limit replaces Stall (0: Stall); tests make it short.
	Limit time.Duration

	own route
}

// route is where the requests to a base go: the base itself, until one of them was given
// up on. An HTTP/2 connection is shared and stays open, and the next request would go into
// the same silence, so from then on they go to a copy of the base, with connections of its
// own. (Closing the idle ones is not enough: the connection still holds the request being
// canceled, or others.)
type route struct {
	mu   sync.Mutex
	base *http.Transport
	now  *http.Transport
}

// shared is the route of http.DefaultTransport, which all the clients made without a Base
// use: a client made anew does not go back to the silent connection.
var shared route

func (r *route) to(base *http.Transport) *http.Transport {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.base != base {
		r.base, r.now = base, base
	}
	return r.now
}

// leave makes the next requests go elsewhere than used, unless they do already. Those
// going on with used end there.
func (r *route) leave(used *http.Transport) {
	r.mu.Lock()
	if r.now == used {
		r.now = used.Clone()
	}
	r.mu.Unlock()
	used.CloseIdleConnections()
}

// Client is a copy of hc (nil: a client of its own) that sends through a Transport.
func Client(hc *http.Client) *http.Client {
	var c http.Client
	if hc != nil {
		c = *hc
	}
	c.Transport = &Transport{Base: c.Transport}
	return &c
}

// StallError is a request given up on after it made no progress for Limit. It is a
// net.Error that timed out. The server may have got the request, and acted on it.
type StallError struct{ Limit time.Duration }

func (e *StallError) Error() string {
	return fmt.Sprintf("no progress for %s (timeout)", e.Limit.Round(time.Millisecond))
}
func (e *StallError) Timeout() bool   { return true }
func (e *StallError) Temporary() bool { return true }

// base is what sends the next request, and leave what to call when that one was given up on.
func (t *Transport) base() (rt http.RoundTripper, leave func()) {
	base, r := t.Base, &t.own
	if base == nil {
		base, r = http.DefaultTransport, &shared
	}
	if ht, ok := base.(*http.Transport); ok {
		used := r.to(ht)
		return used, func() { r.leave(used) }
	}
	return base, func() { closeIdle(base) }
}

func closeIdle(rt http.RoundTripper) {
	if c, ok := rt.(interface{ CloseIdleConnections() }); ok {
		c.CloseIdleConnections()
	}
}

func (t *Transport) limit() time.Duration {
	if t.Limit > 0 {
		return t.Limit
	}
	return Stall
}

// CloseIdleConnections closes Base's (http.Client.CloseIdleConnections looks for it).
func (t *Transport) CloseIdleConnections() {
	rt, _ := t.base()
	closeIdle(rt)
}

// RoundTrip sends req with Base, and gives up on it when it stops making progress. The
// limit on the answer's body holds while the body is being read.
func (t *Transport) RoundTrip(req *http.Request) (*http.Response, error) {
	return t.roundTrip(req, t.limit())
}

func (t *Transport) roundTrip(req *http.Request, limit time.Duration) (*http.Response, error) {
	ctx, cancel := context.WithCancel(req.Context())
	w := newWatch(limit, cancel)
	r := req.WithContext(ctx)
	if req.Body != nil && req.Body != http.NoBody {
		r.Body = &sending{ReadCloser: req.Body, w: w}
		if get := req.GetBody; get != nil {
			r.GetBody = func() (io.ReadCloser, error) {
				b, err := get()
				if err != nil {
					return nil, err
				}
				return &sending{ReadCloser: b, w: w}, nil
			}
		}
	}
	base, leave := t.base()
	resp, err := base.RoundTrip(r)
	if stalled := w.stop(); stalled != nil {
		if resp != nil && resp.Body != nil {
			resp.Body.Close()
		}
		leave()
		return nil, stalled
	}
	if err != nil {
		cancel()
		return nil, err
	}
	resp.Body = &receiving{ReadCloser: resp.Body, limit: limit, leave: leave, cancel: cancel}
	return resp, nil
}

// watch cancels a request that makes no progress until its answer begins.
type watch struct {
	limit  time.Duration
	cancel context.CancelFunc

	mu       sync.Mutex
	timer    *time.Timer
	deadline time.Time
	sent     int64
	done     bool // the answer began, or the request failed
	stalled  bool
}

func newWatch(limit time.Duration, cancel context.CancelFunc) *watch {
	w := &watch{limit: limit, cancel: cancel, deadline: time.Now().Add(limit)}
	w.mu.Lock() // (check may run before timer is set)
	defer w.mu.Unlock()
	w.timer = time.AfterFunc(limit, w.check)
	return w
}

// progress notes that n more bytes of the body were taken.
func (w *watch) progress(n int) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.sent += int64(n)
	w.deadline = time.Now().Add(w.limit + onTheWay(w.sent))
}

// onTheWay is how long a slow line takes to carry what may still be in flight of sent bytes.
func onTheWay(sent int64) time.Duration {
	return time.Duration(min(sent, maxInFlight)) * time.Second / slowestLine
}

func (w *watch) check() {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.done {
		return
	}
	if left := time.Until(w.deadline); left > 0 {
		w.timer.Reset(left)
		return
	}
	w.stalled = true
	w.cancel()
}

// stop ends the watch, and returns the error of a request it had canceled.
func (w *watch) stop() error {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.done = true
	w.timer.Stop()
	if w.stalled {
		return &StallError{Limit: w.limit + onTheWay(w.sent)}
	}
	return nil
}

// sending is a request's body, telling w how it goes.
type sending struct {
	io.ReadCloser
	w *watch
}

func (b *sending) Read(p []byte) (int, error) {
	n, err := b.ReadCloser.Read(p)
	b.w.progress(n)
	return n, err
}

// receiving is an answer's body: a read of it that waits longer than the limit fails.
type receiving struct {
	io.ReadCloser
	limit  time.Duration
	leave  func()
	cancel context.CancelFunc

	mu      sync.Mutex
	stalled bool
}

func (b *receiving) Read(p []byte) (int, error) {
	timer := time.AfterFunc(b.limit, func() {
		b.mu.Lock()
		b.stalled = true
		b.mu.Unlock()
		b.cancel()
	})
	n, err := b.ReadCloser.Read(p)
	timer.Stop()
	if err == nil || err == io.EOF {
		return n, err
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.stalled {
		b.leave()
		return n, &StallError{Limit: b.limit}
	}
	return n, err
}

func (b *receiving) Close() error {
	err := b.ReadCloser.Close()
	b.cancel()
	return err
}
