package cli

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/amasok/asagao/internal/chromehost"
	"github.com/amasok/asagao/internal/chromesetup"
	"github.com/amasok/asagao/internal/config"
	"github.com/amasok/asagao/internal/settings"
)

// Attacks on asagao chrome status, uninstall and host (Issue #367).

// snapshot is every file under root with its mode and contents. SQLite's shared-memory and
// write-ahead files are left out: reading a store may make them.
func snapshot(t *testing.T, root string) map[string]string {
	t.Helper()
	out := map[string]string{}
	err := filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if strings.HasSuffix(p, "-wal") || strings.HasSuffix(p, "-shm") {
			return nil
		}
		fi, err := d.Info()
		if err != nil {
			return err
		}
		var b []byte
		if fi.Mode().IsRegular() {
			if b, err = os.ReadFile(p); err != nil {
				return err
			}
		}
		out[p] = fi.Mode().String() + " " + string(b)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

// setSchema moves the version of the store at path by delta.
func setSchema(t *testing.T, path string, delta int) {
	t.Helper()
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	var v int
	if err := db.QueryRow("PRAGMA user_version").Scan(&v); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(fmt.Sprintf("PRAGMA user_version = %d", v+delta)); err != nil {
		t.Fatal(err)
	}
}

// statusWiring fails the test if status moves folders or opens the store to write.
func statusWiring(t *testing.T) Wiring {
	w := testWiring()
	w.MigrateLegacyDirs = func() error { t.Error("moved the old folders"); return nil }
	w.OpenStore = func(context.Context, string) (*Local, error) {
		t.Error("opened the store to write")
		return nil, errors.New("no")
	}
	return w
}

func TestChromeStatusStoreStates(t *testing.T) {
	for _, tc := range []struct {
		state string
		make  func(t *testing.T, path string)
	}{
		{"missing", func(*testing.T, string) {}},
		{"ok", func(t *testing.T, path string) { createStoreAt(t, path).Close() }},
		{"new", func(t *testing.T, path string) { createStoreAt(t, path).Close(); bumpSchema(t, path) }},
		{"old", func(t *testing.T, path string) { createStoreAt(t, path).Close(); setSchema(t, path, -1) }},
		{"unreadable", func(t *testing.T, path string) {
			if err := os.WriteFile(path, []byte(strings.Repeat("not a database ", 500)), 0o600); err != nil {
				t.Fatal(err)
			}
		}},
		{"unreadable", func(t *testing.T, path string) {
			if err := os.Mkdir(path, 0o700); err != nil {
				t.Fatal(err)
			}
		}},
	} {
		home, _ := chromeHome(t)
		path := filepath.Join(config.DataDir(), "store.db")
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			t.Fatal(err)
		}
		tc.make(t, path)
		before := snapshot(t, home)
		code, out, errOut := runChrome(t, statusWiring(t), "status", "--json")
		var s struct{ Store struct{ State string } }
		if err := json.Unmarshal([]byte(out), &s); err != nil || code != 0 || errOut != "" {
			t.Fatalf("%s: %d %q %q %v", tc.state, code, out, errOut, err)
		}
		if s.Store.State != tc.state {
			t.Errorf("%s: %s", tc.state, out)
		}
		if after := snapshot(t, home); !reflect.DeepEqual(before, after) {
			for p := range after {
				if before[p] != after[p] {
					t.Errorf("%s: status wrote %s", tc.state, p)
				}
			}
		}
		if code, out, _ = runChrome(t, statusWiring(t), "status"); code != 0 || !strings.Contains(out, "chrome://policy") {
			t.Errorf("%s: %d %s", tc.state, code, out)
		}
	}
}

// Broken settings stop neither status nor its JSON, and control characters of the error do
// not reach the terminal.
func TestChromeStatusBrokenSettings(t *testing.T) {
	chromeHome(t)
	w := statusWiring(t)
	w.LoadSettings = func() (settings.Config, error) {
		return settings.Config{}, errors.New("config.toml: \x1b]0;x\x07 \u202e bad \u009b31m")
	}
	for _, args := range [][]string{{"status"}, {"status", "--json"}} {
		code, out, errOut := runChrome(t, w, args...)
		if code != 0 || errOut != "" {
			t.Errorf("%v: %d %q", args, code, errOut)
		}
		for _, bad := range []string{"\x1b", "\x07", "\u009b", "\u202e"} {
			if strings.Contains(out, bad) {
				t.Errorf("%v: %q in %q", args, bad, out)
			}
		}
	}
}

func TestChromeStatusAndUninstallUnknownBrowser(t *testing.T) {
	home, _ := chromeHome(t)
	if code, out, _ := runChrome(t, testWiring(), "install"); code != 0 {
		t.Fatal(out)
	}
	before := snapshot(t, home)
	for _, sub := range []string{"status", "uninstall", "install"} {
		for _, b := range []string{"", "Chrome", "../../x", "chrome,chromium"} {
			if code, _, errOut := runChrome(t, testWiring(), sub, "--browser="+b); code == 0 || errOut == "" {
				t.Errorf("%s %q: %d", sub, b, code)
			}
		}
		if code, _, _ := runChrome(t, testWiring(), sub, "extra"); code == 0 {
			t.Errorf("%s: an argument is taken", sub)
		}
	}
	if !reflect.DeepEqual(snapshot(t, home), before) {
		t.Error("something changed")
	}
}

// Without the folder, uninstall and status make none, whatever XDG_DATA_HOME says.
func TestChromeUninstallMakesNothing(t *testing.T) {
	home, _ := chromeHome(t)
	before := snapshot(t, home)
	if code, out, errOut := runChrome(t, testWiring(), "uninstall"); code != 0 {
		t.Fatalf("%s %s", out, errOut)
	}
	if code, _, errOut := runChrome(t, statusWiring(t), "status"); code != 0 {
		t.Fatal(errOut)
	}
	if after := snapshot(t, home); !reflect.DeepEqual(before, after) {
		t.Errorf("made something: %v", after)
	}
	t.Chdir(home)
	t.Setenv("XDG_DATA_HOME", "rel")
	for _, sub := range []string{"uninstall", "status"} {
		if code, _, _ := runChrome(t, testWiring(), sub); code == 0 {
			t.Errorf("%s: a relative data folder is taken", sub)
		}
	}
	if !gone(filepath.Join(home, "rel")) {
		t.Error("a folder was made")
	}
}

// Only the extension's own origin, as the first argument, is answered: nothing is read for
// the others, nothing is written on standard output, and the argument is not echoed.
func TestChromeHostOrigins(t *testing.T) {
	chromeHome(t)
	w := testWiring()
	w.LoadSettings = func() (settings.Config, error) { t.Error("read the settings"); return settings.Default(), nil }
	w.MigrateLegacyDirs = func() error { t.Error("moved folders"); return nil }
	w.OpenStore = nil
	w.OpenStoreReadOnly = nil
	o := chromehost.Origin
	for _, args := range [][]string{
		{},
		{""},
		{strings.TrimSuffix(o, "/")},
		{o + "x"},
		{o + "/"},
		{" " + o},
		{o + "\n"},
		{o + "\x00"},
		{strings.ToUpper(o)},
		{"chrome-extension://*/"},
		{chromehost.ExtensionID},
		{"--help"},
		{"-h"},
		{"--json", o},
		{"--parent-window=0", o},
		{"--", o},
		{"SECRET-ARGUMENT"},
	} {
		code, out, errOut := runChrome(t, w, append([]string{"host"}, args...)...)
		if code != 2 || out != "" {
			t.Errorf("%q: %d %q %q", args, code, out, errOut)
		}
		if strings.Contains(errOut, "SECRET") {
			t.Errorf("echoed: %q", errOut)
		}
	}
}

// Every program that may call is in the setting, and it is only the extension.
func TestChromeSettingOrigins(t *testing.T) {
	chromeHome(t)
	for _, b := range chromesetup.Browsers {
		if code, out, errOut := runChrome(t, testWiring(), "install", "--browser", string(b)); code != 0 {
			t.Fatal(out, errOut)
		}
		file, err := chromesetup.HostFile(b)
		if err != nil {
			t.Fatal(err)
		}
		raw, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		var s struct {
			AllowedOrigins []string `json:"allowed_origins"`
		}
		if err := json.Unmarshal(raw, &s); err != nil || len(s.AllowedOrigins) != 1 || s.AllowedOrigins[0] != chromehost.Origin {
			t.Errorf("%s: %s %v", b, raw, err)
		}
	}
}
