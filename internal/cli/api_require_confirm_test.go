package cli

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/amasok/asagao/internal/auth"
	"github.com/amasok/asagao/internal/config"
	"github.com/amasok/asagao/internal/settings"
)

// Issue #195: with [write] require_confirm on, `asagao api` refuses what changes Asana
// (POST, PUT, DELETE) and sends nothing; GET and --dry-run go on as before.

// runAPIRequired runs `asagao api ...` against f as runAPICLI does, with config.toml's
// [write] require_confirm = on.
func runAPIRequired(t *testing.T, f *fakeRawAsana, on string, args ...string) (stdout string, err error) {
	t.Helper()
	t.Setenv("XDG_DATA_HOME", t.TempDir())
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv(auth.EnvToken, "test-pat")
	if err := os.MkdirAll(filepath.Dir(config.FilePath()), 0o700); err != nil {
		t.Fatal(err)
	}
	cfg := "[write]\nrequire_confirm = " + on + "\n"
	if err := os.WriteFile(config.FilePath(), []byte(cfg), 0o600); err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(f)
	t.Cleanup(srv.Close)
	cmd := newTestRoot(srv.URL)
	var out, errOut bytes.Buffer
	cmd.SetOut(&out)
	cmd.SetErr(&errOut)
	cmd.SetIn(strings.NewReader(""))
	cmd.SetArgs(append([]string{"api"}, args...))
	err = cmd.ExecuteContext(context.Background())
	return out.String(), err
}

func okRawAsana() *fakeRawAsana {
	return &fakeRawAsana{reply: func(w http.ResponseWriter, r *http.Request) { fmt.Fprint(w, `{"data":{}}`) }}
}

func TestAPIRequireConfirmRefusesWrites(t *testing.T) {
	for _, args := range [][]string{
		{"-X", "POST", "/tasks", "-f", "name=x"},
		{"-X", "post", "/tasks", "-f", "name=x"},
		{"-X", "PUT", "/tasks/1", "-F", "completed=true"},
		{"--method", "Put", "/tasks/1", "-f", "name=y"},
		{"-X", "DELETE", "/tasks/1"},
		{"-X", "delete", "/stories/1"},
	} {
		t.Run(strings.Join(args, " "), func(t *testing.T) {
			f := okRawAsana()
			_, err := runAPIRequired(t, f, "true", args...)
			if !errors.Is(err, errAPIConfirmRequired) {
				t.Fatalf("err = %v", err)
			}
			for _, want := range []string{"task field", "comment", "--dry-run"} {
				if !strings.Contains(err.Error(), want) {
					t.Errorf("the refusal does not point to %q: %v", want, err)
				}
			}
			if len(f.calls) != 0 {
				t.Errorf("sent: %q", f.calls)
			}
		})
	}
}

// A GET that asks Asana to take it as another method (opt_method) is sent nowhere, however
// it is written, with the settings on or off; only the key counts, not a value.
func TestAPIRefusesMethodOption(t *testing.T) {
	for _, args := range [][]string{
		{"/tasks/1?opt_method=PUT&completed=true"},
		{"/tasks/1", "-f", "opt_method=delete"},
		{"/tasks/1", "-F", "OPT_METHOD=PUT"},
		{"/tasks/1", "-f", "opt_method[]=PUT"},
		{"/tasks/1", "-f", "options[method]=PUT"},
		{"/tasks/1", "-f", `options={"method":"PUT"}`},
		{"/tasks/1?%6fpt_method=PUT"},
		{"/tasks/1?a=1;opt_method=PUT"},
		{"/tasks/1?a=%zz&opt_method=PUT"},
		{"/tasks", "--paginate", "-f", "opt_method=POST"},
		{"-X", "DELETE", "/tasks/1", "-f", "opt_method=PUT"},
	} {
		for _, on := range []string{"true", "false"} {
			f := okRawAsana()
			if _, err := runAPIRequired(t, f, on, args...); err == nil || len(f.calls) != 0 {
				t.Errorf("%q, require_confirm %s: err %v, sent %q", args, on, err, f.calls)
			}
		}
	}
	f := okRawAsana()
	if _, err := runAPIRequired(t, f, "true", "/workspaces/1/tasks/search", "-f", "text=opt_method"); err != nil || len(f.calls) != 1 {
		t.Errorf("a value: err %v, sent %q", err, f.calls)
	}
}

func TestAPIRequireConfirmLetsReadsAndDryRun(t *testing.T) {
	f := okRawAsana()
	if _, err := runAPIRequired(t, f, "true", "/users/me"); err != nil {
		t.Fatalf("GET: %v", err)
	}
	if len(f.calls) != 1 {
		t.Errorf("GET calls = %q", f.calls)
	}
	f = okRawAsana()
	out, err := runAPIRequired(t, f, "true", "-X", "POST", "/tasks", "-f", "name=x", "--dry-run")
	if err != nil {
		t.Fatalf("dry run: %v", err)
	}
	if !strings.HasPrefix(out, "POST /tasks") || len(f.calls) != 0 {
		t.Errorf("dry run: out %q, calls %q", out, f.calls)
	}
	f = okRawAsana()
	if _, err := runAPIRequired(t, f, "false", "-X", "DELETE", "/tasks/1"); err != nil {
		t.Fatalf("not required: %v", err)
	}
	if len(f.calls) != 1 {
		t.Errorf("not required: calls = %q", f.calls)
	}
}

// The help of the commands require_confirm covers lists what it covers; api's help says
// its writes are refused.
func TestRequireConfirmHelp(t *testing.T) {
	root := NewRoot(Wiring{})
	for _, path := range [][]string{{"task", "field"}, {"comment", "add"}, {"comment", "edit"}, {"comment", "delete"}, {"api"}} {
		c, _, err := root.Find(path)
		if err != nil {
			t.Fatal(err)
		}
		for _, want := range []string{"[write] require_confirm", "task field", "comment", "--dry-run"} {
			if !strings.Contains(c.Long, want) {
				t.Errorf("%v: the help lacks %q", path, want)
			}
		}
	}
}

// Settings that cannot be read when the write is about to go count as required.
func TestAPIWriteAllowedUnreadSettings(t *testing.T) {
	load := func() (settings.Config, error) { return settings.Config{}, errors.New("broken") }
	if err := apiWriteAllowed(http.MethodPost, false, load); !errors.Is(err, errAPIConfirmRequired) {
		t.Errorf("POST = %v", err)
	}
	if err := apiWriteAllowed(http.MethodGet, false, load); err != nil {
		t.Errorf("GET = %v", err)
	}
}
