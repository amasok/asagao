// Package github is asagao's client of GitHub's GraphQL API (Issue #104). It only reads:
// the queries are fixed strings, with every value passed as a GraphQL variable. The token
// is sent to Endpoint only (redirects are refused), never written to an error, and the
// texts GitHub sends back in errors are made terminal-safe and cut short.
package github

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/amasok/asagao/internal/github/model"
	"github.com/amasok/asagao/internal/termsafe"
)

// Endpoint is GitHub's GraphQL API, the only place the token is sent to. It is not
// configurable: only the tests point a client elsewhere (WithEndpoint).
const Endpoint = "https://api.github.com/graphql"

// MaxResponse is the most of a response that is read: a longer one is an error.
const MaxResponse = 8 << 20

// maxMessage is the most characters of a text from GitHub (or gh) put in an error.
const maxMessage = 200

// The rate-limit pauses (design 4 章): at most an hour; five minutes when GitHub gives no
// time.
const (
	maxPause     = time.Hour
	defaultPause = 5 * time.Minute
)

var (
	// ErrUnauthorized is a 401: the token is wrong, expired or revoked (model's).
	ErrUnauthorized = model.ErrUnauthorized
	// ErrTooLarge is a response longer than MaxResponse.
	ErrTooLarge = errors.New("github: the response is too large")
	// ErrBadToken is a token that cannot be sent (empty, or with spaces or control
	// characters).
	ErrBadToken = errors.New("github: the token is empty or malformed")
)

// RateLimitedError is GitHub asking to wait until Until (model's).
type RateLimitedError = model.RateLimitedError

// APIError is another answer that is not a success: an HTTP status, or GraphQL errors
// with no data. Message is GitHub's text, terminal-safe and at most 200 characters; Type
// and Path are those of the first GraphQL error, when there was one (INSUFFICIENT_SCOPES,
// FORBIDDEN, NOT_FOUND: Issue #105 tells them apart).
type APIError struct {
	Status  int
	Message string
	Type    string
	Path    []string
	// Refused: GitHub answered and refused what was asked (Answered).
	Refused bool
}

func (e *APIError) Error() string {
	if e.Message == "" {
		return fmt.Sprintf("github: HTTP %d", e.Status)
	}
	return fmt.Sprintf("github: HTTP %d: %s", e.Status, e.Message)
}

// Temporary reports whether trying again later may work (a 5xx).
func (e *APIError) Temporary() bool { return e.Status >= 500 }

// GraphQLError is one of the "errors" of an answer. Its texts are terminal-safe and cut.
type GraphQLError struct {
	Type    string
	Message string
	Path    []string
}

// RateLimit is what the answer said of the points left (rateLimit in the query, else the
// x-ratelimit-* headers). Zero when it said nothing.
type RateLimit = model.Rate

// Response is a successful answer: its data (to decode by the caller), the GraphQL errors
// that came with it (a partial answer: a repository not found, for example) and the rate
// limit.
type Response struct {
	Data   json.RawMessage
	Errors []GraphQLError
	Rate   RateLimit
	// Date is GitHub's time of the answer (its Date header; zero when it gave none): what a
	// send that may have made something compares GitHub's times with, not this computer's
	// clock (Issue #106, design 8 章).
	Date time.Time
}

// Client asks GitHub's GraphQL API with one token.
type Client struct {
	endpoint string
	http     *http.Client
	token    string
	now      func() time.Time
}

// Option changes a new client.
type Option func(*Client)

// WithEndpoint points the client at url instead of Endpoint. For the tests only (a fake
// GitHub): the entry points cannot reach it (archtest).
func WithEndpoint(url string) Option { return func(c *Client) { c.endpoint = url } }

// WithHTTPClient sends through hc (its transport and timeout); redirects are still refused.
func WithHTTPClient(hc *http.Client) Option {
	return func(c *Client) {
		cp := *hc
		c.http = &cp
	}
}

// WithClock sets the clock the rate-limit pauses are counted from.
func WithClock(now func() time.Time) Option { return func(c *Client) { c.now = now } }

// New is a client sending token. A token that cannot be sent is ErrBadToken.
func New(token string, opts ...Option) (*Client, error) {
	if !validToken(token) {
		return nil, ErrBadToken
	}
	c := &Client{endpoint: Endpoint, http: &http.Client{Timeout: 60 * time.Second}, token: token, now: time.Now}
	for _, o := range opts {
		o(c)
	}
	// Never follow a redirect: the token is for Endpoint only, and a redirect from the API
	// is not something asagao expects.
	c.http.CheckRedirect = func(*http.Request, []*http.Request) error {
		return errors.New("github: redirect refused")
	}
	return c, nil
}

// validToken: 1-4096 printable ASCII characters without spaces (what a PAT or gh's token is).
func validToken(t string) bool {
	if t == "" || len(t) > 4096 {
		return false
	}
	for i := 0; i < len(t); i++ {
		if t[i] <= ' ' || t[i] >= 0x7f {
			return false
		}
	}
	return true
}

// Query sends query (a fixed document) with vars and returns the answer. The errors are
// ErrUnauthorized, *RateLimitedError, *APIError (an HTTP status, or errors without data),
// ErrTooLarge, or the transport's. GraphQL errors that came with data are in the Response.
func (c *Client) Query(ctx context.Context, query string, vars map[string]any) (Response, error) {
	if vars == nil {
		vars = map[string]any{}
	}
	body, err := json.Marshal(struct {
		Query     string         `json:"query"`
		Variables map[string]any `json:"variables"`
	}{query, vars})
	if err != nil {
		return Response{}, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.endpoint, bytes.NewReader(body))
	if err != nil {
		return Response{}, err
	}
	req.Header.Set("Authorization", "bearer "+c.token)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", "asagao")
	req.Header.Set("X-Github-Next-Global-ID", "1")
	resp, err := c.http.Do(req)
	if err != nil {
		return Response{}, err
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, MaxResponse+1))
	if err != nil {
		return Response{}, err
	}
	if len(raw) > MaxResponse {
		return Response{}, ErrTooLarge
	}
	return c.answer(resp, raw)
}

func (c *Client) answer(resp *http.Response, raw []byte) (Response, error) {
	var body struct {
		Data   json.RawMessage `json:"data"`
		Errors []struct {
			Type    string `json:"type"`
			Message string `json:"message"`
			Path    []any  `json:"path"`
		} `json:"errors"`
		Message string `json:"message"` // the REST-style error of a non-GraphQL answer
	}
	decodeErr := json.Unmarshal(raw, &body)
	switch {
	case resp.StatusCode == http.StatusUnauthorized:
		return Response{}, ErrUnauthorized
	case resp.StatusCode == http.StatusForbidden || resp.StatusCode == http.StatusTooManyRequests:
		if until, ok := c.waitUntil(resp.Header, false); ok {
			return Response{}, &RateLimitedError{Until: until}
		}
	}
	var errs []GraphQLError
	for _, e := range body.Errors {
		ge := GraphQLError{Type: c.clip(e.Type, 64), Message: c.clip(e.Message, maxMessage)}
		for _, p := range e.Path {
			switch v := p.(type) {
			case string:
				ge.Path = append(ge.Path, c.clip(v, 100))
			case float64:
				ge.Path = append(ge.Path, strconv.Itoa(int(v)))
			}
		}
		if ge.Type == "RATE_LIMITED" {
			until, _ := c.waitUntil(resp.Header, true)
			return Response{}, &RateLimitedError{Until: until}
		}
		errs = append(errs, ge)
	}
	first := GraphQLError{}
	if len(errs) > 0 {
		first = errs[0]
	}
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		msg := body.Message
		if msg == "" {
			msg = first.Message
		}
		return Response{}, &APIError{Status: resp.StatusCode, Message: c.clip(msg, maxMessage), Type: first.Type, Path: first.Path,
			Refused: resp.StatusCode >= 400 && resp.StatusCode < 500}
	}
	if decodeErr != nil {
		return Response{}, &APIError{Status: resp.StatusCode, Message: "the answer is not JSON"}
	}
	if len(body.Data) == 0 || string(body.Data) == "null" {
		msg := "no data"
		if len(errs) > 0 {
			msg = first.Message
		}
		return Response{}, &APIError{Status: resp.StatusCode, Message: msg, Type: first.Type, Path: first.Path, Refused: len(errs) > 0}
	}
	date, _ := http.ParseTime(resp.Header.Get("Date"))
	return Response{Data: body.Data, Errors: errs, Rate: c.rateOf(body.Data, resp.Header), Date: date}, nil
}

// waitUntil reads how long GitHub asks to wait: Retry-After (seconds), else
// x-ratelimit-reset (a Unix time) when x-ratelimit-remaining is 0, capped at an hour.
// With orDefault, no time is five minutes; without it, no time is no wait (false).
func (c *Client) waitUntil(h http.Header, orDefault bool) (time.Time, bool) {
	now := c.now()
	var until time.Time
	if s, err := strconv.ParseInt(strings.TrimSpace(h.Get("Retry-After")), 10, 64); err == nil && s >= 0 {
		s = min(s, int64(maxPause/time.Second)) // capped before multiplying: no overflow
		until = now.Add(time.Duration(s) * time.Second)
	} else if h.Get("X-Ratelimit-Remaining") == "0" {
		if r, err := strconv.ParseInt(strings.TrimSpace(h.Get("X-Ratelimit-Reset")), 10, 64); err == nil {
			until = time.Unix(r, 0)
		}
	}
	if until.IsZero() {
		if !orDefault {
			return time.Time{}, false
		}
		until = now.Add(defaultPause)
	}
	if until.Before(now) {
		until = now
	}
	if until.After(now.Add(maxPause)) {
		until = now.Add(maxPause)
	}
	return until, true
}

// rateOf reads data.rateLimit when the query asked for it, else the headers.
func (c *Client) rateOf(data json.RawMessage, h http.Header) RateLimit {
	var d struct {
		RateLimit *struct {
			Remaining int       `json:"remaining"`
			Cost      int       `json:"cost"`
			ResetAt   time.Time `json:"resetAt"`
		} `json:"rateLimit"`
	}
	if json.Unmarshal(data, &d) == nil && d.RateLimit != nil {
		return RateLimit{Remaining: d.RateLimit.Remaining, Cost: d.RateLimit.Cost, ResetAt: d.RateLimit.ResetAt, Known: true}
	}
	rem, err1 := strconv.Atoi(h.Get("X-Ratelimit-Remaining"))
	reset, err2 := strconv.ParseInt(h.Get("X-Ratelimit-Reset"), 10, 64)
	if err1 != nil || err2 != nil {
		return RateLimit{}
	}
	return RateLimit{Remaining: rem, ResetAt: time.Unix(reset, 0), Known: true}
}

// Viewer is the account of the token.
type Viewer = model.Viewer

const viewerQuery = `query Viewer {
  viewer { id login }
  rateLimit { remaining resetAt cost }
}`

// Viewer asks whose the token is (what `auth login --provider github` checks before
// saving it). Its id and login are checked for their form (a node id, a login).
func (c *Client) Viewer(ctx context.Context) (Viewer, RateLimit, error) {
	r, err := c.Query(ctx, viewerQuery, nil)
	if err != nil {
		return Viewer{}, RateLimit{}, err
	}
	v, err := viewerOf(r)
	return v, r.Rate, err
}

// viewerOf reads the viewer of r (Viewer's answer), checked for its form.
func viewerOf(r Response) (Viewer, error) {
	var d struct {
		Viewer *struct {
			ID    string `json:"id"`
			Login string `json:"login"`
		} `json:"viewer"`
	}
	if err := json.Unmarshal(r.Data, &d); err != nil || d.Viewer == nil {
		msg := "no viewer in the answer"
		if len(r.Errors) > 0 {
			msg = r.Errors[0].Message
		}
		return Viewer{}, &APIError{Status: http.StatusOK, Message: msg}
	}
	if !ValidNodeID(d.Viewer.ID) || !ValidLogin(d.Viewer.Login) {
		return Viewer{}, &APIError{Status: http.StatusOK, Message: "the viewer's id or login is malformed"}
	}
	return Viewer{ID: d.Viewer.ID, Login: d.Viewer.Login}, nil
}

// ValidNodeID reports whether id is a GraphQL node id asagao keeps: 1-100 ASCII letters,
// digits, '_', '=' and '-' (design 8 章).
func ValidNodeID(id string) bool {
	if id == "" || len(id) > 100 {
		return false
	}
	for i := 0; i < len(id); i++ {
		c := id[i]
		if !('0' <= c && c <= '9' || 'a' <= c && c <= 'z' || 'A' <= c && c <= 'Z' || c == '-' || c == '_' || c == '=') {
			return false
		}
	}
	return true
}

// ValidLogin reports whether s is a GitHub login: 1-39 ASCII letters, digits and '-', not
// starting with '-', optionally followed by "[bot]" (an app's account).
func ValidLogin(s string) bool {
	s = strings.TrimSuffix(s, "[bot]")
	if s == "" || len(s) > 39 || s[0] == '-' {
		return false
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		if !('0' <= c && c <= '9' || 'a' <= c && c <= 'z' || 'A' <= c && c <= 'Z' || c == '-') {
			return false
		}
	}
	return true
}

// clip makes s terminal-safe, folds its line breaks and tabs into spaces, and cuts it to
// at most n characters (never inside a character), with "…" when it was cut.
// clip is clip of a text from GitHub, with the token (if GitHub echoes it) hidden first, so
// that it is in no error.
func (c *Client) clip(s string, n int) string {
	if c.token != "" {
		s = strings.ReplaceAll(s, c.token, "[token]")
	}
	return clip(s, n)
}

func clip(s string, n int) string {
	s = strings.Map(func(r rune) rune {
		if unicode.IsSpace(r) {
			return ' '
		}
		return r
	}, termsafe.String(s))
	s = strings.TrimSpace(s)
	if utf8.RuneCountInString(s) <= n {
		return s
	}
	r := []rune(s)
	return string(r[:n-1]) + "…"
}
