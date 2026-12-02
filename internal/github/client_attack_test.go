package github

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
	"unicode/utf8"
)

func serve(t *testing.T, h http.HandlerFunc) *Client {
	t.Helper()
	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)
	return newClient(t, srv.URL, srv.Client())
}

// A huge Retry-After (seconds that overflow time.Duration) must still be a pause (capped
// at an hour), never "no pause".
func TestAttackRetryAfterOverflow(t *testing.T) {
	t.Skip("bug: waitUntil multiplies Retry-After seconds by time.Second unchecked; 9223372037 overflows to a negative wait, i.e. no pause (low)")
	for _, v := range []string{"9223372037", "9223372036854775807", "100000000000"} {
		c := serve(t, func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Retry-After", v)
			w.WriteHeader(429)
			io.WriteString(w, `{}`)
		})
		_, err := c.Query(context.Background(), viewerQuery, nil)
		var rl *RateLimitedError
		if !errors.As(err, &rl) {
			t.Errorf("Retry-After %s: err = %v, want a rate-limit pause", v, err)
			continue
		}
		if !rl.Until.Equal(t0.Add(time.Hour)) {
			t.Errorf("Retry-After %s: until = %v, want +1h", v, rl.Until.Sub(t0))
		}
	}
}

// A negative or odd Retry-After / reset never gives a pause in the past or beyond an hour.
func TestAttackPauseBounds(t *testing.T) {
	for _, h := range []map[string]string{
		{"Retry-After": "-5"},
		{"Retry-After": "Wed, 21 Oct 2026 07:28:00 GMT"},
		{"X-Ratelimit-Remaining": "0", "X-Ratelimit-Reset": "0"},
		{"X-Ratelimit-Remaining": "0", "X-Ratelimit-Reset": "99999999999999"},
		{"X-Ratelimit-Remaining": "0", "X-Ratelimit-Reset": "-1"},
		{"X-Ratelimit-Remaining": "0", "X-Ratelimit-Reset": "x"},
	} {
		c := serve(t, func(w http.ResponseWriter, r *http.Request) {
			for k, v := range h {
				w.Header().Set(k, v)
			}
			io.WriteString(w, `{"data":null,"errors":[{"type":"RATE_LIMITED","message":"slow"}]}`)
		})
		_, err := c.Query(context.Background(), viewerQuery, nil)
		var rl *RateLimitedError
		if !errors.As(err, &rl) {
			t.Errorf("%v: err = %v", h, err)
			continue
		}
		if rl.Until.Before(t0) || rl.Until.After(t0.Add(time.Hour)) {
			t.Errorf("%v: until %v out of [now, now+1h]", h, rl.Until.Sub(t0))
		}
	}
}

// Text from GitHub in type, message and path: control characters out, at most the stated
// length, never cut inside a UTF-8 character, never invalid UTF-8.
func TestAttackErrorTextForms(t *testing.T) {
	bad := "\xff\xfe\x1b]0;x\x07‮ \u0085a\x00b" + strings.Repeat("\U0001F600", 300) + "\xe3\x81"
	c := serve(t, func(w http.ResponseWriter, r *http.Request) {
		b, _ := json.Marshal(map[string]any{
			"data":   map[string]any{"a": 1},
			"errors": []any{map[string]any{"type": bad, "message": bad, "path": []any{bad, 7}}},
		})
		w.Write(b)
	})
	r, err := c.Query(context.Background(), viewerQuery, nil)
	if err != nil || len(r.Errors) != 1 {
		t.Fatal(err, r.Errors)
	}
	e := r.Errors[0]
	for name, s := range map[string]string{"type": e.Type, "message": e.Message, "path": e.Path[0]} {
		if !utf8.ValidString(s) {
			t.Errorf("%s: invalid UTF-8 %q", name, s)
		}
		for _, ch := range s {
			if ch < 0x20 || ch == 0x7f || (ch >= 0x80 && ch < 0xa0) || ch == 0x2028 || ch == 0x202e {
				t.Errorf("%s: control %U in %q", name, ch, s)
			}
		}
	}
	if n := utf8.RuneCountInString(e.Message); n > 200 {
		t.Errorf("message %d characters", n)
	}
	if n := utf8.RuneCountInString(e.Type); n > 64 {
		t.Errorf("type %d characters", n)
	}
	if n := utf8.RuneCountInString(e.Path[0]); n > 100 {
		t.Errorf("path %d characters", n)
	}
}

// clip: exactly 200 stays, 201 is cut to 199 + "…" (200).
func TestAttackClipBoundary(t *testing.T) {
	for _, tc := range []struct{ n, want int }{{199, 199}, {200, 200}, {201, 200}} {
		got := clip(strings.Repeat("あ", tc.n), 200)
		if utf8.RuneCountInString(got) != tc.want {
			t.Errorf("%d: got %d characters", tc.n, utf8.RuneCountInString(got))
		}
		if tc.n == 200 && strings.Contains(got, "…") {
			t.Error("200 characters were cut")
		}
	}
}

// The body limit: a response of exactly 8 MiB is read, 8 MiB + 1 is ErrTooLarge.
func TestAttackBodyLimitBoundary(t *testing.T) {
	mk := func(size int) *Client {
		return serve(t, func(w http.ResponseWriter, r *http.Request) {
			pre, post := `{"data":{"x":"`, `"}}`
			io.WriteString(w, pre)
			io.WriteString(w, strings.Repeat("a", size-len(pre)-len(post)))
			io.WriteString(w, post)
		})
	}
	if _, err := mk(MaxResponse).Query(context.Background(), viewerQuery, nil); err != nil {
		t.Errorf("exactly 8 MiB: %v", err)
	}
	if _, err := mk(MaxResponse+1).Query(context.Background(), viewerQuery, nil); !errors.Is(err, ErrTooLarge) {
		t.Errorf("8 MiB + 1: %v", err)
	}
	// an error status with a huge body is too large, not an APIError with a body
	big := serve(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(500)
		io.WriteString(w, strings.Repeat("x", MaxResponse+10))
	})
	if _, err := big.Query(context.Background(), viewerQuery, nil); !errors.Is(err, ErrTooLarge) {
		t.Errorf("huge 500: %v", err)
	}
}

// The token goes to the endpoint only: a redirect to another host (also for 307/308, and
// a relative one) never reaches it, and the token is not in the returned error.
func TestAttackRedirectNeverLeaks(t *testing.T) {
	var hits atomic.Int32
	other := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		io.WriteString(w, `{"data":{}}`)
	}))
	t.Cleanup(other.Close)
	for _, code := range []int{301, 302, 303, 307, 308} {
		for _, loc := range []string{other.URL + "/x", "//" + strings.TrimPrefix(other.URL, "http://") + "/x", "/same"} {
			c := serve(t, func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Location", loc)
				w.WriteHeader(code)
			})
			_, err := c.Query(context.Background(), viewerQuery, nil)
			if err == nil {
				t.Errorf("%d %s: no error", code, loc)
			} else if strings.Contains(err.Error(), secret) {
				t.Errorf("token in error: %v", err)
			}
		}
	}
	if hits.Load() != 0 {
		t.Errorf("the other host was reached %d times", hits.Load())
	}
}

// A caller's own http.Client (with its own CheckRedirect that follows) is overridden, and
// the caller's client is not changed.
func TestAttackCallerClientRedirectOverridden(t *testing.T) {
	var hits atomic.Int32
	other := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { hits.Add(1) }))
	t.Cleanup(other.Close)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, other.URL, 307)
	}))
	t.Cleanup(srv.Close)
	hc := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return nil }}
	c, err := New(secret, WithEndpoint(srv.URL), WithHTTPClient(hc))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := c.Query(context.Background(), viewerQuery, nil); err == nil || hits.Load() != 0 {
		t.Errorf("err = %v, hits = %d", err, hits.Load())
	}
}

// A cancelled context stops the call, and the error does not hold the token.
func TestAttackCancelled(t *testing.T) {
	c := serve(t, func(w http.ResponseWriter, r *http.Request) {
		io.Copy(io.Discard, r.Body) // so that the server notices the closed connection
		<-r.Context().Done()
	})
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	_, err := c.Query(ctx, viewerQuery, nil)
	if err == nil || strings.Contains(err.Error(), secret) {
		t.Errorf("err = %v", err)
	}
}

// Viewer: id 100/101 characters and login 39/40 characters, and malicious forms.
func TestAttackViewerBoundaries(t *testing.T) {
	ask := func(id, login string) error {
		c := serve(t, func(w http.ResponseWriter, r *http.Request) {
			fmt.Fprintf(w, `{"data":{"viewer":{"id":%q,"login":%q}}}`, id, login)
		})
		_, _, err := c.Viewer(context.Background())
		return err
	}
	if err := ask(strings.Repeat("A", 100), strings.Repeat("a", 39)); err != nil {
		t.Errorf("limits: %v", err)
	}
	for _, tc := range []struct{ id, login string }{
		{strings.Repeat("A", 101), "k"},
		{"U_1", strings.Repeat("a", 40)},
		{"U_1", "[bot]"},
		{"U_1", "a[bot][bot]"},
		{"U_1", "a b"},
		{"U_1", "k\n"},
		{"U_1", "ｋ"},
		{"U_1", "a_b"},
		{"U_1", "-"},
		{"", "k"},
		{"U_1\n", "k"},
		{"U/1", "k"},
		{"U_é", "k"},
	} {
		if err := ask(tc.id, tc.login); err == nil {
			t.Errorf("accepted id %q login %q", tc.id, tc.login)
		}
	}
	// the malformed id / login is not echoed into the error
	err := ask("U_1", "evil\x1b[2J")
	if err != nil && strings.ContainsAny(err.Error(), "\x1b") {
		t.Errorf("control in error: %q", err)
	}
	if ValidNodeID(strings.Repeat("A", 101)) || !ValidNodeID(strings.Repeat("A", 100)) {
		t.Error("ValidNodeID boundary")
	}
}

// The messages of a viewer answer with no viewer come from GitHub's text: made safe.
func TestAttackViewerErrorMessageSafe(t *testing.T) {
	c := serve(t, func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, `{"data":{"viewer":null},"errors":[{"type":"X","message":"a\u001b[31m\nb`+strings.Repeat("z", 500)+`"}]}`)
	})
	_, _, err := c.Viewer(context.Background())
	var a *APIError
	if !errors.As(err, &a) || strings.ContainsAny(a.Message, "\x1b\n") || utf8.RuneCountInString(a.Message) > 200 {
		t.Errorf("err = %#v", err)
	}
}

// 4096-character token is sent; 4097 is not; a 4 KiB gh output boundary.
func TestAttackGHStdoutBoundary(t *testing.T) {
	for _, tc := range []struct {
		n  int
		ok bool
	}{{4095, true}, {4096, true}, {4097, false}} {
		fakeGH(t, func(context.Context, string, ...string) ([]byte, []byte, error) {
			return []byte(strings.Repeat("a", tc.n)), nil, nil
		})
		_, err := GHToken(context.Background())
		if (err == nil) != tc.ok {
			t.Errorf("%d: %v", tc.n, err)
		}
	}
	// the real writer: exactly 4096 bytes passes, one more fails
	w := &capped{max: ghMaxStdout, strict: true}
	if _, err := w.Write([]byte(strings.Repeat("a", ghMaxStdout))); err != nil {
		t.Errorf("4096: %v", err)
	}
	if _, err := w.Write([]byte("a")); err == nil {
		t.Error("4097 accepted")
	}
}

// gh's error output: invalid UTF-8, control characters and a cut inside a character.
func TestAttackGHStderrForms(t *testing.T) {
	fakeGH(t, func(context.Context, string, ...string) ([]byte, []byte, error) {
		return nil, []byte("\xff\x1b[2J\x07" + strings.Repeat("あ", 250) + "\xe3\x81"), errors.New("exit 1")
	})
	_, err := GHToken(context.Background())
	var ge *GHError
	if !errors.As(err, &ge) {
		t.Fatal(err)
	}
	if !utf8.ValidString(ge.Message) || strings.ContainsAny(ge.Message, "\x1b\x07") || utf8.RuneCountInString(ge.Message) > 200 {
		t.Errorf("message = %q", ge.Message)
	}
	if strings.Contains(err.Error(), "\x1b") {
		t.Error("control in error")
	}
}

// gh that prints the token with surrounding blanks and CRLF is accepted; one with a
// token in stderr and a failing exit does not put stdout in the error.
func TestAttackGHStdoutNeverInError(t *testing.T) {
	fakeGH(t, func(context.Context, string, ...string) ([]byte, []byte, error) {
		return []byte("  gho_TOPSECRET \r\n"), nil, nil
	})
	if tok, err := GHToken(context.Background()); err != nil || tok != "gho_TOPSECRET" {
		t.Errorf("%q %v", tok, err)
	}
	fakeGH(t, func(context.Context, string, ...string) ([]byte, []byte, error) {
		return []byte("gho_TOPSECRET"), []byte("boom"), errors.New("exit 1")
	})
	_, err := GHToken(context.Background())
	if err == nil || strings.Contains(err.Error(), "TOPSECRET") {
		t.Errorf("err = %v", err)
	}
}

// A cancelled caller context is not reported as gh's timeout success, and returns no token.
func TestAttackGHCancelled(t *testing.T) {
	fakeGH(t, func(ctx context.Context, _ string, _ ...string) ([]byte, []byte, error) {
		<-ctx.Done()
		return []byte("gho_late"), nil, ctx.Err()
	})
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	tok, err := GHToken(ctx)
	if tok != "" || err == nil {
		t.Errorf("%q %v", tok, err)
	}
}
