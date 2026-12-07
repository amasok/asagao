package config

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/amasok/asagao/internal/settings"
)

// TestLoadAuditNotValidated: a wrong [audit] does not keep Load (and so the entry points)
// from starting; internal/audit checks the values when it writes (Issue #190, design.md 1).
func TestLoadAuditNotValidated(t *testing.T) {
	t.Setenv("ASANA_CLIENT_ID", "")
	for _, body := range []string{
		"[audit]\nfile = \"relative/audit.jsonl\"\ntext = \"bogus\"\n",
		"[audit]\nfile = \"~root/audit.jsonl\"\n",
		"[audit]\nfile = \"$HOME/audit.jsonl\"\ntext = \"\"\n",
	} {
		cfg, err := loadWith(t, &body)
		if err != nil {
			t.Errorf("%q: %v", body, err)
		}
		if cfg.Audit.File == "" {
			t.Errorf("%q: [audit] file is not read", body)
		}
	}
	body := "[audit]\nfile = \"~/.local/state/asagao/audit.jsonl\"\ntext = \"hide\"\n"
	cfg, err := loadWith(t, &body)
	if err != nil || cfg.Audit != (settings.AuditConfig{File: "~/.local/state/asagao/audit.jsonl", Text: settings.AuditTextHide}) {
		t.Errorf("%+v, %v", cfg.Audit, err)
	}
	if cfg, err := loadWith(t, nil); err != nil || cfg.Audit != (settings.AuditConfig{Text: settings.AuditTextCut}) {
		t.Errorf("default %+v, %v", cfg.Audit, err)
	}
}

// TestLoadAuditFileOthersCanWrite: a settings file others can write does not choose the
// file the user's process appends to (it could be ~/.zshenv), as with [agent] command.
func TestLoadAuditFileOthersCanWrite(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("unix only")
	}
	for _, tc := range []struct {
		mode    os.FileMode
		refused bool
	}{{0o600, false}, {0o644, false}, {0o620, true}, {0o602, true}, {0o666, true}} {
		dir := t.TempDir()
		t.Setenv("XDG_CONFIG_HOME", dir)
		path := FilePath()
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte("[audit]\nfile = \"~/.zshenv\"\ntext = \"full\"\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.Chmod(path, tc.mode); err != nil {
			t.Fatal(err)
		}
		cfg, err := Load()
		if err != nil {
			t.Fatalf("%o: %v", tc.mode, err)
		}
		if tc.refused != (cfg.Audit.File == "" && cfg.Audit.OthersCanWrite) || cfg.Audit.Text != "full" {
			t.Errorf("%o: %+v", tc.mode, cfg.Audit)
		}
	}
}
