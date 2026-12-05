package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	usecase "github.com/amasok/asagao/internal/app"
	"github.com/amasok/asagao/internal/auth"
	"github.com/amasok/asagao/internal/auth/tokenstore"
	"github.com/amasok/asagao/internal/ghsync"
	"github.com/amasok/asagao/internal/github"
	"github.com/amasok/asagao/internal/settings"
	"github.com/amasok/asagao/internal/store"
	"github.com/amasok/asagao/internal/testsupport/fakegithub"
	"github.com/amasok/asagao/internal/testsupport/fakehttp"
	"github.com/amasok/asagao/internal/wire"
)

const ghAttackToken = "github_pat_SECRETSECRET123"

const ghAttackPage = `{"viewer":{"id":"U_me","login":"me"},"rateLimit":{"remaining":4900,"resetAt":"2026-12-02T10:00:00Z","cost":1},
 "repository":{"pullRequests":{"pageInfo":{"hasNextPage":false,"endCursor":""},"nodes":[
  {"id":"PR_1","number":7,"title":"t","body":"asana#ENG-42","headRefName":"x","isDraft":false,"state":"OPEN",
   "updatedAt":"2099-01-01T00:00:00Z","authorAssociation":"NONE","author":{"login":"stranger"},
   "repository":{"nameWithOwner":"o/r"}}]}}}`

// wiringTo is the production wiring with GitHub's provider pointed at the fake (wire.GitHub
// always talks to api.github.com).
func wiringTo(endpoint string, hc *http.Client) Wiring {
	w := testWiring()
	w.OpenStore = StoreOpener(openWiredStore, wire.UseCases, wire.Port,
		GitHubOf[*store.Store](func(ctx context.Context, st *store.Store, cfg settings.Config, load func(context.Context) (string, error)) (usecase.Provider, error) {
			gen, err := st.GitHubGeneration(ctx)
			if err != nil {
				return nil, err
			}
			token, err := load(ctx)
			if err != nil {
				return nil, err
			}
			c, err := github.New(token, github.WithEndpoint(endpoint), github.WithHTTPClient(hc))
			if err != nil {
				return nil, err
			}
			return ghsync.New(c, st, ghsync.Config{Repos: cfg.GitHub.Repos, Involves: cfg.GitHub.Involves, Generation: gen}), nil
		}, wire.PullLinks))
	return w
}

// runSyncWith runs `asagao [--json] sync` in a fresh data and config directory against a
// fake Asana with one workspace, with GitHub's token saved or not.
func runSyncWith(t *testing.T, w Wiring, loggedIn, asJSON bool) (out, errOut string, err error) {
	t.Helper()
	authTestEnv(t, "[github]\nrepos = [\"o/r\"]\n")
	t.Setenv(auth.EnvToken, "pat")
	if loggedIn {
		if err := githubTokenFile().Save(context.Background(), &tokenstore.Credentials{PersonalAccessToken: ghAttackToken, UserGID: "U_me", UserName: "me"}); err != nil {
			t.Fatal(err)
		}
	}
	asana := httptest.NewServer(&pinRecorder{h: func(rw http.ResponseWriter, r *http.Request) bool {
		if r.URL.Path == "/workspaces" {
			fmt.Fprint(rw, `{"data":[{"gid":"w1","name":"WS"}]}`)
		} else {
			fmt.Fprint(rw, `{"data":[]}`)
		}
		return true
	}})
	defer asana.Close()
	cmd := newRoot(&app{wiring: w, baseURL: asana.URL})
	var o, e bytes.Buffer
	cmd.SetOut(&o)
	cmd.SetErr(&e)
	args := []string{"sync"}
	if asJSON {
		args = []string{"--json", "sync"}
	}
	cmd.SetArgs(args)
	err = cmd.ExecuteContext(context.Background())
	return o.String(), e.String(), err
}

// asanaPart is the JSON of a sync without what differs between runs and without providers.
func asanaPart(t *testing.T, out string) (map[string]any, []any) {
	t.Helper()
	var m map[string]any
	if err := json.Unmarshal([]byte(out), &m); err != nil {
		t.Fatalf("not JSON: %v\n%s", err, out)
	}
	p, _ := m["providers"].([]any)
	delete(m, "providers")
	delete(m, "duration_ns")
	return m, p
}

// GitHub not in use (not logged in): sync --json has no providers, nothing reaches the
// fake GitHub, and stderr is empty.
func TestAttackSyncWithoutGitHubShowsNothingOfIt(t *testing.T) {
	f := fakegithub.New(t) // any request fails the test
	out, errOut, err := runSyncWith(t, wiringTo(f.URL+"/graphql", f.Client()), false, true)
	if err != nil {
		t.Fatalf("%v\n%s%s", err, out, errOut)
	}
	if strings.Contains(out, "providers") || strings.Contains(out, "github") {
		t.Errorf("sync --json mentions GitHub:\n%s", out)
	}
	if errOut != "" {
		t.Errorf("stderr = %q", errOut)
	}
	if n := len(f.Queries()); n != 0 {
		t.Errorf("%d requests reached GitHub", n)
	}
}

// GitHub failing with a 500, a 401 or a rate limit changes neither the exit code nor
// Asana's part of the result; the error is in providers and on one line of stderr, and the
// token is nowhere.
func TestAttackSyncGitHubFailuresLeaveAsana(t *testing.T) {
	base, _, errOut, err := func() (map[string]any, []any, string, error) {
		out, errOut, err := runSyncWith(t, testWiring(), false, true)
		m, p := asanaPart(t, out)
		return m, p, errOut, err
	}()
	if err != nil || errOut != "" {
		t.Fatalf("baseline: %v %q", err, errOut)
	}
	boom := fakegithub.New(t)
	boom.Fail("RepoPulls", 500, "boom \x1b[31m")
	refused := fakegithub.New(t)
	refused.Fail("RepoPulls", 401, "Bad credentials")
	for name, c := range map[string]struct {
		endpoint string
		hc       *http.Client
		want     string
	}{
		"500": {boom.URL + "/graphql", boom.Client(), "500"},
		"401": {refused.URL + "/graphql", refused.Client(), "トークン"},
	} {
		out, errOut, err := runSyncWith(t, wiringTo(c.endpoint, c.hc), true, true)
		if err != nil {
			t.Errorf("%s: exit code changed: %v", name, err)
			continue
		}
		got, providers := asanaPart(t, out)
		if fmt.Sprint(got) != fmt.Sprint(base) {
			t.Errorf("%s: Asana's part changed:\n%v\nwant %v", name, got, base)
		}
		if len(providers) != 1 {
			t.Errorf("%s: providers = %v", name, providers)
			continue
		}
		msg, _ := providers[0].(map[string]any)["error"].(string)
		if !strings.Contains(msg, c.want) {
			t.Errorf("%s: providers[0].error = %q, want it to say %q", name, msg, c.want)
		}
		lines := strings.Split(strings.TrimRight(errOut, "\n"), "\n")
		if len(lines) != 1 || !strings.HasPrefix(lines[0], "Note: ") || strings.ContainsRune(errOut, 0x1b) {
			t.Errorf("%s: stderr = %q, want one Note line without control characters", name, errOut)
		}
		if strings.Contains(out+errOut, ghAttackToken) {
			t.Errorf("%s: the token is in the output", name)
		}
	}
	// Not --json: the same, with Asana's progress lines on stderr as always.
	_, errOut, err = runSyncWith(t, wiringTo(boom.URL+"/graphql", boom.Client()), true, false)
	if err != nil || strings.Count(errOut, "Note:") != 1 || strings.Contains(errOut, ghAttackToken) {
		t.Errorf("text mode: %v\n%s", err, errOut)
	}
}

// A rate limit is a pause, not a failure: the exit code and Asana's part stay, providers
// says paused_until (with a warning), and the next sync asks GitHub nothing until then.
func TestAttackSyncGitHubRateLimitPauses(t *testing.T) {
	base, _ := func() (map[string]any, []any) {
		out, _, err := runSyncWith(t, testWiring(), false, true)
		if err != nil {
			t.Fatal(err)
		}
		return asanaPart(t, out)
	}()
	limited := fakehttp.New(t)
	var asked int
	limited.Handle("POST /graphql", func(w http.ResponseWriter, _ *http.Request) {
		asked++
		w.Header().Set("Retry-After", "120")
		w.WriteHeader(http.StatusTooManyRequests)
		fmt.Fprint(w, `{"message":"slow down"}`)
	})
	out, errOut, err := runSyncWith(t, wiringTo(limited.URL+"/graphql", limited.Client()), true, true)
	if err != nil {
		t.Fatalf("exit code changed: %v", err)
	}
	got, providers := asanaPart(t, out)
	if fmt.Sprint(got) != fmt.Sprint(base) {
		t.Errorf("Asana's part changed:\n%v\nwant %v", got, base)
	}
	if len(providers) != 1 {
		t.Fatalf("providers = %v", providers)
	}
	p := providers[0].(map[string]any)
	if p["paused_until"] == "" || p["paused_until"] == nil {
		t.Errorf("no paused_until: %v", p)
	}
	if strings.Contains(out+errOut, ghAttackToken) || strings.ContainsRune(errOut, 0x1b) {
		t.Errorf("token or control characters in the output: %q", errOut)
	}
	if asked != 1 {
		t.Errorf("asked %d times", asked)
	}
}

// A server that echoes the token back in an error message does not make asagao print it.
func TestAttackErrorEchoingTheTokenIsRedacted(t *testing.T) {
	boom := fakegithub.New(t)
	boom.Fail("RepoPulls", 500, "boom "+ghAttackToken)
	out, errOut, err := runSyncWith(t, wiringTo(boom.URL+"/graphql", boom.Client()), true, true)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(out+errOut, ghAttackToken) {
		t.Errorf("the token is in the output:\n%s%s", out, errOut)
	}
}

// A sync of GitHub that went well shows in providers, with nothing on stderr.
func TestAttackSyncGitHubOkShowsInProviders(t *testing.T) {
	f := fakegithub.New(t)
	f.Answer("RepoPulls", ghAttackPage)
	f.Answer("SearchPulls", `{"viewer":{"id":"U_me","login":"me"},"search":{"pageInfo":{"hasNextPage":false,"endCursor":""},"nodes":[]}}`)
	out, errOut, err := runSyncWith(t, wiringTo(f.URL+"/graphql", f.Client()), true, true)
	if err != nil || errOut != "" {
		t.Fatalf("%v %q", err, errOut)
	}
	_, providers := asanaPart(t, out)
	if len(providers) != 1 || providers[0].(map[string]any)["pulls"] != float64(1) || providers[0].(map[string]any)["error"] != "" {
		t.Errorf("providers = %v", providers)
	}
}
