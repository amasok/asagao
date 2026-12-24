//go:build unix

package config

import (
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"

	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/readmodel"
)

func configAt(t *testing.T) string {
	t.Helper()
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("ASANA_CLIENT_ID", "")
	path := FilePath()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	return path
}

// config.toml is read up to 1 MiB; a larger one is an error that says so in both languages
// (#383).
func TestLoadConfigSizeLimit(t *testing.T) {
	path := configAt(t)
	body := "[auth]\nclient_id = \"123\"\n#"
	full := body + strings.Repeat("x", maxConfigSize-len(body))
	if err := os.WriteFile(path, []byte(full), 0o600); err != nil {
		t.Fatal(err)
	}
	if cfg, err := Load(); err != nil || cfg.Auth.ClientID != "123" {
		t.Fatalf("at the limit: %q, %v", cfg.Auth.ClientID, err)
	}
	if err := os.WriteFile(path, []byte(full+"x"), 0o600); err != nil {
		t.Fatal(err)
	}
	_, err := Load()
	if err == nil {
		t.Fatal("a file over the limit was read")
	}
	if ja, en := i18n.Message(i18n.Ja, err), i18n.Message(i18n.En, err); !strings.Contains(ja, "大きすぎる") || !strings.Contains(en, "too large") {
		t.Errorf("%q / %q", ja, en)
	}
}

// A FIFO at config.toml (or behind a link there) is an error, not a wait for a writer.
func TestLoadConfigFIFO(t *testing.T) {
	path := configAt(t)
	fifo := filepath.Join(t.TempDir(), "fifo")
	if err := syscall.Mkfifo(fifo, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(fifo, path); err != nil {
		t.Fatal(err)
	}
	if _, err := Load(); err == nil || !strings.Contains(i18n.Message(i18n.En, err), "not a regular file") {
		t.Errorf("a link to a FIFO: %v", err)
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if err := syscall.Mkfifo(path, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := Load(); err == nil {
		t.Error("a FIFO was read")
	}
}

// config.toml may be a link into a dotfiles folder: it is read, as before (and taken for a
// file others may change).
func TestLoadConfigFollowsLink(t *testing.T) {
	path := configAt(t)
	target := filepath.Join(t.TempDir(), "dot.toml")
	if err := os.WriteFile(target, []byte("[auth]\nclient_id = \"123\"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, path); err != nil {
		t.Fatal(err)
	}
	if cfg, err := Load(); err != nil || cfg.Auth.ClientID != "123" || !cfg.Write.OthersCanWrite {
		t.Fatalf("%q, others %v, %v", cfg.Auth.ClientID, cfg.Write.OthersCanWrite, err)
	}
}

// Saving the searches through a link writes the file it points to and leaves no temporary
// file, neither beside the link nor beside the file.
func TestSaveSearchesThroughLinkLeavesNoTemp(t *testing.T) {
	dir, away := t.TempDir(), t.TempDir()
	f := SearchFile{Path: filepath.Join(dir, "searches.toml")}
	if err := os.Symlink(filepath.Join(away, "s.toml"), f.Path); err != nil {
		t.Fatal(err)
	}
	if err := f.SaveSearches([]readmodel.SavedSearch{{Name: "a"}}); err != nil {
		t.Fatal(err)
	}
	for d, want := range map[string]string{dir: "searches.toml", away: "s.toml"} {
		ents, err := os.ReadDir(d)
		if err != nil || len(ents) != 1 || ents[0].Name() != want {
			t.Errorf("%v, %v; want only %s", ents, err, want)
		}
	}
}
