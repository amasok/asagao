// Package asana is a thin client for the Asana REST API (only the endpoints asagao uses).
package asana

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"github.com/amasok/asagao/internal/asana/model"
)

const DefaultBaseURL = "https://app.asana.com/api/1.0"

type Client struct {
	BaseURL    string
	HTTP       *http.Client // must add the Authorization header and give up on a silent connection (auth.Source.Client)
	MaxRetries int
	// MaxRetryDelay caps the wait before a retry, including one asked for by Retry-After
	// (0: no cap). An interactive check sets it so that it does not keep the user waiting.
	MaxRetryDelay time.Duration
	// OnRetry, if set, is called before waiting to retry a request that got status.
	OnRetry func(status int, wait time.Duration)
	// Limiter, if set, paces the requests: its Wait is called before each HTTP request
	// (each retry and each upload too; a POST /batch waits once per action in it, as Asana
	// counts each of them against the rate limit), so that a long run (a full sync, scripts/realcheck)
	// stays under Asana's rate limit instead of running into 429s. Nil: no pacing, the
	// requests go out as fast as they are made (the default). *rate.Limiter of
	// golang.org/x/time/rate satisfies it.
	Limiter Limiter
	// AuthHint tells the user how to fix a 401 (e.g. how to log in again); it is added to
	// the message of 401 errors.
	AuthHint string
	// plainTasks: Asana refused the optional task fields; request tasks without them.
	plainTasks atomic.Bool
	// noCustomTypes: Asana refused the custom task type fields (#59) but not the other
	// optional ones; request tasks without those only.
	noCustomTypes atomic.Bool
	// sleep is replaced in tests.
	sleep func(context.Context, time.Duration) error
	// maxResponse replaces MaxResponse in tests (0: MaxResponse).
	maxResponse int64
	// clockOffset is Asana's clock minus ours in nanoseconds, from the Date header of the
	// latest response (0 until one arrived, or when the difference is within noise).
	clockOffset atomic.Int64
	clockKnown  atomic.Bool // a response with a Date header has arrived
	// requests counts the HTTP requests sent (each retry too), for Requests.
	requests atomic.Int64
}

// Limiter paces requests: Wait blocks until one more request may be sent, or returns an
// error (for example ctx's) when it should not be sent at all.
type Limiter interface {
	Wait(ctx context.Context) error
}

// LimiterError is the error of a request that was not sent because Limiter's Wait failed
// (ctx canceled, or *rate.Limiter's "would exceed context deadline", which does not wrap
// ctx's error). It unwraps to Wait's error, and says by RequestNotSent that nothing reached
// Asana, so the sync engine leaves the entry to be sent later instead of marking it failed
// or checking a create against Asana (as for auth.TokenError).
type LimiterError struct{ Err error }

func (e *LimiterError) Error() string { return "asana: rate limiter: " + e.Err.Error() }
func (e *LimiterError) Unwrap() error { return e.Err }

// RequestNotSent reports that the request did not reach Asana.
func (e *LimiterError) RequestNotSent() bool { return true }

// pace waits for c.Limiter, if one is set, cost times before the request method u is
// sent. A failed Wait is returned as a *url.Error holding a *LimiterError, like the errors
// of http.Client.Do: a network error, and one that says the request was not sent.
func (c *Client) pace(ctx context.Context, method, u string, cost int) error {
	if c.Limiter == nil {
		return nil
	}
	for range max(cost, 1) {
		if err := c.Limiter.Wait(ctx); err != nil {
			return &url.Error{Op: method, URL: u, Err: &LimiterError{Err: err}}
		}
	}
	return nil
}

// requestCost is how many requests Asana counts for sending body to path: one for each
// action of a POST /batch, else one.
func requestCost(path string, body any) int {
	if path != batchPath {
		return 1
	}
	if m, ok := body.(map[string]any); ok {
		if acts, ok := m["actions"].([]batchAction); ok && len(acts) > 0 {
			return len(acts)
		}
	}
	return 1
}

// Requests is how many HTTP requests the client has sent to Asana (each retry counts), to
// show what a sync cost (#54).
func (c *Client) Requests() int64 { return c.requests.Load() }

// minClockOffset is the smallest difference between Asana's clock and ours that
// ClockOffset reports. The Date header has a resolution of one second and the response
// takes a moment to arrive, so smaller differences are noise.
const minClockOffset = 5 * time.Second

// ClockOffset returns how far Asana's clock is ahead of this machine's (negative when it
// is behind), measured from the Date header of the latest response. Times compared with
// Asana's timestamps (created_at, modified_since) are corrected by it, so a wrong PC clock
// does not make asagao miss what it created or changed. It is 0 before any response.
func (c *Client) ClockOffset() time.Duration {
	return time.Duration(c.clockOffset.Load())
}

// ClockKnown reports whether ClockOffset has been measured (a response with a valid Date
// header has arrived).
func (c *Client) ClockKnown() bool { return c.clockKnown.Load() }

// observeDate records the clock offset from a response's Date header.
func (c *Client) observeDate(h http.Header, received time.Time) {
	server, err := http.ParseTime(h.Get("Date"))
	if err != nil {
		return
	}
	// The header is truncated to the second: on average Asana's clock is half a second later.
	off := server.Add(500 * time.Millisecond).Sub(received)
	if off > -minClockOffset && off < minClockOffset {
		off = 0
	}
	c.clockOffset.Store(int64(off))
	c.clockKnown.Store(true)
}

func NewClient(httpClient *http.Client) *Client {
	return &Client{BaseURL: DefaultBaseURL, HTTP: httpClient, MaxRetries: 5}
}

// IsUnauthorized reports whether Asana rejected the token (model.IsUnauthorized).
func IsUnauthorized(err error) bool { return model.IsUnauthorized(err) }

// newError builds the error for a >= 400 response with body b.
func (c *Client) newError(status int, b []byte) *Error {
	e := &Error{Status: status}
	_ = json.Unmarshal(b, e)
	if status == http.StatusUnauthorized {
		e.Hint = c.AuthHint
	}
	return e
}

// IsPaymentRequired reports whether the endpoint needs a paid Asana plan (model.IsPaymentRequired).
func IsPaymentRequired(err error) bool { return model.IsPaymentRequired(err) }

type envelope struct {
	Data     json.RawMessage `json:"data"`
	Sync     string          `json:"sync"`     // GET /events
	HasMore  bool            `json:"has_more"` // GET /events
	NextPage *struct {
		Offset string `json:"offset"`
	} `json:"next_page"`
}

// do sends one request and decodes the "data" field into out. It retries on 429, and on
// 5xx for idempotent methods (see retryable).
func (c *Client) do(ctx context.Context, method, path string, q url.Values, body, out any) (*envelope, error) {
	return c.doWith(ctx, method, path, q, body, out, func(status int) bool {
		return retryable(method, status) || (path == batchPath && status >= 500)
	})
}

// doWith is do with its own choice of the statuses to retry.
func (c *Client) doWith(ctx context.Context, method, path string, q url.Values, body, out any, retry func(status int) bool) (*envelope, error) {
	u := c.BaseURL + path
	if len(q) > 0 {
		u += "?" + q.Encode()
	}
	var payload []byte
	if body != nil {
		var err error
		if payload, err = json.Marshal(map[string]any{"data": body}); err != nil {
			return nil, err
		}
		// Issue #107: the ids of a direct write's body (and of a batch's actions) are
		// Asana's, as those of its path (send).
		if err := model.CheckAsanaBody(payload); err != nil {
			return nil, err
		}
	}
	rep, err := c.send(ctx, method, u, payload, requestCost(path, body), retry, c.checkAsanaURL)
	if err != nil {
		return nil, err
	}
	if err := redirected(method, u, rep.status); err != nil {
		return nil, err
	}
	if rep.status >= 400 {
		return nil, c.newError(rep.status, rep.body)
	}
	var env envelope
	if err := json.Unmarshal(rep.body, &env); err != nil {
		return nil, fmt.Errorf("asana: decode response: %w", err)
	}
	if out != nil && len(env.Data) > 0 {
		if err := json.Unmarshal(env.Data, out); err != nil {
			return nil, fmt.Errorf("asana: decode data: %w", err)
		}
	}
	return &env, nil
}

// checkAsanaURL checks the ids of u, a URL under BaseURL (model.CheckAsanaPath): its path
// is looked at below BaseURL, whose own path ("/api/1.0") is not an id.
func (c *Client) checkAsanaURL(u string) error { return model.CheckAsanaPath(c.belowBase(u)) }

// belowBase is u without BaseURL (u itself when it is not under it).
func (c *Client) belowBase(u string) string {
	if rest, ok := strings.CutPrefix(u, strings.TrimSuffix(c.BaseURL, "/")); ok {
		return rest
	}
	return u
}

// roundTrip sends req with c.HTTP, following no redirect: the token and the body would go
// with it to wherever it points (Asana's API sends none). The response is the redirect's.
func (c *Client) roundTrip(req *http.Request) (*http.Response, error) {
	hc := http.Client{}
	if c.HTTP != nil {
		hc = *c.HTTP
	}
	hc.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	c.requests.Add(1)
	return hc.Do(req)
}

// redirected is the error of a response to method u with a 3xx status, else nil. It is a
// *url.Error, as when Asana cannot be reached: something in between answered, so the sync
// engine keeps the change for the next push.
func redirected(method, u string, status int) error {
	if status < 300 || status >= 400 {
		return nil
	}
	return &url.Error{Op: method, URL: u, Err: fmt.Errorf("%w (%d)", model.ErrRedirect, status)}
}

// MaxResponse is the most of a response that is read, far above what Asana sends: a page
// of 100 tasks with the longest descriptions is some tens of MiB.
const MaxResponse = 128 << 20

// readBody reads the body of resp. One longer than the limit is model.ErrTooLarge and
// nothing of it is used; that of a redirect or an error (>= 300) that is too long or cannot
// be read is left out, as its status says enough. Another that stopped coming (a timeout),
// or whose connection went before its end, is a *url.Error, as when no answer begins
// (http.Client.Do): Asana could not be reached, which says nothing of what was asked. The
// second is model.ErrAnswerCut too.
func (c *Client) readBody(method, u string, resp *http.Response) ([]byte, error) {
	limit := c.maxResponse
	if limit == 0 {
		limit = MaxResponse
	}
	b, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	switch {
	case err == nil && int64(len(b)) <= limit:
		return b, nil
	case resp.StatusCode >= 300:
		return nil, nil
	case err != nil:
		var ne net.Error
		if !errors.Is(err, context.Canceled) && (!errors.As(err, &ne) || !ne.Timeout()) {
			err = fmt.Errorf("%w: %w", model.ErrAnswerCut, err)
		}
		return nil, &url.Error{Op: method, URL: u, Err: err}
	}
	return nil, model.ErrTooLarge
}

// reply is a response as it arrived: its status and body.
type reply struct {
	status int
	body   []byte
}

// send sends one request to u and returns the response, retrying (at most
// MaxRetries times, after retryDelay) while retry says the status may be retried. Each
// attempt first waits for Limiter cost times (see requestCost). check is the last guard
// of Issues #99 and #107, run on u before anything is sent: only Asana gids reach Asana,
// whatever asked (a local-only gid, or an id of another service, never does).
func (c *Client) send(ctx context.Context, method, u string, payload []byte, cost int, retry func(status int) bool, check func(u string) error) (*reply, error) {
	if err := check(u); err != nil {
		return nil, err
	}
	for attempt := 0; ; attempt++ {
		var rd io.Reader
		if payload != nil {
			rd = bytes.NewReader(payload)
		}
		req, err := http.NewRequestWithContext(ctx, method, u, rd)
		if err != nil {
			return nil, err
		}
		req.Header.Set("Accept", "application/json")
		if payload != nil {
			req.Header.Set("Content-Type", "application/json")
		}
		if err := c.pace(ctx, method, u, cost); err != nil {
			return nil, err
		}
		resp, err := c.roundTrip(req)
		if err != nil {
			return nil, err
		}
		c.observeDate(resp.Header, time.Now())
		b, err := c.readBody(method, u, resp)
		resp.Body.Close()
		if err != nil {
			return nil, err
		}

		if retry(resp.StatusCode) && attempt < c.MaxRetries {
			d := retryDelay(resp, attempt)
			if c.MaxRetryDelay > 0 && d > c.MaxRetryDelay {
				d = c.MaxRetryDelay
			}
			if c.OnRetry != nil {
				c.OnRetry(resp.StatusCode, d)
			}
			if err := c.wait(ctx, d); err != nil {
				return nil, err
			}
			continue
		}
		return &reply{status: resp.StatusCode, body: b}, nil
	}
}

// retryable reports whether a response may be retried. 429 means the request was not
// processed. A 5xx to a POST (create, add comment, ...) may have been applied anyway, so
// repeating it could duplicate the change; only idempotent methods are retried then.
func retryable(method string, status int) bool {
	if status == http.StatusTooManyRequests {
		return true
	}
	return status >= 500 && method != http.MethodPost
}

// maxRetryAfter is the longest Retry-After taken as it is; a larger (or negative, or
// unreadable) value is ignored for the usual backoff.
const maxRetryAfter = 24 * time.Hour

func retryDelay(resp *http.Response, attempt int) time.Duration {
	if s := resp.Header.Get("Retry-After"); s != "" {
		if n, err := strconv.Atoi(s); err == nil && n >= 0 && n <= int(maxRetryAfter/time.Second) {
			return time.Duration(n) * time.Second
		}
	}
	return time.Duration(1<<attempt) * time.Second
}

func (c *Client) wait(ctx context.Context, d time.Duration) error {
	if c.sleep != nil {
		return c.sleep(ctx, d)
	}
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-t.C:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (c *Client) get(ctx context.Context, path string, q url.Values, out any) error {
	_, err := c.do(ctx, http.MethodGet, path, q, nil, out)
	return err
}

// list fetches every page of a collection endpoint.
func list[T any](ctx context.Context, c *Client, path string, q url.Values) ([]T, error) {
	q = cloneValues(q)
	q.Set("limit", "100")
	var all []T
	for {
		var page []T
		env, err := c.do(ctx, http.MethodGet, path, q, nil, &page)
		if err != nil {
			return nil, err
		}
		all = append(all, page...)
		if env.NextPage == nil || env.NextPage.Offset == "" {
			return all, nil
		}
		q.Set("offset", env.NextPage.Offset)
	}
}

func cloneValues(q url.Values) url.Values {
	out := url.Values{}
	for k, v := range q {
		out[k] = append([]string(nil), v...)
	}
	return out
}
