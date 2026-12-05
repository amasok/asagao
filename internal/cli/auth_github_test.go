package cli

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	_ "modernc.org/sqlite"

	"github.com/amasok/asagao/internal/auth/tokenstore"
	"github.com/amasok/asagao/internal/config"
	"github.com/amasok/asagao/internal/readmodel"
)

// fakeGitHubLogin answers the token check: "good" is @kosuke, "limited" is a rate limit,
// anything else is refused. It counts the checks and the gh runs.
type fakeGitHubLogin struct {
	checks, ghRuns int
	ghToken        string
	ghErr          error
}

func (f *fakeGitHubLogin) wiring() Wiring {
	w := testWiring()
	w.CheckGitHub = func(_ context.Context, token string) (readmodel.GitHubAccount, error) {
		f.checks++
		switch token {
		case "good", "gho_fromgh":
			return readmodel.GitHubAccount{ID: "U_kgDOA", Login: "kosuke"}, nil
		case "limited":
			return readmodel.GitHubAccount{}, &readmodel.WaitError{Until: time.Now().Add(10 * time.Minute)}
		}
		return readmodel.GitHubAccount{}, readmodel.ErrTokenRefused
	}
	w.GHToken = func(context.Context) (string, error) {
		f.ghRuns++
		return f.ghToken, f.ghErr
	}
	return w
}

func (f *fakeGitHubLogin) run(t *testing.T, stdin string, args ...string) (string, error) {
	t.Helper()
	cmd := newRoot(&app{wiring: f.wiring()})
	var out bytes.Buffer
	cmd.SetOut(&out)
	cmd.SetErr(&out)
	cmd.SetIn(strings.NewReader(stdin))
	cmd.SetArgs(args)
	err := cmd.ExecuteContext(context.Background())
	return out.String(), err
}

func githubTokenFile() *tokenstore.File {
	return &tokenstore.File{Path: filepath.Join(config.ConfigDir(), "token-github.json")}
}

// sqlCount reads one number from the store at the data dir.
func sqlCount(t *testing.T, q string) int {
	t.Helper()
	db, err := sql.Open("sqlite", filepath.Join(config.DataDir(), "store.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	var n int
	if err := db.QueryRow(q).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func withLocalStore(t *testing.T) {
	t.Helper()
	if err := os.MkdirAll(config.DataDir(), 0o700); err != nil {
		t.Fatal(err)
	}
	st := createStoreAt(t, filepath.Join(config.DataDir(), "store.db"))
	_ = st.Close()
}

// A PAT is checked, then saved beside Asana's login; the generation moves on; with no
// repository to watch the user is told where to write them.
func TestAuthLoginGitHub(t *testing.T) {
	asana := authTestEnv(t, "")
	withLocalStore(t)
	f := &fakeGitHubLogin{}
	out, err := f.run(t, "good\n", "auth", "login", "--provider", "github")
	if err != nil || !strings.Contains(out, "Logged in to GitHub as @kosuke") || !strings.Contains(out, "[github] repos") {
		t.Fatalf("login: %v\n%s", err, out)
	}
	c, err := githubTokenFile().Load(context.Background())
	if err != nil || c.PersonalAccessToken != "good" || c.UserGID != "U_kgDOA" || c.UserName != "kosuke" {
		t.Fatalf("saved = %+v, %v", c, err)
	}
	if _, err := asana.Load(context.Background()); !errors.Is(err, tokenstore.ErrNotFound) {
		t.Errorf("Asana's login was touched: %v", err)
	}
	if g := sqlCount(t, "SELECT CAST(value AS INTEGER) FROM gh_state WHERE key = 'generation'"); g != 1 {
		t.Errorf("generation = %d, want 1", g)
	}
	if strings.Contains(out, "good") {
		t.Errorf("the token is in the output:\n%s", out)
	}
}

// A refused or rate-limited token is not saved; a token with spaces is not sent.
func TestAuthLoginGitHubRefused(t *testing.T) {
	authTestEnv(t, "[github]\nrepos = [\"o/r\"]\n")
	f := &fakeGitHubLogin{}
	for stdin, want := range map[string]string{
		"bad\n":     "did not accept",
		"limited\n": "rate limit",
		"a b\n":     "spaces",
		"\n":        "is empty",
	} {
		out, err := f.run(t, stdin, "auth", "login", "--provider", "github")
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%q: %v\n%s", stdin, err, out)
		}
		if _, err := githubTokenFile().Load(context.Background()); !errors.Is(err, tokenstore.ErrNotFound) {
			t.Errorf("%q: something was saved: %v", stdin, err)
		}
	}
	if f.checks != 2 {
		t.Errorf("checked %d times, want 2 (not the malformed ones)", f.checks)
	}
	if _, err := f.run(t, "", "auth", "login", "--provider", "github", "--manual"); err == nil {
		t.Error("--manual with GitHub")
	}
	if _, err := f.run(t, "", "auth", "login", "--provider", "gitlab"); err == nil || !strings.Contains(err.Error(), "gitlab") {
		t.Errorf("an unknown provider: %v", err)
	}
}

// With [github] token = "gh", gh's token is checked and not saved; a failing gh says why.
func TestAuthLoginGitHubWithGH(t *testing.T) {
	authTestEnv(t, "[github]\ntoken = \"gh\"\nrepos = [\"o/r\"]\n")
	f := &fakeGitHubLogin{ghToken: "gho_fromgh"}
	out, err := f.run(t, "", "auth", "login", "--provider", "github")
	if err != nil || !strings.Contains(out, "Using gh's token") || strings.Contains(out, "[github] repos") {
		t.Fatalf("login with gh: %v\n%s", err, out)
	}
	if _, err := githubTokenFile().Load(context.Background()); !errors.Is(err, tokenstore.ErrNotFound) {
		t.Errorf("gh's token was saved: %v", err)
	}
	if strings.Contains(out, "gho_fromgh") {
		t.Errorf("gh's token is in the output:\n%s", out)
	}
	f = &fakeGitHubLogin{ghErr: errors.New("github: gh auth token failed: not logged in\x1b[2J")}
	_, err = f.run(t, "", "auth", "login", "--provider", "github")
	if err == nil || !strings.Contains(err.Error(), "gh auth login") || strings.Contains(err.Error(), "\x1b") || f.checks != 0 {
		t.Errorf("gh failing: %v (checks %d)", err, f.checks)
	}
}

// Logout deletes GitHub's token (not Asana's) and its cache, keeping the links made by hand.
func TestAuthLogoutGitHub(t *testing.T) {
	asana := authTestEnv(t, "")
	withLocalStore(t)
	ctx := context.Background()
	if err := asana.Save(ctx, &tokenstore.Credentials{PersonalAccessToken: "asana"}); err != nil {
		t.Fatal(err)
	}
	f := &fakeGitHubLogin{}
	if _, err := f.run(t, "good\n", "auth", "login", "--provider", "github"); err != nil {
		t.Fatal(err)
	}
	db, err := sql.Open("sqlite", filepath.Join(config.DataDir(), "store.db"))
	if err != nil {
		t.Fatal(err)
	}
	for _, q := range []string{
		`INSERT INTO gh_pulls(id, repo, number) VALUES('gh:PR_1', 'o/r', 1)`,
		`INSERT INTO item_links(kind, src_place, src_id, dst_place, dst_id, state, origin) VALUES
			('ref', 'github', 'gh:PR_1', 'asana', 't1', 'active', 'text'),
			('ref', 'github', 'gh:PR_2', 'asana', 't1', 'active', 'manual')`,
	} {
		if _, err := db.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	db.Close()
	out, err := f.run(t, "", "auth", "logout", "--provider", "github")
	if err != nil || !strings.Contains(out, "Logged out of GitHub") {
		t.Fatalf("logout: %v\n%s", err, out)
	}
	if strings.Contains(out, "Dropped") {
		t.Errorf("a drop told with no change: %s", out)
	}
	if _, err := githubTokenFile().Load(ctx); !errors.Is(err, tokenstore.ErrNotFound) {
		t.Errorf("GitHub's token is left: %v", err)
	}
	if c, err := asana.Load(ctx); err != nil || c.PersonalAccessToken != "asana" {
		t.Errorf("Asana's login = %+v, %v", c, err)
	}
	if sqlCount(t, "SELECT count(*) FROM gh_pulls") != 0 || sqlCount(t, "SELECT count(*) FROM item_links WHERE origin = 'text'") != 0 {
		t.Error("GitHub's cache is left")
	}
	if sqlCount(t, "SELECT count(*) FROM item_links WHERE origin = 'manual'") != 1 {
		t.Error("a link made by hand was deleted")
	}
	if g := sqlCount(t, "SELECT CAST(value AS INTEGER) FROM gh_state WHERE key = 'generation'"); g != 2 {
		t.Errorf("generation = %d, want 2 (login, logout)", g)
	}
}

// A logout says how many of GitHub's changes not sent it dropped (Issue #139).
func TestAuthLogoutGitHubTellsDropped(t *testing.T) {
	authTestEnv(t, "")
	withLocalStore(t)
	f := &fakeGitHubLogin{}
	if _, err := f.run(t, "good\n", "auth", "login", "--provider", "github"); err != nil {
		t.Fatal(err)
	}
	db, err := sql.Open("sqlite", filepath.Join(config.DataDir(), "store.db"))
	if err != nil {
		t.Fatal(err)
	}
	for i := range 2 {
		if _, err := db.Exec(`INSERT INTO outbox(kind, task_gid, payload, base, base_modified_at, state, conflict, created_at, place)
			VALUES('github.set_field', ?, '{"project":"gh:PVT_1","field":"F_status","field_name":"Status","type":"single_select","value":"o_done","item_name":"item"}',
			'{}', '', 'pending', '', '2026-12-01T00:00:00Z', 'github')`, "gh:PVTI_"+strconv.Itoa(i)); err != nil {
			t.Fatal(err)
		}
	}
	db.Close()
	out, err := f.run(t, "", "auth", "logout", "--provider", "github")
	if err != nil || !strings.Contains(out, "Dropped GitHub changes not sent yet: 2") || !strings.Contains(out, "asagao outbox discarded") {
		t.Fatalf("logout: %v\n%s", err, out)
	}
	if sqlCount(t, "SELECT count(*) FROM discarded_changes WHERE place = 'github'") != 2 {
		t.Error("the changes were not moved to the dropped ones")
	}
}

// With gh's token, logout leaves gh alone and says so.
func TestAuthLogoutGitHubWithGH(t *testing.T) {
	authTestEnv(t, "[github]\ntoken = \"gh\"\n")
	f := &fakeGitHubLogin{ghToken: "gho_fromgh"}
	out, err := f.run(t, "", "auth", "logout", "--provider", "github")
	if err != nil || !strings.Contains(out, "gh's login stays") || f.ghRuns != 0 {
		t.Fatalf("logout with gh: %v (gh runs %d)\n%s", err, f.ghRuns, out)
	}
}

// status shows GitHub only when it is used; --json keeps its keys and adds "github" then.
func TestAuthStatusGitHub(t *testing.T) {
	authTestEnv(t, "")
	f := &fakeGitHubLogin{}
	out, err := f.run(t, "", "auth", "status")
	if err != nil || strings.Contains(out, "GitHub") {
		t.Fatalf("status without GitHub: %v\n%s", err, out)
	}
	out, err = f.run(t, "", "--json", "auth", "status")
	if err != nil || strings.Contains(out, "github") {
		t.Fatalf("--json without GitHub: %v\n%s", err, out)
	}
	out, err = f.run(t, "", "auth", "status", "--provider", "github")
	if err != nil || !strings.Contains(out, "GitHub: not logged in") {
		t.Fatalf("--provider github before login: %v\n%s", err, out)
	}
	if _, err := f.run(t, "good\n", "auth", "login", "--provider", "github"); err != nil {
		t.Fatal(err)
	}
	out, err = f.run(t, "", "auth", "status")
	if err != nil || !strings.Contains(out, "GitHub: logged in as @kosuke") || !strings.Contains(out, "watching 0 repositories") {
		t.Fatalf("status after login: %v\n%s", err, out)
	}
	out, err = f.run(t, "", "--json", "auth", "status")
	var st struct {
		LoggedIn *bool `json:"logged_in"`
		GitHub   *struct {
			LoggedIn bool   `json:"logged_in"`
			Method   string `json:"method"`
			Login    string `json:"login"`
			Repos    *int   `json:"repos"`
		} `json:"github"`
	}
	if err != nil || json.Unmarshal([]byte(out), &st) != nil || st.LoggedIn == nil || st.GitHub == nil ||
		!st.GitHub.LoggedIn || st.GitHub.Method != "personal_access_token" || st.GitHub.Login != "kosuke" || st.GitHub.Repos == nil {
		t.Fatalf("--json after login: %v\n%s", err, out)
	}
	if strings.Contains(out, "good") {
		t.Errorf("the token is in the status:\n%s", out)
	}
	out, err = f.run(t, "", "auth", "status", "--provider", "asana")
	if err != nil || strings.Contains(out, "GitHub") {
		t.Fatalf("--provider asana: %v\n%s", err, out)
	}
}

// GitHub's store failing does not stop Asana's status (without --provider); with
// --provider github it is the error.
func TestAuthStatusGitHubStoreFails(t *testing.T) {
	authTestEnv(t, "")
	t.Setenv("ASANA_TOKEN", "asana-env")
	if err := os.MkdirAll(githubTokenFile().Path, 0o700); err != nil { // a directory: Load fails
		t.Fatal(err)
	}
	f := &fakeGitHubLogin{}
	out, err := f.run(t, "", "auth", "status")
	if err != nil || !strings.Contains(out, "ASANA_TOKEN") || strings.Contains(out, "GitHub") {
		t.Fatalf("status: %v\n%s", err, out)
	}
	if _, err := f.run(t, "", "auth", "status", "--provider", "github"); err == nil {
		t.Error("--provider github hid the store's error")
	}
}

// With gh's token, status runs gh (no network) and shows whether it gave a token.
func TestAuthStatusGitHubWithGH(t *testing.T) {
	authTestEnv(t, "[github]\ntoken = \"gh\"\nrepos = [\"o/r\", \"o/s\"]\n")
	f := &fakeGitHubLogin{ghToken: "gho_fromgh"}
	out, err := f.run(t, "", "auth", "status")
	if err != nil || !strings.Contains(out, "GitHub: using gh's token  watching 2 repositories") || f.checks != 0 {
		t.Fatalf("status with gh: %v\n%s", err, out)
	}
	f = &fakeGitHubLogin{ghErr: errors.New("github: gh is not installed (not found on PATH)")}
	out, err = f.run(t, "", "auth", "status")
	if err != nil || !strings.Contains(out, "cannot get gh's token") {
		t.Fatalf("status with gh missing: %v\n%s", err, out)
	}
}
