package cli

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"net/http"
	"net/http/httptest"

	"github.com/amasok/asagao/internal/auth"
	"github.com/amasok/asagao/internal/config"
	"github.com/amasok/asagao/internal/settings"
)

// Attacks on Issue #195: ways for `asagao api` to get a write past [write] require_confirm.

// runAPIWithConfig runs `asagao api ...` against f with config.toml set to cfgText
// (nil: not written; dirConfig: config.toml is a folder) and load wrapping config.Load.
func runAPIWithConfig(t *testing.T, f *fakeRawAsana, cfgText *string, wrap func(func() (settings.Config, error)) func() (settings.Config, error), stdin string, args ...string) (string, error) {
	t.Helper()
	t.Setenv("XDG_DATA_HOME", t.TempDir())
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv(auth.EnvToken, "secret-pat-xyz")
	if cfgText != nil {
		p := config.FilePath()
		if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
			t.Fatal(err)
		}
		if *cfgText == dirConfig {
			if err := os.Mkdir(p, 0o700); err != nil {
				t.Fatal(err)
			}
		} else if err := os.WriteFile(p, []byte(*cfgText), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	srv := httptest.NewServer(f)
	t.Cleanup(srv.Close)
	w := testWiring()
	if wrap != nil {
		w.LoadSettings = wrap(w.LoadSettings)
	}
	cmd := newRoot(&app{wiring: w, baseURL: srv.URL})
	var out, errOut bytes.Buffer
	cmd.SetOut(&out)
	cmd.SetErr(&errOut)
	cmd.SetIn(strings.NewReader(stdin))
	cmd.SetArgs(append([]string{"api"}, args...))
	err := cmd.ExecuteContext(context.Background())
	return out.String() + errOut.String(), err
}

const dirConfig = "\x00dir"

func strp(s string) *string { return &s }

// Spellings of the method and flag combinations: whatever is sent is never a write while
// require_confirm is on.
func TestAPIRequireConfirmAttackMethodSpellings(t *testing.T) {
	cfg := strp("[write]\nrequire_confirm = true\n")
	for name, args := range map[string][]string{
		"mixed case":        {"-X", "pOsT", "/tasks"},
		"long flag":         {"--method=delete", "/tasks/1"},
		"twice, last wins":  {"-X", "GET", "-X", "POST", "/tasks", "-f", "a=b"},
		"twice, put last":   {"-X", "DELETE", "-X", "put", "/tasks/1"},
		"leading space":     {"-X", " POST", "/tasks"},
		"trailing space":    {"-X", "POST ", "/tasks"},
		"trailing newline":  {"-X", "POST\n", "/tasks"},
		"empty method":      {"-X", "", "/tasks"},
		"patch":             {"-X", "PATCH", "/tasks/1"},
		"head":              {"-X", "HEAD", "/tasks/1"},
		"post with input":   {"-X", "POST", "/tasks", "--input", "-"},
		"put with input":    {"-X", "PUT", "/tasks/1", "--input", "-"},
		"delete with input": {"-X", "DELETE", "/tasks/1", "--input", "-"},
		"post paginate":     {"-X", "POST", "/tasks", "--paginate"},
		"delete paginate":   {"-X", "DELETE", "/tasks/1", "--paginate"},
		"query smuggle":     {"-X", "POST", "/tasks?x=1#frag"},
	} {
		t.Run(name, func(t *testing.T) {
			f := okRawAsana()
			out, err := runAPIWithConfig(t, f, cfg, nil, `{"data":{"name":"x"}}`, args...)
			if err == nil {
				t.Fatalf("no error, out %q", out)
			}
			if len(f.calls) != 0 {
				t.Errorf("reached the server: %q (err %v)", f.calls, err)
			}
			if strings.Contains(err.Error(), "secret-pat-xyz") || strings.Contains(out, "secret-pat-xyz") {
				t.Errorf("token leaked: %v / %q", err, out)
			}
		})
	}
}

// A read is still sent with the other spellings of the method, and with require_confirm on.
func TestAPIRequireConfirmAttackReadsStillGo(t *testing.T) {
	cfg := strp("[write]\nrequire_confirm = true\n")
	for name, args := range map[string][]string{
		"lowercase get":     {"-X", "get", "/users/me"},
		"post then get":     {"-X", "POST", "-X", "GET", "/users/me"},
		"paginate":          {"/tasks", "--paginate"},
		"dry-run delete":    {"-X", "DELETE", "/tasks/1", "--dry-run"},
		"dry-run post json": {"-X", "POST", "/tasks", "--input", "-", "--dry-run"},
	} {
		t.Run(name, func(t *testing.T) {
			f := okRawAsana()
			f.reply = func(w http.ResponseWriter, r *http.Request) {
				_, _ = w.Write([]byte(`{"data":[],"next_page":null}`))
			}
			_, err := runAPIWithConfig(t, f, cfg, nil, `{"data":{}}`, args...)
			if err != nil {
				t.Fatalf("err = %v", err)
			}
			wantCalls := 1
			if strings.Contains(name, "dry-run") {
				wantCalls = 0
			}
			if len(f.calls) != wantCalls {
				t.Errorf("calls = %q, want %d", f.calls, wantCalls)
			}
		})
	}
}

// Shapes of config.toml that mean require_confirm = true (or cannot be read): a write
// never reaches the server.
func TestAPIRequireConfirmAttackConfigShapes(t *testing.T) {
	for name, c := range map[string]*string{
		"inline table":      strp("write = { require_confirm = true }\n"),
		"dotted key":        strp("write.require_confirm = true\n"),
		"trailing comment":  strp("[write]\nrequire_confirm = true # on\n"),
		"with other tables": strp("[agent]\ntimeout = \"5s\"\n\n[write]\nrequire_confirm = true\n\n[tui]\n"),
		"string value":      strp("[write]\nrequire_confirm = \"true\"\n"),
		"int value":         strp("[write]\nrequire_confirm = 1\n"),
		"broken toml":       strp("[write\nrequire_confirm = true\n"),
		"folder":            strp(dirConfig),
	} {
		t.Run(name, func(t *testing.T) {
			f := okRawAsana()
			out, err := runAPIWithConfig(t, f, c, nil, "", "-X", "POST", "/tasks", "-f", "name=x")
			if err == nil {
				t.Fatalf("no error, out %q", out)
			}
			if len(f.calls) != 0 {
				t.Errorf("reached the server: %q", f.calls)
			}
		})
	}
}

// With require_confirm off (or absent), a write is sent as before.
func TestAPIRequireConfirmAttackOffStillSends(t *testing.T) {
	for name, c := range map[string]*string{
		"absent file": nil,
		"empty file":  strp(""),
		"false":       strp("[write]\nrequire_confirm = false\n"),
		"other table": strp("[tui]\n"),
		"commented":   strp("[write]\n# require_confirm = true\n"),
		"wrong table": strp("[agent]\nrequire_confirm = true\n"),
	} {
		t.Run(name, func(t *testing.T) {
			f := okRawAsana()
			if _, err := runAPIWithConfig(t, f, c, nil, "", "-X", "POST", "/tasks", "-f", "name=x"); err != nil {
				t.Fatalf("err = %v", err)
			}
			if len(f.calls) != 1 {
				t.Errorf("calls = %q", f.calls)
			}
		})
	}
}

// The first read of the settings (before the command) works but the second (the one that
// decides on the write) fails or says "on": nothing is sent. A second read that says "off"
// after the first said "on" is the settings changed on disk: that one is honored.
func TestAPIRequireConfirmAttackSecondReadFails(t *testing.T) {
	f := okRawAsana()
	calls := 0
	boom := errors.New("disk gone")
	wrap := func(real func() (settings.Config, error)) func() (settings.Config, error) {
		return func() (settings.Config, error) {
			calls++
			if calls >= 2 {
				return settings.Config{}, boom
			}
			return real()
		}
	}
	out, err := runAPIWithConfig(t, f, strp("[write]\nrequire_confirm = false\n"), wrap, "", "-X", "DELETE", "/tasks/1")
	if !errors.Is(err, errAPIConfirmRequired) || !strings.Contains(err.Error(), boom.Error()) {
		t.Fatalf("err = %v, out %q", err, out)
	}
	if len(f.calls) != 0 {
		t.Errorf("reached the server: %q", f.calls)
	}
	if strings.Contains(err.Error(), "secret-pat-xyz") {
		t.Errorf("token leaked: %v", err)
	}
	if calls != 2 {
		t.Errorf("settings read %d times", calls)
	}
}

// A read does not depend on the second read of the settings: a failing reload does not
// stop a GET.
func TestAPIRequireConfirmAttackGetIgnoresReload(t *testing.T) {
	f := okRawAsana()
	calls := 0
	wrap := func(real func() (settings.Config, error)) func() (settings.Config, error) {
		return func() (settings.Config, error) {
			calls++
			if calls >= 2 {
				return settings.Config{}, errors.New("disk gone")
			}
			return real()
		}
	}
	if _, err := runAPIWithConfig(t, f, strp("[write]\nrequire_confirm = true\n"), wrap, "", "/users/me"); err != nil {
		t.Fatalf("err = %v", err)
	}
	if len(f.calls) != 1 {
		t.Errorf("calls = %q", f.calls)
	}
}

// The refusal comes before the token is looked up: with no login at all the error is still
// the refusal, and an unknown --input file is not read before it.
func TestAPIRequireConfirmAttackRefusalNeedsNoLoginOrInput(t *testing.T) {
	f := okRawAsana()
	t.Setenv("XDG_DATA_HOME", t.TempDir())
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv(auth.EnvToken, "")
	p := config.FilePath()
	if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte("[write]\nrequire_confirm = true\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(f)
	defer srv.Close()
	cmd := newRoot(&app{wiring: testWiring(), baseURL: srv.URL})
	cmd.SetArgs([]string{"api", "-X", "POST", "/tasks", "-f", "name=x"})
	cmd.SetOut(&bytes.Buffer{})
	cmd.SetErr(&bytes.Buffer{})
	if err := cmd.ExecuteContext(context.Background()); !errors.Is(err, errAPIConfirmRequired) {
		t.Fatalf("err = %v", err)
	}
	if len(f.calls) != 0 {
		t.Errorf("reached the server: %q", f.calls)
	}
}
