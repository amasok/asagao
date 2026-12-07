package config

import (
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
