package cli

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	usecase "github.com/amasok/asagao/internal/app"
	"github.com/amasok/asagao/internal/settings"
	"github.com/amasok/asagao/internal/webauthn"
)

// asagao web's command (Issue #247 段 3, design.md 1 章): it starts only when it may
// (else exit code 2 and nothing listened on), and prints or opens one URL.

type fakeCreds struct {
	creds []webauthn.Credential
	err   error
}

func (f fakeCreds) Load() ([]webauthn.Credential, error) { return f.creds, f.err }
func (fakeCreds) Add(webauthn.Credential) error          { return errors.New("no") }
func (fakeCreds) Remove([]byte) error                    { return errors.New("no") }
func (fakeCreds) RaiseSignCount([]byte, uint32) error    { return errors.New("no") }
func (f *fakeWebServer) IssueURL(path string) (string, error) {
	f.issued++
	return "http://localhost:1/t?x" + path, nil
}
func (f *fakeWebServer) Done() <-chan struct{} { return f.done }
func (f *fakeWebServer) Close()                { f.closed = true }

type fakeWebServer struct {
	issued int
	closed bool
	done   chan struct{}
	start  WebStart
}

// webWiring is the test wiring with asagao web on, a passkey and a key that checks; the
// server it opens stops at once.
func webWiring(srv *fakeWebServer, opened *int) Wiring {
	w := testWiring()
	w.WebApprovalEnabled = func(cfg settings.Config, _ error) bool { return cfg.WebApproval.Enabled }
	w.WebCredentials = func() usecase.WebCredentials {
		return fakeCreds{creds: []webauthn.Credential{{ID: []byte{1}}}}
	}
	w.CheckApprovalKey = func() error { return nil }
	w.OpenWeb = func(_ context.Context, in WebStart) (WebServer, error) {
		*opened++
		srv.start = in
		return srv, nil
	}
	return w
}

func webEnv(t *testing.T, config string) {
	t.Helper()
	t.Setenv("XDG_DATA_HOME", t.TempDir())
	cfgHome := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", cfgHome)
	t.Setenv("ASAGAO_LANG", "en")
	if config != "" {
		dir := filepath.Join(cfgHome, "asagao")
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "config.toml"), []byte(config), 0o600); err != nil {
			t.Fatal(err)
		}
	}
}

const webOn = "[web_approval]\nenabled = true\n"

func stopped() *fakeWebServer {
	s := &fakeWebServer{done: make(chan struct{})}
	close(s.done)
	return s
}

func TestWebPrintURL(t *testing.T) {
	webEnv(t, webOn)
	srv, opened := stopped(), 0
	browserOpened := 0
	old := webOpenBrowser
	webOpenBrowser = func(string) error { browserOpened++; return nil }
	t.Cleanup(func() { webOpenBrowser = old })
	out, errOut, code := runSplit(t, webWiring(srv, &opened), "web", "--print-url")
	if code != 0 || opened != 1 || srv.issued != 1 || !srv.closed {
		t.Fatalf("code %d, opened %d, issued %d, closed %v: %s", code, opened, srv.issued, srv.closed, errOut)
	}
	if lines := strings.Split(strings.TrimSpace(out), "\n"); len(lines) != 1 || !strings.HasPrefix(lines[0], "http://localhost:") {
		t.Errorf("stdout = %q", out)
	}
	if browserOpened != 0 {
		t.Error("--print-url opened the browser")
	}
	if srv.start.App == nil || srv.start.Remote == nil || srv.start.SchemaChanged == nil {
		t.Errorf("started with %+v", srv.start)
	}
	// without --print-url the browser is opened and nothing is printed
	srv = stopped()
	out, _, code = runSplit(t, webWiring(srv, &opened), "web")
	if code != 0 || browserOpened != 1 || out != "" {
		t.Errorf("code %d, browser %d, stdout %q", code, browserOpened, out)
	}
	// --serve neither
	srv = stopped()
	out, _, code = runSplit(t, webWiring(srv, &opened), "web", "--serve")
	if code != 0 || browserOpened != 1 || out != "" || srv.issued != 0 {
		t.Errorf("--serve: code %d, browser %d, stdout %q, issued %d", code, browserOpened, out, srv.issued)
	}
}

// What stops asagao web from starting gives exit code 2, and nothing is listened on.
func TestWebRefusals(t *testing.T) {
	cases := []struct {
		name   string
		config string
		edit   func(*Wiring)
		goos   string
		want   string
	}{
		{name: "off", config: "", want: "off"},
		{name: "windows", config: webOn, goos: "windows", want: "Windows"},
		{name: "no passkey", config: webOn, edit: func(w *Wiring) {
			w.WebCredentials = func() usecase.WebCredentials { return fakeCreds{} }
		}, want: "no passkey"},
		{name: "bad passkeys", config: webOn, edit: func(w *Wiring) {
			w.WebCredentials = func() usecase.WebCredentials { return fakeCreds{err: errors.New("broken")} }
		}, want: "broken"},
		{name: "no key", config: webOn, edit: func(w *Wiring) {
			w.CheckApprovalKey = func() error { return errors.New("not there") }
		}, want: "not there"},
		{name: "not wired", config: webOn, edit: func(w *Wiring) { w.OpenWeb = nil }, want: "cannot run"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			webEnv(t, c.config)
			if c.goos != "" {
				old := webGOOS
				webGOOS = c.goos
				t.Cleanup(func() { webGOOS = old })
			}
			opened := 0
			w := webWiring(stopped(), &opened)
			if c.edit != nil {
				c.edit(&w)
			}
			out, errOut, code := runSplit(t, w, "web", "--print-url")
			if code != 2 || opened != 0 || out != "" || !strings.Contains(errOut, c.want) {
				t.Errorf("code %d, opened %d, stdout %q, stderr %q", code, opened, out, errOut)
			}
		})
	}
}

// Others can write config.toml: off even with enabled = true.
func TestWebOthersCanWrite(t *testing.T) {
	webEnv(t, webOn)
	path := filepath.Join(os.Getenv("XDG_CONFIG_HOME"), "asagao", "config.toml")
	if err := os.Chmod(path, 0o666); err != nil {
		t.Fatal(err)
	}
	opened := 0
	_, errOut, code := runSplit(t, webWiring(stopped(), &opened), "web")
	if code != 2 || opened != 0 || !strings.Contains(errOut, "others can write") {
		t.Errorf("code %d, opened %d: %s", code, opened, errOut)
	}
}

// A settings file that cannot be read makes asagao web off (exit code 2), not an error.
func TestWebBadConfig(t *testing.T) {
	webEnv(t, webOn+"[web_approval\nenabled = \n")
	opened := 0
	out, errOut, code := runSplit(t, webWiring(stopped(), &opened), "web", "--print-url")
	if code != 2 || opened != 0 || out != "" || !strings.Contains(errOut, "asagao web is off") {
		t.Errorf("code %d, opened %d, stdout %q: %s", code, opened, out, errOut)
	}
}

// Another command's error is still exit code 1.
func TestExitCodeOne(t *testing.T) {
	if exitCode(errors.New("x")) != 1 || exitCode(webRefused(tWebOff)) != 2 {
		t.Error("exit codes")
	}
}
