package cli

import (
	"bytes"
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	gosync "sync"
	"testing"

	"github.com/amasok/asagao/internal/auth"
)

// These tests pin what the commands print and send as they are before the entry points
// stop holding a *sync.Syncer (Issue #121, openspec place-providers 4 章). They run the
// commands from the outside; the expected text is what the code printed when they were
// written. A value that changes on every run (a time, a duration, a local gid) is
// replaced by a fixed word first (pinNorm).

var (
	pinTimeRe     = regexp.MustCompile(`\d{4}-\d{2}-\d{2}T\d{2}:\d{2}:\d{2}(\.\d+)?Z`)
	pinDateRe     = regexp.MustCompile(`\d{4}-\d{2}-\d{2}`)
	pinDurationRe = regexp.MustCompile(`"duration_ns": \d+`)
	pinDeskRe     = regexp.MustCompile(`(desk|local):[0-9a-f]{16}`)
	pinHostRe     = regexp.MustCompile(`127\.0\.0\.1:\d+`)
	pinSecondsRe  = regexp.MustCompile(`\([0-9.]+(ms|µs|s)\)`)
)

// pinNorm replaces the values that differ from run to run: times, dates, durations and
// local-only gids (by order of appearance).
func pinNorm(s string) string {
	s = pinDurationRe.ReplaceAllString(s, `"duration_ns": 0`)
	s = pinTimeRe.ReplaceAllString(s, "TIME")
	s = pinDateRe.ReplaceAllString(s, "DATE")
	s = pinSecondsRe.ReplaceAllString(s, "(DURATION)")
	s = pinHostRe.ReplaceAllString(s, "HOST")
	seen := map[string]string{}
	count := map[string]int{}
	return pinDeskRe.ReplaceAllStringFunc(s, func(g string) string {
		if _, ok := seen[g]; !ok {
			prefix, _, _ := strings.Cut(g, ":")
			count[prefix]++
			seen[g] = fmt.Sprintf("%s:#%d", prefix, count[prefix])
		}
		return seen[g]
	})
}

func pinEq(t *testing.T, what, got, want string) {
	t.Helper()
	if got = pinNorm(got); got != want {
		t.Errorf("%s changed:\n--- got\n%s\n--- want\n%s", what, got, want)
	}
}

// pinRecorder is a fake Asana that records every request ("GET /path") and answers with
// h (404 when h is nil or says false).
type pinRecorder struct {
	mu   gosync.Mutex
	reqs []string
	h    func(w http.ResponseWriter, r *http.Request) bool
}

func (f *pinRecorder) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	f.reqs = append(f.reqs, r.Method+" "+r.URL.Path)
	f.mu.Unlock()
	if r.URL.Path == "/users/me" {
		fmt.Fprint(w, `{"data":{"gid":"me","name":"Me"}}`)
		return
	}
	if f.h != nil && f.h(w, r) {
		return
	}
	w.WriteHeader(http.StatusNotFound)
	fmt.Fprint(w, `{"errors":[{"message":"Not Found"}]}`)
}

func (f *pinRecorder) all() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.reqs...)
}

// writes are the requests that are not GETs.
func (f *pinRecorder) writes() []string {
	var w []string
	for _, r := range f.all() {
		if !strings.HasPrefix(r, "GET ") {
			w = append(w, r)
		}
	}
	return w
}

// pinRunAt runs the CLI against the Asana at base (logged in when a token is set).
func pinRunAt(t *testing.T, base string, args ...string) (stdout, stderr string, err error) {
	t.Helper()
	cmd := newTestRoot(base)
	var out, errOut bytes.Buffer
	cmd.SetOut(&out)
	cmd.SetErr(&errOut)
	cmd.SetArgs(args)
	err = cmd.ExecuteContext(context.Background())
	return out.String(), errOut.String(), err
}

// pinNoLogin is readmodel.ErrNotLoggedIn in Japanese, the tests' language (#211).
const pinNoLogin = "ログインしていません。`asagao auth login --pat` で Personal Access Token (https://app.asana.com/0/my-apps で作れます) を保存するか、`asagao auth login` で OAuth でログインしてください"

// sync --json and sync: the whole fields, with a fake Asana with one workspace.
func TestPinSyncOutput(t *testing.T) {
	newAsana := func() *pinRecorder {
		return &pinRecorder{h: func(w http.ResponseWriter, r *http.Request) bool {
			switch r.URL.Path {
			case "/workspaces":
				fmt.Fprint(w, `{"data":[{"gid":"w1","name":"WS"}]}`)
			default:
				fmt.Fprint(w, `{"data":[]}`)
			}
			return true
		}}
	}
	writeCLIEnv(t)
	t.Setenv(auth.EnvToken, "pat")
	f := newAsana()
	srv := httptest.NewServer(f)
	defer srv.Close()
	out, errOut, err := pinRunAt(t, srv.URL, "--json", "sync")
	if err != nil {
		t.Fatalf("%v\n%s%s", err, out, errOut)
	}
	pinEq(t, "sync --json", out, `{
  "full": true,
  "poll": true,
  "events": 0,
  "push": {
    "sent": 0,
    "conflicts": 0,
    "failed": 0,
    "remaining": 0
  },
  "workspaces": 1,
  "projects": 0,
  "listed": 0,
  "requests": 11,
  "tasks": 0,
  "pruned": 2,
  "duration_ns": 0
}
`)
	if errOut != "" {
		t.Errorf("stderr of sync --json: %q", errOut)
	}
	if w := f.writes(); len(w) != 0 {
		t.Errorf("sync wrote: %v", w)
	}
	// a second run (changes only) says "changes" and the same fields
	out, errOut, err = pinRunAt(t, srv.URL, "sync")
	if err != nil {
		t.Fatalf("%v\n%s%s", err, out, errOut)
	}
	pinEq(t, "sync (text)", out, "Synced (changes): workspaces 1 / projects 0 (0 more listed only) / tasks fetched 0 / removed 0 / requests 5 (DURATION)\n")
	pinEq(t, "sync (progress on stderr)", errOut, "  Workspace WS: my tasks\n  Workspace WS: inbox\n")
}
