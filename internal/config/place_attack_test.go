package config

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

// The settings' folder, not only config.toml, decides whether others can change the
// settings: whoever can write the folder can take config.toml away or put a link to an
// empty file of the user's in its place, and so turn the approvals off.
func TestApprovalPlaceOthersCanReplace(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("no unix permissions")
	}
	const body = "[write]\napproval = \"off\"\n[web_approval]\nenabled = true\n"
	setup := func(t *testing.T) (home, dir string) {
		t.Helper()
		home = t.TempDir()
		t.Setenv("XDG_CONFIG_HOME", home)
		dir = filepath.Dir(FilePath())
		return home, dir
	}
	write := func(t *testing.T, path string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	chmod := func(t *testing.T, p string, m os.FileMode) {
		t.Helper()
		if err := os.Chmod(p, m); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = os.Chmod(p, 0o700) })
	}
	for _, tc := range []struct {
		name   string
		prep   func(t *testing.T)
		unsafe bool
	}{
		{"folder 0700", func(t *testing.T) { _, d := setup(t); write(t, filepath.Join(d, "config.toml")) }, false},
		{"folder 0755", func(t *testing.T) {
			_, d := setup(t)
			write(t, filepath.Join(d, "config.toml"))
			chmod(t, d, 0o755)
		}, false},
		{"no folder", func(t *testing.T) { setup(t) }, false},
		{"folder, no file", func(t *testing.T) {
			_, d := setup(t)
			if err := os.Mkdir(d, 0o700); err != nil {
				t.Fatal(err)
			}
		}, false},
		{"folder 0777", func(t *testing.T) {
			_, d := setup(t)
			write(t, filepath.Join(d, "config.toml"))
			chmod(t, d, 0o777)
		}, true},
		{"folder 0770", func(t *testing.T) {
			_, d := setup(t)
			write(t, filepath.Join(d, "config.toml"))
			chmod(t, d, 0o770)
		}, true},
		{"folder 0777, no file", func(t *testing.T) {
			_, d := setup(t)
			if err := os.Mkdir(d, 0o700); err != nil {
				t.Fatal(err)
			}
			chmod(t, d, 0o777)
		}, true},
		{"folder above 0777", func(t *testing.T) {
			h, d := setup(t)
			write(t, filepath.Join(d, "config.toml"))
			chmod(t, h, 0o777)
		}, true},
		{"folder above 0777, no folder", func(t *testing.T) {
			h, _ := setup(t)
			chmod(t, h, 0o777)
		}, true},
		{"folder is a link", func(t *testing.T) {
			_, d := setup(t)
			real := filepath.Join(t.TempDir(), "real")
			write(t, filepath.Join(real, "config.toml"))
			if err := os.MkdirAll(filepath.Dir(d), 0o700); err != nil {
				t.Fatal(err)
			}
			if err := os.Symlink(real, d); err != nil {
				t.Fatal(err)
			}
		}, true},
		{"config.toml is a link", func(t *testing.T) {
			_, d := setup(t)
			real := filepath.Join(t.TempDir(), "real.toml")
			write(t, real)
			if err := os.Mkdir(d, 0o700); err != nil {
				t.Fatal(err)
			}
			if err := os.Symlink(real, filepath.Join(d, "config.toml")); err != nil {
				t.Fatal(err)
			}
		}, true},
		{"folder above sticky 1777", func(t *testing.T) {
			h, d := setup(t)
			write(t, filepath.Join(d, "config.toml"))
			chmod(t, h, 0o777|os.ModeSticky)
		}, false},
		{"a link on the way, in a folder others can write", func(t *testing.T) {
			// XDG_CONFIG_HOME=<shared>/home/conf, <shared> 0777 and <shared>/home a link to
			// a folder of the user's: another could point the link elsewhere
			shared, mine := t.TempDir(), t.TempDir()
			write(t, filepath.Join(mine, "conf", "asagao", "config.toml"))
			if err := os.Symlink(mine, filepath.Join(shared, "home")); err != nil {
				t.Fatal(err)
			}
			chmod(t, shared, 0o777)
			t.Setenv("XDG_CONFIG_HOME", filepath.Join(shared, "home", "conf"))
		}, true},
		{"a link on the way, in a folder others can write, no file", func(t *testing.T) {
			shared, mine := t.TempDir(), t.TempDir()
			if err := os.Symlink(mine, filepath.Join(shared, "home")); err != nil {
				t.Fatal(err)
			}
			chmod(t, shared, 0o777)
			t.Setenv("XDG_CONFIG_HOME", filepath.Join(shared, "home", "conf"))
		}, true},
		{"a link on the way, in a safe folder", func(t *testing.T) {
			parent, mine := t.TempDir(), t.TempDir()
			write(t, filepath.Join(mine, "conf", "asagao", "config.toml"))
			if err := os.Symlink(mine, filepath.Join(parent, "home")); err != nil {
				t.Fatal(err)
			}
			t.Setenv("XDG_CONFIG_HOME", filepath.Join(parent, "home", "conf"))
		}, false},
		{"a relative link on the way to a folder others can write", func(t *testing.T) {
			parent := t.TempDir()
			shared := filepath.Join(parent, "shared")
			write(t, filepath.Join(shared, "conf", "asagao", "config.toml"))
			chmod(t, shared, 0o777)
			if err := os.Symlink("shared/conf", filepath.Join(parent, "conf")); err != nil {
				t.Fatal(err)
			}
			t.Setenv("XDG_CONFIG_HOME", filepath.Join(parent, "conf"))
		}, true},
		{"config.toml is a link to an empty file", func(t *testing.T) {
			_, d := setup(t)
			empty := filepath.Join(t.TempDir(), "empty")
			if err := os.WriteFile(empty, nil, 0o600); err != nil {
				t.Fatal(err)
			}
			if err := os.Mkdir(d, 0o700); err != nil {
				t.Fatal(err)
			}
			if err := os.Symlink(empty, filepath.Join(d, "config.toml")); err != nil {
				t.Fatal(err)
			}
		}, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			tc.prep(t)
			c, err := Load()
			if err != nil {
				t.Fatal(err)
			}
			if c.Write.OthersCanWrite != tc.unsafe {
				t.Errorf("OthersCanWrite = %v, want %v", c.Write.OthersCanWrite, tc.unsafe)
			}
			if tc.unsafe && WebApprovalEnabled(c, err) {
				t.Error("web_approval is on")
			}
		})
	}
}

// [agent] command and [audit] file are not taken from a config.toml whose place others can
// change either: a link to a file of the user's that others can fill (a downloaded
// attachment) would run their command as the user.
func TestAgentAndAuditPlaceOthersCanReplace(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("no unix permissions")
	}
	const body = "[agent]\ncommand = [\"claude\"]\n[audit]\nfile = \"~/audit.log\"\n"
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	dir := filepath.Dir(FilePath())
	if err := os.Mkdir(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(FilePath(), []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	c, err := Load()
	if err != nil || len(c.Agent.Command) != 1 || c.Audit.File == "" {
		t.Fatalf("own file: %v %+v %+v", err, c.Agent, c.Audit)
	}
	if err := os.Remove(FilePath()); err != nil {
		t.Fatal(err)
	}
	other := filepath.Join(t.TempDir(), "attachment")
	if err := os.WriteFile(other, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(other, FilePath()); err != nil {
		t.Fatal(err)
	}
	c, err = Load()
	if err != nil || len(c.Agent.Command) != 0 || c.AgentRefused == "" || c.Audit.File != "" || !c.Audit.OthersCanWrite {
		t.Fatalf("a link: %v %+v %q %+v", err, c.Agent, c.AgentRefused, c.Audit)
	}
}
