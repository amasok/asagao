package fakehttp

import (
	"bytes"
	"io"
	"net"
	"net/http"
	"slices"
	"strconv"
	"sync"
	"syscall"
)

// Faults is a transport to a fake service on which one chosen request fails: what a test
// of every way a send may fail goes through. The requests are counted as the client sends
// them (the count starts at 1), so a test can name the one to fail; the others reach the
// server as they are. Without one chosen (Arm), nothing fails.
type Faults struct {
	next http.RoundTripper

	mu    sync.Mutex
	sent  []string
	at    int
	fault Fault
	fired string // the request the fault was of ("": not yet)
	down  bool
}

// Fault answers request r instead of the service: do sends it there (at most once), as
// the transport would.
type Fault func(r *http.Request, do func() (*http.Response, error)) (*http.Response, error)

// NewFaults gives a transport to s on which nothing fails yet.
func NewFaults(s *Server) *Faults { return &Faults{next: s.Client().Transport} }

// Client is an *http.Client on f.
func (f *Faults) Client() *http.Client { return &http.Client{Transport: f} }

// Arm has the request at (1: the next one) fail with fault, once, and counts from there.
func (f *Faults) Arm(at int, fault Fault) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.sent, f.at, f.fault, f.fired = nil, at, fault, ""
}

// Down has every request refused from now on (true), or not any more.
func (f *Faults) Down(down bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.down = down
}

// Fired is the request the fault armed last was of ("METHOD path"), "" when there were not
// that many requests.
func (f *Faults) Fired() string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.fired
}

// Sent is the requests since Arm ("METHOD path"), in order.
func (f *Faults) Sent() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.sent)
}

// RoundTrip implements http.RoundTripper.
func (f *Faults) RoundTrip(r *http.Request) (*http.Response, error) {
	f.mu.Lock()
	name := r.Method + " " + r.URL.Path
	f.sent = append(f.sent, name)
	var fault Fault
	switch {
	case f.down:
		fault = Refused
	case f.fault != nil && len(f.sent) == f.at:
		fault, f.fired = f.fault, name
	}
	f.mu.Unlock()
	if fault == nil {
		return f.next.RoundTrip(r)
	}
	return fault(r, func() (*http.Response, error) { return f.next.RoundTrip(r) })
}

// discard reads r's body, as a request that left does.
func discard(r *http.Request) {
	if r.Body != nil {
		_, _ = io.Copy(io.Discard, r.Body)
		_ = r.Body.Close()
	}
}

// Refused: no connection could be made; the request never left.
func Refused(r *http.Request, _ func() (*http.Response, error)) (*http.Response, error) {
	if r.Body != nil {
		_ = r.Body.Close()
	}
	return nil, &net.OpError{Op: "dial", Net: "tcp", Err: syscall.ECONNREFUSED}
}

// Dropped: the connection went before the request reached the service, which the client
// cannot tell from Lost.
func Dropped(r *http.Request, _ func() (*http.Response, error)) (*http.Response, error) {
	discard(r)
	return nil, &net.OpError{Op: "read", Net: "tcp", Err: syscall.ECONNRESET}
}

// Lost: the service did what was asked, and the connection went before its answer.
func Lost(_ *http.Request, do func() (*http.Response, error)) (*http.Response, error) {
	resp, err := do()
	if err != nil {
		return nil, err
	}
	_, _ = io.Copy(io.Discard, resp.Body)
	_ = resp.Body.Close()
	return nil, io.EOF // what http.Transport gives when the server closes without an answer
}

// Cut: the service did what was asked, and its answer stops half way.
func Cut(_ *http.Request, do func() (*http.Response, error)) (*http.Response, error) {
	resp, err := do()
	if err != nil {
		return nil, err
	}
	b, err := io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	if err != nil {
		return nil, err
	}
	resp.Body = io.NopCloser(io.MultiReader(bytes.NewReader(b[:len(b)/2]), cutReader{}))
	return resp, nil
}

// cutReader is where a body cut short ends.
type cutReader struct{}

func (cutReader) Read([]byte) (int, error) { return 0, io.ErrUnexpectedEOF }

// Status: the service answers status (with body, and Retry-After when after is set) and
// does nothing.
func Status(status int, body string, after int) Fault {
	return func(r *http.Request, _ func() (*http.Response, error)) (*http.Response, error) {
		discard(r)
		return answer(r, status, body, after), nil
	}
}

// StatusDone: the service did what was asked, and answers status all the same (a proxy
// that gave up waiting for it).
func StatusDone(status int, body string) Fault {
	return func(r *http.Request, do func() (*http.Response, error)) (*http.Response, error) {
		if _, err := Lost(r, do); err != io.EOF {
			return nil, err
		}
		return answer(r, status, body, 0), nil
	}
}

func answer(r *http.Request, status int, body string, after int) *http.Response {
	h := http.Header{"Content-Type": {"application/json"}}
	if after > 0 {
		h.Set("Retry-After", strconv.Itoa(after))
	}
	return &http.Response{StatusCode: status, Status: strconv.Itoa(status) + " " + http.StatusText(status), Proto: "HTTP/1.1",
		ProtoMajor: 1, ProtoMinor: 1, Header: h, ContentLength: int64(len(body)), Body: io.NopCloser(bytes.NewReader([]byte(body))), Request: r}
}
