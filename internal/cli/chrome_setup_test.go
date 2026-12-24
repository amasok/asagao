package cli

import (
	"bytes"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/amasok/asagao/internal/chromehost"
	"github.com/amasok/asagao/internal/chromesetup"
	"github.com/amasok/asagao/internal/config"
	"github.com/amasok/asagao/internal/settings"
)

// asagao chrome install, uninstall and status (Issue #367) in a home folder of the test's.

// The extension's key gives the ID the host answers (Chromium's id_util.cc: the first 16
// bytes of the SHA-256 of the public key, each hex digit as a letter from a to p).
func TestExtensionID(t *testing.T) {
	b, err := fs.ReadFile(chromesetup.Extension(), "manifest.json")
	if err != nil {
		t.Fatal(err)
	}
	var m struct{ Key string }
	if err := json.Unmarshal(b, &m); err != nil {
		t.Fatal(err)
	}
	der, err := base64.StdEncoding.DecodeString(m.Key)
	if err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256(der)
	var id strings.Builder
	for _, c := range sum[:16] {
		id.WriteByte('a' + c>>4)
		id.WriteByte('a' + c&15)
	}
	if id.String() != chromehost.ExtensionID {
		t.Errorf("the key gives %s, the host answers %s", id.String(), chromehost.ExtensionID)
	}
}

// chromeHome is a home folder of its own, with an asagao to start.
func chromeHome(t *testing.T) (home, asagao string) {
	t.Helper()
	if _, err := chromesetup.HostFile(chromesetup.Chrome); err != nil {
		t.Skip("asagao chrome is not for this OS")
	}
	home, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("HOME", home)
	for k, dir := range map[string]string{"XDG_DATA_HOME": "data", "XDG_CONFIG_HOME": "config", "XDG_CACHE_HOME": "cache", "XDG_STATE_HOME": "state"} {
		t.Setenv(k, filepath.Join(home, dir))
	}
	t.Setenv("ASAGAO_LANG", "ja")
	asagao = filepath.Join(home, "asagao")
	if err := os.WriteFile(asagao, nil, 0o700); err != nil {
		t.Fatal(err)
	}
	was := chromeTarget
	t.Cleanup(func() { chromeTarget = was })
	chromeTarget = func() (string, error) { return asagao, nil }
	return home, asagao
}

func runChrome(t *testing.T, w Wiring, args ...string) (code int, stdout, stderr string) {
	t.Helper()
	var out, errOut bytes.Buffer
	code = run(w, append([]string{"chrome"}, args...), &out, &errOut)
	return code, out.String(), errOut.String()
}

func gone(path string) bool {
	_, err := os.Lstat(path)
	return errors.Is(err, fs.ErrNotExist)
}

func TestChromeInstallAndUninstall(t *testing.T) {
	home, _ := chromeHome(t)
	dir := filepath.Join(home, "data", "asagao", "chrome")
	file, err := chromesetup.HostFile(chromesetup.ChromeForTesting)
	if err != nil {
		t.Fatal(err)
	}
	code, out, _ := runChrome(t, testWiring(), "install", "--browser", "chrome-for-testing")
	if code != 0 || !strings.Contains(out, "Google Chrome for Testing から asagao を呼べるようにしました") || !strings.Contains(out, "  拡張: "+filepath.Join(dir, "extension")+"\n") {
		t.Fatalf("%d %s", code, out)
	}
	b, err := os.ReadFile(file)
	if err != nil || !strings.Contains(string(b), `"`+chromehost.Origin+`"`) {
		t.Errorf("%s %v", b, err)
	}
	if usual, _ := chromesetup.HostFile(chromesetup.Chrome); !gone(usual) {
		t.Error("Chrome's own setting was written too")
	}

	code, out, _ = runChrome(t, testWiring(), "install", "--json")
	var in struct{ Browser, Extension, Setting string }
	if err := json.Unmarshal([]byte(out), &in); err != nil || code != 0 || in.Browser != "chrome" || in.Extension != filepath.Join(dir, "extension") {
		t.Errorf("%d %s %v", code, out, err)
	}

	code, out, _ = runChrome(t, testWiring(), "uninstall")
	if code != 0 || !strings.Contains(out, "Google Chrome から asagao を呼べないように") || !strings.Contains(out, "Google Chrome for Testing がまだ使う") {
		t.Errorf("%d %s", code, out)
	}
	code, out, _ = runChrome(t, testWiring(), "uninstall", "--browser", "chrome-for-testing", "--json")
	if code != 0 || strings.Join(strings.Fields(out), "") != `{"browser":"chrome-for-testing","removed":true,"others":[]}` {
		t.Errorf("%d %s", code, out)
	}
	if !gone(dir) || !gone(file) {
		t.Error("something is left")
	}
	if code, out, _ = runChrome(t, testWiring(), "uninstall"); code != 0 || !strings.Contains(out, "設定はありませんでした") {
		t.Errorf("%d %s", code, out)
	}
	if !gone(dir) {
		t.Error("uninstall made the folder")
	}
}

// Uninstalled with another XDG_DATA_HOME than installed: the folder that is left is told,
// with nothing in it that a terminal acts on.
func TestChromeUninstallElsewhere(t *testing.T) {
	home, _ := chromeHome(t)
	was := filepath.Join(home, "was\x1b[31m\u202e")
	for _, args := range [][]string{{"uninstall", "--browser", "chromium"}, {"uninstall", "--browser", "chromium", "--json"}} {
		t.Setenv("XDG_DATA_HOME", was)
		if code, out, errOut := runChrome(t, testWiring(), "install", "--browser", "chromium"); code != 0 {
			t.Fatalf("%d %s %s", code, out, errOut)
		}
		t.Setenv("XDG_DATA_HOME", filepath.Join(home, "data"))
		code, out, _ := runChrome(t, testWiring(), args...)
		if code != 0 || !strings.Contains(out, filepath.Join("asagao", "chrome")) || strings.ContainsAny(out, "\x1b\u202e") || strings.Contains(out, `\u001b`) {
			t.Errorf("%v: %d %q", args, code, out)
		}
		if len(args) == 3 && !strings.Contains(out, "asagao chrome uninstall --browser chromium") { // (not Chrome's)
			t.Errorf("the command names no browser: %q", out)
		}
		if gone(filepath.Join(was, "asagao", "chrome", "host")) {
			t.Error("the other folder was touched")
		}
	}
}

// Nothing is written when others may write in the data folder, when asagao would be gone
// after an upgrade, or for a browser not known.
func TestChromeInstallRefuses(t *testing.T) {
	home, _ := chromeHome(t)
	file, _ := chromesetup.HostFile(chromesetup.Chrome)
	data := filepath.Join(home, "data", "asagao")
	if err := os.MkdirAll(data, 0o700); err != nil {
		t.Fatal(err)
	}
	refused := func(what string, args ...string) {
		t.Helper()
		if code, out, errOut := runChrome(t, testWiring(), append([]string{"install"}, args...)...); code != 1 || out != "" || errOut == "" {
			t.Errorf("%s: %d %q %q", what, code, out, errOut)
		}
		if !gone(file) || !gone(filepath.Join(data, "chrome", "host")) {
			t.Errorf("%s: written", what)
		}
	}
	refused("another browser", "--browser", "edge")
	if err := os.Chmod(data, 0o777); err != nil {
		t.Fatal(err)
	}
	refused("others write in the data folder")
	if err := os.Chmod(data, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(t.TempDir(), filepath.Join(data, "chrome")); err != nil {
		t.Fatal(err)
	}
	refused("the folder is a link")
	if err := os.Remove(filepath.Join(data, "chrome")); err != nil {
		t.Fatal(err)
	}
	chromeTarget = chromesetup.Target // the tests' own program, a temporary one
	t.Setenv("PATH", "")
	refused("a temporary asagao")
	chromeTarget = func() (string, error) { return "/asagao", nil }
	t.Setenv("XDG_DATA_HOME", "data")
	refused("a relative data folder")
	if !gone("data") {
		t.Error("a folder was made here")
	}
}

func TestChromeStatus(t *testing.T) {
	home, asagao := chromeHome(t)
	w := testWiring()
	w.MigrateLegacyDirs = func() error { t.Error("moved the old folders"); return nil }
	w.OpenStore = nil
	code, out, errOut := runChrome(t, w, "status")
	if code != 0 || errOut != "" || strings.Count(out, "直すには: asagao chrome install\n") != 3 || !strings.Contains(out, "呼ぶ asagao: 分かりません\n") ||
		!strings.Contains(out, "asagao を起動して、Asana にログインする") || !strings.Contains(out, "chrome://policy") {
		t.Errorf("%d %s%s", code, out, errOut)
	}
	if es, _ := os.ReadDir(home); len(es) != 1 {
		t.Errorf("status made %v", es)
	}

	if code, out, _ := runChrome(t, testWiring(), "install"); code != 0 {
		t.Fatal(out)
	}
	createStoreAt(t, filepath.Join(config.DataDir(), "store.db")).Close()
	code, out, _ = runChrome(t, w, "status", "--json")
	var s struct {
		SettingsError                             string `json:"settings_error"`
		Setting, Script, Asagao, Extension, Store struct{ Path, State string }
	}
	if err := json.Unmarshal([]byte(out), &s); err != nil || code != 0 {
		t.Fatalf("%d %s %v", code, out, err)
	}
	for _, it := range []struct{ Path, State string }{s.Setting, s.Script, s.Asagao, s.Extension, s.Store} {
		if it.State != "ok" || it.Path == "" {
			t.Errorf("%s", out)
		}
	}
	if s.Asagao.Path != asagao || s.SettingsError != "" {
		t.Errorf("%s", out)
	}
	if _, out, _ = runChrome(t, w, "status"); strings.Contains(out, "直すには") {
		t.Errorf("%s", out)
	}

	// settings that cannot be read, an older extension, a newer store: said, with what to do
	bumpSchema(t, filepath.Join(config.DataDir(), "store.db"))
	if err := os.WriteFile(filepath.Join(home, "data", "asagao", "chrome", "extension", "build.js"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	w.LoadSettings = func() (settings.Config, error) {
		return settings.Default(), errors.New("config.toml: line 3\x1b[31m")
	}
	code, out, _ = runChrome(t, w, "status")
	for _, want := range []string{"asagao の設定: config.toml: line 3", "asagao chrome install のあと、パネルの「読み込み直す」", "asagao を新しくする"} {
		if !strings.Contains(out, want) {
			t.Errorf("no %q in %s", want, out)
		}
	}
	if code != 0 || strings.Contains(out, "\x1b") {
		t.Errorf("%d %q", code, out)
	}
}

// Settings that cannot be read do not keep the user from taking it away.
func TestChromeUninstallBrokenSettings(t *testing.T) {
	home, _ := chromeHome(t)
	if code, out, _ := runChrome(t, testWiring(), "install"); code != 0 {
		t.Fatal(out)
	}
	w := testWiring()
	w.LoadSettings = func() (settings.Config, error) { return settings.Config{}, errors.New("config.toml: line 3") }
	if code, _, errOut := runChrome(t, w, "uninstall"); code != 0 || !gone(filepath.Join(home, "data", "asagao", "chrome")) {
		t.Errorf("%d %s", code, errOut)
	}
}

// hello has the hash of the extension's files of this asagao.
func TestChromeHostExtensionHash(t *testing.T) {
	newApprovalCLI(t, "", 0o600, "")
	h := startChromeHost(t, testWiring())
	if a := h.ask("hello"); a.Data.Extension != chromesetup.Hash() || a.Data.Extension == "" {
		t.Errorf("%+v", a)
	}
	if err := h.end(); err != nil {
		t.Error(err)
	}
}
