package ghsync

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/amasok/asagao/internal/domain/approval"
	"github.com/amasok/asagao/internal/domain/desk"
	"github.com/amasok/asagao/internal/domain/outbox"
	"github.com/amasok/asagao/internal/github"
	"github.com/amasok/asagao/internal/store"
)

// Comments on GitHub against the real client and a GitHub over HTTP that fails in the ways
// a network does: a comment is never posted twice, and a limit does not fail it.

type wireGitHub struct {
	mu    sync.Mutex
	now   func() time.Time
	posts int // AddComment requests received
	made  []string
	// mode of the next AddComment ("" for success); record says whether it is still made.
	mode   string
	record bool
	hold   chan struct{} // an AddComment waits for it,
	held   chan struct{} // having told so here
	// late is told of an AddComment that is not answered in time (mode "slow").
	late chan struct{}
}

// holdComments makes an AddComment tell held and wait for hold.
func (g *wireGitHub) holdComments() {
	g.hold, g.held = make(chan struct{}), make(chan struct{}, 2)
}

// wireLimit is the client's time limit: no test waits for it.
const wireLimit = 30 * time.Second

// lateTransport ends a request that GitHub leaves unanswered as the client's time limit
// does, once GitHub has it.
type lateTransport struct{ late <-chan struct{} }

func (l lateTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	ctx, cancel := context.WithCancelCause(r.Context())
	answered := make(chan struct{})
	defer close(answered)
	go func() {
		select {
		case <-l.late:
			cancel(context.DeadlineExceeded)
		case <-answered:
		}
	}()
	return http.DefaultTransport.RoundTrip(r.WithContext(ctx))
}

func (g *wireGitHub) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	raw, _ := io.ReadAll(r.Body)
	var req struct {
		Query     string         `json:"query"`
		Variables map[string]any `json:"variables"`
	}
	_ = json.Unmarshal(raw, &req)
	g.mu.Lock()
	now := g.now().UTC()
	g.mu.Unlock()
	w.Header().Set("Date", now.Format(http.TimeFormat))
	switch {
	case strings.Contains(req.Query, "addComment"):
		g.mu.Lock()
		g.posts++
		mode, record, hold, held := g.mode, g.record, g.hold, g.held
		g.mode = ""
		if mode == "" || record {
			g.made = append(g.made, req.Variables["b"].(string))
		}
		g.mu.Unlock()
		if hold != nil {
			held <- struct{}{}
			<-hold
		}
		switch mode {
		case "":
			io.WriteString(w, `{"data":{"addComment":{"commentEdge":{"node":{"id":"IC_1"}}}}}`)
		case "500", "502", "503":
			n, _ := strconv.Atoi(mode)
			w.WriteHeader(n)
			io.WriteString(w, "<html>Unicorn!</html>")
		case "drop":
			c, _, err := w.(http.Hijacker).Hijack()
			if err == nil {
				c.Close()
			}
		case "slow":
			g.late <- struct{}{}
			<-r.Context().Done() // the client gave up
		case "wrong":
			io.WriteString(w, `{"data":null,"errors":[{"message":"Something went wrong while executing your query"}]}`)
		case "nothing":
			io.WriteString(w, `{"data":{"addComment":null}}`)
		case "cut":
			io.WriteString(w, `{"data":{"addComment":{"comm`)
		case "noid":
			io.WriteString(w, `{"data":{"addComment":{"commentEdge":null}}}`)
		case "429":
			w.Header().Set("Retry-After", "30")
			w.WriteHeader(http.StatusTooManyRequests)
			io.WriteString(w, `{"message":"slow down"}`)
		case "403limit":
			w.Header().Set("X-RateLimit-Remaining", "0")
			w.Header().Set("X-RateLimit-Reset", strconv.FormatInt(now.Add(time.Minute).Unix(), 10))
			w.WriteHeader(http.StatusForbidden)
			io.WriteString(w, `{"message":"API rate limit exceeded"}`)
		case "secondary":
			w.WriteHeader(http.StatusForbidden)
			io.WriteString(w, `{"message":"You have exceeded a secondary rate limit"}`)
		case "ratelimited":
			io.WriteString(w, `{"errors":[{"type":"RATE_LIMITED","message":"limit"}]}`)
		}
	case strings.Contains(req.Query, "FindComments"):
		g.mu.Lock()
		var nodes []map[string]any
		for i, b := range g.made {
			nodes = append(nodes, map[string]any{"id": "IC_" + strconv.Itoa(i), "body": b, "viewerDidAuthor": true,
				"createdAt": now.Format(time.RFC3339), "updatedAt": now.Format(time.RFC3339)})
		}
		g.mu.Unlock()
		json.NewEncoder(w).Encode(map[string]any{"data": map[string]any{"node": map[string]any{"comments": map[string]any{
			"pageInfo": map[string]any{"hasNextPage": false, "endCursor": ""}, "nodes": nodes}}}})
	default: // whose the token is
		io.WriteString(w, `{"data":{"viewer":{"id":"U_me","login":"me"},"rateLimit":{"remaining":4999,"resetAt":"2030-01-01T00:00:00Z","cost":1}}}`)
	}
}

func (g *wireGitHub) count() (posts, made int) {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.posts, len(g.made)
}

// wireEnv is a push env whose push goes to a wireGitHub through the real client.
func wireEnv(t *testing.T) (*pushEnv, *wireGitHub, *Provider) {
	t.Helper()
	e := newPushEnv(t, 1)
	// (a fixed clock: the handler may still run while the test moves e.now)
	g := &wireGitHub{now: func() time.Time { return t0 }, late: make(chan struct{})}
	srv := httptest.NewServer(g)
	t.Cleanup(srv.Close)
	return e, g, wireProvider(t, e, e.st, g, srv.URL)
}

func wireProvider(t *testing.T, e *pushEnv, st *store.Store, g *wireGitHub, url string) *Provider {
	t.Helper()
	hc := &http.Client{Timeout: wireLimit, Transport: lateTransport{g.late}}
	c, err := github.New("ghp_attack", github.WithEndpoint(url), github.WithHTTPClient(hc),
		github.WithClock(func() time.Time { return e.now }))
	if err != nil {
		t.Fatal(err)
	}
	return provider(c, st, Config{Projects: []string{"amasok/1"}, Now: func() time.Time { return e.now },
		Sleep: func(_ context.Context, d time.Duration) error { e.now = e.now.Add(d); return nil }})
}

var lostModes = []string{"500", "502", "503", "drop", "slow", "wrong", "nothing", "cut", "noid"}

// A comment GitHub made while the answer was lost, however it was lost, is posted once.
func TestCommentAttackAnswerLostButMade(t *testing.T) {
	for _, mode := range lostModes {
		e, g, p := wireEnv(t)
		e.comment(t, context.Background(), item0, "a", desk.ByTUI)
		g.mode, g.record = mode, true
		_, _ = p.Push(context.Background())
		if ops := e.ops(t); len(ops) != 1 || !ops[0].Verify || ops[0].State != outbox.StatePending {
			t.Errorf("%s: after the lost answer %+v", mode, ops)
			continue
		}
		for range 3 {
			e.now = e.now.Add(2 * time.Minute)
			_, _ = p.Push(context.Background())
		}
		if posts, made := g.count(); posts != 1 || made != 1 || len(e.ops(t)) != 0 {
			t.Errorf("%s: posted %d, made %d, left %d", mode, posts, made, len(e.ops(t)))
		}
	}
}

// One not made is not sent again within a minute, and is made once after it.
func TestCommentAttackAnswerLostNotMade(t *testing.T) {
	for _, mode := range lostModes {
		e, g, p := wireEnv(t)
		e.comment(t, context.Background(), item0, "a", desk.ByTUI)
		g.mode = mode
		_, _ = p.Push(context.Background())
		e.now = e.now.Add(30 * time.Second)
		_, _ = p.Push(context.Background())
		if posts, _ := g.count(); posts != 1 {
			t.Errorf("%s: at 30s posted %d", mode, posts)
		}
		for range 3 {
			e.now = e.now.Add(2 * time.Minute)
			_, _ = p.Push(context.Background())
		}
		if posts, made := g.count(); posts != 2 || made != 1 || len(e.ops(t)) != 0 {
			t.Errorf("%s: posted %d, made %d, left %+v", mode, posts, made, e.ops(t))
		}
	}
}

// A limit neither fails the comment nor makes it one that may be there: after the pause it
// is posted once.
func TestCommentAttackLimits(t *testing.T) {
	for _, mode := range []string{"429", "403limit", "secondary", "ratelimited"} {
		e, g, p := wireEnv(t)
		e.comment(t, context.Background(), item0, "a", desk.ByTUI)
		g.mode = mode
		if res, err := p.Push(context.Background()); err != nil || res.Held != HeldPause || res.Failed != 0 {
			t.Errorf("%s: %+v %v", mode, res, err)
		}
		if ops := e.ops(t); len(ops) != 1 || ops[0].State != outbox.StatePending || ops[0].Verify || ops[0].Attempts != 0 {
			t.Errorf("%s: %+v", mode, ops)
		}
		_, _ = p.Push(context.Background()) // within the pause
		if posts, _ := g.count(); posts != 1 {
			t.Errorf("%s: posted %d within the pause", mode, posts)
		}
		e.now = e.now.Add(2 * time.Hour)
		_, _ = p.Push(context.Background())
		if posts, made := g.count(); posts != 2 || made != 1 || len(e.ops(t)) != 0 {
			t.Errorf("%s: posted %d, made %d", mode, posts, made)
		}
	}
}

// awaitHeld waits until GitHub holds an AddComment.
func awaitHeld(t *testing.T, g *wireGitHub) {
	t.Helper()
	select {
	case <-g.held:
	case <-time.After(wireLimit):
		close(g.hold)
		t.Fatal("no comment was sent")
	}
}

// The send is canceled (the process is told to stop) while GitHub makes the comment: the
// entry left is looked for, not posted again.
func TestCommentAttackCanceledWhileSent(t *testing.T) {
	e, g, p := wireEnv(t)
	e.comment(t, context.Background(), item0, "a", desk.ByTUI)
	g.holdComments()
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		defer close(done)
		_, _ = p.Push(ctx)
	}()
	awaitHeld(t, g)
	cancel()
	<-done
	close(g.hold)
	g.mu.Lock()
	g.hold = nil
	g.mu.Unlock()
	e.now = e.now.Add(2 * time.Minute)
	_, _ = p.Push(context.Background())
	if posts, made := g.count(); posts != 1 || made != 1 || len(e.ops(t)) != 0 {
		t.Errorf("posted %d, made %d, left %+v", posts, made, e.ops(t))
	}
}

// A process that died between marking the comment as being sent and hearing of it: made or
// not, it is looked for first, and not sent within a minute of the send.
func TestCommentAttackProcessDied(t *testing.T) {
	for _, made := range []bool{true, false} {
		e, g, p := wireEnv(t)
		e.comment(t, context.Background(), item0, "a", desk.ByTUI)
		op := e.ops(t)[0]
		if ok, err := e.st.BeginGitHubCreate(context.Background(), op.ID, e.now, e.now); err != nil || !ok {
			t.Fatal(ok, err)
		}
		if made {
			pl, err := outbox.PayloadOf[outbox.GitHubAddComment](op)
			if err != nil {
				t.Fatal(err)
			}
			g.made = []string{pl.Body}
		}
		e.now = e.now.Add(20 * time.Second)
		_, _ = p.Push(context.Background())
		if posts, _ := g.count(); posts != 0 {
			t.Errorf("made %v: posted %d within a minute", made, posts)
		}
		e.now = e.now.Add(2 * time.Minute)
		_, _ = p.Push(context.Background())
		want := 1
		if made {
			want = 0
		}
		if posts, n := g.count(); posts != want || n != 1 || len(e.ops(t)) != 0 {
			t.Errorf("made %v: posted %d, comments %d, left %d", made, posts, n, len(e.ops(t)))
		}
	}
}

// Two processes push at once: one holds GitHub's lock, and the comment is posted once.
func TestCommentAttackTwoPushes(t *testing.T) {
	e := newPushEnv(t, 1)
	g := &wireGitHub{now: func() time.Time { return t0 }}
	g.holdComments()
	srv := httptest.NewServer(g)
	t.Cleanup(srv.Close)
	other, err := store.Open(context.Background(), e.st.Path())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { other.Close() })
	ps := []*Provider{wireProvider(t, e, e.st, g, srv.URL), wireProvider(t, e, other, g, srv.URL)}
	e.comment(t, context.Background(), item0, "a", desk.ByTUI)
	errs := make(chan error, 2)
	go func() {
		_, err := ps[0].Push(context.Background())
		errs <- err
	}()
	awaitHeld(t, g)
	if res, err := ps[1].Push(context.Background()); !res.Busy || err == nil {
		t.Errorf("the second push: %+v %v", res, err)
	}
	close(g.hold)
	if err := <-errs; err != nil {
		t.Fatal(err)
	}
	if posts, _ := g.count(); posts != 1 || len(e.ops(t)) != 0 {
		t.Errorf("posted %d, left %d", posts, len(e.ops(t)))
	}
}

// GitHub's clock a day off this computer's, and many comments of others after a lost one:
// the look goes on over the sends and finds it.
func TestCommentAttackClockSkewManyNewer(t *testing.T) {
	for _, skew := range []time.Duration{-24 * time.Hour, 24 * time.Hour} {
		e := newSendEnv(t, skew)
		s := e.f.sends()
		for i := range 600 { // old ones: before the bound
			s.comments[issue0] = append(s.comments[issue0], fakeMade{id: "IC_old" + strconv.Itoa(i), body: "x", creator: "U_o", at: s.clock().Add(-time.Hour)})
		}
		e.comment(t, context.Background(), item0, "a", desk.ByTUI)
		s.lose["comment"] = 1
		_, _ = e.p.Push(context.Background())
		e.now = e.now.Add(time.Minute)
		for i := range 500 { // newer than it: more than one send reads
			s.comments[issue0] = append(s.comments[issue0], fakeMade{id: "IC_new" + strconv.Itoa(i), body: "y", creator: "U_o", at: s.clock()})
		}
		for range 4 {
			e.now = e.now.Add(2 * time.Minute)
			_, _ = e.p.Push(context.Background())
		}
		if e.asks("comment ") != 1 || len(e.ops(t)) != 0 {
			t.Errorf("skew %v: posted %d, left %+v", skew, e.asks("comment "), e.ops(t))
		}
	}
}

// With GitHub's clock a day off, one not made on an issue with many old comments is found
// not there and sent again, the old ones not read through.
func TestCommentAttackClockSkewNotMade(t *testing.T) {
	for _, skew := range []time.Duration{-24 * time.Hour, 24 * time.Hour} {
		e := newSendEnv(t, skew)
		s := e.f.sends()
		for i := range 700 {
			s.comments[issue0] = append(s.comments[issue0], fakeMade{id: "IC_old" + strconv.Itoa(i), body: "x", creator: "U_o", at: s.clock().Add(-time.Hour)})
		}
		e.comment(t, context.Background(), item0, "a", desk.ByTUI)
		s.fail["comment"] = []error{lostErr}
		_, _ = e.p.Push(context.Background())
		e.now = e.now.Add(2 * time.Minute)
		res := e.push(t)
		if res.Sent != 1 || e.asks("find comments") != 1 || len(e.ops(t)) != 0 {
			t.Errorf("skew %v: %+v, %d looks", skew, res, e.asks("find comments"))
		}
	}
}

// More comments than a minute allows go over sends, each once and in their order.
func TestCommentAttackBoundOfAMinute(t *testing.T) {
	e := newSendEnv(t, 0)
	for i := range CreatesPerMinute + 3 {
		e.comment(t, context.Background(), item0, "c"+strconv.Itoa(i), desk.ByTUI)
	}
	if res := e.push(t); res.Sent != CreatesPerMinute {
		t.Fatalf("first: %+v", res)
	}
	if res := e.push(t); res.Sent != 0 {
		t.Fatalf("within the minute: %+v", res)
	}
	e.now = e.now.Add(2 * time.Minute)
	if res := e.push(t); res.Sent != 3 {
		t.Fatalf("after it: %+v", res)
	}
	got := e.comments(issue0)
	for i, b := range got {
		if !strings.HasPrefix(b, "c"+strconv.Itoa(i)+"\n") {
			t.Fatalf("order %d: %q", i, b)
		}
	}
	if len(got) != CreatesPerMinute+3 {
		t.Errorf("%d comments", len(got))
	}
}

// Whatever of an approved comment is changed in the store after the approval (its text,
// where it goes, who it is for), it is not posted.
func TestCommentAttackApprovedThenChanged(t *testing.T) {
	for key, v := range map[string]string{
		"content": "gh:I_evil", "repo": "evil/repo", "number": "99", "viewer": "", "by": "tui", "item_name": "x",
		"body": "evil\n\n<!-- asagao:send:aaaaaaaaaaaaaaaaaaaaaa -->", "marker": "bbbbbbbbbbbbbbbbbbbbbb",
	} {
		e := newApvEnv(t)
		e.comment(t, e.agent(apvX), item0, "見ました", "mcp:x")
		if err := e.st.SealApproval(context.Background(), apvX, e.now); err != nil {
			t.Fatal(err)
		}
		e.approve(t, apvX)
		if key == "number" {
			e.exec(t, "UPDATE outbox SET payload = json_set(payload, '$.number', 99)")
		} else {
			e.exec(t, "UPDATE outbox SET payload = json_set(payload, '$."+key+"', ?)", v)
		}
		e.pushLoose()
		if n := e.asks("comment "); n != 0 {
			t.Errorf("%s changed: posted %d", key, n)
		}
		if s, _ := e.state(t, apvX); s == approval.StateDone {
			t.Errorf("%s changed: the approval is done", key)
		}
	}
}
