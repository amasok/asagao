package netlimit

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"
)

// ask sends one request (a POST of body, or a GET when nil) through a Transport over a pipe
// whose other end is served by serve, by the bubble's clock. It returns the answer's body,
// how long it took and the error.
func ask(t *testing.T, ctx context.Context, body []byte, serve func(c net.Conn, r *bufio.Reader)) (answer []byte, took time.Duration, err error) {
	t.Helper()
	base := &http.Transport{DialContext: func(context.Context, string, string) (net.Conn, error) {
		client, server := net.Pipe()
		go func() {
			defer server.Close()
			serve(server, bufio.NewReader(server))
		}()
		return client, nil
	}}
	defer base.CloseIdleConnections()
	hc := Client(&http.Client{Transport: base})
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://asana.example/x", nil)
	if body != nil {
		req, err = http.NewRequestWithContext(ctx, http.MethodPost, "http://asana.example/x", bytes.NewReader(body))
	}
	if err != nil {
		t.Fatal(err)
	}
	start := time.Now()
	resp, err := hc.Do(req)
	if err != nil {
		return nil, time.Since(start), err
	}
	defer resp.Body.Close()
	answer, err = io.ReadAll(resp.Body)
	return answer, time.Since(start), err
}

func readHeader(r *bufio.Reader) {
	for {
		if l, err := r.ReadString('\n'); err != nil || l == "\r\n" {
			return
		}
	}
}

// silent waits until the client closes the connection.
func silent(r *bufio.Reader) { _, _ = io.Copy(io.Discard, r) }

func wantStall(t *testing.T, err error) {
	t.Helper()
	var se *StallError
	var ne net.Error
	if !errors.As(err, &se) || !errors.As(err, &ne) || !ne.Timeout() || errors.Is(err, context.Canceled) {
		t.Fatalf("err = %#v, want a *StallError", err)
	}
}

func TestNoAnswer(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		_, took, err := ask(t, t.Context(), nil, func(_ net.Conn, r *bufio.Reader) { silent(r) })
		wantStall(t, err)
		if took != Stall {
			t.Errorf("gave up after %s", took)
		}
		var ue *url.Error
		if !errors.As(err, &ue) || !ue.Timeout() {
			t.Errorf("err = %v, want a *url.Error that timed out", err)
		}
	})
}

func TestAnswerStops(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		b, took, err := ask(t, t.Context(), nil, func(c net.Conn, r *bufio.Reader) {
			readHeader(r)
			_, _ = io.WriteString(c, "HTTP/1.1 200 OK\r\nContent-Length: 10\r\n\r\nabc")
			silent(r)
		})
		wantStall(t, err)
		if took != Stall || string(b) != "abc" {
			t.Errorf("%q after %s", b, took)
		}
	})
}

// An answer that keeps coming is read to its end, however long it takes.
func TestSlowAnswer(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		b, took, err := ask(t, t.Context(), nil, func(c net.Conn, r *bufio.Reader) {
			readHeader(r)
			time.Sleep(Stall - time.Second)
			_, _ = io.WriteString(c, "HTTP/1.1 200 OK\r\nContent-Length: 10\r\n\r\n")
			for range 10 {
				time.Sleep(Stall - time.Second)
				_, _ = io.WriteString(c, "x")
			}
		})
		if err != nil || len(b) != 10 || took < 10*(Stall-time.Second) {
			t.Fatalf("%q, %v after %s", b, err, took)
		}
	})
}

// A large body on a slow line is sent to its end, and what the system still holds of it
// when it was handed over is given time to arrive before the answer is missed.
func TestSlowUpload(t *testing.T) {
	const size = 8 << 20
	synctest.Test(t, func(t *testing.T) {
		b, took, err := ask(t, t.Context(), make([]byte, size), func(c net.Conn, r *bufio.Reader) {
			readHeader(r)
			for range size / (256 << 10) {
				time.Sleep(Stall / 2)
				if _, err := io.CopyN(io.Discard, r, 256<<10); err != nil {
					return
				}
			}
			time.Sleep(2 * Stall)
			_, _ = io.WriteString(c, "HTTP/1.1 200 OK\r\nContent-Length: 2\r\n\r\nok")
		})
		if err != nil || string(b) != "ok" || took < 10*Stall {
			t.Fatalf("%q, %v after %s", b, err, took)
		}
	})
}

func TestUploadStops(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		quit := make(chan struct{})
		defer close(quit)
		_, took, err := ask(t, t.Context(), make([]byte, 8<<20), func(_ net.Conn, r *bufio.Reader) {
			readHeader(r)
			_, _ = io.CopyN(io.Discard, r, 1<<20)
			<-quit // neither reads nor answers
		})
		wantStall(t, err)
		if took < Stall || took > Stall+onTheWay(maxInFlight) {
			t.Errorf("gave up after %s", took)
		}
	})
}

// A small write waits no longer than a read for its answer.
func TestNoAnswerToWrite(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		_, took, err := ask(t, t.Context(), []byte(`{"data":{}}`), func(_ net.Conn, r *bufio.Reader) { silent(r) })
		wantStall(t, err)
		if took > Stall+time.Second {
			t.Errorf("gave up after %s", took)
		}
	})
}

// The caller's own cancel and deadline are told as before.
func TestCallerStops(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithTimeout(t.Context(), time.Second)
		defer cancel()
		_, took, err := ask(t, ctx, nil, func(_ net.Conn, r *bufio.Reader) { silent(r) })
		if !errors.Is(err, context.DeadlineExceeded) || took != time.Second {
			t.Fatalf("%v after %s", err, took)
		}
	})
}

type pooled struct {
	http.RoundTripper
	closed int
}

func (p *pooled) CloseIdleConnections() { p.closed++ }

type hang struct{}

func (hang) RoundTrip(r *http.Request) (*http.Response, error) {
	<-r.Context().Done()
	return nil, r.Context().Err()
}

// mutable is a connection that can go silent: it stays open, and what is written is lost,
// or waits (stuck).
type mutable struct {
	net.Conn
	mute   *mute
	once   sync.Once
	closed chan struct{}
}

type mute struct {
	on    atomic.Bool
	stuck bool
}

func (c *mutable) Write(p []byte) (int, error) {
	if !c.mute.on.Load() {
		return c.Conn.Write(p)
	}
	if c.mute.stuck {
		<-c.closed
		return 0, net.ErrClosed
	}
	return len(p), nil
}

func (c *mutable) Close() error {
	c.once.Do(func() { close(c.closed) })
	return c.Conn.Close()
}

// After a request is given up on, the next one goes over a new connection, though the
// silent one is shared (HTTP/2) and was still in use: for a write, a read, several at the
// same time, and a client made anew.
func TestNextRequestLeavesSilentConnection(t *testing.T) {
	srv := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.Copy(io.Discard, r.Body)
		_, _ = io.WriteString(w, r.Proto)
	}))
	srv.EnableHTTP2 = true
	srv.StartTLS()
	defer srv.Close()

	for _, tc := range []struct {
		name string
		body []byte
		n    int
		// stuck: the connection takes nothing more (else what is written is lost).
		stuck bool
		anew  bool
	}{
		{name: "read", n: 1},
		{name: "write", body: []byte("a"), n: 1},
		{name: "stuck write", body: []byte("a"), n: 1, stuck: true},
		{name: "several", n: 4},
		{name: "several stuck", n: 4, stuck: true},
		{name: "default, client made anew", n: 1, anew: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var mu sync.Mutex
			quiet := &mute{stuck: tc.stuck} // of the connections made from now on
			var conns []net.Conn
			defer func() {
				mu.Lock()
				defer mu.Unlock()
				for _, c := range conns {
					c.Close()
				}
			}()
			base := srv.Client().Transport.(*http.Transport).Clone()
			base.DialContext = func(ctx context.Context, network, addr string) (net.Conn, error) {
				c, err := (&net.Dialer{}).DialContext(ctx, network, addr)
				if err != nil {
					return nil, err
				}
				mu.Lock()
				defer mu.Unlock()
				m := &mutable{Conn: c, mute: quiet, closed: make(chan struct{})}
				conns = append(conns, m)
				return m, nil
			}
			tr := &Transport{Base: base}
			if tc.anew {
				old := http.DefaultTransport
				http.DefaultTransport = base
				defer func() { http.DefaultTransport = old }()
				tr = &Transport{}
			}
			defer func() { tr.CloseIdleConnections() }()
			send := func(limit time.Duration) error {
				resp, err := (&http.Client{Transport: &limited{tr, limit}}).Post(srv.URL, "text/plain", bytes.NewReader(tc.body))
				if err != nil {
					return err
				}
				defer resp.Body.Close()
				if b, err := io.ReadAll(resp.Body); err != nil || string(b) != "HTTP/2.0" {
					return fmt.Errorf("answer %q, %v", b, err)
				}
				return nil
			}
			if err := send(Stall); err != nil {
				t.Fatal(err)
			}
			quiet.on.Store(true)
			errs := make(chan error, tc.n)
			for range tc.n {
				go func() { errs <- send(20 * time.Millisecond) }()
			}
			for range tc.n {
				wantStall(t, <-errs)
			}
			if tc.anew {
				tr = &Transport{}
			}
			mu.Lock()
			quiet = &mute{}
			mu.Unlock()
			if err := send(5 * time.Second); err != nil {
				t.Fatalf("the next request: %v", err)
			}
		})
	}
}

// limited sends through t with a limit of its own, sharing t's connections.
type limited struct {
	t     *Transport
	limit time.Duration
}

func (l *limited) RoundTrip(r *http.Request) (*http.Response, error) {
	return l.t.roundTrip(r, l.limit)
}

// A base that is not an *http.Transport is told to close what it can.
func TestStallDropsConnection(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		p := &pooled{RoundTripper: hang{}}
		_, err := Client(&http.Client{Transport: p}).Post("http://asana.example/x", "text/plain", strings.NewReader("a"))
		wantStall(t, err)
		if p.closed != 1 {
			t.Errorf("closed %d times", p.closed)
		}
	})
}
